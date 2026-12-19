package region

import (
	"cmp"
	"slices"
)

// Downhill is the index of the lowest neighbour of land hex i, or -1 for
// water. Elevations are depression-filled, so the lowest neighbour of a
// land hex is always strictly lower than it.
func (r *Region) Downhill(i int) int {
	if r.Hexes[i].Biome.Water() {
		return -1
	}
	g := r.Grid()
	best := -1
	var nb [6]int
	for _, j := range g.Neighbours(nb[:0], i) {
		if best < 0 || r.Hexes[j].Elevation < r.Hexes[best].Elevation {
			best = j
		}
	}
	if best >= 0 && r.Hexes[best].Elevation >= r.Hexes[i].Elevation {
		return -1
	}
	return best
}

// SameRiver reports whether adjacent river hexes a and b lie along the same
// watercourse (consecutive along a recorded river or its confluence).
func (r *Region) SameRiver(a, b int) bool {
	if r.Hexes[a].River == 0 || r.Hexes[b].River == 0 {
		return false
	}
	if len(r.Rivers) == 0 {
		return r.Downhill(a) == b || r.Downhill(b) == a
	}
	aid, bid := r.Hexes[a].ID, r.Hexes[b].ID
	for _, rv := range r.Rivers {
		for k := 0; k+1 < len(rv.Hexes); k++ {
			if (rv.Hexes[k] == aid && rv.Hexes[k+1] == bid) || (rv.Hexes[k] == bid && rv.Hexes[k+1] == aid) {
				return true
			}
		}
		if len(rv.Hexes) > 0 && rv.Mouth != "" {
			last := rv.Hexes[len(rv.Hexes)-1]
			if (last == aid && rv.Mouth == bid) || (last == bid && rv.Mouth == aid) {
				return true
			}
		}
	}
	return false
}

// rivers picks sources on high, wet ground and runs each downhill until it
// reaches the sea, a lake, or a river already drawn (where it joins).
func (gn *gen) rivers() {
	hs := gn.r.Hexes
	rng := stream(gn.o.Seed, streamRivers)
	var landElev []float64
	for _, h := range hs {
		if !h.Biome.Water() {
			landElev = append(landElev, h.Elevation)
		}
	}
	n := count(gn.o.Rivers, len(landElev), 40)
	if n == 0 || len(landElev) == 0 {
		return
	}
	slices.Sort(landElev)
	high := landElev[len(landElev)*45/100]
	nearWater := gn.distTo(func(i int) bool { return hs[i].Biome.Water() })
	type cand struct {
		i     int
		score float64
	}
	var cands []cand
	for i, h := range hs {
		if h.Biome.Water() || nearWater[i] < 2 || h.Elevation < high || h.Moisture < 0.4 {
			continue
		}
		cands = append(cands, cand{i, 0.55*h.Elevation + 0.45*h.Moisture + 0.2*rng.Float64()})
	}
	slices.SortStableFunc(cands, func(a, b cand) int { return cmp.Compare(b.score, a.score) })
	onRiver := map[int]int{} // hex index -> river ID
	var sources []int
	for _, c := range cands {
		if len(gn.r.Rivers) >= n {
			break
		}
		if _, taken := onRiver[c.i]; taken {
			continue
		}
		spaced := true
		for _, s := range sources {
			if gn.dist(s, c.i) < 3 {
				spaced = false
				break
			}
		}
		if !spaced {
			continue
		}
		var path []int
		into, joins, mouth := "", 0, -1
		for at := c.i; ; {
			path = append(path, at)
			next := gn.r.Downhill(at)
			if next < 0 { // can't happen on filled land, but never loop
				break
			}
			if hs[next].Biome.Water() {
				into, mouth = string(hs[next].Biome), next
				break
			}
			if id, ok := onRiver[next]; ok {
				into, joins, mouth = "river", id, next
				break
			}
			at = next
		}
		if mouth < 0 || len(path) < 2 {
			continue
		}
		id := len(gn.r.Rivers) + 1
		rv := River{ID: id, Mouth: hs[mouth].ID, Into: into, Joins: joins}
		for _, p := range path {
			rv.Hexes = append(rv.Hexes, hs[p].ID)
			onRiver[p] = id
		}
		gn.r.Rivers = append(gn.r.Rivers, rv)
		sources = append(sources, c.i)
		// Flow: every hex from here to the water carries one more river.
		for at := c.i; at >= 0 && !hs[at].Biome.Water(); at = gn.r.Downhill(at) {
			hs[at].River++
		}
	}
}
