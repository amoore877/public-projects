package table

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/amoore877/public-projects/tables/internal/dice"
)

// Load reads every .yaml, .yml and .json file under dir (skipping hidden
// files and folders) and checks the tables strictly. On any problem it
// returns Errors listing all of them, each pointing at a file and line.
func Load(dir string) (*Set, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if path != dir && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".yaml", ".yml", ".json":
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	l := &loader{set: &Set{Dir: dir, tables: map[string]*Table{}}}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			l.errf(f, 0, 0, "%v", err)
			continue
		}
		l.file(f, b)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no .yaml, .yml or .json table files", dir)
	}
	l.link()
	if len(l.errs) > 0 {
		l.errs.sort()
		return nil, l.errs
	}
	return l.set, nil
}

// LoadFiles is Load for in-memory files (name → content), for tests.
func LoadFiles(files map[string]string) (*Set, error) {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	l := &loader{set: &Set{tables: map[string]*Table{}}}
	for _, n := range names {
		l.file(n, []byte(files[n]))
	}
	l.link()
	if len(l.errs) > 0 {
		l.errs.sort()
		return nil, l.errs
	}
	return l.set, nil
}

type loader struct {
	set    *Set
	errs   Errors
	broken map[string]bool // tables that failed to load, so references to them aren't reported again
}

func (l *loader) errf(file string, line, col int, format string, args ...any) {
	l.errs = append(l.errs, Error{File: file, Line: line, Col: col, Msg: fmt.Sprintf(format, args...)})
}

func (l *loader) errAt(file string, n *yaml.Node, format string, args ...any) {
	l.errf(file, n.Line, n.Column, format, args...)
}

func (l *loader) file(path string, b []byte) {
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			l.errf(path, 0, 0, "the file is empty")
			return
		}
		l.syntaxErr(path, err)
		return
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		l.errf(path, extra.Line, 0, "only one YAML document per file; put several tables under a tables: list instead")
	}
	root := deref(&doc)
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = deref(root.Content[0])
	}
	if root.Kind != yaml.MappingNode {
		l.errAt(path, root, "a table file holds a mapping with entries: (or a tables: list), not a %s", kindName(root))
		return
	}
	if list := lookup(root, "tables"); list != nil {
		if len(root.Content) != 2 {
			l.errAt(path, root, "a file with tables: holds nothing else")
		}
		list = deref(list)
		if list.Kind != yaml.SequenceNode {
			l.errAt(path, list, "tables: is a list of tables")
			return
		}
		if len(list.Content) == 0 {
			l.errAt(path, list, "tables: is empty")
		}
		for _, t := range list.Content {
			l.table(path, deref(t), true)
		}
		return
	}
	l.table(path, root, false)
}

// syntaxErr turns a YAML parse error into a line-pointing Error.
func (l *loader) syntaxErr(path string, err error) {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "yaml: ")
	line := 0
	if strings.HasPrefix(msg, "line ") {
		rest := msg[len("line "):]
		if i := strings.Index(rest, ":"); i > 0 {
			if n, e := strconv.Atoi(rest[:i]); e == nil {
				line, msg = n, strings.TrimSpace(rest[i+1:])
			}
		}
	}
	l.errf(path, line, 0, "can't parse: %s", msg)
}

var tableKeys = map[string]bool{"name": true, "title": true, "dice": true, "entries": true}

