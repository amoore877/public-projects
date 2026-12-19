// Package journey tracks a party travelling across a hexcrawl region: its
// hex, the day and watch, travel time by pace, terrain and weather,
// rations and water for each character, encounter checks, and an
// append-only Markdown log.
package journey

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/amoore877/public-projects/hexcrawl/internal/hexgrid"
	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

// Schema is the journey state file's schema version.
const Schema = 1

// Paces and their speed relative to normal (5e-style: 18, 24 and 30 miles
// in an 8-hour day).
var Paces = map[string]float64{"slow": 2.0 / 3, "normal": 1, "fast": 4.0 / 3}

// PC is a player character's supplies. Rations and water are in days.
type PC struct {
	Name     string `json:"name"`
	Rations  int    `json:"rations"`
	Water    int    `json:"water"`
	WaterMax int    `json:"water_max,omitempty"` // per-PC waterskin capacity (falls back to State.WaterMax)
	Hungry   int    `json:"days_hungry,omitempty"` // days in a row without a ration
	Thirsty  int    `json:"days_thirsty,omitempty"`
}

// Encounters configures encounter checks: every Every hours roll a d Die;
// an encounter happens on a roll at or under the chance for the party's
// biome (Chances, else Default). "settlement" is the chance in a hex with
// a settlement.
type Encounters struct {
	Every   int            `json:"every_hours"`
	Die     int            `json:"die"`
	Default int            `json:"default"`
	Chances map[string]int `json:"chances,omitempty"`
}

// Chance is the encounter chance (out of Die) in hex h.
func (e Encounters) Chance(h region.Hex) int {
	if h.Settlement > 0 {
		if c, ok := e.Chances["settlement"]; ok {
			return c
		}
	}
	if c, ok := e.Chances[string(h.Biome)]; ok {
		return c
	}
	return e.Default
}

// DefaultEncounters: a d6 every 4 hours (each watch), 1 in 6, 2 in 6 in
// wilder country, none in settlements.
func DefaultEncounters() Encounters {
	return Encounters{Every: 4, Die: 6, Default: 1, Chances: map[string]int{
		"forest": 2, "jungle": 2, "swamp": 2, "mountains": 2, "settlement": 0}}
}

// Config is fixed when the journey starts.
type Config struct {
	MPH         float64    `json:"mph"`          // normal pace on open ground
	TravelHours int        `json:"travel_hours"` // hours of travel a day before camping
	StartHour   int        `json:"start_hour"`   // when the party sets out each day
	Encounters  Encounters `json:"encounters"`
}

// DefaultConfig is 3 mph for 8 hours from 08:00, with DefaultEncounters.
func DefaultConfig() Config {
	return Config{MPH: 3, TravelHours: 8, StartHour: 8, Encounters: DefaultEncounters()}
}

// State is a journey in progress, as saved.
type State struct {
	Schema      int       `json:"schema"`
	Region      string    `json:"region"` // path, relative to the state file
	Seed        uint64    `json:"seed"`
	Config      Config    `json:"config"`
	Minutes     int       `json:"minutes"` // since 00:00 on day 1
	Travelled   int       `json:"travelled_today"`
	Hex         string    `json:"hex"`
	Toward      string    `json:"toward,omitempty"` // part-way into this hex
	Progress    float64   `json:"progress,omitempty"`
	Pace        string    `json:"pace"`
	PCs         []PC      `json:"pcs"`
	WaterMax    int       `json:"water_max"`
	Weather     []Weather `json:"weather_log,omitempty"` // from campaign-weather, day 1 first
	WeatherFile string    `json:"weather_file,omitempty"`
	Today       Weather   `json:"today"`
	Trail       []string  `json:"trail"`
	Miles       float64   `json:"miles"`
	DayMiles    float64   `json:"miles_today"`
	DayHexes    int       `json:"hexes_today"`
	DayChecks   int       `json:"checks_today"`
	DayEnc      int       `json:"encounters_today"`
	Encounters  int       `json:"encounters"`
	Log         string    `json:"log"` // path, relative to the state file

	r       *region.Region
	dir     string
	pending []string
}

