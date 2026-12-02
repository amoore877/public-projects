package dungeon

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

// Edit is one hand edit to a map (G20). Op says which, and the other
// fields are its arguments:
//
//   - paint X,Y Cell: set one square. Room floors take floor or rock (a
//     pillar); room walls take wall or a door of any kind, but not on a
//     corner; anywhere else takes rock, corridor, tunnel or service.
//   - add-room X,Y,W,H: a room with that floor, walled, with a square of
//     rock to the next room. Passages crossing its wall become doors.
//   - delete-room Room: the room, its doors and its ways become rock; its
//     corridors are left as they are.
//   - note Room Note: the room's key text.
//   - reroll-room Room Seed: dig the room's corridors again: its doors are
//     walled up, the corridors that led only to them are filled in, and new
//     ones are dug to the rooms it reached.
//   - reroll-area X,Y,W,H Seed: replace the rooms inside the area with as
//     many new ones, joined to each other and to the rooms the old ones
//     reached.
//   - add-way Kind X,Y: an in-room way (not a linked teleport) on the floor;
//     stairs take X,Y and the square to the right, or below.
//   - move-way Label X,Y: move an in-room way within its room or to another.
//   - delete-way Label: remove a way other than the main entrance; a linked
//     teleport goes with its pair.
//
// Rooms are renumbered in reading order after adding or deleting one, and
// notes, ways and pads follow their rooms.
type Edit struct {
	Op    string `json:"op"`
	X     int    `json:"x,omitempty"`
	Y     int    `json:"y,omitempty"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Room  int    `json:"room,omitempty"`
	Cell  string `json:"cell,omitempty"`
	Note  string `json:"note,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Seed  uint64 `json:"seed,omitempty"`
	// X2, Y2 are the second pad of an add-way teleport pair (G34).
	X2 int `json:"x2,omitempty"`
	Y2 int `json:"y2,omitempty"`
}

// EditOps are the kinds of Edit.
var EditOps = []string{"paint", "add-room", "delete-room", "note", "reroll-room", "reroll-area", "add-way", "move-way", "delete-way"}

// CellNames are the names paint takes, for each kind of square.
var CellNames = map[string]Cell{
	"rock": Rock, "floor": Floor, "corridor": Corridor, "door": Door, "wall": Wall,
	"tunnel": Tunnel, "secret-door": SecretDoor, "service": Service, "service-door": ServiceDoor,
}

// Apply makes an edit and records it in Edits, or leaves the map as it was
// and says why not.
func (d *Dungeon) Apply(e Edit) error {
	c := d.Clone()
	var err error
	switch e.Op {
	case "paint":
		err = c.paint(e)
	case "add-room":
		if err = c.addRoom(Rect{e.X, e.Y, e.W, e.H}); err == nil && e.Seed != 0 {
			c.joinNewRoom(Rect{e.X, e.Y, e.W, e.H}, e.Seed)
		}
	case "delete-room":
		err = c.deleteRoom(e.Room)
	case "note":
		if err = c.checkRoom(e.Room); err == nil {
			c.Rooms[e.Room-1].Note = strings.TrimSpace(e.Note)
		}
	case "reroll-room":
		err = c.rerollRoom(e.Room, e.Seed)
	case "reroll-area":
		err = c.rerollArea(Rect{e.X, e.Y, e.W, e.H}, e.Seed)
	case "add-way":
		err = c.addWayAt(e.Kind, e.X, e.Y, e.X2, e.Y2)
	case "move-way":
		err = c.moveWay(e.Label, e.X, e.Y)
	case "delete-way":
		err = c.deleteWay(e.Label)
	default:
		err = fmt.Errorf("unknown edit %q; use %s", e.Op, strings.Join(EditOps, ", "))
	}
	if err != nil {
		return err
	}
	c.finish()
	c.Edits = append(c.Edits, e)
	*d = *c
	return nil
}

