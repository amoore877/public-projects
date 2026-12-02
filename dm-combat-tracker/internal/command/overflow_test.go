package command

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// Huge chained modifiers are refused instead of wrapping to 0 damage or to a
// negative initiative.
func TestChainedModifiersCantOverflow(t *testing.T) {
	enc := encounter(t)
	rng := rand.New(rand.NewPCG(1, 2))
	big := "10000" + strings.Repeat("*100", 11)
	if _, err := ParseRand(enc, ":dmg thorin "+big, rng); err == nil {
		t.Errorf(":dmg %s accepted", big)
	}
	if _, _, err := ParseInitiativeRand("100d1000*100*100*100*100*100*100*100", rng); err == nil {
		t.Error("rolled initiative past the range accepted")
	}
	// Big but bounded damage still clamps to MaxAmount through per-target
	// modifiers rather than wrapping.
	cmd, err := ParseRand(enc, ":dmg thorin[*100*100*100*100] 10000*100*100", rng)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	th, _ := enc.Combatant(find(t, enc, "Thorin"))
	if th.HP != 0 {
		t.Errorf("Thorin HP = %d, want 0 after a saturated hit", th.HP)
	}
}
