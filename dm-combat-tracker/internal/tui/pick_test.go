package tui

import (
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// On an effect row, d asks who, and the typed name goes to the picker, not
// to the table as hotkeys (D90).
func TestCombatantHotkeyOnEffectRowPicks(t *testing.T) {
	s := newSession(t,
		add("Thorin", combat.PC, "18", 44),
		add("Goblin", combat.NPC, "12", 7),
		func(e *combat.Encounter) ([]combat.Event, error) {
			lair := combat.InitiativeFromInt(20)
			_, evs, err := e.AddEffect(combat.EffectSpec{Name: "Lair", Initiative: &lair, Rounds: ptr(5)})
			return evs, err
		},
		start,
	)
	m := sized(New(s, ""), 100, 24)
	selectRow(t, m, "Lair")
	press(m, "d")
	if !strings.Contains(screen(m), "Damage who?") {
		t.Fatalf("no picker:\n%s", screen(m))
	}
	typeText(m, "un") // fuzzy matches nothing; must not undo or pass turns
	typeText(m, "")
	special(m, "ctrl+u")
	typeText(m, "thor")
	press(m, "enter")
	if !strings.Contains(screen(m), "Thorin") || m.overlay == nil {
		t.Fatalf("expected the damage prompt for Thorin:\n%s", screen(m))
	}
	typeText(m, "5")
	press(m, "enter")
	if c := combatant(t, s, "Thorin"); c.HP != 39 {
		t.Errorf("Thorin HP %d, want 39", c.HP)
	}
	if s.Encounter().Round != 1 {
		t.Errorf("round %d: typed keys passed turns", s.Encounter().Round)
	}
	// Esc restores the selection.
	selectRow(t, m, "Lair")
	press(m, "c")
	typeText(m, "gob")
	press(m, "esc")
	if r, _ := s.Encounter().Row(m.Selected()); r.Name() != "Lair" {
		t.Errorf("esc left selection on %s", r.Name())
	}
}
