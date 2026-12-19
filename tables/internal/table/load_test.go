package table

import (
	"errors"
	"strings"
	"testing"
)

func mustLoad(t *testing.T, files map[string]string) *Set {
	t.Helper()
	s, err := LoadFiles(files)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return s
}

// loadErrs loads files that should fail and returns the error lines.
func loadErrs(t *testing.T, files map[string]string) []string {
	t.Helper()
	_, err := LoadFiles(files)
	if err == nil {
		t.Fatal("load succeeded, want errors")
	}
	var es Errors
	if !errors.As(err, &es) {
		t.Fatalf("error %T %v, want Errors", err, err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Error())
	}
	return out
}

func wantErr(t *testing.T, got []string, want string) {
	t.Helper()
	for _, g := range got {
		if strings.Contains(g, want) {
			return
		}
	}
	t.Errorf("no error contains %q; got:\n  %s", want, strings.Join(got, "\n  "))
}

func TestParseRange(t *testing.T) {
	cases := []struct {
		in     string
		lo, hi int
		err    string
	}{
		{"01-05", 1, 5, ""},
		{"7", 7, 7, ""},
		{"96-00", 96, 100, ""},
		{"00", 100, 100, ""},
		{" 3 - 4 ", 3, 4, ""},
		{"1–5", 1, 5, ""},
		{"-1", -1, -1, ""},
		{"-4--1", -4, -1, ""},
		{"-2-3", -2, 3, ""},
		{" -3 - -1 ", -3, -1, ""},
		{"5-1", 0, 0, "backwards"},
		{"-1--4", 0, 0, "backwards"},
		{"a-3", 0, 0, "whole number"},
		{"3-", 0, 0, "missing"},
		{"", 0, 0, "empty"},
		{"1-2-3", 0, 0, "whole number"},
	}
	for _, c := range cases {
		lo, hi, err := parseRange(c.in)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("parseRange(%q) err %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil || lo != c.lo || hi != c.hi {
			t.Errorf("parseRange(%q) = %d,%d,%v want %d,%d", c.in, lo, hi, err, c.lo, c.hi)
		}
	}
}

