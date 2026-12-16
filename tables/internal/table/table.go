// Package table loads random tables from a folder of YAML or JSON files,
// checks them strictly, and rolls on them.
//
// A table is either ranged (every entry has a range such as "01-05" and a
// die picks the entry) or weighted (every entry has a weight, 1 when not
// given, so a plain list is a weighted table with equal weights). Entry text
// may hold references in braces: "{npc-trait}", "{2 gem}", "{1d4 unique
// gem}", "{2 again}" (this table again, skipping entries that say again),
// and inline dice "{1d6+1}". "{{" and "}}" are literal braces.
package table

import (
	"fmt"
	"sort"
	"strings"

	"github.com/amoore877/public-projects/tables/internal/dice"
)

// Again is the reserved reference name for "this table again".
const Again = "again"

// Limits.
const (
	MaxDepth = 32    // nested references in one result
	MaxNodes = 10000 // rolls, groups and dice in one result
	MaxCount = 100   // largest count in "{N name}"
)

// Table is one loaded table.
type Table struct {
	Name    string // lower case, unique in its Set
	Title   string // for display; defaults to Name
	File    string
	Line    int
	Ranged  bool
	Dice    dice.Expr // ranged tables only: declared, or 1dN inferred from the ranges
	Entries []Entry   // in file order

	byLo     []int // ranged: entry indexes sorted by Lo
	again    int   // entries that use {again}
	entsLine int
}

// Entry is one row of a table.
type Entry struct {
	Text   string // as written
	Lo, Hi int    // ranged tables
	Weight int    // weighted tables
	File   string
	Line   int
	Col    int

	pieces    []piece
	textLine  int
	textCol   int // 0 when the text spans lines in a way columns can't follow
	textStyle int
	usesAgain bool
}

// RangeString is the entry's range as written in d100 style ("01-05",
// "96-00") on a d100 table, and plainly ("2-4") on any other.
func (t *Table) RangeString(e Entry) string {
	if !t.Ranged {
		return ""
	}
	d100 := t.Dice.Min() == 1 && t.Dice.Max() == 100
	f := func(v int) string {
		switch {
		case d100 && v == 100:
			return "00"
		case d100:
			return fmt.Sprintf("%02d", v)
		}
		return fmt.Sprint(v)
	}
	if e.Lo == e.Hi {
		return f(e.Lo)
	}
	return f(e.Lo) + "-" + f(e.Hi)
}

// Kind is a short description: "d100", "2d6", "weighted", "list".
func (t *Table) Kind() string {
	if t.Ranged {
		return t.Dice.String()
	}
	for _, e := range t.Entries {
		if e.Weight != 1 {
			return "weighted"
		}
	}
	return "list"
}

// Refs lists the distinct table names t refers to (not "again"), sorted.
func (t *Table) Refs() []string {
	seen := map[string]bool{}
	for _, e := range t.Entries {
		for _, p := range e.pieces {
			if p.kind == pieceRef && p.name != Again {
				seen[p.name] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Set is every table in a folder.
type Set struct {
	Dir    string
	tables map[string]*Table
	names  []string
}

// Names lists the table names, sorted.
func (s *Set) Names() []string { return append([]string(nil), s.names...) }

// Table finds a table by name, ignoring case.
func (s *Set) Table(name string) (*Table, bool) {
	t, ok := s.tables[strings.ToLower(name)]
	return t, ok
}

// Suggest is the closest table names to name, for "did you mean" hints.
func (s *Set) Suggest(name string) []string { return suggest(name, s.names) }

func suggest(name string, names []string) []string {
	name = strings.ToLower(name)
	var out []string
	for _, n := range names {
		if d := distance(name, n); d <= 2 || (len(name) >= 3 && (strings.Contains(n, name) || strings.Contains(name, n))) {
			out = append(out, n)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// Error is one problem in a table file, pointing at a line.
type Error struct {
	File string
	Line int // 0 when the whole file is at fault
	Col  int // 0 when unknown
	Msg  string
}

func (e Error) Error() string {
	switch {
	case e.Line == 0:
		return fmt.Sprintf("%s: %s", e.File, e.Msg)
	case e.Col == 0:
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
}

// Errors is every problem found by Load, sorted by file and line.
type Errors []Error

func (es Errors) Error() string {
	lines := make([]string, len(es))
	for i, e := range es {
		lines[i] = e.Error()
	}
	return strings.Join(lines, "\n")
}

func (es Errors) sort() {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
}
