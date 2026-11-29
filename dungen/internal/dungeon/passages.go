package dungeon

import (
	"math"
	"math/rand/v2"
	"slices"
)

// privateDig is a secret or service passage being dug between rooms a and b
// (G14). It keeps to itself: it may cross only rock, walls of a and b, and
// passages of its own kind, so it never joins the main network.
//
// Each one stands alone too: it doesn't reuse other passages or doors of its
// own kind, so it only ever joins the two rooms it was dug for.
type privateDig struct {
	a, b       int
	hall, door Cell
}

func (p *privateDig) cost(d *Dungeon, x, y int) (int, bool) {
	c := d.At(x, y)
	switch {
	case c == Rock:
		// Never beside another hidden passage, so passages can't run into
		// each other; and keep off the main network's sides, so a hidden
		// passage doesn't run visibly alongside a corridor.
		cost := costRock
		for _, s := range steps {
			switch d.At(x+s[0], y+s[1]) {
			case Tunnel, SecretDoor, Service, ServiceDoor:
				return 0, false
			case Corridor, Door:
				cost = costRock + 20
			}
		}
		return cost, true
	case c == Floor:
		if o := d.owner[y*d.W+x]; o == p.a || o == p.b {
			return costOpen, true
		}
	case c == Wall:
		if o := d.owner[y*d.W+x]; (o == p.a || o == p.b) && !d.corner(x, y) {
			return costWall, true
		}
	}
	return 0, false
}

// canCross reports whether a private passage heading in direction s can
// step onto the main corridor square x, y to cross it: the square beyond must
// be rock, so it crosses exactly one square.
func (p *privateDig) canCross(d *Dungeon, x, y int, s [2]int) bool {
	if d.At(x, y) != Corridor {
		return false
	}
	bx, by := x+s[0], y+s[1]
	if bx <= 0 || by <= 0 || bx >= d.W-1 || by >= d.H-1 {
		return false
	}
	b := d.At(bx, by)
	return b == Rock
}

// digPrivate digs a passage of the given kind between rooms a and b, and
// reports whether it found a way.
func (d *Dungeon) digPrivate(a, b int, hall, door Cell) bool {
	d.private = &privateDig{a: a, b: b, hall: hall, door: door}
	defer func() { d.private = nil }()
	ax, ay := d.Rooms[a].Center()
	bx, by := d.Rooms[b].Center()
	return d.digPath(ay*d.W+ax, by*d.W+bx)
}

// addShortcuts digs up to n secret passages from the deepest rooms back to a
// room at depth 2 or 3 (never the entrance), or, if there's none, the
// shallowest room that saves at least two rooms of walking (G14).
func (d *Dungeon) addShortcuts(rng *rand.Rand, n int) {
	if n == 0 {
		return
	}
	var depths []int
	for _, r := range d.Rooms {
		depths = append(depths, r.Depth)
	}
	slices.Sort(depths)
	cut := max(3, depths[len(depths)*3/4])
	var sources []int
	for i, r := range d.Rooms {
		if r.Depth >= cut {
			sources = append(sources, i)
		}
	}
	rng.Shuffle(len(sources), func(i, j int) { sources[i], sources[j] = sources[j], sources[i] })
	slices.SortStableFunc(sources, func(a, b int) int { return d.Rooms[b].Depth - d.Rooms[a].Depth })
	for _, s := range sources {
		if n == 0 {
			return
		}
		from := d.Rooms[s].Depth
		var near, any []int
		for i, r := range d.Rooms {
			if i == s || i == d.Entrance || r.Depth < 1 || r.Depth > from-2 {
				continue
			}
			any = append(any, i)
			if r.Depth == 2 || r.Depth == 3 {
				near = append(near, i)
			}
		}
		targets := near
		if len(targets) == 0 {
			slices.SortStableFunc(any, func(a, b int) int { return d.Rooms[a].Depth - d.Rooms[b].Depth })
			targets = any
		} else {
			rng.Shuffle(len(targets), func(i, j int) { targets[i], targets[j] = targets[j], targets[i] })
		}
		for _, t := range targets {
			if d.digPrivate(s, t, Tunnel, SecretDoor) {
				n--
				break
			}
		}
	}
}