// Replay generates the map for o and applies edits to it in turn.
func Replay(o Options, edits []Edit) (*Dungeon, error) {
	d, err := Generate(o)
	if err != nil {
		return nil, err
	}
	for i, e := range edits {
		if err := d.Apply(e); err != nil {
			return nil, fmt.Errorf("edit %d (%s): %w", i+1, e.Op, err)
		}
	}
	return d, nil
}

// Clone is a deep copy of d, for undo.
func (d *Dungeon) Clone() *Dungeon {
	c := *d
	c.Cells = slices.Clone(d.Cells)
	c.owner = slices.Clone(d.owner)
	c.rects = slices.Clone(d.rects)
	c.Rooms = slices.Clone(d.Rooms)
	for i := range c.Rooms {
		c.Rooms[i].Doors = slices.Clone(d.Rooms[i].Doors)
	}
	c.Ways = slices.Clone(d.Ways)
	for i := range c.Ways {
		c.Ways[i].Squares = slices.Clone(d.Ways[i].Squares)
	}
	c.Links = slices.Clone(d.Links)
	c.Edits = slices.Clone(d.Edits)
	return &c
}

func (d *Dungeon) checkRoom(n int) error {
	if n < 1 || n > len(d.Rooms) {
		return fmt.Errorf("room %d doesn't exist; rooms are 1 to %d", n, len(d.Rooms))
	}
	return nil
}

func (d *Dungeon) onMap(x, y int) error {
	if x < 0 || y < 0 || x >= d.W || y >= d.H {
		return fmt.Errorf("%d,%d is off the %d×%d map", x, y, d.W, d.H)
	}
	return nil
}

// roomAt returns the index of the room whose floor (or, with walls, whose
// wall) is at x, y, or -1.
func (d *Dungeon) roomAt(x, y int, walls bool) int {
	for i, r := range d.Rooms {
		if r.contains(x, y) || (walls && Rect{r.X - 1, r.Y - 1, r.W + 2, r.H + 2}.contains(x, y)) {
			return i
		}
	}
	return -1
}

// wayOn reports whether a way or pad uses the square x, y.
func (d *Dungeon) wayOn(x, y int) bool {
	_, way := d.WayAt(x, y)
	_, pad := d.PadAt(x, y)
	return way || pad
}

func (d *Dungeon) paint(e Edit) error {
	c, ok := CellNames[e.Cell]
	if !ok {
		return fmt.Errorf("cell %q: use rock, floor, corridor, door, wall, tunnel, secret-door, service or service-door", e.Cell)
	}
	x, y := e.X, e.Y
	if err := d.onMap(x, y); err != nil {
		return err
	}
	if d.wayOn(x, y) {
		return fmt.Errorf("a way is at %d,%d; move or delete it first", x, y)
	}
	i := d.roomAt(x, y, true)
	switch {
	case i >= 0 && d.Rooms[i].contains(x, y):
		if c != Floor && c != Rock {
			return fmt.Errorf("room %d's floor takes floor or rock, not %s", i+1, e.Cell)
		}
	case i >= 0:
		if c != Wall && !IsDoor(c) {
			return fmt.Errorf("room %d's wall takes wall or a door, not %s", i+1, e.Cell)
		}
		if r := d.Rooms[i]; IsDoor(c) && (x == r.X-1 || x == r.X+r.W) && (y == r.Y-1 || y == r.Y+r.H) {
			return fmt.Errorf("%d,%d is a corner of room %d; doors can't go on corners", x, y, i+1)
		}
	default:
		if c != Rock && c != Corridor && c != Tunnel && c != Service {
			return fmt.Errorf("%d,%d is outside any room, which takes rock, corridor, tunnel or service, not %s", x, y, e.Cell)
		}
	}
	d.Cells[y*d.W+x] = c
	if i >= 0 {
		d.owner[y*d.W+x] = i
	}
	return nil
}

