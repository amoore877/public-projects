package dungeon

import (
	"errors"
	"strings"
	"testing"
)

// Every shape, over many seeds: the usual invariants, and at strict 1 every
// room, wall and corridor inside the outline (but the entrance's run out to
// the edge); below 1, rooms hang over by no more than the slack.
func TestShapes(t *testing.T) {
	for _, sh := range append(Shapes[1:], "poly:5", "poly:12") {
		for _, strict := range []float64{1, 0.5, 0} {
			for seed := range uint64(30) {
				o := Options{Seed: seed, Shape: sh, Strict: Float(strict), Rooms: 10, Width: 70, Height: 34, Shortcuts: 1, Service: 0.3, DeadEnds: 2}
				d := gen(t, o)
				checkInvariants(t, d, o)
				checkShape(t, d)
			}
		}
		// Saffron-city keeps its rooms inside the shape too.
		d := gen(t, Options{Seed: 1, Shape: sh, Layout: Saffron, Rooms: 10, Width: 70, Height: 34})
		checkSaffron(t, d)
		checkShape(t, d)
	}
}

func checkShape(t *testing.T, d *Dungeon) {
	t.Helper()
	m := d.Opts.mask
	edgeRun := func(x, y int) bool {
		for _, w := range d.Ways {
			if w.Kind == "edge" && (w.Squares[0][0] == x || w.Squares[0][1] == y) {
				return true
			}
		}
		return false
	}
	for p, c := range d.Cells {
		x, y := p%d.W, p/d.W
		out := m.outside(x, y)
		switch {
		case c == Rock || out == 0:
		case c == Floor || c == Wall || (IsDoor(c) && d.Owner(x, y) >= 0 && m.strict < 1):
			if out > m.slack {
				t.Fatalf("seed %d %s strict %g: room square %d,%d is %d outside (slack %d)", d.Seed, d.Opts.Shape, m.strict, x, y, out, m.slack)
			}
		case m.strict == 1 && !(c == Corridor && edgeRun(x, y)) && !(c == Door && edgeRun(x, y)):
			t.Fatalf("seed %d %s: %v at %d,%d is outside the outline", d.Seed, d.Opts.Shape, c, x, y)
		}
	}
}

// Shapes take the same seed to the same map, the hub to the middle of the
// shape, and a shape stretched to the map.
func TestShapeMask(t *testing.T) {
	o := Options{Shape: "triangle", Width: 40, Height: 20}
	if err := o.defaults(); err != nil {
		t.Fatal(err)
	}
	m := o.mask
	if m.outside(20, 19) != 0 || m.outside(0, 0) == 0 || m.outside(20, 0) != 0 || m.outside(39, 0) == 0 {
		t.Error("triangle outline")
	}
	if hx, hy := o.hubPoint(); hx != m.cx || hy <= 10 {
		t.Errorf("triangle's middle %g,%g should be low", hx, hy)
	}
	if r := cut(Rect{0, 0, 40, 20}, m.roomFits); r.W*r.H < 150 || m.outside(r.X, r.Y+r.H-1) != 0 {
		t.Errorf("cut %+v", r)
	}
	c := Options{Shape: "cross", Width: 30, Height: 30}
	_ = c.defaults()
	if c.mask.outside(1, 1) == 0 || c.mask.outside(15, 1) != 0 || c.mask.outside(1, 15) != 0 {
		t.Error("cross outline")
	}
	if c.shapeFlags() != " --shape cross --strict 1" {
		t.Errorf("flags %q", c.shapeFlags())
	}
}

func TestShapeErrors(t *testing.T) {
	for want, o := range map[string]Options{
		"shape \"blob\": use rect, circle": {Shape: "blob"},
		"poly:N needs N from 3 to 12":      {Shape: "poly:2"},
		"poly:N needs":                     {Shape: "poly:x"},
		"strict is for --shape":            {Strict: Float(0.5)},
		"strict 2":                         {Shape: "circle", Strict: Float(2)},
		"fit in the circle on a 30×15 map": {Shape: "circle", Width: 30, Height: 15, Rooms: 12},
	} {
		if _, err := Generate(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := Generate(Options{Shape: "circle", Width: 30, Height: 15, Rooms: 12}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("crowded circle: %v", err)
	}
	// "rect" is the default shape.
	a, b := gen(t, Options{Seed: 2, Shape: "rect"}), gen(t, Options{Seed: 2})
	if a.Command(5) != b.Command(5) || a.Opts.Shape != "" {
		t.Error("rect differs from the default")
	}
}
