package session

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// Undo then Redo puts bookmarks back where they were, so :back still finds
// them and the next change doesn't throw them away with the redo stack.
func TestBookmarkSurvivesUndoRedo(t *testing.T) {
	dir := t.TempDir()
	s, _, err := Open(Config{StatePath: filepath.Join(dir, "state.json"), LogPath: filepath.Join(dir, "log.md"), Clock: newClock().Now})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	hit := func(n int) func(e *combat.Encounter) ([]combat.Event, error) {
		return func(e *combat.Encounter) ([]combat.Event, error) { return e.Damage(e.Combatants[0].ID, n) }
	}
	hp := func() int { return s.Encounter().Combatants[0].HP }

	apply(t, s, addOp("Thorin", 18, 40))
	apply(t, s, hit(5))
	if _, err := s.Mark("After hit"); err != nil {
		t.Fatal(err)
	}

	// u, U: the bookmark comes back on top.
	if _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := s.Marks(); !slices.Equal(got, []string{"After hit"}) {
		t.Fatalf("Marks after undo/redo = %v, want [After hit]", got)
	}
	if u, r := s.UndoDepth(); u != 2 || r != 0 {
		t.Errorf("UndoDepth = %d, %d; want 2, 0", u, r)
	}

	// Two bookmarks and two undos: each comes back above its own step.
	if _, err := s.Mark("Second"); err != nil {
		t.Fatal(err)
	}
	apply(t, s, hit(3))
	if _, err := s.Mark("Third"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.Undo(); err != nil {
			t.Fatal(err)
		}
	}
	if hp() != 40 {
		t.Fatalf("HP after two undos = %d, want 40", hp())
	}
	if got := s.Marks(); len(got) != 0 {
		t.Errorf("Marks with both steps undone = %v, want none", got)
	}
	if _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := s.Marks(); !slices.Equal(got, []string{"Second", "After hit"}) {
		t.Errorf("Marks after one redo = %v, want [Second After hit]", got)
	}
	if _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := s.Marks(); !slices.Equal(got, []string{"Third", "Second", "After hit"}) {
		t.Errorf("Marks after two redos = %v, want [Third Second After hit]", got)
	}

	// A new change keeps them all, and :back still steps to the latest one.
	apply(t, s, hit(1))
	if got := s.Marks(); len(got) != 3 {
		t.Errorf("Marks after a new change = %v, want 3", got)
	}
	label, n, _, err := s.Back("")
	if err != nil || label != "Third" || n != 1 || hp() != 32 {
		t.Errorf("Back = %q, %d, %v, HP %d; want Third, 1, nil, HP 32", label, n, err, hp())
	}

	// :back, u, U also keeps the bookmark.
	if _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := s.Marks(); !slices.Equal(got, []string{"Third", "Second", "After hit"}) {
		t.Errorf("Marks after back, undo, redo = %v", got)
	}
}
