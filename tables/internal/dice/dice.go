// Package dice parses and rolls the small dice expressions that tables use:
// "1d100", "2d6+1", "d4", "(1d6+2)*10", "3d6-1d4".
//
// The grammar and error style follow the recursive-descent parser in
// dm-combat-tracker's internal/dice package (same repo, copied, not
// imported). Only the arithmetic core is kept: named damage parts and
// per-target modifiers are gone, and with them the bugs noted for that
// package in the 2026-12-01 review (B1–B3: a "-" after a named part flipping
// the rest of the sum, named parts added in the wrong direction, a negative
// part clamped to 0). Here every term carries its own sign and nothing is
// clamped, so "10-1d4-5" is 10 minus the d4 minus 5. Results are bounded at
// parse time so chained "*N" factors can't overflow (the review's B7).
//
// The package is pure: no I/O, and the random source is passed in.
package dice

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Limits on one expression. They catch typos like "1d1000000".
const (
	MaxDice   = 100
	MaxSides  = 1000
	MinSides  = 2
	MaxTerms  = 20
	MaxNumber = 10000
	MaxDepth  = 4
	MaxMod    = 10000
	MaxResult = 1_000_000_000
)

// Expr is a parsed expression.
type Expr struct {
	src  string
	root *sumNode
}

// String is the expression in canonical form ("2d6+1").
func (e Expr) String() string {
	if e.root == nil {
		return ""
	}
	return e.root.format()
}

// Min and Max are the smallest and largest values the expression can roll.
func (e Expr) Min() int { lo, _ := e.root.bounds(); return lo }
func (e Expr) Max() int { _, hi := e.root.bounds(); return hi }

// HasDice reports whether the expression rolls anything, as opposed to a
// plain number like "3".
func (e Expr) HasDice() bool { return e.root.hasDice() }

// Result is one roll of an expression.
type Result struct {
	Expr  Expr
	Value int
	faces [][]int // the faces of each dice term, in order
}

// Roll rolls e with r.
func (e Expr) Roll(r *rand.Rand) Result {
	var faces [][]int
	e.root.walk(func(n node) {
		if d, ok := n.(*diceNode); ok {
			f := make([]int, d.count)
			for i := range f {
				f[i] = 1 + r.IntN(d.sides)
			}
			faces = append(faces, f)
		}
	})
	cur := 0
	v := e.root.eval(faces, &cur)
	return Result{Expr: e, Value: v, faces: faces}
}

// Breakdown shows the faces: "2d6+1" rolling 3 and 5 is "[3,5]+1". A plain
// number has no breakdown and gives "".
func (r Result) Breakdown() string {
	if r.Expr.root == nil || !r.Expr.HasDice() {
		return ""
	}
	cur := 0
	return r.Expr.root.breakdown(r.faces, &cur)
}

// String is "2d6+1 = 9 ([3,5]+1)".
func (r Result) String() string {
	if b := r.Breakdown(); b != "" {
		return fmt.Sprintf("%s = %d (%s)", r.Expr, r.Value, b)
	}
	return fmt.Sprintf("%s = %d", r.Expr, r.Value)
}

// --- AST ---------------------------------------------------------------------

type node interface {
	format() string
	bounds() (int, int)
	eval(faces [][]int, cur *int) int
	breakdown(faces [][]int, cur *int) string
	walk(fn func(node))
	hasDice() bool
}

type diceNode struct{ count, sides int }

