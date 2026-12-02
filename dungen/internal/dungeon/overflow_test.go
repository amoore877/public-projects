package dungeon

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

// within fails the test if f doesn't return quickly: an overflowed bounds
// check used to send doors() into a loop from MaxInt down.
func within(t *testing.T, what string, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s hung", what)
		return nil
	}
}

// Sizes near MaxInt overflow X+W; edits and files must refuse them.
func TestHugeSizesAreRefused(t *testing.T) {
	d := gen(t, Options{Seed: 1})
	for _, e := range []Edit{
		{Op: "add-room", X: 1, Y: 1, W: math.MaxInt, H: 1},
		{Op: "add-room", X: 1, Y: 1, W: 1, H: math.MaxInt},
		{Op: "add-room", X: math.MaxInt, Y: 1, W: 1, H: 1},
		{Op: "add-room", X: 2, Y: 2, W: math.MaxInt - 1, H: math.MaxInt - 1},
		{Op: "reroll-area", X: 1, Y: 1, W: math.MaxInt, H: 3},
		{Op: "reroll-area", X: math.MaxInt, Y: 1, W: 3, H: 3},
	} {
		if err := within(t, e.Op, func() error { return d.Clone().Apply(e) }); err == nil {
			t.Errorf("%+v accepted", e)
		}
	}

	data, _ := Marshal(d, 5)
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	for _, set := range []func(r *FileRoom){
		func(r *FileRoom) { r.W = math.MaxInt },
		func(r *FileRoom) { r.H = math.MaxInt },
		func(r *FileRoom) { r.X = math.MaxInt },
	} {
		g := f
		g.Rooms = append([]FileRoom(nil), f.Rooms...)
		set(&g.Rooms[0])
		bad, _ := json.Marshal(g)
		if err := within(t, "Load", func() error { _, _, err := Load(bad); return err }); err == nil {
			t.Errorf("file with room %+v loaded", g.Rooms[0])
		}
	}
}
