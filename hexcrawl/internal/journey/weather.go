package journey

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
)

// Weather is one day's weather as the journey uses it.
type Weather struct {
	Date     string   `json:"date,omitempty"` // the source's in-world date
	Headline string   `json:"headline"`       // Fair, Rain, Blizzard...
	Temp     string   `json:"temperature"`    // mild, cool, frosty dawn...
	HighC    *float64 `json:"high_c,omitempty"`
	LowC     *float64 `json:"low_c,omitempty"`
	Pace     float64  `json:"pace"` // travel speed multiplier: 1, 0.75, 0.5 or 0 (shelter)
	Flavour  string   `json:"flavour,omitempty"`
	Effects  []string `json:"effects,omitempty"`
	Source   string   `json:"source"` // "campaign-weather" or "rolled"
}

// Title is "Headline, temperature".
func (w Weather) Title() string {
	if w.Temp == "" {
		return w.Headline
	}
	return w.Headline + ", " + w.Temp
}

// Hot reports whether the day calls for double water.
func (w Weather) Hot() bool {
	if strings.HasPrefix(w.Temp, "hot") || strings.HasPrefix(w.Temp, "scorching") {
		return true
	}
	if w.Source == "campaign-weather" && w.Temp != "" {
		return false
	}
	return w.HighC != nil && *w.HighC >= 32
}

// PaceText describes a pace multiplier the way campaign-weather does.
func PaceText(p float64) string {
	switch {
	case p >= 1:
		return "normal pace"
	case p >= 0.75:
		return "slowed (3/4 pace)"
	case p >= 0.5:
		return "half pace"
	default:
		return "shelter: no safe travel"
	}
}

// paceFromText reads campaign-weather's travel column.
func paceFromText(s string) (float64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(s, "normal"):
		return 1, nil
	case strings.Contains(s, "3/4"):
		return 0.75, nil
	case strings.HasPrefix(s, "half"):
		return 0.5, nil
	case strings.HasPrefix(s, "shelter"):
		return 0, nil
	}
	return 0, fmt.Errorf("travel %q: want normal pace, slowed (3/4 pace), half pace or shelter", s)
}

// ParseCampaignWeather reads a log written by campaign-weather's roll
// command, in any of its formats except the sparkline strip: JSON
// (--format json), the Markdown table and notes (the default), or plain
// text (--format text). Days come back in order.
func ParseCampaignWeather(data []byte) ([]Weather, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	trim := strings.TrimSpace(text)
	var days []Weather
	var err error
	switch {
	case strings.HasPrefix(trim, "{") && strings.HasSuffix(trim, "}"):
		days, err = parseJSON([]byte(trim))
	case strings.Contains(text, "| Day | Date |"):
		days, err = parseMarkdown(text)
	case textDay.MatchString(text):
		days, err = parseText(text)
	default:
		return nil, errors.New("not a campaign-weather log: no JSON, Markdown table or \"Day N · date\" lines (the spark format can't be read)")
	}
	if err != nil {
		return nil, err
	}
	if len(days) == 0 {
		return nil, errors.New("campaign-weather log has no days")
	}
	return days, nil
}

