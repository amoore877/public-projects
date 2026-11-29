package dungeon

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func gen(t *testing.T, o Options) *Dungeon {
	t.Helper()
	d, err := Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSameSeedSameMap(t *testing.T) {
	a := gen(t, Options{Seed: 7})
	b := gen(t, Options{Seed: 7})
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed gave different maps")
	}
	if c := gen(t, Options{Seed: 8}); reflect.DeepEqual(a.Cells, c.Cells) {
		t.Fatal("different seeds gave the same map")
	}
}

// Every map, over many seeds and sizes, has exactly the rooms asked for,
// apart and inside the map, all joined up, numbered in reading order.
func TestInvariants(t *testing.T) {
	sizes := []Options{
		{},
		{Width: 30, Height: 15, Rooms: 3},
		{Width: 120, Height: 50, Rooms: 25, Loops: 5},
		{Width: 40, Height: 40, Rooms: 12, MinRoom: 2, MaxRoom: 4, Loops: -1},
		{Width: 12, Height: 12, Rooms: 1},
		{Rooms: 6, Entrance: "room:3"},
		{Size: "small", Rooms: 15},
		{Size: "large", Rooms: 6, Width: 90, Height: 40},
		{Aspect: "wide", Fill: 0.9},
		{Aspect: "0.4", Hub: 1},
		{Hub: -0.7, HubFrom: "back", Size: "medium"},
		{Winding: Float(0), Merge: Float(1)},
		{Winding: Float(1), Merge: Float(0), DeadEnds: 6, Rooms: 10, Width: 80, Height: 36},
		{Winding: Float(0.7), DeadEnds: 3},
		{Rooms: 14, Width: 80, Height: 34, Shortcuts: 3, Service: 0.6},
		{Rooms: 20, Width: 100, Height: 44, Connect: Float(0.5), Shortcuts: 2, Service: 1, Winding: Float(0.9)},
		{Connect: Float(0)},
	}
	for _, base := range sizes {
		for seed := range uint64(150) {
			o := base
			o.Seed = seed
			d := gen(t, o)
			checkInvariants(t, d, o)
		}
	}
}

func checkInvariants(t *testing.T, d *Dungeon, o Options) {
	t.Helper()
	_ = o.defaults()
	if len(d.Rooms) != o.Rooms {
		t.Fatalf("seed %d: %d rooms, want %d", d.Seed, len(d.Rooms), o.Rooms)
	}
	for i, r := range d.Rooms {
		if r.Num != i+1 {
			t.Fatalf("seed %d: room %d numbered %d", d.Seed, i, r.Num)
		}
		if i > 0 {
			p := d.Rooms[i-1]
			if p.Y > r.Y || (p.Y == r.Y && p.X > r.X) {
				t.Fatalf("seed %d: rooms %d and %d out of reading order", d.Seed, p.Num, r.Num)
			}
		}
		if r.W < o.MinRoom || r.H < o.MinRoom || r.W > o.MaxRoom || r.H > o.MaxRoom {
			t.Fatalf("seed %d: room %d is %d×%d", d.Seed, r.Num, r.W, r.H)
		}
		if r.X < 1 || r.Y < 1 || r.X+r.W >= d.W || r.Y+r.H >= d.H {
			t.Fatalf("seed %d: room %d's wall leaves the map", d.Seed, r.Num)
		}
		for j, s := range d.Rooms[:i] {
			// Walls never touch: at least one square of rock between them.
			if r.X-1 <= s.X+s.W+1 && s.X-1 <= r.X+r.W+1 && r.Y-1 <= s.Y+s.H+1 && s.Y-1 <= r.Y+r.H+1 {
				t.Fatalf("seed %d: rooms %d and %d touch", d.Seed, r.Num, j+1)
			}
		}
		if o.Rooms > 1 && len(r.Doors) == 0 {
			t.Fatalf("seed %d: room %d has no door", d.Seed, r.Num)
		}
		for _, x := range r.Doors {
			if !IsDoor(d.At(x.X, x.Y)) || d.Owner(x.X, x.Y) != i {
				t.Fatalf("seed %d: room %d door at %d,%d isn't its door", d.Seed, r.Num, x.X, x.Y)
			}
			if (x.X == r.X-1 || x.X == r.X+r.W) && (x.Y == r.Y-1 || x.Y == r.Y+r.H) {
				t.Fatalf("seed %d: room %d has a door on a corner", d.Seed, r.Num)
			}
			for _, n := range x.To {
				if n == r.Num {
					t.Fatalf("seed %d: room %d's door leads to itself", d.Seed, r.Num)
				}
			}
		}
	}
	// The entrance: with "edge", the lowest room, a door out to the bottom
	// edge, and depth 0; every room has a depth.
	e := d.Rooms[d.Entrance]
	if e.Depth != 0 {
		t.Fatalf("seed %d: entrance depth %d", d.Seed, e.Depth)
	}
	if o.Entrance == "edge" {
		outs := 0
		for _, r := range d.Rooms {
			if _, _, _, clear := d.edgeRun(r.Num-1, "S"); r.Y+r.H > e.Y+e.H && clear {
				t.Fatalf("seed %d: room %d is lower than the entrance %d, with a clear way down", d.Seed, r.Num, e.Num)
			}
			for _, x := range r.Doors {
				if x.Outside {
					outs++
				}
			}
		}
		if outs < 1 {
			t.Fatalf("seed %d: no door leads outside", d.Seed)
		}
	}
	for _, r := range d.Rooms {
		if r.Depth < 0 || (r.Num != e.Num && r.Depth == 0) {
			t.Fatalf("seed %d: room %d depth %d", d.Seed, r.Num, r.Depth)
		}
	}
	// Everything open is reachable from room 1.
	seen := make([]bool, len(d.Cells))
	x0, y0 := d.Rooms[0].Center()
	queue := []int{y0*d.W + x0}
	seen[queue[0]] = true
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, s := range steps {
			nx, ny := p%d.W+s[0], p/d.W+s[1]
			if c := d.At(nx, ny); c == Floor || c == Corridor || c == Door {
				// The main network alone reaches everything open on it.
				if q := ny*d.W + nx; !seen[q] {
					seen[q] = true
					queue = append(queue, q)
				}
			}
		}
	}
	checkPassages(t, d)
	for p, c := range d.Cells {
		if (c == Floor || c == Corridor || c == Door) && !seen[p] {
			t.Fatalf("seed %d: square %d,%d can't be reached from room 1", d.Seed, p%d.W, p/d.W)
		}
	}
}

