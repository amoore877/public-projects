package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
)

func newServer(t *testing.T, o dungeon.Options) (*Server, string) {
	t.Helper()
	d, err := dungeon.Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "crypt.json")
	s := edit.New(d, 5, path)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return New(s), path
}

func do(t *testing.T, srv *Server, method, path, body string, hdr map[string]string) (*httptest.ResponseRecorder, State) {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:8077"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var st State
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		json.Unmarshal(rec.Body.Bytes(), &st)
	}
	return rec, st
}

func TestPageAndMap(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 8, Rooms: 6, Ways: "teleport"})
	rec, _ := do(t, srv, "GET", "/", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>dungen editor</title>") || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("page: %d", rec.Code)
	}
	rec, st := do(t, srv, "GET", "/api/map", "", nil)
	if rec.Code != 200 || st.File != "crypt.json" || len(st.Rooms) != 6 || !strings.HasPrefix(st.SVG, "<svg") || st.Cell != 16 {
		t.Fatalf("map: %d %+v", rec.Code, st.Rooms)
	}
	if strings.Contains(st.SVG, "Key") || strings.Contains(st.Rooms[0].Info, "____") || strings.HasPrefix(st.Rooms[0].Info, "1.") || len(st.Ways) == 0 {
		t.Errorf("map-only SVG and bare info: %q %v", st.Rooms[0].Info, st.Ways)
	}
	if rec, _ := do(t, srv, "GET", "/nope", "", nil); rec.Code != 404 {
		t.Error("unknown path")
	}
	saffron, _ := newServer(t, dungeon.Options{Seed: 8, Layout: dungeon.Saffron})
	if _, st := do(t, saffron, "GET", "/api/map", "", nil); len(st.Network) == 0 {
		t.Error("no teleport network")
	}
}

// Notes are saved to the file at once, and undo and redo save too.
func TestNotesUndoRedo(t *testing.T) {
	srv, path := newServer(t, dungeon.Options{Seed: 8, Rooms: 6})
	rec, st := do(t, srv, "POST", "/api/edit", `{"op":"note","room":2,"note":"Ghoul pantry"}`, nil)
	if rec.Code != 200 || st.Rooms[1].Note != "Ghoul pantry" || !st.CanUndo || st.Edits != 1 {
		t.Fatalf("note: %d %+v", rec.Code, st)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "Ghoul pantry") {
		t.Fatal("note not saved")
	}
	if _, st = do(t, srv, "POST", "/api/undo", "{}", nil); st.Rooms[1].Note != "" || !st.CanRedo {
		t.Fatalf("undo: %+v", st)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "Ghoul pantry") {
		t.Fatal("undo not saved")
	}
	if _, st = do(t, srv, "POST", "/api/redo", "{}", nil); st.Rooms[1].Note != "Ghoul pantry" {
		t.Fatalf("redo: %+v", st)
	}
	rec, st = do(t, srv, "POST", "/api/edit", `{"op":"note","room":40}`, nil)
	if rec.Code != 400 || !strings.Contains(st.Error, "room 40 doesn't exist") || len(st.Rooms) != 6 {
		t.Errorf("bad note: %d %q", rec.Code, st.Error)
	}
	for body, want := range map[string]string{`{"op":"note","bogus":1}`: "unknown field", `{`: "bad edit"} {
		if rec, st := do(t, srv, "POST", "/api/edit", body, nil); rec.Code != 400 || !strings.Contains(st.Error, want) {
			t.Errorf("%s: %d %q", body, rec.Code, st.Error)
		}
	}
	if rec, _ := do(t, srv, "POST", "/api/explode", "{}", nil); rec.Code != 404 {
		t.Error("unknown action")
	}
	// Saving fails if the file's folder goes away; the edit is still made.
	srv.s.Path = filepath.Join(t.TempDir(), "gone", "x.json")
	if rec, st := do(t, srv, "POST", "/api/edit", `{"op":"note","room":1,"note":"x"}`, nil); rec.Code != 500 || !strings.Contains(st.Error, "not saved") {
		t.Errorf("unsaved: %d %q", rec.Code, st.Error)
	}
}

