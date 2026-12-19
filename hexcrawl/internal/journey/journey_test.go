package journey

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

// flat makes a 10x8 region of plains with no rivers, roads or towns, then
// lets the test change hexes, and saves it in a temp dir.
func flat(t *testing.T, edit func(r *region.Region)) (string, *region.Region) {
	t.Helper()
	r, err := region.Generate(region.Options{Seed: 1, Cols: 10, Rows: 8, Coast: "none", Rivers: -1, Settlements: -1, POIs: -1})
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Hexes {
		h := &r.Hexes[i]
		h.Biome, h.River, h.Road, h.Settlement, h.POI, h.Temperature = region.Plains, 0, false, 0, 0, 0.5
	}
	r.Roads, r.Rivers, r.Settlements = nil, nil, nil
	if edit != nil {
		edit(r)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "region.json")
	if err := r.Save(path); err != nil {
		t.Fatal(err)
	}
	return path, r
}

func start(t *testing.T, regionPath string, mod func(*StartOptions)) *State {
	t.Helper()
	dir := filepath.Dir(regionPath)
	o := StartOptions{RegionPath: regionPath, StatePath: filepath.Join(dir, "journey.json"), LogPath: filepath.Join(dir, "log.md"),
		At: "0104", PCs: []string{"Mira", "Thorin"}, Rations: 5, Water: 2, Seed: 3, Pace: "normal",
		Config: DefaultConfig(), Started: "2026-01-01 19:00"}
	o.Config.Encounters.Chances = map[string]int{}
	o.Config.Encounters.Default = 0
	// Fair weather every day unless the test says otherwise.
	o.Weather = make([]Weather, 60)
	for k := range o.Weather {
		o.Weather[k] = Weather{Headline: "Fair", Temp: "mild", Pace: 1, Source: "campaign-weather"}
	}
	if mod != nil {
		mod(&o)
	}
	s, err := Start(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func east(s *State, n int) []int {
	var out []int
	at := s.at()
	for range n {
		at = s.r.Grid().Neighbour(at, 2) // se
		out = append(out, at)
	}
	return out
}

func TestStepMinutes(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		r.Hexes[r.Index("0204")].Biome = region.Forest
		r.Hexes[r.Index("0203")].Biome = region.Mountains
		r.Hexes[r.Index("0103")].River = 1
		r.Hexes[r.Index("0105")].Biome = region.Lake
		r.Hexes[r.Index("0204")].Road, r.Hexes[r.Index("0104")].Road = true, true
		r.Roads = []region.Road{{Hexes: []string{"0104", "0204"}}}
	})
	s := start(t, path, nil)
	fair, slowed, half := Weather{Pace: 1}, Weather{Pace: 0.75}, Weather{Pace: 0.5}
	from := s.r.Index("0104")
	cases := []struct {
		to, pace string
		w        Weather
		want     float64
	}{
		{"0204", "normal", fair, 120},          // forest, but by road: 6 mi / 3 mph
		{"0203", "normal", fair, 360},          // mountains: 2 h x 3
		{"0103", "normal", fair, 180},          // plains plus an hour's ford
		{"0103", "fast", fair, 150},            // 1.5 h + 1 h ford
		{"0103", "slow", fair, 240},            // 3 h + 1 h
		{"0003", "normal", fair, 0},            // off the map: not used
		{"0203", "normal", slowed, 480},        // 360 / 0.75
		{"0203", "fast", half, 360 * 0.75 * 2}, // (6/4 x 3) / 0.5
	}
	for _, c := range cases {
		to := s.r.Index(c.to)
		if to < 0 {
			continue
		}
		got, err := s.StepMinutes(from, to, c.pace, c.w)
		if err != nil || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s at %s: %v min, %v; want %v", c.to, c.pace, got, err, c.want)
		}
	}
	if _, err := s.StepMinutes(from, s.r.Index("0105"), "normal", fair); err == nil {
		t.Error("walked into a lake")
	}
	if _, err := s.StepMinutes(from, s.r.Index("0103"), "normal", Weather{Headline: "Blizzard", Pace: 0}); err == nil {
		t.Error("travelled in a blizzard")
	}
}

