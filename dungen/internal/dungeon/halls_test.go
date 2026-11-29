package dungeon

import "testing"

// hallStats returns, averaged over 40 seeds: corridor squares, bends (a
// corridor square with open squares on one side horizontally and one
// vertically), and dead-end tips (a corridor square with one open neighbour,
// off the map's edge).
func hallStats(t *testing.T, o Options) (squares, bends, tips float64) {
	t.Helper()
	const seeds = 40
	for seed := range uint64(seeds) {
		o.Seed = seed
		d := gen(t, o)
		open := func(x, y int) bool {
			c := d.At(x, y)
			return c == Floor || c == Corridor || c == Door
		}
		for y := range d.H {
			for x := range d.W {
				if d.At(x, y) != Corridor {
					continue
				}
				squares++
				h, v := open(x-1, y) || open(x+1, y), open(x, y-1) || open(x, y+1)
				if h && v && d.openAround(x, y) == 2 {
					bends++
				}
				if d.openAround(x, y) == 1 && !d.OnEdge(x, y) {
					tips++
				}
			}
		}
	}
	return squares / seeds, bends / seeds, tips / seeds
}

func TestWinding(t *testing.T) {
	base := Options{Rooms: 10, Width: 80, Height: 36}
	straight, mid, wind := base, base, base
	straight.Winding, wind.Winding = Float(0), Float(1)
	_, b0, _ := hallStats(t, straight)
	_, b2, _ := hallStats(t, mid)
	_, b1, _ := hallStats(t, wind)
	if !(b0 <= b2 && b2*2 < b1) {
		t.Errorf("bends per map: winding 0 %.1f, 0.2 %.1f, 1 %.1f", b0, b2, b1)
	}
}

func TestMerge(t *testing.T) {
	shared, own := Options{Merge: Float(1)}, Options{Merge: Float(0)}
	s1, _, _ := hallStats(t, shared)
	s0, _, _ := hallStats(t, own)
	if s0 < s1*1.1 {
		t.Errorf("corridor squares per map: merge 1 %.0f, merge 0 %.0f; want more without sharing", s1, s0)
	}
}

func TestDeadEnds(t *testing.T) {
	_, _, none := hallStats(t, Options{})
	_, _, some := hallStats(t, Options{DeadEnds: 4})
	if some-none < 3.5 {
		t.Errorf("dead-end tips per map: %.1f without, %.1f with 4", none, some)
	}
	// A map with no corridors to branch from gets none, without fuss.
	d := gen(t, Options{Rooms: 1, Width: 12, Height: 12, Entrance: "room:1", DeadEnds: 5})
	for _, c := range d.Cells {
		if c == Corridor {
			t.Fatal("a one-room map grew a corridor")
		}
	}
}