// addRoom carves a room with floor r, if it fits.
func (d *Dungeon) addRoom(r Rect) error {
	if r.W < 1 || r.H < 1 || r.X < 1 || r.Y < 1 || r.W > d.W-1-r.X || r.H > d.H-1-r.Y { // subtract: X+W can overflow
		return fmt.Errorf("a %d×%d room at %d,%d doesn't fit on the map with its walls", r.W, r.H, r.X, r.Y)
	}
	if len(d.Rooms) >= MaxRooms {
		return fmt.Errorf("a map can have at most %d rooms", MaxRooms)
	}
	for i, s := range d.Rooms {
		if r.X-1 <= s.X+s.W+1 && s.X-1 <= r.X+r.W+1 && r.Y-1 <= s.Y+s.H+1 && s.Y-1 <= r.Y+r.H+1 {
			return fmt.Errorf("room %d is too close; rooms need a square of rock between their walls", i+1)
		}
	}
	ring := Rect{r.X - 1, r.Y - 1, r.W + 2, r.H + 2}
	for _, w := range d.Ways {
		for _, q := range w.Squares {
			if ring.contains(q[0], q[1]) {
				return fmt.Errorf("way %s is in the way", w.Label)
			}
		}
	}
	// A passage through a corner of the new walls can't become a door (it
	// wouldn't open onto the floor), and walling it would cut the passage.
	for _, q := range [][2]int{{r.X - 1, r.Y - 1}, {r.X + r.W, r.Y - 1}, {r.X - 1, r.Y + r.H}, {r.X + r.W, r.Y + r.H}} {
		if c := d.At(q[0], q[1]); c != Rock && c != Wall {
			return fmt.Errorf("a passage runs through the room's corner at %d,%d; move or resize the room so its walls cross passages away from the corners", q[0], q[1])
		}
	}
	d.carveOver(r, len(d.Rooms))
	d.Rooms = append(d.Rooms, Room{Rect: r})
	d.renumber()
	return nil
}

// joinNewRoom digs a corridor from a room just added with floor r to its
// nearest room, as reroll-room would, when it has no door of its own yet
// (a passage crossing its wall already gives it one). With no seed, as in
// files saved before this, add-room digs nothing, so they replay the same.
// If no corridor can be dug the room stays, unjoined (G35).
func (d *Dungeon) joinNewRoom(r Rect, seed uint64) {
	if d.Opts.IsSaffron() || len(d.Rooms) < 2 {
		return
	}
	d.finish()
	n := slices.IndexFunc(d.Rooms, func(x Room) bool { return x.Rect == r }) + 1
	if n < 1 || len(d.Rooms[n-1].Doors) > 0 {
		return
	}
	try := d.Clone()
	if try.rerollRoom(n, seed) == nil {
		*d = *try
	}
}

// carveOver carves room i with floor r over whatever is there: passages
// crossing its wall become doors of their kind, except at corners.
func (d *Dungeon) carveOver(r Rect, i int) {
	for y := r.Y - 1; y <= r.Y+r.H; y++ {
		for x := r.X - 1; x <= r.X+r.W; x++ {
			p := y*d.W + x
			corner := (x == r.X-1 || x == r.X+r.W) && (y == r.Y-1 || y == r.Y+r.H)
			switch {
			case r.contains(x, y):
				d.Cells[p] = Floor
			case !corner && d.Cells[p] == Corridor:
				d.Cells[p] = Door
			case !corner && d.Cells[p] == Tunnel:
				d.Cells[p] = SecretDoor
			case !corner && d.Cells[p] == Service:
				d.Cells[p] = ServiceDoor
			default:
				d.Cells[p] = Wall
			}
			d.owner[p] = i
		}
	}
}

func (d *Dungeon) deleteRoom(n int) error {
	if err := d.checkRoom(n); err != nil {
		return err
	}
	if n-1 == d.Entrance {
		return fmt.Errorf("room %d is the entrance and can't be deleted", n)
	}
	d.clearRooms(map[int]bool{n - 1: true})
	return nil
}