func TestDaysOfTravel(t *testing.T) {
	path, _ := flat(t, nil)
	s := start(t, path, nil)
	// Plains at normal pace: 2 h a hex, 4 hexes a day from 08:00 to 16:00.
	if err := s.Move(east(s, 6), "normal"); err != nil {
		t.Fatal(err)
	}
	if s.Day() != 2 || s.Clock() != "12:00" {
		t.Fatalf("after 6 hexes: day %d %s, want day 2 12:00", s.Day(), s.Clock())
	}
	if s.Miles != 36 || s.DayMiles != 12 || s.DayHexes != 2 || len(s.Trail) != 7 || s.Travelled != 240 {
		t.Fatalf("miles %v today %v hexes %d trail %d travelled %d", s.Miles, s.DayMiles, s.DayHexes, len(s.Trail), s.Travelled)
	}
	// Fast: 1.5 h a hex. 4 h used, 4 left: 2 hexes (3 h), then 1 h into the
	// third, camp, and finish it next morning (0.5 h).
	if err := s.Move(east(s, 3)[:3], "fast"); err != nil {
		t.Fatal(err)
	}
	if s.Day() != 3 || s.Clock() != "08:30" || s.Travelled != 30 {
		t.Fatalf("fast: day %d %s travelled %d, want day 3 08:30 30", s.Day(), s.Clock(), s.Travelled)
	}
	log := strings.Join(s.Pending(), "\n")
	for _, want := range []string{"Day's travel done 67% of the way into", "Made camp in", "## Day 3", "Pace now fast"} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %q", want)
		}
	}
}

func TestPartWayAndShelterWeather(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		r.Hexes[r.Index("0205")].Biome = region.Mountains // se of 0104
	})
	s := start(t, path, func(o *StartOptions) {
		o.Weather[1] = Weather{Headline: "Blizzard", Temp: "bitter", Pace: 0, Source: "campaign-weather"}
	})
	// 6 h of mountain: start at 14:00 with 2 h of the day left.
	s.Travelled = 360
	err := s.Move([]int{s.r.Index("0205")}, "normal")
	if err == nil || !strings.Contains(err.Error(), "Blizzard") {
		t.Fatalf("blizzard day: %v", err)
	}
	if s.Hex != "0104" || s.Toward != "0205" || math.Abs(s.Progress-1.0/3) > 1e-9 || s.Day() != 2 {
		t.Fatalf("hex %s toward %s progress %.3f day %d", s.Hex, s.Toward, s.Progress, s.Day())
	}
	s.Camp() // sit out the blizzard
	if err := s.Move([]int{s.r.Index("0205")}, "normal"); err != nil {
		t.Fatal(err)
	}
	if s.Hex != "0205" || s.Day() != 3 || s.Clock() != "12:00" {
		t.Fatalf("after the blizzard: %s day %d %s, want 0205 day 3 12:00", s.Hex, s.Day(), s.Clock())
	}
}