func (l *loader) table(path string, m *yaml.Node, inList bool) {
	if m.Kind != yaml.MappingNode {
		l.errAt(path, m, "a table is a mapping with name: and entries:, not a %s", kindName(m))
		return
	}
	t := &Table{File: path, Line: m.Line}
	seen := map[string]*yaml.Node{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], deref(m.Content[i+1])
		if prev, dup := seen[k.Value]; dup {
			l.errAt(path, k, "%s: is given twice (first on line %d)", k.Value, prev.Line)
			continue
		}
		seen[k.Value] = k
		if !tableKeys[k.Value] {
			l.errAt(path, k, "unknown key %q (a table has name, title, dice and entries)", k.Value)
			continue
		}
		if k.Value != "entries" && v.Kind != yaml.ScalarNode {
			l.errAt(path, v, "%s: should be a single value, not a %s", k.Value, kindName(v))
			delete(seen, k.Value)
		}
	}
	if n := lookup(m, "name"); n != nil && seen["name"] != nil {
		t.Name = strings.TrimSpace(n.Value)
		switch {
		case reservedName(t.Name):
			l.errAt(path, n, "%q is a reserved name and can't name a table", t.Name)
			return
		case !validName(t.Name):
			l.errAt(path, n, "%q can't name a table: use letters, digits, '-', '_' and '/', starting with a letter (and not dice like d6)", t.Name)
			return
		}
	} else if inList {
		l.errAt(path, m, "a table under tables: needs a name:")
		return
	} else {
		rel := path
		if l.set.Dir != "" {
			if r, err := filepath.Rel(l.set.Dir, path); err == nil {
				rel = r
			}
		}
		rel = filepath.ToSlash(rel)
		t.Name = strings.TrimSuffix(rel, filepath.Ext(rel))
		switch {
		case reservedName(t.Name):
			l.errf(path, 0, 0, "%q is a reserved name and can't name a table; add name: or rename the file", t.Name)
			return
		case !validName(t.Name):
			l.errf(path, 0, 0, "the file name %q can't name a table; add name: or rename the file (letters, digits, '-', '_', '/', starting with a letter)", rel)
			return
		}
	}
	t.Name = strings.ToLower(t.Name)
	added := false
	defer func() {
		if !added {
			if l.broken == nil {
				l.broken = map[string]bool{}
			}
			l.broken[t.Name] = true
		}
	}()
	t.Title = t.Name
	if n := lookup(m, "title"); n != nil && seen["title"] != nil && strings.TrimSpace(n.Value) != "" {
		t.Title = strings.TrimSpace(n.Value)
	}
	var diceNode *yaml.Node
	if n := lookup(m, "dice"); n != nil && seen["dice"] != nil {
		diceNode = n
		e, err := dice.Parse(n.Value)
		if err != nil {
			l.errAt(path, n, "bad dice %q: %v", n.Value, err)
			diceNode = nil
		} else if !e.HasDice() {
			l.errAt(path, n, "dice: %s rolls nothing; give dice like 1d100 or 2d6", e)
			diceNode = nil
		} else if e.Min() == e.Max() {
			l.errAt(path, n, "dice: %s always rolls %d; give dice like 1d100 or 2d6", e, e.Min())
			diceNode = nil
		} else {
			t.Dice = e
		}
	}
	ents := lookup(m, "entries")
	if ents == nil {
		l.errAt(path, m, "table %q has no entries:", t.Name)
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "entries" {
			t.entsLine = m.Content[i].Line
		}
	}
	if ents.Kind != yaml.SequenceNode {
		l.errAt(path, ents, "entries: is a list, not a %s", kindName(ents))
		return
	}
	if len(ents.Content) == 0 {
		l.errAt(path, ents, "entries: is empty")
		return
	}
	ranged, weighted := 0, 0
	var firstRanged, firstWeighted int
	for _, en := range ents.Content {
		e, ok := l.entry(path, deref(en))
		if !ok {
			continue
		}
		if e.Weight == 0 {
			if ranged == 0 {
				firstRanged = e.Line
			}
			ranged++
		} else {
			if weighted == 0 {
				firstWeighted = e.Line
			}
			weighted++
		}
		t.Entries = append(t.Entries, e)
	}
	if ranged > 0 && weighted > 0 {
		l.errf(path, max(firstRanged, firstWeighted), 0, "table %q mixes ranged entries (first on line %d) with weighted or plain ones (first on line %d); use one kind", t.Name, firstRanged, firstWeighted)
		return
	}
	if len(t.Entries) != len(ents.Content) {
		return // entry errors already reported
	}
	t.Ranged = ranged > 0
	if !t.Ranged && diceNode != nil {
		l.errAt(path, diceNode, "dice: is only used with ranged entries like \"01-05\": text")
	}
	if t.Ranged {
		l.ranges(t, diceNode)
	}
	added = true
	l.add(t)
}

