package tui

import (
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// In c, a unique prefix picks the preset, a prefix of several is refused
// with the list, and a name matching nothing asks before adding it (D91).
func TestConditionPrefixAndCustomConfirm(t *testing.T) {
	s := newSession(t, add("Thorin", combat.PC, "18", 44))
	m := sized(New(s, ""), 100, 24)
	selectRow(t, m, "Thorin")

	press(m, "c")
	typeText(m, "stun")
	press(m, "enter", "enter", "enter")
	if _, ok := combatant(t, s, "Thorin").FindCondition("Stunned"); !ok {
		t.Fatalf("stun should add Stunned: %+v", combatant(t, s, "Thorin").Conditions)
	}

	press(m, "c")
	typeText(m, "p")
	press(m, "enter")
	if m.overlay == nil || !strings.Contains(screen(m), `"p" matches Paralyzed, Petrified, Poisoned, Prone`) {
		t.Fatalf("ambiguous prefix:\n%s", screen(m))
	}
	press(m, "esc")

	// A typo asks; n goes back to the name with the text kept.
	press(m, "c")
	typeText(m, "stunnd")
	press(m, "enter")
	if !strings.Contains(screen(m), `Add custom condition "stunnd"? (no preset matches)`) {
		t.Fatalf("custom confirm:\n%s", screen(m))
	}
	press(m, "enter") // ⏎ isn't an answer: a typo can't slip through on ⏎⏎
	press(m, "n")
	if got := promptText(t, m); got != "stunnd" {
		t.Fatalf("after n the name prompt should keep %q, got %q", "stunnd", got)
	}
	press(m, "esc")
	if n := len(combatant(t, s, "Thorin").Conditions); n != 1 {
		t.Errorf("conditions = %d, want 1", n)
	}

	// :cond takes prefixes too, refuses ambiguity, and flags custom names.
	runCmd(m, "cond thorin pro")
	if _, ok := combatant(t, s, "Thorin").FindCondition("Prone"); !ok {
		t.Error(":cond pro should add Prone")
	}
	runCmd(m, "cond thorin p")
	if m.overlay == nil || !strings.Contains(screen(m), "type more of the name") {
		t.Errorf(":cond p should stay open with the error:\n%s", screen(m))
	}
	press(m, "esc")
	runCmd(m, "cond thorin hexed")
	if !strings.Contains(m.msg, `"hexed" is a custom condition`) {
		t.Errorf(":cond hexed msg = %q", m.msg)
	}
}