func TestRationsAndWater(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		r.Hexes[r.Index("0304")].River = 1
	})
	s := start(t, path, func(o *StartOptions) { o.Rations, o.Water = 2, 2 })
	for range 3 {
		s.Camp()
	}
	m := s.PCs[0]
	if m.Rations != 0 || m.Hungry != 1 || m.Water != 0 || m.Thirsty != 1 {
		t.Fatalf("after 3 nights: %+v", m)
	}
	// Walk to the river: skins refill there, and the party drinks from it.
	if err := s.Move([]int{s.r.Index("0204"), s.r.Index("0304")}, "normal"); err != nil {
		t.Fatal(err)
	}
	if s.PCs[1].Water != 2 {
		t.Fatalf("water at the river: %d", s.PCs[1].Water)
	}
	s.Camp()
	if p := s.PCs[1]; p.Water != 2 || p.Thirsty != 0 || p.Hungry != 2 {
		t.Fatalf("night at the river: %+v", p)
	}
	if err := s.Supply(3, 0, []string{"thorin"}); err != nil {
		t.Fatal(err)
	}
	if s.PCs[1].Rations != 3 || s.PCs[0].Rations != 0 {
		t.Fatalf("supply: %+v", s.PCs)
	}
	if err := s.Supply(-5, 0, []string{"Thorin"}); err == nil {
		t.Fatal("took away more rations than Thorin has")
	}
	if err := s.Supply(1, 0, []string{"Nobody"}); err == nil {
		t.Fatal("supplied an unknown PC")
	}
	// A hot day costs two days' water.
	path2, _ := flat(t, nil)
	h := start(t, path2, func(o *StartOptions) {
		o.Water = 5
		o.Weather[0] = Weather{Headline: "Fair", Temp: "scorching", Pace: 1, Source: "campaign-weather"}
	})
	h.Camp()
	if h.PCs[0].Water != 3 {
		t.Fatalf("hot day water: %d, want 3", h.PCs[0].Water)
	}
}

func TestEncounterChecks(t *testing.T) {
	path, _ := flat(t, nil)
	never := start(t, path, nil)
	never.Rest(24)
	if never.Encounters != 0 || never.DayChecks != 3 { // 08:00 -> 08:00: checks at 12, 16, 20 (day 1), 0, 4, 8 (day 2)
		t.Fatalf("chance 0: %d encounters, %d checks today", never.Encounters, never.DayChecks)
	}
	always := start(t, path, func(o *StartOptions) { o.Config.Encounters.Default = 6 })
	always.Rest(24)
	if always.Encounters != 6 {
		t.Fatalf("chance 6 on a d6: %d encounters in 24 h, want 6", always.Encounters)
	}
	// Biome chances apply to the hex.
	e := Encounters{Every: 4, Die: 6, Default: 1, Chances: map[string]int{"forest": 3, "settlement": 0}}
	if e.Chance(region.Hex{Biome: region.Forest}) != 3 || e.Chance(region.Hex{Biome: region.Plains}) != 1 ||
		e.Chance(region.Hex{Biome: region.Forest, Settlement: 2}) != 0 {
		t.Fatal("chance lookup")
	}
	// Some, not all, at 3 in 6 over a long rest, and the same every time.
	count := func() int {
		s := start(t, path, func(o *StartOptions) { o.Config.Encounters.Default = 3 })
		s.Rest(24 * 20)
		return s.Encounters
	}
	n := count()
	if n < 40 || n > 80 || count() != n {
		t.Fatalf("3 in 6 over 120 checks: %d encounters", n)
	}
}

func TestDeterministicAndAppendOnlyLog(t *testing.T) {
	run := func() (string, string) {
		path, _ := flat(t, nil)
		s := start(t, path, func(o *StartOptions) { o.Weather = nil; o.Config.Encounters.Default = 2 })
		state := filepath.Join(filepath.Dir(path), "journey.json")
		s.Move(east(s, 5), "normal")
		s.Note("Found a lost ring")
		if err := s.Save(state); err != nil {
			t.Fatal(err)
		}
		s2, err := Load(state)
		if err != nil {
			t.Fatal(err)
		}
		s2.Rest(10)
		if err := s2.Save(state); err != nil {
			t.Fatal(err)
		}
		st, _ := os.ReadFile(state)
		lg, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "log.md"))
		return string(st), string(lg)
	}
	st1, log1 := run()
	st2, log2 := run()
	if st1 != st2 || log1 != log2 {
		t.Fatal("same journey, different results")
	}
	for _, want := range []string{"# Journey — ", "## Day 1 — ", "📝 Found a lost ring", "Rested 10 hours", "- `08:00` **[D1 · Morning · 0104]** Set out"} {
		if !strings.Contains(log1, want) {
			t.Errorf("log has no %q", want)
		}
	}
	if strings.Index(log1, "Found a lost ring") > strings.Index(log1, "Rested 10 hours") {
		t.Error("log out of order")
	}
}