func TestOptionErrors(t *testing.T) {
	for want, o := range map[string]Options{
		"width 5":             {Width: 5},
		"width 500":           {Width: 500},
		"height 3":            {Height: 3},
		"height 101":          {Height: 101},
		"rooms 100":           {Rooms: 100},
		"rooms -1":            {Rooms: -1},
		"min room 1":          {MinRoom: 1},
		"max room 3 is below": {MinRoom: 5, MaxRoom: 3},
		"loops -2":            {Loops: -2},
		"use edge, room:N":    {Entrance: "door"},
		"size \"huge\"":       {Size: "huge"},
		"fill 1.5":            {Fill: 1.5},
		"hub 2":               {Hub: 2},
		"hub-from \"top\"":    {HubFrom: "top"},
		"aspect \"flat\"":     {Aspect: "flat"},
		"aspect \"9\"":        {Aspect: "9"},
		"room must be 1 to 8": {Entrance: "room:9"},
		"fill NaN":            {Fill: math.NaN()},
		"hub NaN":             {Hub: math.NaN()},
		"winding NaN":         {Winding: Float(math.NaN())},
		"merge NaN":           {Merge: Float(math.NaN())},
		"connect NaN":         {Connect: Float(math.NaN())},
		"service NaN":         {Service: math.NaN()},
		"strict NaN":          {Shape: "circle", Strict: Float(math.NaN())},
		"one-way NaN":         {Layout: Saffron, OneWay: Float(math.NaN())},
	} {
		if _, err := Generate(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", o, err, want)
		}
	}
	for _, o := range []Options{
		{Width: 20, Height: 20, Rooms: 50},
		{Width: 12, Height: 12, MinRoom: 10, MaxRoom: 10},
	} {
		if _, err := Generate(o); !errors.Is(err, ErrNoRoom) {
			t.Errorf("%+v: %v, want ErrNoRoom", o, err)
		}
	}
}

func TestOwnerAndSides(t *testing.T) {
	d := gen(t, Options{Seed: 3})
	r := d.Rooms[0]
	if d.Owner(r.X-1, r.Y) != 0 || d.Owner(r.X, r.Y) != -1 || d.Owner(-5, -5) != -1 {
		t.Error("Owner")
	}
	if !d.Horizontal(r.X, r.Y-1) || d.Horizontal(r.X-1, r.Y) || d.Horizontal(r.X, r.Y) {
		t.Error("Horizontal")
	}
	if d.At(-1, 0) != Rock || d.At(d.W, 0) != Rock {
		t.Error("off the map should be rock")
	}
}

// Doors come clockwise from the top-left: N, then E, S, W.
func TestDoorsClockwise(t *testing.T) {
	order := map[string]int{"N": 0, "E": 1, "S": 2, "W": 3}
	for seed := range uint64(50) {
		d := gen(t, Options{Seed: seed, Rooms: 12, Width: 80, Height: 40})
		for _, r := range d.Rooms {
			for i := 1; i < len(r.Doors); i++ {
				if order[r.Doors[i-1].Side] > order[r.Doors[i].Side] {
					t.Fatalf("seed %d room %d: doors %v", seed, r.Num, r.Doors)
				}
			}
		}
	}
}

// checkPassages: secret and servants' passages keep to themselves. Their
// squares never touch a floor or another kind of hidden passage, and each of
// their doors leads somewhere.
func checkPassages(t *testing.T, d *Dungeon) {
	t.Helper()
	for y := range d.H {
		for x := range d.W {
			c := d.At(x, y)
			if c != Tunnel && c != Service {
				continue
			}
			door := SecretDoor
			if c == Service {
				door = ServiceDoor
			}
			for _, s := range steps {
				// Beside a corridor is allowed (the exit search never steps
				// sideways into one); touching a floor or another kind of
				// hidden passage isn't.
				switch n := d.At(x+s[0], y+s[1]); n {
				case Rock, Wall, c, door, Corridor, Door:
				default:
					t.Fatalf("seed %d: passage at %d,%d touches %d", d.Seed, x, y, n)
				}
			}
		}
	}
	for _, r := range d.Rooms {
		for _, x := range r.Doors {
			if x.Kind != "" && len(x.To) == 0 {
				t.Fatalf("seed %d: room %d's %s door leads nowhere", d.Seed, r.Num, x.Kind)
			}
		}
	}
}
