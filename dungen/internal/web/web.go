// Package web is dungen's local web editor (G21): one embedded page and a
// small JSON API over an edit session. It's for 127.0.0.1 only: requests
// naming any other host are refused, so a web page elsewhere can't reach it
// by DNS rebinding, and changes must be JSON from the page's own origin.
package web

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
	"github.com/amoore877/public-projects/dungen/internal/render"
)

//go:embed index.html
var page []byte

// Server serves one edit session.
type Server struct {
	mu sync.Mutex
	s  *edit.Session
}

// New makes a server for the session.
func New(s *edit.Session) *Server { return &Server{s: s} }

// Way is one way as the page needs it, to pick it up and move it.
type Way struct {
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Room    int      `json:"room"`
	Squares [][2]int `json:"squares"`
	Main    bool     `json:"main,omitempty"`
}

// Room is one room as the page shows it.
type Room struct {
	Num  int    `json:"num"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	W    int    `json:"w"`
	H    int    `json:"h"`
	Info string `json:"info"` // the key line without its number and note
	Note string `json:"note"`
}

// State is everything the page shows.
type State struct {
	File     string   `json:"file"`
	Header   string   `json:"header"`
	Command  string   `json:"command"`
	W        int      `json:"w"`
	H        int      `json:"h"`
	Cell     int      `json:"cell"` // SVG pixels a square
	SVG      string   `json:"svg"`
	Rooms    []Room   `json:"rooms"`
	Ways     []string `json:"ways,omitempty"`
	WayList  []Way    `json:"wayList"`
	Saffron  bool     `json:"saffron,omitempty"` // no corridors to re-roll
	Entrance int      `json:"entrance"`          // the entrance's room number
	Network  []string `json:"network,omitempty"`
	Edits    int      `json:"edits"`
	CanUndo  bool     `json:"canUndo"`
	CanRedo  bool     `json:"canRedo"`
	Error    string   `json:"error,omitempty"`
	Made     int      `json:"made,omitempty"`    // edits made from a batch
	Skipped  string   `json:"skipped,omitempty"` // why some of a batch weren't
}

func (srv *Server) state() State {
	s := srv.s
	d := s.Map
	st := render.Style{Scale: s.Scale, Depth: true}
	blank := d.Clone()
	for i := range blank.Rooms {
		blank.Rooms[i].Note = ""
	}
	key := render.Key(blank, st)
	out := State{
		File: filepath.Base(s.Path), Header: render.Header(d), Command: d.Command(s.Scale),
		W: d.W, H: d.H, Cell: render.Cell, SVG: render.SVG(d, render.Style{Scale: s.Scale, MapOnly: true}),
		Edits: len(d.Edits), CanUndo: s.CanUndo(), CanRedo: s.CanRedo(),
	}
	for i, r := range d.Rooms {
		info := key[i]
		info = info[strings.Index(info, ". ")+2 : strings.LastIndex(info, ": ")]
		out.Rooms = append(out.Rooms, Room{Num: r.Num, X: r.X, Y: r.Y, W: r.W, H: r.H, Info: info, Note: r.Note})
	}
	out.WayList = []Way{}
	for _, w := range d.Ways {
		out.WayList = append(out.WayList, Way{Label: w.Label, Kind: w.Kind, Room: w.Room, Squares: w.Squares, Main: w.Main})
	}
	out.Saffron, out.Entrance = d.Opts.IsSaffron(), d.Entrance+1
	if render.ShowWays(d) {
		out.Ways = render.Ways(d)
	}
	if len(d.Links) > 0 {
		out.Network = render.Network(d)
	}
	return out
}

// ServeHTTP routes the page, the API and the exports.
func (srv *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !localHost(r.Host) {
		http.Error(w, "dungen serve answers only to 127.0.0.1 and localhost", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	srv.mu.Lock()
	defer srv.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:")
		w.Write(page)
	case r.Method == http.MethodGet && r.URL.Path == "/api/map":
		writeJSON(w, http.StatusOK, srv.state())
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/"):
		srv.post(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/export."):
		srv.export(w, strings.TrimPrefix(r.URL.Path, "/export."))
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

func (srv *Server) post(w http.ResponseWriter, r *http.Request) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, State{Error: "send JSON"})
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
		writeJSON(w, http.StatusForbidden, State{Error: "changes must come from the editor's own page"})
		return
	}
	var err error
	made, skipped := 0, ""
	switch r.URL.Path {
	case "/api/edits":
		var batch struct {
			Edits []dungeon.Edit `json:"edits"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&batch); err != nil {
			err = fmt.Errorf("bad edits: %v", err)
			break
		}
		var refused []error
		made, refused = srv.s.ApplyAll(batch.Edits)
		if made == 0 && len(refused) > 0 {
			err = refused[0]
		} else if len(refused) > 0 {
			skipped = fmt.Sprintf("%d of %d skipped: %v", len(refused), len(batch.Edits), refused[0])
		}
	case "/api/edit":
		var e dungeon.Edit
		dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&e); err != nil {
			err = fmt.Errorf("bad edit: %v", err)
		} else {
			err = srv.s.Apply(e)
		}
	case "/api/undo":
		err = srv.s.Undo()
	case "/api/redo":
		err = srv.s.Redo()
	default:
		writeJSON(w, http.StatusNotFound, State{Error: "no such action"})
		return
	}
	if err != nil {
		st := srv.state()
		st.Error = err.Error()
		writeJSON(w, http.StatusBadRequest, st)
		return
	}
	if err := srv.s.Save(); err != nil {
		st := srv.state()
		st.Error = "not saved: " + err.Error()
		writeJSON(w, http.StatusInternalServerError, st)
		return
	}
	st := srv.state()
	st.Made, st.Skipped = made, skipped
	writeJSON(w, http.StatusOK, st)
}

func (srv *Server) export(w http.ResponseWriter, format string) {
	d, scale := srv.s.Map, srv.s.Scale
	name := strings.TrimSuffix(filepath.Base(srv.s.Path), filepath.Ext(srv.s.Path))
	var body []byte
	switch format {
	case "txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		body = []byte(render.Text(d, render.Style{Scale: scale}))
	case "svg":
		w.Header().Set("Content-Type", "image/svg+xml")
		body = []byte(render.SVG(d, render.Style{Scale: scale}))
	default:
		http.Error(w, "export as txt or svg", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+"."+format))
	w.Write(body)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
