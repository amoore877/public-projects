package command

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestRolledInitiativeCommands(t *testing.T) {
	enc := encounter(t)
	rng := rand.New(rand.NewPCG(1, 2))

	// Single combatant rolled initiative.
	cmd, err := ParseRand(enc, ":add Orc d20+2 15", rng)
	if err != nil {
		t.Fatalf(":add rolled single: %v", err)
	}
	if len(cmd.InitRolls) != 1 || cmd.InitRollWho != "Orc" {
		t.Fatalf("InitRolls=%v who=%q", cmd.InitRolls, cmd.InitRollWho)
	}
	evs, err := cmd.Op(enc)
	if err != nil {
		t.Fatal(err)
	}
	added := evs[0].(combat.CombatantAdded)
	if added.Initiative != combat.InitiativeFromInt(cmd.InitRolls[0].Total) {
		t.Errorf("init = %v, want %d", added.Initiative, cmd.InitRolls[0].Total)
	}
	notice := FormatInitRolls(cmd.InitRollWho, cmd.InitRolls, evs)
	if !strings.Contains(notice, "Orc rolled ") || !strings.Contains(notice, "1d20+2:") {
		t.Errorf("notice = %q", notice)
	}

	// Group shared roll.
	cmd, err = ParseRand(enc, ":add Kobold x3 d20+1 5", rng)
	if err != nil {
		t.Fatalf(":add rolled group shared: %v", err)
	}
	if len(cmd.InitRolls) != 1 || cmd.InitRollWho != "Kobold ×3" {
		t.Fatalf("shared group InitRolls=%v who=%q", cmd.InitRolls, cmd.InitRollWho)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}

	// Group each roll.
	cmd, err = ParseRand(enc, ":add Skeleton x3 d20+2 each 13", rng)
	if err != nil {
		t.Fatalf(":add rolled group each: %v", err)
	}
	if len(cmd.InitRolls) != 3 {
		t.Fatalf("each group InitRolls len=%d", len(cmd.InitRolls))
	}
	evs, err = cmd.Op(enc)
	if err != nil {
		t.Fatal(err)
	}
	notice = FormatInitRolls(cmd.InitRollWho, cmd.InitRolls, evs)
	if !strings.Contains(notice, "Skeleton 1 ") || !strings.Contains(notice, "Skeleton 3 ") {
		t.Errorf("each notice = %q", notice)
	}

	// :init with dice.
	cmd, err = ParseRand(enc, ":init thorin d20+3", rng)
	if err != nil {
		t.Fatalf(":init rolled: %v", err)
	}
	if len(cmd.InitRolls) != 1 || cmd.InitRollWho != "Thorin" {
		t.Fatalf(":init rolls=%v who=%q", cmd.InitRolls, cmd.InitRollWho)
	}

	// Bad usages.
	for _, bad := range []string{":add Orc d20+2 each 15", ":add Orc x3 12 each 15", ":init thorin 2d"} {
		if _, err := ParseRand(enc, bad, rng); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestTableSideCommands(t *testing.T) {
	enc := encounter(t)

	// :cue after pcs / each / combatant / rm
	for _, line := range []string{
		":cue after pcs Legendary action (Dragon)",
		":cue after each Lair check",
		":cue after goblin 2 Ambush check",
	} {
		cmd, err := Parse(enc, line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if _, err := cmd.Op(enc); err != nil {
			t.Fatalf("%q op: %v", line, err)
		}
	}
	if len(enc.Cues) != 3 {
		t.Fatalf("expected 3 cues, got %d", len(enc.Cues))
	}
	cmd, err := Parse(enc, ":cue rm lair")
	if err != nil {
		t.Fatalf(":cue rm: %v", err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	if len(enc.Cues) != 2 {
		t.Errorf("expected 2 cues after rm, got %d", len(enc.Cues))
	}

	// :pick variants
	for _, tc := range []struct {
		line    string
		wantN   int
		wantLen int
	}{
		{":pick", 1, 7},
		{":pick 2", 2, 7},
		{":pick pcs", 1, 2},
		{":pick npcs 2", 2, 5},
		{":pick g1,g2,thorin 2", 2, 3},
		{":pick goblin 2", 1, 1},
	} {
		cmd, err := Parse(enc, tc.line)
		if err != nil {
			t.Fatalf("%q: %v", tc.line, err)
		}
		if cmd.Kind != Pick || cmd.PickCount != tc.wantN || len(cmd.PickPool) != tc.wantLen {
			t.Errorf("%q = (kind=%v, n=%d, pool=%d), want (Pick, %d, %d)", tc.line, cmd.Kind, cmd.PickCount, len(cmd.PickPool), tc.wantN, tc.wantLen)
		}
	}
	// Dead combatant in 3.5e excluded from :pick.
	enc35 := combat.New(nil)
	_, _ = enc35.SetRuleset("3.5e")
	deadHP := -10
	_, _, _ = enc35.Add(combat.CombatantSpec{Name: "Dead Orc", Initiative: combat.InitiativeFromInt(10), MaxHP: 10, HP: &deadHP})
	_, _, _ = enc35.Add(combat.CombatantSpec{Name: "Live Orc", Initiative: combat.InitiativeFromInt(12), MaxHP: 10})
	cmd, err = Parse(enc35, ":pick")
	if err != nil || len(cmd.PickPool) != 1 {
		t.Errorf("3.5e :pick should exclude dead: pool=%v err=%v", cmd.PickPool, err)
	}
	if _, err := Parse(enc35, ":pick dead orc"); err == nil {
		t.Error(":pick on only dead combatant should fail")
	}

	// :ready and :ready used
	cmd, err = Parse(enc, ":ready thorin when goblin 2 -- axe when it moves")
	if err != nil {
		t.Fatalf(":ready: %v", err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	cmd, err = Parse(enc, ":ready used thorin")
	if err != nil || cmd.Kind != ReadyUsed {
		t.Fatalf(":ready used: kind=%v err=%v", cmd.Kind, err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}
	// :ready without trigger
	cmd, err = Parse(enc, ":ready mira -- shield")
	if err != nil {
		t.Fatalf(":ready no trigger: %v", err)
	}
	if _, err := cmd.Op(enc); err != nil {
		t.Fatal(err)
	}

	// :morale on|off
	cmd, err = Parse(enc, ":morale off")
	if err != nil {
		t.Fatalf(":morale off: %v", err)
	}
	if _, err := cmd.Op(enc); err != nil || !enc.MoraleOff {
		t.Errorf(":morale off failed: off=%v err=%v", enc.MoraleOff, err)
	}
	if _, err := Parse(enc, ":morale maybe"); err == nil {
		t.Error("expected error for :morale maybe")
	}

	// :mark, :back, :marks
	cmd, err = Parse(enc, ":mark Ambush sprung")
	if err != nil || cmd.Kind != Mark || cmd.Text != "Ambush sprung" {
		t.Errorf(":mark = %+v, %v", cmd, err)
	}
	cmd, err = Parse(enc, ":back Ambush")
	if err != nil || cmd.Kind != Back || cmd.Text != "Ambush" {
		t.Errorf(":back = %+v, %v", cmd, err)
	}
	cmd, err = Parse(enc, ":marks")
	if err != nil || cmd.Kind != Marks {
		t.Errorf(":marks = %+v, %v", cmd, err)
	}
	if _, err := Parse(enc, ":mark"); err == nil {
		t.Error("expected error for bare :mark")
	}
	if _, err := Parse(enc, ":marks extra"); err == nil {
		t.Error("expected error for :marks with arg")
	}
}
