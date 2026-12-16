package region

import (
	"cmp"
	"math"
	"slices"
)

// biomeHome is how good a biome is to live in.
var biomeHome = map[Biome]float64{
	Plains: 3, Forest: 1.5, Hills: 1.5, Scrub: 1.2, Taiga: 1, Jungle: 0.6,
	Swamp: 0.2, Desert: 0.2, Tundra: 0.2, Mountains: -2,
}

// habitability scores a hex for a settlement: good ground, water (river,
// coast, lake shore), flat land and a mild climate.
func (gn *gen) habitability(i int) (score float64, river, coast, hill bool) {
	h := gn.r.Hexes[i]
	if h.Biome.Water() {
		return math.Inf(-1), false, false, false
	}
	score = biomeHome[h.Biome]
	if h.River > 0 {
		score += 2.5 + 0.3*math.Min(float64(h.River), 4)
		river = true
	}
	rough := 0.0
	for _, j := range gn.nbr[i] {
		n := gn.r.Hexes[j]
		switch n.Biome {
		case Sea:
			coast = true
		case Lake:
			score += 0.6
		}
		if n.River > 0 && h.River == 0 {
			score += 0.5
		}
		if !n.Biome.Water() {
			rough += math.Abs(n.Elevation - h.Elevation)
		}
	}
	if coast {
		score += 2
	}
	score -= 4 * rough / float64(len(gn.nbr[i]))
	score -= 2.5 * math.Abs(h.Temperature-0.55)
	hill = h.Biome == Hills
	return score, river, coast, hill
}

// settle places settlements greedily by habitability, kept apart, then
// sizes them: the best sites become cities and towns.
func (gn *gen) settle(names *namer) {
	hs := gn.r.Hexes
	rng := stream(gn.o.Seed, streamSettle)
	land := gn.land()
	n := count(gn.o.Settlements, land, 30)
	if n == 0 || land == 0 {
		return
	}
	type site struct {
		i                  int
		score              float64
		river, coast, hill bool
	}
	var sites []site
	for i := range hs {
		s, rv, co, hi := gn.habitability(i)
		if math.IsInf(s, -1) || hs[i].Biome == Mountains {
			continue
		}
		sites = append(sites, site{i, s + rng.Float64(), rv, co, hi})
	}
	slices.SortStableFunc(sites, func(a, b site) int { return cmp.Compare(b.score, a.score) })
	cities := max(1, n/10)
	towns := max(0, n*3/10)
	spacing := 3
	if land/n >= 40 {
		spacing = 4
	}
	var chosen []site
	for _, s := range sites {
		if len(chosen) >= n {
			break
		}
		ok := true
		for _, c := range chosen {
			if gn.dist(c.i, s.i) < spacing {
				ok = false
				break
			}
		}
		if ok {
			chosen = append(chosen, s)
		}
	}
	for k, s := range chosen {
		tier := Village
		switch {
		case k < cities:
			tier = City
		case k < cities+towns:
			tier = Town
		}
		id := k + 1
		gn.r.Settlements = append(gn.r.Settlements, Settlement{ID: id,
			Name: names.settlement(s.river, s.coast, s.hill), Tier: tier, Hex: hs[s.i].ID})
		hs[s.i].Settlement = id
	}
}

// poiKinds are suggestions for points of interest, by biome; any biome can
// also get one from poiAny.
var (
	poiAny   = []string{"ruined watchtower", "shrine", "bandit camp", "monster lair", "abandoned farmstead", "old battlefield", "hermit's hut"}
	poiBiome = map[Biome][]string{
		Plains:    {"barrow mound", "standing stones", "nomad camp"},
		Scrub:     {"standing stones", "dry well", "gallows hill"},
		Forest:    {"druid grove", "witch's cottage", "hunting lodge", "fey ring"},
		Taiga:     {"trapper's cabin", "frozen shrine", "wolf den"},
		Jungle:    {"vine-choked temple", "serpent idol", "lost expedition"},
		Hills:     {"cave", "hill fort", "abandoned mine"},
		Mountains: {"dragon's lair", "dwarven gate", "mountain monastery", "cave"},
		Swamp:     {"sunken temple", "bog witch", "drowned village"},
		Desert:    {"buried city", "oasis", "sphinx"},
		Tundra:    {"giant's cairn", "ice-bound ship", "mammoth graveyard"},
	}
)

// pois scatters points of interest on land without settlements, at least
// two hexes apart, and labels them unless asked to leave them blank.
func (gn *gen) pois() {
	hs := gn.r.Hexes
	rng := stream(gn.o.Seed, streamPOI)
	n := count(gn.o.POIs, gn.land(), 25)
	var free []int
	for i, h := range hs {
		if !h.Biome.Water() && h.Settlement == 0 {
			free = append(free, i)
		}
	}
	rng.Shuffle(len(free), func(a, b int) { free[a], free[b] = free[b], free[a] })
	var chosen []int
	for _, i := range free {
		if len(chosen) >= n {
			break
		}
		ok := true
		for _, c := range chosen {
			if gn.dist(c, i) < 2 {
				ok = false
				break
			}
		}
		if ok {
			chosen = append(chosen, i)
		}
	}
	// Number them in reading order, so POI 1 is near the top left.
	slices.Sort(chosen)
	for k, i := range chosen {
		p := POI{ID: k + 1, Hex: hs[i].ID}
		kinds := append(slices.Clone(poiAny), poiBiome[hs[i].Biome]...)
		kind := kinds[rng.IntN(len(kinds))]
		if !gn.o.BlankPOIs {
			p.Kind = kind
		}
		gn.r.POIs = append(gn.r.POIs, p)
		hs[i].POI = p.ID
	}
}

// name names the region, the longer rivers and the larger lakes.
func (gn *gen) name(names *namer) {
	gn.r.Name = names.region()
	hs := gn.r.Hexes
	// A river's reach is its own hexes plus everything downstream.
	type rl struct{ k, n int }
	var rs []rl
	for k, rv := range gn.r.Rivers {
		n := len(rv.Hexes)
		for at := gn.r.Index(rv.Mouth); at >= 0 && !hs[at].Biome.Water(); at = gn.r.Downhill(at) {
			n++
		}
		rs = append(rs, rl{k, n})
	}
	slices.SortStableFunc(rs, func(a, b rl) int { return cmp.Compare(b.n, a.n) })
	for _, x := range rs {
		if x.n >= 5 {
			gn.r.Rivers[x.k].Name = names.river()
		}
	}
	// Lakes: name each connected body of two or more hexes.
	seen := make([]bool, len(hs))
	for i := range hs {
		if hs[i].Biome != Lake || seen[i] {
			continue
		}
		body := []int{i}
		seen[i] = true
		for q := 0; q < len(body); q++ {
			for _, j := range gn.nbr[body[q]] {
				if hs[j].Biome == Lake && !seen[j] {
					seen[j] = true
					body = append(body, j)
				}
			}
		}
		if len(body) >= 2 {
			nm := names.lake()
			for _, j := range body {
				hs[j].Water = nm
			}
		}
	}
}
