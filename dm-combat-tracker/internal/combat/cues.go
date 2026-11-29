package combat

import (
	"fmt"
	"strconv"
	"strings"
)

// Cue is an after-turn reminder (CU1–CU4, D82–D83). It is not a row in the
// turn order; it shows in the banner and fires on the status line when Next
// leaves a matching turn.
type Cue struct {
	ID    RowID  `json:"id"`
	Name  string `json:"name"`
	After string `json:"after"` // "each", "pcs", "npcs", or "id:<RowID>"
}

const (
	CueAfterEach = "each"
	CueAfterPCs  = "pcs"
	CueAfterNPCs = "npcs"
)

// CueAfterCombatant encodes a creature-specific cue target.
func CueAfterCombatant(id RowID) string {
	return fmt.Sprintf("id:%d", id)
}

// CueTargetID decodes a creature-specific cue target ("id:<RowID>").
func CueTargetID(after string) (RowID, bool) {
	s, ok := strings.CutPrefix(after, "id:")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, false
	}
	return RowID(n), true
}

// Cue looks up an after-turn cue by ID.
func (e *Encounter) Cue(id RowID) (*Cue, bool) {
	for _, c := range e.Cues {
		if c.ID == id {
			return c, true
		}
	}
	return nil, false
}

// AddCue adds an after-turn cue. after is "each", "pcs", "npcs", or "id:<RowID>".
func (e *Encounter) AddCue(name, after string) (RowID, []Event, error) {
	if err := e.checkEditable(); err != nil {
		return 0, nil, err
	}
	name = cleanText(name)
	if name == "" {
		return 0, nil, fmt.Errorf("%w: cue name is required", ErrInvalid)
	}
	var afterLabel string
	switch after {
	case CueAfterEach:
		afterLabel = "every turn"
	case CueAfterPCs:
		afterLabel = "PC turns"
	case CueAfterNPCs:
		afterLabel = "NPC turns"
	default:
		id, ok := CueTargetID(after)
		if !ok {
			return 0, nil, fmt.Errorf("%w: invalid cue trigger %q", ErrInvalid, after)
		}
		c, err := e.mustCombatant(id)
		if err != nil {
			return 0, nil, err
		}
		afterLabel = c.Name
	}
	cue := &Cue{ID: e.newID(), Name: name, After: after}
	e.Cues = append(e.Cues, cue)
	return cue.ID, []Event{CueAdded{EventMeta: e.meta(), ID: cue.ID, Name: cue.Name, After: afterLabel}}, nil
}

// RemoveCue cancels an after-turn cue by ID.
func (e *Encounter) RemoveCue(id RowID) ([]Event, error) {
	if err := e.checkEditable(); err != nil {
		return nil, err
	}
	for i, c := range e.Cues {
		if c.ID == id {
			e.Cues = append(e.Cues[:i], e.Cues[i+1:]...)
			return []Event{CueRemoved{EventMeta: e.meta(), ID: c.ID, Name: c.Name}}, nil
		}
	}
	return nil, fmt.Errorf("%w: cue %d", ErrNotFound, id)
}

// ConditionByID looks up a condition across all combatants by its ID.
func (e *Encounter) ConditionByID(id RowID) (*Combatant, *Condition, bool) {
	for _, c := range e.Combatants {
		for _, cond := range c.Conditions {
			if cond.ID == id {
				return c, cond, true
			}
		}
	}
	return nil, nil, false
}

// CuesFor finds the cues triggered by evs: after-turn cues matching the turn
// Next just left (D82) and readied actions whose trigger's turn just started
// (D86). It returns Cue IDs and Condition IDs without mutating the encounter.
func CuesFor(e *Encounter, evs []Event) []RowID {
	var out []RowID
	seen := map[RowID]bool{}
	add := func(id RowID) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, ev := range evs {
		ts, ok := ev.(TurnStarted)
		if !ok {
			continue
		}
		if ts.Prev != 0 {
			if prev, ok := e.Combatant(ts.Prev); ok {
				for _, cue := range e.Cues {
					switch cue.After {
					case CueAfterEach:
						add(cue.ID)
					case CueAfterPCs:
						if prev.Kind == PC {
							add(cue.ID)
						}
					case CueAfterNPCs:
						if prev.Kind == NPC {
							add(cue.ID)
						}
					default:
						if tid, ok := CueTargetID(cue.After); ok && tid == prev.ID {
							add(cue.ID)
						}
					}
				}
			}
		}
		if ts.ID != 0 {
			for _, r := range e.Order() {
				if r.Combatant == nil {
					continue
				}
				for _, cond := range r.Combatant.Conditions {
					if cond.TriggerID == ts.ID {
						add(cond.ID)
					}
				}
			}
		}
	}
	return out
}
