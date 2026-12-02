package dungeon

import (
	"strings"
	"testing"
)

func depths(d *Dungeon) map[Rect]int {
	out := make(map[Rect]int, len(d.Rooms))
	for _, r := range d.Rooms {
		out[r.Rect] = r.Depth
	}
	return out
}

// add-room used to wall over a passage running through a corner of the new
// room's walls, cutting rooms off. It now refuses such a room, and any room
// it does take keeps every reachable room reachable.
func TestAddRoomNeverCutsPassages(t *testing.T) {
	// The case from the bug hunt: seed 0, 6 rooms, a 2×1 room at 43,14.
	d := gen(t, Options{Seed: 0, Rooms: 6})
	if err := d.Apply(Edit{Op: "add-room", X: 43, Y: 14, W: 2, H: 1}); err == nil {
		t.Errorf("add-room 43,14 2×1 accepted; depths now %v", depths(d))
	} else if !strings.Contains(err.Error(), "corner") {
		t.Errorf("add-room 43,14 2×1: %v, want the corner refusal", err)
	}

	// Every spot on a few maps: an accepted room never makes a room that was
	// reachable unreachable.
	for _, seed := range []uint64{0, 1, 2, 3} {
		base := gen(t, Options{Seed: seed, Rooms: 6})
		before := depths(base)
		for y := 1; y < base.H-2; y++ {
			for x := 1; x < base.W-2; x++ {
				for _, wh := range [][2]int{{1, 1}, {2, 1}, {1, 3}, {4, 4}} {
					c := base.Clone()
					if c.Apply(Edit{Op: "add-room", X: x, Y: y, W: wh[0], H: wh[1]}) != nil {
						continue
					}
					after := depths(c)
					for r, dep := range before {
						if dep >= 0 && after[r] < 0 {
							t.Fatalf("seed %d: add-room %d,%d %dx%d cut the room at %v off", seed, x, y, wh[0], wh[1], r)
						}
					}
				}
			}
		}
	}
}
