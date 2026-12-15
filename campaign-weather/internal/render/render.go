// Package render writes a rolled stretch of weather as a Markdown or text
// log, JSON, or a sparkline strip.
package render

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/campaign-weather/internal/fantasy"
	"github.com/amoore877/public-projects/campaign-weather/internal/model"
)

// Units is metric or imperial.
type Units string

// Unit systems.
const (
	Metric   Units = "metric"
	Imperial Units = "imperial"
)

// Temp formats a °C value.
func (u Units) Temp(c float64) string {
	if u == Imperial {
		return fmt.Sprintf("%.0f°F", c*9/5+32)
	}
	return fmt.Sprintf("%.0f°C", c)
}

// Precip formats mm of liquid.
func (u Units) Precip(mm float64) string {
	if u == Imperial {
		return fmt.Sprintf("%.2f in", mm/25.4)
	}
	return fmt.Sprintf("%.1f mm", mm)
}

// Depth formats mm of snow.
func (u Units) Depth(mm float64) string {
	if u == Imperial {
		return fmt.Sprintf("%.1f in", mm/25.4)
	}
	return fmt.Sprintf("%.0f cm", mm/10)
}

// Calendar names in-world months; month i is the real month i. Year 0
// leaves the year out of dates.
type Calendar struct {
	Months [12]string
	Year   int
}

// Entry is one day ready to print.
type Entry struct {
	Day    model.Day      `json:"weather"`
	Date   string         `json:"date"`
	Report fantasy.Report `json:"report"`
}

// Build pairs days with in-world dates and fantasy reports.
func Build(days []model.Day, cal Calendar, seed uint64) []Entry {
	out := make([]Entry, len(days))
	year := cal.Year
	prevWet := false
	for i, d := range days {
		if i > 0 && d.Month == 1 && d.Date == 1 {
			year++
		}
		name := cal.Months[d.Month-1]
		if name == "" {
			name = model.MonthNames[d.Month-1]
		}
		date := fmt.Sprintf("%d %s", d.Date, name)
		if cal.Year != 0 {
			date += " " + strconv.Itoa(year)
		}
		out[i] = Entry{Day: d, Date: date,
			Report: fantasy.Describe(d, seed, prevWet)}
		prevWet = d.Wet()
	}
	return out
}

// Header describes the roll above the log.
type Header struct {
	Title     string   // e.g. "Weather for the north coast"
	Lines     []string // station, offsets, seed
	Reproduce string   // the command that makes the same roll again
}

func precipText(u Units, d model.Day) string {
	if !d.Wet() {
		return "—"
	}
	s := u.Precip(d.Precip)
	if d.Snowfall > 0 {
		s += fmt.Sprintf(" (%s snow)", u.Depth(d.Snowfall))
	}
	return s
}

