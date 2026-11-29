package dungeon

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Marshal then Load gives back the same map, doors, depths, entrance and
// notes.
func TestFileRoundTrip(t *testing.T) {
	for _, o := range []Options{{Seed: 42}, {Seed: 5, Rooms: 14, Width: 90, Height: 40, Entrance: "room:7"}, {Seed: 8, Width: 80, Height: 34, Rooms: 14, Shortcuts: 2, Service: 0.5, Connect: Float(0.4)}, {Seed: 8, Width: 80, Height: 34, Rooms: 14, Ways: "edge:2,stairs-down,teleport,trapdoor", Entrance: "room:3:ladder"}} {
		d := gen(t, o)
		d.Rooms[1].Note = "Goblin barracks"
		data, err := Marshal(d, 10)
		if err != nil {
			t.Fatal(err)
		}
		back, scale, err := Load(data)
		if err != nil {
			t.Fatal(err)
		}
		if scale != 10 || back.Entrance != d.Entrance || !reflect.DeepEqual(back.Opts, d.Opts) || back.Seed != d.Seed {
			t.Errorf("scale %d entrance %d opts %+v", scale, back.Entrance, back.Opts)
		}
		if !reflect.DeepEqual(back.Cells, d.Cells) || !reflect.DeepEqual(back.Rooms, d.Rooms) {
			t.Errorf("seed %d: map or rooms changed in the round trip", o.Seed)
		}
		if !strings.Contains(string(data), `"command": "dungen --seed`) {
			t.Error("file lacks the command")
		}
	}
}

