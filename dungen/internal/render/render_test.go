package render

import (
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

var update = flag.Bool("update", false, "rewrite golden files")

func gen(t *testing.T, o dungeon.Options) *dungeon.Dungeon {
	t.Helper()
	d, err := dungeon.Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s changed; run go test ./internal/render -update if that's intended\n%s", name, got)
	}
}

func TestTextGolden(t *testing.T) {
	golden(t, "seed42.txt", Text(gen(t, dungeon.Options{Seed: 42}), 5))
	golden(t, "seed7-squares.txt", Text(gen(t, dungeon.Options{Seed: 7, Width: 40, Height: 20, Rooms: 5}), 0))
}

// The map's squares match the dungeon, and every room's number is on its floor.
func TestGridMatchesDungeon(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 11, Rooms: 14, Width: 90, Height: 40})
	rows := Grid(d)
	if len(rows) != d.H {
		t.Fatalf("%d rows", len(rows))
	}
	for _, r := range d.Rooms {
		_, cy := r.Center()
		if !strings.Contains(rows[cy][r.X:r.X+r.W], itoa(r.Num)) {
			t.Errorf("room %d's number missing from %q", r.Num, rows[cy])
		}
	}
	for _, x := range d.Rooms[0].Doors {
		if rows[x.Y][x.X] != '+' {
			t.Errorf("door at %d,%d drawn as %q", x.X, x.Y, rows[x.Y][x.X])
		}
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestKeyWording(t *testing.T) {
	d := &dungeon.Dungeon{Rooms: []dungeon.Room{
		{Rect: dungeon.Rect{W: 3, H: 4}, Num: 1},
		{Rect: dungeon.Rect{W: 5, H: 2}, Num: 2, Doors: []dungeon.Exit{{Side: "N"}, {Side: "W", To: []int{1, 3}}}},
	}}
	got := strings.Join(Key(d, 0), "\n")
	want := "1. 3×4 squares · no exits: ________________\n2. 5×2 squares · N → dead end · W → 1, 3: ________________"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := Key(d, 10)[0]; !strings.HasPrefix(got, "1. 30×40 ft") {
		t.Errorf("scaled: %s", got)
	}
}

// The SVG is well-formed XML with a number and a key line for every room.
func TestSVG(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 42})
	out := SVG(d, 5)
	dec := xml.NewDecoder(strings.NewReader(out))
	texts := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("bad XML: %v", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "text" {
			texts++
		}
	}
	if want := 2*len(d.Rooms) + 2; texts != want {
		t.Errorf("%d text elements, want %d (numbers, header, key, command)", texts, want)
	}
	if !strings.Contains(out, "1 square = 5 ft") || strings.Contains(SVG(d, 0), "square =") {
		t.Error("scale note")
	}
	golden(t, "seed42.svg", out)
}