func (d *diceNode) format() string     { return fmt.Sprintf("%dd%d", d.count, d.sides) }
func (d *diceNode) bounds() (int, int) { return d.count, d.count * d.sides }
func (d *diceNode) walk(fn func(node)) { fn(d) }
func (d *diceNode) hasDice() bool      { return true }
func (d *diceNode) eval(faces [][]int, cur *int) int {
	s := 0
	for _, f := range faces[*cur] {
		s += f
	}
	*cur++
	return s
}
func (d *diceNode) breakdown(faces [][]int, cur *int) string {
	f := faces[*cur]
	*cur++
	parts := make([]string, len(f))
	for i, v := range f {
		parts[i] = strconv.Itoa(v)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

type numNode struct{ v int }

func (n *numNode) format() string                     { return strconv.Itoa(n.v) }
func (n *numNode) bounds() (int, int)                 { return n.v, n.v }
func (n *numNode) walk(fn func(node))                 { fn(n) }
func (n *numNode) hasDice() bool                      { return false }
func (n *numNode) eval([][]int, *int) int             { return n.v }
func (n *numNode) breakdown(_ [][]int, _ *int) string { return strconv.Itoa(n.v) }

type groupNode struct{ inner *sumNode }

func (g *groupNode) format() string     { return "(" + g.inner.format() + ")" }
func (g *groupNode) bounds() (int, int) { return g.inner.bounds() }
func (g *groupNode) walk(fn func(node)) { fn(g); g.inner.walk(fn) }
func (g *groupNode) hasDice() bool      { return g.inner.hasDice() }
func (g *groupNode) eval(faces [][]int, cur *int) int {
	return g.inner.eval(faces, cur)
}
func (g *groupNode) breakdown(faces [][]int, cur *int) string {
	return "(" + g.inner.breakdown(faces, cur) + ")"
}

type mod struct {
	op byte // '*' or '/'
	n  int
}

func (m mod) apply(v int) int {
	if m.op == '*' {
		return v * m.n
	}
	return floorDiv(v, m.n)
}

func floorDiv(a, b int) int {
	if a >= 0 {
		return a / b
	}
	return -((-a + b - 1) / b)
}

type scaledNode struct {
	base node
	mods []mod
}

func (s *scaledNode) format() string {
	var b strings.Builder
	b.WriteString(s.base.format())
	for _, m := range s.mods {
		fmt.Fprintf(&b, "%c%d", m.op, m.n)
	}
	return b.String()
}

// bounds: every factor is >= 0, so each modifier is monotone non-decreasing.
func (s *scaledNode) bounds() (int, int) {
	lo, hi := s.base.bounds()
	for _, m := range s.mods {
		lo, hi = m.apply(lo), m.apply(hi)
	}
	return lo, hi
}
func (s *scaledNode) walk(fn func(node)) { fn(s); s.base.walk(fn) }
func (s *scaledNode) hasDice() bool      { return s.base.hasDice() }
func (s *scaledNode) eval(faces [][]int, cur *int) int {
	v := s.base.eval(faces, cur)
	for _, m := range s.mods {
		v = m.apply(v)
	}
	return v
}
func (s *scaledNode) breakdown(faces [][]int, cur *int) string {
	var b strings.Builder
	b.WriteString(s.base.breakdown(faces, cur))
	for _, m := range s.mods {
		fmt.Fprintf(&b, "%c%d", m.op, m.n)
	}
	return b.String()
}

// term is one signed term of a sum. The sign belongs to this term alone.
type term struct {
	neg  bool
	node node
}

type sumNode struct{ terms []term }

func (s *sumNode) format() string {
	var b strings.Builder
	for i, t := range s.terms {
		switch {
		case t.neg:
			b.WriteByte('-')
		case i > 0:
			b.WriteByte('+')
		}
		b.WriteString(t.node.format())
	}
	return b.String()
}

func (s *sumNode) bounds() (int, int) {
	lo, hi := 0, 0
	for _, t := range s.terms {
		a, b := t.node.bounds()
		if t.neg {
			a, b = -b, -a
		}
		lo, hi = lo+a, hi+b
	}
	return lo, hi
}

func (s *sumNode) walk(fn func(node)) {
	fn(s)
	for _, t := range s.terms {
		t.node.walk(fn)
	}
}

func (s *sumNode) hasDice() bool {
	for _, t := range s.terms {
		if t.node.hasDice() {
			return true
		}
	}
	return false
}

func (s *sumNode) eval(faces [][]int, cur *int) int {
	v := 0
	for _, t := range s.terms {
		x := t.node.eval(faces, cur)
		if t.neg {
			x = -x
		}
		v += x
	}
	return v
}

func (s *sumNode) breakdown(faces [][]int, cur *int) string {
	var b strings.Builder
	for i, t := range s.terms {
		switch {
		case t.neg:
			b.WriteByte('-')
		case i > 0:
			b.WriteByte('+')
		}
		b.WriteString(t.node.breakdown(faces, cur))
	}
	return b.String()
}

// --- parser ------------------------------------------------------------------

// Parse parses s. Spaces are allowed between tokens but not inside one
// ("1d 6" is refused).
func Parse(s string) (Expr, error) {
	p := &parser{src: s}
	p.skipSpace()
	if p.eof() {
		return Expr{}, errors.New("empty dice expression")
	}
	root, err := p.parseSum(0)
	if err != nil {
		return Expr{}, err
	}
	p.skipSpace()
	if !p.eof() {
		if p.peek() == ')' {
			return Expr{}, errors.New("unexpected ')'")
		}
		return Expr{}, p.unexpected()
	}
	if b := bound(root); b > MaxResult {
		return Expr{}, fmt.Errorf("%q could come to more than %d", s, MaxResult)
	}
	return Expr{src: s, root: root}, nil
}

// MustParse is Parse for constants in code and tests.
func MustParse(s string) Expr {
	e, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return e
}

// bound is the largest magnitude n could reach, saturating just past
// MaxResult so the check itself can't overflow.
func bound(n node) int {
	switch n := n.(type) {
	case *diceNode:
		return n.count * n.sides
	case *numNode:
		return n.v
	case *groupNode:
		return bound(n.inner)
	case *scaledNode:
		b := bound(n.base)
		for _, m := range n.mods {
			if m.op == '*' {
				b = min(b*m.n, MaxResult+1)
			}
		}
		return b
	case *sumNode:
		t := 0
		for _, x := range n.terms {
			t = min(t+bound(x.node), MaxResult+1)
		}
		return t
	}
	return 0
}

type parser struct {
	src   string
	pos   int
	terms int
}

func (p *parser) eof() bool  { return p.pos >= len(p.src) }
func (p *parser) peek() byte { return p.src[p.pos] }

func (p *parser) skipSpace() bool {
	start := p.pos
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.pos++
	}
	return p.pos > start
}

func (p *parser) parseSum(depth int) (*sumNode, error) {
	sum := &sumNode{}
	for {
		p.skipSpace()
		neg := false
		if !p.eof() && (p.peek() == '+' || p.peek() == '-') {
			neg = p.peek() == '-'
			p.pos++
		} else if len(sum.terms) > 0 {
			return sum, nil
		}
		n, err := p.parseProduct(depth)
		if err != nil {
			return nil, err
		}
		sum.terms = append(sum.terms, term{neg: neg, node: n})
		save := p.pos
		p.skipSpace()
		if p.eof() || (p.peek() != '+' && p.peek() != '-') {
			p.pos = save
			return sum, nil
		}
	}
}

func (p *parser) parseProduct(depth int) (node, error) {
	a, err := p.parseAtom(depth)
	if err != nil {
		return nil, err
	}
	var mods []mod
	for {
		save := p.pos
		p.skipSpace()
		if p.eof() || (p.peek() != '*' && p.peek() != '/') {
			p.pos = save
			break
		}
		op := p.peek()
		p.pos++
		p.skipSpace()
		digits := p.readDigits()
		if digits == "" {
			return nil, fmt.Errorf("a number is missing after %q", string(op))
		}
		n, err := limit(digits, MaxMod, "for a * or / factor")
		if err != nil {
			return nil, err
		}
		if op == '/' && n == 0 {
			return nil, errors.New("can't divide by 0")
		}
		mods = append(mods, mod{op: op, n: n})
	}
	if len(mods) == 0 {
		return a, nil
	}
	return &scaledNode{base: a, mods: mods}, nil
}

func (p *parser) parseAtom(depth int) (node, error) {
	p.skipSpace()
	if p.eof() {
		return nil, fmt.Errorf("something is missing after %q", strings.TrimSpace(p.src))
	}
	if p.peek() == '(' {
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("brackets nest %d deep at most", MaxDepth)
		}
		p.pos++
		p.skipSpace()
		if !p.eof() && p.peek() == ')' {
			return nil, errors.New("empty brackets")
		}
		inner, err := p.parseSum(depth + 1)
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.eof() {
			return nil, errors.New("missing ')'")
		}
		if p.peek() != ')' {
			return nil, p.unexpected()
		}
		p.pos++
		return &groupNode{inner: inner}, nil
	}
	start := p.pos
	count := p.readDigits()
	if !p.eof() && (p.peek() == 'd' || p.peek() == 'D') {
		p.pos++
		n := 1
		if count != "" {
			var err error
			if n, err = limit(count, MaxDice, "dice in a term"); err != nil {
				return nil, err
			}
			if n < 1 {
				return nil, fmt.Errorf("%q rolls no dice", p.src[start:p.pos])
			}
		}
		sides := p.readDigits()
		if sides == "" {
			return nil, fmt.Errorf("the number of sides is missing after %q", p.src[start:p.pos])
		}
		s, err := limit(sides, MaxSides, "sides on a die")
		if err != nil {
			return nil, err
		}
		if s < MinSides {
			return nil, fmt.Errorf("a die needs %d sides or more", MinSides)
		}
		if err := p.countTerm(); err != nil {
			return nil, err
		}
		return &diceNode{count: n, sides: s}, nil
	}
	if count == "" {
		return nil, p.unexpected()
	}
	v, err := limit(count, MaxNumber, "for a number")
	if err != nil {
		return nil, err
	}
	if err := p.countTerm(); err != nil {
		return nil, err
	}
	return &numNode{v: v}, nil
}

func (p *parser) countTerm() error {
	p.terms++
	if p.terms > MaxTerms {
		return fmt.Errorf("%d terms at most", MaxTerms)
	}
	return nil
}

func (p *parser) readDigits() string {
	start := p.pos
	for !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *parser) unexpected() error {
	r := []rune(p.src[p.pos:])[0]
	before := strings.TrimSpace(p.src[:p.pos])
	if before == "" {
		return fmt.Errorf("dice can't start with %q", r)
	}
	return fmt.Errorf("%q can't follow %q", r, before)
}

func limit(s string, max int, what string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n > max {
		return 0, fmt.Errorf("%d %s at most", max, what)
	}
	return n, nil
}
