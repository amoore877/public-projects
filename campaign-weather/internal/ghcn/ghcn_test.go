package ghcn

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseStations(t *testing.T) {
	st, err := ParseStations(bytes.NewReader(readFixture(t, "stations.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 6 {
		t.Fatalf("got %d stations, want 6", len(st))
	}
	s, ok := Find(st, "USW00023183")
	if !ok {
		t.Fatal("Phoenix not found")
	}
	if s.Name != "PHOENIX AP" || s.State != "AZ" || !s.GSN || s.WMO != "72278" || s.Lat != 33.4278 || s.Lon != -112.0036 || s.Elev != 339.2 {
		t.Errorf("Phoenix parsed as %+v", s)
	}
	if got := s.Label(); got != "PHOENIX AP, AZ (USW00023183)" {
		t.Errorf("Label = %q", got)
	}
	r, _ := Find(st, "IC000004030")
	if r.Label() != "REYKJAVIK (IC000004030)" {
		t.Errorf("Label = %q", r.Label())
	}
	if c, _ := Find(st, "USW00025379"); c.Net != "CRN" {
		t.Errorf("CRN network = %q", c.Net)
	}
	if _, ok := Find(st, "XX000000000"); ok {
		t.Error("found a missing station")
	}
}

func TestParseStationsErrors(t *testing.T) {
	good := "USW00025333  57.0475 -135.3669    6.1 AK SITKA AP                               70371"
	for name, line := range map[string]string{
		"short": "USW00025333  57.0",
		"lat":   "USW00025333  57.04x5" + good[20:],
		"lon":   good[:21] + "-135.36x9" + good[30:],
		"elev":  good[:31] + "   x.1" + good[37:],
	} {
		if _, err := ParseStations(strings.NewReader(good + "\n\n" + line + "\n")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if field("abc", 10, 12) != "" || field("abcdef", 2, 99) != "bcdef" {
		t.Error("field slicing")
	}
}

func TestSearch(t *testing.T) {
	st, _ := ParseStations(bytes.NewReader(readFixture(t, "stations.txt")))
	got := Search(st, "sitka", 0)
	if len(got) != 3 || got[0].ID != "USW00025333" {
		t.Fatalf("sitka search = %v", got)
	}
	if got := Search(st, "Sitka ak", 1); len(got) != 1 {
		t.Errorf("limit: %d results", len(got))
	}
	if got := Search(st, "Sitka, AK", 1); len(got) != 1 || got[0].ID != "USW00025333" {
		t.Errorf("comma query: %v", got)
	}
	if got := Search(st, "SITKA AP, AK (USW00025333)", 1); len(got) != 1 || got[0].ID != "USW00025333" {
		t.Errorf("label query: %v", got)
	}
	if got := Search(st, ",,,", 0); len(got) != 0 {
		t.Errorf("punctuation-only query: %v", got)
	}
	if got := Search(st, "sitka phoenix", 0); len(got) != 0 {
		t.Errorf("all words must match: %v", got)
	}
	vol := Station{ID: "US1AZMR0001", Name: "PHOENIX 4.4 S"}
	hcn := Station{ID: "USC00000001", Name: "PHOENIX HCN", Net: "HCN"}
	got = Search(append([]Station{vol, hcn}, st...), "phoenix", 0)
	if got[0].ID != "USW00023183" || got[len(got)-1].ID != vol.ID {
		t.Errorf("ranking: %v", got)
	}
}

func TestIsID(t *testing.T) {
	for s, want := range map[string]bool{"USW00025333": true, "IC000004030": true, "sitka": false, "USW0002533": false, "usw00025333": false} {
		if IsID(s) != want {
			t.Errorf("IsID(%q) = %v", s, !want)
		}
	}
}

func TestParseDailyFixture(t *testing.T) {
	obs, err := ParseDaily(bytes.NewReader(readFixture(t, "USW00025333.csv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) < 3600 {
		t.Fatalf("only %d days", len(obs))
	}
	if !obs[0].Date.Equal(time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("first day %v", obs[0].Date)
	}
	for i := 1; i < len(obs); i++ {
		if !obs[i].Date.After(obs[i-1].Date) {
			t.Fatal("not sorted")
		}
	}
	var fog, gust int
	for _, o := range obs {
		if o.Fog {
			fog++
		}
		if o.HasGust {
			gust++
		}
	}
	if fog == 0 || gust == 0 {
		t.Errorf("fog days %d, gust days %d", fog, gust)
	}
}

func TestParseDailyValues(t *testing.T) {
	csv := strings.Join([]string{
		"X,20200101,TMAX,125,,,6,",
		"X,20200101,TMIN,-31,,,6,",
		"X,20200101,PRCP,52,,,6,",
		"X,20200101,SNOW,30,,,6,",
		"X,20200101,SNWD,100,,,6,",
		"X,20200101,WSF5,210,,,6,",
		"X,20200101,WSF2,160,,,6,",
		"X,20200101,AWND,50,,,6,",
		"X,20200101,WT01,1,,,6,",
		"X,20200101,WT03,1,,,6,",
		"X,20200101,WT05,1,,,6,",
		"X,20200101,WT07,1,,,6,",
		"X,20200101,WT11,1,,,6,",
		"X,20200101,WT16,1,,,6,",
		"X,19991231,TMAX,999,,X,6,", // failed QC: dropped
		"",
	}, "\n")
	obs, err := ParseDaily(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 1 {
		t.Fatalf("got %d days", len(obs))
	}
	o := obs[0]
	if o.TMax != 12.5 || o.TMin != -3.1 || o.Prcp != 5.2 || o.Snow != 30 || o.Snwd != 100 || o.Gust != 21 || o.Sustained != 16 {
		t.Errorf("values %+v", o)
	}
	if !(o.Fog && o.Thunder && o.Hail && o.Dust && o.HighWind && o.AnyWT && o.HasTMax && o.HasTMin && o.HasPrcp && o.HasSnow && o.HasSnwd && o.HasGust && o.HasSustained) {
		t.Errorf("flags %+v", o)
	}
}

func TestParseDailyErrors(t *testing.T) {
	for _, s := range []string{"X,2020", "X,2020xx01,TMAX,1,,,,", "X,20200101,TMAX,abc,,,,"} {
		if _, err := ParseDaily(strings.NewReader(s)); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
	// A gzip header with a broken body.
	if _, err := ParseDaily(bytes.NewReader([]byte{0x1f, 0x8b, 0, 0})); err == nil {
		t.Error("bad gzip: no error")
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write([]byte("X,20200101,TMAX,10,,,,\n"))
	zw.Close()
	data := b.Bytes()[:b.Len()-6] // truncated stream
	if _, err := ParseDaily(bytes.NewReader(data)); err == nil {
		t.Error("truncated gzip: no error")
	}
}

func newServer(t *testing.T, hits *int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		switch r.URL.Path {
		case "/ghcnd-stations.txt":
			w.Write(readFixture(t, "stations.txt"))
		case "/by_station/USW00025333.csv.gz":
			w.Write(readFixture(t, "USW00025333.csv.gz"))
		case "/by_station/USW00099999.csv.gz":
			w.Header().Set("Content-Length", "1000")
			w.Write([]byte("short")) // body ends early
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClient(t *testing.T) {
	var hits int32
	srv := newServer(t, &hits)
	c := NewClient(srv.URL, t.TempDir())
	ctx := context.Background()

	st, err := c.Stations(ctx, false)
	if err != nil || len(st) != 6 {
		t.Fatalf("Stations: %v, %d", err, len(st))
	}
	if _, err := c.Stations(ctx, false); err != nil || hits != 1 {
		t.Errorf("second call should use the cache: %v, hits %d", err, hits)
	}
	if _, err := c.Stations(ctx, true); err != nil || hits != 2 {
		t.Errorf("refresh should download: %v, hits %d", err, hits)
	}

	if c.HasDaily("USW00025333") {
		t.Error("HasDaily before fetch")
	}
	if _, err := c.LoadDaily("USW00025333"); err == nil {
		t.Error("LoadDaily before fetch: no error")
	}
	got, err := c.FetchDaily(ctx, "USW00025333", false)
	if err != nil || !got {
		t.Fatalf("FetchDaily: %v %v", got, err)
	}
	if got, _ := c.FetchDaily(ctx, "USW00025333", false); got {
		t.Error("cached file downloaded again")
	}
	if !c.HasDaily("USW00025333") {
		t.Error("HasDaily after fetch")
	}
	obs, err := c.LoadDaily("USW00025333")
	if err != nil || len(obs) < 3600 {
		t.Errorf("LoadDaily: %v, %d days", err, len(obs))
	}

	if _, err := c.FetchDaily(ctx, "sitka", false); err == nil {
		t.Error("bad ID: no error")
	}
	if _, err := c.FetchDaily(ctx, "USW00000000", false); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing station: %v", err)
	}
	if _, err := c.FetchDaily(ctx, "USW00099999", false); err == nil {
		t.Error("short body: no error")
	}
	if c.HasDaily("USW00099999") {
		t.Error("a failed download left a file behind")
	}
}

func TestClientErrors(t *testing.T) {
	var hits int32
	srv := newServer(t, &hits)
	ctx := context.Background()

	// Unreachable server.
	c := NewClient("http://127.0.0.1:1", t.TempDir())
	if _, err := c.Stations(ctx, false); err == nil {
		t.Error("unreachable: no error")
	}
	// Bad URL.
	c = NewClient("http://\x7f", t.TempDir())
	if _, err := c.Stations(ctx, false); err == nil {
		t.Error("bad URL: no error")
	}
	// Cache dir is a file.
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o644)
	c = NewClient(srv.URL, f)
	if _, err := c.Stations(ctx, false); err == nil {
		t.Error("cache dir is a file: no error")
	}
	// Cached station list that can't be parsed, and one that's a directory.
	dir := t.TempDir()
	c = NewClient(srv.URL, dir)
	os.WriteFile(c.StationsPath(), []byte("bad\n"), 0o644)
	if _, err := c.Stations(ctx, false); err == nil {
		t.Error("bad cached list: no error")
	}
	dir = t.TempDir()
	c = NewClient(srv.URL, dir)
	os.MkdirAll(c.StationsPath(), 0o755)
	if _, err := c.Stations(ctx, false); err == nil {
		t.Error("list is a directory: no error")
	}

	if NewClient("", "x").BaseURL != DefaultBaseURL {
		t.Error("default base URL")
	}
	d, err := DefaultCacheDir()
	if err != nil || !strings.HasSuffix(d, "campaign-weather") {
		t.Errorf("DefaultCacheDir = %q, %v", d, err)
	}
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if _, err := DefaultCacheDir(); err == nil {
		t.Log("no error without HOME on this platform")
	}
}
