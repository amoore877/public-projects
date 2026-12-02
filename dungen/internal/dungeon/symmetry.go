package dungeon

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// Symmetries are the --symmetry options (G16), with how many copies of the
// part each makes.
var Symmetries = map[string]int{"mirror-x": 2, "mirror-y": 2, "quad": 4, "rot2": 2, "rot4": 4}

// transform maps a square to its image under a symmetry.
type transform func(x, y int) (int, int)

// symmetry is how a map is built from one part, copied (G16).
type symmetry struct {
	name   string
	w, h   int
	ts     []transform // ts[0] is the identity
	part   Rect        // the part that's generated and copied
	m      int         // rooms in the part
	centre bool        // an odd room out, in the middle, symmetric itself
}

func (o *Options) checkSymmetry() error {
	if o.Symmetry == "" {
		return nil
	}
	k, ok := Symmetries[o.Symmetry]
	switch {
	case !ok:
		return fmt.Errorf("symmetry %q: use none, mirror-x, mirror-y, quad, rot2 or rot4", o.Symmetry)
	case o.Symmetry == "rot4" && o.Width != o.Height:
		return fmt.Errorf("symmetry rot4 needs a square map, not %d×%d", o.Width, o.Height)
	case o.Rooms%k > 1:
		return fmt.Errorf("rooms %d: --symmetry %s needs a multiple of %d, or one more for a room in the middle", o.Rooms, o.Symmetry, k)
	}
	return nil
}

func newSymmetry(o Options) *symmetry {
	w, h := o.Width, o.Height
	id := func(x, y int) (int, int) { return x, y }
	fx := func(x, y int) (int, int) { return w - 1 - x, y }
	fy := func(x, y int) (int, int) { return x, h - 1 - y }
	fxy := func(x, y int) (int, int) { return w - 1 - x, h - 1 - y }
	s := &symmetry{name: o.Symmetry, w: w, h: h}
	switch o.Symmetry {
	case "mirror-x":
		s.ts, s.part = []transform{id, fx}, Rect{0, 0, w / 2, h}
	case "mirror-y":
		s.ts, s.part = []transform{id, fy}, Rect{0, 0, w, h / 2}
	case "quad":
		s.ts, s.part = []transform{id, fx, fy, fxy}, Rect{0, 0, w / 2, h / 2}
	case "rot2":
		s.ts, s.part = []transform{id, fxy}, Rect{0, 0, w / 2, h}
	case "rot4":
		r90 := func(x, y int) (int, int) { return w - 1 - y, x }
		r270 := func(x, y int) (int, int) { return y, w - 1 - x }
		s.ts, s.part = []transform{id, r90, fxy, r270}, Rect{0, 0, w / 2, h / 2}
	}
	k := len(s.ts)
	s.m, s.centre = o.Rooms/k, o.Rooms%k == 1
	return s
}

// image is r under transform t.
func image(t transform, r Rect) Rect {
	x0, y0 := t(r.X, r.Y)
	x1, y1 := t(r.X+r.W-1, r.Y+r.H-1)
	return Rect{min(x0, x1), min(y0, y1), abs(x1-x0) + 1, abs(y1-y0) + 1}
}

// flipsX reports whether the symmetry maps columns to other columns, so a
// room in the middle must be centred across; flipsY likewise for rows.
func (s *symmetry) flipsX() bool { return s.name != "mirror-y" }
func (s *symmetry) flipsY() bool { return s.name != "mirror-x" }

// rooms places the part's rooms by BSP, copies them, and adds the room in
// the middle if the count is odd. The part's rooms come first, then each
// copy's in the same order, then the middle room. Below strict 1 each copy
// is nudged a little (G17).
func (s *symmetry) rooms(rng *rand.Rand, o Options) (*node, []*node, []Rect, error) {
	var centre Rect
	reserved := func(x, y int) bool { return false }
	if s.centre {
		var err error
		if centre, err = s.centreRoom(rng, o); err != nil {
			return nil, nil, nil, err
		}
		reserved = func(x, y int) bool {
			return x >= centre.X-2 && x <= centre.X+centre.W+1 && y >= centre.Y-2 && y <= centre.Y+centre.H+1
		}
	}
	// A room fits in the part where it and all its copies fit the shape.
	fits := func(x, y int) bool {
		if reserved(x, y) {
			return false
		}
		if o.mask != nil {
			for _, t := range s.ts {
				if !o.mask.roomFits(t(x, y)) {
					return false
				}
			}
		}
		return true
	}
	var root *node
	var leaves []*node
	var part []Rect
	if s.m > 0 {
		var err error
		if root, err = partition(rng, o, s.part, s.m, fits); err != nil {
			return nil, nil, nil, err
		}
		leaves, part = placeRooms(rng, o, root)
	}
	rooms := append([]Rect{}, part...)
	for _, t := range s.ts[1:] {
		for _, r := range part {
			rooms = append(rooms, image(t, r))
		}
	}
	if s.centre {
		rooms = append(rooms, centre)
	}
	if n := int(math.Round((1 - *o.Strict) * 3)); n > 0 {
		for i := s.m; i < len(s.ts)*s.m; i++ {
			for range 10 {
				r := rooms[i]
				r.X += rng.IntN(2*n+1) - n
				r.Y += rng.IntN(2*n+1) - n
				r.W += rng.IntN(2*n+1) - n
				r.H += rng.IntN(2*n+1) - n
				if roomOK(r, rooms, i, o) {
					rooms[i] = r
					break
				}
			}
		}
	}
	return root, leaves, rooms, nil
}