// entry reads one item of entries:. Weight 0 marks a ranged entry.
func (l *loader) entry(path string, n *yaml.Node) (Entry, bool) {
	e := Entry{File: path, Line: n.Line, Col: n.Column}
	switch n.Kind {
	case yaml.ScalarNode:
		e.Weight = 1
		l.setText(&e, n)
		return e, true
	case yaml.MappingNode:
	default:
		l.errAt(path, n, "an entry is text, \"range\": text, or a mapping with text:, not a %s", kindName(n))
		return e, false
	}
	keys := map[string]*yaml.Node{}
	seen := map[string]*yaml.Node{}
	dupKey := false
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if prev, dup := seen[k.Value]; dup {
			l.errAt(path, k, "%s: is given twice (first on line %d)", k.Value, prev.Line)
			dupKey = true
			continue
		}
		seen[k.Value] = k
		keys[k.Value] = n.Content[i+1]
	}
	if dupKey {
		return e, false
	}
	_, hasText := keys["text"]
	if len(n.Content) == 2 && !hasText && keys["weight"] == nil && keys["range"] == nil {
		// "01-05": text
		k, v := n.Content[0], deref(n.Content[1])
		lo, hi, err := parseRange(k.Value)
		if err != nil {
			l.errAt(path, k, "%q isn't a range like 01-05: %v (if this is text containing \": \", quote the whole entry)", k.Value, err)
			return e, false
		}
		if v.Kind != yaml.ScalarNode {
			l.errAt(path, v, "the text for %s should be a single value, not a %s", k.Value, kindName(v))
			return e, false
		}
		e.Lo, e.Hi = lo, hi
		l.setText(&e, v)
		return e, true
	}
	ok := true
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		switch k.Value {
		case "text", "weight", "range":
		default:
			l.errAt(path, k, "unknown entry key %q (an entry has text, and weight or range)", k.Value)
			ok = false
		}
	}
	if !hasText {
		l.errAt(path, n, "this entry has no text:")
		return e, false
	}
	if !ok {
		return e, false
	}
	if tn := deref(keys["text"]); tn.Kind != yaml.ScalarNode {
		l.errAt(path, tn, "text: should be a single value, not a %s", kindName(tn))
		return e, false
	} else {
		l.setText(&e, tn)
	}
	w, r := keys["weight"], keys["range"]
	switch {
	case w != nil && r != nil:
		l.errAt(path, r, "an entry has a weight or a range, not both")
		return e, false
	case r != nil:
		lo, hi, err := parseRange(r.Value)
		if err != nil {
			l.errAt(path, r, "%q isn't a range like 01-05: %v", r.Value, err)
			return e, false
		}
		e.Lo, e.Hi = lo, hi
	case w != nil:
		v, err := strconv.Atoi(strings.TrimSpace(w.Value))
		if err != nil || v < 1 || v > 1_000_000 {
			l.errAt(path, w, "weight %q should be a whole number from 1 to 1000000", w.Value)
			return e, false
		}
		e.Weight = v
	default:
		e.Weight = 1
	}
	return e, true
}

// setText stores the entry text and parses its references, reporting a
// syntax error at the line and column of the offending brace.
func (l *loader) setText(e *Entry, n *yaml.Node) {
	if n.Tag == "!!null" {
		e.Text = ""
	} else {
		e.Text = strings.TrimSpace(n.Value)
	}
	e.textLine, e.textStyle = n.Line, int(n.Style)
	e.textCol = n.Column
	if n.Style == yaml.DoubleQuotedStyle || n.Style == yaml.SingleQuotedStyle {
		e.textCol++
	}
	// Trimming leading space shifts offsets; account for it.
	lead := len(n.Value) - len(strings.TrimLeft(n.Value, " \t\r\n"))
	e.textCol += lead
	ps, err := parseTemplate(e.Text)
	if err != nil {
		var oe *offsetError
		errors.As(err, &oe)
		line, col := e.pos(oe.off)
		l.errf(e.File, line, col, "%s", oe.msg)
		return
	}
	e.pieces = ps
	for _, p := range ps {
		if p.kind == pieceRef && p.name == Again {
			e.usesAgain = true
		}
	}
}

// pos maps a byte offset in the entry text to a file line and column. A
// plain or quoted scalar on one line maps exactly (escapes aside); a
// literal block maps to the right line; anything else points at the
// text's first line.
func (e *Entry) pos(off int) (int, int) {
	before := e.Text[:min(off, len(e.Text))]
	nl := strings.Count(before, "\n")
	switch {
	case nl == 0 && yaml.Style(e.textStyle)&(yaml.LiteralStyle|yaml.FoldedStyle) == 0:
		return e.textLine, e.textCol + off
	case yaml.Style(e.textStyle)&yaml.LiteralStyle != 0:
		return e.textLine + 1 + nl, 0
	}
	return e.textLine, 0
}