// Day is the current day, from 1.
func (s *State) Day() int { return s.Minutes/1440 + 1 }

// Clock is the time of day, "08:00".
func (s *State) Clock() string { return clock(s.Minutes) }

func clock(m int) string { return fmt.Sprintf("%02d:%02d", m%1440/60, m%60) }

// Watch names the four-hour watch at minute m.
func Watch(m int) string {
	return [...]string{"Small hours", "Dawn", "Morning", "Afternoon", "Evening", "Night"}[m%1440/240]
}

// Map is the region the journey crosses.
func (s *State) Map() *region.Region { return s.r }

// RegionPath is the resolved path to the journey's region file.
func (s *State) RegionPath() string { return s.path(s.Region) }

// StartOptions start a journey.
type StartOptions struct {
	RegionPath  string // as given; stored relative to the state file
	StatePath   string
	LogPath     string
	At          string // hex number or settlement name
	PCs         []string
	Rations     int
	Water       int
	Seed        uint64
	Pace        string
	Config      Config
	Weather     []Weather // parsed campaign-weather log, or nil to roll
	WeatherFile string
	Started     string // wall-clock time for the log header
}

// Start begins a journey: places the party, rolls the first day's weather
// and writes the log header. Call Save to write it.
func Start(o StartOptions) (*State, error) {
	r, err := region.Load(o.RegionPath)
	if err != nil {
		return nil, err
	}
	if len(o.PCs) == 0 {
		return nil, errors.New("name at least one PC (--pcs \"Mira,Thorin\")")
	}
	seen := map[string]bool{}
	for _, n := range o.PCs {
		if n == "" || seen[strings.ToLower(n)] {
			return nil, fmt.Errorf("PC names must be non-empty and different (%q)", n)
		}
		seen[strings.ToLower(n)] = true
	}
	if o.Rations < 0 || o.Water < 0 {
		return nil, errors.New("rations and water can't be negative")
	}
	if _, ok := Paces[o.Pace]; !ok {
		return nil, fmt.Errorf("pace %q: want slow, normal or fast", o.Pace)
	}
	c := o.Config
	if c.MPH <= 0 || c.TravelHours < 1 || c.TravelHours > 24 || c.StartHour < 0 || c.StartHour > 23 {
		return nil, errors.New("mph must be over 0, travel hours 1-24, start hour 0-23")
	}
	e := c.Encounters
	if e.Every < 1 || e.Die < 2 || e.Default < 0 || e.Default > e.Die {
		return nil, errors.New("encounters: every must be at least 1 hour, the die at least d2, the chance 0 to the die")
	}
	for k, v := range e.Chances {
		if k != "settlement" && !slices.Contains(region.Biomes, region.Biome(k)) {
			return nil, fmt.Errorf("encounter chance %s=%d: unknown biome %q", k, v, k)
		}
		if v < 0 || v > e.Die {
			return nil, fmt.Errorf("encounter chance %s=%d: want 0 to %d", k, v, e.Die)
		}
	}
	at, err := findHex(r, o.At)
	if err != nil {
		return nil, err
	}
	if r.Hexes[at].Biome.Water() {
		return nil, fmt.Errorf("%s is %s; start the party on land", r.Hexes[at].ID, r.Hexes[at].Biome)
	}
	dir := filepath.Dir(o.StatePath)
	s := &State{Schema: Schema, Region: relTo(dir, o.RegionPath), Seed: o.Seed, Config: c,
		Minutes: c.StartHour * 60, Hex: r.Hexes[at].ID, Pace: o.Pace, WaterMax: o.Water,
		Weather: o.Weather, WeatherFile: o.WeatherFile, Trail: []string{r.Hexes[at].ID},
		Log: relTo(dir, o.LogPath), r: r, dir: dir}
	for _, n := range o.PCs {
		s.PCs = append(s.PCs, PC{Name: n, Rations: o.Rations, Water: o.Water, WaterMax: o.Water})
	}
	s.Today = s.weatherFor(1)
	place := s.place(at)
	s.pending = append(s.pending, fmt.Sprintf("# Journey — %s\n", r.Name))
	s.pending = append(s.pending, fmt.Sprintf("- Started %s from %s with %s · %s pace · %s-mile hexes",
		o.Started, place, strings.Join(o.PCs, ", "), o.Pace, trim(r.HexMiles)))
	s.pending = append(s.pending, "- "+s.encounterText())
	if o.WeatherFile != "" {
		s.pending = append(s.pending, fmt.Sprintf("- Weather from campaign-weather log %s (%d days)", filepath.Base(o.WeatherFile), len(o.Weather)))
	} else {
		s.pending = append(s.pending, "- Weather rolled each day")
	}
	s.pending = append(s.pending, fmt.Sprintf("- Region: `%s`", r.Options.Command()))
	s.dayHeading()
	s.logf("Set out from %s · %s", place, s.supplies())
	return s, nil
}

