package region

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
)

// roadCost is the cost for a road builder to step from hex a into hex b:
// the terrain, a little more to bridge a river, and much less where a road
// already runs, so later roads reuse earlier ones.
func (r *Region) roadCost(a, b int) float64 {
	h := r.Hexes[b]
	if h.Biome.Water() {
		return math.Inf(1)
	}
	if h.Road && r.Hexes[a].Road {
		return 0.35
	}
	c := h.Biome.TravelCost()
	if h.River > 0 && r.Hexes[a].River == 0 {
		c += 0.75
	}
	return c
}

// Route finds the cheapest path from a to b with A*, or nil if b can't be
// reached. cost must be at least minCost per step.
func (r *Region) Route(a, b int, cost func(a, b int) float64, minCost float64) []int {
	g := r.Grid()
	n := g.Len()
	dist := make([]float64, n)
	from := make([]int, n)
	for i := range dist {
		dist[i] = math.Inf(1)
		from[i] = -1
	}
	goal := g.Axial(b)
	h := func(i int) float64 {
		d := g.Axial(i)
		return minCost * float64(hexDistanceAxial(d.Q-goal.Q, d.R-goal.R))
	}
	dist[a] = 0
	var open pq
	heap.Push(&open, item{a, h(a)})
	var nb []int
	for open.Len() > 0 {
		c := heap.Pop(&open).(item)
		if c.i == b {
			break
		}
		if c.e > dist[c.i]+h(c.i)+1e-9 {
			continue // stale
		}
		nb = g.Neighbours(nb[:0], c.i)
		for _, j := range nb {
			step := cost(c.i, j)
			if math.IsInf(step, 1) {
				continue
			}
			if d := dist[c.i] + step; d < dist[j]-1e-12 {
				dist[j] = d
				from[j] = c.i
				heap.Push(&open, item{j, d + h(j)})
			}
		}
	}
	if math.IsInf(dist[b], 1) {
		return nil
	}
	var p []int
	for at := b; at >= 0; at = from[at] {
		p = append(p, at)
		if at == a {
			break
		}
	}
	slices.Reverse(p)
	return p
}

func hexDistanceAxial(dq, dr int) int {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return (abs(dq) + abs(dr) + abs(dq+dr)) / 2
}

// Landmass labels each land hex with its connected landmass (from 1); water
// is 0.
func (r *Region) Landmass() []int {
	g := r.Grid()
	lab := make([]int, len(r.Hexes))
	next := 0
	var nb []int
	for i := range r.Hexes {
		if r.Hexes[i].Biome.Water() || lab[i] != 0 {
			continue
		}
		next++
		lab[i] = next
		q := []int{i}
		for len(q) > 0 {
			c := q[0]
			q = q[1:]
			nb = g.Neighbours(nb[:0], c)
			for _, j := range nb {
				if !r.Hexes[j].Biome.Water() && lab[j] == 0 {
					lab[j] = next
					q = append(q, j)
				}
			}
		}
	}
	return lab
}

// roads joins the settlements on each landmass: a minimum spanning tree by
// distance, plus a link from every city and town to its nearest other city
// or town, each routed by A* over terrain cost and reusing roads already
// built.
func (gn *gen) roads() {
	r := gn.r
	ss := r.Settlements
	if len(ss) < 2 {
		return
	}
	lab := r.Landmass()
	at := make([]int, len(ss))
	for k, s := range ss {
		at[k] = r.Index(s.Hex)
	}
	type edge struct{ a, b, d int }
	var all []edge
	for a := range ss {
		for b := a + 1; b < len(ss); b++ {
			if lab[at[a]] == lab[at[b]] {
				all = append(all, edge{a, b, gn.dist(at[a], at[b])})
			}
		}
	}
	slices.SortStableFunc(all, func(x, y edge) int { return cmp.Compare(x.d, y.d) })
	parent := make([]int, len(ss))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	var plan []edge
	used := map[[2]int]bool{}
	for _, e := range all {
		if ra, rb := find(e.a), find(e.b); ra != rb {
			parent[ra] = rb
			plan = append(plan, e)
			used[[2]int{e.a, e.b}] = true
		}
	}
	for a, s := range ss {
		if s.Tier == Village {
			continue
		}
		best := -1
		for _, e := range all {
			o := -1
			switch {
			case e.a == a:
				o = e.b
			case e.b == a:
				o = e.a
			}
			if o >= 0 && ss[o].Tier != Village {
				best = o
				break // all is sorted by distance
			}
		}
		if best >= 0 {
			k := [2]int{min(a, best), max(a, best)}
			if !used[k] {
				used[k] = true
				plan = append(plan, edge{k[0], k[1], gn.dist(at[a], at[best])})
			}
		}
	}
	for _, e := range plan {
		p := r.Route(at[e.a], at[e.b], r.roadCost, 0.35)
		if p == nil {
			continue
		}
		rd := Road{From: ss[e.a].ID, To: ss[e.b].ID}
		for _, i := range p {
			r.Hexes[i].Road = true
			rd.Hexes = append(rd.Hexes, r.Hexes[i].ID)
		}
		r.Roads = append(r.Roads, rd)
	}
}