// clearRooms turns the given rooms to rock, with their ways and pads, and
// renumbers the rest. The entrance must not be among them.
func (d *Dungeon) clearRooms(gone map[int]bool) {
	for i := range gone {
		r := d.Rooms[i]
		for y := r.Y - 1; y <= r.Y+r.H; y++ {
			for x := r.X - 1; x <= r.X+r.W; x++ {
				d.Cells[y*d.W+x] = Rock
			}
		}
	}
	dropped := map[string]bool{}
	for _, w := range d.Ways {
		if gone[w.Room-1] {
			dropped[w.Label] = true
			if w.Link != "" {
				dropped[w.Link] = true
			}
		}
	}
	d.Ways = slices.DeleteFunc(d.Ways, func(w Way) bool { return dropped[w.Label] })
	d.Links = slices.DeleteFunc(d.Links, func(l Link) bool { return gone[l.From-1] || gone[l.To-1] })
	keep := d.Rooms[:0:0]
	num := map[int]int{} // old number to index in keep
	for i, r := range d.Rooms {
		if !gone[i] {
			num[r.Num] = len(keep)
			keep = append(keep, r)
		}
	}
	for i := range d.Ways {
		d.Ways[i].Room = num[d.Ways[i].Room] + 1
	}
	for i := range d.Links {
		d.Links[i].From, d.Links[i].To = num[d.Links[i].From]+1, num[d.Links[i].To]+1
	}
	d.Entrance = num[d.Rooms[d.Entrance].Num]
	for i := range keep {
		keep[i].Num = i + 1
	}
	d.Rooms = keep
	d.renumber()
}

// renumber puts the rooms in reading order and numbers them, with their
// ways, pads, owners and the entrance following them. Rooms' Num fields
// must be their current numbers (new rooms may have 0).
func (d *Dungeon) renumber() {
	entrance := d.Rooms[d.Entrance].Rect
	order := make([]int, len(d.Rooms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if ra, rb := d.Rooms[a], d.Rooms[b]; ra.Y != rb.Y {
			return ra.Y - rb.Y
		} else {
			return ra.X - rb.X
		}
	})
	newNum := map[int]int{}
	rooms := make([]Room, len(d.Rooms))
	for n, i := range order {
		if old := d.Rooms[i].Num; old > 0 {
			newNum[old] = n + 1
		}
		rooms[n] = d.Rooms[i]
		rooms[n].Num = n + 1
		if rooms[n].Rect == entrance {
			d.Entrance = n
		}
	}
	for i := range d.Ways {
		d.Ways[i].Room = newNum[d.Ways[i].Room]
	}
	for i := range d.Links {
		d.Links[i].From, d.Links[i].To = newNum[d.Links[i].From], newNum[d.Links[i].To]
	}
	d.Rooms = rooms
	d.rects = make([]Rect, len(rooms))
	for i, r := range rooms {
		d.rects[i] = r.Rect
		for y := r.Y - 1; y <= r.Y+r.H; y++ {
			for x := r.X - 1; x <= r.X+r.W; x++ {
				d.owner[y*d.W+x] = i
			}
		}
	}
}

// hallsFor sets the corridor costs from the map's options, for digging
// after it was made, and refuses a map with no corridors.
func (d *Dungeon) hallsFor(rng *rand.Rand) error {
	if d.Opts.IsSaffron() {
		return fmt.Errorf("a %s map has no corridors to re-roll", Saffron)
	}
	o := d.Opts
	if o.Winding == nil {
		o.Winding = Float(0.2)
	}
	if o.Merge == nil {
		o.Merge = Float(0.8)
	}
	d.halls = newHalls(rng, o, len(d.Cells))
	return nil
}

func editRNG(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) }