// Markdown writes a table plus a notes list for days with effects.
func Markdown(w io.Writer, h Header, es []Entry, u Units) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", h.Title)
	for _, l := range h.Lines {
		fmt.Fprintf(&b, "- %s\n", l)
	}
	b.WriteString("\n| Day | Date | High / Low | Precip | Snow on ground | Weather | Travel |\n")
	b.WriteString("|---:|---|---|---|---|---|---|\n")
	for _, e := range es {
		d := e.Day
		ground := "—"
		if d.SnowDepth > 0 {
			ground = u.Depth(d.SnowDepth)
		}
		fmt.Fprintf(&b, "| %d | %s | %s / %s | %s | %s | %s | %s |\n", d.N, e.Date,
			u.Temp(d.TMax), u.Temp(d.TMin), precipText(u, d), ground, e.Report.Title(), e.Report.Pace)
	}
	b.WriteString("\n## Day by day\n\n")
	for _, e := range es {
		fmt.Fprintf(&b, "**Day %d, %s.** %s\n", e.Day.N, e.Date, e.Report.Flavour)
		for _, x := range e.Report.Effects {
			fmt.Fprintf(&b, "- %s\n", x)
		}
		b.WriteString("\n")
	}
	if h.Reproduce != "" {
		fmt.Fprintf(&b, "Roll again: `%s`\n", h.Reproduce)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Text writes a plain log, one block per day.
func Text(w io.Writer, h Header, es []Entry, u Units) error {
	var b strings.Builder
	b.WriteString(h.Title + "\n")
	for _, l := range h.Lines {
		b.WriteString("  " + l + "\n")
	}
	b.WriteString("\n")
	for _, e := range es {
		d := e.Day
		line := fmt.Sprintf("Day %d · %s · %s/%s", d.N, e.Date, u.Temp(d.TMax), u.Temp(d.TMin))
		if d.Wet() {
			line += " · " + precipText(u, d)
		}
		if d.SnowDepth > 0 {
			line += " · " + u.Depth(d.SnowDepth) + " on the ground"
		}
		fmt.Fprintf(&b, "%s\n  %s · %s\n  %s\n", line, e.Report.Title(), e.Report.Pace, e.Report.Flavour)
		for _, x := range e.Report.Effects {
			fmt.Fprintf(&b, "  - %s\n", x)
		}
		b.WriteString("\n")
	}
	if h.Reproduce != "" {
		b.WriteString(h.Reproduce + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// JSONDoc is the JSON output.
type JSONDoc struct {
	Title     string   `json:"title"`
	Notes     []string `json:"notes"`
	Reproduce string   `json:"reproduce"`
	Days      []Entry  `json:"days"`
}

// JSON writes the entries as one indented document. Values stay in metric.
func JSON(w io.Writer, h Header, es []Entry) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(JSONDoc{Title: h.Title, Notes: h.Lines, Reproduce: h.Reproduce, Days: es})
}

var (
	blocks = []rune("▁▂▃▄▅▆▇█")
	ascii  = []rune(" .:-=+*#")
)

// spark maps values onto the ramp between lo and hi.
func spark(vals []float64, lo, hi float64, ramp []rune) string {
	var b strings.Builder
	for _, v := range vals {
		i := 0
		if hi > lo {
			i = int(math.Round((v - lo) / (hi - lo) * float64(len(ramp)-1)))
		}
		i = max(0, min(len(ramp)-1, i))
		b.WriteRune(ramp[i])
	}
	return b.String()
}

func minMax(xs ...[]float64) (float64, float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range xs {
		for _, v := range s {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	return lo, hi
}

// Spark writes a compact strip: highs, lows and precipitation as
// sparklines, a weather icon per day, and a legend. Rows wrap every 60 days.
func Spark(w io.Writer, h Header, es []Entry, u Units, asciiOnly bool) error {
	ramp := blocks
	if asciiOnly {
		ramp = ascii
	}
	var b strings.Builder
	b.WriteString(h.Title + "\n")
	for _, l := range h.Lines {
		b.WriteString("  " + l + "\n")
	}
	const width = 60
	for start := 0; start < len(es); start += width {
		chunk := es[start:min(len(es), start+width)]
		var hi, lo, pr []float64
		var icons strings.Builder
		for _, e := range chunk {
			hi = append(hi, e.Day.TMax)
			lo = append(lo, e.Day.TMin)
			pr = append(pr, e.Day.Precip)
			icons.WriteByte(e.Report.Icon)
		}
		tlo, thi := minMax(hi, lo)
		_, phi := minMax(pr)
		var precip string
		if phi <= 0 {
			precip = strings.Repeat(string(ramp[0]), len(pr))
		} else {
			// Dry days sit on the floor; any rain shows at least one step up.
			var pb strings.Builder
			for _, p := range pr {
				switch {
				case p <= 0:
					pb.WriteRune(ramp[0])
				default:
					i := 1 + int(math.Round(p/phi*float64(len(ramp)-2)))
					pb.WriteRune(ramp[min(len(ramp)-1, i)])
				}
			}
			precip = pb.String()
		}
		fmt.Fprintf(&b, "\n%s → %s\n", chunk[0].Date, chunk[len(chunk)-1].Date)
		fmt.Fprintf(&b, "  high   %s  %s..%s\n", spark(hi, tlo, thi, ramp), u.Temp(tlo), u.Temp(thi))
		fmt.Fprintf(&b, "  low    %s\n", spark(lo, tlo, thi, ramp))
		fmt.Fprintf(&b, "  precip %s  max %s\n", precip, u.Precip(phi))
		fmt.Fprintf(&b, "  sky    %s\n", icons.String())
	}
	b.WriteString("\n  sky: . fair   o cloud  ' drizzle  , rain  ; heavy rain  ! downpour  T storm  t dry thunder\n")
	b.WriteString("       * snow  # heavy snow/blizzard  % sleet  = fog  ~ gale  d haze  D dust storm\n")
	if h.Reproduce != "" {
		b.WriteString("\n" + h.Reproduce + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
