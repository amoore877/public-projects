package dungeon

import (
	"container/heap"
	"math"
	"math/rand/v2"
	"slices"
)

// What it costs a corridor to pass through each kind of square. Reusing
// passages is cheap and digging rock is not, so corridors share routes.
// Crossing a wall is dear, so a corridor goes through a wall once, straight
// in, rather than along it; existing doors are reused.
const (
	costOpen = 1  // floor, corridor, door
	costRock = 4  // dig
	costTurn = 6  // bend a corridor being dug
	costWall = 40 // make a door
	// costCross is what a secret or servants' passage pays to cross a main
	// corridor, straight over one square (G14).
	costCross = 20
)

// halls holds the corridor costs that --winding and --merge set (G11–G12).
type halls struct {
	turn     int   // extra cost to bend while digging
	corridor int   // cost to walk an existing corridor
	noise    []int // extra cost to dig each square, for meandering; nil for none
	detour   float64
}

// newHalls works out the costs. At the defaults (winding 0.2, merge 0.8) they
// are v0.1's, and no random numbers are drawn, so default maps don't change.
func newHalls(rng *rand.Rand, o Options, cells int) halls {
	w, m := *o.Winding, *o.Merge
	h := halls{turn: costTurn, corridor: costOpen}
	if w < 0.2 {
		h.turn = costTurn + int(math.Round((0.2-w)/0.2*24))
	} else if w > 0.2 {
		f := (w - 0.2) / 0.8
		h.turn = int(math.Round(costTurn * (1 - f)))
		h.noise = make([]int, cells)
		for i := range h.noise {
			h.noise[i] = rng.IntN(int(math.Round(f*12)) + 1)
		}
	}
	if w > 0.6 {
		h.detour = (w - 0.6) / 0.4 * 0.5
	}
	if m < 0.8 {
		h.corridor = costOpen + int(math.Round((0.8-m)/0.8*6))
	}
	return h
}

// dig joins room a to room b, and reports whether it could. Above winding
// 0.6 the corridor goes by a waypoint off to one side of the straight line,
// which makes switchbacks.
func (d *Dungeon) dig(rng *rand.Rand, a, b Rect) bool {
	ax, ay, okA := d.roomFloor(a)
	bx, by, okB := d.roomFloor(b)
	if !okA || !okB {
		return false
	}
	start, goal := ay*d.W+ax, by*d.W+bx
	if d.halls.detour > 0 {
		mx, my := float64(ax+bx)/2, float64(ay+by)/2
		off := d.halls.detour * (0.5 + rng.Float64()) * math.Hypot(float64(bx-ax), float64(by-ay))
		if rng.IntN(2) == 0 {
			off = -off
		}
		// Perpendicular to a→b.
		px, py := -float64(by-ay), float64(bx-ax)
		if l := math.Hypot(px, py); l > 0 {
			wx := clampInt(int(math.Round(mx+px/l*off)), 1, d.W-2)
			wy := clampInt(int(math.Round(my+py/l*off)), 1, d.H-2)
			if d.At(wx, wy) == Rock && d.roomAt(wx, wy, false) < 0 && d.Outside(wx, wy) == 0 && d.inRegion(wx, wy) {
				saved := slices.Clone(d.Cells)
				if d.digPath(start, wy*d.W+wx) && d.digPath(wy*d.W+wx, goal) {
					return true
				}
				copy(d.Cells, saved)
			}
		}
	}
	return d.digPath(start, goal)
}

// roomFloor returns a Floor square in r: its centre if that's floor, else
// the floor square nearest the centre (so a pillar on the centre doesn't
// block corridors).
func (d *Dungeon) roomFloor(r Rect) (int, int, bool) {
	cx, cy := r.Center()
	if d.At(cx, cy) == Floor {
		return cx, cy, true
	}
	bestX, bestY, bestD := 0, 0, math.MaxInt
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if d.At(x, y) == Floor {
				if dist := abs(x-cx) + abs(y-cy); dist < bestD {
					bestX, bestY, bestD = x, y, dist
				}
			}
		}
	}
	return bestX, bestY, bestD < math.MaxInt
}

// digPath digs along the cheapest path from square start to square goal,
// turning rock into corridor and wall into door. The search tracks the
// direction of travel and charges for turning while digging, so corridors run
// straight with few bends rather than in staircases.
func (d *Dungeon) digPath(start, goal int) bool {
	n := len(d.Cells) * 4 // a state is a square and the direction it was entered
	dist := make([]int, n)
	prev := make([]int, n)
	for i := range dist {
		dist[i], prev[i] = -1, -1
	}
	q := &pq{}
	for dir := range 4 {
		dist[start*4+dir] = 0
		heap.Push(q, item{start*4 + dir, 0})
	}
	end := -1
	for q.Len() > 0 {
		cur := heap.Pop(q).(item)
		if cur.dist != dist[cur.p] {
			continue
		}
		p, dir := cur.p/4, cur.p%4
		if p == goal {
			end = cur.p
			break
		}
		x, y := p%d.W, p/d.W
		crossing := d.private != nil && d.Cells[p] == Corridor
		for nd, s := range steps {
			if crossing && nd != dir {
				continue // straight across a corridor, never along or out of it
			}
			nx, ny := x+s[0], y+s[1]
			cost, ok := d.cost(nx, ny)
			if !ok && d.private != nil && nd == dir && d.private.canCross(d, nx, ny, s) {
				cost, ok = costCross, true
			}
			if !ok {
				continue
			}
			if d.At(nx, ny) == Rock {
				if nd != dir {
					cost += d.halls.turn
				}
				if d.halls.noise != nil {
					cost += d.halls.noise[ny*d.W+nx]
				}
			}
			ns := (ny*d.W+nx)*4 + nd
			if v := cur.dist + cost; dist[ns] < 0 || v < dist[ns] {
				dist[ns], prev[ns] = v, cur.p
				heap.Push(q, item{ns, v})
			}
		}
	}
	if end < 0 {
		return false
	}
	hall, door := Corridor, Door
	if d.private != nil {
		hall, door = d.private.hall, d.private.door
	}
	for st := end; st >= 0 && st/4 != start; st = prev[st] {
		switch p := st / 4; d.Cells[p] {
		case Rock:
			d.Cells[p] = hall
		case Wall:
			d.Cells[p] = door
		}
	}
	return true
}