// addService gives a share of room pairs that are close on the map but far
// apart along the main network (three or more rooms apart, walls within
// eight squares) a servants' passage, the farthest-apart pairs first (G14).

func (d *Dungeon) addService(rng *rand.Rand, share float64) {
	if share == 0 {
		return
	}
	hops := d.hops()
	type pair struct{ a, b, hops, gap int }
	var pairs []pair
	for a := range d.Rooms {
		for b := a + 1; b < len(d.Rooms); b++ {
			h := hops[a][b]
			if gap := wallGap(d.Rooms[a].Rect, d.Rooms[b].Rect); (h < 0 || h >= 3) && gap <= 8 {
				if h < 0 {
					h = len(d.Rooms)
				}
				pairs = append(pairs, pair{a, b, h, gap})
			}
		}
	}
	rng.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
	slices.SortStableFunc(pairs, func(p, q pair) int {
		if p.hops != q.hops {
			return q.hops - p.hops
		}
		return p.gap - q.gap
	})
	want := int(math.Round(share * float64(len(pairs))))
	for _, p := range pairs {
		if want == 0 {
			return
		}
		if d.digPrivate(p.a, p.b, Service, ServiceDoor) {
			want--
		}
	}
}

// hops returns, for every pair of rooms, how many main-network links apart
// they are (-1 if not joined).
func (d *Dungeon) hops() [][]int {
	n := len(d.Rooms)
	out := make([][]int, n)
	for s := range n {
		dist := make([]int, n)
		for i := range dist {
			dist[i] = -1
		}
		dist[s] = 0
		queue := []int{s}
		for len(queue) > 0 {
			i := queue[0]
			queue = queue[1:]
			for _, x := range d.Rooms[i].Doors {
				if x.Kind != "" {
					continue
				}
				for _, num := range x.To {
					if j := num - 1; dist[j] < 0 {
						dist[j] = dist[i] + 1
						queue = append(queue, j)
					}
				}
			}
		}
		out[s] = dist
	}
	return out
}

// wallGap is the number of squares between two rooms' walls, along whichever
// axis separates them most.
func wallGap(a, b Rect) int {
	gx := max(b.X-2-(a.X+a.W), a.X-2-(b.X+b.W), 0)
	gy := max(b.Y-2-(a.Y+a.H), a.Y-2-(b.Y+b.H), 0)
	return max(gx, gy)
}

// connect joins a share of the neighbouring rooms not already joined:
// rooms whose BSP areas share a border (G13). 0 leaves a tree.
func (d *Dungeon) connect(rng *rand.Rand, leaves []*node, joined map[[2]int]bool, share float64, link func(a, b int)) {
	var cands [][2]int
	for i, a := range leaves {
		for _, b := range leaves[i+1:] {
			p := [2]int{min(a.room, b.room), max(a.room, b.room)}
			if touching(a.Rect, b.Rect) && !joined[p] {
				cands = append(cands, p)
			}
		}
	}
	rng.Shuffle(len(cands), func(i, j int) { cands[i], cands[j] = cands[j], cands[i] })
	for _, p := range cands[:int(math.Round(share*float64(len(cands))))] {
		link(p[0], p[1])
	}
}

// touching reports whether two areas share a stretch of border.
func touching(a, b Rect) bool {
	overlapX := a.X < b.X+b.W && b.X < a.X+a.W
	overlapY := a.Y < b.Y+b.H && b.Y < a.Y+a.H
	return (overlapY && (a.X+a.W == b.X || b.X+b.W == a.X)) || (overlapX && (a.Y+a.H == b.Y || b.Y+b.H == a.Y))
}
