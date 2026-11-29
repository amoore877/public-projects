package edit

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

func newSession(t *testing.T) *Session {
	t.Helper()
	d, err := dungeon.Generate(dungeon.Options{Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	return New(d, 5, filepath.Join(t.TempDir(), "map.json"))
}

func TestUndoRedo(t *testing.T) {
	s := newSession(t)
	if s.CanUndo() || s.Undo() != ErrNothing || s.Redo() == nil {
		t.Fatal("a new session has history")
	}
	start := s.Map.Clone()
	if err := s.Apply(dungeon.Edit{Op: "note", Room: 1, Note: "Shrine"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(dungeon.Edit{Op: "note", Room: 99}); err == nil || s.Map.Rooms[0].Note != "Shrine" {
		t.Fatal("refused edit")
	}
	if err := s.Undo(); err != nil || !reflect.DeepEqual(s.Map, start) || !s.CanRedo() {
		t.Fatalf("undo: %v", err)
	}
	if err := s.Redo(); err != nil || s.Map.Rooms[0].Note != "Shrine" || len(s.Map.Edits) != 1 {
		t.Fatalf("redo: %v", err)
	}
	s.Undo()
	s.Apply(dungeon.Edit{Op: "note", Room: 2, Note: "x"})
	if s.CanRedo() {
		t.Error("a new edit should clear redo")
	}
	for i := range MaxUndo + 20 {
		s.Apply(dungeon.Edit{Op: "note", Room: 1, Note: strings.Repeat("a", i)})
	}
	n := 0
	for s.Undo() == nil {
		n++
	}
	if n != MaxUndo {
		t.Errorf("%d undo steps, want %d", n, MaxUndo)
	}
}

func TestSaveAndOpen(t *testing.T) {
	s := newSession(t)
	if !s.Dirty() {
		t.Error("a new map should be unsaved")
	}
	s.Apply(dungeon.Edit{Op: "note", Room: 3, Note: "Well"})
	if err := s.Save(); err != nil || s.Dirty() {
		t.Fatalf("save: %v", err)
	}
	info, _ := os.Stat(s.Path)
	if info.Mode().Perm() != 0o644 {
		t.Errorf("saved with mode %v", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(s.Path))
	if len(entries) != 1 {
		t.Errorf("left %d files behind", len(entries))
	}
	o, err := Open(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	if o.Map.Rooms[2].Note != "Well" || o.Scale != 5 || len(o.Map.Edits) != 1 || o.Dirty() {
		t.Errorf("reopened %+v", o.Map.Rooms[2])
	}
	if _, err := Open(filepath.Join(t.TempDir(), "none.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte("{"), 0o644)
	if _, err := Open(bad); !errors.Is(err, dungeon.ErrBadFile) {
		t.Errorf("bad file: %v", err)
	}
	s.Path = t.TempDir() // a directory: the rename over it fails
	if err := s.Save(); err == nil {
		t.Error("saved over a directory")
	}
	s.Path = filepath.Join(t.TempDir(), "no", "dir.json")
	if err := s.Save(); err == nil {
		t.Error("saved into a missing directory")
	}
}

func TestApplyAll(t *testing.T) {
	s := newSession(t)
	made, refused := s.ApplyAll([]dungeon.Edit{{Op: "note", Room: 1, Note: "a"}, {Op: "note", Room: 99}, {Op: "note", Room: 2, Note: "b"}})
	if made != 2 || len(refused) != 1 || !s.CanUndo() {
		t.Fatalf("made %d, refused %v", made, refused)
	}
	s.Undo()
	if s.Map.Rooms[0].Note != "" || s.Map.Rooms[1].Note != "" || s.CanUndo() {
		t.Error("a batch should undo in one step")
	}
	if made, _ := s.ApplyAll([]dungeon.Edit{{Op: "note", Room: 99}}); made != 0 || s.CanUndo() {
		t.Error("an all-refused batch made an undo step")
	}
}
