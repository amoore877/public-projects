package dungeon

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// node is one area of the binary space partition. A leaf holds one room.
type node struct {
	Rect
	kids [2]*node
	room int  // index of its room, or -1 for a leaf with no room
	area Rect // where its room can go: the leaf, cut back to the --shape (G15)
	use  bool // whether a room fits in area
}

// fit works out a leaf's area for its room: the whole leaf, or with a
// --shape, the largest rectangle of the leaf (less its square of rock on the
// right and bottom) that a room and its walls can sit in, plus that rock.
func (n *node) fit(o Options, fits func(x, y int) bool) {
	n.area, n.use = n.Rect, true
	if fits == nil {
		return
	}
	c := cut(Rect{n.X, n.Y, n.W - 1, n.H - 1}, fits)
	n.area = Rect{c.X, c.Y, c.W + 1, c.H + 1}
	n.use = c.W >= o.MinRoom+2 && c.H >= o.MinRoom+2
}

// leafMin is the smallest side a leaf can have and still hold a room of
// MinRoom squares, its wall, and a square of rock to the next leaf.
func leafMin(o Options) int { return o.MinRoom + 3 }

// partition splits the map until there are exactly o.Rooms leaves a room
// fits in, always splitting the one with the largest area for its room,
// across its longer side. Without a --shape every leaf fits a room; with
// one, leaves outside the outline are left empty (G15).
// With symmetry (G16) it partitions only area, the part of the map that's
// mirrored, into rooms rooms, and fits says where a room may go.
func partition(rng *rand.Rand, o Options, area Rect, rooms int, fits func(x, y int) bool) (*node, error) {
	root := &node{Rect: area}
	minSide := leafMin(o)
	if area.W < minSide || area.H < minSide {
		return nil, fmt.Errorf("%w: a %d×%d map can't hold a room of %d squares", ErrNoRoom, o.Width, o.Height, o.MinRoom)
	}
	root.fit(o, fits)
	leaves := []*node{root}
	usable := 0
	if root.use {
		usable = 1
	}
	for usable < rooms {
		best := -1
		for i, l := range leaves {
			if !l.use || (l.W < 2*minSide && l.H < 2*minSide) {
				continue
			}
			if best < 0 || l.area.W*l.area.H > leaves[best].area.W*leaves[best].area.H {
				best = i
			}
		}
		if best < 0 {
			where := fmt.Sprintf("a %d×%d map", o.Width, o.Height)
			if o.Symmetry != "" {
				where = fmt.Sprintf("each part of a %s map %d×%d", o.Symmetry, o.Width, o.Height)
			} else if o.mask != nil {
				where = fmt.Sprintf("the %s on a %d×%d map", o.Shape, o.Width, o.Height)
			}
			return nil, fmt.Errorf("%w: only %d rooms of at least %d squares fit in %s", ErrNoRoom, usable, o.MinRoom, where)
		}
		l := leaves[best]
		l.split(rng, minSide, o)
		usable--
		for _, k := range l.kids {
			if k.fit(o, fits); k.use {
				usable++
			}
		}
		leaves[best] = l.kids[0]
		leaves = append(leaves, l.kids[1])
	}
	return root, nil
}

func (n *node) split(rng *rand.Rand, minSide int, o Options) {
	// Across the longer side, unless only the other one is long enough. With
	// an aspect ratio (G9), "longer" is measured against it, so wide rooms
	// get wide areas.
	vertical := n.W >= n.H
	if r, ok := o.ratio(); ok {
		vertical = float64(n.W)/r >= float64(n.H)
	}
	if n.W < 2*minSide {
		vertical = false
	} else if n.H < 2*minSide {
		vertical = true
	}
	r := n.Rect
	hx, hy := o.hubPoint()
	if vertical {
		at := splitAt(rng, r.X, r.W, minSide, o.Hub, hx)
		n.kids[0] = &node{Rect: Rect{r.X, r.Y, at, r.H}}
		n.kids[1] = &node{Rect: Rect{r.X + at, r.Y, r.W - at, r.H}}
	} else {
		at := splitAt(rng, r.Y, r.H, minSide, o.Hub, hy)
		n.kids[0] = &node{Rect: Rect{r.X, r.Y, r.W, at}}
		n.kids[1] = &node{Rect: Rect{r.X, r.Y + at, r.W, r.H - at}}
	}
}

