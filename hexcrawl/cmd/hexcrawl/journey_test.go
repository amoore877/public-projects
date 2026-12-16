package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJourneyCommands(t *testing.T) {
	old := now
	now = func() time.Time { return time.Date(2026, 1, 2, 19, 30, 0, 0, time.UTC) }
	defer func() { now = old }()
	dir := t.TempDir()
	reg := filepath.Join(dir, "r.json")
	if code, _, errs := cli(t, "gen", "--seed", "1", "--out", reg); code != 0 {
		t.Fatal(errs)
	}
	state := filepath.Join(dir, "j.json")
	weather := filepath.Join("..", "..", "internal", "journey", "testdata", "cw-sitka.md")
	code, out, errs := cli(t, "journey", "start", reg, "--state", state, "--at", "torohurst", "--pcs", "Mira, Thorin",
		"--seed", "4", "--weather", weather, "--weather-day", "2", "--encounter-chance", "default=2,forest=3")
	if code != 0 {
		t.Fatalf("start: %d %s", code, errs)
	}
	if !strings.Contains(out, "Started 2026-01-02 19:30 from Torohurst") || !strings.Contains(out, "Broken cloud, cool") {
		t.Fatalf("start output:\n%s", out)
	}
	if code, _, _ := cli(t, "journey", "start", reg, "--state", state, "--at", "0101", "--pcs", "A"); code != 2 {
		t.Fatal("start replaced an existing journey without --force")
	}
	steps := [][]string{
		{"move", "n", "ne"},
		{"move", "--to", "Kilmark", "--pace", "fast"},
		{"camp"},
		{"rest", "--hours", "3"},
		{"supply", "--rations", "4", "Mira"},
		{"note", "The", "bridge", "is", "out"},
	}
	for _, st := range steps {
		args := append([]string{"journey"}, st...)
		args = append(args, "--state", state)
		if code, _, errs := cli(t, args...); code != 0 {
			t.Fatalf("%v: %d %s", st, code, errs)
		}
	}
	code, out, _ = cli(t, "journey", "status", "--state", state)
	if code != 0 || !strings.Contains(out, "Party in Kilmark (0503)") || !strings.Contains(out, "fast pace") {
		t.Fatalf("status:\n%s", out)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "journey-log.md"))
	for _, want := range []string{"# Journey — The Ros Shire", "## Day 1 (2 November) — Broken cloud, cool", "Pace now fast",
		"Entered Kilmark (0503)", "📝 The bridge is out", "Supplies +4 rations"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("log has no %q", want)
		}
	}
	// The serve overlay reads the journey.
	party, trail, err := journeyOverlay(state)
	if err != nil || party != "0503" || len(trail) < 3 {
		t.Fatalf("overlay %s %d %v", party, len(trail), err)
	}
}

func TestJourneyBadArgs(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "r.json")
	cli(t, "gen", "--seed", "1", "--out", reg)
	state := filepath.Join(dir, "j.json")
	for _, args := range [][]string{
		{"journey"}, {"journey", "fly"},
		{"journey", "start"},
		{"journey", "start", reg, "--state", state, "--pcs", "A"},
		{"journey", "start", reg, "--state", state, "--at", "0101", "--pcs", "A"}, // sea
		{"journey", "start", reg, "--state", state, "--at", "Torohurst", "--pcs", "A", "--encounter-chance", "forest"},
	} {
		if code, _, _ := cli(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if code, _, _ := cli(t, "journey", "status", "--state", state); code != 1 {
		t.Error("status without a journey")
	}
	cli(t, "journey", "start", reg, "--state", state, "--at", "Torohurst", "--pcs", "A")
	for _, args := range [][]string{
		{"move"}, {"move", "up"}, {"move", "--to", "0503", "n"}, {"supply"}, {"note"},
	} {
		a := append([]string{"journey"}, args...)
		if code, _, _ := cli(t, append(a, "--state", state)...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	// Walking into the sea is refused but leaves the journey intact.
	if code, _, errs := cli(t, "journey", "move", "sw", "--state", state); code != 1 || !strings.Contains(errs, "sea") {
		t.Errorf("into the sea: %d %s", code, errs)
	}
	if code, out, _ := cli(t, "journey", "help"); code != 0 || !strings.Contains(out, "journey move") {
		t.Error("journey help")
	}
}

func TestServeWithJourney(t *testing.T) {
	dir := t.TempDir()
	if code, _, _ := cli(t, "serve", "--port", "0", "--journey", filepath.Join(dir, "none.json")); code != 1 {
		t.Error("serve with a missing journey")
	}
}
