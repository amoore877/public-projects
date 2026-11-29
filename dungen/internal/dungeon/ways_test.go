package dungeon

import (
	"errors"
	"strings"
	"testing"
)

// Every way sits where it should, over many seeds: edge ways on the map's
// edge from different rooms, in-room ways on free floor squares, linked
// teleports in pairs away from the entrance, and the count asked for.
func TestWaysPlacement(t *testing.T) {
	for seed := range uint64(60) {
		o := Options{Seed: seed, Rooms: 14, Width: 80, Height: 34, Ways: "edge:2,stairs-down,stairs-up,ladder,shaft,trapdoor,teleport,teleport-out"}
		d := gen(t, o)
		if len(d.Ways) != 1+2+5+2+1 {
			t.Fatalf("seed %d: %d ways", seed, len(d.Ways))
		}
		edgeRooms := map[int]bool{}
		byLabel := map[string]Way{}
		for i, w := range d.Ways {
			if w.Label != string(rune('A'+i)) || (i == 0) != w.Main {
				t.Fatalf("seed %d: way %d is %+v", seed, i, w)
			}
			byLabel[w.Label] = w
			r := d.Rooms[w.Room-1]
			switch w.Kind {
			case "edge":
				q := w.Squares[0]
				if !d.OnEdge(q[0], q[1]) || d.At(q[0], q[1]) != Corridor || edgeRooms[w.Room] {
					t.Fatalf("seed %d: edge way %s at %v", seed, w.Label, q)
				}
				edgeRooms[w.Room] = true
			default:
				want := 1
				if strings.HasPrefix(w.Kind, "stairs") {
					want = 2
				}
				if len(w.Squares) != want {
					t.Fatalf("seed %d: %s has %d squares", seed, w.Kind, len(w.Squares))
				}
				for _, q := range w.Squares {
					if !r.contains(q[0], q[1]) || r.UnderNumber(q[0], q[1]) {
						t.Fatalf("seed %d: %s %s at %v isn't free floor in room %d", seed, w.Kind, w.Label, q, w.Room)
					}
					for _, s := range steps {
						if IsDoor(d.At(q[0]+s[0], q[1]+s[1])) {
							t.Fatalf("seed %d: %s %s next to a door", seed, w.Kind, w.Label)
						}
					}
				}
			}
		}
		for _, w := range d.Ways {
			if w.Kind == "teleport" {
				o := byLabel[w.Link]
				if o.Link != w.Label || o.Room == w.Room || w.Room-1 == d.Entrance {
					t.Fatalf("seed %d: teleport %s ↔ %s (rooms %d, %d)", seed, w.Label, o.Label, w.Room, o.Room)
				}
				// A linked pair counts for depth.
				if a, b := d.Rooms[w.Room-1].Depth, d.Rooms[o.Room-1].Depth; a > b+1 {
					t.Fatalf("seed %d: teleport rooms at depths %d and %d", seed, a, b)
				}
			}
		}
	}
}

// Ways down go deeper than ways up, on average.
func TestWaysByDepth(t *testing.T) {
	down, up := 0, 0
	for seed := range uint64(40) {
		d := gen(t, Options{Seed: seed, Rooms: 14, Width: 80, Height: 34, Ways: "stairs-down,stairs-up"})
		down += d.Rooms[d.Ways[1].Room-1].Depth
		up += d.Rooms[d.Ways[2].Room-1].Depth
	}
	if down <= up+40 {
		t.Errorf("total depth of stairs down %d, stairs up %d", down, up)
	}
}

func TestEntranceKinds(t *testing.T) {
	d := gen(t, Options{Seed: 4, Entrance: "room:5:stairs-down"})
	if w := d.Ways[0]; w.Room != 5 || w.Kind != "stairs-down" || len(w.Squares) != 2 || d.Entrance != 4 {
		t.Errorf("room:5:stairs-down: %+v", w)
	}
	// With a hub, an in-room entrance goes to the room nearest it.
	d = gen(t, Options{Seed: 4, Entrance: "shaft", Hub: 0.5, Rooms: 9})
	want := d.entranceRoomFor(nil) + 1
	if w := d.Ways[0]; w.Kind != "shaft" || w.Room != want {
		t.Errorf("shaft with hub: %+v, want room %d", w, want)
	}
	if d := gen(t, Options{Seed: 4, Entrance: "ladder"}); d.Ways[0].Kind != "ladder" || len(d.Ways[0].Squares) != 1 {
		t.Errorf("ladder: %+v", d.Ways[0])
	}
}

func TestWayErrors(t *testing.T) {
	for want, o := range map[string]Options{
		`unknown kind "portal"`: {Ways: "portal"},
		"needs a count":         {Ways: "edge:0"},
		"at most 25":            {Ways: "teleport:13"},
		"too many ways":         {Ways: "teleport:9223372036854775807"},
		"room must be 1 to 8":   {Entrance: "room:0:shaft"},
		"use edge, room:N":      {Entrance: "room:2:edge"},
	} {
		if _, err := Generate(o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", o, err, want)
		}
	}
	// Linked teleports are never placed in the entrance room, so a 2-room
	// map has nowhere for a pair.
	if _, err := Generate(Options{Seed: 1, Rooms: 2, Width: 30, Height: 16, Ways: "teleport"}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("2-room teleport: %v", err)
	}
	// No space: tiny rooms packed with ways.
	_, err := Generate(Options{Seed: 1, Rooms: 2, Width: 14, Height: 12, MinRoom: 2, MaxRoom: 2, Ways: "shaft:12"})
	if !errors.Is(err, ErrNoRoom) {
		t.Errorf("crowded: %v", err)
	}
}
