package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

func server(t *testing.T) (*Server, *region.Region) {
	t.Helper()
	r, err := region.Generate(region.Options{Seed: 4, Cols: 10, Rows: 8})
	if err != nil {
		t.Fatal(err)
	}
	return New(Source{Region: r}), r
}

func get(h http.Handler, method, host, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+host+path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPageAndMap(t *testing.T) {
	s, r := server(t)
	w := get(s, "GET", "127.0.0.1:8078", "/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/api/map") {
		t.Fatalf("page: %d", w.Code)
	}
	w = get(s, "GET", "localhost:8078", "/api/map")
	var st State
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != 200 {
		t.Fatalf("map: %d %v", w.Code, err)
	}
	if st.Name != r.Name || len(st.Hexes) != len(r.Hexes) || !strings.Contains(st.SVG, `data-hex="0101"`) {
		t.Fatalf("map state incomplete: %q, %d hexes", st.Name, len(st.Hexes))
	}
	sm := r.Settlements[0]
	if info := st.Hexes[sm.Hex]; !strings.HasPrefix(info.Settlement, sm.Name) {
		t.Fatalf("hex %s info %+v lacks %s", sm.Hex, info, sm.Name)
	}
	for _, p := range []string{"/map.svg", "/key.md"} {
		if w := get(s, "GET", "[::1]:8078", p); w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	if w := get(s, "GET", "localhost", "/nope"); w.Code != 404 {
		t.Fatalf("unknown path: %d", w.Code)
	}
}

func TestRefusesOtherHostsAndWrites(t *testing.T) {
	s, _ := server(t)
	if w := get(s, "GET", "evil.example:8078", "/api/map"); w.Code != http.StatusForbidden {
		t.Fatalf("other host: %d", w.Code)
	}
	if w := get(s, "POST", "localhost:8078", "/api/map"); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", w.Code)
	}
}

func TestFileSourceAndOverlay(t *testing.T) {
	r, _ := region.Generate(region.Options{Seed: 4, Cols: 10, Rows: 8})
	path := filepath.Join(t.TempDir(), "r.json")
	if err := r.Save(path); err != nil {
		t.Fatal(err)
	}
	party := r.Settlements[0].Hex
	s := New(Source{Path: path, Overlay: func() (string, []string, error) { return party, []string{party}, nil }})
	var st State
	json.Unmarshal(get(s, "GET", "localhost", "/api/map").Body.Bytes(), &st)
	if st.File != "r.json" || st.Party != party || !strings.Contains(st.SVG, `id="party"`) {
		t.Fatalf("file %q party %q", st.File, st.Party)
	}
	r.Settlements[0].Note = "the baron's seat"
	r.Save(path)
	json.Unmarshal(get(s, "GET", "localhost", "/api/map").Body.Bytes(), &st)
	if !strings.Contains(st.Hexes[party].Settlement, "the baron's seat") {
		t.Fatalf("settlement note missing: %q", st.Hexes[party].Settlement)
	}
	if svg := get(s, "GET", "localhost", "/map.svg").Body.String(); !strings.Contains(svg, `id="party"`) {
		t.Fatalf("/map.svg download missing party overlay")
	}
	// Edits to the file show on the next request.
	r.Name = "Renamed"
	r.Save(path)
	json.Unmarshal(get(s, "GET", "localhost", "/api/map").Body.Bytes(), &st)
	if st.Name != "Renamed" {
		t.Fatalf("name %q after edit", st.Name)
	}
	s = New(Source{Path: path, Overlay: func() (string, []string, error) { return "", nil, errors.New("gone") }})
	json.Unmarshal(get(s, "GET", "localhost", "/api/map").Body.Bytes(), &st)
	if !strings.Contains(st.Error, "gone") {
		t.Fatalf("overlay error not shown: %q", st.Error)
	}
	s = New(Source{Path: filepath.Join(t.TempDir(), "missing.json")})
	if w := get(s, "GET", "localhost", "/api/map"); w.Code != 500 {
		t.Fatalf("missing file: %d", w.Code)
	}
}
