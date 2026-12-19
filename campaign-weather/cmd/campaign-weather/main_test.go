package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testdata = "../../internal/ghcn/testdata"

// setup points the program at a fixture server and an empty cache.
func setup(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/by_station"), "/")
		if name == "ghcnd-stations.txt" {
			name = "stations.txt"
		}
		b, err := os.ReadFile(filepath.Join(testdata, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	cache := t.TempDir()
	t.Setenv("CAMPAIGN_WEATHER_BASE_URL", srv.URL)
	t.Setenv("CAMPAIGN_WEATHER_CACHE", cache)
	return cache
}

func runCmd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errs := runCmd(t, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s", args, code, errs)
	}
	return out
}

func TestHelpVersion(t *testing.T) {
	setup(t)
	if out := mustRun(t); !strings.Contains(out, "Usage:") {
		t.Error("no usage")
	}
	if out := mustRun(t, "version"); !strings.Contains(out, version) {
		t.Error("no version")
	}
	if code, _, _ := runCmd(t, "nope"); code != 2 {
		t.Errorf("unknown command: exit %d", code)
	}
	if code, _, _ := runCmd(t, "roll", "-h"); code != 0 {
		t.Errorf("roll -h: exit %d", code)
	}
}

func TestStations(t *testing.T) {
	setup(t)
	out := mustRun(t, "stations", "--search", "sitka")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[1], "USW00025333") {
		t.Errorf("stations:\n%s", out)
	}
	if out := mustRun(t, "stations", "phoenix"); !strings.Contains(out, "GSN") {
		t.Errorf("positional search:\n%s", out)
	}
	for _, args := range [][]string{{"stations"}, {"stations", "atlantis"}, {"stations", "--bogus"}} {
		if code, _, _ := runCmd(t, args...); code == 0 {
			t.Errorf("%v: exit 0", args)
		}
	}
}

