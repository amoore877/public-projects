package dungeon

import (
	"strings"
	"testing"
)

func freeFloor(d *Dungeon, room int) (int, int) {
	r := d.Rooms[room]
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if _, _, err := d.Clone().waySquares("ladder", x, y, ""); err == nil {
				return x, y
			}
		}
	}
	return -1, -1
}

func roundTrips(t *testing.T, d *Dungeon) {
	t.Helper()
	data, err := Marshal(d, 5)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := Load(data)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	again, _ := Marshal(back, 5)
	if string(again) != string(data) {
		t.Error("save, load, save differs")
	}
	if r, err := Replay(d.Opts, d.Edits); err != nil {
		t.Errorf("replay: %v", err)
	} else if m, _ := Marshal(r, 5); string(m) != string(data) {
		t.Error("replaying the edits gives a different map")
	}
}

// add-way places a linked teleport pair between two rooms (G34).
func TestAddWayTeleportPair(t *testing.T) {
	d := gen(t, Options{Seed: 3, Rooms: 6})
	ax, ay := freeFloor(d, 0)
	bx, by := freeFloor(d, 3)
	n := len(d.Ways)
	apply(t, d, Edit{Op: "add-way", Kind: "teleport", X: ax, Y: ay, X2: bx, Y2: by})
	if len(d.Ways) != n+2 {
		t.Fatalf("ways %d, want %d", len(d.Ways), n+2)
	}
	a, b := d.Ways[n], d.Ways[n+1]
	if a.Kind != "teleport" || b.Kind != "teleport" || a.Link != b.Label || b.Link != a.Label || a.Room != 1 || b.Room != 4 {
		t.Errorf("pair %+v %+v", a, b)
	}
	roundTrips(t, d)
	// Deleting one end deletes the pair.
	apply(t, d, Edit{Op: "delete-way", Label: a.Label})
	if len(d.Ways) != n {
		t.Errorf("after delete: %d ways, want %d", len(d.Ways), n)
	}
	// Both pads in one room, or a missing second pad, are refused.
	ax2, ay2 := freeFloor(d, 0)
	for want, e := range map[string]Edit{
		"joins two rooms": {Op: "add-way", Kind: "teleport", X: ax, Y: ay, X2: ax2 + 0, Y2: ay2},
		"the other pad":   {Op: "add-way", Kind: "teleport", X: ax, Y: ay, X2: 0, Y2: 0},
		"add-way takes":   {Op: "add-way", Kind: "portal", X: ax, Y: ay},
	} {
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// add-way makes an exit where a corridor meets the edge, or on rock just
// outside one, leading to the room the corridor reaches (G34).
func TestAddWayEdge(t *testing.T) {
	d := gen(t, Options{Seed: 3, Ways: "edge:2"})
	var w Way
	for _, x := range d.Ways[1:] {
		if x.Kind == "edge" {
			w = x
			break
		}
	}
	if w.Label == "" {
		t.Fatal("no second edge way to work with")
	}
	sq := w.Squares[0]
	apply(t, d, Edit{Op: "delete-way", Label: w.Label})
	apply(t, d, Edit{Op: "add-way", Kind: "edge", X: sq[0], Y: sq[1]})
	got := d.Ways[len(d.Ways)-1]
	if got.Kind != "edge" || got.Room != w.Room || got.Side != w.Side || got.Squares[0] != sq {
		t.Errorf("re-added %+v, want room %d side %s", got, w.Room, w.Side)
	}
	if err := d.Apply(Edit{Op: "add-way", Kind: "edge", X: sq[0], Y: sq[1]}); err == nil || !strings.Contains(err.Error(), "already a way out") {
		t.Errorf("twice: %v", err)
	}
	roundTrips(t, d)

	// Rock right outside a corridor becomes the exit's corridor square.
	apply(t, d, Edit{Op: "delete-way", Label: got.Label})
	apply(t, d, Edit{Op: "paint", X: sq[0], Y: sq[1], Cell: "rock"})
	apply(t, d, Edit{Op: "add-way", Kind: "edge", X: sq[0], Y: sq[1]})
	if d.At(sq[0], sq[1]) != Corridor || d.Ways[len(d.Ways)-1].Room != w.Room {
		t.Errorf("rock exit: cell %v way %+v", d.At(sq[0], sq[1]), d.Ways[len(d.Ways)-1])
	}
	roundTrips(t, d)

	for want, e := range map[string]Edit{
		"isn't on the edge":    {Op: "add-way", Kind: "edge", X: d.W / 2, Y: d.H / 2},
		"or rock just outside": {Op: "add-way", Kind: "edge", X: 0, Y: 0},
	} {
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