func (d *Dungeon) rerollRoom(n int, seed uint64) error {
	if err := d.checkRoom(n); err != nil {
		return err
	}
	rng := editRNG(seed)
	if err := d.hallsFor(rng); err != nil {
		return err
	}
	i := n - 1
	targets := map[int]bool{}
	for _, x := range d.Rooms[i].Doors {
		if x.Kind == "" && !x.Outside {
			for _, t := range x.To {
				targets[t-1] = true
			}
		}
	}
	d.unhook([]int{i}, nil)
	if len(targets) == 0 && len(d.Rooms) > 1 {
		targets[d.nearestRoom(d.Rooms[i].Rect, map[int]bool{i: true})] = true
	}
	for _, t := range slices.Sorted(mapsKeys(targets)) {
		if !d.dig(rng, d.rects[i], d.rects[t]) {
			return fmt.Errorf("no way to dig a corridor from room %d to room %d", n, t+1)
		}
	}
	return nil
}

// unhook walls up the main doors of the given rooms (but doors to the
// edge) and fills in the corridors that led only to them. Squares in keep
// are never filled.
func (d *Dungeon) unhook(rooms []int, keep map[int]bool) {
	edge := map[int]bool{}
	for _, w := range d.Ways {
		if w.Kind == "edge" {
			edge[w.Squares[0][1]*d.W+w.Squares[0][0]] = true
		}
	}
	var stubs []int
	for _, i := range rooms {
		for _, x := range d.Rooms[i].Doors {
			if x.Kind != "" || x.Outside {
				continue
			}
			p := x.Y*d.W + x.X
			d.Cells[p] = Wall
			for _, s := range steps {
				if q := (x.Y+s[1])*d.W + x.X + s[0]; d.At(x.X+s[0], x.Y+s[1]) == Corridor {
					stubs = append(stubs, q)
				}
			}
		}
	}
	// Fill dead ends back from the walled-up doors, until a junction.
	for len(stubs) > 0 {
		p := stubs[len(stubs)-1]
		stubs = stubs[:len(stubs)-1]
		x, y := p%d.W, p/d.W
		if d.Cells[p] != Corridor || edge[p] || keep[p] || d.openAround(x, y) > 1 {
			continue
		}
		fill, keepCorridor := d.crossingHidden(x, y)
		if keepCorridor {
			continue
		}
		d.Cells[p] = fill
		for _, s := range steps {
			if d.At(x+s[0], y+s[1]) == Corridor {
				stubs = append(stubs, (y+s[1])*d.W+x+s[0])
			}
		}
	}
}

// crossingHidden reports what cell should replace a removed corridor square
// at x, y so any secret or servants' passage crossing straight over it stays
// joined. If two different hidden passages cross there, keepCorridor is true.
func (d *Dungeon) crossingHidden(x, y int) (fill Cell, keepCorridor bool) {
	isTunnel := func(c Cell) bool { return c == Tunnel || c == SecretDoor }
	isService := func(c Cell) bool { return c == Service || c == ServiceDoor }
	axis := func(dx, dy int) Cell {
		a, b := d.At(x-dx, y-dy), d.At(x+dx, y+dy)
		switch {
		case isTunnel(a) && isTunnel(b):
			return Tunnel
		case isService(a) && isService(b):
			return Service
		}
		return Rock
	}
	h, v := axis(1, 0), axis(0, 1)
	switch {
	case h != Rock && v != Rock && h != v:
		return Corridor, true
	case h != Rock:
		return h, false
	case v != Rock:
		return v, false
	}
	return Rock, false
}