func parseJSON(data []byte) ([]Weather, error) {
	var doc struct {
		Days []struct {
			Date    string `json:"date"`
			Weather struct {
				TMax *float64 `json:"tmax_c"`
				TMin *float64 `json:"tmin_c"`
			} `json:"weather"`
			Report struct {
				Headline string   `json:"headline"`
				Temp     string   `json:"temperature"`
				Flavour  string   `json:"flavour"`
				Effects  []string `json:"effects"`
				Pace     *float64 `json:"pace"`
			} `json:"report"`
		} `json:"days"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("campaign-weather JSON: %v", err)
	}
	var out []Weather
	for k, d := range doc.Days {
		if d.Report.Headline == "" || d.Report.Pace == nil {
			return nil, fmt.Errorf("campaign-weather JSON day %d: no report headline or pace", k+1)
		}
		out = append(out, Weather{Date: d.Date, Headline: d.Report.Headline, Temp: d.Report.Temp,
			HighC: d.Weather.TMax, LowC: d.Weather.TMin, Pace: *d.Report.Pace, Flavour: d.Report.Flavour,
			Effects: d.Report.Effects, Source: "campaign-weather"})
	}
	return out, nil
}

var (
	tempRe  = regexp.MustCompile(`(-?\d+(?:\.\d+)?)°([CF])`)
	textDay = regexp.MustCompile(`(?m)^Day (\d+) · ([^·\n]+) · `)
	mdNote  = regexp.MustCompile(`^\*\*Day (\d+), (.+?)\.\*\* ?(.*)$`)
)

// temps reads "8°C / 1°C" or "46°F/34°F" into °C.
func temps(s string) (hi, lo *float64) {
	m := tempRe.FindAllStringSubmatch(s, 2)
	conv := func(x []string) *float64 {
		v, _ := strconv.ParseFloat(x[1], 64)
		if x[2] == "F" {
			v = (v - 32) * 5 / 9
		}
		v = float64(int(v*10+0.5*sign(v))) / 10
		return &v
	}
	if len(m) == 2 {
		return conv(m[0]), conv(m[1])
	}
	return nil, nil
}

func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

// splitTitle splits "Downpour, cool, frosty dawn" at the first comma.
func splitTitle(s string) (string, string) {
	h, t, _ := strings.Cut(strings.TrimSpace(s), ", ")
	return h, t
}

func parseMarkdown(text string) ([]Weather, error) {
	var out []Weather
	byDay := map[int]int{}
	inTable := false
	cur := -1
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, "| Day | Date |") {
			inTable = true
			byDay = map[int]int{}
			cur = -1
			continue
		}
		if inTable {
			if strings.HasPrefix(ln, "|") {
				cells := strings.Split(strings.Trim(ln, "|"), "|")
				if len(cells) < 7 || strings.HasPrefix(strings.TrimSpace(cells[0]), "-") {
					continue
				}
				for i := range cells {
					cells[i] = strings.TrimSpace(cells[i])
				}
				n, err := strconv.Atoi(cells[0])
				if err != nil {
					return nil, fmt.Errorf("campaign-weather table: day %q isn't a number", cells[0])
				}
				pace, err := paceFromText(cells[6])
				if err != nil {
					return nil, fmt.Errorf("campaign-weather table day %d: %v", n, err)
				}
				h, t := splitTitle(cells[5])
				hi, lo := temps(cells[2])
				byDay[n] = len(out)
				out = append(out, Weather{Date: cells[1], Headline: h, Temp: t, HighC: hi, LowC: lo, Pace: pace, Source: "campaign-weather"})
				continue
			}
			if len(byDay) > 0 {
				inTable = false
			} else {
				continue
			}
		}
		// The notes: "**Day 10, 10 November.** flavour" then "- effect" lines.
		if m := mdNote.FindStringSubmatch(ln); m != nil {
			n, _ := strconv.Atoi(m[1])
			k, ok := byDay[n]
			if !ok {
				cur = -1
				continue
			}
			cur = k
			out[k].Flavour = m[3]
			continue
		}
		if cur >= 0 && strings.HasPrefix(ln, "- ") {
			out[cur].Effects = append(out[cur].Effects, strings.TrimPrefix(ln, "- "))
			continue
		}
		if strings.TrimSpace(ln) == "" {
			continue
		}
		cur = -1
	}
	return out, nil
}

func parseText(text string) ([]Weather, error) {
	var out []Weather
	lines := strings.Split(text, "\n")
	for k := 0; k < len(lines); k++ {
		ln := lines[k]
		m := textDay.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if k+1 >= len(lines) {
			return nil, fmt.Errorf("campaign-weather text day %d: no weather line", n)
		}
		title, travel, ok := strings.Cut(strings.TrimSpace(lines[k+1]), " · ")
		if !ok {
			return nil, fmt.Errorf("campaign-weather text day %d: want \"Headline, temperature · pace\", got %q", n, lines[k+1])
		}
		pace, err := paceFromText(travel)
		if err != nil {
			return nil, fmt.Errorf("campaign-weather text day %d: %v", n, err)
		}
		h, t := splitTitle(title)
		hi, lo := temps(ln)
		w := Weather{Date: strings.TrimSpace(m[2]), Headline: h, Temp: t, HighC: hi, LowC: lo, Pace: pace, Source: "campaign-weather"}
		k++
		if k+1 < len(lines) && strings.HasPrefix(lines[k+1], "  ") && !strings.HasPrefix(lines[k+1], "  - ") {
			k++
			w.Flavour = strings.TrimSpace(lines[k])
		}
		for k+1 < len(lines) && strings.HasPrefix(lines[k+1], "  - ") {
			k++
			w.Effects = append(w.Effects, strings.TrimPrefix(lines[k], "  - "))
		}
		out = append(out, w)
	}
	return out, nil
}

// rolled weather: a small table by the hex's temperature, for journeys
// without a campaign-weather log.
type rollRow struct {
	weight   int
	headline string
	pace     float64
	flavour  string
}

var (
	coldRows = []rollRow{
		{28, "Fair", 1, "Thin winter sun and a hard, bright sky."},
		{20, "Overcast", 1, "Low grey cloud sits on the hills all day."},
		{10, "Gale", 0.75, "A bitter wind pushes against every step."},
		{20, "Snow", 0.75, "Steady snow fills the tracks behind you."},
		{10, "Heavy snow", 0.5, "Snow falls thick and fast; drifts pile against every rise."},
		{7, "Fog", 0.75, "Freezing fog hides everything beyond a stone's throw."},
		{5, "Blizzard", 0, "A howling white-out: no one travels in this."},
	}
	mildRows = []rollRow{
		{38, "Fair", 1, "A fine day for the road."},
		{20, "Overcast", 1, "Grey skies, but dry underfoot."},
		{8, "Gale", 0.75, "A strong wind tugs at cloaks and bends the trees."},
		{15, "Rain", 1, "Steady rain soaks through everything by noon."},
		{7, "Heavy rain", 0.75, "Heavy rain turns tracks to mud and streams to torrents."},
		{7, "Fog", 0.75, "Thick fog until midday; landmarks loom up late."},
		{5, "Thunderstorm", 0.5, "Thunder rolls in by afternoon and lightning walks the ridges."},
	}
	warmRows = []rollRow{
		{40, "Fair", 1, "Clear skies and a long, bright day."},
		{12, "Overcast", 1, "A hazy, heavy sky that never quite rains."},
		{18, "Fair", 1, "Blazing sun from dawn; every shadow is welcome."},
		{12, "Rain", 1, "A warm downpour comes and goes."},
		{10, "Thunderstorm", 0.5, "Towering clouds break into a violent storm."},
		{8, "Dust storm", 0.5, "A wall of dust rolls across the land."},
	}
)

// Roll makes a day's weather from the seed, the day number and the
// party's hex temperature (0 frozen .. 1 tropical).
func Roll(seed uint64, day int, temperature float64) Weather {
	rng := rand.New(rand.NewPCG(seed^0x5745415448, uint64(day)))
	rows, temp := mildRows, "mild"
	switch {
	case temperature < 0.3:
		rows, temp = coldRows, "cold"
	case temperature > 0.7:
		rows, temp = warmRows, "warm"
	}
	total := 0
	for _, r := range rows {
		total += r.weight
	}
	pick := rng.IntN(total)
	row := rows[len(rows)-1]
	for k, r := range rows {
		if pick < r.weight {
			row = rows[k]
			if temp == "warm" && k == 2 {
				temp = "hot"
			}
			break
		}
		pick -= r.weight
	}
	return Weather{Headline: row.headline, Temp: temp, Pace: row.pace, Flavour: row.flavour, Source: "rolled"}
}
