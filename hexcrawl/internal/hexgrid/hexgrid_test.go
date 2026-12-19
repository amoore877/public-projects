package hexgrid

import (
	"math"
	"testing"
)

func TestOffsetRoundTrip(t *testing.T) {
	g := Grid{Cols: 9, Rows: 7}
	for i := range g.Len() {
		c, r := g.ColRow(i)
		a := ToAxial(c, r)
		c2, r2 := ToOffset(a)
		if c2 != c || r2 != r || g.IndexOf(a) != i {
			t.Fatalf("hex %d: (%d,%d) -> %v -> (%d,%d)", i, c, r, a, c2, r2)
		}
		id := g.ID(i)
		j, err := g.Parse(id)
		if err != nil || j != i {
			t.Fatalf("parse %s = %d, %v; want %d", id, j, err, i)
		}
	}
}

func TestNeighboursAreMutualAndAdjacent(t *testing.T) {
	g := Grid{Cols: 8, Rows: 6}
	l := Layout{Size: 10}
	for i := range g.Len() {
		ci, ri := g.ColRow(i)
		xi, yi := l.Centre(ci, ri)
		for d := range 6 {
			j := g.Neighbour(i, d)
			if j < 0 {
				continue
			}
			if Distance(g.Axial(i), g.Axial(j)) != 1 {
				t.Fatalf("%s and %s not adjacent", g.ID(i), g.ID(j))
			}
			if back := g.Direction(j, i); back != (d+3)%6 {
				t.Fatalf("%s->%s dir %d, back %d", g.ID(i), g.ID(j), d, back)
			}
			// Neighbouring centres are sqrt(3) sizes apart.
			cj, rj := g.ColRow(j)
			xj, yj := l.Centre(cj, rj)
			if dd := math.Hypot(xj-xi, yj-yi); math.Abs(dd-10*math.Sqrt(3)) > 1e-9 {
				t.Fatalf("%s-%s centres %.3f apart", g.ID(i), g.ID(j), dd)
			}
			// The shared edge's corners coincide from both sides.
			a, b := EdgeCorners(d)
			c, e := EdgeCorners((d + 3) % 6)
			ax, ay := l.Corner(xi, yi, a)
			bx, by := l.Corner(xi, yi, b)
			cx, cy := l.Corner(xj, yj, c)
			ex, ey := l.Corner(xj, yj, e)
			if math.Hypot(ax-ex, ay-ey) > 1e-9 || math.Hypot(bx-cx, by-cy) > 1e-9 {
				t.Fatalf("%s edge %d corners don't meet %s's", g.ID(i), d, g.ID(j))
			}
		}
	}
}

func TestDistanceAndParseErrors(t *testing.T) {
	if d := Distance(ToAxial(0, 0), ToAxial(3, 0)); d != 3 {
		t.Errorf("distance across 3 columns = %d", d)
	}
	if d := Distance(ToAxial(0, 0), ToAxial(0, 4)); d != 4 {
		t.Errorf("distance down 4 rows = %d", d)
	}
	g := Grid{Cols: 5, Rows: 5}
	for _, bad := range []string{"", "12", "0606", "0006", "ab01", "01010", "+1+1", "03+4"} {
		if _, err := g.Parse(bad); err == nil {
			t.Errorf("parse %q: no error", bad)
		}
	}
	if g.ID(g.Index(2, 3)) != "0304" {
		t.Errorf("ID = %s", g.ID(g.Index(2, 3)))
	}
}
