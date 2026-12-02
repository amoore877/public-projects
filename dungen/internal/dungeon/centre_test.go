package dungeon

import (
	"errors"
	"testing"
)

// A middle room as wide as a narrow mirror-x map, inside a shape, used to
// index the mask outside the map before the bounds check. It must refuse
// with ErrNoRoom instead of panicking.
func TestCentreRoomTooWideRefuses(t *testing.T) {
	for _, shape := range []string{"circle", "diamond", "octagon", "poly:5", ""} {
		for seed := uint64(1); seed <= 20; seed++ {
			o := Options{Seed: seed, Width: 12, Height: 30, Rooms: 3, Size: "large", Shape: shape, Symmetry: "mirror-x"}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("shape %q seed %d panicked: %v", shape, seed, r)
					}
				}()
				if _, err := Generate(o); err != nil && !errors.Is(err, ErrNoRoom) {
					t.Errorf("shape %q seed %d: %v, want ErrNoRoom or a map", shape, seed, err)
				}
			}()
		}
	}
	// Every symmetry with a middle room, on maps too small for it.
	for _, sym := range []string{"mirror-x", "mirror-y", "rot2", "rot4", "quad"} {
		for _, wh := range [][2]int{{12, 12}, {12, 30}, {30, 12}} {
			o := Options{Seed: 1, Width: wh[0], Height: wh[1], Rooms: 5, MinRoom: 9, MaxRoom: 11, Shape: "circle", Symmetry: sym}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s %dx%d panicked: %v", sym, wh[0], wh[1], r)
					}
				}()
				_, _ = Generate(o)
			}()
		}
	}
}