func mapsKeys(m map[int]bool) func(func(int) bool) {
	return func(yield func(int) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// nearestRoom is the index of the room nearest r by centre, not in skip.
func (d *Dungeon) nearestRoom(r Rect, skip map[int]bool) int {
	best, bestD := -1, math.MaxInt
	ax, ay := r.Center()
	for j, s := range d.Rooms {
		if skip[j] {
			continue
		}
		bx, by := s.Center()
		if dist := abs(ax-bx) + abs(ay-by); dist < bestD {
			best, bestD = j, dist
		}
	}
	return best
}

func (d *Dungeon) rerollArea(area Rect, seed uint64) error {
	if area.W < 1 || area.H < 1 {
		return fmt.Errorf("area %d×%d is empty", area.W, area.H)
	}
	if area.X < 0 || area.Y < 0 || area.W > d.W-area.X || area.H > d.H-area.Y { // subtract: X+W can overflow
		return fmt.Errorf("area %d,%d %d×%d doesn't fit on the %d×%d map", area.X, area.Y, area.W, area.H, d.W, d.H)
	}
	gone := map[int]bool{}
	var idx []int
	for i, r := range d.Rooms {
		if area.contains(r.X-1, r.Y-1) && area.contains(r.X+r.W, r.Y+r.H) {
			if i == d.Entrance {
				return fmt.Errorf("room %d is the entrance; leave it out of the area", i+1)
			}
			gone[i], idx = true, append(idx, i)
		}
	}
	if len(idx) == 0 {
		return fmt.Errorf("no room lies wholly inside the area")
	}
	rng := editRNG(seed)
	if err := d.hallsFor(rng); err != nil {
		return err
	}
	// The rooms the old ones reached, by their rectangles, since numbers
	// change when the old rooms go.
	var targets []Rect
	for _, i := range idx {
		for _, x := range d.Rooms[i].Doors {
			for _, t := range x.To {
				if x.Kind == "" && !gone[t-1] && !slices.Contains(targets, d.Rooms[t-1].Rect) {
					targets = append(targets, d.Rooms[t-1].Rect)
				}
			}
		}
	}
	d.unhook(idx, nil)
	d.clearRooms(gone)

	o := d.Opts
	if o.Width == 0 {
		o.Width = d.W
	}
	if o.Height == 0 {
		o.Height = d.H
	}
	if o.MinRoom < 2 {
		o.MinRoom = 3
	}
	if o.MaxRoom < o.MinRoom {
		o.MaxRoom = max(10, o.MinRoom)
	}
	fits := func(x, y int) bool {
		if o.mask != nil && !o.mask.roomFits(x, y) {
			return false
		}
		if d.wayOn(x, y) {
			return false
		}
		for _, s := range d.Rooms { // keep a square of rock from every other room's wall
			if x >= s.X-2 && x <= s.X+s.W+1 && y >= s.Y-2 && y <= s.Y+s.H+1 {
				return false
			}
		}
		return true
	}
	root, err := partition(rng, o, area, len(idx), fits)
	if err != nil {
		return fmt.Errorf("the area can't hold %d new rooms: %w", len(idx), err)
	}
	_, rects := placeRooms(rng, o, root)
	first := len(d.Rooms)
	for k, r := range rects {
		d.carveOver(r, first+k)
		d.Rooms = append(d.Rooms, Room{Rect: r})
		d.rects = append(d.rects, r)
	}
	dug := true
	root.join(rects, func(a, b int) { dug = d.dig(rng, rects[a], rects[b]) && dug })
	if len(targets) == 0 && first > 0 {
		targets = append(targets, d.Rooms[d.nearestRoom(rects[0], rangeSet(first, len(d.Rooms)))].Rect)
	}
	for _, t := range targets {
		best, bestD := 0, math.MaxInt
		tx, ty := t.Center()
		for k, r := range rects {
			cx, cy := r.Center()
			if dist := abs(cx-tx) + abs(cy-ty); dist < bestD {
				best, bestD = k, dist
			}
		}
		dug = d.dig(rng, rects[best], t) && dug
	}
	if !dug {
		return fmt.Errorf("no way to dig every corridor the new rooms need")
	}
	d.renumber()
	return nil
}

func rangeSet(from, to int) map[int]bool {
	m := map[int]bool{}
	for i := from; i < to; i++ {
		m[i] = true
	}
	return m
}

// inRoomKinds are the one-square-or-stairs ways add-way can place on a
// room's floor; it also takes "teleport" (a linked pair, x2,y2 the second
// pad) and "edge" (an exit where a corridor meets the map's edge) (G34).
var inRoomKinds = []string{"stairs-down", "stairs-up", "ladder", "shaft", "trapdoor", "teleport-out"}

// AddWayKinds are every kind add-way takes, in the order editors list them.
var AddWayKinds = append(slices.Clone(inRoomKinds), "teleport", "edge")

// waySquares are the squares a way of this kind takes at x, y: stairs take
// the square to the right if it's free floor of the same room, else below.
func (d *Dungeon) waySquares(kind string, x, y int, ignore string) ([][2]int, int, error) {
	if err := d.onMap(x, y); err != nil {
		return nil, 0, err
	}
	i := d.roomAt(x, y, false)
	free := func(x, y int) bool {
		if i < 0 || !d.Rooms[i].contains(x, y) || d.At(x, y) != Floor {
			return false
		}
		w, way := d.WayAt(x, y)
		_, pad := d.PadAt(x, y)
		return (!way || w.Label == ignore) && !pad
	}
	if !free(x, y) {
		return nil, 0, fmt.Errorf("%d,%d isn't free floor in a room", x, y)
	}
	sq := [][2]int{{x, y}}
	if strings.HasPrefix(kind, "stairs") {
		switch {
		case free(x+1, y):
			sq = append(sq, [2]int{x + 1, y})
		case free(x, y+1):
			sq = append(sq, [2]int{x, y + 1})
		default:
			return nil, 0, fmt.Errorf("stairs need two squares of free floor, to the right of or below %d,%d", x, y)
		}
	}
	return sq, i, nil
}

func (d *Dungeon) addWayAt(kind string, x, y, x2, y2 int) error {
	if !slices.Contains(AddWayKinds, kind) {
		return fmt.Errorf("way kind %q: add-way takes %s", kind, strings.Join(AddWayKinds, ", "))
	}
	need := 1
	if kind == "teleport" {
		need = 2
	}
	if len(d.Ways)+need > MaxWays {
		return fmt.Errorf("a map can have at most %d ways", MaxWays)
	}
	switch kind {
	case "edge":
		return d.addEdgeWay(x, y)
	case "teleport":
		sa, a, err := d.waySquares(kind, x, y, "")
		if err != nil {
			return err
		}
		sb, b, err := d.waySquares(kind, x2, y2, "")
		if err != nil {
			return fmt.Errorf("the other pad: %w", err)
		}
		if a == b {
			return fmt.Errorf("a teleport pair joins two rooms; both pads are in room %d", a+1)
		}
		la := d.nextLabel()
		d.Ways = append(d.Ways, Way{Label: la, Kind: kind, Room: a + 1, Squares: sa})
		lb := d.nextLabel()
		d.Ways = append(d.Ways, Way{Label: lb, Kind: kind, Room: b + 1, Squares: sb, Link: la})
		d.Ways[len(d.Ways)-2].Link = lb
		return nil
	}
	sq, i, err := d.waySquares(kind, x, y, "")
	if err != nil {
		return err
	}
	d.Ways = append(d.Ways, Way{Label: d.nextLabel(), Kind: kind, Room: i + 1, Squares: sq, OffMap: kind == "teleport-out"})
	return nil
}

// nextLabel is the first free way label, A to Z.
func (d *Dungeon) nextLabel() string {
	used := map[string]bool{}
	for _, w := range d.Ways {
		used[w.Label] = true
	}
	for c := 'A'; c <= 'Z'; c++ {
		if !used[string(c)] {
			return string(c)
		}
	}
	return ""
}

// addEdgeWay makes an exit at x, y on the map's edge: a corridor square
// there, or rock right outside a corridor, which becomes corridor. Its room
// is the first one the corridor reaches (G34).
func (d *Dungeon) addEdgeWay(x, y int) error {
	if err := d.onMap(x, y); err != nil {
		return err
	}
	if !d.OnEdge(x, y) {
		return fmt.Errorf("%d,%d isn't on the edge of the map", x, y)
	}
	if _, ok := d.edgeWays[y*d.W+x]; ok {
		return fmt.Errorf("%d,%d is already a way out", x, y)
	}
	side := map[bool]string{true: "N"}[y == 0]
	in := [2]int{x, y + 1}
	switch {
	case y == d.H-1:
		side, in = "S", [2]int{x, y - 1}
	case x == 0:
		side, in = "W", [2]int{x + 1, y}
	case x == d.W-1:
		side, in = "E", [2]int{x - 1, y}
	}
	switch c := d.At(x, y); {
	case c == Corridor:
	case c == Rock && d.At(in[0], in[1]) == Corridor:
		d.Cells[y*d.W+x] = Corridor
	default:
		return fmt.Errorf("%d,%d isn't a corridor on the edge, or rock just outside one", x, y)
	}
	room := d.corridorRoom(x, y)
	if room < 0 {
		return fmt.Errorf("the corridor at %d,%d doesn't reach a room's door", x, y)
	}
	d.Ways = append(d.Ways, Way{Label: d.nextLabel(), Kind: "edge", Room: room + 1, Squares: [][2]int{{x, y}}, Side: side})
	return nil
}

// corridorRoom is the index of the nearest room whose door the corridor at
// x, y leads to, or -1.
func (d *Dungeon) corridorRoom(x, y int) int {
	start := y*d.W + x
	seen := map[int]bool{start: true}
	queue := []int{start}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		px, py := p%d.W, p/d.W
		for _, s := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			nx, ny := px+s[0], py+s[1]
			if nx < 0 || ny < 0 || nx >= d.W || ny >= d.H {
				continue
			}
			q := ny*d.W + nx
			if seen[q] {
				continue
			}
			seen[q] = true
			switch d.At(nx, ny) {
			case Door:
				return d.owner[q]
			case Corridor:
				queue = append(queue, q)
			}
		}
	}
	return -1
}

