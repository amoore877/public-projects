package combat

import (
	"slices"
	"strconv"
	"strings"
)

// splitNumberedName splits a numbered group member's name such as "Goblin 2"
// into ("Goblin", 2, true).
func splitNumberedName(name string) (string, int, bool) {
	i := strings.LastIndexByte(name, ' ')
	if i <= 0 {
		return "", 0, false
	}
	numStr := name[i+1:]
	n, err := strconv.Atoi(numStr)
	if err != nil || n < 0 || numStr[0] == '+' || numStr[0] == '-' {
		return "", 0, false
	}
	base := strings.TrimSpace(name[:i])
	if base == "" {
		return "", 0, false
	}
	return base, n, true
}

// PluralGroup returns the plural group label used by morale cues
// ("Goblin" → "Goblins"; names already ending in s are kept as is).
func PluralGroup(base string) string {
	if base == "" {
		return ""
	}
	last := base[len(base)-1]
	if last == 's' || last == 'S' {
		return base
	}
	return base + "s"
}

func (e *Encounter) groupKey(base string) string {
	for k := range e.Groups {
		if strings.EqualFold(k, base) {
			return k
		}
	}
	return base
}

func (e *Encounter) trackGroupAdd(name string) {
	base, _, ok := splitNumberedName(name)
	if !ok {
		return
	}
	if e.Groups == nil {
		e.Groups = map[string]int{}
	}
	k := e.groupKey(base)
	e.Groups[k]++
}

func (e *Encounter) trackGroupRename(from, to string) {
	oldBase, _, oldOK := splitNumberedName(from)
	newBase, _, newOK := splitNumberedName(to)
	if oldOK && newOK && strings.EqualFold(oldBase, newBase) {
		return
	}
	if oldOK {
		e.trackGroupDrop(from)
	}
	if newOK {
		e.trackGroupAdd(to)
	}
}

// trackGroupDrop takes a member out of its group's count, as if it had never
// been added (a rename, or a removal while still in Setup).
func (e *Encounter) trackGroupDrop(name string) {
	base, _, ok := splitNumberedName(name)
	if !ok || e.Groups == nil {
		return
	}
	k := e.groupKey(base)
	if n := e.Groups[k]; n > 1 {
		e.Groups[k] = n - 1
	} else {
		delete(e.Groups, k)
	}
}

// SetMorale turns the half-group morale cue on or off for this fight (MO2, D87).
func (e *Encounter) SetMorale(enabled bool) ([]Event, error) {
	if err := e.checkEditable(); err != nil {
		return nil, err
	}
	if !e.MoraleOff == enabled {
		return nil, nil
	}
	e.MoraleOff = !enabled
	return []Event{MoraleToggled{EventMeta: e.meta(), Enabled: enabled}}, nil
}

// Morale checks every numbered group of 2 or more combatants ever added this
// fight. When down, dead, and removed members reach at least half, and the
// group hasn't fired yet, it records the group in Encounter.MoraleNoted and
// emits MoraleNoted (MO1, D87). No-op during Setup or when MoraleOff is set.
func Morale(e *Encounter) []Event {
	if e.Status != Active || e.MoraleOff || len(e.Groups) == 0 {
		return nil
	}
	bases := make([]string, 0, len(e.Groups))
	for base := range e.Groups {
		bases = append(bases, base)
	}
	slices.Sort(bases)

	var evs []Event
	for _, base := range bases {
		total := e.Groups[base]
		if total < 2 || e.moraleAlreadyNoted(base) {
			continue
		}
		standing := 0
		for _, c := range e.Combatants {
			cb, _, ok := splitNumberedName(c.Name)
			if !ok || !strings.EqualFold(cb, base) {
				continue
			}
			if !e.isMoraleDown(c) {
				standing++
			}
		}
		down := total - standing
		if down*2 >= total {
			e.MoraleNoted = append(e.MoraleNoted, base)
			evs = append(evs, MoraleNoted{
				EventMeta: e.meta(),
				Group:     base,
				Down:      down,
				Total:     total,
			})
		}
	}
	return evs
}

func (e *Encounter) moraleAlreadyNoted(base string) bool {
	for _, noted := range e.MoraleNoted {
		if strings.EqualFold(noted, base) {
			return true
		}
	}
	return false
}

func (e *Encounter) isMoraleDown(c *Combatant) bool {
	if st := e.HealthState(c); st != nil && !st.Acts {
		return true
	}
	for _, cond := range c.Conditions {
		if strings.EqualFold(cond.Name, "Unconscious") || strings.EqualFold(cond.Name, "Dead") {
			return true
		}
	}
	return false
}
