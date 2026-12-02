package dungeon

import "testing"

// add-room with a seed digs the new room's corridors, so it is reachable at
// once; without one (files saved before G35) it digs nothing (G35).
func TestAddRoomDigsCorridors(t *testing.T) {
	joined := 0
	for _, seed := range []uint64{1, 2, 3, 4, 5} {
		base := gen(t, Options{Seed: seed, Rooms: 5, Width: 80, Height: 40})
		var spot Rect
		for y := 2; y < base.H-6 && spot.W == 0; y++ {
			for x := 2; x < base.W-6 && spot.W == 0; x++ {
				r := Rect{x, y, 3, 3}
				c := base.Clone()
				if c.addRoom(r) == nil {
					c.finish()
					if i := indexOfRect(c, r); i >= 0 && len(c.Rooms[i].Doors) == 0 {
						spot = r // a spot clear of every passage
					}
				}
			}
		}
		if spot.W == 0 {
			continue
		}
		plain := base.Clone()
		apply(t, plain, Edit{Op: "add-room", X: spot.X, Y: spot.Y, W: 3, H: 3})
		if r := plain.Rooms[indexOfRect(plain, spot)]; r.Depth != -1 {
			t.Errorf("seed %d: with no seed the room should stay unjoined, depth %d", seed, r.Depth)
		}
		d := base.Clone()
		apply(t, d, Edit{Op: "add-room", X: spot.X, Y: spot.Y, W: 3, H: 3, Seed: 77})
		r := d.Rooms[indexOfRect(d, spot)]
		if r.Depth < 1 || len(r.Doors) == 0 {
			t.Errorf("seed %d: new room depth %d doors %d", seed, r.Depth, len(r.Doors))
			continue
		}
		joined++
		roundTrips(t, d)
	}
	if joined == 0 {
		t.Fatal("no map had room for the test")
	}
}

func indexOfRect(d *Dungeon, r Rect) int {
	for i, x := range d.Rooms {
		if x.Rect == r {
			return i
		}
	}
	return -1
}