// steps are the four directions: east, west, south, north.
var steps = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

// cost of stepping onto x, y; ok is false where a corridor can't go: off the
// map, the map's edge, and a room's wall corners.
func (d *Dungeon) cost(x, y int) (int, bool) {
	if x <= 0 || y <= 0 || x >= d.W-1 || y >= d.H-1 || !d.inRegion(x, y) {
		return 0, false
	}
	c, ok := d.squareCost(x, y)
	if m := d.Opts.mask; ok && m != nil && d.At(x, y) == Rock {
		// Outside the --shape outline: closed at strict 1, dearer the
		// stricter below that (G17).
		if out := m.outside(x, y); out > 0 {
			if m.strict == 1 {
				return 0, false
			}
			c += int(math.Round(m.strict * 30))
		}
	}
	return c, ok
}

func (d *Dungeon) squareCost(x, y int) (int, bool) {
	if d.private != nil {
		return d.private.cost(d, x, y)
	}
	switch d.At(x, y) {
	case Rock:
		if d.roomAt(x, y, false) >= 0 {
			return 0, false // a pillar on a room's floor
		}
		return costRock, true
	case Corridor:
		return d.halls.corridor, true
	case Wall:
		if d.corner(x, y) {
			return 0, false
		}
		return costWall, true
	case Tunnel, SecretDoor, Service, ServiceDoor:
		// The main network never runs along a hidden passage. Generation
		// digs those last, but edits dig after them.
		return 0, false
	}
	return costOpen, true
}

// corner reports whether the wall square at x, y is a corner of its room.
func (d *Dungeon) corner(x, y int) bool {
	r := d.rects[d.owner[y*d.W+x]]
	return (x == r.X-1 || x == r.X+r.W) && (y == r.Y-1 || y == r.Y+r.H)
}

type item struct{ p, dist int }

type pq []item

func (q pq) Len() int           { return len(q) }
func (q pq) Less(i, j int) bool { return q[i].dist < q[j].dist }
func (q pq) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *pq) Push(x any)        { *q = append(*q, x.(item)) }
func (q *pq) Pop() any          { old := *q; it := old[len(old)-1]; *q = old[:len(old)-1]; return it }

// addDeadEnds digs n short spurs off existing corridors into solid rock, each
// 2 to 6 squares, never touching anything but the corridor it leaves (G12).
// It gives up on a spur after a few tries, so a cramped map may get fewer.
func (d *Dungeon) addDeadEnds(rng *rand.Rand, n int) {
	var corridors []int
	for p, c := range d.Cells {
		if c == Corridor {
			corridors = append(corridors, p)
		}
	}
	if len(corridors) == 0 {
		return
	}
	for range n {
		for range 30 {
			p := corridors[rng.IntN(len(corridors))]
			s := steps[rng.IntN(4)]
			length := 2 + rng.IntN(5)
			if path := d.spur(p, s, length); path != nil {
				for _, q := range path {
					d.Cells[q] = Corridor
				}
				break
			}
		}
	}
}

// spur returns the squares of a straight spur from p in direction s, or nil if
// it would leave rock or touch any open square or wall on the way.
func (d *Dungeon) spur(p int, s [2]int, length int) []int {
	x, y := p%d.W, p/d.W
	if d.openAround(x, y) != 2 {
		return nil // only from a plain stretch of corridor, not a junction or an end
	}
	var path []int
	for range length {
		x, y = x+s[0], y+s[1]
		if x <= 1 || y <= 1 || x >= d.W-2 || y >= d.H-2 || d.At(x, y) != Rock || d.Outside(x, y) > 0 || !d.inRegion(x, y) {
			return nil
		}
		for _, t := range steps {
			if t[0] == -s[0] && t[1] == -s[1] {
				continue // the square it came from
			}
			if d.At(x+t[0], y+t[1]) != Rock {
				return nil
			}
		}
		path = append(path, y*d.W+x)
	}
	return path
}

// openAround counts the open squares (floor, corridor, door) next to x, y.
func (d *Dungeon) openAround(x, y int) int {
	n := 0
	for _, s := range steps {
		switch d.At(x+s[0], y+s[1]) {
		case Floor, Corridor, Door:
			n++
		}
	}
	return n
}
