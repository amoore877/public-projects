package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{[]string{"--format", "png"}, 2, "use text or svg"},
		{[]string{"--scale", "-1"}, 2, "can't be negative"},
		{[]string{"extra"}, 2, "unexpected argument"},
		{[]string{"--nope"}, 2, "flag provided but not defined"},
		{[]string{"--rooms", "200"}, 1, "rooms 200"},
		{[]string{"--seed", "1", "-o", filepath.Join(t.TempDir(), "no", "such", "dir.txt")}, 1, "no such file"},
	} {
		code, _, errOut := call(tc.args...)
		if code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: code %d, stderr %q; want %d and %q", tc.args, code, errOut, tc.code, tc.want)
		}
	}
	if code, _, errOut := call("-h"); code != 0 || !strings.Contains(errOut, "usage: dungen") {
		t.Errorf("-h: %d %q", code, errOut)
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
	} {
		_, out, _ := call(args...)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, "dungen --seed 4242 ") {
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
