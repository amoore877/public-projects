package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/amoore877/public-projects/hexcrawl/internal/journey"
)

const journeyUsage = `hexcrawl journey: track a party across a region

  hexcrawl journey start REGION.json --at HEX|SETTLEMENT --pcs "Mira,Thorin" [flags]
  hexcrawl journey move DIR|HEX ... [--pace slow|normal|fast]   (DIR: n ne se s sw nw)
  hexcrawl journey move --to HEX|SETTLEMENT [--pace ...]          (quickest route)
  hexcrawl journey camp                       end the day here; set out next morning
  hexcrawl journey rest --hours N             pass time without travelling
  hexcrawl journey supply [--rations N] [--water N] [PC ...]
  hexcrawl journey note TEXT
  hexcrawl journey status

Every command takes --state FILE (default journey.json). The log is
append-only Markdown (default journey-log.md, next to the state file).
`

// now is swapped in tests.
var now = time.Now

func runJourney(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		w, code := stdout, 0
		if len(args) == 0 {
			w, code = stderr, 2
		}
		fmt.Fprint(w, journeyUsage)
		return code
	}
	cmd, args := args[0], args[1:]
	if cmd == "start" {
		return journeyStart(args, stdout, stderr)
	}
	fs := flag.NewFlagSet("hexcrawl journey "+cmd, flag.ContinueOnError)
	state := fs.String("state", "journey.json", "journey state file")
	var (
		pace           *string
		to             *string
		hours          *int
		rations, water *int
	)
	synopsis := "hexcrawl journey " + cmd + " [--state FILE]"
	switch cmd {
	case "move":
		pace = fs.String("pace", "", "slow, normal or fast (default: as before)")
		to = fs.String("to", "", "travel the quickest route to this hex or settlement")
		synopsis += " [--pace P] [--to HEX] [DIR|HEX ...]"
	case "rest":
		hours = fs.Int("hours", 8, "hours to rest")
	case "supply":
		rations = fs.Int("rations", 0, "rations to add (negative to remove)")
		water = fs.Int("water", 0, "days of water to add (negative to remove)")
		synopsis += " [--rations N] [--water N] [PC ...]"
	case "note":
		synopsis += " TEXT"
	case "camp", "status":
	default:
		fmt.Fprintf(stderr, "hexcrawl journey: unknown command %q\n\n%s", cmd, journeyUsage)
		return 2
	}
	pos, ok, code := parse(fs, args, synopsis, stderr)
	if !ok {
		return code
	}
	s, err := journey.Load(*state)
	if err != nil {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	var opErr error
	switch cmd {
	case "move":
		p := s.Pace
		if *pace != "" {
			p = *pace
		}
		var route []int
		switch {
		case *to != "" && len(pos) > 0:
			fmt.Fprintln(stderr, "hexcrawl journey move: give --to or steps, not both")
			return 2
		case *to != "":
			route, opErr = s.RouteAt(*to, p)
		case len(pos) == 0:
			fmt.Fprintln(stderr, "hexcrawl journey move: say where: directions (n ne se s sw nw), hex numbers, or --to")
			return 2
		default:
			from := s.Map().Index(s.Hex)
			for _, step := range pos {
				for _, part := range strings.FieldsFunc(step, func(r rune) bool { return r == ',' }) {
					j, err := s.Step(from, part)
					if err != nil {
						fmt.Fprintln(stderr, "hexcrawl journey move:", err)
						return 2
					}
					route = append(route, j)
					from = j
				}
			}
		}
		if opErr == nil {
			opErr = s.Move(route, p)
		}
	case "camp":
		s.Camp()
	case "rest":
		opErr = s.Rest(*hours)
	case "supply":
		if *rations == 0 && *water == 0 {
			fmt.Fprintln(stderr, "hexcrawl journey supply: give --rations and/or --water")
			return 2
		}
		opErr = s.Supply(*rations, *water, pos)
	case "note":
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "hexcrawl journey note: say what to note")
			return 2
		}
		s.Note(strings.Join(pos, " "))
	case "status":
		fmt.Fprint(stdout, s.Status())
		return 0
	}
	printPending(stdout, s.Pending())
	if opErr == nil || len(s.Pending()) > 0 {
		if err := s.Save(*state); err != nil {
			fmt.Fprintln(stderr, "hexcrawl:", err)
			return 1
		}
	}
	if opErr != nil {
		fmt.Fprintln(stderr, "hexcrawl journey:", opErr)
		return 1
	}
	return 0
}

// printPending echoes the new log lines, without Markdown decoration.
func printPending(w io.Writer, lines []string) {
	r := strings.NewReplacer("**", "", "`", "")
	for _, l := range lines {
		fmt.Fprintln(w, r.Replace(l))
	}
}

