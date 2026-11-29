package dungeon

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// Way is a way in or out of the dungeon (G22): a corridor to the edge of the
// map, or something on a room's floor such as stairs or a teleport circle.
type Way struct {
	Label string `json:"label"` // A, B, C…; A is the main entrance
	// Kind is one of Kinds, or "" for an entrance marked without a way
	// drawn (--entrance room:N).
	Kind string `json:"kind"`
	Room int    `json:"room"` // the room's number
	// Squares are the way's floor squares in its room (two for stairs), or
	// for an edge way, its corridor's square on the edge of the map.
	Squares [][2]int `json:"squares"`
	Side    string   `json:"side,omitempty"`   // edge ways: which edge, N, E, S or W
	Link    string   `json:"link,omitempty"`   // teleports: the label of the circle it's linked to
	OffMap  bool     `json:"offMap,omitempty"` // teleports: leads off the map instead
	Main    bool     `json:"main,omitempty"`   // the main entrance
}

// Kinds are the kinds of way, in the order the key describes them.
var Kinds = []string{"edge", "stairs-down", "stairs-up", "ladder", "shaft", "trapdoor", "teleport", "teleport-out"}

// down and up kinds are placed by depth (G23).
func goesDown(kind string) bool {
	return kind == "stairs-down" || kind == "shaft" || kind == "trapdoor"
}

func validKind(kind string) bool { return slices.Contains(Kinds, kind) }

// MaxWays is how many ways a map can have: one letter each.
const MaxWays = 26

// wanted is a kind of way and how many.
type wanted struct {
	kind string
	n    int
}

// parseWays reads --ways: comma-separated kinds, each with an optional :N.
// teleport:N is N linked pairs; teleport-out:N is N single circles.
func parseWays(spec string) ([]wanted, int, error) {
	if spec == "" {
		return nil, 0, nil
	}
	var out []wanted
	total := 0
	for part := range strings.SplitSeq(spec, ",") {
		kind, count, has := strings.Cut(strings.TrimSpace(part), ":")
		n := 1
		if has {
			v, err := strconv.Atoi(count)
			if err != nil || v < 1 {
				return nil, 0, fmt.Errorf("ways %q: %q needs a count of 1 or more", spec, part)
			}
			n = v
		}
		if !validKind(kind) {
			return nil, 0, fmt.Errorf("ways %q: unknown kind %q; use %s", spec, kind, strings.Join(Kinds, ", "))
		}
		add := n
		if kind == "teleport" {
			if n > MaxWays {
				return nil, 0, fmt.Errorf("ways %q: too many ways; a map can have at most %d with the entrance", spec, MaxWays-1)
			}
			add = 2 * n // two circles a pair
		}
		if add > MaxWays || total > MaxWays-add {
			return nil, 0, fmt.Errorf("ways %q: too many ways; a map can have at most %d with the entrance", spec, MaxWays-1)
		}
		out = append(out, wanted{kind, n})
		total += add
	}
	return out, total, nil
}

// parseEntrance reads --entrance: edge, room:N (marked, nothing drawn), an
// in-room kind, or room:N:KIND (G24). room is 0 when not given.
func parseEntrance(spec string, rooms int) (room int, kind string, err error) {
	bad := func() (int, string, error) {
		return 0, "", fmt.Errorf("entrance %q: use edge, room:N, an in-room kind (%s), or room:N:KIND",
			spec, strings.Join(Kinds[1:len(Kinds)-1], ", "))
	}
	rest, isRoom := strings.CutPrefix(spec, "room:")
	if !isRoom {
		if spec == "edge" || (validKind(spec) && spec != "teleport-out") {
			return 0, spec, nil
		}
		return bad()
	}
	num, kind, _ := strings.Cut(rest, ":")
	n, convErr := strconv.Atoi(num)
	if convErr != nil || n < 1 || n > rooms {
		return 0, "", fmt.Errorf("entrance %q: room must be 1 to %d", spec, rooms)
	}
	if kind != "" && (!validKind(kind) || kind == "edge" || kind == "teleport-out") {
		return bad()
	}
	return n, kind, nil
}

