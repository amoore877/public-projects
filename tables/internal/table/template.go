package table

import (
	"fmt"
	"strings"

	"github.com/amoore877/public-projects/tables/internal/dice"
)

type pieceKind int

const (
	pieceLit  pieceKind = iota
	pieceDice           // {1d6+1}
	pieceRef            // {name}, {2 name}, {1d4 unique name}, {2 again}
)

type piece struct {
	kind   pieceKind
	lit    string
	src    string // the braces as written, for the tree view
	off    int    // byte offset of '{' in the entry text
	dice   dice.Expr
	count  *dice.Expr // nil: one roll, not a group
	unique bool
	name   string // lower case
}

// parseTemplate splits entry text into literal text and {...} pieces. It
// checks syntax only; whether a referenced table exists is checked later.
// Errors carry the byte offset they point at.
func parseTemplate(s string) ([]piece, error) {
	var out []piece
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, piece{kind: pieceLit, lit: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '{' && i+1 < len(s) && s[i+1] == '{':
			lit.WriteByte('{')
			i++
		case c == '}' && i+1 < len(s) && s[i+1] == '}':
			lit.WriteByte('}')
			i++
		case c == '}':
			return nil, &offsetError{i, `a "}" has no "{" before it (write "}}" for a literal brace)`}
		case c == '{':
			end := strings.IndexAny(s[i+1:], "{}")
			if end < 0 || s[i+1+end] == '{' {
				return nil, &offsetError{i, `this "{" is never closed (write "{{" for a literal brace)`}
			}
			inner := s[i+1 : i+1+end]
			p, err := parseRef(inner)
			if err != nil {
				return nil, &offsetError{i, err.Error()}
			}
			p.src = s[i : i+2+end]
			p.off = i
			flush()
			out = append(out, p)
			i += 1 + end
		default:
			lit.WriteByte(c)
		}
	}
	flush()
	return out, nil
}

type offsetError struct {
	off int
	msg string
}

func (e *offsetError) Error() string { return e.msg }

// parseRef reads what is inside one pair of braces.
func parseRef(inner string) (piece, error) {
	s := strings.TrimSpace(inner)
	if s == "" {
		return piece{}, fmt.Errorf("empty braces {}")
	}
	f := strings.Fields(s)
	if len(f) == 1 && looksLikeDice(s) || len(f) > 1 && looksLikeDice(f[0]) && !validName(f[len(f)-1]) {
		e, err := dice.Parse(s)
		if err != nil {
			return piece{}, fmt.Errorf("bad dice {%s}: %v", s, err)
		}
		return piece{kind: pieceDice, dice: e}, nil
	}
	if e, err := dice.Parse(s); err == nil {
		return piece{kind: pieceDice, dice: e}, nil
	}
	p := piece{kind: pieceRef}
	switch len(f) {
	case 1:
		p.name = f[0]
	case 2:
		if strings.EqualFold(f[0], "unique") {
			return piece{}, fmt.Errorf("{%s} needs a count first, like {2 unique %s}", s, f[1])
		}
		p.name = f[1]
	case 3:
		if !strings.EqualFold(f[1], "unique") {
			return piece{}, fmt.Errorf(`{%s}: expected {count name} or {count unique name}`, s)
		}
		p.name, p.unique = f[2], true
	default:
		return piece{}, fmt.Errorf(`{%s}: expected {name}, {count name} or {count unique name}`, s)
	}
	if len(f) > 1 {
		e, err := dice.Parse(f[0])
		if err != nil {
			return piece{}, fmt.Errorf("the count %q in {%s} isn't a number or dice: %v", f[0], s, err)
		}
		if e.Min() < 0 {
			return piece{}, fmt.Errorf("the count %s in {%s} can be negative", e, s)
		}
		if e.Max() > MaxCount {
			return piece{}, fmt.Errorf("the count %s in {%s} can exceed %d", e, s, MaxCount)
		}
		p.count = &e
	}
	if !validName(p.name) {
		return piece{}, fmt.Errorf("%q isn't a table name (letters, digits, '-', '_' and '/', starting with a letter)", p.name)
	}
	p.name = strings.ToLower(p.name)
	return p, nil
}

// looksLikeDice is true for text that can only be meant as dice: it starts
// with a digit, a bracket or a sign, or is "d" followed by a digit.
func looksLikeDice(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	if c >= '0' && c <= '9' || c == '(' || c == '-' || c == '+' {
		return true
	}
	return (c == 'd' || c == 'D') && len(s) > 1 && s[1] >= '0' && s[1] <= '9'
}

// validName reports whether s can name a table. Names that would read as
// dice ("d6") are refused so "{d6}" is never ambiguous.
func validName(s string) bool {
	if s == "" || looksLikeDice(s) || strings.HasSuffix(s, "/") || strings.Contains(s, "//") {
		return false
	}
	c := s[0]
	if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '/') {
			return false
		}
	}
	return true
}

func reservedName(s string) bool {
	return strings.EqualFold(s, Again) || strings.EqualFold(s, "unique")
}
