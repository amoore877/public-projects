package dungeon

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

// Link is a pair of teleport pads in the saffron-city layout (G27–G28): one
// on each room's floor, sharing a label. A two-way link goes both ways; a
// one-way or trap link only from From to To. Trap links all arrive on the
// same square in the entrance room.
type Link struct {
	Label      string `json:"label"` // a–z, then A–Z
	From       int    `json:"from"`  // room numbers
	To         int    `json:"to"`
	FromSquare [2]int `json:"fromSquare"`
	ToSquare   [2]int `json:"toSquare"`
	OneWay     bool   `json:"oneWay,omitempty"`
	Trap       bool   `json:"trap,omitempty"` // one-way back to the entrance room
}

// MaxLinks is how many pad links a map can have: one label each.
const MaxLinks = 52

// linkLabel is the i'th pad label: a–z, then A–Z.
func linkLabel(i int) string {
	if i < 26 {
		return string(rune('a' + i))
	}
	return string(rune('A' + i - 26))
}

// layoutDefaults checks --layout and the options that go with it, and fills
// in saffron-city's defaults (G27, G29).
func (o *Options) layoutDefaults() error {
	switch o.Layout {
	case "", "rooms":
		o.Layout = ""
		switch {
		case o.OneWay != nil:
			return fmt.Errorf("one-way is for --layout %s", Saffron)
		case o.TrapPads != 0:
			return fmt.Errorf("trap-pads is for --layout %s", Saffron)
		}
		return nil
	case Saffron:
	default:
		return fmt.Errorf("layout %q: use rooms or %s", o.Layout, Saffron)
	}
	for name, set := range map[string]bool{
		"winding": o.Winding != nil, "merge": o.Merge != nil, "deadends": o.DeadEnds != 0,
		"loops": o.Loops != 0, "shortcuts": o.Shortcuts != 0, "service": o.Service != 0,
	} {
		if set {
			return fmt.Errorf("%s: %s has no corridors; it's for --layout rooms", name, Saffron)
		}
	}
	if o.Connect == nil {
		o.Connect = Float(0.25)
	}
	if o.OneWay == nil {
		o.OneWay = Float(0.1)
	}
	switch {
	case *o.OneWay < 0 || *o.OneWay > 1:
		return fmt.Errorf("one-way %g: must be 0 to 1", *o.OneWay)
	case o.TrapPads < 0 || o.TrapPads > 20:
		return fmt.Errorf("trap-pads %d: must be 0 to 20", o.TrapPads)
	case o.Rooms > 1 && o.Rooms-1+o.TrapPads > MaxLinks:
		return fmt.Errorf("rooms %d: %s joins %d rooms with %d pad links and %d trap pads, but a map can have at most %d", o.Rooms, Saffron, o.Rooms, o.Rooms-1, o.TrapPads, MaxLinks)
	case o.Rooms == 1 && o.TrapPads > 0:
		return fmt.Errorf("trap-pads %d: a map of one room has nowhere to send them from", o.TrapPads)
	}
	return nil
}

// saffron builds the saffron-city layout from the rooms: walls only, with
// nothing dug between them; the entrance and edge ways as usual, and a
// network of teleport pads that joins every room (G27), which placeWays adds
// after the edge ways.
func (d *Dungeon) saffron(rng *rand.Rand, rooms []Rect) (*Dungeon, error) {
	for i, r := range rooms {
		d.carveRoom(i, r)
	}
	d.number(rooms)
	if err := d.placeWays(rng); err != nil {
		return nil, err
	}
	if err := d.placeInRoomWays(rng); err != nil {
		return nil, err
	}
	return d, nil
}