// parseRange reads "01-05", "7", "96-00" ("00" is 100), "-2-3", or "1–5" (en dash).
func parseRange(s string) (int, int, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("–", "-", "—", "-").Replace(s)
	if s == "" {
		return 0, 0, errors.New("it is empty")
	}
	num := func(x string) (int, error) {
		x = strings.TrimSpace(x)
		if x == "00" {
			return 100, nil
		}
		if x == "" {
			return 0, errors.New("a number is missing")
		}
		neg := false
		digits := x
		if strings.HasPrefix(digits, "-") {
			neg = true
			digits = digits[1:]
		}
		if digits == "" {
			return 0, fmt.Errorf("%q isn't a whole number", x)
		}
		for _, c := range digits {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("%q isn't a whole number", x)
			}
		}
		v, err := strconv.Atoi(digits)
		if err != nil || v > dice.MaxResult {
			return 0, fmt.Errorf("%q is too large", x)
		}
		if neg {
			v = -v
		}
		return v, nil
	}
	a, b, isRange := s, "", false
	if i := strings.IndexByte(s[1:], '-'); i >= 0 {
		a, b, isRange = s[:i+1], s[i+2:], true
	}
	lo, err := num(a)
	if err != nil {
		return 0, 0, err
	}
	hi := lo
	if isRange {
		if hi, err = num(b); err != nil {
			return 0, 0, err
		}
	}
	if hi < lo {
		return 0, 0, fmt.Errorf("it runs backwards (%d is more than %d)", lo, hi)
	}
	return lo, hi, nil
}

// ranges infers the die when none is declared and checks that the ranges
// cover every value it can roll exactly once.
func (l *loader) ranges(t *Table, diceNode *yaml.Node) {
	idx := make([]int, len(t.Entries))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return t.Entries[idx[a]].Lo < t.Entries[idx[b]].Lo })
	t.byLo = idx
	first, last := t.Entries[idx[0]], t.Entries[idx[0]]
	for _, i := range idx {
		if t.Entries[i].Hi > last.Hi {
			last = t.Entries[i]
		}
	}
	if diceNode == nil {
		if first.Lo != 1 {
			l.errf(t.File, t.entsLine, 0, "table %q's ranges start at %d, so add dice: to say what to roll", t.Name, first.Lo)
			return
		}
		if last.Hi < dice.MinSides || last.Hi > dice.MaxSides {
			l.errf(t.File, t.entsLine, 0, "table %q's ranges run 1-%d; add dice: to say what to roll", t.Name, last.Hi)
			return
		}
		t.Dice = dice.MustParse("1d" + strconv.Itoa(last.Hi))
	}
	lo, hi := t.Dice.Min(), t.Dice.Max()
	where := ""
	if diceNode != nil {
		where = fmt.Sprintf(" (dice: on line %d)", diceNode.Line)
	}
	prev := -1
	for _, i := range idx {
		e := t.Entries[i]
		if e.Lo < lo || e.Hi > hi {
			l.errf(e.File, e.Line, e.Col, "%s can't be rolled: %s rolls %d-%d%s", t.RangeString(e), t.Dice, lo, hi, where)
		}
		switch {
		case prev < 0:
			if e.Lo > lo {
				l.errf(e.File, e.Line, e.Col, "gap: nothing covers %s before this entry (%s rolls %d-%d)", span(t, lo, e.Lo-1), t.Dice, lo, hi)
			}
		case e.Lo <= t.Entries[prev].Hi:
			p := t.Entries[prev]
			l.errf(e.File, e.Line, e.Col, "%s overlaps %s on line %d", t.RangeString(e), t.RangeString(p), p.Line)
		case e.Lo > t.Entries[prev].Hi+1:
			l.errf(e.File, e.Line, e.Col, "gap: nothing covers %s", span(t, t.Entries[prev].Hi+1, e.Lo-1))
		}
		if prev < 0 || e.Hi > t.Entries[prev].Hi {
			prev = i
		}
	}
	if top := t.Entries[prev].Hi; top < hi {
		l.errf(t.File, t.Entries[prev].Line, t.Entries[prev].Col, "gap: nothing covers %s after this entry (%s rolls %d-%d)", span(t, top+1, hi), t.Dice, lo, hi)
	}
}

func span(t *Table, a, b int) string {
	return t.RangeString(Entry{Lo: a, Hi: b})
}

func (l *loader) add(t *Table) {
	if prev, dup := l.set.tables[t.Name]; dup {
		l.errf(t.File, t.Line, 0, "table %q is defined twice (first in %s:%d)", t.Name, prev.File, prev.Line)
		return
	}
	l.set.tables[t.Name] = t
	l.set.names = append(l.set.names, t.Name)
}

func lookup(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return deref(m.Content[i+1])
		}
	}
	return nil
}

func deref(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}

func kindName(n *yaml.Node) string {
	switch n.Kind {
	case yaml.SequenceNode:
		return "list"
	case yaml.MappingNode:
		return "mapping"
	case yaml.ScalarNode:
		return "single value"
	}
	return "document"
}
