package dungeon

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// At strict 1 every symmetric map is its own mirror (or rotation), square by
// square, apart from the entrance's corridor out to the edge; and it passes
// the usual invariants, with even and odd sizes, with and without a room in
// the middle, and inside shapes.
func TestSymmetryExact(t *testing.T) {
	cases := []Options{
		{Symmetry: "mirror-x", Rooms: 8, Width: 60, Height: 30},
		{Symmetry: "mirror-x", Rooms: 9, Width: 61, Height: 31},
		{Symmetry: "mirror-y", Rooms: 6, Width: 50, Height: 40},
		{Symmetry: "mirror-y", Rooms: 7, Width: 51, Height: 41, Winding: Float(0.9), DeadEnds: 3},
		{Symmetry: "quad", Rooms: 8, Width: 70, Height: 40},
		{Symmetry: "quad", Rooms: 13, Width: 81, Height: 45, Connect: Float(0.5)},
		{Symmetry: "rot2", Rooms: 8, Width: 64, Height: 30},
		{Symmetry: "rot2", Rooms: 9, Width: 65, Height: 33, Size: "small"},
		{Symmetry: "rot4", Rooms: 8, Width: 44, Height: 44},
		{Symmetry: "rot4", Rooms: 9, Width: 45, Height: 45, Hub: 1},
		{Symmetry: "quad", Shape: "octagon", Rooms: 8, Width: 60, Height: 40},
		{Symmetry: "mirror-x", Shape: "triangle", Rooms: 7, Width: 61, Height: 34},
		{Symmetry: "rot4", Shape: "circle", Rooms: 4, Width: 40, Height: 40},
		{Symmetry: "rot2", Shape: "triangle", Rooms: 6, Width: 64, Height: 40, Winding: Float(0.9), DeadEnds: 3},
		{Symmetry: "rot4", Shape: "triangle", Rooms: 4, Width: 50, Height: 50, Winding: Float(0.9), DeadEnds: 2},
		{Symmetry: "quad", Shape: "triangle", Rooms: 4, Width: 60, Height: 44, Winding: Float(0.9), DeadEnds: 2},
		{Symmetry: "mirror-y", Shape: "triangle", Rooms: 4, Width: 60, Height: 44, Winding: Float(0.9), DeadEnds: 2},
		{Symmetry: "rot2", Shape: "poly:5", Rooms: 6, Width: 64, Height: 44, Winding: Float(0.9), DeadEnds: 2},
		{Symmetry: "mirror-x", Rooms: 1, Width: 21, Height: 15},
	}
	for _, base := range cases {
		for seed := range uint64(25) {
			o := base
			o.Seed = seed
			d := gen(t, o)
			checkInvariants(t, d, o)
			checkMirror(t, d)
			if o.Shape != "" {
				checkShape(t, d)
			}
		}
	}
}

func checkMirror(t *testing.T, d *Dungeon) {
	t.Helper()
	s := newSymmetry(d.Opts)
	skip := map[int]bool{} // the entrance's run to the edge
	for _, w := range d.Ways {
		if w.Kind == "edge" {
			x, y := w.Squares[0][0], w.Squares[0][1]
			for d.At(x, y) != Floor {
				skip[y*d.W+x] = true
				y--
			}
		}
	}
	for p, c := range d.Cells {
		if skip[p] {
			continue
		}
		for i, tr := range s.ts[1:] {
			x, y := tr(p%d.W, p/d.W)
			q := y*d.W + x
			if skip[q] {
				continue
			}
			if d.Cells[q] != c {
				t.Fatalf("seed %d %s %d×%d: square %d,%d is %v but its copy %d at %d,%d is %v", d.Seed, s.name, d.W, d.H, p%d.W, p/d.W, c, i+1, x, y, d.Cells[q])
			}
		}
	}
	if s.centre && s.name == "mirror-x" && d.Entrance != d.Owner(d.W/2, d.Rooms[d.Entrance].Y+d.Rooms[d.Entrance].H) && d.Opts.Shape == "" {
		t.Fatalf("seed %d: the entrance isn't the room on the axis", d.Seed)
	}
}

// Below strict 1 the copies are nudged and dug separately, but every map is
// still sound, and the copies differ from an exact mirror.
func TestSymmetryLoose(t *testing.T) {
	differs := 0
	for _, sym := range []string{"mirror-x", "mirror-y", "quad", "rot2", "rot4"} {
		for seed := range uint64(25) {
			o := Options{Seed: seed, Symmetry: sym, Strict: Float(0.3), Rooms: 9, Width: 60, Height: 60, Loops: 2, DeadEnds: 2}
			d := gen(t, o)
			checkInvariants(t, d, o)
			exact := gen(t, Options{Seed: seed, Symmetry: sym, Rooms: 9, Width: 60, Height: 60, Loops: 2, DeadEnds: 2})
			for i := range d.Rooms {
				if d.Rooms[i].Rect != exact.Rooms[i].Rect {
					differs++
					break
				}
			}
		}
	}
	if differs < 60 {
		t.Errorf("only %d of 125 loose maps differ from exact ones", differs)
	}
	// Saffron-city maps can be symmetric too.
	d := gen(t, Options{Seed: 2, Symmetry: "quad", Layout: Saffron, Rooms: 8, Width: 60, Height: 40})
	checkSaffron(t, d)
}

func TestSymmetryErrors(t *testing.T) {
	for want, o := range map[string]Options{
		"symmetry \"spin\": use none":         {Symmetry: "spin"},
		"rot4 needs a square map":             {Symmetry: "rot4"},
		"needs a multiple of 4, or one more":  {Symmetry: "quad", Rooms: 6},
		"strict is for --shape or --symmetry": {Strict: Float(1)},
		"sides that are odd or even":          {Symmetry: "quad", Rooms: 5, Width: 40, Height: 40, MinRoom: 5, MaxRoom: 5},
		"no space for the room in the middle": {Symmetry: "rot2", Rooms: 3, Width: 16, Height: 16, MinRoom: 13, MaxRoom: 14},
		"each part of a quad map":             {Symmetry: "quad", Rooms: 40, Width: 30, Height: 20},
	} {
		if _, err := Generate(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := Generate(Options{Symmetry: "quad", Rooms: 40, Width: 30, Height: 20}); !errors.Is(err, ErrNoRoom) {
		t.Error("crowded quad isn't ErrNoRoom")
	}
	// "none" is the default.
	a, b := gen(t, Options{Seed: 2, Symmetry: "none"}), gen(t, Options{Seed: 2})
	if a.Command(5) != b.Command(5) || a.Opts.Symmetry != "" {
		t.Error("none differs from the default")
	}
	if c := gen(t, Options{Seed: 2, Symmetry: "rot2"}); !strings.Contains(c.Command(5), " --symmetry rot2 --strict 1 ") {
		t.Errorf("command %q", c.Command(5))
	}
	// --loops -1 wins over --connect on symmetric maps too.
	noLoops := gen(t, Options{Seed: 3, Symmetry: "mirror-x", Rooms: 8, Loops: -1})
	both := gen(t, Options{Seed: 3, Symmetry: "mirror-x", Rooms: 8, Loops: -1, Connect: Float(1)})
	if !reflect.DeepEqual(noLoops.Cells, both.Cells) {
		t.Error("--loops -1 did not override --connect on a symmetric map")
	}
}
