package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runArgs(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestExamplesCheck(t *testing.T) {
	code, out, errs := runArgs(t, "check", "../../examples")
	if code != 0 || !strings.HasPrefix(out, "ok: ") {
		t.Fatalf("check examples: %d %q %q", code, out, errs)
	}
}

func TestRollIsRepeatableWithSeed(t *testing.T) {
	_, a, _ := runArgs(t, "roll", "treasure", "--dir", "../../examples", "--seed", "42", "--times", "20")
	_, b, _ := runArgs(t, "roll", "--seed", "42", "--dir", "../../examples", "treasure", "--times", "20")
	if a == "" || a != b {
		t.Errorf("seeded rolls differ:\n%s\n---\n%s", a, b)
	}
	if n := strings.Count(a, "\n"); n != 20 {
		t.Errorf("%d lines, want 20", n)
	}
	_, tree, _ := runArgs(t, "roll", "tavern", "--dir", "../../examples", "--seed", "1", "--tree")
	if !strings.HasPrefix(tree, "tavern #1: ") || !strings.Contains(tree, "└─ ") {
		t.Errorf("tree output:\n%s", tree)
	}
}

func TestCheckReportsProblems(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("entries:\n  - 01-40: a {missing}\n  - 45-00: b\n"), 0o644)
	code, _, errs := runArgs(t, "check", dir)
	if code != 1 || !strings.Contains(errs, "a.yaml:2:14: {missing}") || !strings.Contains(errs, "a.yaml:3:5: gap: nothing covers 41-44") || !strings.Contains(errs, "2 problems") {
		t.Errorf("check: %d %q", code, errs)
	}
}

func TestUsageErrors(t *testing.T) {
	if code, _, _ := runArgs(t, "frobnicate"); code != 2 {
		t.Errorf("unknown command exit %d", code)
	}
	if code, _, _ := runArgs(t, "roll", "--dir", "../../examples"); code != 2 {
		t.Errorf("roll without a name exit %d", code)
	}
	if code, _, errs := runArgs(t, "roll", "tavrn", "--dir", "../../examples"); code != 1 || !strings.Contains(errs, "did you mean tavern") {
		t.Errorf("roll of a typo: %d %q", code, errs)
	}
	if code, out, _ := runArgs(t, "list", "--dir", "../../examples"); code != 0 || !strings.Contains(out, "treasure") || !strings.Contains(out, "1d100") {
		t.Errorf("list: %d %q", code, out)
	}
	for _, args := range [][]string{{"-h"}, {"--help"}, {"roll", "-h"}, {"check", "-h"}, {"list", "-h"}} {
		if code, out, errs := runArgs(t, args...); code != 0 || !strings.Contains(out, "Usage:") || errs != "" {
			t.Errorf("%v: code=%d out=%q errs=%q", args, code, out, errs)
		}
	}
	if code, out, _ := runArgs(t, "--version"); code != 0 || !strings.Contains(out, version) {
		t.Errorf("--version: %d %q", code, out)
	}
	if code, out, errs := runArgs(t, "roll", "tavern", "--dir", "../../examples"); code != 0 || out == "" || !strings.Contains(errs, "seed: ") {
		t.Errorf("unseeded roll: code=%d out=%q errs=%q", code, out, errs)
	}
}
