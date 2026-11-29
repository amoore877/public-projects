package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestBookmarks(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "log.md")
	s, _, err := Open(Config{StatePath: filepath.Join(dir, "state.json"), LogPath: logPath, Clock: newClock().Now})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Empty label refused.
	if _, err := s.Mark("   "); err == nil {
		t.Error("expected error for blank bookmark label")
	}
	if _, _, _, err := s.Back(""); err == nil {
		t.Error("expected error when no bookmarks exist")
	}

	apply(t, s, addOp("Thorin", 18, 40))
	apply(t, s, addOp("Goblin", 12, 7))
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.Start() })

	if _, err := s.Mark("Round 1 start"); err != nil {
		t.Fatalf("Mark 1: %v", err)
	}
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[0].ID, 5) })

	if _, err := s.Mark("Before fireball"); err != nil {
		t.Fatalf("Mark 2: %v", err)
	}
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[0].ID, 10) })
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[1].ID, 7) })

	marks := s.Marks()
	if len(marks) != 2 || marks[0] != "Before fireball" || marks[1] != "Round 1 start" {
		t.Fatalf("Marks = %v, want [Before fireball, Round 1 start]", marks)
	}

	// :back restores to "Before fireball" (2 changes undone) and keeps the bookmark.
	label, n, _, err := s.Back("")
	if err != nil {
		t.Fatalf("Back 1: %v", err)
	}
	if label != "Before fireball" || n != 2 {
		t.Errorf("Back 1 = (%q, %d), want (Before fireball, 2)", label, n)
	}
	if s.Encounter().Combatants[0].HP != 35 || s.Encounter().Combatants[1].HP != 7 {
		t.Errorf("HP after Back 1: %d, %d; want 35, 7", s.Encounter().Combatants[0].HP, s.Encounter().Combatants[1].HP)
	}

	// Redo steps forward one change at a time.
	if _, err := s.Redo(); err != nil {
		t.Fatalf("Redo 1: %v", err)
	}
	if s.Encounter().Combatants[0].HP != 25 || s.Encounter().Combatants[1].HP != 7 {
		t.Errorf("HP after Redo 1: %d, %d; want 25, 7", s.Encounter().Combatants[0].HP, s.Encounter().Combatants[1].HP)
	}

	// Prefix :back matches "Round 1 start" and skips over "Before fireball".
	label, n, _, err = s.Back("round")
	if err != nil {
		t.Fatalf("Back prefix: %v", err)
	}
	if label != "Round 1 start" || n != 2 {
		t.Errorf("Back prefix = (%q, %d), want (Round 1 start, 2)", label, n)
	}
	if s.Encounter().Combatants[0].HP != 40 {
		t.Errorf("HP after Back prefix: %d, want 40", s.Encounter().Combatants[0].HP)
	}

	// Already at oldest bookmark -> refuses further :back.
	if _, _, _, err := s.Back(""); err == nil {
		t.Error("expected error when already at oldest bookmark")
	}

	// Redo steps back over the intermediate bookmark cleanly.
	if _, err := s.Redo(); err != nil {
		t.Fatalf("Redo after prefix back: %v", err)
	}
	if s.Encounter().Combatants[0].HP != 35 {
		t.Errorf("HP after Redo: %d, want 35", s.Encounter().Combatants[0].HP)
	}
	if _, err := s.Redo(); err != nil {
		t.Fatalf("Redo over bookmark: %v", err)
	}
	if s.Encounter().Combatants[0].HP != 25 {
		t.Errorf("HP after Redo over bookmark: %d, want 25", s.Encounter().Combatants[0].HP)
	}

	// Repeated :back with no args walks back to "Before fireball", then "Round 1 start".
	if label, _, _, err = s.Back(""); err != nil || label != "Before fireball" {
		t.Fatalf("Back to latest = (%q, %v)", label, err)
	}
	if label, _, _, err = s.Back(""); err != nil || label != "Round 1 start" {
		t.Fatalf("second Back to earlier = (%q, %v)", label, err)
	}

	// Verify log headings and back entries.
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logStr := string(raw)
	for _, want := range []string{"### 🔖 Round 1 start", "### 🔖 Before fireball", "↶ Back to 🔖 Before fireball (2 changes)", "↶ Back to 🔖 Round 1 start (2 changes)"} {
		if !strings.Contains(logStr, want) {
			t.Errorf("log missing %q:\n%s", want, logStr)
		}
	}

	// Dropping off the 100-step cap removes old bookmarks.
	for range UndoLimit + 5 {
		apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.SetTempHP(e.Combatants[0].ID, 1) })
	}
	if len(s.Marks()) != 0 {
		t.Errorf("marks should have fallen off 100-step cap: %v", s.Marks())
	}
	if _, _, _, err := s.Back(""); err == nil {
		t.Error("expected error after bookmark fell off cap")
	}
}

func TestSessionMoraleCuesReminders(t *testing.T) {
	dir := t.TempDir()
	s, _, err := Open(Config{StatePath: filepath.Join(dir, "state.json"), LogPath: filepath.Join(dir, "log.md"), Clock: newClock().Now})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.Add(combat.CombatantSpec{Name: "Mira", Kind: combat.PC, Initiative: combat.InitiativeFromInt(18), MaxHP: 30})
		return evs, err
	})
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.AddGroup(combat.GroupSpec{
			CombatantSpec: combat.CombatantSpec{Name: "Goblin", Kind: combat.NPC, Initiative: combat.InitiativeFromInt(12), MaxHP: 7},
			Count:         2,
		})
		return evs, err
	})
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.AddCondition(e.Combatants[0].ID, "Concentrating", nil, "")
		return evs, err
	})
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.AddCue("Legendary action", combat.CueAfterPCs)
		return evs, err
	})
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) { return e.Start() })

	// Damage Mira -> concentration reminder.
	out, err := s.Apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[0].ID, 24) })
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Reminders) != 1 || out.Reminders[0] != "Mira: concentration save DC 12" {
		t.Errorf("Reminders = %v", out.Reminders)
	}

	// Next leaves Mira (PC) -> fires after-PCs cue.
	out, err = s.Apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.Next() })
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Cues) != 1 {
		t.Errorf("expected 1 cue after Mira, got %v", out.Cues)
	}

	// Drop 1 of 2 goblins -> fires MoraleNoted; undo restores MoraleNoted.
	out, err = s.Apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[1].ID, 7) })
	if err != nil {
		t.Fatal(err)
	}
	foundMorale := false
	for _, ev := range out.Events {
		if mn, ok := ev.(combat.MoraleNoted); ok && mn.Group == "Goblin" && mn.Down == 1 && mn.Total == 2 {
			foundMorale = true
		}
	}
	if !foundMorale {
		t.Errorf("expected MoraleNoted in events, got %#v", out.Events)
	}
	if _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if len(s.Encounter().MoraleNoted) != 0 {
		t.Errorf("Undo should restore MoraleNoted, got %v", s.Encounter().MoraleNoted)
	}
}
