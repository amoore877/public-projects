// Command campaign-weather rolls believable day-by-day weather for a fantasy
// campaign from a real weather station's history.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
	"github.com/amoore877/public-projects/campaign-weather/internal/model"
	"github.com/amoore877/public-projects/campaign-weather/internal/render"
)

// version is the release this build reports.
const version = "0.1.0"

const usage = `campaign-weather %s: real climate for fantasy places.

Usage:
  campaign-weather stations --search sitka     find a station in NOAA's GHCN-Daily list
  campaign-weather fetch USW00025333           download a station's daily history
  campaign-weather fit USW00025333             fit the weather model (fetches if needed)
  campaign-weather roll USW00025333 --days 30 --seed 42 --start-month 11
  campaign-weather check USW00025333           compare rolled and observed climate

A station can be given by ID or by name ("sitka"); a name uses the best match.
Run "campaign-weather <command> -h" for a command's options.

Environment:
  CAMPAIGN_WEATHER_CACHE     cache directory (default: <user cache dir>/campaign-weather)
  CAMPAIGN_WEATHER_BASE_URL  GHCN-Daily mirror (default: %s)
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// app carries what every command needs.
type app struct {
	ctx    context.Context
	out    io.Writer
	errw   io.Writer
	client *ghcn.Client
}

func run(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintf(out, usage, version, ghcn.DefaultBaseURL)
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(out, "campaign-weather", version)
		return 0
	}
	cache := os.Getenv("CAMPAIGN_WEATHER_CACHE")
	if cache == "" {
		var err error
		if cache, err = ghcn.DefaultCacheDir(); err != nil {
			fmt.Fprintln(errw, "campaign-weather:", err)
			return 1
		}
	}
	a := &app{ctx: context.Background(), out: out, errw: errw,
		client: ghcn.NewClient(os.Getenv("CAMPAIGN_WEATHER_BASE_URL"), cache)}
	cmds := map[string]func([]string) error{
		"stations": a.stations, "fetch": a.fetch, "fit": a.fit, "roll": a.roll, "check": a.check,
	}
	cmd, ok := cmds[args[0]]
	if !ok {
		fmt.Fprintf(errw, "campaign-weather: unknown command %q (try --help)\n", args[0])
		return 2
	}
	if err := cmd(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(errw, "campaign-weather %s: %v\n", args[0], err)
		var ue usageError
		if errors.As(err, &ue) {
			return 2
		}
		return 1
	}
	return 0
}

type usageError struct{ err error }

func (u usageError) Error() string { return u.err.Error() }
func (u usageError) Unwrap() error { return u.err }

func usageErr(err error) error {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return usageError{err}
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, " \t\"'\\") {
		return strconv.Quote(s)
	}
	return s
}

// parse lets positional arguments and flags come in any order.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageErr(err)
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func newFlags(name string, errw io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errw)
	return fs
}

func (a *app) stations(args []string) error {
	fs := newFlags("stations", a.errw)
	search := fs.String("search", "", "words that must all appear in the station name")
	limit := fs.Int("limit", 20, "most stations to list (0 for all)")
	refresh := fs.Bool("refresh", false, "download the station list again")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(*search + " " + strings.Join(pos, " "))
	if q == "" {
		return errors.New("give --search words, e.g. --search sitka")
	}
	st, err := a.client.Stations(a.ctx, *refresh)
	if err != nil {
		return err
	}
	found := ghcn.Search(st, q, *limit)
	if len(found) == 0 {
		return fmt.Errorf("no station matches %q", q)
	}
	fmt.Fprintf(a.out, "%-11s  %-30s %-2s  %8s %9s %7s  %s\n", "ID", "NAME", "ST", "LAT", "LON", "ELEV m", "NOTE")
	for _, s := range found {
		note := strings.TrimSpace(strings.Join([]string{gsn(s), s.Net}, " "))
		fmt.Fprintf(a.out, "%-11s  %-30s %-2s  %8.4f %9.4f %7.1f  %s\n", s.ID, s.Name, s.State, s.Lat, s.Lon, s.Elev, note)
	}
	return nil
}

func gsn(s ghcn.Station) string {
	if s.GSN {
		return "GSN"
	}
	return ""
}

// resolve turns an ID or a name into a station, using the cached list.
func (a *app) resolve(q string) (ghcn.Station, error) {
	if q == "" {
		return ghcn.Station{}, errors.New("give a station ID or name (see: campaign-weather stations --search NAME)")
	}
	st, err := a.client.Stations(a.ctx, false)
	if err != nil {
		if ghcn.IsID(q) { // the list is a nicety for an ID; carry on without it
			fmt.Fprintf(a.errw, "note: station list unavailable (%v)\n", err)
			return ghcn.Station{ID: q}, nil
		}
		return ghcn.Station{}, err
	}
	if s, ok := ghcn.Find(st, strings.ToUpper(q)); ok {
		return s, nil
	}
	found := ghcn.Search(st, q, 1)
	if len(found) == 0 {
		return ghcn.Station{}, fmt.Errorf("no station matches %q", q)
	}
	fmt.Fprintf(a.errw, "using %s\n", found[0].Label())
	return found[0], nil
}

func (a *app) ensureData(s ghcn.Station, refresh bool) error {
	got, err := a.client.FetchDaily(a.ctx, s.ID, refresh)
	if err != nil {
		return err
	}
	if got {
		fmt.Fprintf(a.errw, "downloaded %s to %s\n", s.Label(), a.client.DailyPath(s.ID))
	}
	return nil
}

func (a *app) fetch(args []string) error {
	fs := newFlags("fetch", a.errw)
	refresh := fs.Bool("refresh", false, "download again even if cached")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	s, err := a.resolve(strings.Join(pos, " "))
	if err != nil {
		return err
	}
	if err := a.ensureData(s, *refresh); err != nil {
		return err
	}
	if *refresh {
		_ = os.Remove(a.modelPath(s.ID))
	}
	obs, err := a.client.LoadDaily(s.ID)
	if err != nil {
		return err
	}
	if len(obs) == 0 {
		return fmt.Errorf("%s: the file has no usable days", s.ID)
	}
	var n [5]int
	for _, o := range obs {
		n[0] += b2i(o.HasTMax)
		n[1] += b2i(o.HasTMin)
		n[2] += b2i(o.HasPrcp)
		n[3] += b2i(o.HasSnow)
		n[4] += b2i(o.AnyWT)
	}
	fmt.Fprintf(a.out, "%s\n  %s to %s, %d days\n  TMAX %d · TMIN %d · PRCP %d · SNOW %d · weather-type days %d\n  cached at %s\n",
		s.Label(), obs[0].Date.Format("2006-01-02"), obs[len(obs)-1].Date.Format("2006-01-02"), len(obs),
		n[0], n[1], n[2], n[3], n[4], a.client.DailyPath(s.ID))
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *app) modelPath(id string) string {
	return filepath.Join(a.client.CacheDir, "models", id+".json")
}

func (a *app) fitStation(s ghcn.Station, opt model.FitOptions) (*model.Model, error) {
	if err := a.ensureData(s, false); err != nil {
		return nil, err
	}
	obs, err := a.client.LoadDaily(s.ID)
	if err != nil {
		return nil, err
	}
	m, err := model.Fit(s, obs, opt)
	if err != nil {
		return nil, err
	}
	if err := saveModel(m, a.modelPath(s.ID)); err != nil {
		return nil, err
	}
	return m, nil
}

func saveModel(m *model.Model, path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".model-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := m.Write(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func loadModel(path string) (*model.Model, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, err := model.Read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return m, nil
}

func (a *app) fit(args []string) error {
	fs := newFlags("fit", a.errw)
	years := fs.Int("years", 30, "most recent complete years to fit")
	end := fs.Int("end-year", 0, "last year to fit (default: last complete year)")
	wet := fs.Float64("wet", 1.0, "mm of precipitation that makes a day wet")
	outPath := fs.String("o", "", "also write the model to this file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *years < 1 {
		return usageErr(fmt.Errorf("--years %d: want at least 1", *years))
	}
	s, err := a.resolve(strings.Join(pos, " "))
	if err != nil {
		return err
	}
	m, err := a.fitStation(s, model.FitOptions{Years: *years, EndYear: *end, WetThreshold: *wet})
	if err != nil {
		return err
	}
	if *outPath != "" {
		if err := saveModel(m, *outPath); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.out, "%s · fitted %d–%d · model at %s\n\n", s.Label(), m.FirstYear, m.LastYear, a.modelPath(s.ID))
	fmt.Fprintf(a.out, "%-5s %6s %6s %6s %9s %6s %6s %6s\n", "month", "high", "low", "wet%", "precip/mo", "fog%", "storm%", "wind%")
	for i, mo := range m.Months {
		pi := mo.WetFraction()
		hi := mo.TMaxDry*(1-pi) + mo.TMaxWet*pi
		lo := mo.TMinDry*(1-pi) + mo.TMinWet*pi
		mean := 0.0
		for _, q := range mo.Amounts {
			mean += q
		}
		mean /= float64(len(mo.Amounts))
		mix := func(r model.Rate) float64 { return 100 * (r.Dry*(1-pi) + r.Wet*pi) }
		fmt.Fprintf(a.out, "%-5s %5.1f° %5.1f° %5.0f%% %7.0f mm %5.1f%% %5.1f%% %5.1f%%\n", model.MonthNames[i][:3], hi, lo,
			100*pi, mean*pi*float64(model.MonthDays[i]), mix(mo.Fog), mix(mo.Thunder), mix(mo.HighWind))
	}
	fmt.Fprintf(a.out, "\ntemperature persistence (lag-1): high %.2f, low %.2f · snow from data: %v (snow:liquid %.1f)\n",
		m.TMaxLag1, m.TMinLag1, m.Snow.FromData, m.Snow.Ratio)
	return nil
}

// getModel loads --model, else the cached fit, else fetches and fits.
func (a *app) getModel(path, station string) (*model.Model, string, error) {
	if path != "" {
		m, err := loadModel(path)
		return m, "--model " + quoteArg(path), err
	}
	if station == "" {
		return nil, "", errors.New("give a station ID or name, or --model FILE")
	}
	if ghcn.IsID(station) {
		if m, err := loadModel(a.modelPath(station)); err == nil {
			a.backfillStation(m)
			return m, station, nil
		}
	}
	s, err := a.resolve(station)
	if err != nil {
		return nil, "", err
	}
	if m, err := loadModel(a.modelPath(s.ID)); err == nil {
		if m.Station.Name == "" && s.Name != "" {
			m.Station = s
			_ = saveModel(m, a.modelPath(s.ID))
		}
		return m, s.ID, nil
	}
	fmt.Fprintf(a.errw, "fitting %s with defaults (run fit to choose years)\n", s.Label())
	m, err := a.fitStation(s, model.FitOptions{})
	return m, s.ID, err
}

func (a *app) backfillStation(m *model.Model) {
	if m.Station.Name != "" || !ghcn.IsID(m.Station.ID) {
		return
	}
	if st, err := a.client.Stations(a.ctx, false); err == nil {
		if s, ok := ghcn.Find(st, m.Station.ID); ok {
			m.Station = s
			_ = saveModel(m, a.modelPath(s.ID))
		}
	}
}

// parseTemp reads a temperature change such as 5C, -3, 9F or 4°C into °C.
func parseTemp(s string) (float64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	t = strings.ReplaceAll(t, "°", "")
	scale := 1.0
	switch {
	case strings.HasSuffix(t, "F"):
		scale, t = 5.0/9, strings.TrimSuffix(t, "F")
	case strings.HasSuffix(t, "C"):
		t = strings.TrimSuffix(t, "C")
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("temperature change %q: want e.g. 5C, -3C or 9F", s)
	}
	return v * scale, nil
}

// parsePct reads 20%, -30% or 20 (percent) into a fraction.
func parsePct(s string) (float64, error) {
	t := strings.TrimSuffix(strings.TrimSpace(s), "%")
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("precipitation change %q: want e.g. 20%% or -30%%", s)
	}
	return v / 100, nil
}

func trimFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (a *app) roll(args []string) error {
	fs := newFlags("roll", a.errw)
	modelPath := fs.String("model", "", "model file (default: the cached fit for the station)")
	days := fs.Int("days", 30, "days to roll")
	seed := fs.Uint64("seed", 0, "random seed (default: a random one, printed)")
	startMonth := fs.Int("start-month", 1, "real month (1–12) the first in-world day falls in")
	startDay := fs.Int("start-day", 1, "day of that month to start on")
	warmer := fs.String("warmer", "0", "shift every temperature, e.g. 5C, -3C, 9F")
	wetter := fs.String("wetter", "0%", "change total precipitation, e.g. 20%, -40%")
	format := fs.String("format", "md", "md, text, json or spark")
	units := fs.String("units", "metric", "metric or imperial")
	months := fs.String("months", "", "12 comma-separated in-world month names (month 1 = January)")
	year := fs.Int("year", 0, "in-world year of the first day (default: dates without a year)")
	title := fs.String("title", "", "heading for the log (default: from the station)")
	asciiOnly := fs.Bool("ascii", false, "spark: use plain ASCII instead of block characters")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	w, err := parseTemp(*warmer)
	if err != nil {
		return err
	}
	p, err := parsePct(*wetter)
	if err != nil {
		return err
	}
	u := render.Units(*units)
	if u != render.Metric && u != render.Imperial {
		return fmt.Errorf("units %q: want metric or imperial", *units)
	}
	var cal render.Calendar
	cal.Year = *year
	if *months != "" {
		names := strings.Split(*months, ",")
		if len(names) != 12 {
			return usageErr(fmt.Errorf("--months has %d names, want 12", len(names)))
		}
		for i, n := range names {
			n = strings.TrimSpace(n)
			if n == "" {
				return usageErr(fmt.Errorf("--months: month %d is empty", i+1))
			}
			if strings.ContainsAny(n, "|·") {
				return usageErr(fmt.Errorf("--months: month %d (%q) can't contain '|' or '·'", i+1, n))
			}
			cal.Months[i] = n
		}
	}
	switch *format {
	case "md", "text", "json", "spark":
	default:
		return fmt.Errorf("format %q: want md, text, json or spark", *format)
	}
	if !set["seed"] {
		*seed = uint64(rand.IntN(1_000_000))
	}
	opt := model.Options{Seed: *seed, StartMonth: *startMonth, StartDay: *startDay, Days: *days,
		Offsets: model.Offsets{Warmer: w, Wetter: p}}
	if err := opt.Validate(); err != nil {
		return err
	}
	m, src, err := a.getModel(*modelPath, strings.Join(pos, " "))
	if err != nil {
		return err
	}
	rolled, err := m.Generate(opt)
	if err != nil {
		return err
	}

	repro := []string{"campaign-weather roll", src, "--days", strconv.Itoa(*days), "--seed", strconv.FormatUint(*seed, 10),
		"--start-month", strconv.Itoa(*startMonth)}
	if *startDay != 1 {
		repro = append(repro, "--start-day", strconv.Itoa(*startDay))
	}
	notes := []string{fmt.Sprintf("Climate of %s, %d–%d", stationName(m.Station), m.FirstYear, m.LastYear)}
	if w != 0 {
		repro = append(repro, "--warmer", trimFloat(math.Round(w*100)/100)+"C")
		notes = append(notes, fmt.Sprintf("%+.1f °C warmer", w))
	}
	if p != 0 {
		repro = append(repro, "--wetter", trimFloat(math.Round(p*1000)/10)+"%")
		notes = append(notes, fmt.Sprintf("%+.0f%% precipitation", p*100))
	}
	if *months != "" {
		repro = append(repro, "--months", strconv.Quote(*months))
	}
	if set["year"] {
		repro = append(repro, "--year", strconv.Itoa(*year))
	}
	if *format != "md" {
		repro = append(repro, "--format", *format)
	}
	if u != render.Metric {
		repro = append(repro, "--units", string(u))
	}
	if *asciiOnly {
		repro = append(repro, "--ascii")
	}
	if *title != "" {
		repro = append(repro, "--title", strconv.Quote(*title))
	}
	notes = append(notes, fmt.Sprintf("Seed %d · starts in %s", *seed, model.MonthNames[*startMonth-1]))
	h := render.Header{Title: *title, Lines: notes, Reproduce: strings.Join(repro, " ")}
	if h.Title == "" {
		h.Title = fmt.Sprintf("%d days of weather", *days)
	}
	es := render.Build(rolled, cal, *seed)
	switch *format {
	case "text":
		return render.Text(a.out, h, es, u)
	case "json":
		return render.JSON(a.out, h, es)
	case "spark":
		return render.Spark(a.out, h, es, u, *asciiOnly)
	default:
		return render.Markdown(a.out, h, es, u)
	}
}

func stationName(s ghcn.Station) string {
	if s.Name == "" {
		return s.ID
	}
	return s.Label()
}

func (a *app) check(args []string) error {
	fs := newFlags("check", a.errw)
	modelPath := fs.String("model", "", "model file (default: the cached fit for the station)")
	years := fs.Int("years", 100, "years to generate for the comparison")
	seed := fs.Uint64("seed", 1, "random seed")
	asJSON := fs.Bool("json", false, "write the checks as JSON")
	all := fs.Bool("all", false, "list every check, not just the misses")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *years < 1 {
		return usageErr(fmt.Errorf("--years %d: want at least 1", *years))
	}
	m, _, err := a.getModel(*modelPath, strings.Join(pos, " "))
	if err != nil {
		return err
	}
	if err := a.ensureData(m.Station, false); err != nil {
		return err
	}
	obs, err := a.client.LoadDaily(m.Station.ID)
	if err != nil {
		return err
	}
	days, err := m.Generate(model.Options{Seed: *seed, StartMonth: 1, StartDay: 1, Days: 365 * max(1, *years)})
	if err != nil {
		return err
	}
	ob, gen := m.Observed(obs), model.Simulated(days)
	checks := model.Compare(ob, gen)
	if *asJSON {
		e := json.NewEncoder(a.out)
		e.SetIndent("", "  ")
		return e.Encode(struct {
			Observed  model.Stats   `json:"observed"`
			Generated model.Stats   `json:"generated"`
			Checks    []model.Check `json:"checks"`
		}{nanless(ob), nanless(gen), checks})
	}
	fmt.Fprintf(a.out, "%s · observed %d–%d vs %d generated years (seed %d)\n\n", stationName(m.Station), m.FirstYear, m.LastYear, *years, *seed)
	fmt.Fprintf(a.out, "%-5s %13s %13s %13s %15s\n", "month", "high obs/gen", "low obs/gen", "wet% obs/gen", "mm/day obs/gen")
	for i := range 12 {
		o, g := ob.Months[i], gen.Months[i]
		fmt.Fprintf(a.out, "%-5s %6.1f %6.1f %6.1f %6.1f %6.0f %6.0f %7.2f %7.2f\n", model.MonthNames[i][:3],
			o.TMax, g.TMax, o.TMin, g.TMin, 100*o.WetFrac, 100*g.WetFrac, o.PrecipPerDay, g.PrecipPerDay)
	}
	fmt.Fprintf(a.out, "\n%-8s %17s %17s\n", "season", "wet spell obs/gen", "dry spell obs/gen")
	for k := range 4 {
		o, g := ob.Seasons[k], gen.Seasons[k]
		fmt.Fprintf(a.out, "%-8s %8.1f %8.1f %8.1f %8.1f\n", o.Label, o.Wet, g.Wet, o.Dry, g.Dry)
	}
	ok := 0
	for _, c := range checks {
		if c.OK {
			ok++
		}
	}
	fmt.Fprintf(a.out, "\n%d of %d checks within tolerance\n", ok, len(checks))
	for _, c := range checks {
		if !c.OK || *all {
			mark := "ok  "
			if !c.OK {
				mark = "MISS"
			}
			fmt.Fprintf(a.out, "  %s %-7s %-15s obs %8.2f gen %8.2f (±%.2f)\n", mark, c.Period, c.Name, c.Observed, c.Generated, c.Tolerance)
		}
	}
	return nil
}

// nanless replaces NaN (no data) with 0 so the stats encode as JSON.
func nanless(s model.Stats) model.Stats {
	f := func(x *float64) {
		if math.IsNaN(*x) {
			*x = 0
		}
	}
	for i := range s.Months {
		mo := &s.Months[i]
		for _, x := range []*float64{&mo.TMax, &mo.TMin, &mo.WetFrac, &mo.PrecipPerDay, &mo.SnowFrac} {
			f(x)
		}
	}
	for i := range s.Seasons {
		f(&s.Seasons[i].Wet)
		f(&s.Seasons[i].Dry)
	}
	return s
}