// roomOK reports whether room i can be r: its size in range, its walls on
// the map and in the shape, and at least a square of rock from every other
// room's walls.
func roomOK(r Rect, rooms []Rect, i int, o Options) bool {
	if r.W < o.MinRoom || r.H < o.MinRoom || r.W > o.MaxRoom || r.H > o.MaxRoom ||
		r.X < 1 || r.Y < 1 || r.X+r.W >= o.Width-1 || r.Y+r.H >= o.Height-1 {
		return false
	}
	for j, s := range rooms {
		if j != i && r.X-1 <= s.X+s.W+1 && s.X-1 <= r.X+r.W+1 && r.Y-1 <= s.Y+s.H+1 && s.Y-1 <= r.Y+r.H+1 {
			return false
		}
	}
	return o.mask == nil || wallsFit(r, o.mask)
}

func wallsFit(r Rect, m *shape) bool {
	for y := r.Y - 1; y <= r.Y+r.H; y++ {
		for x := r.X - 1; x <= r.X+r.W; x++ {
			if !m.roomFits(x, y) {
				return false
			}
		}
	}
	return true
}

// centreRoom places the odd room out so every copy maps it onto itself:
// centred on the map, or for mirror-x at the bottom of the axis, where the
// entrance is (G5), as low as the shape allows.
func (s *symmetry) centreRoom(rng *rand.Rand, o Options) (Rect, error) {
	target := o.target(Rect{0, 0, o.Width, o.Height})
	parity := func(v, want int) (int, bool) {
		switch {
		case v%2 == want%2:
			return v, true
		case v+1 <= o.MaxRoom:
			return v + 1, true
		case v-1 >= o.MinRoom:
			return v - 1, true
		}
		return 0, false
	}
	w := side(rng, o.MinRoom, o.MaxRoom, target)
	h := side(rng, o.MinRoom, o.MaxRoom, target)
	okW, okH := true, true
	if s.flipsX() {
		w, okW = parity(w, s.w)
	}
	if s.name == "rot4" {
		h = w
	} else if s.flipsY() {
		h, okH = parity(h, s.h)
	}
	if !okW || !okH {
		return Rect{}, fmt.Errorf("%w: the room in the middle of a %s map needs sides that are odd or even like the map's, between %d and %d", ErrNoRoom, s.name, o.MinRoom, o.MaxRoom)
	}
	r := Rect{(s.w - w) / 2, (s.h - h) / 2, w, h}
	noSpace := fmt.Errorf("%w: no space for the room in the middle of a %s map", ErrNoRoom, s.name)
	// Check the width first: wallsFit reads the mask by row, so a room wider
	// than the map would index outside it.
	if r.X < 1 || r.X+r.W >= s.w-1 || r.H > s.h-3 {
		return Rect{}, noSpace
	}
	if s.name == "mirror-x" {
		for r.Y = s.h - 2 - h; r.Y >= 1 && o.mask != nil && !wallsFit(r, o.mask); r.Y-- {
		}
	}
	if r.Y < 1 || r.Y+r.H >= s.h-1 || (o.mask != nil && !wallsFit(r, o.mask)) {
		return Rect{}, noSpace
	}
	return r, nil
}

// inRegion reports whether corridors may go at x, y just now.
func (d *Dungeon) inRegion(x, y int) bool { return d.region == nil || d.region[y*d.W+x] }