// placeWays digs and places the main entrance and the --ways asked for, in
// an order that lets depth see edge exits and teleport links first (G22–G24):
// edge ways, then teleports; the in-room ways that go by depth come last, in
// placeInRoomWays, after the hidden passages.
func (d *Dungeon) placeWays(rng *rand.Rand) error {
	o := d.Opts
	room, kind, _ := parseEntrance(o.Entrance, o.Rooms)
	want, _, _ := parseWays(o.Ways)

	switch {
	case kind == "edge":
		if !d.digEdgeWay(rng, "S", true) {
			return fmt.Errorf("%w: no room can reach the bottom edge for the entrance", ErrNoRoom)
		}
	case room > 0:
		d.addWay(Way{Kind: kind, Room: room, Main: true})
	default:
		d.addWay(Way{Kind: kind, Room: d.entranceRoomFor(rng) + 1, Main: true})
	}
	d.Entrance = d.Ways[0].Room - 1

	sides := []string{"N", "W", "E", "S"}
	edges := 0
	for _, w := range want {
		if w.kind != "edge" {
			continue
		}
		for range w.n {
			ok := false
			for try := range 4 {
				if d.digEdgeWay(rng, sides[(edges+try)%4], false) {
					ok = true
					break
				}
			}
			if !ok {
				return fmt.Errorf("%w: no room left that can reach an edge for another edge way", ErrNoRoom)
			}
			edges++
		}
	}
	if d.Opts.IsSaffron() {
		// The pads come before teleport ways, so those can go by depth.
		if err := d.addPads(rng); err != nil {
			return err
		}
	}
	d.finish()

	for _, w := range want {
		if w.kind != "teleport" {
			continue
		}
		for range w.n {
			if err := d.placeTeleportPair(rng); err != nil {
				return err
			}
			d.finish()
		}
	}
	return nil
}

// placeInRoomWays places the in-room ways other than linked teleports, and
// the main entrance's square if it's in a room. Ways down go to the deepest
// rooms, ways up to the shallowest, and the rest anywhere; rooms with no way
// yet come first (G23).
func (d *Dungeon) placeInRoomWays(rng *rand.Rand) error {
	if main := &d.Ways[0]; main.Kind != "" && main.Kind != "edge" {
		sq, ok := d.pickSquares(rng, main.Room-1, main.Kind)
		if !ok {
			return fmt.Errorf("%w: room %d has no space for the entrance's %s", ErrNoRoom, main.Room, main.Kind)
		}
		main.Squares = sq
	}
	want, _, _ := parseWays(d.Opts.Ways)
	for _, w := range want {
		if w.kind == "edge" || w.kind == "teleport" {
			continue
		}
		for range w.n {
			placed := false
			for _, i := range d.roomsFor(rng, w.kind) {
				if sq, ok := d.pickSquares(rng, i, w.kind); ok {
					d.addWay(Way{Kind: w.kind, Room: i + 1, Squares: sq, OffMap: w.kind == "teleport-out"})
					placed = true
					break
				}
			}
			if !placed {
				return fmt.Errorf("%w: no room has space for another %s", ErrNoRoom, w.kind)
			}
		}
	}
	return nil
}

// addWay labels w with the next letter and adds it.
func (d *Dungeon) addWay(w Way) *Way {
	w.Label = string(rune('A' + len(d.Ways)))
	d.Ways = append(d.Ways, w)
	return &d.Ways[len(d.Ways)-1]
}

// entranceRoomFor picks the room for an in-room main entrance with no room
// given: the one nearest the hub point when --hub is set, else at random.
func (d *Dungeon) entranceRoomFor(rng *rand.Rand) int {
	if d.Opts.Hub == 0 {
		return rng.IntN(len(d.Rooms))
	}
	hx, hy := d.Opts.hubPoint()
	best, bestDist := 0, math.Inf(1)
	for i, r := range d.Rooms {
		cx, cy := float64(r.X)+float64(r.W)/2, float64(r.Y)+float64(r.H)/2
		if dist := math.Hypot(cx-hx, cy-hy); dist < bestDist {
			best, bestDist = i, dist
		}
	}
	return best
}

