package table

import (
	"fmt"
	"sort"
	"strings"
)

// link checks what needs every table loaded: that references name real
// tables, that unique counts fit, and that no reference chain loops.
func (l *loader) link() {
	sort.Strings(l.set.names)
	for _, name := range l.set.names {
		t := l.set.tables[name]
		for i := range t.Entries {
			if t.Entries[i].usesAgain {
				t.again++
			}
		}
		for i := range t.Entries {
			e := &t.Entries[i]
			for _, p := range e.pieces {
				if p.kind != pieceRef {
					continue
				}
				line, col := e.pos(p.off)
				target, avail := t, len(t.Entries)-t.again
				if p.name == Again {
					if avail == 0 {
						l.errf(e.File, line, col, "{again} needs at least one entry in %q that doesn't say again", t.Name)
						continue
					}
				} else {
					var ok bool
					target, ok = l.set.tables[p.name]
					if !ok && l.broken[p.name] {
						continue // its own errors are already reported
					}
					if !ok {
						msg := fmt.Sprintf("%s refers to table %q, which doesn't exist", p.src, p.name)
						if s := l.set.Suggest(p.name); len(s) > 0 {
							msg += fmt.Sprintf(" (did you mean %s?)", strings.Join(s, ", "))
						}
						l.errf(e.File, line, col, "%s", msg)
						continue
					}
					avail = len(target.Entries)
				}
				if p.unique && p.count != nil && p.count.Max() > avail {
					l.errf(e.File, line, col, "%s can ask for %d different entries but %q has only %d", p.src, p.count.Max(), target.Name, avail)
				}
			}
		}
	}
	l.cycles()
}

type edge struct {
	to        string
	file      string
	line, col int
}

// cycles finds every reference loop, reporting each once at the reference
// that closes it. "{again}" is the sanctioned way for a table to use
// itself, so it isn't an edge.
func (l *loader) cycles() {
	graph := map[string][]edge{}
	for _, name := range l.set.names {
		t := l.set.tables[name]
		for i := range t.Entries {
			e := &t.Entries[i]
			for _, p := range e.pieces {
				if p.kind == pieceRef && p.name != Again {
					if _, ok := l.set.tables[p.name]; ok {
						line, col := e.pos(p.off)
						graph[name] = append(graph[name], edge{p.name, e.File, line, col})
					}
				}
			}
		}
	}
	const (
		white = iota
		grey
		black
	)
	colour := map[string]int{}
	var stack []string
	reported := map[string]bool{}
	var visit func(n string)
	visit = func(n string) {
		colour[n] = grey
		stack = append(stack, n)
		for _, e := range graph[n] {
			switch colour[e.to] {
			case white:
				visit(e.to)
			case grey:
				i := len(stack) - 1
				for stack[i] != e.to {
					i--
				}
				loop := append(append([]string(nil), stack[i:]...), e.to)
				key := canonical(loop[:len(loop)-1])
				if !reported[key] {
					reported[key] = true
					if len(loop) == 2 {
						l.errf(e.file, e.line, e.col, "table %q refers to itself; use {again} to roll on the same table", n)
					} else {
						l.errf(e.file, e.line, e.col, "reference cycle: %s", strings.Join(loop, " → "))
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		colour[n] = black
	}
	for _, n := range l.set.names {
		if colour[n] == white {
			visit(n)
		}
	}
}

// canonical names a loop by its members in rotation order starting from
// the smallest, so the same loop found twice is reported once.
func canonical(loop []string) string {
	best := 0
	for i := range loop {
		if loop[i] < loop[best] {
			best = i
		}
	}
	return strings.Join(append(append([]string(nil), loop[best:]...), loop[:best]...), ">")
}