func TestLoadRefusals(t *testing.T) {
	good, err := Marshal(gen(t, Options{Seed: 1, Width: 20, Height: 12, Rooms: 2}), 5)
	if err != nil {
		t.Fatal(err)
	}
	s := string(good)
	for want, data := range map[string]string{
		"not a dungen map":     "{",
		"unknown field":        `{"version":1,"extra":1}`,
		"missing version":      `{"map":["."]}`,
		"newer than":           strings.Replace(s, `"version": 4`, `"version": 9`, 1),
		"map has 0 rows":       `{"version":1}`,
		"no rooms":             `{"version":1,"map":["   "]}`,
		"entrance 0":           regexp.MustCompile(`\n  "entrance": \d+`).ReplaceAllString(s, "\n  \"entrance\": 0"),
		"scale -1":             strings.Replace(s, `"scale": 5`, `"scale": -1`, 1),
		"row 2 is":             strings.Replace(s, `"map": [`+"\n"+`    "`, `"map": [`+"\n"+`    " `, 1),
		"is listed as number":  strings.Replace(s, `"num": 2`, `"num": 5`, 1),
		"don't fit on the map": strings.Replace(s, `"x": `, `"x": 99`, 1),
		"has 'Z'":              strings.Replace(s, `"map": [`+"\n"+`    "`, `"map": [`+"\n"+`    "Z`, 1),
		"map is 0 wide":        `{"version":1,"map":[""],"rooms":[{}],"entrance":1}`,
		"on its floor":         `{"version":1,"map":["WWWW","W##W","WWWW"],"rooms":[{"num":1,"x":1,"y":1,"w":2,"h":1}],"entrance":1}`,
	} {
		_, _, err := Load([]byte(data))
		if !errors.Is(err, ErrBadFile) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A version 1 file (no ways) loads with its entrance as way A: an edge way
// where its corridor meets the edge, or a marked room.
func TestLoadVersion1(t *testing.T) {
	for _, o := range []Options{{Seed: 42}, {Seed: 42, Entrance: "room:3"}} {
		d := gen(t, o)
		data, _ := Marshal(d, 5)
		s := strings.Replace(string(data), `"version": 4`, `"version": 1`, 1)
		s = s[:strings.Index(s, `,
  "ways"`)] + "\n}\n"
		back, _, err := Load([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back.Ways, d.Ways) || !reflect.DeepEqual(back.Rooms, d.Rooms) {
			t.Errorf("%s: ways %+v, want %+v", o.Entrance, back.Ways, d.Ways)
		}
	}
}

func TestLoadRefusesBadWays(t *testing.T) {
	d := gen(t, Options{Seed: 3, Ways: "edge,stairs-down,teleport"})
	data, _ := Marshal(d, 5)
	for want, edit := range map[string]func(f *File){
		"first way must be":      func(f *File) { f.Ways[0].Main = false },
		"repeated label":         func(f *File) { f.Ways[1].Label = "A" },
		"unknown kind":           func(f *File) { f.Ways[1].Kind = "portal" },
		"which doesn't exist":    func(f *File) { f.Ways[1].Room = 99 },
		"second main":            func(f *File) { f.Ways[2].Main = true },
		"isn't a corridor":       func(f *File) { f.Ways[1].Squares[0] = [2]int{5, 5} },
		"isn't on room":          func(f *File) { f.Ways[2].Squares[0] = [2]int{0, 0} },
		"which isn't a teleport": func(f *File) { f.Ways[3].Link = "B" },
		"has 0 squares, want 1":  func(f *File) { f.Ways[0].Squares = nil },
		"has 1 squares, want 2":  func(f *File) { f.Ways[4].Squares = f.Ways[4].Squares[:1] },
		"links to \"D\"":         func(f *File) { f.Ways[3].Link = f.Ways[3].Label },
	} {
		var f File
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(err)
		}
		edit(&f)
		bad, _ := json.Marshal(f)
		if _, _, err := Load(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A saffron-city map's pads survive saving, and bad pads are refused.
func TestPadsFile(t *testing.T) {
	d := gen(t, Options{Seed: 3, Layout: Saffron, TrapPads: 1, OneWay: Float(0.3)})
	data, _ := Marshal(d, 5)
	back, _, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Links, d.Links) || !reflect.DeepEqual(back.Rooms, d.Rooms) {
		t.Fatalf("pads %+v, want %+v", back.Links, d.Links)
	}
	trap := len(d.Links) - 1
	for want, edit := range map[string]func(f *File){
		"repeated label":  func(f *File) { f.Pads[1].Label = "a" },
		"joins rooms":     func(f *File) { f.Pads[0].To = f.Pads[0].From },
		"isn't on room":   func(f *File) { f.Pads[0].FromSquare = [2]int{0, 0} },
		"isn't on room ":  func(f *File) { f.Pads[0].ToSquare = [2]int{0, 0} },
		"must go one way": func(f *File) { f.Pads[trap].OneWay = false },
		"at most 52":      func(f *File) { f.Pads = make([]Link, 53) },
	} {
		var f File
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(err)
		}
		edit(&f)
		bad, _ := json.Marshal(f)
		if _, _, err := Load(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A shaped map loads with its outline, and a shape that doesn't fit the map
// is refused.
func TestShapeFile(t *testing.T) {
	d := gen(t, Options{Seed: 4, Shape: "circle", Strict: Float(0.5)})
	data, _ := Marshal(d, 5)
	back, _, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Opts, d.Opts) || back.Outside(0, 0) == 0 {
		t.Fatalf("options %+v, want %+v", back.Opts, d.Opts)
	}
	var f File
	_ = json.Unmarshal(data, &f)
	f.Options.Width = 90
	bad, _ := json.Marshal(f)
	if _, _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "doesn't fit the map") {
		t.Errorf("wrong width: %v", err)
	}
	f.Options.Width, f.Options.Shape, f.Options.Strict = 60, "poly:1", nil
	bad, _ = json.Marshal(f)
	if _, _, err := Load(bad); err == nil {
		t.Error("bad shape loaded")
	}
	// Negative width or out-of-range strictness must fail cleanly, not panic.
	f.Options.Width, f.Options.Shape, f.Options.Strict = -10, "circle", Float(1)
	bad, _ = json.Marshal(f)
	if _, _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "doesn't fit the map") {
		t.Errorf("negative width: %v", err)
	}
	f.Options.Width, f.Options.Shape, f.Options.Strict = 60, "circle", Float(2)
	bad, _ = json.Marshal(f)
	if _, _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "doesn't fit the map") {
		t.Errorf("bad strict: %v", err)
	}
}

// A symmetric map saves and loads like any other.
func TestSymmetryFile(t *testing.T) {
	d := gen(t, Options{Seed: 4, Symmetry: "rot2", Rooms: 9})
	data, _ := Marshal(d, 5)
	back, _, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Opts, d.Opts) || !reflect.DeepEqual(back.Cells, d.Cells) {
		t.Error("round trip")
	}
}
