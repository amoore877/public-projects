package command

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// In the command bar an HP command with only an amount acts on the selected
// row, and d/h/c/t are aliases like the hotkeys (D96).
func TestHPCommandDefaultsToSelection(t *testing.T) {
	enc := encounter(t)
	rng := rand.New(rand.NewPCG(1, 2))
	g1 := find(t, enc, "Goblin 1")
	thorin := find(t, enc, "Thorin")

	cmd, err := ParseAt(enc, ":dmg 3", rng, g1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	if c, _ := enc.Combatant(g1); c.HP != 4 {
		t.Errorf("Goblin 1 HP %d, want 4", c.HP)
	}
	cmd, err = ParseAt(enc, ":h 2", rng, g1)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Op(enc)
	if c, _ := enc.Combatant(g1); c.HP != 6 {
		t.Errorf("after :h 2, HP %d, want 6", c.HP)
	}
	for _, line := range []string{":hp 5", ":maxhp 50", ":t +3", ":d 1d4"} {
		if _, err := ParseAt(enc, line, rng, thorin); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
	cmd, err = ParseAt(enc, ":c thorin prone", rng, 0)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Op(enc)
	if c, _ := enc.Combatant(thorin); len(c.Conditions) == 0 {
		t.Error(":c thorin prone added nothing")
	}

	// A lone target name still asks for an amount; with nothing selected
	// an amount alone gives the usage.
	if _, err := ParseAt(enc, ":dmg g1", rng, thorin); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf(":dmg g1 = %v, want usage", err)
	}
	if _, err := ParseAt(enc, ":dmg 7", rng, 0); err == nil || !strings.Contains(err.Error(), "usage: :dmg [TARGETS] AMOUNT") {
		t.Errorf(":dmg 7 with no selection = %v", err)
	}
}