func TestLogAppendsToExistingFile(t *testing.T) {
	path, _ := flat(t, nil)
	dir := filepath.Dir(path)
	os.WriteFile(filepath.Join(dir, "log.md"), []byte("earlier notes\n"), 0o644)
	s := start(t, path, nil)
	if err := s.Save(filepath.Join(dir, "journey.json")); err != nil {
		t.Fatal(err)
	}
	lg, _ := os.ReadFile(filepath.Join(dir, "log.md"))
	if !strings.HasPrefix(string(lg), "earlier notes\n\n# Journey") {
		t.Fatalf("log start: %q", string(lg)[:40])
	}
}

func TestRouteAvoidsWaterAndPrefersRoads(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		for _, id := range []string{"0503", "0504", "0505", "0506"} {
			r.Hexes[r.Index(id)].Biome = region.Lake
		}
	})
	s := start(t, path, nil)
	p, err := s.Route("0904")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range p {
		if s.r.Hexes[i].Biome.Water() {
			t.Fatalf("route crosses %s", s.r.Hexes[i].ID)
		}
	}
	if s.r.Hexes[p[len(p)-1]].ID != "0904" {
		t.Fatal("route doesn't end at the destination")
	}
	if _, err := s.Route("0504"); err == nil {
		t.Fatal("routed into a lake")
	}
	if _, err := s.Route("Atlantis"); err == nil {
		t.Fatal("routed to nowhere")
	}
}

func TestStepParsing(t *testing.T) {
	path, _ := flat(t, nil)
	s := start(t, path, nil)
	from := s.r.Index("0104")
	if j, err := s.Step(from, "SE"); err != nil || s.r.Hexes[j].ID != "0204" {
		t.Fatalf("se: %v %v", j, err)
	}
	if j, err := s.Step(from, "0103"); err != nil || s.r.Hexes[j].ID != "0103" {
		t.Fatalf("0103: %v %v", j, err)
	}
	for _, bad := range []string{"nw", "0909", "up"} {
		if _, err := s.Step(from, bad); err == nil {
			t.Errorf("step %q: no error", bad)
		}
	}
}

func TestStartRejects(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) { r.Hexes[r.Index("0505")].Biome = region.Lake })
	for name, mod := range map[string]func(*StartOptions){
		"no pcs":    func(o *StartOptions) { o.PCs = nil },
		"dup pcs":   func(o *StartOptions) { o.PCs = []string{"A", "a"} },
		"pace":      func(o *StartOptions) { o.Pace = "sprint" },
		"lake":      func(o *StartOptions) { o.At = "0505" },
		"nowhere":   func(o *StartOptions) { o.At = "Nowhere" },
		"die":       func(o *StartOptions) { o.Config.Encounters.Die = 1 },
		"chance":    func(o *StartOptions) { o.Config.Encounters.Chances = map[string]int{"forest": 9} },
		"rations":   func(o *StartOptions) { o.Rations = -1 },
		"mph":       func(o *StartOptions) { o.Config.MPH = 0 },
		"no region": func(o *StartOptions) { o.RegionPath = filepath.Join(t.TempDir(), "none.json") },
	} {
		dir := filepath.Dir(path)
		o := StartOptions{RegionPath: path, StatePath: filepath.Join(dir, "j.json"), LogPath: filepath.Join(dir, "l.md"),
			At: "0104", PCs: []string{"Mira"}, Pace: "normal", Config: DefaultConfig()}
		mod(&o)
		if _, err := Start(o); err == nil {
			t.Errorf("%s: started", name)
		}
	}
}