// addPads links the rooms with teleport pads: a random tree that reaches
// every room, --connect more links between random pairs, then some of them
// made one-way (--one-way) where every room can still reach the entrance and
// be reached from it, and --trap-pads one-way links from the deepest rooms
// back to the entrance.
func (d *Dungeon) addPads(rng *rand.Rand) error {
	o := d.Opts
	n := len(d.Rooms)
	linked := map[[2]int]bool{}
	link := func(a, b int) bool {
		if a == b || linked[[2]int{min(a, b), max(a, b)}] {
			return false
		}
		sa, okA := d.pickSquares(rng, a, "pad")
		sb, okB := d.pickSquares(rng, b, "pad")
		if !okA || !okB {
			return false
		}
		d.Links = append(d.Links, Link{From: a + 1, To: b + 1, FromSquare: sa[0], ToSquare: sb[0]})
		linked[[2]int{min(a, b), max(a, b)}] = true
		return true
	}

	// Trap pads all arrive on one square in the entrance room, which can be
	// small, so it's kept first, as a placeholder link pickSquares avoids.
	var arrive [2]int
	held := 0
	if o.TrapPads > 0 {
		sq, ok := d.pickSquares(rng, d.Entrance, "pad")
		if !ok {
			return fmt.Errorf("%w: the entrance room has no space for the trap pads' arrival", ErrNoRoom)
		}
		arrive = sq[0]
		d.Links = append(d.Links, Link{From: d.Entrance + 1, To: d.Entrance + 1, FromSquare: arrive, ToSquare: arrive})
		held = 1
	}

	// The tree: rooms in a random order, each linked to a random room before
	// it that still has space for a pad. Rooms too small for more than one
	// pad come last, so they're leaves.
	order := rng.Perm(n)
	slices.SortStableFunc(order, func(a, b int) int {
		return b2i(d.Rooms[a].W*d.Rooms[a].H <= 4) - b2i(d.Rooms[b].W*d.Rooms[b].H <= 4)
	})
	for k := 1; k < n; k++ {
		ok := false
		for _, j := range rng.Perm(k) {
			if link(order[k], order[j]) {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("%w: room %d has no space for a teleport pad", ErrNoRoom, order[k]+1)
		}
	}

	// More links between random pairs.
	extra := min(int(math.Round(*o.Connect*float64(n))), MaxLinks-(n-1)-o.TrapPads, n*(n-1)/2-(n-1))
	for tries := 0; extra > 0 && tries < 50*n; tries++ {
		if link(rng.IntN(n), rng.IntN(n)) {
			extra--
		}
	}

	d.Links = d.Links[held:]

	// One-way links, kept only where nobody can be stranded.
	want := int(math.Round(*o.OneWay * float64(len(d.Links))))
	for _, i := range rng.Perm(len(d.Links)) {
		if want == 0 {
			break
		}
		l := &d.Links[i]
		if rng.IntN(2) == 0 {
			l.From, l.To, l.FromSquare, l.ToSquare = l.To, l.From, l.ToSquare, l.FromSquare
		}
		for range 2 {
			l.OneWay = true
			if d.stronglyLinked() {
				want--
				break
			}
			l.From, l.To, l.FromSquare, l.ToSquare = l.To, l.From, l.ToSquare, l.FromSquare
			l.OneWay = false
		}
	}

	// Trap pads, from the deepest rooms first.
	if o.TrapPads > 0 {
		d.finish()
		from := d.roomsFor(rng, "trap")
		slices.SortStableFunc(from, func(a, b int) int { return d.Rooms[b].Depth - d.Rooms[a].Depth })
		traps := 0
		for _, i := range from {
			if traps == o.TrapPads {
				break
			}
			if i == d.Entrance {
				continue
			}
			if sq, ok := d.pickSquares(rng, i, "pad"); ok {
				d.Links = append(d.Links, Link{From: i + 1, To: d.Entrance + 1, FromSquare: sq[0], ToSquare: arrive, OneWay: true, Trap: true})
				traps++
			}
		}
		if traps < o.TrapPads {
			return fmt.Errorf("%w: rooms have space for only %d of %d trap pads", ErrNoRoom, traps, o.TrapPads)
		}
	}

	for i := range d.Links {
		if l := &d.Links[i]; !l.OneWay && l.From > l.To {
			l.From, l.To, l.FromSquare, l.ToSquare = l.To, l.From, l.ToSquare, l.FromSquare
		}
	}

	// Labels in room order, so the network reads down the key; traps last.
	slices.SortStableFunc(d.Links, func(a, b Link) int {
		if a.Trap != b.Trap {
			if a.Trap {
				return 1
			}
			return -1
		}
		if x, y := min(a.From, a.To), min(b.From, b.To); x != y {
			return x - y
		}
		return max(a.From, a.To) - max(b.From, b.To)
	})
	for i := range d.Links {
		d.Links[i].Label = linkLabel(i)
	}
	return nil
}

// stronglyLinked reports whether the pads, in the directions they go, take
// the party from the entrance to every room and from every room back.
func (d *Dungeon) stronglyLinked() bool {
	n := len(d.Rooms)
	fwd, back := make([][]int, n), make([][]int, n)
	for _, l := range d.Links {
		a, b := l.From-1, l.To-1
		fwd[a] = append(fwd[a], b)
		back[b] = append(back[b], a)
		if !l.OneWay {
			fwd[b] = append(fwd[b], a)
			back[a] = append(back[a], b)
		}
	}
	return reachesAll(fwd, d.Entrance) && reachesAll(back, d.Entrance)
}

func reachesAll(adj [][]int, from int) bool {
	seen := make([]bool, len(adj))
	seen[from] = true
	stack, count := []int{from}, 1
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, j := range adj[i] {
			if !seen[j] {
				seen[j] = true
				count++
				stack = append(stack, j)
			}
		}
	}
	return count == len(adj)
}

// PadAt returns the link with a pad at x, y, if any.
func (d *Dungeon) PadAt(x, y int) (Link, bool) {
	for _, l := range d.Links {
		if l.FromSquare == [2]int{x, y} || l.ToSquare == [2]int{x, y} {
			return l, true
		}
	}
	return Link{}, false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
