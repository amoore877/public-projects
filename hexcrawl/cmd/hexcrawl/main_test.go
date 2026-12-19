package main

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

func cli(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestGenAndRender(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "vale")
	code, out, errs := cli(t, "gen", "--seed", "12", "--size", "12x9", "--out", base)
	if code != 0 {
		t.Fatalf("gen: %d %s", code, errs)
	}
	if !strings.Contains(out, "Again: hexcrawl gen --seed 12 --size 12x9") {
		t.Fatalf("gen output: %s", out)
	}
	for _, ext := range []string{".json", ".svg", ".md"} {
		if _, err := os.Stat(base + ext); err != nil {
			t.Fatal(err)
		}
	}
	svg1, _ := os.ReadFile(base + ".svg")
	// Edit the save and re-render.
	r, err := region.Load(base + ".json")
	if err != nil {
		t.Fatal(err)
	}
	r.Settlements[0].Name = "Edited Town"
	r.Save(base + ".json")
	if code, _, errs := cli(t, "render", base+".json"); code != 0 {
		t.Fatalf("render: %d %s", code, errs)
	}
	svg2, _ := os.ReadFile(base + ".svg")
	md, _ := os.ReadFile(base + ".md")
	if bytes.Equal(svg1, svg2) || !strings.Contains(string(svg2), "Edited Town") || !strings.Contains(string(md), "Edited Town") {
		t.Fatal("render didn't pick up the edit")
	}
	code, out, _ = cli(t, "render", "--only", "md", "--md", "-", base+".json")
	if code != 0 || !strings.HasPrefix(out, "# ") {
		t.Fatalf("render md to stdout: %d %q", code, out[:min(40, len(out))])
	}
	// gen refuses to overwrite an existing region unless --force is given.
	if code, _, _ := cli(t, "gen", "--seed", "12", "--size", "12x9", "--out", base); code != 2 {
		t.Fatalf("gen overwrite without --force: exit %d, want 2", code)
	}
	if code, _, errs := cli(t, "gen", "--seed", "12", "--size", "12x9", "--out", base, "--force"); code != 0 {
		t.Fatalf("gen --force: %d %s", code, errs)
	}
}

func TestGenSeedsAreRepeatable(t *testing.T) {
	dir := t.TempDir()
	cli(t, "gen", "--seed", "5", "--size", "8x6", "--out", filepath.Join(dir, "a"))
	cli(t, "gen", "--seed", "5", "--size", "8x6", "--out", filepath.Join(dir, "b.json"))
	a, _ := os.ReadFile(filepath.Join(dir, "a.json"))
	b, _ := os.ReadFile(filepath.Join(dir, "b.json"))
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Fatal("same seed, different files")
	}
	code, out, _ := cli(t, "gen", "--size", "8x6", "--out", filepath.Join(dir, "c"))
	if code != 0 || !strings.Contains(out, "--seed ") {
		t.Fatalf("random seed run: %d %s", code, out)
	}
}

func TestBadArgs(t *testing.T) {
	for _, args := range [][]string{
		{}, {"frobnicate"}, {"gen", "--size", "big"}, {"gen", "--size", "0x0"}, {"gen", "--hex-miles", "0"}, {"gen", "--coast", ""}, {"gen", "--coast", "up"}, {"gen", "stray"},
		{"render"}, {"render", "--only", "png", "x.json"}, {"serve", "a", "b"}, {"serve", "--port", "70000"},
		{"gen", "--size", "120x5"},
	} {
		if code, _, _ := cli(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if code, _, errs := cli(t, "render", filepath.Join(t.TempDir(), "nope.json")); code != 1 || errs == "" {
		t.Errorf("missing file: %d %q", code, errs)
	}
	if code, out, _ := cli(t, "version"); code != 0 || !strings.Contains(out, region.Version) {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, _ := cli(t, "gen", "-h"); code != 0 {
		t.Errorf("gen -h: %d", code)
	}
}

func TestServeWithoutFileGeneratesSeedOne(t *testing.T) {
	old := serveHTTP
	defer func() { serveHTTP = old }()
	var got http.Handler
	serveHTTP = func(ln net.Listener, h http.Handler) error { got = h; return nil }
	code, out, errs := cli(t, "serve", "--port", "0")
	if code != 0 || got == nil {
		t.Fatalf("serve: %d %s", code, errs)
	}
	if !strings.Contains(out, "hexcrawl gen --seed 1 --size 24x18") || !strings.Contains(out, "http://127.0.0.1:") {
		t.Fatalf("serve output: %s", out)
	}
	path := filepath.Join(t.TempDir(), "r.json")
	cli(t, "gen", "--seed", "3", "--size", "8x6", "--out", path)
	if code, out, _ := cli(t, "serve", "--port", "0", path); code != 0 || !strings.Contains(out, path) {
		t.Fatalf("serve file: %d %s", code, out)
	}
	if code, _, _ := cli(t, "serve", "--port", "0", filepath.Join(t.TempDir(), "missing.json")); code != 1 {
		t.Fatalf("serve missing: %d", code)
	}
	if code, _, _ := cli(t, "serve", "--port", "0", "--seed", "99", path); code != 2 {
		t.Fatalf("serve file with --seed: exit %d, want 2", code)
	}
	// serve --journey without REGION.json infers the journey's region, and rejects mismatched region files.
	dir2 := t.TempDir()
	jpath := filepath.Join(dir2, "journey.json")
	r, _ := region.Load(path)
	if code, _, errs := cli(t, "journey", "start", path, "--at", r.Settlements[0].Hex, "--pcs", "Mira", "--state", jpath); code != 0 {
		t.Fatalf("journey start: %d %s", code, errs)
	}
	if code, out, errs := cli(t, "serve", "--port", "0", "--journey", jpath); code != 0 || !strings.Contains(out, "r.json") {
		t.Fatalf("serve --journey infer region: %d %q %s", code, out, errs)
	}
	other := filepath.Join(dir2, "other.json")
	cli(t, "gen", "--seed", "4", "--size", "8x6", "--out", other)
	if code, _, _ := cli(t, "serve", "--port", "0", other, "--journey", jpath); code != 2 {
		t.Fatalf("serve mismatched region+journey: exit %d, want 2", code)
	}
	if code, out, errs := cli(t, "render", "--only", "svg", "--svg", "-", "--journey", jpath, path); code != 0 || !strings.Contains(out, `id="party"`) {
		t.Fatalf("render --journey: %d %s", code, errs)
	}
}
