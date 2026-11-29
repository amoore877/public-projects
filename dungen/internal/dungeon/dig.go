package dungeon

import "container/heap"

// What it costs a corridor to pass through each kind of square. Reusing
// passages is cheap and digging rock is not, so corridors share routes.
// Crossing a wall is dear, so a corridor goes through a wall once, straight
// in, rather than along it; existing doors are reused.
const (
	costOpen = 1  // floor, corridor, door
	costRock = 4  // dig
	costTurn = 6  // bend a corridor being dug
	costWall = 40 // make a door
)

// dig joins room a to room b along the cheapest path between their centres,
// turning rock into corridor and wall into door. The search tracks the
// direction of travel and charges for turning while digging, so corridors run
// straight with few bends rather than in staircases.
func (d *Dungeon) dig(a, b Rect) {
	ax, ay := a.Center()
	bx, by := b.Center()
	start, goal := ay*d.W+ax, by*d.W+bx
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
		for nd, s := range steps {
			nx, ny := x+s[0], y+s[1]
			cost, ok := d.cost(nx, ny)
			if !ok {
				continue
			}
			if nd != dir && d.At(nx, ny) == Rock {
				cost += costTurn
			}
			ns := (ny*d.W+nx)*4 + nd
			if v := cur.dist + cost; dist[ns] < 0 || v < dist[ns] {
				dist[ns], prev[ns] = v, cur.p
				heap.Push(q, item{ns, v})
			}
		}
	}
	for st := end; st >= 0 && st/4 != start; st = prev[st] {
		switch p := st / 4; d.Cells[p] {
		case Rock:
			d.Cells[p] = Corridor
		case Wall:
			d.Cells[p] = Door
		}
	}
}

// steps are the four directions: east, west, south, north.
var steps = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

// cost of stepping onto x, y; ok is false where a corridor can't go: off the
// map, the map's edge, and a room's wall corners.
func (d *Dungeon) cost(x, y int) (int, bool) {
	if x <= 0 || y <= 0 || x >= d.W-1 || y >= d.H-1 {
		return 0, false
	}
	switch d.At(x, y) {
	case Rock:
		return costRock, true
	case Wall:
		if d.corner(x, y) {
			return 0, false
		}
		return costWall, true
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
