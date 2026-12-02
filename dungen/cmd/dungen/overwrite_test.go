package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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

// Without --format, -o's extension picks the format; a --format that
// contradicts a known extension is refused (G31).
func TestFormatFromExtension(t *testing.T) {
	dir := t.TempDir()
	for name, prefix := range map[string]string{"a.svg": "<svg", "a.JSON": "{", "a.txt": "dungen · seed 1", "a.map": "dungen · seed 1"} {
		path := filepath.Join(dir, name)
		if code, _, e := call("--seed", "1", "-o", path); code != 0 {
			t.Fatalf("%s: %s", name, e)
		}
		if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), prefix) {
			t.Errorf("%s starts %q, want %q", name, data[:min(12, len(data))], prefix)
		}
	}
	code, _, e := call("--seed", "1", "--format", "text", "-o", filepath.Join(dir, "b.svg"))
	if code != 2 || !strings.Contains(e, "b.svg ends in .svg but --format is text") {
		t.Errorf("conflict: code %d %s", code, e)
	}
	if code, _, _ := call("--seed", "1", "--format", "svg", "-o", filepath.Join(dir, "c.svg")); code != 0 {
		t.Error("an agreeing --format should be fine")
	}
	// render follows the same rule, and stdout stays text by default.
	if code, _, e := call("render", "-o", filepath.Join(dir, "r.svg"), filepath.Join(dir, "a.JSON")); code != 0 {
		t.Fatalf("render: %s", e)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "r.svg")); !strings.HasPrefix(string(data), "<svg") {
		t.Error("render -o r.svg wasn't SVG")
	}
	if _, out, _ := call("--seed", "1"); !strings.HasPrefix(out, "dungen · seed 1") {
		t.Error("stdout default should be text")
	}
}

// Flags may come after the file name (G32).
func TestFlagsAfterFile(t *testing.T) {
	dir := t.TempDir()
	m := filepath.Join(dir, "m.json")
	call("--seed", "2", "-o", m)
	svg := filepath.Join(dir, "m.svg")
	if code, _, e := call("render", m, "--format", "svg", "-o", svg); code != 0 {
		t.Fatalf("render FILE flags: %s", e)
	}
	if data, _ := os.ReadFile(svg); !strings.HasPrefix(string(data), "<svg") {
		t.Error("not SVG")
	}
	if code, _, e := call("render", m, "extra.json"); code != 2 || !strings.Contains(e, "give one map file") {
		t.Errorf("two files: code %d %s", code, e)
	}
	if code, _, e := call("--seed", "2", "stray"); code != 2 || !strings.Contains(e, `unexpected argument "stray"`) {
		t.Errorf("stray: code %d %s", code, e)
	}
}

// edit and serve make a missing file from the generate flags and open it;
// generate flags with an existing file are refused (G36).
func TestEditMakesMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crypt.json")
	old := runTUI
	t.Cleanup(func() { runTUI = old })
	opened := false
	runTUI = func(m tea.Model) error { opened = true; return nil }
	code, _, e := call("edit", path, "--style", "crypt", "--seed", "4")
	if code != 0 || !opened || !strings.Contains(e, "Made "+path+": dungen --seed 4") {
		t.Fatalf("edit new: %d %q", code, e)
	}
	_, want, _ := call("--style", "crypt", "--seed", "4", "--format", "json")
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Error("the made file differs from generating with the same flags")
	}
	code, _, e = call("edit", path, "--seed", "5")
	if code != 2 || !strings.Contains(e, "crypt.json exists; --seed only make a new file") {
		t.Errorf("flags with an existing file: %d %q", code, e)
	}
	// serve makes one too, with a random seed and no flags at all.
	oldServe := serveHTTP
	t.Cleanup(func() { serveHTTP = oldServe })
	serveHTTP = func(ln net.Listener, h http.Handler) error { ln.Close(); return nil }
	fresh := filepath.Join(dir, "fresh.json")
	if code, _, e := call("serve", "--port", "0", fresh); code != 0 || !strings.Contains(e, "Made "+fresh) {
		t.Fatalf("serve new: %d %q", code, e)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error(err)
	}
}

// A roll printed to a terminal ends with how to keep it; files, JSON and
// non-terminals get no hint (G37).
func TestSaveHint(t *testing.T) {
	old := isTerminal
	t.Cleanup(func() { isTerminal = old })
	isTerminal = func(io.Writer) bool { return true }
	_, out, e := call("--seed", "7")
	if !strings.Contains(e, "keep it: dungen --seed 7 ") || !strings.Contains(e, " -o map.json") || strings.Contains(out, "keep it") {
		t.Errorf("hint missing or on stdout: %q", e)
	}
	if _, _, e := call("--seed", "7", "--format", "json"); strings.Contains(e, "keep it") {
		t.Error("no hint for JSON")
	}
	if _, _, e := call("--seed", "7", "-o", filepath.Join(t.TempDir(), "m.txt")); strings.Contains(e, "keep it") {
		t.Error("no hint when already saved with -o")
	}
	isTerminal = old
	if _, _, e := call("--seed", "7"); strings.Contains(e, "keep it") {
		t.Error("no hint when stderr isn't a terminal")
	}
}
