package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
)

// -o won't replace a map that has notes or edits unless --force is given;
// unedited maps and other files are replaced as before (G30).
func TestOutputProtectsEditedMaps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "m.json")
	if code, _, e := call("--seed", "3", "--format", "json", "-o", path); code != 0 {
		t.Fatal(e)
	}
	// An unedited map is just replaced.
	if code, _, e := call("--seed", "4", "--format", "json", "-o", path); code != 0 {
		t.Fatalf("unedited map: %s", e)
	}
	s, err := edit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(dungeon.Edit{Op: "note", Room: 1, Note: "Ghoul pantry"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	code, _, e := call("--seed", "5", "--format", "json", "-o", path)
	if code != 1 || !strings.Contains(e, "m.json has 1 note; --force replaces it") {
		t.Fatalf("code %d: %s", code, e)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("the edited map was changed")
	}
	// render -o is protected the same way.
	if code, _, _ := call("render", "--format", "json", "-o", path, path); code != 1 {
		t.Errorf("render -o over an edited map: code %d", code)
	}
	if code, _, e := call("--seed", "5", "--format", "json", "--force", "-o", path); code != 0 {
		t.Fatalf("--force: %s", e)
	}
	// A non-map file is replaced without fuss.
	svg := filepath.Join(dir, "m.svg")
	os.WriteFile(svg, []byte("<svg/>"), 0o644)
	if code, _, e := call("--seed", "5", "--format", "svg", "-o", svg); code != 0 {
		t.Fatalf("svg: %s", e)
	}
}

func TestEditedMapCounts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "m.json")
	call("--seed", "3", "--format", "json", "-o", path)
	s, _ := edit.Open(path)
	s.Apply(dungeon.Edit{Op: "note", Room: 1, Note: "a"})
	s.Apply(dungeon.Edit{Op: "note", Room: 2, Note: "b"})
	s.Apply(dungeon.Edit{Op: "delete-room", Room: 3})
	s.Save()
	if got := editedMap(path); got != "2 notes and 1 edit" {
		t.Errorf("editedMap = %q", got)
	}
	if got := editedMap(filepath.Join(dir, "missing.json")); got != "" {
		t.Errorf("missing file = %q", got)
	}
}
