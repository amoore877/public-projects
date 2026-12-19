// Package ghcn reads NOAA GHCN-Daily station lists and per-station daily
// records, and downloads them into a local cache.
package ghcn

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Station is one line of ghcnd-stations.txt.
type Station struct {
	ID    string  `json:"id"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Elev  float64 `json:"elev_m"`
	State string  `json:"state,omitempty"`
	Name  string  `json:"name"`
	GSN   bool    `json:"gsn,omitempty"`
	Net   string  `json:"network,omitempty"` // HCN or CRN
	WMO   string  `json:"wmo,omitempty"`
}

// Label is a short human name such as "SITKA AP, AK (USW00025333)".
func (s Station) Label() string {
	name := s.Name
	if s.State != "" {
		name += ", " + s.State
	}
	return fmt.Sprintf("%s (%s)", name, s.ID)
}

var idRe = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}$`)

// IsID reports whether s looks like a GHCN station ID (11 characters, two
// letters of country code first).
func IsID(s string) bool { return idRe.MatchString(s) }

// field cuts columns [from,to) (1-based, inclusive "to" as in the NOAA
// readme) out of a fixed-width line, tolerating short lines.
func field(line string, from, to int) string {
	if from-1 >= len(line) {
		return ""
	}
	if to > len(line) {
		to = len(line)
	}
	return strings.TrimSpace(line[from-1 : to])
}

// ParseStations reads the fixed-width ghcnd-stations.txt format.
func ParseStations(r io.Reader) ([]Station, error) {
	var out []Station
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) < 41 {
			return nil, fmt.Errorf("stations line %d: too short (%d characters)", n, len(line))
		}
		s := Station{ID: field(line, 1, 11), State: field(line, 39, 40), Name: field(line, 42, 71),
			Net: field(line, 77, 79), WMO: field(line, 81, 85)}
		s.GSN = field(line, 73, 75) == "GSN"
		var err error
		if s.Lat, err = strconv.ParseFloat(field(line, 13, 20), 64); err != nil {
			return nil, fmt.Errorf("stations line %d: latitude: %v", n, err)
		}
		if s.Lon, err = strconv.ParseFloat(field(line, 22, 30), 64); err != nil {
			return nil, fmt.Errorf("stations line %d: longitude: %v", n, err)
		}
		if s.Elev, err = strconv.ParseFloat(field(line, 32, 37), 64); err != nil {
			return nil, fmt.Errorf("stations line %d: elevation: %v", n, err)
		}
		out = append(out, s)
	}
	return out, sc.Err()
}

// rank orders search results: long-running reference stations first. CRN
// stations are new (2000s) and many lack snowfall, so they get no bonus.
func rank(s Station) int {
	r := 0
	if s.GSN {
		r -= 4
	}
	if s.Net == "HCN" {
		r -= 2
	}
	if s.WMO != "" {
		r -= 3
	}
	// First-order US weather-service stations.
	if strings.HasPrefix(s.ID, "USW") {
		r -= 2
	}
	// Volunteer rain gauges (US1..., CA1...) record precipitation only.
	if strings.HasPrefix(s.ID, "US1") || strings.HasPrefix(s.ID, "CA1") {
		r += 5
	}
	return r
}

func searchWords(query string) []string {
	return strings.FieldsFunc(strings.ToUpper(query), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ',' || r == ';' || r == '(' || r == ')'
	})
}

// Search returns stations whose name (plus state and ID) contains every word
// of query, case-insensitively, best reference stations first. limit <= 0
// means no limit.
func Search(st []Station, query string, limit int) []Station {
	words := searchWords(query)
	if len(words) == 0 {
		return nil
	}
	var out []Station
	for _, s := range st {
		hay := strings.ToUpper(s.Name + " " + s.State + " " + s.ID)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Find returns the station with the given ID.
func Find(st []Station, id string) (Station, bool) {
	for _, s := range st {
		if s.ID == id {
			return s, true
		}
	}
	return Station{}, false
}
