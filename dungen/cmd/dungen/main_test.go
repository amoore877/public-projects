package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func call(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return code, o.String(), e.String()
}

func TestTextAndSeed(t *testing.T) {
	code, out, _ := call("--seed", "42")
	if code != 0 || !strings.HasPrefix(out, "dungen · seed 42 · 60×30 · 8 rooms") || !strings.Contains(out, "\nKey\n") {
		t.Fatalf("code %d\n%s", code, out)
	}
	_, again, _ := call("--seed", "42")
	if again != out {
		t.Error("same seed, different output")
	}
}

func TestRandomSeedIsPrinted(t *testing.T) {
	old := randomSeed
	randomSeed = func() uint64 { return 99 }
	t.Cleanup(func() { randomSeed = old })
	if _, out, _ := call("--rooms", "3", "--width", "30", "--height", "15"); !strings.HasPrefix(out, "dungen · seed 99 · 30×15 · 3 rooms") {
		t.Errorf("%s", out)
	}
}

func TestSVGToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.svg")
	code, out, errOut := call("--seed", "1", "--format", "svg", "-o", path)
	if code != 0 || out != "" || !strings.Contains(errOut, "→ "+path) {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "<svg") {
		t.Fatalf("%v %q", err, data[:min(20, len(data))])
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--seed", "abc"}, 2, "must be a whole number"},
		{[]string{"--seed", "42abc"}, 2, "must be a whole number"},
		{[]string{"--seed", "-1"}, 2, "must be a whole number"},
		{[]string{"--format", "png"}, 2, "use text, svg or json"},
		{[]string{"--entrance", "roof"}, 2, "use edge, room:N"},
		{[]string{"--ways", "portal"}, 2, "unknown kind \"portal\""},
		{[]string{"--size", "huge"}, 2, "use small, medium or large"},
		{[]string{"--aspect", "round"}, 2, "use any, square, wide, tall"},
		{[]string{"--winding", "2"}, 2, "winding 2: must be 0 to 1"},
		{[]string{"--connect", "3"}, 2, "connect 3: must be 0 to 1"},
		{[]string{"--connect", "-1"}, 2, "connect -1: must be 0 to 1"},
		{[]string{"--fill", "NaN"}, 2, "fill NaN: must be 0 to 1"},
		{[]string{"--layout", "saffron-city", "--winding", "0.5"}, 2, "saffron-city has no corridors"},
		{[]string{"--one-way", "0.5"}, 2, "one-way is for --layout saffron-city"},
		{[]string{"--layout", "maze"}, 2, "use rooms or saffron-city"},
		{[]string{"--shape", "blob"}, 2, "use rect, circle"},
		{[]string{"--strict", "0.5"}, 2, "strict is for --shape"},
		{[]string{"--symmetry", "rot4"}, 2, "rot4 needs a square map"},
		{[]string{"--scale", "-1"}, 2, "can't be negative"},
		{[]string{"extra"}, 2, "unexpected argument"},
		{[]string{"--nope"}, 2, "flag provided but not defined"},
		{[]string{"--rooms", "200"}, 2, "rooms 200"},
		{[]string{"--seed", "1", "-o", filepath.Join(t.TempDir(), "no", "such", "dir.txt")}, 1, "no such file"},
		// Bad values are usage errors (2); a map that won't fit is a failure (1).
		{[]string{"--rooms", "0"}, 2, "rooms 0: must be 1 to 99"},
		{[]string{"--width", "12", "--height", "12", "--rooms", "60"}, 1, "not enough space"},
	} {
		code, _, errOut := call(tc.args...)
		if code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: code %d, stderr %q; want %d and %q", tc.args, code, errOut, tc.code, tc.want)
		}
	}
	if code, _, errOut := call("-h"); code != 0 || !strings.Contains(errOut, "usage: dungen") {
		t.Errorf("-h: %d %q", code, errOut)
	}
	if code, _, errOut := call("help"); code != 0 || !strings.Contains(errOut, "usage: dungen") || strings.Contains(errOut, "(default unset) (default -1)") {
		t.Errorf("help: %d %q", code, errOut)
	}
}

