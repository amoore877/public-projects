// Package web is hexcrawl's local map view: one embedded page that shows
// the SVG map and what's in a hex as you hover over it. It answers only to
// 127.0.0.1 and localhost, so a page elsewhere can't reach it by DNS
// rebinding, and it changes nothing.
package web

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
	"github.com/amoore877/public-projects/hexcrawl/internal/render"
)

//go:embed index.html
var page []byte

// Source is what to show: a region file (read again on every request, so
// edits show on reload) or a region in memory, and optionally the party.
type Source struct {
	Path    string
	Region  *region.Region
	Overlay func() (party string, trail []string, err error)
}

// Server serves one source.
type Server struct {
	mu  sync.Mutex
	src Source
}

// New makes a server.
func New(src Source) *Server { return &Server{src: src} }

// HexInfo is what the page shows for a hex.
type HexInfo struct {
	ID         string  `json:"id"`
	Terrain    string  `json:"terrain"`
	Feet       *int    `json:"feet,omitempty"`
	River      string  `json:"river,omitempty"`
	Road       bool    `json:"road,omitempty"`
	Settlement string  `json:"settlement,omitempty"`
	POI        string  `json:"poi,omitempty"`
	Note       string  `json:"note,omitempty"`
	Hours      float64 `json:"hours,omitempty"`      // to cross at normal pace, off road (including ford)
	RoadHours  float64 `json:"road_hours,omitempty"` // when road travel is faster than off road
}

// State is everything the page needs.
type State struct {
	Name    string             `json:"name"`
	Command string             `json:"command"`
	File    string             `json:"file,omitempty"`
	SVG     string             `json:"svg"`
	Hexes   map[string]HexInfo `json:"hexes"`
	Party   string             `json:"party,omitempty"`
	Error   string             `json:"error,omitempty"`
}

func (s *Server) load() (*region.Region, error) {
	if s.src.Path != "" {
		return region.Load(s.src.Path)
	}
	return s.src.Region, nil
}

func (s *Server) state() (State, error) {
	r, err := s.load()
	if err != nil {
		return State{}, err
	}
	st := render.Style{Interactive: true}
	var warn string
	if s.src.Overlay != nil {
		party, trail, err := s.src.Overlay()
		if err != nil {
			warn = "journey: " + err.Error()
		}
		st.Party, st.Trail = party, trail
	}
	out := State{Name: r.Name, Command: r.Options.Command(), SVG: render.SVG(r, st), Hexes: map[string]HexInfo{}, Party: st.Party, Error: warn}
	if s.src.Path != "" {
		out.File = filepath.Base(s.src.Path)
	}
	rivers := r.RiverNames()
	for i, h := range r.Hexes {
		info := HexInfo{ID: h.ID, Terrain: string(h.Biome), Road: h.Road, Note: h.Note}
		if !h.Biome.Water() {
			ft := h.Feet()
			info.Feet = &ft
		}
		if h.Biome == region.Lake && h.Water != "" {
			info.Terrain = "lake (" + h.Water + ")"
		}
		if h.River > 0 {
			info.River = rivers[i]
			if info.River == "" {
				info.River = "a stream"
			}
		}
		if sm := r.SettlementByID(h.Settlement); sm != nil {
			info.Settlement = fmt.Sprintf("%s (%s)", sm.Name, sm.Tier)
			if sm.Note != "" {
				info.Settlement += " — " + sm.Note
			}
		}
		if p := r.POIByID(h.POI); p != nil {
			kind := p.Kind
			if kind == "" {
				kind = "unlabelled: the GM's choice"
			}
			info.POI = fmt.Sprintf("%d. %s", p.ID, kind)
			if p.Note != "" {
				info.POI += " — " + p.Note
			}
		}
		if c := h.Biome.TravelCost(); c > 0 {
			info.Hours = r.HexMiles / 3 * c
			if h.River > 0 {
				info.Hours += 1
			}
			if h.Road && r.HexMiles/3 < info.Hours {
				info.RoadHours = r.HexMiles / 3
			}
		}
		out.Hexes[h.ID] = info
	}
	return out, nil
}

// ServeHTTP routes the page, its data and the downloads.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !localHost(r.Host) {
		http.Error(w, "hexcrawl serve answers only to 127.0.0.1 and localhost", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "this view is read-only", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:")
		w.Write(page)
	case "/api/map":
		st, err := s.state()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, State{Error: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, st)
	case "/map.svg", "/key.md":
		reg, err := s.load()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		name := "region"
		if s.src.Path != "" {
			name = strings.TrimSuffix(filepath.Base(s.src.Path), filepath.Ext(s.src.Path))
		}
		if r.URL.Path == "/map.svg" {
			st := render.Style{}
			if s.src.Overlay != nil {
				if party, trail, err := s.src.Overlay(); err == nil {
					st.Party, st.Trail = party, trail
				}
			}
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".svg"))
			w.Write([]byte(render.SVG(reg, st)))
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".md"))
		w.Write([]byte(render.Key(reg)))
	default:
		http.NotFound(w, r)
	}
}

// localHost reports whether a request's Host names this machine.
func localHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