// Only this machine, and only JSON from the page's own origin, can change
// the map.
func TestLocalOnly(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 8})
	req := httptest.NewRequest("GET", "http://evil.example:8077/api/map", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("other host: %d", rec.Code)
	}
	for _, h := range []string{"localhost:8077", "[::1]:8077", "127.0.0.1"} {
		req := httptest.NewRequest("GET", "/api/map", nil)
		req.Host = h
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s: %d", h, rec.Code)
		}
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:8077/api/undo", strings.NewReader("x=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: %d", rec.Code)
	}
	if rec, _ := do(t, srv, "POST", "/api/edit", `{"op":"note","room":1,"note":"x"}`, map[string]string{"Origin": "http://evil.example"}); rec.Code != 403 {
		t.Errorf("cross-origin: %d", rec.Code)
	}
	if rec, _ := do(t, srv, "POST", "/api/edit", `{"op":"note","room":1,"note":"x"}`, map[string]string{"Origin": "http://127.0.0.1:8077"}); rec.Code != 200 {
		t.Errorf("same origin: %d", rec.Code)
	}
}

func TestExport(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 8})
	rec, _ := do(t, srv, "GET", "/export.txt", "", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "dungen · seed 8") || rec.Header().Get("Content-Disposition") != `attachment; filename="crypt.txt"` {
		t.Errorf("txt: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	rec, _ = do(t, srv, "GET", "/export.svg", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "dungen · seed 8") || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("svg: %d", rec.Code)
	}
	if rec, _ := do(t, srv, "GET", "/export.pdf", "", nil); rec.Code != 404 {
		t.Errorf("pdf: %d", rec.Code)
	}
}

// A stroke of painted squares is one batch: one undo step, with refused
// squares skipped and reported.
func TestBatch(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 8, Rooms: 6})
	r := srv.s.Map.Rooms[0]
	body := `{"edits":[{"op":"paint","x":` + itoa(r.X) + `,"y":` + itoa(r.Y) + `,"cell":"rock"},` +
		`{"op":"paint","x":` + itoa(r.X+1) + `,"y":` + itoa(r.Y) + `,"cell":"rock"},` +
		`{"op":"paint","x":` + itoa(r.X) + `,"y":` + itoa(r.Y+1) + `,"cell":"door"}]}`
	rec, st := do(t, srv, "POST", "/api/edits", body, nil)
	if rec.Code != 200 || st.Made != 2 || !strings.Contains(st.Skipped, "1 of 3 skipped: room 1's floor takes floor or rock") {
		t.Fatalf("batch: %d %+v", rec.Code, st.Skipped)
	}
	if st.Edits != 2 || srv.s.Map.At(r.X+1, r.Y) != dungeon.Rock {
		t.Fatal("pillars not painted")
	}
	if _, st := do(t, srv, "POST", "/api/undo", "{}", nil); st.Edits != 0 || st.CanUndo {
		t.Error("a stroke should undo in one step")
	}
	rec, st = do(t, srv, "POST", "/api/edits", `{"edits":[{"op":"note","room":99}]}`, nil)
	if rec.Code != 400 || !strings.Contains(st.Error, "room 99") || st.CanUndo {
		t.Errorf("all refused: %d %+v", rec.Code, st)
	}
	if rec, st := do(t, srv, "POST", "/api/edits", `{"edits":5}`, nil); rec.Code != 400 || !strings.Contains(st.Error, "bad edits") {
		t.Errorf("bad batch: %d %q", rec.Code, st.Error)
	}
	if _, st := do(t, srv, "GET", "/api/map", "", nil); st.Entrance < 1 || len(st.WayList) != 1 || st.WayList[0].Label != "A" {
		t.Errorf("entrance %d, ways %+v", st.Entrance, st.WayList)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