// symCorridors joins the rooms of a symmetric map. At strict 1 it digs the
// part's corridors inside the part, joins the part to the middle (the room
// there, the axis, or the middle squares), and copies every corridor and
// door, so the map is its own mirror. Below 1 it digs every copy's
// corridors separately, so the copies differ a little (G17).
func (d *Dungeon) symCorridors(rng *rand.Rand, s *symmetry, root *node, leaves []*node, rooms []Rect) {
	o := d.Opts
	k, m := len(s.ts), s.m
	exact := *o.Strict == 1
	joined := map[[2]int]bool{}
	link := func(a, b int) {
		joined[[2]int{min(a, b), max(a, b)}] = true
		if exact {
			d.dig(rng, rooms[a], rooms[b])
			return
		}
		for t := range k {
			d.dig(rng, rooms[t*m+a], rooms[t*m+b])
		}
	}
	if exact {
		d.region = s.region(rooms, o.mask)
	}
	loops := o.Loops
	if loops > 0 {
		loops = (loops + k - 1) / k
	}
	if root != nil {
		d.corridors(rng, root, leaves, rooms[:m], loops, joined, link)
	}
	if m > 0 {
		a := s.nearestMiddle(rooms[:m])
		switch {
		case s.centre && exact:
			d.dig(rng, rooms[a], rooms[k*m])
		case s.centre:
			for t := range k {
				d.dig(rng, rooms[t*m+a], rooms[k*m])
			}
		case exact:
			ax, ay := rooms[a].Center()
			jx, jy := s.joinPoint(ax, ay)
			d.digPath(ay*d.W+ax, jy*d.W+jx)
		default:
			for t := range k - 1 {
				d.dig(rng, rooms[t*m+a], rooms[(t+1)*m+a])
			}
		}
	}
	if !exact {
		d.addDeadEnds(rng, o.DeadEnds)
		return
	}
	d.addDeadEnds(rng, (o.DeadEnds+k-1)/k)
	d.region = nil
	d.copyParts(s)
	if !s.centre && s.name != "mirror-x" && s.name != "mirror-y" {
		for _, p := range s.middle() {
			if d.Cells[p] == Rock {
				d.Cells[p] = Corridor
			}
		}
	}
}

// nearestMiddle is the part's room nearest where the part joins the rest:
// the axis for a mirror, else the middle of the map.
func (s *symmetry) nearestMiddle(rooms []Rect) int {
	best, bestD := 0, math.MaxInt
	for i, r := range rooms {
		cx, cy := r.Center()
		dist := abs(2*cx-s.w) + abs(2*cy-s.h)
		switch s.name {
		case "mirror-x":
			dist = abs(2*cx-s.w)*s.h + abs(2*cy-s.h)
		case "mirror-y":
			dist = abs(2*cy-s.h)*s.w + abs(2*cx-s.w)
		}
		if dist < bestD {
			best, bestD = i, dist
		}
	}
	return best
}

// joinPoint is where a corridor from the part's room at x, y meets its
// copies: on the axis level with the room for a mirror, else the middle.
func (s *symmetry) joinPoint(x, y int) (int, int) {
	switch s.name {
	case "mirror-x":
		return (s.w - 1) / 2, y
	case "mirror-y":
		return x, (s.h - 1) / 2
	}
	return (s.w - 1) / 2, (s.h - 1) / 2
}

// middle are the squares at the middle of the map, one to four of them,
// which every copy maps onto each other.
func (s *symmetry) middle() []int {
	var out []int
	for _, y := range []int{(s.h - 1) / 2, s.h / 2} {
		for _, x := range []int{(s.w - 1) / 2, s.w / 2} {
			if p := y*s.w + x; len(out) == 0 || out[len(out)-1] != p {
				out = append(out, p)
			}
		}
	}
	return out
}

// region is where the part's corridors may go: the part, the axis squares
// between it and its copies, the middle, and the middle room. At strict 1
// with a --shape, every copy of a square must also lie inside the outline.
func (s *symmetry) region(rooms []Rect, mask *shape) []bool {
	reg := make([]bool, s.w*s.h)
	mark := func(r Rect) {
		for y := max(r.Y, 0); y < min(r.Y+r.H, s.h); y++ {
			for x := max(r.X, 0); x < min(r.X+r.W, s.w); x++ {
				reg[y*s.w+x] = true
			}
		}
	}
	mark(s.part)
	if s.name == "mirror-x" || s.name == "quad" {
		mark(Rect{(s.w - 1) / 2, s.part.Y, 1, s.part.H}) // the axis column, when the width is odd
	}
	if s.name == "mirror-y" || s.name == "quad" {
		mark(Rect{s.part.X, (s.h - 1) / 2, s.part.W, 1})
	}
	for _, p := range s.middle() {
		reg[p] = true
	}
	if s.centre {
		c := rooms[len(rooms)-1]
		mark(Rect{c.X - 1, c.Y - 1, c.W + 2, c.H + 2})
	}
	if mask != nil && mask.strict == 1 {
		for p, ok := range reg {
			if !ok {
				continue
			}
			x, y := p%s.w, p/s.w
			for _, t := range s.ts {
				if mask.outside(t(x, y)) > 0 {
					reg[p] = false
					break
				}
			}
		}
	}
	return reg
}

// copyParts copies every corridor and door in the part's region to each
// copy of it: rock becomes corridor and wall becomes door.
func (d *Dungeon) copyParts(s *symmetry) {
	reg := s.region(d.rects, d.Opts.mask)
	for p, c := range d.Cells {
		if !reg[p] || (c != Corridor && c != Door) {
			continue
		}
		for _, t := range s.ts[1:] {
			x, y := t(p%d.W, p/d.W)
			q := y*d.W + x
			switch {
			case c == Corridor && d.Cells[q] == Rock:
				d.Cells[q] = Corridor
			case c == Door && d.Cells[q] == Wall:
				d.Cells[q] = Door
			}
		}
	}
}
