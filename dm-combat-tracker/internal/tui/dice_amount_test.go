package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestDiceInAmountsAndHistory(t *testing.T) {
	s := newSession(t, fight()...)
	m := sized(New(s, ""), 80, 24)
	m.rng = rand.New(rand.NewPCG(7, 11))

	// Roll an attack first with r so we can verify amount history stays separate (DD6, D54).
	press(m, "r")
	typeText(m, "d20+5")
	press(m, "enter")
	if m.lastRoll == nil || m.lastRoll.String() != "1d20+5" {
		t.Fatalf("lastRoll = %v", m.lastRoll)
	}

	// Empty damage prompt is still refused (DD6).
	press(m, "d")
	press(m, "enter")
	if m.overlay == nil || !strings.Contains(hint(m), "Enter a number or dice") {
		t.Fatalf("empty d prompt should stay open: overlay=%v hint=%q", m.overlay, hint(m))
	}
	// Type dice expression in d prompt.
	typeText(m, "2d6+3")
	press(m, "enter")
	if m.overlay != nil || !strings.Contains(m.msg, "Thorin took ") || !strings.Contains(m.msg, "2d6+3 = ") {
		t.Fatalf("d prompt with dice: overlay=%v msg=%q", m.overlay, m.msg)
	}
	hpAfterHit := combatant(t, s, "Thorin").HP
	if hpAfterHit >= 31 {
		t.Errorf("Thorin should have taken damage from 31, got %d", hpAfterHit)
	}

	// Undo & redo keep the exact same rolled damage (DD3).
	press(m, "u")
	if got := combatant(t, s, "Thorin").HP; got != 31 {
		t.Errorf("after undo HP = %d, want 31", got)
	}
	press(m, "U")
	if got := combatant(t, s, "Thorin").HP; got != hpAfterHit {
		t.Errorf("after redo HP = %d, want %d", got, hpAfterHit)
	}

	// ↑ in d prompt brings back "2d6+3", while r's lastRoll is still 1d20+5 (DD6, D54).
	press(m, "d", "up")
	if got := m.overlay.(*inputPrompt).ed.String(); got != "2d6+3" {
		t.Errorf("d prompt ↑ history = %q, want 2d6+3", got)
	}
	press(m, "esc")
	if m.lastRoll.String() != "1d20+5" {
		t.Errorf("lastRoll should remain 1d20+5, got %v", m.lastRoll)
	}

	// Heal prompt with dice.
	press(m, "h")
	typeText(m, "1d4+2")
	press(m, "enter")
	if !strings.Contains(m.msg, "Thorin healed ") || !strings.Contains(m.msg, "1d4+2 = ") {
		t.Errorf("h prompt dice msg = %q", m.msg)
	}

	// Temp HP prompt with +dice.
	press(m, "t")
	typeText(m, "+1d6")
	press(m, "enter")
	if !strings.Contains(m.msg, "Thorin +") || !strings.Contains(m.msg, "temp HP") {
		t.Errorf("t prompt +dice msg = %q", m.msg)
	}

	// Multi-target area command with per-target modifiers and named parts (DD4, DD5).
	// Also hits Concentrating Mira, so concentration reminder appears alongside roll!
	runCmd(m, "dmg g1, g3/2, mira[fire*0 poison*2] 1d6+2 fire + 1d4 poison")
	if m.overlay != nil {
		t.Fatalf("area command failed: hint=%q", hint(m))
	}
	if !strings.Contains(m.msg, "Goblin 1 ") || !strings.Contains(m.msg, "Goblin 3 ") || !strings.Contains(m.msg, "Mira ") {
		t.Errorf("area command msg = %q", m.msg)
	}
	if !strings.Contains(m.msg, "Mira: concentration save DC") {
		t.Errorf("damage reminder should show with rolled area damage: %q", m.msg)
	}

	// r roller with named parts shows part totals before faces (DD2).
	press(m, "r")
	typeText(m, "1d6+3 fire/2 + 1d6 poison*2")
	press(m, "enter")
	if !strings.Contains(m.msg, "fire ") || !strings.Contains(m.msg, "poison ") {
		t.Errorf("r named parts msg = %q", m.msg)
	}
}

func TestNonlethalDicePrompt35e(t *testing.T) {
	s := newSession(t,
		func(e *combat.Encounter) ([]combat.Event, error) { return e.SetRuleset("3.5e") },
		add("Orc", combat.NPC, "12", 20),
		start,
	)
	m := sized(New(s, ""), 80, 24)
	m.rng = rand.New(rand.NewPCG(1, 2))
	press(m, "D")
	typeText(m, "1d6+2")
	press(m, "enter")
	if !strings.Contains(m.msg, "Orc took ") || !strings.Contains(m.msg, "nonlethal") {
		t.Errorf("3.5e D prompt dice msg = %q", m.msg)
	}
	if combatant(t, s, "Orc").Nonlethal == 0 {
		t.Error("expected nonlethal damage > 0")
	}
}
