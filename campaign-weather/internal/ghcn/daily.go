package ghcn

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Obs is one day at one station, in SI units. Has* fields say whether the
// value was reported and passed NOAA's quality checks.
type Obs struct {
	Date time.Time // midnight UTC of the local observation day

	TMax, TMin       float64 // °C
	HasTMax, HasTMin bool
	Prcp             float64 // mm
	HasPrcp          bool
	Snow             float64 // mm of new snow
	HasSnow          bool
	Snwd             float64 // mm of snow on the ground
	HasSnwd          bool
	Gust             float64 // m/s, fastest 5-second wind (WSF5)
	HasGust          bool
	Sustained        float64 // m/s, fastest 2-minute wind (WSF2)
	HasSustained     bool

	// Weather-type flags. They are only ever written when they happened, so
	// AnyWT is true when the day carried at least one WT element.
	Fog, Thunder, Hail, HighWind, Dust bool
	AnyWT                              bool
}

// Elements this program reads; everything else is skipped.
var wanted = map[string]bool{
	"TMAX": true, "TMIN": true, "PRCP": true, "SNOW": true, "SNWD": true,
	"WSF5": true, "WSF2": true,
}

// Reader returns a reader for r, transparently un-gzipping it when it starts
// with the gzip magic bytes.
func Reader(r io.Reader) (io.Reader, error) {
	br := bufio.NewReader(r)
	head, _ := br.Peek(2)
	if bytes.Equal(head, []byte{0x1f, 0x8b}) {
		return gzip.NewReader(br)
	}
	return br, nil
}

// ParseDaily reads a by_station CSV (ID,YYYYMMDD,ELEMENT,VALUE,MFLAG,QFLAG,
// SFLAG,OBSTIME), gzipped or not, and returns one Obs per date, sorted.
// Values with a non-empty quality flag are dropped.
func ParseDaily(r io.Reader) ([]Obs, error) {
	rr, err := Reader(r)
	if err != nil {
		return nil, err
	}
	days := map[time.Time]*Obs{}
	sc := bufio.NewScanner(rr)
	sc.Buffer(make([]byte, 4096), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if line == "" {
			continue
		}
		f := strings.Split(line, ",")
		if len(f) < 6 {
			return nil, fmt.Errorf("daily line %d: want at least 6 fields, got %d", n, len(f))
		}
		el := f[2]
		isWT := strings.HasPrefix(el, "WT")
		if !wanted[el] && !isWT {
			continue
		}
		if f[5] != "" { // failed a quality check
			continue
		}
		d, err := time.Parse("20060102", f[1])
		if err != nil {
			return nil, fmt.Errorf("daily line %d: date: %v", n, err)
		}
		v, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			return nil, fmt.Errorf("daily line %d: value: %v", n, err)
		}
		o := days[d]
		if o == nil {
			o = &Obs{Date: d}
			days[d] = o
		}
		switch el {
		case "TMAX":
			o.TMax, o.HasTMax = v/10, true
		case "TMIN":
			o.TMin, o.HasTMin = v/10, true
		case "PRCP":
			o.Prcp, o.HasPrcp = v/10, true
		case "SNOW":
			o.Snow, o.HasSnow = v, true
		case "SNWD":
			o.Snwd, o.HasSnwd = v, true
		case "WSF5":
			o.Gust, o.HasGust = v/10, true
		case "WSF2":
			o.Sustained, o.HasSustained = v/10, true
		default:
			o.AnyWT = true
			switch el {
			case "WT01", "WT02":
				o.Fog = true
			case "WT03":
				o.Thunder = true
			case "WT05":
				o.Hail = true
			case "WT07":
				o.Dust = true
			case "WT11":
				o.HighWind = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]Obs, 0, len(days))
	for _, o := range days {
		out = append(out, *o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}
