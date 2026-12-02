package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestTUITableSideFeatures(t *testing.T) {
	s := newSession(t, fight()...)
	m := sized(New(s, ""), 80, 24)
	m.rng = rand.New(rand.NewPCG(7, 11))

	// Milestone 24: rolled initiative via :add each, :init, and a/i/I prompts.
	runCmd(m, "add Skeleton x2 d20+2 each 13")
	if !strings.Contains(m.msg, "Skeleton 1 ") || !strings.Contains(m.msg, "Skeleton 2 ") || !strings.Contains(m.msg, "1d20+2:") {
		t.Errorf(":add rolled each msg = %q", m.msg)
	}
	runCmd(m, "init g1 d20+1")
	if !strings.Contains(m.msg, "Goblin 1 rolled ") || !strings.Contains(m.msg, "1d20+1:") {
		t.Errorf(":init rolled msg = %q", m.msg)
	}
	// Via i prompt on selected row.
	press(m, "i")
	press(m, "ctrl+u")
	typeText(m, "d20+3")
	press(m, "enter")
	if !strings.Contains(m.msg, "rolled ") || !strings.Contains(m.msg, "1d20+3:") {
		t.Errorf("i prompt rolled msg = %q", m.msg)
	}
	// Via a prompt with dice.
	press(m, "a")
	typeText(m, "Imp")
	press(m, "enter")
	typeText(m, "d20+2")
	press(m, "enter")
	typeText(m, "10")
	press(m, "enter")
	press(m, "n")
	if !strings.Contains(m.msg, "Imp rolled ") {
		t.Errorf("a prompt rolled msg = %q", m.msg)
	}

	// Milestone 25: after-turn cue via :cue and A prompt, banner, status line on n.
	runCmd(m, "cue after pcs Legendary action (Dragon)")
	if got := screen(m); !strings.Contains(got, "⟳ Legendary action (Dragon)") {
		t.Fatalf("cue banner missing:\n%s", got)
	}
	// Current turn is Thorin (PC); pressing n leaves Thorin and triggers cue.
	press(m, "n")
	if !strings.Contains(m.msg, "⟳ Legendary action (Dragon)") {
		t.Errorf("cue status after PC turn = %q", m.msg)
	}
	// Cancel via A prompt.
	press(m, "A")
	typeText(m, "rm legendary")
	press(m, "enter")
	if len(s.Encounter().Cues) != 0 {
		t.Errorf("A rm should cancel cue, left %v", s.Encounter().Cues)
	}
	// Add via A prompt.
	press(m, "A")
	typeText(m, "after each Lair pulse")
	press(m, "enter")
	if len(s.Encounter().Cues) != 1 || s.Encounter().Cues[0].Name != "Lair pulse" {
		t.Errorf("A after should add cue, got %v", s.Encounter().Cues)
	}

	// Milestone 26: damage reminder on Mira (who has Concentrating in fight()).
	runCmd(m, "dmg mira 24")
	if !strings.Contains(m.msg, "Mira: concentration save DC 12") {
		t.Errorf("damage reminder msg = %q", m.msg)
	}

	// Milestone 27: :pick changes nothing, moves selection to first pick.
	undoBefore, _ := s.UndoDepth()
	runCmd(m, "pick pcs 2")
	if !strings.Contains(m.msg, "🎲 Picked ") || !strings.Contains(m.msg, "(of 2)") {
		t.Errorf(":pick msg = %q", m.msg)
	}
	undoAfter, _ := s.UndoDepth()
	if undoAfter != undoBefore {
		t.Errorf(":pick should not add undo step: before=%d after=%d", undoBefore, undoAfter)
	}

	// Milestone 28: :ready display and trigger cue.
	runCmd(m, "ready thorin when g3 -- axe when it moves")
	if got := screen(m); !strings.Contains(got, "Readied → Goblin 3") {
		t.Errorf("table should show Readied → Goblin 3:\n%s", got)
	}
	// Advance until Goblin 3's turn starts.
	runCmd(m, "cue rm lair")
	for s.Encounter().Current != idOf(t, s, "Goblin 3") {
		press(m, "n")
	}
	if !strings.Contains(m.msg, "⚑ Thorin readied: axe when it moves") {
		t.Errorf("readied cue on Goblin 3's turn = %q", m.msg)
	}

	// Milestone 29: morale cue on Skeleton 1 & 2 (2 of 2 -> dropping 1 fires!).
	runCmd(m, "dmg skeleton 1 13")
	if !strings.Contains(m.msg, "⚑ Skeletons: 1 of 2 down") {
		t.Errorf("morale cue msg = %q", m.msg)
	}
	runCmd(m, "morale off")
	if !s.Encounter().MoraleOff {
		t.Error(":morale off didn't disable morale")
	}

	// Milestone 30: bookmarks :mark, :marks, :back.
	runCmd(m, "mark Before big hit")
	if !strings.Contains(m.msg, "🔖 Marked: Before big hit") {
		t.Errorf(":mark msg = %q", m.msg)
	}
	runCmd(m, "dmg thorin 10")
	runCmd(m, "marks")
	if !strings.Contains(m.msg, "🔖 Before big hit") {
		t.Errorf(":marks msg = %q", m.msg)
	}
	runCmd(m, "back")
	if !strings.Contains(m.msg, "↶ Back to 🔖 Before big hit (1 change)") {
		t.Errorf(":back msg = %q", m.msg)
	}
	if combatant(t, s, "Thorin").HP != 31 {
		t.Errorf("Thorin HP after :back = %d, want 31", combatant(t, s, "Thorin").HP)
	}
}

