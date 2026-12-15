package model

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// Precipitation kinds.
const (
	KindNone  = ""
	KindRain  = "rain"
	KindSnow  = "snow"
	KindSleet = "sleet"
)

// Offsets shift the climate for a fantasy place.
type Offsets struct {
	Warmer float64 // °C added to every temperature
	Wetter float64 // fractional change in total precipitation, e.g. 0.2
}

// Options control a roll.
type Options struct {
	Seed       uint64
	StartMonth int // 1–12
	StartDay   int // 1–month length
	Days       int
	Offsets    Offsets
}

// Day is one generated day.
type Day struct {
	N         int     `json:"n"` // 1-based day of the roll
	Month     int     `json:"month"`
	Date      int     `json:"date"`
	TMax      float64 `json:"tmax_c"`
	TMin      float64 `json:"tmin_c"`
	Precip    float64 `json:"precip_mm"`
	Kind      string  `json:"kind,omitempty"`
	Snowfall  float64 `json:"snowfall_mm,omitempty"`
	SnowDepth float64 `json:"snow_depth_mm,omitempty"`
	Fog       bool    `json:"fog,omitempty"`
	Thunder   bool    `json:"thunder,omitempty"`
	Hail      bool    `json:"hail,omitempty"`
	HighWind  bool    `json:"high_wind,omitempty"`
	Dust      bool    `json:"dust,omitempty"`
}

// Wet reports whether the day had measurable precipitation.
func (d Day) Wet() bool { return d.Precip > 0 }

// Validate checks roll options.
func (o Options) Validate() error {
	if o.StartMonth < 1 || o.StartMonth > 12 {
		return fmt.Errorf("start month %d: want 1–12", o.StartMonth)
	}
	if o.StartDay < 1 || o.StartDay > MonthDays[o.StartMonth-1] {
		return fmt.Errorf("start day %d: %s has %d days", o.StartDay, MonthNames[o.StartMonth-1], MonthDays[o.StartMonth-1])
	}
	if o.Days < 1 {
		return fmt.Errorf("days %d: want at least 1", o.Days)
	}
	if o.Offsets.Wetter < -1 {
		return fmt.Errorf("wetter %.0f%%: can't remove more than all the rain", o.Offsets.Wetter*100)
	}
	return nil
}

// adjusted is one month's occurrence chain and amount factor after offsets.
type adjusted struct{ p01, p11, factor float64 }

// wetten applies a total-precipitation change: half (on a log scale) goes to
// how often it is wet, keeping wet-spell persistence, and the rest to how
// much falls, so the total changes by exactly 1+w.
func wetten(mo Month, w float64) adjusted {
	p01, p11 := mo.PWetAfterDry, mo.PWetAfterWet
	if w == 0 {
		return adjusted{p01, p11, 1}
	}
	pi := stationary(p01, p11)
	if pi == 0 || w <= -1 {
		return adjusted{0, 0, 1 + w}
	}
	p11 = math.Min(p11, 0.98)
	target := math.Min(pi*math.Sqrt(1+w), 0.95)
	n01 := target * (1 - p11) / (1 - target)
	if n01 > 1 {
		n01 = 1
		p11 = 1 - (1-target)/target
	}
	return adjusted{n01, p11, (1 + w) * pi / target}
}

func sample(q []float64, u float64) float64 {
	pos := u * float64(len(q)-1)
	i := int(pos)
	if i >= len(q)-1 {
		return q[len(q)-1]
	}
	t := pos - float64(i)
	return q[i]*(1-t) + q[i+1]*t
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// Generate rolls o.Days of weather. The same model and options always give
// the same days.
func (m *Model) Generate(o Options) ([]Day, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9e3779b97f4a7c15))
	k := m.curves()
	var adj [12]adjusted
	for i, mo := range m.Months {
		adj[i] = wetten(mo, o.Offsets.Wetter)
	}
	month, date := o.StartMonth, o.StartDay
	first := adj[month-1]
	wet := rng.Float64() < stationary(first.p01, first.p11)
	zx, zn := rng.NormFloat64(), rng.NormFloat64()
	depth := m.Months[month-1].SnowDepthStart * clamp(1-o.Offsets.Warmer/5, 0, 2)

	ax, an, c := m.TMaxLag1, m.TMinLag1, m.MaxMinCor
	days := make([]Day, 0, o.Days)
	for n := 1; n <= o.Days; n++ {
		mo := m.Months[month-1]
		a := adj[month-1]
		// Fixed draws per day keep the stream aligned across offsets.
		uWet, uAmt, uSnow := rng.Float64(), rng.Float64(), rng.Float64()
		e1, e2 := rng.NormFloat64(), rng.NormFloat64()
		uFog, uThu, uHail, uWind, uDust := rng.Float64(), rng.Float64(), rng.Float64(), rng.Float64(), rng.Float64()

		p := a.p01
		if wet {
			p = a.p11
		}
		wet = uWet < p
		d := Day{N: n, Month: month, Date: date}

		zx = ax*zx + math.Sqrt(1-ax*ax)*e1
		zn = an*zn + math.Sqrt(1-an*an)*(c*e1+math.Sqrt(1-c*c)*e2)
		doy := dayOfYear(month, date)
		mx, mn := interp(&k.maxDry, doy), interp(&k.minDry, doy)
		if wet {
			mx, mn = interp(&k.maxWet, doy), interp(&k.minWet, doy)
		}
		tmax := mx + o.Offsets.Warmer + zx*interp(&k.sdMax, doy)
		tmin := mn + o.Offsets.Warmer + zn*interp(&k.sdMin, doy)
		if tmin > tmax-0.5 {
			tmax, tmin = (tmax+tmin)/2+0.25, (tmax+tmin)/2-0.25
		}
		d.TMax, d.TMin = round1(tmax), round1(tmin)

		var rain float64
		if wet {
			d.Precip = math.Max(0.1, round1(sample(mo.Amounts, uAmt)*a.factor))
			d.Kind = KindRain
			rain = d.Precip
			if uSnow < m.Snow.SnowChance(tmax) {
				d.Kind = KindSnow
				d.Snowfall = d.Precip * m.Snow.Ratio
				rain = 0
				if tmax > 1 {
					d.Kind = KindSleet
					d.Snowfall /= 2
					rain = d.Precip / 2
				}
				d.Snowfall = math.Round(d.Snowfall)
			}
		}
		// Snow on the ground: new snow, then settling, melt and rain.
		depth += d.Snowfall
		if depth > 0 {
			tmean := (tmax + tmin) / 2
			depth = depth*0.97 - 12*math.Max(0, tmean) - 2*rain
			depth = math.Max(0, depth)
		}
		d.SnowDepth = math.Round(depth)

		d.Fog = uFog < mo.Fog.Get(wet)
		d.Thunder = uThu < mo.Thunder.Get(wet)
		d.Hail = uHail < mo.Hail.Get(wet)
		d.HighWind = uWind < mo.HighWind.Get(wet)
		d.Dust = uDust < mo.Dust.Get(wet)
		days = append(days, d)

		date++
		if date > MonthDays[month-1] {
			date = 1
			month = month%12 + 1
		}
	}
	return days, nil
}
