package model

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
)

// FitOptions control fitting. Zero values mean the defaults.
type FitOptions struct {
	Years        int     // most recent complete years to use (default 30)
	EndYear      int     // last year to use (default: last complete year)
	WetThreshold float64 // mm for a wet day (default 1.0)
}

// Thresholds for wind flags when a station reports wind speeds.
const (
	GustHigh      = 20.0 // m/s fastest 5-second wind (about 45 mph)
	SustainedHigh = 15.0 // m/s fastest 2-minute wind (about 34 mph)
	nQuantiles    = 41
	minWetSample  = 20
	minSnowSample = 200 // wet days with snowfall reported
)

func (o FitOptions) withDefaults() FitOptions {
	if o.Years <= 0 {
		o.Years = 30
	}
	if o.WetThreshold <= 0 {
		o.WetThreshold = 1.0
	}
	return o
}

// Window returns the obs within [from, to] years.
func Window(obs []ghcn.Obs, from, to int) []ghcn.Obs {
	var out []ghcn.Obs
	for _, o := range obs {
		if y := o.Date.Year(); y >= from && y <= to {
			out = append(out, o)
		}
	}
	return out
}

// Years picks the fitting window for obs.
func (o FitOptions) span(obs []ghcn.Obs) (int, int) {
	o = o.withDefaults()
	end := o.EndYear
	if end == 0 {
		last := obs[len(obs)-1].Date
		end = last.Year()
		if last.Month() != time.December || last.Day() != 31 {
			end--
		}
	}
	return end - o.Years + 1, end
}

func nextDay(a, b time.Time) bool { return b.Sub(a) == 24*time.Hour }

func wetObs(o ghcn.Obs, thr float64) bool { return o.HasPrcp && o.Prcp >= thr }

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func quantiles(xs []float64, n int) []float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	q := make([]float64, n)
	for i := range q {
		pos := float64(i) / float64(n-1) * float64(len(s)-1)
		lo := int(pos)
		hi := lo
		if lo+1 < len(s) {
			hi = lo + 1
		}
		t := pos - float64(lo)
		q[i] = math.Round((s[lo]*(1-t)+s[hi]*t)*100) / 100
	}
	return q
}

// ErrNoData means the window holds too little to fit.
var ErrNoData = errors.New("not enough data")

// Fit builds a model from a station's observations.
func Fit(st ghcn.Station, all []ghcn.Obs, opt FitOptions) (*Model, error) {
	if opt.Years < 0 {
		return nil, fmt.Errorf("years %d: want at least 1", opt.Years)
	}
	if opt.WetThreshold < 0 {
		return nil, fmt.Errorf("wet threshold %g: can't be negative", opt.WetThreshold)
	}
	opt = opt.withDefaults()
	if len(all) == 0 {
		return nil, fmt.Errorf("%s: %w", st.ID, ErrNoData)
	}
	from, to := opt.span(all)
	obs := Window(all, from, to)
	firstYear, lastYear := from, to
	if len(obs) > 0 {
		firstYear, lastYear = obs[0].Date.Year(), obs[len(obs)-1].Date.Year()
	}
	m := &Model{Version: Version, Station: st, FirstYear: firstYear, LastYear: lastYear, WetThreshold: opt.WetThreshold}
	thr := opt.WetThreshold

	// Precipitation occurrence and amounts.
	var trans [12][4]int // dd, dw, wd, ww by today's month
	var amounts [12][]float64
	var prcpDays [12]int
	for i, o := range obs {
		if !o.HasPrcp {
			continue
		}
		mi := int(o.Date.Month()) - 1
		prcpDays[mi]++
		w := wetObs(o, thr)
		if w {
			amounts[mi] = append(amounts[mi], o.Prcp)
		}
		if i > 0 && obs[i-1].HasPrcp && nextDay(obs[i-1].Date, o.Date) {
			k := 0
			if wetObs(obs[i-1], thr) {
				k = 2
			}
			if w {
				k++
			}
			trans[mi][k]++
		}
	}
	total := 0
	for _, n := range prcpDays {
		total += n
	}
	if total < 365 {
		return nil, fmt.Errorf("%s %d–%d: %d days with precipitation: %w", st.ID, from, to, total, ErrNoData)
	}
	var allTrans [4]int
	for mi := range trans {
		for k := range 4 {
			allTrans[k] += trans[mi][k]
		}
	}
	ratio := func(a, b int) float64 {
		if a+b == 0 {
			return 0
		}
		return float64(b) / float64(a+b)
	}
	for mi := range 12 {
		mo := &m.Months[mi]
		mo.Days = prcpDays[mi]
		t := trans[mi]
		if t[0]+t[1] == 0 && t[3] > 0 {
			mo.PWetAfterDry = 1
		} else {
			mo.PWetAfterDry = ratio(t[0], t[1])
		}
		if t[2]+t[3] >= 5 {
			mo.PWetAfterWet = ratio(t[2], t[3])
		} else {
			mo.PWetAfterWet = ratio(allTrans[2], allTrans[3])
		}
		// Pool neighbouring months until there are enough wet-day amounts.
		pool := amounts[mi]
		for r := 1; len(pool) < minWetSample && r <= 6; r++ {
			pool = append(pool, amounts[(mi+r)%12]...)
			pool = append(pool, amounts[(mi-r+12)%12]...)
		}
		if len(pool) == 0 {
			pool = []float64{thr}
		}
		// Borrow the neighbours' shape but keep this month's own mean.
		if own := amounts[mi]; len(own) >= 3 && len(pool) > len(own) {
			f := mean(own) / mean(pool)
			scaled := make([]float64, len(pool))
			for j, v := range pool {
				scaled[j] = math.Max(thr, v*f)
			}
			pool = scaled
		}
		mo.Amounts = quantiles(pool, nQuantiles)
	}

	fitTemperatures(m, obs)
	fitFlags(m, obs)
	fitSnow(m, all, obs)
	return m, nil
}