func TestReadiedUsed35eMovePrompt(t *testing.T) {
	s := newSession(t,
		func(e *combat.Encounter) ([]combat.Event, error) { return e.SetRuleset("3.5e") },
		add("Thorin", combat.PC, "18", 40),
		add("Goblin 1", combat.NPC, "12.4", 7),
		add("Goblin 2", combat.NPC, "12.3", 7),
		start,
	)
	m := sized(New(s, ""), 80, 24)
	runCmd(m, "ready thorin when goblin 2 -- swing")
	runCmd(m, "ready used thorin")
	got := screen(m)
	if !strings.Contains(got, "Move Thorin to just before Goblin 2 (12.31)?") {
		t.Fatalf("3.5e :ready used should offer move:\n%s", got)
	}
	press(m, "y")
	if gotInit := combatant(t, s, "Thorin").Initiative.String(); gotInit != "12.31" {
		t.Errorf("Thorin initiative after y = %s, want 12.31", gotInit)
	}
}

// When no initiative fits just before the trigger (here Goblin 1 is tied
// with it and sorts ahead), 3.5e :ready used says so instead of offering a
// move that would put Thorin ahead of both.
func TestReadiedUsed35eNoRoomNotice(t *testing.T) {
	s := newSession(t,
		func(e *combat.Encounter) ([]combat.Event, error) { return e.SetRuleset("3.5e") },
		add("Thorin", combat.PC, "18", 40),
		add("Goblin 1", combat.NPC, "12", 7),
		add("Goblin 2", combat.NPC, "12", 7),
		start,
	)
	m := sized(New(s, ""), 120, 24)
	runCmd(m, "ready thorin when goblin 2 -- swing")
	runCmd(m, "ready used thorin")
	if m.chain != nil {
		t.Fatalf("expected no move prompt, got one:\n%s", screen(m))
	}
	if !strings.Contains(m.msg, "no initiative fits just before Goblin 2") && !strings.Contains(m.msg, "No initiative fits just before Goblin 2") {
		t.Errorf("msg = %q, want the no-room notice", m.msg)
	}
	if gotInit := combatant(t, s, "Thorin").Initiative.String(); gotInit != "18" {
		t.Errorf("Thorin initiative = %s, want unchanged 18", gotInit)
	}
}