func TestRolledWeather(t *testing.T) {
	seen := map[string]bool{}
	for d := 1; d <= 200; d++ {
		w := Roll(5, d, 0.5)
		if !reflect.DeepEqual(w, Roll(5, d, 0.5)) {
			t.Fatal("rolled weather isn't repeatable")
		}
		seen[w.Headline] = true
		if w.Source != "rolled" || w.Pace < 0 || w.Pace > 1 {
			t.Fatalf("day %d: %+v", d, w)
		}
	}
	if len(seen) < 5 {
		t.Fatalf("only %d kinds of weather in 200 days", len(seen))
	}
	if Roll(5, 1, 0.1).Temp != "cold" || Roll(5, 1, 0.9).Temp == "mild" {
		t.Fatal("temperature bands")
	}
	// A short campaign-weather log hands over to rolled weather.
	path, _ := flat(t, nil)
	s := start(t, path, func(o *StartOptions) { o.Weather = o.Weather[:1] })
	s.Camp()
	if s.Today.Source != "rolled" || !strings.Contains(strings.Join(s.Pending(), "\n"), "ran out after day 1") {
		t.Fatal("no hand-over from the weather log")
	}
}

func TestMidHexCampAndMidnightReset(t *testing.T) {
	// Settlement at 0104 (free water, 0 encounters); Desert at 0204 (2x water, high encounters).
	path, _ := flat(t, func(r *region.Region) {
		r.Settlements = []region.Settlement{{ID: 1, Name: "Oasis", Tier: region.Town, Hex: "0104"}}
		r.Hexes[r.Index("0104")].Settlement = 1
		r.Hexes[r.Index("0204")].Biome = region.Desert
	})
	s := start(t, path, func(o *StartOptions) {
		o.Rations, o.Water = 2, 2
		o.Config.TravelHours = 2 // 0204 desert takes 3h, so camping mid-hex at 67%
		o.Config.Encounters.Chances = map[string]int{"settlement": 0, "desert": 6}
	})
	if err := s.Move([]int{s.r.Index("0204")}, "normal"); err != nil {
		t.Fatal(err)
	}
	// Overnight camp mid-hex in desert should consume 2 water (not drink from Oasis) and roll desert encounters.
	if s.PCs[0].Water != 0 {
		t.Errorf("water after mid-hex desert camp = %d, want 0", s.PCs[0].Water)
	}
	if s.Encounters == 0 {
		t.Error("expected desert encounter while camped mid-hex in desert")
	}
	// Short rests crossing midnight must reset Travelled so next day has full travel budget.
	s2 := start(t, path, func(o *StartOptions) { o.Rations, o.Water = 0, 0 })
	if err := s2.Move([]int{s2.r.Index("0204")}, "normal"); err != nil {
		t.Fatal(err)
	}
	if err := s2.Rest(6); err != nil { // 11:00 -> 17:00
		t.Fatal(err)
	}
	if err := s2.Rest(6); err != nil { // 17:00 -> 23:00
		t.Fatal(err)
	}
	if err := s2.Rest(4); err != nil { // 23:00 -> 03:00 (crosses midnight)
		t.Fatal(err)
	}
	if s2.Travelled != 0 {
		t.Errorf("Travelled after crossing midnight = %d, want 0", s2.Travelled)
	}
	log := strings.Join(s2.Pending(), "\n")
	if strings.Contains(log, "Ate a ration") {
		t.Errorf("starving party log should not say Ate a ration:\n%s", log)
	}
}

func TestFailedMoveLeavesStateUnchangedAndLoadValidates(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		r.Hexes[r.Index("0105")].Biome = region.Lake
	})
	s := start(t, path, nil)
	s.Toward, s.Progress = "0204", 0.5
	s.pending = nil
	if err := s.Move([]int{s.r.Index("0105")}, "fast"); err == nil {
		t.Fatal("expected error walking into lake")
	}
	if s.Pace != "normal" || s.Toward != "0204" || s.Progress != 0.5 || len(s.Pending()) != 0 {
		t.Fatalf("failed move mutated state: pace=%s toward=%s progress=%v pending=%v", s.Pace, s.Toward, s.Progress, s.Pending())
	}
	dir := t.TempDir()
	jpath := filepath.Join(dir, "j.json")
	for name, mutate := range map[string]func(*State){
		"bad toward":     func(st *State) { st.Toward = "9999" },
		"zero travel":    func(st *State) { st.Config.TravelHours = 0 },
		"negative mins":  func(st *State) { st.Minutes = -10 },
	} {
		st := start(t, path, nil)
		mutate(st)
		if err := st.Save(jpath); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(jpath); err == nil {
			t.Errorf("%s: Load should fail", name)
		}
	}
}

