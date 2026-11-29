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
	golden(t, "seed42.txt", Text(gen(t, dungeon.Options{Seed: 42}), Style{Scale: 5}))
	golden(t, "seed3-great-hall.txt", Text(gen(t, dungeon.Options{Seed: 3, Width: 70, Height: 30, Rooms: 9, Hub: 1, Fill: 0.6}), Style{Scale: 5}))
	golden(t, "seed3-wide.txt", Text(gen(t, dungeon.Options{Seed: 3, Width: 70, Height: 24, Rooms: 8, Aspect: "wide"}), Style{Scale: 5}))
	golden(t, "seed5-small.txt", Text(gen(t, dungeon.Options{Seed: 5, Size: "small", Rooms: 14}), Style{Scale: 5}))
	golden(t, "seed21-winding.txt", Text(gen(t, dungeon.Options{Seed: 21, Width: 64, Height: 26, Rooms: 7, Winding: dungeon.Float(1), DeadEnds: 3}), Style{Scale: 5}))
	golden(t, "seed21-straight.txt", Text(gen(t, dungeon.Options{Seed: 21, Width: 64, Height: 26, Rooms: 7, Winding: dungeon.Float(0), Merge: dungeon.Float(0)}), Style{Scale: 5}))
	golden(t, "seed8-hidden.txt", Text(gen(t, dungeon.Options{Seed: 8, Width: 80, Height: 34, Rooms: 14, Shortcuts: 2, Service: 0.5}), Style{Scale: 5, Depth: true}))
	golden(t, "seed8-ways.txt", Text(gen(t, dungeon.Options{Seed: 8, Width: 80, Height: 34, Rooms: 14, Ways: "edge:2,stairs-down,stairs-up,ladder,shaft,trapdoor,teleport,teleport-out"}), Style{Scale: 5}))
	golden(t, "seed4-shaft.txt", Text(gen(t, dungeon.Options{Seed: 4, Entrance: "shaft", Hub: 0.5, Rooms: 9}), Style{Scale: 5}))
	golden(t, "seed3-saffron.txt", Text(gen(t, dungeon.Options{Seed: 3, Layout: dungeon.Saffron, OneWay: dungeon.Float(0.3), TrapPads: 1}), Style{Scale: 5, Depth: true}))
	golden(t, "seed7-triangle.txt", Text(gen(t, dungeon.Options{Seed: 7, Shape: "triangle", Rooms: 10, Width: 70, Height: 34}), Style{Scale: 5}))
	golden(t, "seed3-mirror.txt", Text(gen(t, dungeon.Options{Seed: 3, Symmetry: "mirror-x", Rooms: 9, Width: 61, Height: 30}), Style{Scale: 5}))
	golden(t, "seed3-rot4.txt", Text(gen(t, dungeon.Options{Seed: 3, Symmetry: "rot4", Rooms: 9, Width: 40, Height: 40}), Style{Scale: 5}))
	golden(t, "seed7-squares.txt", Text(gen(t, dungeon.Options{Seed: 7, Width: 40, Height: 20, Rooms: 5}), Style{Depth: true}))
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
	for _, x := range d.Rooms[d.Entrance].Doors {
		if x.Outside && !strings.Contains(rows[d.H-1], "E") {
			t.Error("no E where the entrance corridor meets the edge")
		}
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
	d := &dungeon.Dungeon{Entrance: 1, Rooms: []dungeon.Room{
		{Rect: dungeon.Rect{W: 3, H: 4}, Num: 1, Depth: -1, Note: "Shrine of the toad"},
		{Rect: dungeon.Rect{W: 5, H: 2}, Num: 2, Doors: []dungeon.Exit{{Side: "N"}, {Side: "W", To: []int{1, 3}}, {Side: "S", Outside: true}, {Kind: "secret", Side: "E", To: []int{3}}}},
		{Rect: dungeon.Rect{W: 2, H: 2}, Num: 3, Depth: 1},
	}}
	got := strings.Join(Key(d, Style{Depth: true}), "\n")
	want := "1. 3×4 squares · unreachable · no exits: Shrine of the toad\n" +
		"2. 5×2 squares · entrance · N → dead end · W → 1, 3 · S → outside · E → 3 (secret): ________________\n" +
		"3. 2×2 squares · depth 1 · no exits: ________________"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := Key(d, Style{Scale: 10})[0]; !strings.HasPrefix(got, "1. 30×40 ft · no exits") {
		t.Errorf("scaled: %s", got)
	}
}

// The SVG is well-formed XML with a number and a key line for every room.
func TestSVG(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 42})
	out := SVG(d, Style{Scale: 5})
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
	if want := 2*len(d.Rooms) + 2 + len(wrapWords(d.Command(5), (d.W*cell-16)/6)); texts != want {
		t.Errorf("%d text elements, want %d (numbers, E, header, key, command)", texts, want)
	}
	if !strings.Contains(out, "1 square = 5 ft") || strings.Contains(SVG(d, Style{}), "square =") {
		t.Error("scale note")
	}
	golden(t, "seed42.svg", out)
}

// Secret and servants' passages and doors are drawn in text and SVG.
func TestHiddenPassagesDrawn(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 8, Width: 80, Height: 34, Rooms: 14, Shortcuts: 2, Service: 0.5})
	text := strings.Join(Grid(d), "\n")
	for _, ch := range []string{":", "S", ";", "s"} {
		if !strings.Contains(text, ch) {
			t.Errorf("no %q on the map", ch)
		}
	}
	svg := SVG(d, Style{})
	for _, want := range []string{tunnelFill, serviceFill, "stroke-dasharray"} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG lacks %s", want)
		}
	}
}