func journeyStart(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hexcrawl journey start", flag.ContinueOnError)
	state := fs.String("state", "journey.json", "journey state file to create")
	logPath := fs.String("log", "", "Markdown log to append to (default journey-log.md beside the state)")
	at := fs.String("at", "", "starting hex number or settlement name")
	pcs := fs.String("pcs", "", "comma-separated PC names")
	rations := fs.Int("rations", 5, "days of rations each PC starts with")
	water := fs.Int("water", 2, "days of water each PC carries (waterskins refill at rivers, lakes and settlements)")
	seed := fs.Uint64("seed", 0, "seed for encounter and weather rolls (0 picks one)")
	pace := fs.String("pace", "normal", "slow, normal or fast")
	weather := fs.String("weather", "", "campaign-weather log (Markdown, text or JSON) for day-by-day weather")
	skip := fs.Int("weather-day", 1, "the campaign-weather day that is journey day 1")
	mph := fs.Float64("mph", 3, "miles per hour at normal pace on open ground")
	travel := fs.Int("travel-hours", 8, "hours of travel a day")
	startHour := fs.Int("start-hour", 8, "hour the party sets out each morning")
	every := fs.Int("encounter-every", 4, "hours between encounter checks")
	die := fs.Int("encounter-die", 6, "die for encounter checks")
	chance := fs.String("encounter-chance", "", `chances by biome, e.g. "default=1,forest=2,swamp=3,settlement=0"`)
	force := fs.Bool("force", false, "replace an existing state file")
	pos, ok, code := parse(fs, args, "hexcrawl journey start REGION.json --at HEX --pcs NAMES [flags]", stderr)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "hexcrawl journey start: give one region file")
		return 2
	}
	if _, err := os.Stat(*state); err == nil && !*force {
		fmt.Fprintf(stderr, "hexcrawl journey start: %s exists (--force replaces it, or --state picks another file)\n", *state)
		return 2
	}
	cfg := journey.DefaultConfig()
	cfg.MPH, cfg.TravelHours, cfg.StartHour = *mph, *travel, *startHour
	cfg.Encounters.Every, cfg.Encounters.Die = *every, *die
	if *chance != "" {
		for _, kv := range strings.Split(*chance, ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(kv), "=")
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			n, err := strconv.Atoi(v)
			if !ok || err != nil {
				fmt.Fprintf(stderr, "hexcrawl journey start: --encounter-chance %q: want biome=N pairs\n", kv)
				return 2
			}
			if k == "default" {
				cfg.Encounters.Default = n
			} else {
				cfg.Encounters.Chances[k] = n
			}
		}
	}
	var names []string
	for _, n := range strings.Split(*pcs, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	if *seed == 0 {
		*seed = randomSeed()
	}
	lp := *logPath
	if lp == "" {
		lp = joinDir(*state, "journey-log.md")
	}
	o := journey.StartOptions{RegionPath: pos[0], StatePath: *state, LogPath: lp, At: *at, PCs: names,
		Rations: *rations, Water: *water, Seed: *seed, Pace: *pace, Config: cfg,
		Started: now().Format("2006-01-02 15:04")}
	if *weather != "" {
		data, err := os.ReadFile(*weather)
		if err != nil {
			fmt.Fprintln(stderr, "hexcrawl:", err)
			return 1
		}
		days, err := journey.ParseCampaignWeather(data)
		if err != nil {
			fmt.Fprintf(stderr, "hexcrawl: %s: %v\n", *weather, err)
			return 1
		}
		if *skip < 1 || *skip > len(days) {
			fmt.Fprintf(stderr, "hexcrawl journey start: --weather-day %d: the log has days 1-%d\n", *skip, len(days))
			return 2
		}
		o.Weather, o.WeatherFile = days[*skip-1:], *weather
	}
	s, err := journey.Start(o)
	if err != nil {
		fmt.Fprintln(stderr, "hexcrawl journey start:", err)
		return 2
	}
	printPending(stdout, s.Pending())
	if err := s.Save(*state); err != nil {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	fmt.Fprintf(stdout, "\nJourney saved to %s; log in %s (seed %d)\n", *state, lp, *seed)
	return 0
}

func joinDir(beside, name string) string {
	if i := strings.LastIndexAny(beside, `/\`); i >= 0 {
		return beside[:i+1] + name
	}
	return name
}

// journeyOverlay is the party's hex and trail, for serve.
func journeyOverlay(path string) (string, []string, error) {
	s, err := journey.Load(path)
	if err != nil {
		return "", nil, err
	}
	return s.Hex, s.Trail, nil
}