func TestSupplyDedupAndPerPCWaterMax(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		r.Hexes[r.Index("0204")].River = 1
	})
	s := start(t, path, func(o *StartOptions) { o.Rations, o.Water = 3, 2 })
	// Duplicate PC names must not double-apply or bypass non-negative check.
	if err := s.Supply(-2, 0, []string{"Mira", "mira"}); err != nil {
		t.Fatal(err)
	}
	if s.PCs[0].Rations != 1 {
		t.Fatalf("Mira rations = %d, want 1", s.PCs[0].Rations)
	}
	// Giving Mira extra water only raises Mira's capacity, not Thorin's.
	if err := s.Supply(0, 4, []string{"Mira"}); err != nil {
		t.Fatal(err)
	}
	s.PCs[1].Water = 0
	if err := s.Move([]int{s.r.Index("0204")}, "normal"); err != nil {
		t.Fatal(err)
	}
	if s.PCs[0].Water != 6 || s.PCs[1].Water != 2 {
		t.Fatalf("after river refill: Mira=%d Thorin=%d, want 6 and 2", s.PCs[0].Water, s.PCs[1].Water)
	}
}

func TestSeparateRiverFordRoutePaceAndShelterStatus(t *testing.T) {
	path, _ := flat(t, func(r *region.Region) {
		// River 1 runs 0104 -> 0103; River 2 runs 0204 -> 0203 (separate rivers).
		r.Hexes[r.Index("0104")].River = 1
		r.Hexes[r.Index("0103")].River = 1
		r.Hexes[r.Index("0204")].River = 1
		r.Hexes[r.Index("0203")].River = 1
		r.Rivers = []region.River{
			{ID: 1, Hexes: []string{"0104", "0103"}, Mouth: "0102", Into: "sea"},
			{ID: 2, Hexes: []string{"0204", "0203"}, Mouth: "0202", Into: "sea"},
		}
	})
	s := start(t, path, nil)
	// Walking along River 1 (0104 -> 0103): no extra ford hour.
	along, err := s.StepMinutes(s.r.Index("0104"), s.r.Index("0103"), "normal", Weather{Pace: 1})
	if err != nil || along != 120 {
		t.Fatalf("along same river = %v, %v (want 120)", along, err)
	}
	// Stepping sideways from River 1 into separate River 2 (0104 -> 0204): +1h ford = 180m.
	across, err := s.StepMinutes(s.r.Index("0104"), s.r.Index("0204"), "normal", Weather{Pace: 1})
	if err != nil || across != 180 {
		t.Fatalf("across different river = %v, %v (want 180)", across, err)
	}
	// Shelter weather status says no safe travel.
	s.Today = Weather{Headline: "Blizzard", Temp: "freezing", Pace: 0, Source: "rolled"}
	if st := s.Status(); !strings.Contains(st, "no safe travel (shelter weather)") {
		t.Errorf("shelter status:\n%s", st)
	}
	// Unknown biome in Encounters.Chances is rejected.
	dir := filepath.Dir(path)
	o := StartOptions{RegionPath: path, StatePath: filepath.Join(dir, "bad.json"), LogPath: filepath.Join(dir, "bad.md"),
		At: "0104", PCs: []string{"Mira"}, Pace: "normal", Config: DefaultConfig()}
	o.Config.Encounters.Chances["mountain"] = 3
	if _, err := Start(o); err == nil {
		t.Error("expected error for unknown biome 'mountain'")
	}
}
