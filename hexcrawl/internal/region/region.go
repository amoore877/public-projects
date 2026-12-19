// Package region generates and stores a hex-crawl region: terrain and
// biomes, rivers, lakes, settlements, roads and points of interest on a
// rectangle of flat-topped hexes.
package region

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"

	"github.com/amoore877/public-projects/hexcrawl/internal/hexgrid"
)

// Version is the program version written into save files.
const Version = "0.1.0"

// Schema is the save-file schema version. Load refuses newer files.
const Schema = 1

// Biome is a hex's terrain.
type Biome string

// Biomes.
const (
	Sea       Biome = "sea"
	Lake      Biome = "lake"
	Plains    Biome = "plains"
	Forest    Biome = "forest"
	Hills     Biome = "hills"
	Mountains Biome = "mountains"
	Swamp     Biome = "swamp"
	Desert    Biome = "desert"
	Scrub     Biome = "scrub"
	Jungle    Biome = "jungle"
	Taiga     Biome = "taiga"
	Tundra    Biome = "tundra"
)

// Biomes lists every biome, water first.
var Biomes = []Biome{Sea, Lake, Plains, Scrub, Forest, Taiga, Jungle, Hills, Mountains, Swamp, Desert, Tundra}

// Water reports whether b is sea or lake.
func (b Biome) Water() bool { return b == Sea || b == Lake }

// TravelCost multiplies the time to cross a hex of this biome off-road
// (plains are 1). Water is impassable (0).
func (b Biome) TravelCost() float64 {
	switch b {
	case Plains, Scrub:
		return 1
	case Tundra:
		return 1.25
	case Forest, Taiga, Hills, Desert:
		return 1.5
	case Jungle, Swamp:
		return 2
	case Mountains:
		return 3
	}
	return 0
}

// Hex is one hex of the region.
type Hex struct {
	ID string `json:"id"` // column then row, 1-based: "0312"
	hexgrid.Axial
	Biome Biome `json:"biome"`
	// Elevation is 0 at sea level and 1 at the highest land; sea is below 0.
	// Land elevations are depression-filled, so every land hex has a lower
	// neighbour on its way to water.
	Elevation   float64 `json:"elevation"`
	Moisture    float64 `json:"moisture"`             // 0 dry .. 1 wet
	Temperature float64 `json:"temperature"`          // 0 frozen .. 1 tropical
	River       int     `json:"river,omitempty"`      // river size through this hex (0: none)
	Road        bool    `json:"road,omitempty"`       // a road runs through it
	Settlement  int     `json:"settlement,omitempty"` // settlement ID
	POI         int     `json:"poi,omitempty"`        // point-of-interest ID
	Water       string  `json:"water_name,omitempty"` // a lake's name
	Note        string  `json:"note,omitempty"`
}

// Tier is a settlement's size.
type Tier string

// Settlement tiers, biggest first.
const (
	City    Tier = "city"
	Town    Tier = "town"
	Village Tier = "village"
)

// Settlement is a city, town or village.
type Settlement struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Tier Tier   `json:"tier"`
	Hex  string `json:"hex"`
	Note string `json:"note,omitempty"`
}

// River runs from a source downhill to the sea, a lake, or another river.
type River struct {
	ID    int      `json:"id"`
	Name  string   `json:"name,omitempty"`
	Hexes []string `json:"hexes"`           // source first; the last hex is land
	Mouth string   `json:"mouth"`           // the water hex it flows into
	Into  string   `json:"into"`            // "sea", "lake" or "river"
	Joins int      `json:"joins,omitempty"` // the river it joins, for "river"
}

// Road joins two settlements.
type Road struct {
	From  int      `json:"from"`
	To    int      `json:"to"`
	Hexes []string `json:"hexes"`
}

// POI is a point of interest for the GM to fill in.
type POI struct {
	ID   int    `json:"id"`
	Hex  string `json:"hex"`
	Kind string `json:"kind,omitempty"` // empty: left blank for the GM
	Note string `json:"note,omitempty"`
}

// Region is a whole generated map, as saved.
type Region struct {
	Schema      int          `json:"schema"`
	Generator   string       `json:"generator"`
	Name        string       `json:"name"`
	Options     Options      `json:"options"`
	Coast       string       `json:"coast"` // the coast generated (options may say random)
	Cols        int          `json:"cols"`
	Rows        int          `json:"rows"`
	HexMiles    float64      `json:"hex_miles"`
	Hexes       []Hex        `json:"hexes"`
	Rivers      []River      `json:"rivers"`
	Settlements []Settlement `json:"settlements"`
	Roads       []Road       `json:"roads"`
	POIs        []POI        `json:"pois"`
}

// Grid is the region's hex grid.
func (r *Region) Grid() hexgrid.Grid { return hexgrid.Grid{Cols: r.Cols, Rows: r.Rows} }

// Hex finds a hex by its ID.
func (r *Region) Hex(id string) (*Hex, error) {
	i, err := r.Grid().Parse(id)
	if err != nil {
		return nil, err
	}
	return &r.Hexes[i], nil
}

// Index is the storage index of hex id, or -1.
func (r *Region) Index(id string) int {
	i, err := r.Grid().Parse(id)
	if err != nil {
		return -1
	}
	return i
}

// SettlementByID returns settlement id, or nil.
func (r *Region) SettlementByID(id int) *Settlement {
	for i := range r.Settlements {
		if r.Settlements[i].ID == id {
			return &r.Settlements[i]
		}
	}
	return nil
}