func TestWrapWords(t *testing.T) {
	got := wrapWords("dungen --seed 42 --width 60 --rooms 8", 20)
	want := []string{"dungen --seed 42", "--width 60 --rooms 8"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%q", got)
	}
	for _, line := range wrapWords(gen(t, dungeon.Options{Seed: 1, Width: 20, Height: 12, Rooms: 2}).Command(5), 50) {
		if len(line) > 50 {
			t.Errorf("line too long: %q", line)
		}
	}
}

// Ways show on the map and in the key; plain maps don't get the section.
func TestWaysDrawn(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 8, Width: 80, Height: 34, Rooms: 14, Ways: "edge:2,stairs-down,stairs-up,ladder,shaft,trapdoor,teleport,teleport-out"})
	text := Text(d, Style{})
	for _, want := range []string{">", "<", "H", "O", "T", "*", "Ways in and out", "A. entrance · edge, south", "↔", "(leads off the map)", "trapdoor (hidden)", "outside (A)"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	svg := SVG(d, Style{})
	for _, want := range []string{"<line", "<circle", "#6a3d9a", "Ways in and out"} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG lacks %q", want)
		}
	}
	if plain := Text(gen(t, dungeon.Options{Seed: 8}), Style{}); strings.Contains(plain, "Ways in and out") || strings.Contains(plain, "outside (") {
		t.Error("a plain map lists its ways")
	}
	if marked := Text(gen(t, dungeon.Options{Seed: 8, Entrance: "room:2"}), Style{}); !strings.Contains(marked, "A. entrance · room 2") {
		t.Errorf("marked entrance:\n%s", marked)
	}
}

// Saffron-city pads show on the map, in each room's key line and in the
// network section, and in SVG with arrows and trap colours.
func TestPadsDrawn(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 3, Layout: dungeon.Saffron, OneWay: dungeon.Float(0.3), TrapPads: 1})
	text := Text(d, Style{})
	for _, want := range []string{"saffron-city", "Teleport network", "pads: a ↔ 2", "(one-way)", "← 3 (trap), arriving at !", "8, the entrance (trap)", "!"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	svg := SVG(d, Style{})
	for _, want := range []string{"Teleport network", `stroke-dasharray="2 2"`, "#b22222", `l4 3l-4 3z`, ">!</text>"} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG lacks %q", want)
		}
	}
	if strings.Contains(Text(gen(t, dungeon.Options{Seed: 3}), Style{}), "Teleport network") {
		t.Error("a corridor map has a teleport network")
	}
}

// A shaped map names its shape and shades the rock outside it in SVG.
func TestShapeDrawn(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 7, Shape: "hexagon", Rooms: 8})
	if !strings.Contains(Header(gen(t, dungeon.Options{Seed: 7, Symmetry: "quad"})), "· quad") {
		t.Error("header lacks the symmetry")
	}
	if !strings.Contains(Header(d), "· hexagon") {
		t.Error(Header(d))
	}
	if svg := SVG(d, Style{}); !strings.Contains(svg, outsideFill) {
		t.Error("SVG lacks the outside shading")
	}
	if svg := SVG(gen(t, dungeon.Options{Seed: 7}), Style{}); strings.Contains(svg, outsideFill) {
		t.Error("a rect map is shaded")
	}
}

// MapOnly SVG stops at the map, for the editor.
func TestSVGMapOnly(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 7})
	svg := SVG(d, Style{MapOnly: true})
	if strings.Contains(svg, "dungen · seed") || !strings.Contains(svg, `viewBox="0 0 960 480"`) {
		t.Errorf("map-only SVG:\n%.300s", svg)
	}
}

// Deleted edge ways or painted edge corridors don't render as a second 'E',
// unreachable rooms don't show "depth -1" in Ways, and SVG escapes labels.
func TestRenderEdgeCases(t *testing.T) {
	d := gen(t, dungeon.Options{Seed: 3, Ways: "edge,shaft"})
	b := d.Ways[1]
	if err := d.Apply(dungeon.Edit{Op: "delete-way", Label: b.Label}); err != nil {
		t.Fatal(err)
	}
	grid := Grid(d)
	if ch := grid[b.Squares[0][1]][b.Squares[0][0]]; ch != '#' {
		t.Errorf("deleted edge way rendered as %q, want '#'", ch)
	}
	svg := SVG(d, Style{MapOnly: true})
	if strings.Count(svg, `>E</text>`) != 1 {
		t.Errorf("expected exactly 1 E marker in SVG, got %d", strings.Count(svg, `>E</text>`))
	}
	// Unreachable room with a way shows "unreachable", not "depth -1".
	d.Rooms[d.Ways[1].Room-1].Depth = -1
	if ways := strings.Join(Ways(d), "\n"); strings.Contains(ways, "depth -1") || !strings.Contains(ways, "(unreachable)") {
		t.Errorf("unreachable way wording:\n%s", ways)
	}
	// SVG escapes XML special characters in labels and tolerates empty Squares.
	d.Ways[1].Label = "<B&>"
	d.Ways = append(d.Ways, dungeon.Way{Label: "Z", Kind: "shaft", Room: 1})
	d.Links = []dungeon.Link{{Label: "<x>", From: 1, To: 2, FromSquare: [2]int{d.Rooms[0].X, d.Rooms[0].Y}, ToSquare: [2]int{d.Rooms[1].X, d.Rooms[1].Y}}}
	out := SVG(d, Style{Scale: 5})
	dec := xml.NewDecoder(strings.NewReader(out))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("bad XML with special labels: %v", err)
		}
	}
}