// The command line printed under the key makes the same map again, whatever
// was left to defaults or a random seed.
func TestPrintedCommandReproducesMap(t *testing.T) {
	old := randomSeed
	randomSeed = func() uint64 { return 4242 }
	t.Cleanup(func() { randomSeed = old })
	for _, args := range [][]string{
		{},
		{"--rooms", "3", "--width", "30", "--height", "15", "--loops", "-1", "--scale", "0"},
		{"--rooms", "14", "--width", "90", "--height", "40", "--min", "4", "--max", "7"},
		{"--size", "large", "--rooms", "5", "--hub", "0.8", "--hub-from", "back", "--aspect", "1.5"},
		{"--size", "small", "--rooms", "12", "--fill", "0.3", "--aspect", "tall"},
		{"--winding", "0.9", "--merge", "0.1", "--deadends", "5", "--rooms", "9"},
		{"--connect", "0.6", "--shortcuts", "2", "--service", "0.5", "--rooms", "14", "--width", "80", "--height", "34"},
		{"--layout", "saffron-city", "--one-way", "0.4", "--trap-pads", "2", "--rooms", "12", "--width", "80", "--height", "34", "--ways", "stairs-down"},
		{"--layout", "saffron-city", "--entrance", "teleport", "--connect", "0"},
		{"--shape", "octagon", "--strict", "0.6", "--rooms", "12", "--width", "70", "--height", "34", "--hub", "0.7"},
		{"--symmetry", "quad", "--rooms", "9", "--width", "70", "--height", "40", "--deadends", "2"},
		{"--symmetry", "mirror-x", "--strict", "0.4", "--shape", "hexagon", "--rooms", "8"},
		{"--layout", "saffron-city", "--shape", "poly:5", "--rooms", "9", "--width", "60", "--height", "34"},
		{"--ways", "edge:2,stairs-down,teleport,trapdoor", "--entrance", "shaft", "--hub", "0.5", "--rooms", "12", "--width", "80", "--height", "34"},
	} {
		_, out, _ := call(args...)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, "dungen --seed 4242 ") && !strings.HasPrefix(last, "dungen --layout saffron-city --seed 4242 ") {
			t.Fatalf("no command line at the end:\n%s", out)
		}
		randomSeed = func() uint64 { return 1 } // the printed seed must win
		_, again, _ := call(strings.Fields(last)[1:]...)
		randomSeed = func() uint64 { return 4242 }
		if again != out {
			t.Errorf("%v: printed command %q gives a different map", args, last)
		}
	}
}

// A map saved as JSON renders the same as the map it came from, with notes
// added by hand, a different scale, and depth.
func TestJSONAndRender(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	if code, _, errOut := call("--seed", "42", "--format", "json", "-o", path); code != 0 {
		t.Fatalf("json: %d %s", code, errOut)
	}
	_, want, _ := call("--seed", "42")
	code, got, errOut := call("render", path)
	if code != 0 || got != want {
		t.Fatalf("render differs (code %d, %s):\n%s\nwant\n%s", code, errOut, got, want)
	}
	data, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(data), `"note": ""`, `"note": "Collapsed chapel"`, 1)), 0o644)
	_, got, _ = call("render", "--scale", "10", "--depth", path)
	if !strings.Contains(got, "1. 40×90 ft") || !strings.Contains(got, ": Collapsed chapel") || !strings.Contains(got, "depth ") {
		t.Errorf("render with flags:\n%s", got)
	}
	if _, svg, _ := call("render", "--format", "svg", path); !strings.HasPrefix(svg, "<svg") {
		t.Error("render svg")
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"render"}, 2, "give one map file"},
		{[]string{"render", "--format", "gif", path}, 2, "use text, svg or json"},
		{[]string{"render", "--scale", "-2", path}, 2, "can't be negative"},
		{[]string{"render", "--nope"}, 2, "not defined"},
		{[]string{"render", filepath.Join(dir, "missing.json")}, 1, "no such file"},
		{[]string{"render", "main_test.go"}, 1, "not a dungen map"},
	} {
		code, _, errOut := call(tc.args...)
		if code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q", tc.args, code, errOut)
		}
	}
	if code, _, errOut := call("render", "-h"); code != 0 || !strings.Contains(errOut, "usage: dungen render") {
		t.Errorf("render -h: %d %q", code, errOut)
	}
}

