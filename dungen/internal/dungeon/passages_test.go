package dungeon

import (
	"reflect"
	"testing"
)

func depthsOf(d *Dungeon) []int {
	out := make([]int, len(d.Rooms))
	for i, r := range d.Rooms {
		out[i] = r.Depth
	}
	return out
}

// Secret shortcuts run from deep rooms to shallow ones (never the entrance),
// skip at least two rooms of walking, and don't change depths, which follow
// the main network.
func TestShortcuts(t *testing.T) {
	maps := 0
	for seed := range uint64(40) {
		base := Options{Seed: seed, Rooms: 14, Width: 80, Height: 34}
		plain := gen(t, base)
		base.Shortcuts = 2
		d := gen(t, base)
		if !reflect.DeepEqual(depthsOf(plain), depthsOf(d)) {
			t.Fatalf("seed %d: shortcuts changed depths", seed)
		}
		found := false
		for i, r := range d.Rooms {
			for _, x := range r.Doors {
				if x.Kind != "secret" {
					continue
				}
				found = true
				for _, n := range x.To {
					o := d.Rooms[n-1]
					if n-1 == d.Entrance || i == d.Entrance {
						t.Fatalf("seed %d: a shortcut reaches the entrance", seed)
					}
					if diff := r.Depth - o.Depth; diff < 2 && diff > -2 {
						t.Errorf("seed %d: shortcut %d (depth %d) ↔ %d (depth %d) saves too little", seed, r.Num, r.Depth, o.Num, o.Depth)
					}
				}
			}
		}
		if found {
			maps++
		}
	}
	if maps < 30 {
		t.Errorf("only %d of 40 maps got a shortcut", maps)
	}
}

// Servants' passages join rooms that are far apart along the main network.
func TestService(t *testing.T) {
	with := 0
	for seed := range uint64(40) {
		o := Options{Seed: seed, Rooms: 14, Width: 80, Height: 34, Service: 1}
		d := gen(t, o)
		hops := d.hops()
		for i, r := range d.Rooms {
			for _, x := range r.Doors {
				if x.Kind != "service" {
					continue
				}
				with++
				for _, n := range x.To {
					if h := hops[i][n-1]; h >= 0 && h < 3 {
						t.Errorf("seed %d: service passage %d ↔ %d, only %d apart", seed, r.Num, n, h)
					}
				}
			}
		}
		if none := gen(t, Options{Seed: seed, Rooms: 14, Width: 80, Height: 34}); countCells(none, ServiceDoor) > 0 {
			t.Fatal("service doors without --service")
		}
	}
	if with < 40 {
		t.Errorf("only %d service doors over 40 maps", with)
	}
}

func countCells(d *Dungeon, c Cell) int {
	n := 0
	for _, x := range d.Cells {
		if x == c {
			n++
		}
	}
	return n
}

// --connect 1 joins more neighbours than --connect 0 (a tree), so rooms are
// fewer links apart.
func TestConnect(t *testing.T) {
	avgHops := func(share float64) float64 {
		sum, n := 0, 0
		for seed := range uint64(30) {
			d := gen(t, Options{Seed: seed, Rooms: 16, Width: 90, Height: 40, Connect: Float(share), Merge: Float(0)})
			for _, row := range d.hops() {
				for _, h := range row {
					sum += h
					n++
				}
			}
		}
		return float64(sum) / float64(n)
	}
	tree, full := avgHops(0), avgHops(1)
	if full > tree*0.85 {
		t.Errorf("average links apart: connect 0 %.2f, connect 1 %.2f", tree, full)
	}
	// --loops given alongside wins.
	o := Options{Connect: Float(1), Loops: 2}
	_ = o.defaults()
	if o.Loops != 2 {
		t.Errorf("loops %d", o.Loops)
	}
}

func TestTouchingAndGap(t *testing.T) {
	a := Rect{0, 0, 5, 5}
	if !touching(a, Rect{5, 2, 4, 4}) || !touching(a, Rect{1, 5, 2, 2}) || touching(a, Rect{5, 5, 2, 2}) || touching(a, Rect{6, 0, 2, 2}) {
		t.Error("touching")
	}
	if g := wallGap(Rect{1, 1, 3, 3}, Rect{10, 1, 3, 3}); g != 4 {
		t.Errorf("gap %d", g)
	}
}