// fitTemperatures sets the wet/dry means, spreads and the anomaly AR(1).
func fitTemperatures(m *Model, obs []ghcn.Obs) {
	thr := m.WetThreshold
	type acc struct{ dry, wet []float64 }
	var mx, mn [12]acc
	for _, o := range obs {
		mi := int(o.Date.Month()) - 1
		w := wetObs(o, thr)
		if o.HasTMax {
			if w {
				mx[mi].wet = append(mx[mi].wet, o.TMax)
			} else {
				mx[mi].dry = append(mx[mi].dry, o.TMax)
			}
		}
		if o.HasTMin {
			if w {
				mn[mi].wet = append(mn[mi].wet, o.TMin)
			} else {
				mn[mi].dry = append(mn[mi].dry, o.TMin)
			}
		}
	}
	// Wet-day shift pooled over the year, for months with few wet days.
	shift := func(a [12]acc) float64 {
		s, n := 0.0, 0
		for _, x := range a {
			if len(x.wet) >= 10 && len(x.dry) >= 10 {
				s += (mean(x.wet) - mean(x.dry)) * float64(len(x.wet))
				n += len(x.wet)
			}
		}
		if n == 0 {
			return 0
		}
		return s / float64(n)
	}
	condMeans := func(a [12]acc) (dry, wet [12]float64) {
		sh := shift(a)
		for i, x := range a {
			all := append(append([]float64(nil), x.dry...), x.wet...)
			switch {
			case len(all) == 0:
				dry[i], wet[i] = 0, 0
			case len(x.dry) < 10:
				wet[i] = mean(all)
				dry[i] = wet[i] - sh
			case len(x.wet) < 10:
				dry[i] = mean(x.dry)
				wet[i] = dry[i] + sh
			default:
				dry[i], wet[i] = mean(x.dry), mean(x.wet)
			}
		}
		return
	}
	xd, xw := condMeans(mx)
	nd, nw := condMeans(mn)
	for i := range 12 {
		mo := &m.Months[i]
		mo.TMaxDry, mo.TMaxWet = r2(xd[i]), r2(xw[i])
		mo.TMinDry, mo.TMinWet = r2(nd[i]), r2(nw[i])
	}
	k := m.curves()

	// Residual spreads by month.
	var sx, sn [12]float64
	var cx, cn [12]int
	resid := func(o ghcn.Obs) (rx, rn float64) {
		doy := dayOfYear(int(o.Date.Month()), o.Date.Day())
		if wetObs(o, thr) {
			return o.TMax - interp(&k.maxWet, doy), o.TMin - interp(&k.minWet, doy)
		}
		return o.TMax - interp(&k.maxDry, doy), o.TMin - interp(&k.minDry, doy)
	}
	for _, o := range obs {
		mi := int(o.Date.Month()) - 1
		rx, rn := resid(o)
		if o.HasTMax {
			sx[mi] += rx * rx
			cx[mi]++
		}
		if o.HasTMin {
			sn[mi] += rn * rn
			cn[mi]++
		}
	}
	for i := range 12 {
		m.Months[i].TMaxSD = r2(sdOr(sx[i], cx[i]))
		m.Months[i].TMinSD = r2(sdOr(sn[i], cn[i]))
	}
	k = m.curves()

	// Standardised anomalies: lag-1 autocorrelation and max/min correlation.
	z := func(o ghcn.Obs) (zx, zn float64) {
		doy := dayOfYear(int(o.Date.Month()), o.Date.Day())
		rx, rn := resid(o)
		return rx / interp(&k.sdMax, doy), rn / interp(&k.sdMin, doy)
	}
	var lagX, lagN, cross corr
	for i, o := range obs {
		zx, zn := z(o)
		if o.HasTMax && o.HasTMin {
			cross.add(zx, zn)
		}
		if i == 0 || !nextDay(obs[i-1].Date, o.Date) {
			continue
		}
		px, pn := z(obs[i-1])
		if o.HasTMax && obs[i-1].HasTMax {
			lagX.add(px, zx)
		}
		if o.HasTMin && obs[i-1].HasTMin {
			lagN.add(pn, zn)
		}
	}
	m.TMaxLag1 = r2(clamp(lagX.r(), 0, 0.95))
	m.TMinLag1 = r2(clamp(lagN.r(), 0, 0.95))
	m.MaxMinCor = r2(clamp(cross.r(), -0.95, 0.95))
}

