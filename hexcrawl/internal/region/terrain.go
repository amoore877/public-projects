package region

import (
	"cmp"
	"container/heap"
	"math"
	"slices"
)

// pos is a hex's centre in hex-size units, and the map's extent.
func (gn *gen) pos(i int) (x, y float64) {
	c, r := gn.g.ColRow(i)
	return 1.5 * float64(c), math.Sqrt(3) * (float64(r) + 0.5*float64(c&1))
}

func (gn *gen) extent() (w, h float64) {
	return math.Max(1.5*float64(gn.g.Cols-1), 1), math.Max(math.Sqrt(3)*float64(gn.g.Rows), 1)
}

// seaFraction is the share of hexes that start as sea.
func (gn *gen) seaFraction() float64 {
	if gn.o.Sea > 0 {
		return gn.o.Sea
	}
	switch gn.coast {
	case "none":
		return 0
	case "island":
		return 0.45
	}
	return 0.3
}

// terrain rolls raw elevation from noise, shaped by the coast, then sets
// sea level so the asked-for share of the map is sea. Low ground that
// can't reach the map edge through other low ground stays land: it's a
// basin, which fill may turn into a lake.
func (gn *gen) terrain() {
	rng := stream(gn.o.Seed, streamTerrain)
	n := newNoise(rng)
	rn := newNoise(rng)
	w, h := gn.extent()
	f := 2.4 / math.Max(w, h)
	raw := make([]float64, gn.g.Len())
	for i := range raw {
		x, y := gn.pos(i)
		u, v := x/w, y/h
		var grad float64
		switch gn.coast {
		case "west":
			grad = u
		case "east":
			grad = 1 - u
		case "north":
			grad = v
		case "south":
			grad = 1 - v
		case "island":
			du, dv := (u-0.5)*2, (v-0.5)*2
			grad = 1 - math.Min(1, math.Sqrt(du*du+dv*dv)/1.2)
		default:
			grad = 0.5
		}
		raw[i] = 0.55*n.fbm(x*f, y*f, 5) + 0.35*rn.ridge(x*f*1.2+40, y*f*1.2+40, 4) + 0.9*grad
	}
	gn.elev = raw
	frac := gn.seaFraction()
	sea := make([]bool, len(raw))
	sl := math.Inf(-1)
	if frac > 0 {
		sorted := slices.Clone(raw)
		slices.Sort(sorted)
		sl = sorted[min(len(sorted)-1, int(frac*float64(len(sorted))))]
		// Sea is low ground connected to the map edge.
		var q []int
		for i, e := range raw {
			if e < sl && gn.g.OnEdge(i) {
				sea[i] = true
				q = append(q, i)
			}
		}
		for len(q) > 0 {
			c := q[0]
			q = q[1:]
			for _, j := range gn.nbr[c] {
				if !sea[j] && raw[j] < sl {
					sea[j] = true
					q = append(q, j)
				}
			}
		}
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, e := range raw {
		lo, hi = math.Min(lo, e), math.Max(hi, e)
	}
	if math.IsInf(sl, -1) {
		sl = lo - 1e-3
	}
	gn.elev = make([]float64, len(raw))
	for i, e := range raw {
		hx := &gn.r.Hexes[i]
		if sea[i] {
			hx.Biome = Sea
			gn.elev[i] = -math.Max(sl-e, 1e-3) / math.Max(sl-lo, 1e-3)
			continue
		}
		gn.elev[i] = 0.002 + math.Max(e-sl, 0)/math.Max(hi-sl, 1e-9)
	}
}

// eps is the least drop between a hex and the next one downhill.
const eps = 1e-4

// lakeDepth is how deep a filled basin must be, at a hex, for the hex to
// be lake rather than a low, marshy flat.
const lakeDepth = 0.05

type item struct {
	i int
	e float64
}
type pq []item

func (p pq) Len() int { return len(p) }
func (p pq) Less(a, b int) bool {
	if p[a].e != p[b].e {
		return p[a].e < p[b].e
	}
	return p[a].i < p[b].i
}
func (p pq) Swap(a, b int) { p[a], p[b] = p[b], p[a] }
func (p *pq) Push(x any)   { *p = append(*p, x.(item)) }
func (p *pq) Pop() any {
	o := *p
	x := o[len(o)-1]
	*p = o[:len(o)-1]
	return x
}

// fill floods the land up from the sea (priority-flood with an epsilon
// slope), so every land hex has a strictly lower neighbour and water can
// always run downhill to the sea. Basins deeper than lakeDepth become
// lakes. With no sea the lowest hex is a lake that everything drains to.
func (gn *gen) fill() {
	hs := gn.r.Hexes
	filled := slices.Clone(gn.elev)
	done := make([]bool, len(hs))
	var p pq
	for i, h := range hs {
		if h.Biome == Sea {
			done[i] = true
			heap.Push(&p, item{i, filled[i]})
		}
	}
	if p.Len() == 0 {
		low := 0
		for i := range hs {
			if gn.elev[i] < gn.elev[low] {
				low = i
			}
		}
		hs[low].Biome = Lake
		done[low] = true
		heap.Push(&p, item{low, filled[low]})
	}
	var nb []int
	for p.Len() > 0 {
		c := heap.Pop(&p).(item)
		nb = gn.g.Neighbours(nb[:0], c.i)
		for _, j := range nb {
			if done[j] {
				continue
			}
			done[j] = true
			floor := math.Max(filled[c.i], 0) + eps
			if filled[j] < floor {
				filled[j] = floor
			}
			heap.Push(&p, item{j, filled[j]})
		}
	}
	gn.lakes(filled)
	// Renormalise land so the highest hex is still 1.
	hi := 0.0
	for i, h := range hs {
		if h.Biome != Sea {
			hi = math.Max(hi, filled[i])
		}
	}
	for i := range hs {
		if hs[i].Biome != Sea {
			filled[i] /= hi
		}
		hs[i].Elevation = filled[i]
	}
	gn.elev = filled
}

// lakes turns the deepest parts of filled basins into lakes: in each
// connected basin, the hexes at least lakeDepth under the water line, at
// most a few per basin so a wide shallow bowl stays marsh and meadow.
func (gn *gen) lakes(filled []float64) {
	hs := gn.r.Hexes
	land := 0
	for _, h := range hs {
		if h.Biome != Sea {
			land++
		}
	}
	most := max(2, land/90)
	deep := func(i int) bool { return hs[i].Biome != Sea && filled[i]-gn.elev[i] >= lakeDepth }
	seen := make([]bool, len(hs))
	for i := range hs {
		if seen[i] || !deep(i) {
			continue
		}
		basin := []int{i}
		seen[i] = true
		for q := 0; q < len(basin); q++ {
			for _, j := range gn.nbr[basin[q]] {
				if !seen[j] && deep(j) {
					seen[j] = true
					basin = append(basin, j)
				}
			}
		}
		slices.SortStableFunc(basin, func(a, b int) int {
			return cmp.Compare(filled[b]-gn.elev[b], filled[a]-gn.elev[a])
		})
		for _, j := range basin[:min(most, len(basin))] {
			hs[j].Biome = Lake
		}
	}
}

// distTo is the hex distance from every hex to the nearest hex where
// want is true (BFS), or a large number if there is none.
func (gn *gen) distTo(want func(int) bool) []int {
	d := make([]int, gn.g.Len())
	var q []int
	for i := range d {
		d[i] = 1 << 20
		if want(i) {
			d[i] = 0
			q = append(q, i)
		}
	}
	for len(q) > 0 {
		c := q[0]
		q = q[1:]
		for _, j := range gn.nbr[c] {
			if d[j] > d[c]+1 {
				d[j] = d[c] + 1
				q = append(q, j)
			}
		}
	}
	return d
}

// climate sets temperature (latitude, height and noise) and moisture
// (noise, nearness to water and the wetter option).
func (gn *gen) climate() {
	rng := stream(gn.o.Seed, streamClimate)
	nt, nm := newNoise(rng), newNoise(rng)
	w, h := gn.extent()
	f := 2.0 / math.Max(w, h)
	shift := map[string]float64{"cold": -0.3, "temperate": 0, "warm": 0.3}[gn.o.Climate]
	span := float64(gn.g.Rows) * gn.o.HexMiles
	lat := math.Min(0.6, math.Max(0.06, span/1200))
	hs := gn.r.Hexes
	water := gn.distTo(func(i int) bool { return hs[i].Biome.Water() })
	for i := range hs {
		x, y := gn.pos(i)
		v := y / h
		e := math.Max(hs[i].Elevation, 0)
		t := 0.55 + shift + lat*(v-0.5) - 0.45*e + 0.15*nt.fbm(x*f+100, y*f, 3)
		m := 0.36 + 0.45*nm.fbm(x*f-60, y*f+20, 4) + 0.25*math.Exp(-float64(water[i])/4) + 0.4*gn.o.Wetter
		hs[i].Temperature = round3(clamp01(t))
		hs[i].Moisture = round3(clamp01(m))
	}
}

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

// round3 keeps save files short; generation reads only rounded values.
func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// biomes classifies land: the highest ground is mountains and hills, the
// rest goes by temperature and moisture (a small Whittaker diagram).
func (gn *gen) biomes() {
	hs := gn.r.Hexes
	var land []float64
	for _, h := range hs {
		if !h.Biome.Water() {
			land = append(land, h.Elevation)
		}
	}
	if len(land) == 0 {
		return
	}
	slices.Sort(land)
	q := func(p float64) float64 { return land[min(len(land)-1, int(p*float64(len(land))))] }
	hill, mount := q(0.76), q(0.91)
	for i := range hs {
		hx := &hs[i]
		if hx.Biome.Water() {
			continue
		}
		e, t, m := hx.Elevation, hx.Temperature, hx.Moisture
		switch {
		case e >= mount && len(land) >= 10:
			hx.Biome = Mountains
		case e >= hill && len(land) >= 10:
			hx.Biome = Hills
		case t < 0.18:
			hx.Biome = Tundra
		case t < 0.32:
			if m > 0.4 {
				hx.Biome = Taiga
			} else {
				hx.Biome = Tundra
			}
		case t > 0.72:
			switch {
			case m < 0.3:
				hx.Biome = Desert
			case m < 0.58:
				hx.Biome = Scrub
			default:
				hx.Biome = Jungle
			}
		default:
			switch {
			case m < 0.24:
				hx.Biome = Scrub
			case m < 0.5:
				hx.Biome = Plains
			case m > 0.8 && e < 0.25:
				hx.Biome = Swamp
			default:
				hx.Biome = Forest
			}
		}
	}
}