func relTo(dir, path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		if d, err := filepath.Abs(dir); err == nil {
			if rel, err := filepath.Rel(d, abs); err == nil {
				return rel
			}
		}
	}
	return path
}

func (s *State) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(s.dir, p)
}

// findHex reads a hex number or a settlement name.
func findHex(r *region.Region, at string) (int, error) {
	if at == "" {
		return 0, errors.New("say where the party starts: a hex number or a settlement name (--at)")
	}
	if i, err := r.Grid().Parse(at); err == nil {
		return i, nil
	}
	for _, s := range r.Settlements {
		if strings.EqualFold(s.Name, at) {
			return r.Index(s.Hex), nil
		}
	}
	return 0, fmt.Errorf("%q is neither a hex number on the map nor a settlement", at)
}

func trim(x float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", x), ".0") }

func (s *State) encounterText() string {
	e := s.Config.Encounters
	var special []string
	keys := make([]string, 0, len(e.Chances))
	for k := range e.Chances {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if e.Chances[k] != e.Default {
			special = append(special, fmt.Sprintf("%s %d", k, e.Chances[k]))
		}
	}
	t := fmt.Sprintf("Encounter checks: d%d every %d h, encounter on %d or less", e.Die, e.Every, e.Default)
	if len(special) > 0 {
		t += " (" + strings.Join(special, ", ") + ")"
	}
	return t
}

// Load reads a journey and its region.
func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%s: not a hexcrawl journey: %v", path, err)
	}
	if s.Schema == 0 || s.Schema > Schema {
		return nil, fmt.Errorf("%s: journey schema %d; this hexcrawl reads %d", path, s.Schema, Schema)
	}
	s.dir = filepath.Dir(path)
	r, err := region.Load(s.path(s.Region))
	if err != nil {
		return nil, err
	}
	s.r = r
	if _, err := r.Hex(s.Hex); err != nil {
		return nil, fmt.Errorf("%s: party hex: %v", path, err)
	}
	if s.Toward != "" {
		if _, err := r.Hex(s.Toward); err != nil {
			return nil, fmt.Errorf("%s: toward hex: %v", path, err)
		}
	}
	if _, ok := Paces[s.Pace]; !ok {
		return nil, fmt.Errorf("%s: pace %q", path, s.Pace)
	}
	if len(s.PCs) == 0 || s.Minutes < 0 || s.Config.Encounters.Every < 1 || s.Config.Encounters.Die < 2 ||
		s.Config.MPH <= 0 || s.Config.TravelHours < 1 || s.Config.TravelHours > 24 ||
		s.Config.StartHour < 0 || s.Config.StartHour > 23 {
		return nil, fmt.Errorf("%s: incomplete journey", path)
	}
	return &s, nil
}