func TestFetchFitRollCheck(t *testing.T) {
	cache := setup(t)
	out := mustRun(t, "fetch", "sitka")
	if !strings.Contains(out, "2015-01-01 to 2024-12-31") || !strings.Contains(out, "SITKA AP") {
		t.Errorf("fetch:\n%s", out)
	}
	model := filepath.Join(t.TempDir(), "sitka.json")
	out = mustRun(t, "fit", "USW00025333", "--years", "10", "-o", model)
	if !strings.Contains(out, "fitted 2015–2024") || !strings.Contains(out, "Nov ") {
		t.Errorf("fit:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(cache, "models", "USW00025333.json")); err != nil {
		t.Error("model not cached")
	}
	// fetch --refresh invalidates the cached model so stale fits aren't reused.
	mustRun(t, "fetch", "USW00025333", "--refresh")
	if _, err := os.Stat(filepath.Join(cache, "models", "USW00025333.json")); !os.IsNotExist(err) {
		t.Error("fetch --refresh did not invalidate cached model")
	}
	mustRun(t, "fit", "USW00025333", "--years", "10", "-o", model)

	md := mustRun(t, "roll", "USW00025333", "--days", "30", "--seed", "42", "--start-month", "11", "--warmer", "-2C", "--wetter", "20%")
	for _, want := range []string{"# 30 days of weather", "| 30 | 30 November |", "-2.0 °C warmer", "+20% precipitation",
		"Roll again: `campaign-weather roll USW00025333 --days 30 --seed 42 --start-month 11 --warmer -2C --wetter 20%`"} {
		if !strings.Contains(md, want) {
			t.Errorf("roll lacks %q:\n%s", want, md)
		}
	}
	if again := mustRun(t, "roll", "USW00025333", "--days", "30", "--seed", "42", "--start-month", "11", "--warmer", "-2C", "--wetter", "20%"); again != md {
		t.Error("same command, different roll")
	}

	txt := mustRun(t, "roll", "--model", model, "--days", "3", "--seed", "1", "--format", "text", "--units", "imperial",
		"--months", "Hammer,Alturiak,Ches,Tarsakh,Mirtul,Kythorn,Flamerule,Eleasis,Eleint,Marpenoth,Uktar,Nightal",
		"--year", "1492", "--start-month", "12", "--start-day", "31", "--title", "The Sword Coast")
	for _, want := range []string{"The Sword Coast", "Day 1 · 31 Nightal 1492 · ", "Day 2 · 1 Hammer 1493", "°F", "--model " + model, "--start-day 31", "--year 1492", "--format text", "--units imperial", `--title "The Sword Coast"`} {
		if !strings.Contains(txt, want) {
			t.Errorf("text roll lacks %q:\n%s", want, txt)
		}
	}

	js := mustRun(t, "roll", "USW00025333", "--days", "5", "--format", "json")
	var doc struct {
		Days []json.RawMessage `json:"days"`
	}
	if err := json.Unmarshal([]byte(js), &doc); err != nil || len(doc.Days) != 5 {
		t.Errorf("json roll: %v, %d days", err, len(doc.Days))
	}
	if sp := mustRun(t, "roll", "sitka", "--days", "20", "--format", "spark", "--ascii", "--warmer", "9F"); !strings.Contains(sp, "sky    ") || !strings.Contains(sp, "--warmer 5C") {
		t.Errorf("spark roll:\n%s", sp)
	}

	out = mustRun(t, "check", "USW00025333", "--years", "50", "--all")
	if !strings.Contains(out, "checks within tolerance") || !strings.Contains(out, "Dec-Feb") || !strings.Contains(out, "ok   Jan") {
		t.Errorf("check:\n%s", out)
	}
	js = mustRun(t, "check", "--model", model, "--years", "20", "--json")
	var ch struct {
		Checks []struct{ OK bool } `json:"checks"`
	}
	if err := json.Unmarshal([]byte(js), &ch); err != nil || len(ch.Checks) < 50 {
		t.Errorf("check json: %v, %d checks", err, len(ch.Checks))
	}
}

func TestRollFitsOnDemand(t *testing.T) {
	setup(t)
	code, out, errs := runCmd(t, "roll", "phoenix", "--days", "7", "--seed", "5", "--start-month", "7")
	if code != 0 || !strings.Contains(errs, "fitting PHOENIX AP") || !strings.Contains(out, "| 7 | 7 July |") {
		t.Errorf("exit %d\n%s\n%s", code, errs, out)
	}
	// The second roll uses the cached fit.
	if _, _, errs := runCmd(t, "roll", "USW00023183", "--days", "2"); strings.Contains(errs, "fitting") {
		t.Error("fitted again")
	}
	// A random seed is printed so the roll can be repeated.
	if out := mustRun(t, "roll", "USW00023183", "--days", "2", "--format", "text"); !strings.Contains(out, "--seed ") {
		t.Error("no seed in the reproduce line")
	}
}

func TestErrors(t *testing.T) {
	setup(t)
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte(`{"version": 1}`), 0o644)
	for _, args := range [][]string{
		{"fetch"},
		{"fetch", "atlantis"},
		{"fetch", "USW00000000"},
		{"fetch", "--bogus"},
		{"fit", "--bogus"},
		{"fit"},
		{"fit", "USW00000000"},
		{"fit", "USW00025333", "--years", "1", "--end-year", "1900"},
		{"fit", "USW00025333", "-o", "/nonexistent/dir/m.json"},
		{"roll"},
		{"roll", "--bogus"},
		{"roll", "sitka", "--warmer", "hot"},
		{"roll", "sitka", "--wetter", "lots"},
		{"roll", "sitka", "--units", "furlongs"},
		{"roll", "sitka", "--months", "a,b"},
		{"roll", "sitka", "--months", "a,b,c,d,e,f,g,h,i,j,k,"},
		{"roll", "sitka", "--months", "a|b,b,c,d,e,f,g,h,i,j,k,l"},
		{"roll", "sitka", "--format", "pdf"},
		{"roll", "sitka", "--start-month", "13"},
		{"roll", "--model", "/nonexistent.json"},
		{"roll", "--model", bad},
		{"roll", "atlantis"},
		{"check", "--bogus"},
		{"check", "sitka", "--years", "0"},
		{"check", "atlantis"},
	} {
		if code, _, _ := runCmd(t, args...); code == 0 {
			t.Errorf("%v: exit 0", args)
		}
	}
	if code, _, _ := runCmd(t, "roll", "--bogus"); code != 2 {
		t.Errorf("roll --bogus: exit %d, want 2", code)
	}
	if code, _, _ := runCmd(t, "check", "sitka", "--years", "-5"); code != 2 {
		t.Errorf("check --years -5: exit %d, want 2", code)
	}
	if got := quoteArg("/tmp/my model.json"); got != `"/tmp/my model.json"` {
		t.Errorf("quoteArg = %q", got)
	}
}