func TestEntranceRoomFlag(t *testing.T) {
	_, out, _ := call("--seed", "42", "--entrance", "room:4", "--depth")
	if !strings.Contains(out, "4. ") || !strings.Contains(out, "· entrance ·") || strings.Contains(out, "outside") {
		t.Errorf("%s", out)
	}
}

func TestServe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	call("--seed", "3", "--format", "json", "-o", path)
	old := serveHTTP
	t.Cleanup(func() { serveHTTP = old })
	var got http.Handler
	serveHTTP = func(ln net.Listener, h http.Handler) error {
		got = h
		if !strings.HasPrefix(ln.Addr().String(), "127.0.0.1:") {
			t.Errorf("listening on %s", ln.Addr())
		}
		ln.Close()
		return nil
	}
	code, out, errOut := call("serve", "--port", "0", path)
	if code != 0 || got == nil || !strings.Contains(out, "Editing "+path+" at http://127.0.0.1:") {
		t.Fatalf("serve: %d %q %q", code, out, errOut)
	}
	// The port may follow the file too (G32).
	got = nil
	if code, out, errOut := call("serve", path, "--port", "0"); code != 0 || got == nil || !strings.Contains(out, "Editing "+path) {
		t.Fatalf("serve FILE --port: %d %q %q", code, out, errOut)
	}
	serveHTTP = func(ln net.Listener, h http.Handler) error { ln.Close(); return errors.New("boom") }
	if code, _, errOut := call("serve", "--port", "0", path); code != 1 || !strings.Contains(errOut, "boom") {
		t.Errorf("serve error: %d %q", code, errOut)
	}
	// A port already taken.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if code, _, errOut := call("serve", "--port", port, path); code != 1 || !strings.Contains(errOut, "address already in use") || !strings.Contains(errOut, "--port 0 picks any free port") {
		t.Errorf("busy port: %d %q", code, errOut)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"serve"}, 2, "give one map file"},
		{[]string{"serve", "--port", "70000", path}, 2, "must be 0 to 65535"},
		{[]string{"serve", filepath.Join(dir, "no-dir", "none.json")}, 1, "no such file"}, // a new name is made, but not in a missing folder
		{[]string{"serve", "--nope"}, 2, "not defined"},
	} {
		if code, _, errOut := call(tc.args...); code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q", tc.args, code, errOut)
		}
	}
}

func TestEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	call("--seed", "3", "--format", "json", "-o", path)
	old := runTUI
	t.Cleanup(func() { runTUI = old })
	var got tea.Model
	runTUI = func(m tea.Model) error { got = m; return nil }
	if code, _, errOut := call("edit", path); code != 0 || got == nil {
		t.Fatalf("edit: %d %q", code, errOut)
	}
	runTUI = func(tea.Model) error { return errors.New("no terminal") }
	if code, _, errOut := call("edit", path); code != 1 || !strings.Contains(errOut, "no terminal") {
		t.Errorf("edit error: %d %q", code, errOut)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"edit"}, 2, "give one map file"},
		{[]string{"edit", filepath.Join(dir, "no-dir", "none.json")}, 1, "no such file"}, // a new name is made, but not in a missing folder
		{[]string{"edit", "--nope"}, 2, "not defined"},
		{[]string{"edit", "-h"}, 0, "dungen edit FILE.json"},
	} {
		if code, _, errOut := call(tc.args...); code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: %d %q", tc.args, code, errOut)
		}
	}
}
