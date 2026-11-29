package command

import (
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestFullNameNeverPrefixesALongerNumber(t *testing.T) {
	e := encounter(t)
	if _, err := e.Remove(find(t, e, "Goblin 1"), combat.KeepEffects); err != nil {
		t.Fatal(err)
	}
	if id, err := resolve(e, "goblin 1", combatantRow); err == nil {
		t.Fatalf("goblin 1 resolved to %d, want no match", id)
	}
	if id, err := resolve(e, "goblin 10", combatantRow); err != nil || id != find(t, e, "Goblin 10") {
		t.Fatalf("goblin 10: %d %v", id, err)
	}
	// A prefix without a trailing number still works.
	if id, err := resolve(e, "band", combatantRow); err != nil || id != find(t, e, "Bandit Captain") {
		t.Fatalf("band: %d %v", id, err)
	}
}

func TestBareNumberAfterNumberedTargetStaysInText(t *testing.T) {
	e := encounter(t)
	cmd := run(t, e, ":note g1 0 actions left")
	if cmd.Focus != find(t, e, "Goblin 1") {
		t.Fatalf("focus %d, want Goblin 1", cmd.Focus)
	}
	c, _ := e.Combatant(find(t, e, "Goblin 1"))
	if c.Note != "0 actions left" {
		t.Fatalf("note %q", c.Note)
	}
	// "goblin 1 tired" still splits after the full name.
	run(t, e, ":note goblin 2 tired")
	c, _ = e.Combatant(find(t, e, "Goblin 2"))
	if c.Note != "tired" {
		t.Fatalf("note %q", c.Note)
	}
}

func TestFXNamesContainingKeywords(t *testing.T) {
	e := encounter(t)
	cmd := run(t, e, ":fx Protection from Evil and Good 10 from mira on thorin")
	fx, ok := e.Effect(*cmd.Created)
	if !ok || fx.Name != "Protection from Evil and Good" || fx.SourceID != find(t, e, "Mira") || len(fx.Targets) != 1 {
		t.Fatalf("got %+v", fx)
	}
	cmd = run(t, e, ":fx Protection from Energy at 5 on thorin")
	fx, _ = e.Effect(*cmd.Created)
	if fx.Name != "Protection from Energy" {
		t.Fatalf("name %q", fx.Name)
	}
	// The first error is kept when no split works.
	parseErr(t, e, ":fx Bless from nobody", "source")
}

func TestVerbFollowedByTab(t *testing.T) {
	e := encounter(t)
	run(t, e, ":dmg\tg2 3")
	c, _ := e.Combatant(find(t, e, "Goblin 2"))
	if c.HP != 4 {
		t.Fatalf("HP %d", c.HP)
	}
}

func TestUncondKeepsNoConditionError(t *testing.T) {
	e := encounter(t)
	parseErr(t, e, ":uncond goblin 2 prone", "has no condition")
}

func TestDoubleEndOfTurnMarkerIsNotADuration(t *testing.T) {
	e := encounter(t)
	if _, err := Parse(e, ":cond g2 prone 1ee"); err != nil && err.Error() == "duration must be at least 1 round" {
		t.Fatalf("1ee: %v", err)
	}
}

func TestNameWithCommaIsTargetableByFullName(t *testing.T) {
	e := encounter(t)
	run(t, e, ":add Smith, John 12 7")
	run(t, e, ":dmg smith, john 3")
	c, _ := e.Combatant(find(t, e, "Smith, John"))
	if c.HP != 4 {
		t.Fatalf("HP %d", c.HP)
	}
	// A real list still splits.
	run(t, e, ":dmg g2, g3 1")
	g3, _ := e.Combatant(find(t, e, "Goblin 3"))
	if g3.HP != 6 {
		t.Fatalf("goblin 3 HP %d", g3.HP)
	}
}

func TestHugeAmountsAreRefused(t *testing.T) {
	e := encounter(t)
	big := "9223372036854775807"
	for _, line := range []string{":heal g2 " + big, ":dmg g2 " + big, ":temp g2 " + big} {
		cmd, err := Parse(e, line)
		if err == nil {
			_, err = cmd.Op(e)
		}
		if err == nil {
			t.Errorf("%s: accepted", line)
		}
	}
	g2, _ := e.Combatant(find(t, e, "Goblin 2"))
	if g2.HP != 7 || g2.TempHP != 0 {
		t.Fatalf("goblin 2 changed: %+v", g2)
	}
}

// conc or src after the duration ties the effect to its source (D79).
func TestFXTie(t *testing.T) {
	e := encounter(t)
	cmd := run(t, e, ":fx Spirit Guardians 10 conc from mira")
	fx, _ := e.Effect(*cmd.Created)
	if fx.Name != "Spirit Guardians" || fx.Tie != combat.TieConc || fx.Remaining == nil || *fx.Remaining != 10 {
		t.Fatalf("got %+v", fx)
	}
	cmd = run(t, e, ":fx Mage Hand SRC from mira")
	fx, _ = e.Effect(*cmd.Created)
	if fx.Name != "Mage Hand" || fx.Tie != combat.TieSource || fx.Remaining != nil {
		t.Fatalf("got %+v", fx)
	}
	parseErr(t, e, ":fx Fog conc at 10", "needs a source")
}