func TestLoadKinds(t *testing.T) {
	s := mustLoad(t, map[string]string{
		"hundred.yaml": `
title: Hundred
entries:
  - "01-50": low
  - 51-99: high
  - "00": top
`,
		"bell.yaml": `
dice: 2d6
entries:
  - 2-6: rare
  - range: 7
    text: common
  - 8-12: rare again
`,
		"list.yml":     "entries: [a, b, c]\n",
		"weights.json": `{"name": "Weights", "entries": [{"text": "x", "weight": 3}, "y"]}`,
		"multi.yaml": `
tables:
  - name: one
    entries: [a]
  - name: two
    entries: ["{one}"]
`,
	})
	got := map[string]string{}
	for _, n := range s.Names() {
		tb, _ := s.Table(n)
		got[n] = tb.Kind()
	}
	want := map[string]string{"hundred": "1d100", "bell": "2d6", "list": "list", "weights": "weighted", "one": "list", "two": "list"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("kind of %s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
	tb, _ := s.Table("hundred")
	if tb.Title != "Hundred" || tb.RangeString(tb.Entries[2]) != "00" || tb.RangeString(tb.Entries[0]) != "01-50" {
		t.Errorf("hundred: title %q ranges %q %q", tb.Title, tb.RangeString(tb.Entries[0]), tb.RangeString(tb.Entries[2]))
	}
}

func TestLoadErrorsPointAtLines(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"gap", map[string]string{"t.yaml": "entries:\n  - 01-05: a\n  - 08-00: b\n"},
			[]string{"t.yaml:3:5: gap: nothing covers 06-07"}},
		{"overlap", map[string]string{"t.yaml": "entries:\n  - 1-5: a\n  - 5-6: b\n"},
			[]string{"t.yaml:3:5: 5-6 overlaps 1-5 on line 2"}},
		{"short of the die", map[string]string{"t.yaml": "dice: 1d8\nentries:\n  - 1-5: a\n  - 6-7: b\n"},
			[]string{"t.yaml:4:5: gap: nothing covers 8 after this entry (1d8 rolls 1-8)"}},
		{"beyond the die", map[string]string{"t.yaml": "dice: 2d6\nentries:\n  - 1-12: a\n"},
			[]string{"t.yaml:3:5: 1-12 can't be rolled: 2d6 rolls 2-12 (dice: on line 1)"}},
		{"start without dice", map[string]string{"t.yaml": "entries:\n  - 2-12: a\n"},
			[]string{"t.yaml:1: table \"t\"'s ranges start at 2, so add dice:"}},
		{"missing table", map[string]string{"t.yaml": "entries:\n  - meets a {gobln}\n", "goblin.yaml": "entries: [x]\n"},
			[]string{`t.yaml:2:13: {gobln} refers to table "gobln", which doesn't exist (did you mean goblin?)`}},
		{"mixed kinds", map[string]string{"t.yaml": "entries:\n  - 1-2: a\n  - plain\n"},
			[]string{"t.yaml:3: table \"t\" mixes ranged entries (first on line 2) with weighted or plain ones (first on line 3)"}},
		{"unknown key", map[string]string{"t.yaml": "entires: [a]\n"},
			[]string{`t.yaml:1:1: unknown key "entires"`, "has no entries"}},
		{"colon text", map[string]string{"t.yaml": "entries:\n  - Note: a merchant\n"},
			[]string{`t.yaml:2:5: "Note" isn't a range like 01-05`, "quote the whole entry"}},
		{"unclosed brace", map[string]string{"t.yaml": "entries:\n  - \"a {b\"\n"},
			[]string{`t.yaml:2:8: this "{" is never closed`}},
		{"bad dice", map[string]string{"t.yaml": "entries:\n  - '{1d6+} goblins'\n"},
			[]string{"t.yaml:2:6: bad dice {1d6+}"}},
		{"bad declared dice", map[string]string{"t.yaml": "dice: 1d\nentries:\n  - 1: a\n"},
			[]string{"t.yaml:1:7: bad dice \"1d\""}},
		{"dice on a list", map[string]string{"t.yaml": "dice: 1d6\nentries: [a]\n"},
			[]string{"t.yaml:1:7: dice: is only used with ranged entries"}},
		{"unique too many", map[string]string{"t.yaml": "entries: ['{3 unique g}']\n", "g.yaml": "entries: [a, b]\n"},
			[]string{`{3 unique g} can ask for 3 different entries but "g" has only 2`}},
		{"duplicate name", map[string]string{"a.yaml": "name: x\nentries: [a]\n", "b.yaml": "name: x\nentries: [b]\n"},
			[]string{`b.yaml:1: table "x" is defined twice (first in a.yaml:1)`}},
		{"syntax", map[string]string{"t.yaml": "entries:\n  - a\n - b\n"},
			[]string{"t.yaml:2: can't parse"}},
		{"bad weight", map[string]string{"t.yaml": "entries:\n  - {text: a, weight: 0}\n"},
			[]string{"t.yaml:2:23: weight \"0\" should be a whole number"}},
		{"again only", map[string]string{"t.yaml": "entries: ['{2 again}']\n"},
			[]string{`{again} needs at least one entry in "t" that doesn't say again`}},
		{"block literal", map[string]string{"t.yaml": "entries:\n  - |\n    first line\n    then {nope}\n"},
			[]string{`t.yaml:4: {nope} refers to table "nope"`}},
		{"reserved name again", map[string]string{"again.yaml": "entries: [a]\n"},
			[]string{`"again" is a reserved name`}},
		{"reserved name unique", map[string]string{"t.yaml": "name: unique\nentries: [a]\n"},
			[]string{`t.yaml:1:7: "unique" is a reserved name`}},
		{"trailing slash name", map[string]string{"t.yaml": "name: town/\nentries: [a]\n"},
			[]string{`t.yaml:1:7: "town/" can't name a table`}},
		{"double slash name", map[string]string{"t.yaml": "name: town//rumor\nentries: [a]\n"},
			[]string{`t.yaml:1:7: "town//rumor" can't name a table`}},
		{"duplicate entry key", map[string]string{"t.yaml": "entries:\n  - {text: a, text: b}\n"},
			[]string{`t.yaml:2:15: text: is given twice (first on line 2)`}},
		{"duplicate range key", map[string]string{"t.yaml": "entries:\n  - {range: 1-2, range: 3-4, text: a}\n"},
			[]string{`t.yaml:2:18: range: is given twice (first on line 2)`}},
		{"constant zero dice", map[string]string{"t.yaml": "dice: 1d6*0\nentries:\n  - 0: a\n"},
			[]string{`t.yaml:1:7: dice: 1d6*0 always rolls 0`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := loadErrs(t, c.files)
			for _, w := range c.want {
				wantErr(t, got, w)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	got := loadErrs(t, map[string]string{
		"a.yaml": "entries:\n  - 01-05: a\n  - 08-00: b\n",
		"b.yaml": "entries: ['{missing}']\n",
	})
	if len(got) != 2 || !strings.HasPrefix(got[0], "a.yaml") || !strings.HasPrefix(got[1], "b.yaml") {
		t.Errorf("errors = %q, want one for a.yaml then one for b.yaml", got)
	}
}

// A table that fails to load isn't also reported as missing where it's used.
func TestNoCascadeFromBrokenTable(t *testing.T) {
	got := loadErrs(t, map[string]string{
		"a.yaml": "entries: ['{b}']\n",
		"b.yaml": "entries:\n  - 1-3: x\n  - 5-6: y\n",
	})
	if len(got) != 1 || !strings.Contains(got[0], "gap") {
		t.Errorf("errors = %q, want only b's gap", got)
	}
}

func TestCycleDetection(t *testing.T) {
	got := loadErrs(t, map[string]string{
		"a.yaml":    "entries: ['{b}']\n",
		"b.yaml":    "entries: ['x', '{c}']\n",
		"c.yaml":    "entries: ['then {a}']\n",
		"self.yaml": "entries: ['x', 'again: {self}']\n",
		"ok.yaml":   "entries: ['{b2}', '{b2}']\n",
		"b2.yaml":   "entries: [fine]\n",
	})
	wantErr(t, got, "c.yaml:1:17: reference cycle: a → b → c → a")
	wantErr(t, got, `self.yaml:1:24: table "self" refers to itself; use {again}`)
	if len(got) != 2 {
		t.Errorf("want exactly the two cycles, got %q", got)
	}
}

func TestEscapedBraces(t *testing.T) {
	s := mustLoad(t, map[string]string{"t.yaml": "entries: ['a {{literal}} brace']\n"})
	n, err := s.Roll("t", NewRand(1))
	if err != nil || n.Text() != "a {literal} brace" {
		t.Errorf("got %q, %v", n.Text(), err)
	}
}

func TestSubdirectoryDefaultNames(t *testing.T) {
	s := mustLoad(t, map[string]string{
		"town/rumor.yaml":    "entries: [baker]\n",
		"dungeon/rumor.yaml": "entries: [dragon]\n",
		"mix.yaml":           "entries: ['{town/rumor} and {dungeon/rumor}']\n",
	})
	n, err := s.Roll("mix", NewRand(1))
	if err != nil || n.Text() != "baker and dragon" {
		t.Errorf("got %q, %v", n.Text(), err)
	}
}