// Save appends pending log lines to the log, then writes the state.
func (s *State) Save(path string) error {
	if len(s.pending) > 0 {
		f, err := os.OpenFile(s.path(s.Log), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if st, err := f.Stat(); err == nil && st.Size() > 0 && strings.HasPrefix(s.pending[0], "# ") {
			s.pending[0] = "\n" + s.pending[0]
		}
		_, err = io.WriteString(f, strings.Join(s.pending, "\n")+"\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("log: %v", err)
		}
		s.pending = nil
	}
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Pending is the log text not yet written.
func (s *State) Pending() []string { return s.pending }

func (s *State) at() int { return s.r.Index(s.Hex) }

// loc is the hex the party occupies for camp, encounters, water and weather:
// Toward when part-way into a hex, else Hex.
func (s *State) loc() int {
	if s.Toward != "" {
		return s.r.Index(s.Toward)
	}
	return s.at()
}

// logf adds a stamped log line: time, day, watch and hex.
func (s *State) logf(format string, a ...any) string {
	line := fmt.Sprintf(format, a...)
	s.pending = append(s.pending, fmt.Sprintf("- `%s` **[D%d · %s · %s]** %s", s.Clock(), s.Day(), Watch(s.Minutes), s.Hex, line))
	return line
}

func (s *State) dayHeading() {
	w := s.Today
	date := ""
	if w.Date != "" {
		date = " (" + w.Date + ")"
	}
	s.pending = append(s.pending, fmt.Sprintf("\n## Day %d%s — %s · %s\n", s.Day(), date, w.Title(), PaceText(w.Pace)))
	if w.Flavour != "" {
		s.pending = append(s.pending, "> "+w.Flavour)
		for _, e := range w.Effects {
			s.pending = append(s.pending, "> - "+e)
		}
		s.pending = append(s.pending, "")
	}
}

// place describes hex i: "Ashford (0312)" or "0412 (forest)".
func (s *State) place(i int) string {
	h := s.r.Hexes[i]
	if sm := s.r.SettlementByID(h.Settlement); sm != nil {
		return fmt.Sprintf("%s (%s)", sm.Name, h.ID)
	}
	return fmt.Sprintf("%s (%s)", h.ID, h.Biome)
}

func (s *State) supplies() string {
	var parts []string
	for _, p := range s.PCs {
		parts = append(parts, fmt.Sprintf("%s %d/%d", p.Name, p.Rations, p.Water))
	}
	return "rations/water: " + strings.Join(parts, ", ")
}

// weatherFor is day d's weather: from the campaign-weather log while it
// lasts, else rolled for the party's hex.
func (s *State) weatherFor(d int) Weather {
	if d-1 < len(s.Weather) {
		return s.Weather[d-1]
	}
	return Roll(s.Seed, d, s.r.Hexes[s.loc()].Temperature)
}

// StepMinutes is how long it takes to go from hex a into adjacent hex b at
// pace and in weather w: miles ÷ speed × terrain (1 on a road), plus an
// hour to ford a river off-road, divided by the weather's pace. It's an
// error to enter water or to travel in shelter weather.
func (s *State) StepMinutes(a, b int, pace string, w Weather) (float64, error) {
	hb := s.r.Hexes[b]
	if hb.Biome.Water() {
		return 0, fmt.Errorf("%s is %s: the party can't walk into it", hb.ID, hb.Biome)
	}
	if w.Pace <= 0 {
		return 0, fmt.Errorf("%s today: no safe travel (camp, or rest until the weather turns)", w.Title())
	}
	mph := s.Config.MPH * Paces[pace]
	cost := hb.Biome.TravelCost()
	ford := 0.0
	if s.r.RoadBetween(a, b) {
		cost = 1
	} else if hb.River > 0 && (s.r.Hexes[a].River == 0 || !s.r.SameRiver(a, b)) {
		ford = 1
	}
	hours := (s.r.HexMiles/mph*cost + ford) / w.Pace
	return hours * 60, nil
}

// advance moves the clock on by m minutes, running encounter checks at
// each check time passed and the day's upkeep at each midnight.
func (s *State) advance(m int, travelling bool) {
	every := s.Config.Encounters.Every * 60
	end := s.Minutes + m
	for {
		nextCheck := (s.Minutes/every + 1) * every
		nextMidnight := (s.Minutes/1440 + 1) * 1440
		next := min(nextCheck, nextMidnight)
		if next > end {
			break
		}
		if travelling {
			s.Travelled += next - s.Minutes
		}
		s.Minutes = next
		if next == nextMidnight {
			s.midnight()
		}
		if next == nextCheck {
			s.check(next/every, travelling)
		}
	}
	if travelling {
		s.Travelled += end - s.Minutes
	}
	s.Minutes = end
}

// check runs encounter check number k in the party's current hex (Toward
// when part-way into a hex, whether travelling or camped mid-hex).
func (s *State) check(k int, travelling bool) {
	e := s.Config.Encounters
	h := s.r.Hexes[s.loc()]
	chance := e.Chance(h)
	rng := rand.New(rand.NewPCG(s.Seed^0x454e434f554e54, uint64(k)))
	roll := rng.IntN(e.Die) + 1
	s.DayChecks++
	if roll <= chance {
		s.DayEnc++
		s.Encounters++
		where := string(h.Biome)
		if h.Settlement > 0 {
			where = "settlement"
		}
		s.logf("⚔️ **Encounter** in %s (%s): d%d rolled %d, needed %d or less", h.ID, where, e.Die, roll, chance)
	}
}

// midnight closes the day: totals, then each PC eats a ration and drinks
// a day's water (two on a hot day or in desert), refilling first from a
// river, lake or settlement. Then the new day's weather.
func (s *State) midnight() {
	i := s.loc()
	h := s.r.Hexes[i]
	s.pending = append(s.pending, fmt.Sprintf("- `%s` **[D%d · end of day · %s]** %s miles, %d hex%s, %d encounter check%s, %d encounter%s",
		"24:00", s.Day()-1, h.ID, trim(s.DayMiles), s.DayHexes, pluralES(s.DayHexes), s.DayChecks, plural(s.DayChecks), s.DayEnc, plural(s.DayEnc)))
	need := 1
	if s.Today.Hot() || h.Biome == region.Desert {
		need = 2
	}
	src := s.waterSource(i)
	var notes []string
	ate, drankN := 0, 0
	for k := range s.PCs {
		p := &s.PCs[k]
		if p.Rations > 0 {
			p.Rations--
			p.Hungry = 0
			ate++
		} else {
			p.Hungry++
			notes = append(notes, fmt.Sprintf("%s has no rations (%d day%s without food)", p.Name, p.Hungry, plural(p.Hungry)))
		}
		switch {
		case src != "":
			p.Thirsty = 0 // drank from the source and refilled skins
			if cap := s.waterMax(k); p.Water < cap {
				p.Water = cap
			}
			drankN++
		case p.Water >= need:
			p.Water -= need
			p.Thirsty = 0
			drankN++
		default:
			p.Water = 0
			p.Thirsty++
			notes = append(notes, fmt.Sprintf("%s is short of water (%d day%s)", p.Name, p.Thirsty, plural(p.Thirsty)))
		}
	}
	var food string
	switch ate {
	case len(s.PCs):
		food = "Ate a ration"
	case 0:
		food = "No rations left"
	default:
		food = fmt.Sprintf("%d of %d ate a ration", ate, len(s.PCs))
	}
	drank := "drank a day's water each"
	if need > 1 {
		drank = fmt.Sprintf("drank %d days' water each (heat)", need)
	}
	switch {
	case src != "":
		drank = "drank from the " + src
	case drankN == len(s.PCs):
	case drankN == 0:
		drank = "out of water"
	default:
		drank = fmt.Sprintf("%d of %d had enough water", drankN, len(s.PCs))
	}
	line := "  - " + food + " and " + drank + " · " + s.supplies()
	s.pending = append(s.pending, line)
	for _, n := range notes {
		s.pending = append(s.pending, "  - ⚠️ "+n)
	}
	s.DayMiles, s.DayHexes, s.DayChecks, s.DayEnc, s.Travelled = 0, 0, 0, 0, 0
	prev := s.Today
	s.Today = s.weatherFor(s.Day())
	if prev.Source == "campaign-weather" && s.Today.Source == "rolled" {
		s.pending = append(s.pending, fmt.Sprintf("  - The campaign-weather log ran out after day %d; rolling weather from here", len(s.Weather)))
	}
	s.dayHeading()
}

func pluralES(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}

func (s *State) waterMax(k int) int {
	if s.PCs[k].WaterMax > 0 {
		return s.PCs[k].WaterMax
	}
	return s.WaterMax
}

// refill tops up everyone's water at a river, lake or settlement.
func (s *State) refill() {
	src := s.waterSource(s.at())
	if src == "" {
		return
	}
	low := false
	for k := range s.PCs {
		if cap := s.waterMax(k); s.PCs[k].Water < cap {
			low = true
			s.PCs[k].Water = cap
		}
	}
	if low {
		s.logf("Refilled waterskins at the %s (%s)", src, s.supplies())
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// waterSource names fresh water in or next to hex i, or "".
func (s *State) waterSource(i int) string {
	h := s.r.Hexes[i]
	switch {
	case h.Settlement > 0:
		return "settlement"
	case h.River > 0:
		return "river"
	}
	var nb []int
	for _, j := range s.r.Grid().Neighbours(nb, i) {
		if s.r.Hexes[j].Biome == region.Lake {
			return "lake"
		}
	}
	return ""
}

// Step resolves one direction or hex number to the adjacent hex index.
func (s *State) Step(from int, target string) (int, error) {
	t := strings.ToLower(target)
	if d := slices.Index(hexgrid.DirectionNames[:], t); d >= 0 {
		j := s.r.Grid().Neighbour(from, d)
		if j < 0 {
			return 0, fmt.Errorf("%s from %s is off the map", t, s.r.Hexes[from].ID)
		}
		return j, nil
	}
	j, err := s.r.Grid().Parse(target)
	if err != nil {
		return 0, fmt.Errorf("%q: give a direction (n, ne, se, s, sw, nw) or an adjacent hex number", target)
	}
	if s.r.Grid().Direction(from, j) < 0 {
		return 0, fmt.Errorf("%s isn't next to %s (use --to for a longer route)", target, s.r.Hexes[from].ID)
	}
	return j, nil
}

// Route plans the quickest path to hex number or settlement name dest at
// the current pace (ignoring weather), avoiding water.
func (s *State) Route(dest string) ([]int, error) { return s.RouteAt(dest, s.Pace) }

// RouteAt plans the quickest path to dest at the given pace (ignoring
// weather), avoiding water and crediting any mid-hex progress into Toward.
func (s *State) RouteAt(dest, pace string) ([]int, error) {
	if _, ok := Paces[pace]; !ok {
		return nil, fmt.Errorf("pace %q: want slow, normal or fast", pace)
	}
	to, err := findHex(s.r, dest)
	if err != nil {
		return nil, err
	}
	if s.r.Hexes[to].Biome.Water() {
		return nil, fmt.Errorf("%s is %s", s.r.Hexes[to].ID, s.r.Hexes[to].Biome)
	}
	fair := Weather{Pace: 1}
	from := s.at()
	toward := -1
	if s.Toward != "" {
		toward = s.r.Index(s.Toward)
	}
	cost := func(a, b int) float64 {
		m, err := s.StepMinutes(a, b, pace, fair)
		if err != nil {
			return math.Inf(1)
		}
		if a == from && b == toward && s.Progress > 0 {
			m *= 1 - s.Progress
		}
		return m
	}
	minStep := s.r.HexMiles / (s.Config.MPH * Paces[pace]) * 60
	if toward >= 0 && s.Progress > 0 {
		minStep = 0 // first step can cost less than a full hex
	}
	p := s.r.Route(from, to, cost, minStep)
	if p == nil {
		return nil, fmt.Errorf("no way overland from %s to %s", s.Hex, s.r.Hexes[to].ID)
	}
	return p[1:], nil
}

// Move travels into each hex in turn, camping when the day's travel hours
// run out and carrying on next morning. It stops early, part-way into a
// hex, if the weather forbids travel; the error says why.
func (s *State) Move(hexes []int, pace string) error {
	if _, ok := Paces[pace]; !ok {
		return fmt.Errorf("pace %q: want slow, normal or fast", pace)
	}
	for _, to := range hexes {
		if hb := s.r.Hexes[to]; hb.Biome.Water() {
			return fmt.Errorf("%s is %s: the party can't walk into it", hb.ID, hb.Biome)
		}
	}
	if pace != s.Pace {
		s.Pace = pace
		s.logf("Pace now %s", pace)
	}
	budget := s.Config.TravelHours * 60
	for _, to := range hexes {
		from := s.at()
		if s.Toward != "" && s.r.Index(s.Toward) != to {
			s.logf("Turned back from %s", s.Toward)
			s.Toward, s.Progress = "", 0
		}
		if s.Toward == "" {
			if _, err := s.StepMinutes(from, to, pace, Weather{Pace: 1}); err != nil {
				return err
			}
			s.Toward, s.Progress = s.r.Hexes[to].ID, 0
		}
		for s.Progress < 1-1e-9 {
			full, err := s.StepMinutes(from, to, pace, s.Today)
			if err != nil {
				s.logf("Held up %s of the way into %s: %v", percent(s.Progress), s.Toward, err)
				return err
			}
			if s.Minutes%1440 < s.Config.StartHour*60 && s.Travelled == 0 {
				s.camp() // before setting-out time: wait for morning
				continue
			}
			avail := budget - s.Travelled
			if avail <= 0 {
				s.camp()
				continue
			}
			need := int(math.Ceil(full*(1-s.Progress) - 1e-9))
			step := min(need, avail)
			toMid := (s.Minutes/1440+1)*1440 - s.Minutes
			if step > toMid {
				step = toMid
			}
			s.advance(step, true)
			if step == need {
				s.Progress = 1
				break
			}
			s.Progress += float64(step) / full
			if s.Travelled >= budget {
				s.logf("Day's travel done %s of the way into %s", percent(s.Progress), s.Toward)
			}
		}
		s.Toward, s.Progress = "", 0
		s.Hex = s.r.Hexes[to].ID
		s.Trail = append(s.Trail, s.Hex)
		s.Miles += s.r.HexMiles
		s.DayMiles += s.r.HexMiles
		s.DayHexes++
		h := s.r.Hexes[to]
		extra := ""
		if s.r.RoadBetween(from, to) {
			extra = ", by road"
		}
		if p := s.r.POIByID(h.POI); p != nil {
			kind := p.Kind
			if kind == "" {
				kind = "the GM's choice"
			}
			extra += fmt.Sprintf(" · point of interest %d: %s", p.ID, kind)
		}
		s.logf("Entered %s%s", s.place(to), extra)
		s.refill()
	}
	return nil
}

func percent(p float64) string { return fmt.Sprintf("%.0f%%", p*100) }

// camp makes camp in the current hex (or part-way into Toward) until setting-out time.
func (s *State) camp() {
	where := s.place(s.loc())
	if s.Toward != "" {
		where += " (part-way)"
	}
	if s.Travelled > 0 {
		s.logf("Made camp in %s after %s of travel", where, hm(s.Travelled))
	} else {
		s.logf("Camped in %s until morning", where)
	}
	day := s.Minutes % 1440
	wait := s.Config.StartHour*60 - day
	if wait <= 0 {
		wait += 1440
	}
	s.advance(wait, false)
	s.Travelled = 0
	s.logf("Broke camp · %s", s.supplies())
}

// Camp ends the day's travel now and waits for the next morning.
func (s *State) Camp() { s.camp() }

// Rest passes hours without travelling.
func (s *State) Rest(hours int) error {
	if hours < 1 || hours > 24*30 {
		return errors.New("rest 1 to 720 hours")
	}
	s.logf("Rested %d hour%s in %s", hours, plural(hours), s.place(s.at()))
	s.advance(hours*60, false)
	if hours >= 8 {
		s.Travelled = 0 // a night's rest: a fresh day's travel
	}
	return nil
}

// Supply adds (or with negative numbers removes) rations and water for
// the named PCs, or everyone if none are named.
func (s *State) Supply(rations, water int, names []string) error {
	var who []int
	if len(names) == 0 {
		for k := range s.PCs {
			who = append(who, k)
		}
	}
	seen := map[int]bool{}
	for _, n := range names {
		k := slices.IndexFunc(s.PCs, func(p PC) bool { return strings.EqualFold(p.Name, n) })
		if k < 0 {
			return fmt.Errorf("no PC called %q", n)
		}
		if !seen[k] {
			seen[k] = true
			who = append(who, k)
		}
	}
	for _, k := range who {
		if s.PCs[k].Rations+rations < 0 || s.PCs[k].Water+water < 0 {
			return fmt.Errorf("%s hasn't that much to give up", s.PCs[k].Name)
		}
	}
	var names2 []string
	for _, k := range who {
		s.PCs[k].Rations += rations
		s.PCs[k].Water += water
		if s.PCs[k].Water > s.waterMax(k) {
			s.PCs[k].WaterMax = s.PCs[k].Water
		}
		names2 = append(names2, s.PCs[k].Name)
	}
	s.logf("Supplies %+d rations, %+d water for %s (%s)", rations, water, strings.Join(names2, ", "), s.supplies())
	return nil
}

// Note logs a GM note.
func (s *State) Note(text string) { s.logf("📝 %s", text) }

// Status describes the journey now.
func (s *State) Status() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — day %d, %s (%s)\n", s.r.Name, s.Day(), s.Clock(), Watch(s.Minutes))
	fmt.Fprintf(&b, "Party in %s", s.place(s.at()))
	if s.Toward != "" {
		fmt.Fprintf(&b, ", %s of the way into %s", percent(s.Progress), s.Toward)
	}
	fmt.Fprintf(&b, " · %s pace · %s of %d travel hours used today\n", s.Pace, hm(s.Travelled), s.Config.TravelHours)
	fmt.Fprintf(&b, "Weather: %s · %s", s.Today.Title(), PaceText(s.Today.Pace))
	if s.Today.Date != "" {
		fmt.Fprintf(&b, " (%s)", s.Today.Date)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "Travelled %s miles; today %s miles, %d hexes, %d checks, %d encounters (%d in all)\n",
		trim(s.Miles), trim(s.DayMiles), s.DayHexes, s.DayChecks, s.DayEnc, s.Encounters)
	every := s.Config.Encounters.Every * 60
	next := (s.Minutes/every + 1) * every
	fmt.Fprintf(&b, "Next encounter check: day %d %s\n", next/1440+1, clock(next))
	b.WriteString("Supplies (days):\n")
	for _, p := range s.PCs {
		fmt.Fprintf(&b, "  %-12s rations %2d  water %2d", p.Name, p.Rations, p.Water)
		if p.Hungry > 0 {
			fmt.Fprintf(&b, "  hungry %d", p.Hungry)
		}
		if p.Thirsty > 0 {
			fmt.Fprintf(&b, "  thirsty %d", p.Thirsty)
		}
		b.WriteString("\n")
	}
	// The way on: time into each neighbour.
	b.WriteString("Next hex, hours at this pace today:")
	if s.Today.Pace <= 0 {
		b.WriteString(" no safe travel (shelter weather)\n")
		return b.String()
	}
	from := s.at()
	for d, name := range hexgrid.DirectionNames {
		j := s.r.Grid().Neighbour(from, d)
		if j < 0 {
			continue
		}
		m, err := s.StepMinutes(from, j, s.Pace, s.Today)
		if err != nil {
			if s.r.Hexes[j].Biome.Water() {
				fmt.Fprintf(&b, " %s %s", name, s.r.Hexes[j].Biome)
			}
			continue
		}
		if s.Toward != "" && s.r.Hexes[j].ID == s.Toward && s.Progress > 0 {
			m *= 1 - s.Progress
		}
		fmt.Fprintf(&b, " %s %.1f", name, m/60)
	}
	b.WriteString("\n")
	return b.String()
}

func hm(m int) string { return fmt.Sprintf("%dh%02d", m/60, m%60) }
