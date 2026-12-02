package dungeon

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// A real version 1 file, written by the milestone-2 build (79ee4e9), has no
// winding or merge. Loading it must give options Command can print, and it
// must save and load again.
func TestLoadRealVersion1File(t *testing.T) {
	data, err := os.ReadFile("testdata/v1-79ee4e9.json")
	if err != nil {
		t.Fatal(err)
	}
	d, scale, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	cmd := d.Command(scale)
	for _, want := range []string{"--seed 42 ", "--winding 0.2 ", "--merge 0.8 ", "--aspect any ", "--hub-from center"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command %q lacks %q", cmd, want)
		}
	}
	out, err := Marshal(d, scale)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := Load(out)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if again.Command(scale) != cmd {
		t.Errorf("command changed on reload:\n%s\n%s", again.Command(scale), cmd)
	}
	if again2, _ := Marshal(again, scale); string(again2) != string(out) {
		t.Error("second save differs from the first")
	}
}

// Hand-made files may leave out strict (with a shape or symmetry), or
// connect and one-way (saffron-city). Command must not panic on them.
func TestLoadFillsMissingPointerOptions(t *testing.T) {
	for name, o := range map[string]Options{
		"symmetry":     {Seed: 4, Symmetry: "mirror-y", Rooms: 6},
		"shape":        {Seed: 4, Shape: "circle", Rooms: 6},
		"saffron-city": {Seed: 4, Layout: Saffron, Rooms: 6},
		"rooms":        {Seed: 4},
	} {
		d := gen(t, o)
		data, _ := Marshal(d, 5)
		var f map[string]any
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(err)
		}
		opts := f["options"].(map[string]any)
		for _, k := range []string{"strict", "connect", "oneWay", "winding", "merge", "aspect", "hubFrom"} {
			delete(opts, k)
		}
		stripped, _ := json.Marshal(f)
		back, scale, err := Load(stripped)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s: Command panicked: %v", name, r)
				}
			}()
			if got, want := back.Command(scale), d.Command(5); got != want {
				t.Errorf("%s: command\n%s\nwant\n%s", name, got, want)
			}
		}()
	}
}
