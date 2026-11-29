package dungeon

import (
	"reflect"
	"strings"
	"testing"
)

func apply(t *testing.T, d *Dungeon, e Edit) {
	t.Helper()
	if err := d.Apply(e); err != nil {
		t.Fatalf("%+v: %v", e, err)
	}
}

// reachable checks every room still has a depth from the entrance.
func reachable(t *testing.T, d *Dungeon, what string) {
	t.Helper()
	for _, r := range d.Rooms {
		if r.Depth < 0 {
			t.Fatalf("seed %d after %s: room %d can't be reached", d.Seed, what, r.Num)
		}
	}
}

func TestPaint(t *testing.T) {
	d := gen(t, Options{Seed: 3})
	r := d.Rooms[1]
	x, y := r.X, r.Y
	apply(t, d, Edit{Op: "paint", X: x, Y: y, Cell: "rock"}) // a pillar
	if d.At(x, y) != Rock {
		t.Fatal("pillar")
	}
	apply(t, d, Edit{Op: "paint", X: x + 1, Y: r.Y - 1, Cell: "secret-door"})
	apply(t, d, Edit{Op: "paint", X: 1, Y: 1, Cell: "tunnel"})
	if len(d.Edits) != 3 {
		t.Errorf("%d edits recorded", len(d.Edits))
	}
	w := d.Ways[0].Squares[0]
	for want, e := range map[string]Edit{
		"cell \"lava\"":          {Op: "paint", X: 1, Y: 1, Cell: "lava"},
		"off the 60×30 map":      {Op: "paint", X: 60, Y: 1, Cell: "rock"},
		"floor takes floor":      {Op: "paint", X: x + 1, Y: y + 1, Cell: "door"},
		"wall takes wall":        {Op: "paint", X: r.X - 1, Y: r.Y + 1, Cell: "floor"},
		"corner of room":         {Op: "paint", X: r.X - 1, Y: r.Y - 1, Cell: "door"},
		"outside any room":       {Op: "paint", X: 1, Y: 1, Cell: "door"},
		"a way is at":            {Op: "paint", X: w[0], Y: w[1], Cell: "rock"},
		"unknown edit \"smash\"": {Op: "smash"},
	} {
		before := d.Clone()
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
		if !reflect.DeepEqual(before, d) {
			t.Errorf("%s: a refused edit changed the map", want)
		}
	}
}

