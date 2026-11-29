package command

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestDiceAmountCommands(t *testing.T) {
	enc := encounter(t)
	rng := rand.New(rand.NewPCG(3, 5))

	// Single target with dice expression.
	cmd, err := ParseRand(enc, ":dmg g1 2d6+3", rng)
	if err != nil {
		t.Fatalf(":dmg dice: %v", err)
	}
	if cmd.AmountRoll == nil {
		t.Fatal("expected AmountRoll for dice expression")
	}
	wantDmg := cmd.AmountRoll.Total
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	g1, _ := enc.Combatant(find(t, enc, "Goblin 1"))
	if g1.HP != max(0, 7-wantDmg) {
		t.Errorf("Goblin 1 HP = %d, want %d (dmg %d)", g1.HP, max(0, 7-wantDmg), wantDmg)
	}
	line := FormatAmountRoll(cmd.AmountRoll)
	if !strings.HasPrefix(line, "Goblin 1 took ") || !strings.Contains(line, "2d6+3 = ") {
		t.Errorf("single target DD5 line = %q", line)
	}

	// Plain modifier without dice ("24/2") works too (DD3).
	cmd, err = ParseRand(enc, ":heal thorin 24/2", rng)
	if err != nil || cmd.AmountRoll == nil || cmd.AmountRoll.Total != 12 {
		t.Fatalf(":heal 24/2: roll=%+v err=%v", cmd.AmountRoll, err)
	}
	if line := FormatAmountRoll(cmd.AmountRoll); !strings.HasPrefix(line, "Thorin healed 12 · 24/2 = 12") {
		t.Errorf("heal line = %q", line)
	}

	// Temp HP with +EXPR (DD3).
	cmd, err = ParseRand(enc, ":temp mira +1d6+2", rng)
	if err != nil || cmd.AmountRoll == nil || !cmd.AmountRoll.Adding {
		t.Fatalf(":temp +1d6+2: roll=%+v err=%v", cmd.AmountRoll, err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	mira, _ := enc.Combatant(find(t, enc, "Mira"))
	if mira.TempHP != cmd.AmountRoll.Total {
		t.Errorf("Mira temp HP = %d, want %d", mira.TempHP, cmd.AmountRoll.Total)
	}

	// Multi-target with per-target modifiers: save (/2), immunity ([fire*0]),
	// combined save+vulnerability ([/2 poison*2]) (DD4, D53).
	_, _ = enc.SetHP(find(t, enc, "Goblin 1"), 7)
	cmd, err = ParseRand(enc, ":dmg g1, g2/2, g3[fire*0], mira[/2 poison*2] 1d6+3 fire + 1d6 poison", rng)
	if err != nil {
		t.Fatalf("multi-target area: %v", err)
	}
	ar := cmd.AmountRoll
	if ar == nil || len(ar.Targets) != 4 {
		t.Fatalf("AmountRoll = %+v", ar)
	}
	fire, poison := ar.Base[0], ar.Base[1]
	// g1: full
	if ar.Targets[0].Amount != fire+poison {
		t.Errorf("g1 = %d, want %d", ar.Targets[0].Amount, fire+poison)
	}
	// g2/2: each part halved separately (D53)
	if ar.Targets[1].Amount != fire/2+poison/2 {
		t.Errorf("g2/2 = %d, want %d", ar.Targets[1].Amount, fire/2+poison/2)
	}
	// g3[fire*0]: fire immune, full poison
	if ar.Targets[2].Amount != poison {
		t.Errorf("g3[fire*0] = %d, want %d", ar.Targets[2].Amount, poison)
	}
	// mira[/2 poison*2]: fire/2 + (poison/2)*2
	if ar.Targets[3].Amount != fire/2+(poison/2)*2 {
		t.Errorf("mira[/2 poison*2] = %d, want %d", ar.Targets[3].Amount, fire/2+(poison/2)*2)
	}
	multiLine := FormatAmountRoll(ar)
	if !strings.Contains(multiLine, "Goblin 1 ") || !strings.Contains(multiLine, "Goblin 2 ") || !strings.Contains(multiLine, "Goblin 3 ") || !strings.Contains(multiLine, "Mira ") {
		t.Errorf("multi-target DD5 line = %q", multiLine)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}

	// Unknown part name in per-target bracket refuses the whole command (DD4, D28).
	if _, err := ParseRand(enc, ":dmg g1,g2[cold*0] 2d6 fire", rng); err == nil || !strings.Contains(err.Error(), `unknown part "cold"`) {
		t.Errorf("expected unknown part error, got %v", err)
	}

	// :hp and :maxhp stay plain numbers (DD3).
	if _, err := ParseRand(enc, ":hp g1 1d6", rng); err == nil {
		t.Error(":hp should refuse dice")
	}
	if _, err := ParseRand(enc, ":maxhp g1 2d6", rng); err == nil {
		t.Error(":maxhp should refuse dice")
	}

	// 3.5e nonlethal takes dice, while =N stays plain number.
	enc35 := combat.New(clock)
	_, _ = enc35.SetRuleset("3.5e")
	_, _, _ = enc35.Add(combat.CombatantSpec{Name: "Orc", Initiative: mustInit("12"), MaxHP: 20})
	cmd, err = ParseRand(enc35, ":nl orc 1d8+2", rng)
	if err != nil || cmd.AmountRoll == nil {
		t.Fatalf(":nl dice: roll=%+v err=%v", cmd.AmountRoll, err)
	}
	if _, err := cmd.Op(enc35); err != nil {
		t.Fatal(err)
	}
	if enc35.Combatants[0].Nonlethal != cmd.AmountRoll.Total {
		t.Errorf("Orc nonlethal = %d, want %d", enc35.Combatants[0].Nonlethal, cmd.AmountRoll.Total)
	}
	if _, err := ParseRand(enc35, ":nl orc =1d6", rng); err == nil {
		t.Error(":nl = should refuse dice")
	}
}
