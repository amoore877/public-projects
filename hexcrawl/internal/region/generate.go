package region

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/hexcrawl/internal/hexgrid"
)

// Coasts a region can have.
var Coasts = []string{"west", "east", "north", "south", "island", "none", "random"}

// Climates a region can have.
var Climates = []string{"cold", "temperate", "warm"}

// Options control generation. Zero counts mean "pick from the map's size";
// use -1 for none.
type Options struct {
	Seed        uint64  `json:"seed"`
	Cols        int     `json:"cols"`
	Rows        int     `json:"rows"`
	HexMiles    float64 `json:"hex_miles"`
	Coast       string  `json:"coast"`   // see Coasts; random picks one by seed
	Sea         float64 `json:"sea"`     // fraction of hexes that are sea; 0 picks by coast
	Climate     string  `json:"climate"` // cold, temperate or warm
	Wetter      float64 `json:"wetter"`  // -1 .. 1 shifts moisture
	Rivers      int     `json:"rivers"`
	Settlements int     `json:"settlements"`
	POIs        int     `json:"pois"`
	BlankPOIs   bool    `json:"blank_pois,omitempty"` // leave points of interest unlabelled
}

// Defaults fills unset options.
func (o Options) Defaults() Options {
	if o.Cols == 0 && o.Rows == 0 {
		o.Cols, o.Rows = 24, 18
	}
	if o.HexMiles == 0 {
		o.HexMiles = 6
	}
	if o.Coast == "" {
		o.Coast = "random"
	}
	if o.Climate == "" {
		o.Climate = "temperate"
	}
	return o
}

// Validate reports a bad option.
func (o Options) Validate() error {
	if o.Cols < 2 || o.Rows < 2 || o.Cols > MaxSide || o.Rows > MaxSide {
		return fmt.Errorf("size %dx%d: want 2-%d each way", o.Cols, o.Rows, MaxSide)
	}
	if o.HexMiles <= 0 || o.HexMiles > 1000 {
		return fmt.Errorf("hex miles %v: want more than 0 and at most 1000", o.HexMiles)
	}
	if !slices.Contains(Coasts, o.Coast) {
		return fmt.Errorf("coast %q: want one of %s", o.Coast, strings.Join(Coasts, ", "))
	}
	if !slices.Contains(Climates, o.Climate) {
		return fmt.Errorf("climate %q: want one of %s", o.Climate, strings.Join(Climates, ", "))
	}
	if o.Sea < 0 || o.Sea > 0.9 {
		return fmt.Errorf("sea %v: want 0 to 0.9", o.Sea)
	}
	if o.Wetter < -1 || o.Wetter > 1 {
		return fmt.Errorf("wetter %v: want -1 to 1", o.Wetter)
	}
	for _, c := range []struct {
		n    int
		what string
	}{{o.Rivers, "rivers"}, {o.Settlements, "settlements"}, {o.POIs, "points of interest"}} {
		if c.n < -1 || c.n > 500 {
			return fmt.Errorf("%s %d: want -1 (none), 0 (auto) or up to 500", c.what, c.n)
		}
	}
	return nil
}

// Streams: each stage draws from its own seeded stream, so changing the
// number of settlements doesn't reshape the coast.
const (
	streamTerrain = iota + 1
	streamClimate
	streamRivers
	streamSettle
	streamNames
	streamPOI
	streamCoast
)

func stream(seed uint64, s uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15*s))
}

// gen is the working state of one generation.
type gen struct {
	o     Options
	g     hexgrid.Grid
	r     *Region
	elev  []float64
	nbr   [][]int
	coast string
}

// Generate makes a region. The same options always make the same region.
func Generate(o Options) (*Region, error) {
	o = o.Defaults()
	if err := o.Validate(); err != nil {
		return nil, err
	}
	g := hexgrid.Grid{Cols: o.Cols, Rows: o.Rows}
	r := &Region{Schema: Schema, Generator: "hexcrawl " + Version, Options: o,
		Cols: o.Cols, Rows: o.Rows, HexMiles: o.HexMiles,
		Hexes: make([]Hex, g.Len()), Rivers: []River{}, Settlements: []Settlement{}, Roads: []Road{}, POIs: []POI{}}
	gn := &gen{o: o, g: g, r: r, nbr: make([][]int, g.Len())}
	for i := range r.Hexes {
		r.Hexes[i].ID, r.Hexes[i].Axial = g.ID(i), g.Axial(i)
		gn.nbr[i] = g.Neighbours(nil, i)
	}
	gn.coast = o.Coast
	if gn.coast == "random" {
		pick := []string{"west", "east", "north", "south", "island"}
		gn.coast = pick[stream(o.Seed, streamCoast).IntN(len(pick))]
	}
	r.Coast = gn.coast
	gn.terrain()
	gn.fill()
	gn.climate()
	gn.biomes()
	gn.rivers()
	names := newNamer(stream(o.Seed, streamNames))
	gn.settle(names)
	gn.roads()
	gn.pois()
	gn.name(names)
	return r, nil
}

// count picks n, or an automatic number per land hex, or none for -1.
func count(n, land, per int) int {
	switch {
	case n < 0:
		return 0
	case n > 0:
		return n
	}
	return max(1, land/per)
}

func (gn *gen) land() int {
	n := 0
	for _, h := range gn.r.Hexes {
		if !h.Biome.Water() {
			n++
		}
	}
	return n
}

func (gn *gen) dist(a, b int) int { return hexgrid.Distance(gn.g.Axial(a), gn.g.Axial(b)) }

// Command is the hexcrawl command line that generates these options again.
func (o Options) Command() string {
	o = o.Defaults()
	parts := []string{"hexcrawl gen", fmt.Sprintf("--seed %d", o.Seed), fmt.Sprintf("--size %dx%d", o.Cols, o.Rows)}
	if o.HexMiles != 6 {
		parts = append(parts, "--hex-miles "+strconv.FormatFloat(o.HexMiles, 'f', -1, 64))
	}
	if o.Coast != "random" {
		parts = append(parts, "--coast "+o.Coast)
	}
	if o.Sea != 0 {
		parts = append(parts, "--sea "+strconv.FormatFloat(o.Sea, 'f', -1, 64))
	}
	if o.Climate != "temperate" {
		parts = append(parts, "--climate "+o.Climate)
	}
	if o.Wetter != 0 {
		parts = append(parts, "--wetter "+strconv.FormatFloat(o.Wetter, 'f', -1, 64))
	}
	for _, c := range []struct {
		n    int
		flag string
	}{{o.Rivers, "--rivers"}, {o.Settlements, "--settlements"}, {o.POIs, "--pois"}} {
		if c.n != 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.flag, c.n))
		}
	}
	if o.BlankPOIs {
		parts = append(parts, "--blank-pois")
	}
	return strings.Join(parts, " ")
}
