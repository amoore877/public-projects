// Package model fits a stochastic daily weather generator to a station's
// GHCN-Daily history and rolls seeded weather from it.
package model

import (
	"encoding/json"
	"fmt"
	"io"
	"math"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
)

// Version is the model file format version.
const Version = 1

// MonthDays is a non-leap year; generated calendars never have 29 February.
var MonthDays = [12]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// MonthNames are the real month names, used when no in-world names are set.
var MonthNames = [12]string{"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

// Rate is a daily chance split by whether the day is wet.
type Rate struct {
	Dry float64 `json:"dry"`
	Wet float64 `json:"wet"`
}

// Get returns the rate for a wet or dry day.
func (r Rate) Get(wet bool) float64 {
	if wet {
		return r.Wet
	}
	return r.Dry
}

// Month holds the fitted parameters for one calendar month.
type Month struct {
	Days int `json:"days"` // observed days with precipitation used

	PWetAfterDry float64 `json:"p_wet_after_dry"`
	PWetAfterWet float64 `json:"p_wet_after_wet"`
	// Amounts are wet-day precipitation quantiles (mm) at 0, 2.5, …, 100 %.
	Amounts []float64 `json:"amounts_mm"`

	TMaxDry float64 `json:"tmax_dry"`
	TMaxWet float64 `json:"tmax_wet"`
	TMinDry float64 `json:"tmin_dry"`
	TMinWet float64 `json:"tmin_wet"`
	TMaxSD  float64 `json:"tmax_sd"`
	TMinSD  float64 `json:"tmin_sd"`

	Fog      Rate `json:"fog"`
	Thunder  Rate `json:"thunder"`
	Hail     Rate `json:"hail"`
	HighWind Rate `json:"high_wind"`
	Dust     Rate `json:"dust"`

	SnowDepthStart float64 `json:"snow_depth_start_mm"`
}

// WetFraction is the long-run share of wet days the month's chain implies.
func (m Month) WetFraction() float64 {
	return stationary(m.PWetAfterDry, m.PWetAfterWet)
}

func stationary(p01, p11 float64) float64 {
	if p01 <= 0 {
		return 0
	}
	d := 1 - p11 + p01
	if d <= 0 {
		return 1
	}
	return p01 / d
}

// Snow holds the rain/snow split.
type Snow struct {
	FromData bool `json:"from_data"`
	// BinLow is the TMax (°C) of the first bin; bins are 1 °C wide.
	BinLow float64   `json:"bin_low_c"`
	P      []float64 `json:"p_snow_given_wet"`
	Ratio  float64   `json:"snow_to_liquid"`
}

// Model is a fitted station.
type Model struct {
	Version      int          `json:"version"`
	Station      ghcn.Station `json:"station"`
	FirstYear    int          `json:"first_year"`
	LastYear     int          `json:"last_year"`
	WetThreshold float64      `json:"wet_threshold_mm"`
	Months       [12]Month    `json:"months"`

	TMaxLag1  float64 `json:"tmax_lag1"`
	TMinLag1  float64 `json:"tmin_lag1"`
	MaxMinCor float64 `json:"tmax_tmin_corr"`

	Snow     Snow `json:"snow"`
	HasFlags bool `json:"has_weather_types"`
}

// Write encodes the model as indented JSON.
func (m *Model) Write(w io.Writer) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(m)
}

// Read decodes a model and checks it is usable.
func Read(r io.Reader) (*Model, error) {
	var m Model
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return nil, fmt.Errorf("model: %v", err)
	}
	if m.Version != Version {
		return nil, fmt.Errorf("model: version %d, want %d (fit it again)", m.Version, Version)
	}
	for i, mo := range m.Months {
		if len(mo.Amounts) < 2 {
			return nil, fmt.Errorf("model: %s has %d amount quantiles, want at least 2", MonthNames[i], len(mo.Amounts))
		}
	}
	return &m, nil
}

// dayOfYear is 0-based in a non-leap year.
func dayOfYear(month, day int) int {
	n := 0
	for i := 0; i < month-1; i++ {
		n += MonthDays[i]
	}
	if day > MonthDays[month-1] {
		day = MonthDays[month-1]
	}
	return n + day - 1
}

var monthMid [12]float64

func init() {
	n := 0.0
	for i, d := range MonthDays {
		monthMid[i] = n + float64(d)/2 - 0.5
		n += float64(d)
	}
}

// interp smooths monthly values into a day-of-year curve by linear
// interpolation between month midpoints, wrapping December to January.
func interp(v *[12]float64, doy int) float64 {
	x := float64(doy)
	for i := 0; i < 12; i++ {
		j := (i + 1) % 12
		a, b := monthMid[i], monthMid[j]
		if j == 0 {
			b += 365
		}
		xx := x
		if xx < a {
			xx += 365
		}
		if xx >= a && xx < b {
			t := (xx - a) / (b - a)
			return v[i]*(1-t) + v[j]*t
		}
	}
	return v[0] // unreachable for doy in [0,365)
}

// knots adjusts monthly targets so that the interpolated curve averages to
// each target over its month (plain interpolation flattens peaks).
func knots(target [12]float64) [12]float64 {
	k := target
	for it := 0; it < 6; it++ {
		doy := 0
		for i := 0; i < 12; i++ {
			s := 0.0
			for d := 0; d < MonthDays[i]; d++ {
				s += interp(&k, doy)
				doy++
			}
			k[i] += target[i] - s/float64(MonthDays[i])
		}
	}
	return k
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }
