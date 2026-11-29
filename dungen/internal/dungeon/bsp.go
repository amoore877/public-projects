package dungeon

import (
	"fmt"
	"math/rand/v2"
)

// node is one area of the binary space partition. A leaf holds one room.
type node struct {
	Rect
	kids [2]*node
	room int
}

// leafMin is the smallest side a leaf can have and still hold a room of
// MinRoom squares, its wall, and a square of rock to the next leaf.
func leafMin(o Options) int { return o.MinRoom + 3 }

// partition splits the map until there are exactly o.Rooms leaves, always
// splitting the largest leaf that can be split, across its longer side.
func partition(rng *rand.Rand, o Options) (*node, error) {
	root := &node{Rect: Rect{0, 0, o.Width, o.Height}}
	minSide := leafMin(o)
	if o.Width < minSide || o.Height < minSide {
		return nil, fmt.Errorf("%w: a %d×%d map can't hold a room of %d squares", ErrNoRoom, o.Width, o.Height, o.MinRoom)
	}
	leaves := []*node{root}
	for len(leaves) < o.Rooms {
		best := -1
		for i, l := range leaves {
			if l.W < 2*minSide && l.H < 2*minSide {
				continue
			}
			if best < 0 || l.W*l.H > leaves[best].W*leaves[best].H {
				best = i
			}
		}
		if best < 0 {
			return nil, fmt.Errorf("%w: only %d rooms of at least %d squares fit on a %d×%d map", ErrNoRoom, len(leaves), o.MinRoom, o.Width, o.Height)
		}
		l := leaves[best]
		l.split(rng, minSide)
		leaves[best] = l.kids[0]
		leaves = append(leaves, l.kids[1])
	}
	return root, nil
}

func (n *node) split(rng *rand.Rand, minSide int) {
	// Across the longer side, unless only the other one is long enough.
	vertical := n.W >= n.H
	if n.W < 2*minSide {
		vertical = false
	} else if n.H < 2*minSide {
		vertical = true
	}
	r := n.Rect
	if vertical {
		at := minSide + rng.IntN(r.W-2*minSide+1)
		n.kids[0] = &node{Rect: Rect{r.X, r.Y, at, r.H}}
		n.kids[1] = &node{Rect: Rect{r.X + at, r.Y, r.W - at, r.H}}
	} else {
		at := minSide + rng.IntN(r.H-2*minSide+1)
		n.kids[0] = &node{Rect: Rect{r.X, r.Y, r.W, at}}
		n.kids[1] = &node{Rect: Rect{r.X, r.Y + at, r.W, r.H - at}}
	}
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
			ax, ay := rooms[a.room].Center()
			bx, by := rooms[b.room].Center()
			if d := abs(ax-bx) + abs(ay-by); best < 0 || d < best {
				best, bestA, bestB = d, a.room, b.room
			}
		}
	}
	link(bestA, bestB)
}

// placeRoom picks a room inside leaf l: one square in from its top and left
// for the wall, two from its bottom and right for the wall and a square of
// rock before the next leaf.
func placeRoom(rng *rand.Rand, l Rect, o Options) Rect {
	maxW := min(o.MaxRoom, l.W-3)
	maxH := min(o.MaxRoom, l.H-3)
	w := o.MinRoom + rng.IntN(maxW-o.MinRoom+1)
	h := o.MinRoom + rng.IntN(maxH-o.MinRoom+1)
	x := l.X + 1 + rng.IntN(l.W-3-w+1)
	y := l.Y + 1 + rng.IntN(l.H-3-h+1)
	return Rect{x, y, w, h}
}