// roomsFor orders the rooms to try for a way of this kind.
func (d *Dungeon) roomsFor(rng *rand.Rand, kind string) []int {
	order := rng.Perm(len(d.Rooms))
	has := map[int]bool{}
	for _, w := range d.Ways {
		has[w.Room-1] = true
	}
	key := func(i int) int {
		k := 0
		if has[i] {
			k += 1000
		}
		switch {
		case goesDown(kind):
			k -= d.Rooms[i].Depth
		case kind == "stairs-up":
			k += d.Rooms[i].Depth
		}
		return k
	}
	slices.SortStableFunc(order, func(a, b int) int { return key(a) - key(b) })
	return order
}

// placeTeleportPair puts two linked circles in rooms far apart by depth: the
// deepest and the shallowest rooms without a way yet, the entrance last.
func (d *Dungeon) placeTeleportPair(rng *rand.Rand) error {
	deep := d.roomsFor(rng, "stairs-down")
	shallow := d.roomsFor(rng, "stairs-up") // rooms with a way, like the entrance, last
	for _, a := range deep {
		if a == d.Entrance {
			continue
		}
		for _, b := range shallow {
			if a == b || b == d.Entrance {
				continue
			}
			sa, okA := d.pickSquares(rng, a, "teleport")
			sb, okB := d.pickSquares(rng, b, "teleport")
			if !okA || !okB {
				continue
			}
			wa := d.addWay(Way{Kind: "teleport", Room: a + 1, Squares: sa})
			la := wa.Label
			wb := d.addWay(Way{Kind: "teleport", Room: b + 1, Squares: sb, Link: la})
			d.Ways[len(d.Ways)-2].Link = wb.Label
			return nil
		}
	}
	return fmt.Errorf("%w: no two rooms have space for a teleport pair", ErrNoRoom)
}

// digEdgeWay digs a corridor straight from the middle of a room's wall to
// the given edge of the map and adds it as a way. The room is the one nearest
// that edge (ties to the middle) among rooms without an edge way, whose
// straight run to the edge crosses only rock and corridors.
func (d *Dungeon) digEdgeWay(rng *rand.Rand, side string, main bool) bool {
	used := map[int]bool{}
	for _, w := range d.Ways {
		if w.Kind == "edge" {
			used[w.Room-1] = true
		}
	}
	order := make([]int, 0, len(d.Rooms))
	for i := range d.Rooms {
		if !used[i] {
			order = append(order, i)
		}
	}
	dist := func(i int) (int, int) {
		r := d.Rooms[i]
		cx, cy := r.Center()
		switch side {
		case "N":
			return r.Y, abs(cx - d.W/2)
		case "W":
			return r.X, abs(cy - d.H/2)
		case "E":
			return d.W - (r.X + r.W), abs(cy - d.H/2)
		}
		return d.H - (r.Y + r.H), abs(cx - d.W/2)
	}
	slices.SortStableFunc(order, func(a, b int) int {
		a1, a2 := dist(a)
		b1, b2 := dist(b)
		if a1 != b1 {
			return a1 - b1
		}
		return a2 - b2
	})
	for _, i := range order {
		door, run, edge, ok := d.edgeRun(i, side)
		if !ok {
			continue
		}
		d.Cells[door] = Door
		for _, p := range run {
			if d.Cells[p] == Rock {
				d.Cells[p] = Corridor
			}
		}
		d.addWay(Way{Kind: "edge", Room: i + 1, Side: side, Squares: [][2]int{{edge % d.W, edge / d.W}}, Main: main})
		return true
	}
	return false
}