func sdOr(ss float64, n int) float64 {
	if n < 2 {
		return 3
	}
	return math.Max(0.5, math.Sqrt(ss/float64(n)))
}

func r2(x float64) float64 { return math.Round(x*100) / 100 }

type corr struct{ n, sx, sy, sxx, syy, sxy float64 }

func (c *corr) add(x, y float64) {
	c.n++
	c.sx += x
	c.sy += y
	c.sxx += x * x
	c.syy += y * y
	c.sxy += x * y
}

func (c corr) r() float64 {
	if c.n < 3 {
		return 0
	}
	vx := c.sxx - c.sx*c.sx/c.n
	vy := c.syy - c.sy*c.sy/c.n
	if vx <= 0 || vy <= 0 {
		return 0
	}
	return (c.sxy - c.sx*c.sy/c.n) / math.Sqrt(vx*vy)
}

// fitFlags sets weather-type rates. WT elements are only written when they
// happen, so a year counts as reporting if it has any WT element at all.
func fitFlags(m *Model, obs []ghcn.Obs) {
	thr := m.WetThreshold
	reporting := map[int]bool{}
	for _, o := range obs {
		if o.AnyWT {
			reporting[o.Date.Year()] = true
		}
	}
	m.HasFlags = len(reporting) > 0
	type cnt struct{ n, fog, thu, hail, dust, wn, wind [2]int }
	var c [12]cnt
	for _, o := range obs {
		if !o.HasPrcp {
			continue
		}
		mi := int(o.Date.Month()) - 1
		w := 0
		if wetObs(o, thr) {
			w = 1
		}
		windy := o.HighWind || (o.HasGust && o.Gust >= GustHigh) || (o.HasSustained && o.Sustained >= SustainedHigh)
		if reporting[o.Date.Year()] || o.HasGust || o.HasSustained {
			c[mi].wn[w]++
			if windy {
				c[mi].wind[w]++
			}
		}
		if !reporting[o.Date.Year()] {
			continue
		}
		c[mi].n[w]++
		c[mi].fog[w] += b2i(o.Fog)
		c[mi].thu[w] += b2i(o.Thunder)
		c[mi].hail[w] += b2i(o.Hail)
		c[mi].dust[w] += b2i(o.Dust)
	}
	rate := func(k, n [2]int) Rate {
		f := func(i int) float64 {
			if n[i] == 0 {
				return 0
			}
			return math.Round(float64(k[i])/float64(n[i])*10000) / 10000
		}
		return Rate{Dry: f(0), Wet: f(1)}
	}
	for i := range 12 {
		mo := &m.Months[i]
		mo.Fog = rate(c[i].fog, c[i].n)
		mo.Thunder = rate(c[i].thu, c[i].n)
		mo.Hail = rate(c[i].hail, c[i].n)
		mo.Dust = rate(c[i].dust, c[i].n)
		mo.HighWind = rate(c[i].wind, c[i].wn)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Snow bins run from snowBinLow to snowBinLow+snowBins-1 °C of TMax.
const (
	snowBinLow = -10
	snowBins   = 20
)

// defaultSnowP is the rule used where data is thin: all snow at or below
// freezing, none from 3 °C up.
func defaultSnowP(tmax float64) float64 { return clamp(1-tmax/3, 0, 1) }

// fitSnow learns the rain/snow split from the station's whole record (many
// stations stop reporting snowfall; the split is physics more than climate)
// and the starting snow depth from the fitting window.
func fitSnow(m *Model, all, obs []ghcn.Obs) {
	thr := m.WetThreshold
	var n, k [snowBins]int
	var ratios []float64
	total := 0
	for _, o := range all {
		if !wetObs(o, thr) || !o.HasSnow || !o.HasTMax {
			continue
		}
		total++
		b := int(math.Floor(o.TMax)) - snowBinLow
		b = max(0, min(snowBins-1, b))
		n[b]++
		if o.Snow > 0 {
			k[b]++
			ratios = append(ratios, o.Snow/o.Prcp)
		}
	}
	s := Snow{BinLow: snowBinLow, P: make([]float64, snowBins), Ratio: 10}
	s.FromData = total >= minSnowSample
	for b := range snowBins {
		def := defaultSnowP(float64(snowBinLow+b) + 0.5)
		p := def
		if s.FromData {
			const prior = 2.0
			p = (float64(k[b]) + prior*def) / (float64(n[b]) + prior)
		}
		s.P[b] = p
	}
	// Snow should not get likelier as it warms.
	for b := snowBins - 2; b >= 0; b-- {
		s.P[b] = math.Max(s.P[b], s.P[b+1])
	}
	for b := range s.P {
		s.P[b] = math.Round(s.P[b]*1000) / 1000
	}
	if len(ratios) >= 10 {
		s.Ratio = r2(clamp(median(ratios), 3, 30))
	}
	m.Snow = s

	var depth [12][]float64
	for _, o := range obs {
		if o.HasSnwd && o.Date.Day() <= 7 {
			mi := int(o.Date.Month()) - 1
			depth[mi] = append(depth[mi], o.Snwd)
		}
	}
	for i := range 12 {
		m.Months[i].SnowDepthStart = median(depth[i])
	}
}

// SnowChance is P(snow | wet day, TMax).
func (s Snow) SnowChance(tmax float64) float64 {
	if len(s.P) == 0 {
		return defaultSnowP(tmax)
	}
	x := tmax - s.BinLow - 0.5 // position in bin centres
	if x <= 0 {
		return s.P[0]
	}
	if x >= float64(len(s.P)-1) {
		return s.P[len(s.P)-1]
	}
	i := int(x)
	t := x - float64(i)
	return s.P[i]*(1-t) + s.P[i+1]*t
}

type curves struct {
	maxDry, maxWet, minDry, minWet, sdMax, sdMin [12]float64
}

// curves turns the monthly targets into interpolation knots.
func (m *Model) curves() curves {
	var c curves
	var a [6][12]float64
	for i, mo := range m.Months {
		a[0][i], a[1][i], a[2][i], a[3][i] = mo.TMaxDry, mo.TMaxWet, mo.TMinDry, mo.TMinWet
		a[4][i], a[5][i] = mo.TMaxSD, mo.TMinSD
	}
	c.maxDry, c.maxWet, c.minDry, c.minWet = knots(a[0]), knots(a[1]), knots(a[2]), knots(a[3])
	c.sdMax, c.sdMin = a[4], a[5]
	for i := range 12 {
		c.sdMax[i] = math.Max(0.5, c.sdMax[i])
		c.sdMin[i] = math.Max(0.5, c.sdMin[i])
	}
	return c
}
