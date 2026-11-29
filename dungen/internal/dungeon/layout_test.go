package dungeon

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// Over many seeds and settings: no corridors between rooms, pads on free
// floor apart from each other, every room reachable from the entrance and
// the entrance from every room, the one-way share asked for or as near as
// can be without stranding anyone, and traps back to the entrance.
func TestSaffronCity(t *testing.T) {
	sizes := []Options{
		{},
		{Rooms: 3, Width: 30, Height: 15},
		{Rooms: 1, Width: 12, Height: 12},
		{Rooms: 20, Width: 100, Height: 44, Connect: Float(0.6), TrapPads: 3},
		{Rooms: 30, Width: 120, Height: 60, Size: "small", Connect: Float(0)},
		{Rooms: 12, Width: 80, Height: 34, Entrance: "shaft", Hub: 0.6, Ways: "edge,stairs-down,teleport"},
		{Rooms: 12, Width: 80, Height: 34, Ways: "edge:3"},
	}
	oneWayLinks := 0
	for _, base := range sizes {
		for _, share := range []float64{0, 0.1, 0.5, 1} {
			for seed := range uint64(40) {
				o := base
				o.Seed, o.Layout, o.OneWay = seed, Saffron, Float(share)
				d := gen(t, o)
				checkSaffron(t, d)
				_ = o.defaults()
				links, oneWay := 0, 0
				for _, l := range d.Links {
					if !l.Trap {
						links++
						if l.OneWay {
							oneWay++
						}
					}
				}
				if want := int(math.Round(share * float64(links))); oneWay > want {
					t.Fatalf("seed %d: %d one-way links of %d, want at most %d", seed, oneWay, links, want)
				}
				if share == 0.1 {
					oneWayLinks += oneWay
				}
				if traps := len(d.Links) - links; traps != o.TrapPads {
					t.Fatalf("seed %d: %d trap pads, want %d", seed, traps, o.TrapPads)
				}
			}
		}
	}
	if oneWayLinks == 0 {
		t.Error("the default one-way share gave no one-way links")
	}
}

func checkSaffron(t *testing.T, d *Dungeon) {
	t.Helper()
	if !d.stronglyLinked() {
		t.Fatalf("seed %d: someone can be stranded: %+v", d.Seed, d.Links)
	}
	for i, r := range d.Rooms {
		if r.Depth < 0 || (i != d.Entrance && r.Depth == 0) {
			t.Fatalf("seed %d: room %d depth %d", d.Seed, r.Num, r.Depth)
		}
		for _, x := range r.Doors {
			if !x.Outside || len(x.To) > 0 {
				t.Fatalf("seed %d: room %d has a door to %v", d.Seed, r.Num, x.To)
			}
		}
	}
	labels := map[string]bool{}
	var pads [][3]int // x, y, room
	for i, l := range d.Links {
		if l.Label != linkLabel(i) || labels[l.Label] || l.From == l.To {
			t.Fatalf("seed %d: link %d is %+v", d.Seed, i, l)
		}
		labels[l.Label] = true
		if l.Trap && (!l.OneWay || l.To-1 != d.Entrance) {
			t.Fatalf("seed %d: trap %+v", d.Seed, l)
		}
		pads = append(pads, [3]int{l.FromSquare[0], l.FromSquare[1], l.From}, [3]int{l.ToSquare[0], l.ToSquare[1], l.To})
	}
	for _, w := range d.Ways {
		if w.Kind != "edge" {
			for _, q := range w.Squares {
				pads = append(pads, [3]int{q[0], q[1], -1})
			}
		}
	}
	for i, p := range pads {
		if p[2] > 0 {
			r := d.Rooms[p[2]-1]
			if !r.contains(p[0], p[1]) || r.UnderNumber(p[0], p[1]) {
				t.Fatalf("seed %d: pad at %d,%d isn't free floor in room %d", d.Seed, p[0], p[1], p[2])
			}
		}
		for _, q := range pads[:i] {
			if p == q && p[2]-1 == d.Entrance {
				continue // trap pads share their arrival square
			}
			if abs(p[0]-q[0]) <= 1 && abs(p[1]-q[1]) <= 1 && !(p[2] < 0 && q[2] < 0) {
				t.Fatalf("seed %d: pads or ways at %v and %v touch", d.Seed, p, q)
			}
		}
	}
	// The only corridors are straight runs out to the edge.
	for p, c := range d.Cells {
		if c == Corridor {
			x, y := p%d.W, p/d.W
			ok := false
			for _, w := range d.Ways {
				if w.Kind == "edge" && (w.Squares[0][0] == x || w.Squares[0][1] == y) {
					ok = true
				}
			}
			if !ok {
				t.Fatalf("seed %d: corridor at %d,%d", d.Seed, x, y)
			}
		}
	}
}

func TestSaffronOptionErrors(t *testing.T) {
	s := Options{Layout: Saffron}
	with := func(f func(o *Options)) Options { o := s; f(&o); return o }
	for want, o := range map[string]Options{
		"winding: saffron-city has no corridors": with(func(o *Options) { o.Winding = Float(0.5) }),
		"merge: saffron":                         with(func(o *Options) { o.Merge = Float(0.5) }),
		"deadends: saffron":                      with(func(o *Options) { o.DeadEnds = 2 }),
		"loops: saffron":                         with(func(o *Options) { o.Loops = 2 }),
		"shortcuts: saffron":                     with(func(o *Options) { o.Shortcuts = 1 }),
		"service: saffron":                       with(func(o *Options) { o.Service = 0.5 }),
		"one-way 2":                              with(func(o *Options) { o.OneWay = Float(2) }),
		"trap-pads 21":                           with(func(o *Options) { o.TrapPads = 21 }),
		"at most 52":                             with(func(o *Options) { o.Rooms, o.Width, o.Height, o.MinRoom, o.MaxRoom = 60, 200, 100, 2, 4 }),
		"nowhere to send them":                   with(func(o *Options) { o.Rooms, o.TrapPads = 1, 1 }),
		"layout \"maze\"":                        {Layout: "maze"},
		"one-way is for --layout":                {OneWay: Float(0.5)},
		"trap-pads is for --layout":              {TrapPads: 1},
	} {
		if _, err := Generate(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// "rooms" is the default layout, the same as "".
	a := gen(t, Options{Seed: 5, Layout: "rooms"})
	b := gen(t, Options{Seed: 5})
	if a.Command(5) != b.Command(5) || a.Opts.Layout != "" {
		t.Error("rooms layout differs from the default")
	}
	// More trap pads than rooms to send them from.
	if _, err := Generate(Options{Seed: 3, Layout: Saffron, TrapPads: 9, Rooms: 6}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("too many traps: %v", err)
	}
	// Tiny rooms with many links run out of space for pads.
	if _, err := Generate(Options{Seed: 1, Layout: Saffron, Rooms: 40, Width: 120, Height: 60, MinRoom: 2, MaxRoom: 2, Connect: Float(1)}); err != nil && !errors.Is(err, ErrNoRoom) {
		t.Errorf("tiny rooms: %v", err)
	}
}
