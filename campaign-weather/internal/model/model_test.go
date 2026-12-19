package model

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
)

func roll(t *testing.T, m *Model, o Options) []Day {
	t.Helper()
	d, err := m.Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestGenerateDeterministic(t *testing.T) {
	m, _ := fitFixture(t, "USW00025333")
	o := Options{Seed: 42, StartMonth: 11, StartDay: 1, Days: 90}
	a, b := roll(t, m, o), roll(t, m, o)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed, different weather")
	}
	o.Seed = 43
	if reflect.DeepEqual(a, roll(t, m, o)) {
		t.Fatal("different seed, same weather")
	}
	if a[0].Month != 11 || a[0].Date != 1 || a[30].Month != 12 || a[30].Date != 1 || a[61].Month != 1 || a[61].Date != 1 {
		t.Errorf("calendar: %v %v %v", a[0], a[30], a[61])
	}
	for _, d := range a {
		if d.TMin > d.TMax {
			t.Errorf("day %d: low %.1f above high %.1f", d.N, d.TMin, d.TMax)
		}
		if d.Snowfall > 0 && d.Kind != KindSnow && d.Kind != KindSleet {
			t.Errorf("day %d: snowfall with kind %q", d.N, d.Kind)
		}
	}
}

func TestOffsets(t *testing.T) {
	m, _ := fitFixture(t, "USW00025333")
	base := Options{Seed: 9, StartMonth: 1, StartDay: 1, Days: 365 * 30}
	sum := func(days []Day) (tmax, prcp float64, wet int) {
		for _, d := range days {
			tmax += d.TMax
			prcp += d.Precip
			if d.Wet() {
				wet++
			}
		}
		return tmax / float64(len(days)), prcp, wet
	}
	t0, p0, w0 := sum(roll(t, m, base))
	warm := base
	warm.Offsets.Warmer = 5
	t1, _, _ := sum(roll(t, m, warm))
	if math.Abs(t1-t0-5) > 0.3 {
		t.Errorf("--warmer 5: mean high moved %.2f", t1-t0)
	}
	wetter := base
	wetter.Offsets.Wetter = 0.4
	_, p1, w1 := sum(roll(t, m, wetter))
	if r := p1 / p0; math.Abs(r-1.4) > 0.08 {
		t.Errorf("--wetter 40%%: total ratio %.3f", r)
	}
	if w1 <= w0 {
		t.Errorf("--wetter should add wet days: %d -> %d", w0, w1)
	}
	drier := base
	drier.Offsets.Wetter = -1
	if _, p, w := sum(roll(t, m, drier)); p != 0 || w != 0 {
		t.Errorf("--wetter -100%%: %.1f mm on %d days", p, w)
	}
	cold := base
	cold.Offsets.Warmer = -8
	snow := func(days []Day) (n int) {
		for _, d := range days {
			if d.Snowfall > 0 {
				n++
			}
		}
		return
	}
	if snow(roll(t, m, cold)) <= snow(roll(t, m, base)) {
		t.Error("a colder Sitka should snow more")
	}
}

func TestWetten(t *testing.T) {
	mo := Month{PWetAfterDry: 0.5, PWetAfterWet: 0.9}
	a := wetten(mo, 3) // target wet fraction capped at 0.95
	if a.p01 != 1 || math.Abs(stationary(a.p01, a.p11)-0.95) > 1e-9 {
		t.Errorf("capped chain %+v (wet fraction %.3f)", a, stationary(a.p01, a.p11))
	}
	if got := wetten(Month{}, 0.5); got.p01 != 0 || got.factor != 1.5 {
		t.Errorf("never-wet month: %+v", got)
	}
	if stationary(1, 1) != 1 || stationary(0.5, 0.5) != 0.5 {
		t.Error("stationary")
	}
	if stationary(0.5, 1.6) != 1 {
		t.Error("stationary with a degenerate chain")
	}
}

func TestValidateOptions(t *testing.T) {
	m, _ := fitFixture(t, "USW00023183")
	for _, o := range []Options{
		{StartMonth: 0, StartDay: 1, Days: 1},
		{StartMonth: 13, StartDay: 1, Days: 1},
		{StartMonth: 2, StartDay: 29, Days: 1},
		{StartMonth: 2, StartDay: 0, Days: 1},
		{StartMonth: 1, StartDay: 1, Days: 0},
		{StartMonth: 1, StartDay: 1, Days: 1, Offsets: Offsets{Wetter: -1.5}},
	} {
		if _, err := m.Generate(o); err == nil {
			t.Errorf("%+v: no error", o)
		}
	}
}