func TestNoStationList(t *testing.T) {
	// A mirror without the station list still works by ID.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/by_station/USW00025333.csv.gz" {
			b, _ := os.ReadFile(filepath.Join(testdata, "USW00025333.csv.gz"))
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("CAMPAIGN_WEATHER_BASE_URL", srv.URL)
	t.Setenv("CAMPAIGN_WEATHER_CACHE", t.TempDir())
	code, out, errs := runCmd(t, "fetch", "USW00025333")
	if code != 0 || !strings.Contains(errs, "station list unavailable") || !strings.Contains(out, "USW00025333") {
		t.Errorf("exit %d\n%s\n%s", code, out, errs)
	}
	if out := mustRun(t, "roll", "USW00025333", "--days", "2", "--seed", "1"); !strings.Contains(out, "Climate of USW00025333") {
		t.Errorf("roll without names:\n%s", out)
	}
	if code, _, _ := runCmd(t, "fetch", "sitka"); code == 0 {
		t.Error("a name needs the list")
	}
}

func TestEmptyAndCorrupt(t *testing.T) {
	cache := setup(t)
	dir := filepath.Join(cache, "by_station")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "USW00025333.csv.gz"), nil, 0o644)
	if code, _, errs := runCmd(t, "fetch", "USW00025333"); code == 0 || !strings.Contains(errs, "no usable days") {
		t.Errorf("empty file: exit %d %s", code, errs)
	}
	os.WriteFile(filepath.Join(dir, "USW00025333.csv.gz"), []byte("garbage"), 0o644)
	for _, args := range [][]string{{"fetch", "USW00025333"}, {"fit", "USW00025333"}} {
		if code, _, _ := runCmd(t, args...); code == 0 {
			t.Errorf("%v on a corrupt file: exit 0", args)
		}
	}
	// check needs the observations as well as the model.
	m := filepath.Join(t.TempDir(), "m.json")
	os.Remove(filepath.Join(dir, "USW00025333.csv.gz"))
	mustRun(t, "fit", "USW00025333", "-o", m)
	os.WriteFile(filepath.Join(dir, "USW00025333.csv.gz"), []byte("garbage"), 0o644)
	if code, _, _ := runCmd(t, "check", "--model", m); code == 0 {
		t.Error("check on corrupt data: exit 0")
	}
}

func TestParsers(t *testing.T) {
	for in, want := range map[string]float64{"5C": 5, "-3": -3, "9F": 5, "4°C": 4, " 18f ": 10} {
		if got, err := parseTemp(in); err != nil || got != want {
			t.Errorf("parseTemp(%q) = %v, %v", in, got, err)
		}
	}
	for in, want := range map[string]float64{"20%": 0.2, "-30%": -0.3, "50": 0.5} {
		if got, err := parsePct(in); err != nil || got != want {
			t.Errorf("parsePct(%q) = %v, %v", in, got, err)
		}
	}
}

func TestNoCacheDir(t *testing.T) {
	t.Setenv("CAMPAIGN_WEATHER_CACHE", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if code, _, errs := runCmd(t, "stations", "x"); code == 0 {
		t.Logf("this platform found a cache dir anyway: %s", errs)
	}
}
