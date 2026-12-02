package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// pickVerbs are the questions asked when a combatant-only hotkey is pressed
// on an effect row (D90).
var pickVerbs = map[string]string{
	"d": "Damage who?",
	"h": "Heal who?",
	"t": "Temp HP for who?",
	"D": "Nonlethal damage to who?",
	"M": "Max HP for who?",
	"P": "Resources for who?",
	"c": "Condition on who?",
	"C": "Remove a condition from who?",
}

// forCombatant runs then when a combatant row is selected. On an effect row
// (a lair action holds the turn and selection follows it) it first asks
// which combatant, so the amount or name typed next can't land on the
// table as hotkeys (D90).
func (m *Model) forCombatant(key string, then func(*Model) overlay) overlay {
	r, ok := m.sess.Encounter().Row(m.selected)
	if (ok && r.Combatant != nil) || len(m.sess.Encounter().Combatants) == 0 {
		return then(m)
	}
	return &pickPrompt{question: pickVerbs[key], then: then, origSel: m.selected, origOffset: m.offset}
}

// pickPrompt chooses a combatant by typing part of its name, with the same
// matching as / (D63). Selection follows the match; enter goes on to the
// action's own prompt for that row and esc restores the selection.
type pickPrompt struct {
	question   string
	then       func(*Model) overlay
	ed         lineEdit
	origSel    combat.RowID
	origOffset int
	matches    []combat.RowID
	idx        int
}

func (p *pickPrompt) update(m *Model, k tea.KeyPressMsg) overlay {
	switch k.String() {
	case "esc", "ctrl+c":
		m.selected, m.offset = p.origSel, p.origOffset
		m.syncSelection()
		return nil
	case "enter":
		if len(p.matches) == 0 {
			return p
		}
		return p.then(m)
	case "tab", "down", "ctrl+n":
		if len(p.matches) > 0 {
			p.idx = (p.idx + 1) % len(p.matches)
			p.show(m)
		}
		return p
	case "shift+tab", "up", "ctrl+p":
		if len(p.matches) > 0 {
			p.idx = (p.idx - 1 + len(p.matches)) % len(p.matches)
			p.show(m)
		}
		return p
	}
	if changed, _ := p.ed.handle(k); changed {
		p.refresh(m)
	}
	return p
}

func (p *pickPrompt) paste(m *Model, s string) {
	r := []rune(cleanPaste(s))
	p.ed.text = append(p.ed.text[:p.ed.pos], append(r, p.ed.text[p.ed.pos:]...)...)
	p.ed.pos += len(r)
	p.refresh(m)
}

func (p *pickPrompt) refresh(m *Model) {
	var rows []combat.Row
	for _, r := range m.sess.Encounter().Order() {
		if r.Combatant != nil {
			rows = append(rows, r)
		}
	}
	p.matches, p.idx = nil, 0
	if q := strings.TrimSpace(p.ed.String()); q != "" {
		p.matches = matchRows(rows, q)
	}
	if len(p.matches) == 0 {
		m.selected, m.offset = p.origSel, p.origOffset
		m.syncSelection()
		return
	}
	p.show(m)
}

func (p *pickPrompt) show(m *Model) {
	m.selected = p.matches[p.idx]
	m.syncSelection()
}

func (p *pickPrompt) line(width int) string {
	label := " " + p.question + " "
	return styleTitle.Render(label) + p.ed.render(max(1, width-ansi.StringWidth(label)))
}

func (p *pickPrompt) hint() (string, bool) {
	q := strings.TrimSpace(p.ed.String())
	switch {
	case q == "":
		return " an effect row is selected: type a combatant's name · esc cancel", false
	case len(p.matches) == 0:
		return " No combatant matches · esc cancel", true
	}
	return fmt.Sprintf(" %d/%d · tab/↑↓ next · enter choose · esc cancel", p.idx+1, len(p.matches)), false
}