// POIByID returns point of interest id, or nil.
func (r *Region) POIByID(id int) *POI {
	for i := range r.POIs {
		if r.POIs[i].ID == id {
			return &r.POIs[i]
		}
	}
	return nil
}

// RoadBetween reports whether a road runs directly between adjacent hexes
// a and b (by index).
func (r *Region) RoadBetween(a, b int) bool {
	ida, idb := r.Hexes[a].ID, r.Hexes[b].ID
	for _, rd := range r.Roads {
		for k := 1; k < len(rd.Hexes); k++ {
			x, y := rd.Hexes[k-1], rd.Hexes[k]
			if (x == ida && y == idb) || (x == idb && y == ida) {
				return true
			}
		}
	}
	return false
}

// Write saves the region as indented JSON.
func (r *Region) Write(w io.Writer) error {
	e := json.NewEncoder(w)
	e.SetIndent("", " ")
	return e.Encode(r)
}

// Save writes the region to path, via a temporary file so a failed write
// leaves the old file alone.
func (r *Region) Save(path string) error {
	return writeAtomic(path, r.Write)
}

func writeAtomic(path string, write func(io.Writer) error) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// Read loads and checks a region.
func Read(rd io.Reader) (*Region, error) {
	var r Region
	if err := json.NewDecoder(rd).Decode(&r); err != nil {
		return nil, fmt.Errorf("not a hexcrawl region: %v", err)
	}
	if r.Schema == 0 {
		return nil, errors.New("not a hexcrawl region (no schema version)")
	}
	if r.Schema > Schema {
		return nil, fmt.Errorf("region schema %d is newer than this hexcrawl reads (%d); upgrade hexcrawl", r.Schema, Schema)
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	return &r, nil
}

// Load reads a region file.
func Load(path string) (*Region, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := Read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

// check validates the shape of a loaded region, so the renderers and the
// journey tracker can index it without guarding every lookup.
func (r *Region) check() error {
	if r.Cols < 1 || r.Rows < 1 || r.Cols > MaxSide || r.Rows > MaxSide {
		return fmt.Errorf("size %dx%d: want 1-%d each way", r.Cols, r.Rows, MaxSide)
	}
	g := r.Grid()
	if len(r.Hexes) != g.Len() {
		return fmt.Errorf("%d hexes for a %dx%d map (want %d)", len(r.Hexes), r.Cols, r.Rows, g.Len())
	}
	if r.HexMiles <= 0 {
		return fmt.Errorf("hex_miles %v: must be more than 0", r.HexMiles)
	}
	for i, h := range r.Hexes {
		if h.ID != g.ID(i) || h.Axial != g.Axial(i) {
			return fmt.Errorf("hex %d is %q at %v; want %s at %v (hexes go row by row)", i, h.ID, h.Axial, g.ID(i), g.Axial(i))
		}
		if !slices.Contains(Biomes, h.Biome) {
			return fmt.Errorf("hex %s: unknown biome %q", h.ID, h.Biome)
		}
	}
	ids := func(what string, hexes ...string) error {
		for _, id := range hexes {
			if _, err := g.Parse(id); err != nil {
				return fmt.Errorf("%s: %v", what, err)
			}
		}
		return nil
	}
	for _, s := range r.Settlements {
		if err := ids("settlement "+s.Name, s.Hex); err != nil {
			return err
		}
	}
	for _, v := range r.Rivers {
		if len(v.Hexes) == 0 {
			return fmt.Errorf("river %d: has no hexes", v.ID)
		}
		if err := ids(fmt.Sprintf("river %d", v.ID), v.Hexes...); err != nil {
			return err
		}
		if err := ids(fmt.Sprintf("river %d mouth", v.ID), v.Mouth); err != nil {
			return err
		}
	}
	for _, rd := range r.Roads {
		if len(rd.Hexes) == 0 {
			return fmt.Errorf("road %d-%d: has no hexes", rd.From, rd.To)
		}
		if err := ids(fmt.Sprintf("road %d-%d", rd.From, rd.To), rd.Hexes...); err != nil {
			return err
		}
	}
	for _, p := range r.POIs {
		if err := ids(fmt.Sprintf("point of interest %d", p.ID), p.Hex); err != nil {
			return err
		}
	}
	return nil
}

// MaxSide is the largest map side: hex numbers have two digits each way.
const MaxSide = 99

// Feet is a rough height in feet for a hex, for the key: sea level is 0
// and the highest peak about 10,000 ft.
func (h Hex) Feet() int {
	if h.Elevation <= 0 || h.Biome.Water() {
		return 0
	}
	e := h.Elevation
	return int(math.Round(10000*e*e*e/50)) * 50
}

// RiverNames maps each hex a named river runs through (its own hexes and
// everything downstream to the water) to the river's name. A hex below a
// confluence takes the name of the river that reaches furthest.
func (r *Region) RiverNames() map[int]string {
	out := map[int]string{}
	type reach struct {
		name  string
		hexes []int
	}
	var rs []reach
	for _, rv := range r.Rivers {
		if rv.Name == "" {
			continue
		}
		var hx []int
		for _, id := range rv.Hexes {
			hx = append(hx, r.Index(id))
		}
		for at := r.Index(rv.Mouth); at >= 0 && !r.Hexes[at].Biome.Water(); at = r.Downhill(at) {
			hx = append(hx, at)
		}
		rs = append(rs, reach{rv.Name, hx})
	}
	slices.SortStableFunc(rs, func(a, b reach) int { return len(b.hexes) - len(a.hexes) })
	for _, x := range rs {
		for _, i := range x.hexes {
			if _, ok := out[i]; !ok && i >= 0 {
				out[i] = x.name
			}
		}
	}
	return out
}