func TestPhoenixFlavour(t *testing.T) {
	m, _ := fitFixture(t, "USW00023183")
	days := roll(t, m, Options{Seed: 3, StartMonth: 6, StartDay: 1, Days: 365 * 5})
	var hot, dust, thunder int
	for _, d := range days {
		if d.TMax >= 43 {
			hot++
		}
		if d.Dust {
			dust++
		}
		if d.Thunder {
			thunder++
		}
		if d.Snowfall > 0 && d.TMax > 10 {
			t.Errorf("snow at %.1f °C", d.TMax)
		}
	}
	if hot == 0 || dust == 0 || thunder == 0 {
		t.Errorf("Phoenix: %d days over 43 °C, %d dusty, %d thundery", hot, dust, thunder)
	}
}

func TestReadWrite(t *testing.T) {
	m, _ := fitFixture(t, "USW00025333")
	var b bytes.Buffer
	if err := m.Write(&b); err != nil {
		t.Fatal(err)
	}
	m2, err := Read(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m, m2) {
		t.Error("round trip changed the model")
	}
	bad := []string{
		"{",
		`{"version": 99}`,
		`{"version": 1, "surprise": true}`,
		`{"version": 1}`,
	}
	for _, s := range bad {
		if _, err := Read(strings.NewReader(s)); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// synth makes a simple synthetic record: wet every third day, warm summers.
func synth(years int, withTemps bool) []ghcn.Obs {
	var obs []ghcn.Obs
	for t := day(2000, 1, 1); t.Year() < 2000+years; t = t.AddDate(0, 0, 1) {
		o := ghcn.Obs{Date: t, HasPrcp: true}
		if t.YearDay()%3 == 0 {
			o.Prcp = float64(t.YearDay()%7) + 1.5
		}
		if withTemps {
			doy := float64(t.YearDay())
			o.TMax = 10 - 10*math.Cos(2*math.Pi*doy/365)
			o.TMin = o.TMax - 8
			o.HasTMax, o.HasTMin = true, true
		}
		obs = append(obs, o)
	}
	return obs
}

func TestFitEdgeCases(t *testing.T) {
	st := ghcn.Station{ID: "XX000000001"}
	if _, err := Fit(st, nil, FitOptions{}); !errors.Is(err, ErrNoData) {
		t.Errorf("no obs: %v", err)
	}
	if _, err := Fit(st, synth(1, false)[:100], FitOptions{EndYear: 2000}); !errors.Is(err, ErrNoData) {
		t.Errorf("100 days: %v", err)
	}
	// No temperatures, no snow, no weather types: defaults all round.
	m, err := Fit(st, synth(3, false), FitOptions{Years: 5})
	if err != nil {
		t.Fatal(err)
	}
	if m.LastYear != 2002 || m.FirstYear != 2000 || m.HasFlags || m.Snow.FromData || m.Snow.Ratio != 10 {
		t.Errorf("defaults: %d–%d flags %v snow %+v", m.FirstYear, m.LastYear, m.HasFlags, m.Snow)
	}
	if m.Months[0].TMaxSD != 3 {
		t.Errorf("sd default %.2f", m.Months[0].TMaxSD)
	}
	if _, err := m.Generate(Options{Seed: 1, StartMonth: 1, StartDay: 1, Days: 400}); err != nil {
		t.Fatal(err)
	}
	// Temperatures but almost no rain: wet means borrow the dry ones.
	dry := synth(4, true)
	for i := range dry {
		if dry[i].Date.Month() != time.March {
			dry[i].Prcp = 0
		}
	}
	m, err = Fit(st, dry, FitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(m.Months[6].TMaxWet-m.Months[6].TMaxDry) > 0.5 || m.Months[6].Amounts[0] == 0 {
		t.Errorf("July with no rain: %+v", m.Months[6])
	}
	// Always wet: dry means borrow the wet ones.
	wet := synth(4, true)
	for i := range wet {
		wet[i].Prcp = 5
	}
	if m, err = Fit(st, wet, FitOptions{}); err != nil || m.Months[0].WetFraction() < 0.99 {
		t.Errorf("always wet: %v %.2f", err, m.Months[0].WetFraction())
	}
}

func TestSnowChance(t *testing.T) {
	var s Snow
	if s.SnowChance(-5) != 1 || s.SnowChance(5) != 0 || math.Abs(s.SnowChance(1.5)-0.5) > 1e-9 {
		t.Error("default rule")
	}
	s = Snow{BinLow: -10, P: []float64{1, 0.8, 0.2}}
	if s.SnowChance(-20) != 1 || s.SnowChance(30) != 0.2 || math.Abs(s.SnowChance(-9)-0.9) > 1e-9 {
		t.Errorf("bins: %.2f %.2f %.2f", s.SnowChance(-20), s.SnowChance(30), s.SnowChance(-9))
	}
}

func TestInterpKnots(t *testing.T) {
	var v [12]float64
	for i := range v {
		v[i] = float64(i)
	}
	if interp(&v, 15) != 0 || interp(&v, 349) != 11 || math.Abs(interp(&v, 364)-5.68) > 0.01 {
		t.Errorf("interp: %.2f %.2f", interp(&v, 15), interp(&v, 364))
	}
	// Knots make each month's interpolated mean hit its target.
	target := [12]float64{-5, -3, 2, 8, 14, 19, 22, 21, 16, 9, 2, -3}
	k := knots(target)
	doy := 0
	for i := range 12 {
		s := 0.0
		for range MonthDays[i] {
			s += interp(&k, doy)
			doy++
		}
		if got := s / float64(MonthDays[i]); math.Abs(got-target[i]) > 0.05 {
			t.Errorf("month %d mean %.2f, want %.2f", i+1, got, target[i])
		}
	}
	if dayOfYear(2, 29) != dayOfYear(2, 28) || dayOfYear(12, 31) != 364 {
		t.Error("dayOfYear")
	}
	if median(nil) != 0 || median([]float64{3, 1}) != 2 || !math.IsNaN(mean(nil)) {
		t.Error("median/mean")
	}
	var c corr
	if c.r() != 0 {
		t.Error("empty corr")
	}
	c.add(1, 1)
	c.add(1, 2)
	c.add(1, 3)
	if c.r() != 0 {
		t.Error("constant x corr")
	}
}

func TestCompareMissing(t *testing.T) {
	var o, g Stats
	for i := range 12 {
		o.Months[i] = MonthStats{TMax: 1, TMin: math.NaN(), WetFrac: 0.5, PrecipPerDay: 1, SnowFrac: math.NaN()}
		g.Months[i] = MonthStats{TMax: math.NaN(), WetFrac: 0.5, PrecipPerDay: 1}
	}
	cs := Compare(o, g)
	if len(cs) != 36 {
		t.Fatalf("%d checks", len(cs))
	}
	if cs[0].OK || !cs[1].OK {
		t.Errorf("checks %+v %+v", cs[0], cs[1])
	}
	if Simulated(nil).Seasons[0].Label != "Dec-Feb" {
		t.Error("season labels")
	}
}

func TestObservedGaps(t *testing.T) {
	obs := synth(2, true)
	obs = append(obs[:100], obs[110:]...) // a ten-day gap
	m := &Model{FirstYear: 2000, LastYear: 2001, WetThreshold: 1}
	s := m.Observed(obs)
	if s.Months[0].Days != 62 || s.Seasons[0].NWet == 0 || math.Abs(s.Seasons[0].Dry-2) > 0.01 {
		t.Errorf("observed stats %+v %+v", s.Months[0], s.Seasons[0])
	}
}

func TestStationaryZeroAndActualYearSpan(t *testing.T) {
	if got := stationary(0, 1); got != 0 {
		t.Errorf("stationary(0, 1) = %v, want 0", got)
	}
	obs := synth(3, false) // 2000-2002
	m, err := Fit(ghcn.Station{ID: "USW00000001"}, obs, FitOptions{Years: 30})
	if err != nil {
		t.Fatal(err)
	}
	if m.FirstYear != 2000 || m.LastYear != 2002 {
		t.Errorf("years = %d–%d, want 2000–2002", m.FirstYear, m.LastYear)
	}
	if _, err := Fit(ghcn.Station{ID: "USW00000001"}, obs, FitOptions{Years: -5}); err == nil {
		t.Error("negative years should fail")
	}
	if _, err := Fit(ghcn.Station{ID: "USW00000001"}, obs, FitOptions{WetThreshold: -1}); err == nil {
		t.Error("negative wet threshold should fail")
	}
}