func (d *Dungeon) findWay(label string) (int, error) {
	for i, w := range d.Ways {
		if w.Label == label {
			return i, nil
		}
	}
	return 0, fmt.Errorf("way %q doesn't exist", label)
}

func (d *Dungeon) moveWay(label string, x, y int) error {
	i, err := d.findWay(label)
	if err != nil {
		return err
	}
	w := &d.Ways[i]
	if w.Kind == "edge" || w.Kind == "" {
		return fmt.Errorf("way %s isn't on a room's floor, so it can't be moved", label)
	}
	sq, room, err := d.waySquares(w.Kind, x, y, label)
	if err != nil {
		return err
	}
	if w.Main && room != d.Entrance {
		for _, l := range d.Links {
			if l.Trap {
				return fmt.Errorf("can't move the entrance out of room %d while trap pads lead to it", d.Entrance+1)
			}
		}
		d.Entrance = room
	}
	w.Squares, w.Room = sq, room+1
	return nil
}

func (d *Dungeon) deleteWay(label string) error {
	i, err := d.findWay(label)
	if err != nil {
		return err
	}
	w := d.Ways[i]
	if w.Main {
		return fmt.Errorf("way %s is the main entrance and can't be deleted", label)
	}
	if w.Kind == "edge" {
		// Its corridor stays, as a passage to the edge without a name.
		delete(d.edgeWays, w.Squares[0][1]*d.W+w.Squares[0][0])
	}
	d.Ways = slices.DeleteFunc(d.Ways, func(v Way) bool { return v.Label == label || (w.Link != "" && v.Label == w.Link) })
	return nil
}
