package model

import (
	"math"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
)

// MonthStats summarises one calendar month of a record.
type MonthStats struct {
	Days         int     `json:"days"`
	TMax         float64 `json:"tmax_c"`
	TMin         float64 `json:"tmin_c"`
	WetFrac      float64 `json:"wet_fraction"`
	PrecipPerDay float64 `json:"precip_mm_per_day"`
	SnowFrac     float64 `json:"snow_day_fraction"` // of days with snowfall reported
}

// SpellStats are mean run lengths in days for one season.
type SpellStats struct {
	Label string  `json:"season"`
	Wet   float64 `json:"mean_wet_spell"`
	Dry   float64 `json:"mean_dry_spell"`
	NWet  int     `json:"wet_spells"`
	NDry  int     `json:"dry_spells"`
}

// Stats is a record summarised by calendar month, with spell lengths by
// season (spells are too few, and run across month ends, to compare monthly).
type Stats struct {
	Months  [12]MonthStats `json:"months"`
	Seasons [4]SpellStats  `json:"seasons"`
}

// SeasonNames are the meteorological seasons, starting with December.
var SeasonNames = [4]string{"Dec-Feb", "Mar-May", "Jun-Aug", "Sep-Nov"}

func season(month int) int { return (month % 12) / 3 }

// rec is the common shape of observed and generated days.
type rec struct {
	month      int  // 1–12
	gap        bool // a missing day comes before this one
	hasP, hasS bool
	wet, snow  bool
	precip     float64
	tmax, tmin float64
	hasX, hasN bool
}

// minSnowMonth is the fewest snowfall reports a month needs to be compared.
const minSnowMonth = 150

func div(a float64, n int) float64 {
	if n == 0 {
		return math.NaN()
	}
	return a / float64(n)
}

func summarise(rs []rec) Stats {
	type acc struct {
		n, nx, nn, ns, wet, snow int
		sx, sn, sp               float64
	}
	var a [12]acc
	for _, r := range rs {
		x := &a[r.month-1]
		if r.hasX {
			x.sx += r.tmax
			x.nx++
		}
		if r.hasN {
			x.sn += r.tmin
			x.nn++
		}
		if !r.hasP {
			continue
		}
		x.n++
		x.sp += r.precip
		x.wet += b2i(r.wet)
		if r.hasS {
			x.ns++
			x.snow += b2i(r.wet && r.snow)
		}
	}
	var s Stats
	for i, x := range a {
		s.Months[i] = MonthStats{Days: x.n, TMax: div(x.sx, x.nx), TMin: div(x.sn, x.nn),
			WetFrac: div(float64(x.wet), x.n), PrecipPerDay: div(x.sp, x.n),
			SnowFrac: div(float64(x.snow), x.ns)}
		if x.ns < minSnowMonth {
			s.Months[i].SnowFrac = math.NaN()
		}
	}

	// Spells: runs of wet or dry days, credited to the season they start in.
	// Runs touching a gap or either end of the record are dropped.
	var tot [4][2]int
	for i := 0; i < len(rs); {
		if !rs[i].hasP {
			i++
			continue
		}
		j := i
		for j+1 < len(rs) && rs[j+1].hasP && !rs[j+1].gap && rs[j+1].wet == rs[i].wet {
			j++
		}
		leftOK := i > 0 && rs[i-1].hasP && !rs[i].gap
		rightOK := j+1 < len(rs) && rs[j+1].hasP && !rs[j+1].gap
		if leftOK && rightOK {
			k := season(rs[i].month)
			if rs[i].wet {
				s.Seasons[k].NWet++
				tot[k][1] += j - i + 1
			} else {
				s.Seasons[k].NDry++
				tot[k][0] += j - i + 1
			}
		}
		i = j + 1
	}
	for k := range s.Seasons {
		se := &s.Seasons[k]
		se.Label = SeasonNames[k]
		se.Dry = div(float64(tot[k][0]), se.NDry)
		se.Wet = div(float64(tot[k][1]), se.NWet)
	}
	return s
}

// Observed summarises station days within the model's window.
func (m *Model) Observed(all []ghcn.Obs) Stats {
	obs := Window(all, m.FirstYear, m.LastYear)
	rs := make([]rec, len(obs))
	for i, o := range obs {
		rs[i] = rec{month: int(o.Date.Month()), hasP: o.HasPrcp, hasS: o.HasSnow,
			wet: wetObs(o, m.WetThreshold), snow: o.HasSnow && o.Snow > 0, precip: o.Prcp,
			tmax: o.TMax, tmin: o.TMin, hasX: o.HasTMax, hasN: o.HasTMin}
		rs[i].gap = i > 0 && !nextDay(obs[i-1].Date, o.Date)
	}
	return summarise(rs)
}

// Simulated summarises generated days.
func Simulated(days []Day) Stats {
	rs := make([]rec, len(days))
	for i, d := range days {
		rs[i] = rec{month: d.Month, hasP: true, hasS: true, wet: d.Wet(), snow: d.Snowfall > 0,
			precip: d.Precip, tmax: d.TMax, tmin: d.TMin, hasX: true, hasN: true}
	}
	return summarise(rs)
}

// Check is one compared statistic.
type Check struct {
	Period    string  `json:"period"` // month or season
	Name      string  `json:"name"`
	Observed  float64 `json:"observed"`
	Generated float64 `json:"generated"`
	Tolerance float64 `json:"tolerance"`
	OK        bool    `json:"ok"`
}

// Compare lines up observed and generated statistics with tolerances: 1 °C
// for temperatures, 0.04 for day fractions, 15 % (at least 0.2 mm) for
// precipitation and 25 % (at least half a day) for seasonal spell lengths.
// A season's spell check needs at least 10 observed spells.
func Compare(obs, gen Stats) []Check {
	var out []Check
	add := func(period, name string, o, g, tol float64) {
		if math.IsNaN(o) {
			return
		}
		out = append(out, Check{Period: period, Name: name, Observed: o, Generated: g, Tolerance: tol,
			OK: !math.IsNaN(g) && math.Abs(o-g) <= tol})
	}
	for i := range 12 {
		o, g := obs.Months[i], gen.Months[i]
		p := MonthNames[i][:3]
		add(p, "tmax", o.TMax, g.TMax, 1)
		add(p, "tmin", o.TMin, g.TMin, 1)
		add(p, "wet_fraction", o.WetFrac, g.WetFrac, 0.04)
		add(p, "precip_per_day", o.PrecipPerDay, g.PrecipPerDay, math.Max(0.2, 0.15*o.PrecipPerDay))
		add(p, "snow_fraction", o.SnowFrac, g.SnowFrac, 0.04)
	}
	for k := range 4 {
		o, g := obs.Seasons[k], gen.Seasons[k]
		if o.NWet >= 10 {
			add(o.Label, "wet_spell", o.Wet, g.Wet, math.Max(0.5, 0.25*o.Wet))
		}
		if o.NDry >= 10 {
			add(o.Label, "dry_spell", o.Dry, g.Dry, math.Max(0.5, 0.25*o.Dry))
		}
	}
	return out
}