// splitAt picks where to split a side of length size starting at start. With
// hub (G10) set, it sometimes (with chance |hub|) takes the farthest of three
// tries from the hub point (hub > 0), leaving a bigger area around it, or the
// nearest (hub < 0), leaving smaller ones there.
func splitAt(rng *rand.Rand, start, size, minSide int, hub float64, point float64) int {
	pick := func() int { return minSide + rng.IntN(size-2*minSide+1) }
	at := pick()
	if hub == 0 || rng.Float64() >= math.Abs(hub) {
		return at
	}
	dist := func(a int) float64 { return math.Abs(float64(start+a) - point) }
	for range 2 {
		c := pick()
		if (hub > 0) == (dist(c) > dist(at)) {
			at = c
		}
	}
	return at
}

func (n *node) leaves(out []*node) []*node {
	if n.kids[0] == nil {
		return append(out, n)
	}
	return n.kids[1].leaves(n.kids[0].leaves(out))
}

// join links the two halves of every split by their closest pair of rooms,
// bottom up, which joins every room.
func (n *node) join(rooms []Rect, link func(a, b int)) {
	if n.kids[0] == nil {
		return
	}
	n.kids[0].join(rooms, link)
	n.kids[1].join(rooms, link)
	best, bestA, bestB := -1, 0, 0
	for _, a := range n.kids[0].leaves(nil) {
		for _, b := range n.kids[1].leaves(nil) {
			if a.room < 0 || b.room < 0 {
				continue
			}
			ax, ay := rooms[a.room].Center()
			bx, by := rooms[b.room].Center()
			if d := abs(ax-bx) + abs(ay-by); best < 0 || d < best {
				best, bestA, bestB = d, a.room, b.room
			}
		}
	}
	if best >= 0 {
		link(bestA, bestB)
	}
}

// placeRoom picks a room inside leaf l: one square in from its top and left
// for the wall, two from its bottom and right for the wall and a square of
// rock before the next leaf. Its size follows --fill, --aspect and --hub
// (G8–G10); with none of them set it's uniformly random, as in v0.1.
func placeRoom(rng *rand.Rand, l Rect, o Options) Rect {
	maxW := min(o.MaxRoom, l.W-3)
	maxH := min(o.MaxRoom, l.H-3)
	target := o.target(l)
	w := side(rng, o.MinRoom, maxW, target)
	h := side(rng, o.MinRoom, maxH, target)
	if r, ok := o.ratio(); ok {
		// Height from width, within ±20% of the ratio; then width again if
		// the height had to be clamped.
		want := float64(w) / r * (0.8 + 0.4*rng.Float64())
		h = clampInt(int(math.Round(want)), o.MinRoom, maxH)
		w = clampInt(int(math.Round(float64(h)*r)), o.MinRoom, maxW)
	}
	x := l.X + 1 + rng.IntN(l.W-3-w+1)
	y := l.Y + 1 + rng.IntN(l.H-3-h+1)
	return Rect{x, y, w, h}
}

// side picks a room side from lo to hi: uniformly when target < 0, otherwise
// near target (0 is lo, 1 is hi), give or take 15%.
func side(rng *rand.Rand, lo, hi int, target float64) int {
	if target < 0 {
		return lo + rng.IntN(hi-lo+1)
	}
	f := clampFloat(target+(rng.Float64()-0.5)*0.3, 0, 1)
	return lo + int(math.Round(f*float64(hi-lo)))
}

// target is how much of its area a room in leaf l fills (G8, G10), or -1 for
// uniformly random sides.
func (o Options) target(l Rect) float64 {
	if o.Fill == 0 && o.Hub == 0 {
		return -1
	}
	base := o.Fill
	if base == 0 {
		base = 0.5
	}
	if o.Hub == 0 {
		return base
	}
	hx, hy := o.hubPoint()
	cx, cy := float64(l.X)+float64(l.W)/2, float64(l.Y)+float64(l.H)/2
	far := 0.0
	for _, c := range [4][2]float64{{0, 0}, {float64(o.Width), 0}, {0, float64(o.Height)}, {float64(o.Width), float64(o.Height)}} {
		far = max(far, math.Hypot(c[0]-hx, c[1]-hy))
	}
	closeness := 1 - math.Hypot(cx-hx, cy-hy)/far
	return clampFloat(base+o.Hub*(closeness-0.5)*1.5, 0, 1)
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

func clampFloat(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }
