package region

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func mk(t *testing.T, o Options) *Region {
	t.Helper()
	r, err := Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func jsonOf(t *testing.T, r *Region) string {
	t.Helper()
	var b bytes.Buffer
	if err := r.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// variety is a spread of seeds, coasts, climates and sizes.
func variety() []Options {
	var os []Options
	coasts := []string{"west", "east", "north", "south", "island", "none", "random"}
	climates := []string{"cold", "temperate", "warm"}
	for k := range 28 {
		os = append(os, Options{Seed: uint64(k*7919 + 1), Coast: coasts[k%len(coasts)], Climate: climates[k%3],
			Cols: 12 + k%3*6, Rows: 10 + k%4*3, Wetter: float64(k%5-2) / 4})
	}
	return os
}

func TestDeterministic(t *testing.T) {
	for _, o := range variety()[:8] {
		a, b := jsonOf(t, mk(t, o)), jsonOf(t, mk(t, o))
		if a != b {
			t.Fatalf("seed %d: two runs differ", o.Seed)
		}
	}
	a := jsonOf(t, mk(t, Options{Seed: 1}))
	b := jsonOf(t, mk(t, Options{Seed: 2}))
	if a == b {
		t.Fatal("seeds 1 and 2 made the same region")
	}
}

func TestStagesHaveTheirOwnStreams(t *testing.T) {
	a := mk(t, Options{Seed: 5, Coast: "west"})
	b := mk(t, Options{Seed: 5, Coast: "west", Settlements: 3, POIs: -1})
	for i := range a.Hexes {
		if a.Hexes[i].Biome != b.Hexes[i].Biome || a.Hexes[i].Elevation != b.Hexes[i].Elevation {
			t.Fatalf("hex %s changed with the settlement count", a.Hexes[i].ID)
		}
	}
	if len(b.Settlements) != 3 || len(b.POIs) != 0 {
		t.Fatalf("got %d settlements, %d POIs", len(b.Settlements), len(b.POIs))
	}
}

func TestEveryLandHexDrainsDownhillToWater(t *testing.T) {
	for _, o := range variety() {
		r := mk(t, o)
		for i, h := range r.Hexes {
			if h.Biome.Water() {
				continue
			}
			steps := 0
			for at := i; !r.Hexes[at].Biome.Water(); steps++ {
				next := r.Downhill(at)
				if next < 0 {
					t.Fatalf("seed %d: hex %s has no lower neighbour (a pit)", o.Seed, r.Hexes[at].ID)
				}
				if r.Hexes[next].Elevation >= r.Hexes[at].Elevation {
					t.Fatalf("seed %d: %s -> %s doesn't descend", o.Seed, r.Hexes[at].ID, r.Hexes[next].ID)
				}
				at = next
				if steps > len(r.Hexes) {
					t.Fatalf("seed %d: drainage from %s loops", o.Seed, h.ID)
				}
			}
		}
	}
}

func TestRiversDescendAndReachWater(t *testing.T) {
	total := 0
	for _, o := range variety() {
		r := mk(t, o)
		byID := map[int]River{}
		for _, rv := range r.Rivers {
			byID[rv.ID] = rv
		}
		for _, rv := range r.Rivers {
			total++
			if len(rv.Hexes) < 2 {
				t.Fatalf("seed %d river %d: only %d hexes", o.Seed, rv.ID, len(rv.Hexes))
			}
			path := append(append([]string{}, rv.Hexes...), rv.Mouth)
			for k := 1; k < len(path); k++ {
				a, b := r.Index(path[k-1]), r.Index(path[k])
				if r.Grid().Direction(a, b) < 0 {
					t.Fatalf("seed %d river %d: %s and %s aren't adjacent", o.Seed, rv.ID, path[k-1], path[k])
				}
				if r.Hexes[b].Elevation >= r.Hexes[a].Elevation {
					t.Fatalf("seed %d river %d: %s (%.4f) -> %s (%.4f) runs uphill",
						o.Seed, rv.ID, path[k-1], r.Hexes[a].Elevation, path[k], r.Hexes[b].Elevation)
				}
				if k < len(path)-1 && r.Hexes[b].Biome.Water() {
					t.Fatalf("seed %d river %d: crosses water at %s", o.Seed, rv.ID, path[k])
				}
				if r.Hexes[a].River == 0 {
					t.Fatalf("seed %d river %d: hex %s has no flow", o.Seed, rv.ID, path[k-1])
				}
			}
			mouth := r.Hexes[r.Index(rv.Mouth)]
			switch rv.Into {
			case "sea", "lake":
				if string(mouth.Biome) != rv.Into {
					t.Fatalf("seed %d river %d: into %s but mouth %s is %s", o.Seed, rv.ID, rv.Into, rv.Mouth, mouth.Biome)
				}
			case "river":
				other, ok := byID[rv.Joins]
				if !ok || other.ID >= rv.ID {
					t.Fatalf("seed %d river %d: joins unknown or later river %d", o.Seed, rv.ID, rv.Joins)
				}
				found := false
				for _, id := range other.Hexes {
					found = found || id == rv.Mouth
				}
				if !found {
					t.Fatalf("seed %d river %d: mouth %s isn't on river %d", o.Seed, rv.ID, rv.Mouth, rv.Joins)
				}
			default:
				t.Fatalf("seed %d river %d: into %q", o.Seed, rv.ID, rv.Into)
			}
		}
	}
	if total < 50 {
		t.Fatalf("only %d rivers across the variety", total)
	}
}

func TestRoadsConnectSettlementsOnEachLandmass(t *testing.T) {
	for _, o := range variety() {
		r := mk(t, o)
		g := r.Grid()
		// Union road edges.
		parent := make([]int, len(r.Hexes))
		for i := range parent {
			parent[i] = i
		}
		var find func(int) int
		find = func(x int) int {
			for parent[x] != x {
				x = parent[x]
			}
			return x
		}
		for _, rd := range r.Roads {
			from, to := r.SettlementByID(rd.From), r.SettlementByID(rd.To)
			if from == nil || to == nil || rd.Hexes[0] != from.Hex || rd.Hexes[len(rd.Hexes)-1] != to.Hex {
				t.Fatalf("seed %d: road %d-%d doesn't run between its settlements", o.Seed, rd.From, rd.To)
			}
			for k := 1; k < len(rd.Hexes); k++ {
				a, b := r.Index(rd.Hexes[k-1]), r.Index(rd.Hexes[k])
				if g.Direction(a, b) < 0 || r.Hexes[b].Biome.Water() || !r.Hexes[b].Road {
					t.Fatalf("seed %d: road %d-%d bad step %s -> %s", o.Seed, rd.From, rd.To, rd.Hexes[k-1], rd.Hexes[k])
				}
				parent[find(a)] = find(b)
			}
		}
		lab := r.Landmass()
		for x := range r.Settlements {
			for y := x + 1; y < len(r.Settlements); y++ {
				a, b := r.Index(r.Settlements[x].Hex), r.Index(r.Settlements[y].Hex)
				if lab[a] == lab[b] && find(a) != find(b) {
					t.Fatalf("seed %d: %s and %s share a landmass but no road joins them", o.Seed, r.Settlements[x].Name, r.Settlements[y].Name)
				}
			}
		}
	}
}

func TestSettlementsAndPOIs(t *testing.T) {
	for _, o := range variety() {
		r := mk(t, o)
		names := map[string]bool{}
		cities := 0
		for _, s := range r.Settlements {
			h, err := r.Hex(s.Hex)
			if err != nil || h.Biome.Water() || h.Biome == Mountains || h.Settlement != s.ID {
				t.Fatalf("seed %d: settlement %s badly placed at %s", o.Seed, s.Name, s.Hex)
			}
			if names[s.Name] {
				t.Fatalf("seed %d: two places called %s", o.Seed, s.Name)
			}
			names[s.Name] = true
			if s.Tier == City {
				cities++
			}
		}
		if len(r.Settlements) > 0 && cities == 0 {
			t.Fatalf("seed %d: no city", o.Seed)
		}
		for _, p := range r.POIs {
			h, _ := r.Hex(p.Hex)
			if h.Biome.Water() || h.Settlement != 0 || h.POI != p.ID || p.Kind == "" {
				t.Fatalf("seed %d: POI %d at %s is wrong", o.Seed, p.ID, p.Hex)
			}
		}
	}
	r := mk(t, Options{Seed: 9, BlankPOIs: true})
	for _, p := range r.POIs {
		if p.Kind != "" {
			t.Fatalf("blank POI %d has kind %q", p.ID, p.Kind)
		}
	}
}

func TestCoastsAndSea(t *testing.T) {
	sea := func(r *Region) (n int) {
		for _, h := range r.Hexes {
			if h.Biome == Sea {
				n++
			}
		}
		return n
	}
	if n := sea(mk(t, Options{Seed: 3, Coast: "none"})); n != 0 {
		t.Errorf("no coast: %d sea hexes", n)
	}
	r := mk(t, Options{Seed: 3, Coast: "west"})
	if n := sea(r); n < len(r.Hexes)/5 || n > len(r.Hexes)*2/5 {
		t.Errorf("west coast: %d of %d hexes are sea", n, len(r.Hexes))
	}
	if r.Hexes[r.Grid().Index(0, r.Rows/2)].Biome != Sea {
		t.Error("west coast: the west edge isn't sea")
	}
	r = mk(t, Options{Seed: 3, Coast: "island"})
	if r.Hexes[0].Biome != Sea {
		t.Error("island: the corner isn't sea")
	}
	if mk(t, Options{Seed: 3}).Coast == "random" {
		t.Error("random coast wasn't resolved")
	}
}

func TestSchemaRoundTrip(t *testing.T) {
	r := mk(t, Options{Seed: 42, Cols: 14, Rows: 11})
	r.Hexes[3].Note = "a note | with a pipe"
	r.Settlements[0].Note = "the baron's seat"
	text := jsonOf(t, r)
	back, err := Read(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, back) {
		t.Fatal("region changed in a JSON round trip")
	}
	if jsonOf(t, back) != text {
		t.Fatal("JSON changed in a round trip")
	}
	if back.Schema != Schema || !strings.Contains(text, `"schema": 1`) {
		t.Fatal("schema version not written")
	}
}

func TestReadRejects(t *testing.T) {
	good := jsonOf(t, mk(t, Options{Seed: 1, Cols: 6, Rows: 5}))
	for name, text := range map[string]string{
		"not json":   "hello",
		"no schema":  `{"cols": 2}`,
		"newer":      strings.Replace(good, `"schema": 1`, `"schema": 99`, 1),
		"short":      strings.Replace(good, "\n \"cols\": 6", "\n \"cols\": 7", 1),
		"biome":      strings.Replace(good, `"biome": "sea"`, `"biome": "lava"`, 1),
		"settlement": strings.Replace(good, `"tier": "city",`+"\n   "+`"hex": "`, `"tier": "city",`+"\n   "+`"hex": "99`, 1),
	} {
		if _, err := Read(strings.NewReader(text)); err == nil {
			t.Errorf("%s: read without error", name)
		}
	}
}

func TestValidate(t *testing.T) {
	bad := []Options{
		{Cols: 1, Rows: 5}, {Cols: 100, Rows: 5}, {HexMiles: -1}, {Coast: "up"}, {Climate: "hot"},
		{Sea: 0.95}, {Wetter: 2}, {Rivers: -2}, {Settlements: 501},
	}
	for _, o := range bad {
		if err := o.Defaults().Validate(); err == nil {
			t.Errorf("%+v: no error", o)
		}
	}
	if _, err := Generate(Options{Coast: "up"}); err == nil {
		t.Error("generate accepted a bad coast")
	}
}

func TestCommandRegenerates(t *testing.T) {
	o := Options{Seed: 77, Cols: 10, Rows: 8, HexMiles: 12, Coast: "north", Sea: 0.4, Climate: "cold",
		Wetter: 0.25, Rivers: 3, Settlements: 4, POIs: -1, BlankPOIs: true}
	want := "hexcrawl gen --seed 77 --size 10x8 --hex-miles 12 --coast north --sea 0.4 --climate cold --wetter 0.25 --rivers 3 --settlements 4 --pois -1 --blank-pois"
	if got := o.Command(); got != want {
		t.Fatalf("command\n got %s\nwant %s", got, want)
	}
	if got := (Options{Seed: 1}).Command(); got != "hexcrawl gen --seed 1 --size 24x18" {
		t.Fatalf("default command %s", got)
	}
}

func TestTinyAndHugeMaps(t *testing.T) {
	for _, o := range []Options{{Seed: 1, Cols: 2, Rows: 2}, {Seed: 2, Cols: 3, Rows: 2, Coast: "none"}, {Seed: 3, Cols: 60, Rows: 45}} {
		r := mk(t, o)
		if len(r.Hexes) != o.Cols*o.Rows {
			t.Fatalf("%dx%d: %d hexes", o.Cols, o.Rows, len(r.Hexes))
		}
	}
}

func TestRoadCostUsesRoadBetween(t *testing.T) {
	r := mk(t, Options{Seed: 1, Cols: 3, Rows: 3, Coast: "none", Rivers: -1, Settlements: -1, POIs: -1})
	// Road bends 0101 -> 0201 -> 0102; 0101 and 0102 are adjacent but not joined.
	a, b, c := r.Index("0101"), r.Index("0201"), r.Index("0102")
	r.Hexes[a].Biome, r.Hexes[b].Biome, r.Hexes[c].Biome = Plains, Plains, Mountains
	r.Hexes[a].Road, r.Hexes[b].Road, r.Hexes[c].Road = true, true, true
	r.Roads = []Road{{From: 1, To: 2, Hexes: []string{"0101", "0201", "0102"}}}
	if got := r.roadCost(a, b); got != 0.35 {
		t.Errorf("connected road segment cost = %v, want 0.35", got)
	}
	if got := r.roadCost(a, c); got != Mountains.TravelCost() {
		t.Errorf("unconnected adjacent road hexes cost = %v, want %v", got, Mountains.TravelCost())
	}
}

func TestCheckRejectsBadRiverAndRoad(t *testing.T) {
	base := func() *Region {
		return mk(t, Options{Seed: 1, Cols: 3, Rows: 3, Coast: "none", Rivers: -1, Settlements: -1, POIs: -1})
	}
	r := base()
	r.Rivers = []River{{ID: 1, Hexes: nil, Mouth: "0101"}}
	if err := r.check(); err == nil {
		t.Error("expected error for empty river hexes")
	}
	r = base()
	r.Rivers = []River{{ID: 1, Hexes: []string{"0101"}, Mouth: "9999"}}
	if err := r.check(); err == nil {
		t.Error("expected error for invalid river mouth")
	}
	r = base()
	r.Roads = []Road{{From: 1, To: 2, Hexes: nil}}
	if err := r.check(); err == nil {
		t.Error("expected error for empty road hexes")
	}
}

func ExampleOptions_Command() {
	fmt.Println(Options{Seed: 12, Coast: "island"}.Command())
	// Output: hexcrawl gen --seed 12 --size 24x18 --coast island
}