// edgeRun works out the door and the straight run of squares from room i's
// wall to the given edge, if every square on the way is rock or corridor.
func (d *Dungeon) edgeRun(i int, side string) (door int, run []int, edge int, ok bool) {
	r := d.Rooms[i].Rect
	cx, cy := r.Center()
	var x, y, dx, dy int
	switch side {
	case "N":
		x, y, dx, dy = cx, r.Y-1, 0, -1
	case "W":
		x, y, dx, dy = r.X-1, cy, -1, 0
	case "E":
		x, y, dx, dy = r.X+r.W, cy, 1, 0
	default:
		x, y, dx, dy = cx, r.Y+r.H, 0, 1
	}
	if c := d.At(x, y); c != Wall && c != Door {
		return 0, nil, 0, false
	}
	door = y*d.W + x
	for {
		x, y = x+dx, y+dy
		if x < 0 || y < 0 || x >= d.W || y >= d.H {
			break
		}
		c := d.At(x, y)
		if d.Opts.IsSaffron() {
			if c != Rock {
				return 0, nil, 0, false
			}
			for _, s := range steps {
				if n := d.At(x+s[0], y+s[1]); n == Corridor || n == Door {
					return 0, nil, 0, false
				}
			}
		} else if c != Rock && c != Corridor {
			return 0, nil, 0, false
		}
		run = append(run, y*d.W+x)
	}
	if len(run) == 0 {
		return 0, nil, 0, false
	}
	return door, run, run[len(run)-1], true
}

// pickSquares chooses floor squares in room i for a way of this kind: not
// next to a door, not under the room's number, and not next to another way.
// Stairs take two squares in a row along a wall; everything else one.
func (d *Dungeon) pickSquares(rng *rand.Rand, i int, kind string) ([][2]int, bool) {
	r := d.Rooms[i]
	free := func(x, y int) bool {
		if !r.contains(x, y) || r.UnderNumber(x, y) {
			return false
		}
		for _, s := range steps {
			if IsDoor(d.At(x+s[0], y+s[1])) {
				return false
			}
		}
		for _, w := range d.Ways {
			for _, q := range w.Squares {
				if abs(q[0]-x) <= 1 && abs(q[1]-y) <= 1 && w.Kind != "edge" {
					return false
				}
			}
		}
		for _, l := range d.Links {
			for _, q := range [][2]int{l.FromSquare, l.ToSquare} {
				if abs(q[0]-x) <= 1 && abs(q[1]-y) <= 1 {
					return false
				}
			}
		}
		return true
	}
	var cands [][][2]int
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if !free(x, y) {
				continue
			}
			if !strings.HasPrefix(kind, "stairs") {
				cands = append(cands, [][2]int{{x, y}})
				continue
			}
			// Along the top or bottom wall, or the left or right one.
			if (y == r.Y || y == r.Y+r.H-1) && free(x+1, y) {
				cands = append(cands, [][2]int{{x, y}, {x + 1, y}})
			}
			if (x == r.X || x == r.X+r.W-1) && free(x, y+1) {
				cands = append(cands, [][2]int{{x, y}, {x, y + 1}})
			}
		}
	}
	if len(cands) == 0 {
		return nil, false
	}
	return cands[rng.IntN(len(cands))], true
}

// UnderNumber reports whether x, y is where the room's number is drawn.
func (r Room) UnderNumber(x, y int) bool {
	x0, ny, n := r.NumberAt()
	return y == ny && x >= x0 && x < x0+n
}

// NumberAt is where the room's number is drawn: its first square and length.
func (r Room) NumberAt() (x0, y, n int) {
	cx, cy := r.Center()
	n = len(strconv.Itoa(r.Num))
	return max(r.X, min(cx-(n-1)/2, r.X+r.W-n)), cy, n
}

// WayAt returns the way with a square at x, y, if any.
func (d *Dungeon) WayAt(x, y int) (Way, bool) {
	for _, w := range d.Ways {
		for _, q := range w.Squares {
			if q[0] == x && q[1] == y {
				return w, true
			}
		}
	}
	return Way{}, false
}