// Adding a room carves it, turns a corridor crossing its wall into doors,
// renumbers in reading order, and notes, ways and the entrance follow.
func TestAddAndDeleteRoom(t *testing.T) {
	d := gen(t, Options{Seed: 3, Width: 80, Height: 40, Rooms: 6, Ways: "stairs-down,ladder"})
	for i := range d.Rooms {
		apply(t, d, Edit{Op: "note", Room: i + 1, Note: "  note " + d.Rooms[i].Rect.String() + " "})
	}
	entrance := d.Rooms[d.Entrance].Rect
	// Find a free spot for a 3×3 room.
	var spot Rect
	for y := 1; y < d.H-5 && spot.W == 0; y++ {
		for x := 1; x < d.W-5 && spot.W == 0; x++ {
			c := Rect{x, y, 3, 3}
			if d.addRoomFits(c) {
				spot = c
			}
		}
	}
	if spot.W == 0 {
		t.Fatal("no free spot")
	}
	apply(t, d, Edit{Op: "add-room", X: spot.X, Y: spot.Y, W: 3, H: 3})
	if len(d.Rooms) != 7 || d.Rooms[d.Entrance].Rect != entrance {
		t.Fatalf("%d rooms, entrance %v", len(d.Rooms), d.Rooms[d.Entrance].Rect)
	}
	for _, r := range d.Rooms {
		if r.Rect != spot && r.Note != "note "+r.Rect.String() {
			t.Errorf("room %d's note %q didn't follow it", r.Num, r.Note)
		}
		if r.Rect == spot && (r.Note != "" || len(r.Doors) != 0) {
			t.Errorf("new room %+v", r)
		}
	}
	checkWaysFollow(t, d)
	for _, w := range d.Ways[1:] {
		apply(t, d, Edit{Op: "delete-room", Room: w.Room})
		break
	}
	if len(d.Rooms) != 6 || len(d.Ways) != 2 {
		t.Errorf("after delete: %d rooms, %d ways", len(d.Rooms), len(d.Ways))
	}
	checkWaysFollow(t, d)
	for want, e := range map[string]Edit{
		"doesn't fit on the map": {Op: "add-room", X: 0, Y: 1, W: 3, H: 3},
		"is too close":           {Op: "add-room", X: d.Rooms[0].X, Y: d.Rooms[0].Y, W: 2, H: 2},
		"is the entrance":        {Op: "delete-room", Room: d.Entrance + 1},
		"room 9 doesn't exist":   {Op: "note", Room: 9},
	} {
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// A corridor crossing a new room's wall becomes a door.
	e := gen(t, Options{Seed: 5, Width: 80, Height: 40, Rooms: 4})
	for p, c := range e.Cells {
		x, y := p%e.W, p/e.W
		if c == Corridor && e.At(x+1, y) == Corridor && e.At(x+2, y) == Corridor && e.At(x-1, y) == Corridor && e.At(x-2, y) == Corridor {
			if r := (Rect{x, y - 1, 1, 3}); e.addRoomFits(r) {
				apply(t, e, Edit{Op: "add-room", X: r.X, Y: r.Y, W: 1, H: 3})
				if e.At(x-1, y) != Door || e.At(x+1, y) != Door {
					t.Errorf("crossing corridor: %v %v", e.At(x-1, y), e.At(x+1, y))
				}
				return
			}
		}
	}
	t.Error("no straight corridor to build over")
}

// addRoomFits reports whether add-room would take r, without making it.
func (d *Dungeon) addRoomFits(r Rect) bool { return d.Clone().addRoom(r) == nil }

func (r Rect) String() string {
	return strings.Join([]string{itoa(r.X), itoa(r.Y), itoa(r.W), itoa(r.H)}, ",")
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func checkWaysFollow(t *testing.T, d *Dungeon) {
	t.Helper()
	if d.Ways[0].Room-1 != d.Entrance {
		t.Fatalf("entrance way in room %d, entrance %d", d.Ways[0].Room, d.Entrance+1)
	}
	for _, w := range d.Ways {
		if w.Kind == "edge" {
			continue
		}
		for _, q := range w.Squares {
			if !d.Rooms[w.Room-1].contains(q[0], q[1]) {
				t.Fatalf("way %s isn't in its room %d", w.Label, w.Room)
			}
		}
	}
}

// Re-rolling a room's corridors or an area keeps every room reachable, over
// many seeds, and the same seed re-rolls the same way.
func TestReroll(t *testing.T) {
	changed := 0
	for seed := range uint64(40) {
		d := gen(t, Options{Seed: seed, Rooms: 12, Width: 80, Height: 40, Loops: 2})
		before := d.Clone()
		n := 1 + int(seed)%12
		apply(t, d, Edit{Op: "reroll-room", Room: n, Seed: seed + 100})
		reachable(t, d, "reroll-room")
		if !reflect.DeepEqual(before.Cells, d.Cells) {
			changed++
		}
		again := before.Clone()
		apply(t, again, Edit{Op: "reroll-room", Room: n, Seed: seed + 100})
		if !reflect.DeepEqual(again.Cells, d.Cells) {
			t.Fatalf("seed %d: the same re-roll differs", seed)
		}
		area := Rect{0, 0, 40, 40}
		if d.Rooms[d.Entrance].X < 40 {
			area.X = 40
		}
		err := d.Apply(Edit{Op: "reroll-area", X: area.X, Y: area.Y, W: area.W, H: area.H, Seed: seed})
		if err != nil && !strings.Contains(err.Error(), "can't hold") && !strings.Contains(err.Error(), "no room lies") {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if err == nil {
			reachable(t, d, "reroll-area")
			if len(d.Rooms) != 12 {
				t.Fatalf("seed %d: %d rooms after reroll-area", seed, len(d.Rooms))
			}
		}
	}
	if changed < 20 {
		t.Errorf("only %d of 40 re-rolls changed anything", changed)
	}
	d := gen(t, Options{Seed: 1})
	for want, e := range map[string]Edit{
		"no room lies wholly":  {Op: "reroll-area", X: 0, Y: 0, W: 2, H: 2},
		"area 0×2 is empty":    {Op: "reroll-area", W: 0, H: 2},
		"is the entrance":      {Op: "reroll-area", X: 0, Y: 0, W: 60, H: 30},
		"room 0 doesn't exist": {Op: "reroll-room"},
	} {
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	s := gen(t, Options{Seed: 1, Layout: Saffron})
	if err := s.Apply(Edit{Op: "reroll-room", Room: 1}); err == nil || !strings.Contains(err.Error(), "no corridors") {
		t.Errorf("saffron reroll: %v", err)
	}
	// Deleting a room in saffron-city takes its pads with it.
	before := len(s.Links)
	other := 1
	if s.Entrance == 0 {
		other = 2
	}
	apply(t, s, Edit{Op: "delete-room", Room: other})
	if len(s.Links) >= before {
		t.Error("pads stayed")
	}
	for _, l := range s.Links {
		if l.From > len(s.Rooms) || l.To > len(s.Rooms) || l.From < 1 || l.To < 1 {
			t.Fatalf("pad %+v after delete", l)
		}
	}
}

func TestWayEdits(t *testing.T) {
	d := gen(t, Options{Seed: 3, Rooms: 8, Ways: "teleport,ladder"})
	r := d.Rooms[2]
	free := func(r Room) (int, int) {
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x+1 < r.X+r.W; x++ {
				if !d.wayOn(x, y) && !d.wayOn(x+1, y) && d.At(x, y) == Floor && d.At(x+1, y) == Floor {
					return x, y
				}
			}
		}
		t.Fatal("no free floor")
		return 0, 0
	}
	x, y := free(r)
	apply(t, d, Edit{Op: "add-way", Kind: "stairs-down", X: x, Y: y})
	w := d.Ways[len(d.Ways)-1]
	if w.Label != "E" || w.Room != r.Num || len(w.Squares) != 2 {
		t.Fatalf("added %+v", w)
	}
	x2, y2 := free(d.Rooms[4])
	apply(t, d, Edit{Op: "move-way", Label: "E", X: x2, Y: y2})
	if w := d.Ways[len(d.Ways)-1]; w.Room != 5 || w.Squares[0] != [2]int{x2, y2} {
		t.Fatalf("moved %+v", w)
	}
	apply(t, d, Edit{Op: "delete-way", Label: "B"}) // a teleport: its pair goes too
	if len(d.Ways) != 3 {
		t.Fatalf("%d ways after deleting a teleport", len(d.Ways))
	}
	apply(t, d, Edit{Op: "add-way", Kind: "shaft", X: x, Y: y})
	if d.Ways[len(d.Ways)-1].Label != "B" {
		t.Errorf("the free label B wasn't reused: %+v", d.Ways)
	}
	for want, e := range map[string]Edit{
		"add-way takes":                  {Op: "add-way", Kind: "edge"},
		"isn't free floor":               {Op: "add-way", Kind: "ladder", X: 0, Y: 0},
		"doesn't exist":                  {Op: "move-way", Label: "Q"},
		"can't be moved":                 {Op: "move-way", Label: "A"},
		"main entrance and can't":        {Op: "delete-way", Label: "A"},
		"need two squares of free floor": {Op: "add-way", Kind: "stairs-up", X: r.X + r.W - 1, Y: r.Y + r.H - 1},
	} {
		if err := d.Apply(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// The main entrance moves with an in-room entrance, and so does the
	// entrance room.
	s := gen(t, Options{Seed: 3, Entrance: "shaft"})
	tx, ty := free(s.Rooms[0])
	if s.Entrance == 0 {
		tx, ty = free(s.Rooms[1])
	}
	apply(t, s, Edit{Op: "move-way", Label: "A", X: tx, Y: ty})
	if s.Ways[0].Room-1 != s.Entrance || s.Rooms[s.Entrance].Depth != 0 {
		t.Error("entrance didn't follow its way")
	}
}

// A saved map's edit list, with its options, makes the same map again.
func TestReplay(t *testing.T) {
	o := Options{Seed: 9, Rooms: 10, Width: 70, Height: 34}
	d := gen(t, o)
	r := d.Rooms[3]
	for _, e := range []Edit{
		{Op: "note", Room: 2, Note: "Ogre larder"},
		{Op: "paint", X: r.X, Y: r.Y, Cell: "rock"},
		{Op: "reroll-room", Room: 5, Seed: 77},
		{Op: "reroll-area", X: 0, Y: 0, W: 35, H: 17, Seed: 5},
	} {
		if err := d.Apply(e); err != nil && e.Op != "reroll-area" {
			t.Fatal(err)
		}
	}
	data, _ := Marshal(d, 5)
	back, _, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Replay(back.Opts, back.Edits)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Cells, back.Cells) || !reflect.DeepEqual(again.Rooms, back.Rooms) {
		t.Error("replay differs from the saved map")
	}
	if _, err := Replay(back.Opts, []Edit{{Op: "note", Room: 99}}); err == nil || !strings.Contains(err.Error(), "edit 1 (note)") {
		t.Errorf("bad replay: %v", err)
	}
	if _, err := Replay(Options{Rooms: -1}, nil); err == nil {
		t.Error("bad options replayed")
	}
}

// Re-rolling on a map with secret and servants' passages never routes the
// main network through them: every room stays reachable, or the re-roll is
// refused and nothing changes. (A re-roll once joined a room only through a
// servants' passage, which depth doesn't follow.)
func TestRerollBesideHiddenPassages(t *testing.T) {
	made, refused := 0, 0
	for seed := range uint64(30) {
		base := gen(t, Options{Seed: seed, Rooms: 14, Width: 80, Height: 34, Shortcuts: 2, Service: 0.8})
		for n := 1; n <= len(base.Rooms); n++ {
			d := base.Clone()
			if err := d.Apply(Edit{Op: "reroll-room", Room: n, Seed: seed*100 + uint64(n)}); err != nil {
				if !strings.Contains(err.Error(), "no way to dig") || !reflect.DeepEqual(d, base) {
					t.Fatalf("seed %d room %d: %v", seed, n, err)
				}
				refused++
				continue
			}
			made++
			reachable(t, d, "reroll-room beside hidden passages")
		}
	}
	if made < 10*refused {
		t.Errorf("%d re-rolls made, %d refused", made, refused)
	}
	// The palace map from the browser check: room 9 lost its corridor.
	d, err := Generate(Options{Seed: 4, Symmetry: "mirror-x", Rooms: 11, Width: 71, Height: 40, Hub: 1, Fill: 0.6, Winding: Float(0), Service: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	for n := range d.Rooms {
		c := d.Clone()
		if c.Apply(Edit{Op: "reroll-room", Room: n + 1, Seed: 1234}) == nil {
			reachable(t, c, "palace reroll")
		}
	}
}
