package dungeon

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Marshal then Load gives back the same map, doors, depths, entrance and
// notes.
func TestFileRoundTrip(t *testing.T) {
	for _, o := range []Options{{Seed: 42}, {Seed: 5, Rooms: 14, Width: 90, Height: 40, Entrance: "room:7"}, {Seed: 8, Width: 80, Height: 34, Rooms: 14, Shortcuts: 2, Service: 0.5, Connect: Float(0.4)}} {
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
		"newer than":           strings.Replace(s, `"version": 1`, `"version": 9`, 1),
		"map has 0 rows":       `{"version":1}`,
		"no rooms":             `{"version":1,"map":["   "]}`,
		"entrance 0":           regexp.MustCompile(`\n  "entrance": \d+`).ReplaceAllString(s, "\n  \"entrance\": 0"),
		"scale -1":             strings.Replace(s, `"scale": 5`, `"scale": -1`, 1),
		"row 2 is":             strings.Replace(s, `"map": [`+"\n"+`    "`, `"map": [`+"\n"+`    " `, 1),
		"is listed as number":  strings.Replace(s, `"num": 2`, `"num": 5`, 1),
		"don't fit on the map": strings.Replace(s, `"x": `, `"x": 99`, 1),
		"has 'Z'":              strings.Replace(s, `"map": [`+"\n"+`    "`, `"map": [`+"\n"+`    "Z`, 1),
		"map is 0 wide":        `{"version":1,"map":[""],"rooms":[{}],"entrance":1}`,
		"on its floor":         `{"version":1,"map":["WWWW","W  W","WWWW"],"rooms":[{"num":1,"x":1,"y":1,"w":2,"h":1}],"entrance":1}`,
	} {
		_, _, err := Load([]byte(data))
		if !errors.Is(err, ErrBadFile) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
