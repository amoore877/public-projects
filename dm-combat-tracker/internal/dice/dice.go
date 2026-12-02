// Package dice parses and rolls dice expressions such as "2d6+2+1d4",
// "(2d6+3)/2", and "1d6+3 fire/2 + 1d6 poison*2" (DR1–DR4, DD1–DD4, D46, D50–D53).
// It is pure: no I/O, and the random source is passed in.
package dice

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Limits on an expression (D46, DD1–DD2). They catch typos like "20d" or
// "1d2000" and keep a roll's breakdown short enough to read.
const (
	MaxDice   = 100   // dice in one term
	MaxSides  = 1000  // sides on one die
	MinSides  = 2     // a one-sided die isn't a roll
	MaxTerms  = 20    // dice/number terms in one expression
	MaxNumber = 10000 // a whole-number term
	MaxDepth  = 4     // nested bracket levels
	MaxMod    = 100   // *N or /N factor
	MaxParts  = 8     // named parts in one expression
	// MaxResult bounds what an expression could ever come to, either way,
	// so chained modifiers ("*100*100*…") can't overflow. Per-target
	// modifiers saturate at it too.
	MaxResult = 1_000_000_000
)

// Mod is a multiplicative (*N) or floor-division (/N) modifier (DD1, D50).
type Mod struct {
	Op byte // '*' or '/'
	N  int  // 0..MaxMod (/0 refused)
}

func (m Mod) String() string { return fmt.Sprintf("%c%d", m.Op, m.N) }

func (m Mod) apply(v int) int {
	if m.Op == '*' {
		return v * m.N
	}
	return floorDiv(v, m.N)
}

func floorDiv(a, b int) int {
	if a >= 0 {
		return a / b
	}
	return -((-a + b - 1) / b)
}

// TargetMod is a per-target modifier applied after the expression's own
// modifiers (DD4, D53). An empty Part applies to every part separately.
type TargetMod struct {
	Part string // "" for all parts; matched case-insensitively
	Op   byte   // '*' or '/'
	N    int
}

func (m TargetMod) String() string {
	if m.Part == "" {
		return fmt.Sprintf("%c%d", m.Op, m.N)
	}
	return fmt.Sprintf("%s%c%d", m.Part, m.Op, m.N)
}

// Node is one AST node in a dice expression.
type Node interface {
	format() string
}

// DiceNode rolls Count dice of Sides sides.
type DiceNode struct {
	Count int
	Sides int
}

func (d *DiceNode) format() string {
	return fmt.Sprintf("%dd%d", d.Count, d.Sides)
}

// NumNode is a whole-number constant.
type NumNode struct {
	Value int
}

func (n *NumNode) format() string { return strconv.Itoa(n.Value) }

// GroupNode is a bracketed sum: (sum).
type GroupNode struct {
	Inner *SumNode
}

func (g *GroupNode) format() string { return "(" + g.Inner.format() + ")" }

// ScaledNode applies one or more *N or /N modifiers to Base.
type ScaledNode struct {
	Base Node
	Mods []Mod
}

func (s *ScaledNode) format() string {
	var b strings.Builder
	b.WriteString(s.Base.format())
	for _, m := range s.Mods {
		b.WriteString(m.String())
	}
	return b.String()
}

// SignedTerm is one signed term inside a SumNode.
type SignedTerm struct {
	Sign int // +1 or -1
	Node Node
}

// SumNode is a sum/difference of terms.
type SumNode struct {
	Terms []SignedTerm
}

func (s *SumNode) format() string {
	var b strings.Builder
	for i, t := range s.Terms {
		switch {
		case t.Sign < 0:
			b.WriteByte('-')
		case i > 0:
			b.WriteByte('+')
		}
		b.WriteString(t.Node.format())
	}
	return b.String()
}

// Part is one named (or unnamed) segment of an expression (DD2, D51).
//
// A part after " - " has Sign -1 and Sum holds its magnitude: the minus
// applies to the first term only, so "10 fire - 1d4 - 5" stores the second
// part as -(1d4 + 5). Typed() gives the sum back as written.
type Part struct {
	Sign int // +1 or -1 (always +1 for the first part; leading sign lives in Sum)
	Sum  *SumNode
	Name string // "" when unnamed
	Mods []Mod  // modifiers right after Name (e.g. fire/2)
}

// Typed returns the part's sum with the signs as typed after the part's own
// sign (the inverse of how Parse stores a part after " - ").
func (p Part) Typed() *SumNode {
	if p.Sign >= 0 || len(p.Sum.Terms) < 2 {
		return p.Sum
	}
	out := &SumNode{Terms: slices.Clone(p.Sum.Terms)}
	for i := 1; i < len(out.Terms); i++ {
		out.Terms[i].Sign = -out.Terms[i].Sign
	}
	return out
}

func (p Part) format() string {
	var b strings.Builder
	b.WriteString(p.Typed().format())
	if p.Name != "" {
		b.WriteByte(' ')
		b.WriteString(p.Name)
		for _, m := range p.Mods {
			b.WriteString(m.String())
		}
	}
	return b.String()
}

// Expr is a parsed dice expression: one or more parts.
type Expr struct {
	Parts []Part
}

// String writes the expression in its normalized form.
func (e Expr) String() string {
	var b strings.Builder
	for i, p := range e.Parts {
		if i > 0 {
			if p.Sign < 0 {
				b.WriteString(" - ")
			} else {
				b.WriteString(" + ")
			}
		}
		b.WriteString(p.format())
	}
	return b.String()
}

// HasNames reports whether the expression has any named part.
func (e Expr) HasNames() bool {
	for _, p := range e.Parts {
		if p.Name != "" {
			return true
		}
	}
	return false
}

// HasDice reports whether the expression contains any dice term.
func (e Expr) HasDice() bool {
	found := false
	for _, p := range e.Parts {
		walkNode(p.Sum, func(n Node) {
			if _, ok := n.(*DiceNode); ok {
				found = true
			}
		})
	}
	return found
}

// IsPlainNumber reports whether e is a single positive whole number with no
// dice, modifiers, brackets, or part names (e.g. "7", not "24/2" or "2d6").
func (e Expr) IsPlainNumber() bool {
	if len(e.Parts) != 1 {
		return false
	}
	p := e.Parts[0]
	if p.Name != "" || len(p.Mods) > 0 || p.Sum == nil || len(p.Sum.Terms) != 1 {
		return false
	}
	t := p.Sum.Terms[0]
	if t.Sign < 0 {
		return false
	}
	_, ok := t.Node.(*NumNode)
	return ok
}

// ValidateTargetMods checks that every named modifier in mods refers to a part
// of e (DD4).
func (e Expr) ValidateTargetMods(mods []TargetMod) error {
	for _, m := range mods {
		if m.Part == "" {
			continue
		}
		found := false
		for _, p := range e.Parts {
			if p.Name != "" && strings.EqualFold(p.Name, m.Part) {
				found = true
				break
			}
		}
		if !found {
			var names []string
			for _, p := range e.Parts {
				if p.Name != "" {
					names = append(names, p.Name)
				}
			}
			if len(names) == 0 {
				return fmt.Errorf("unknown part %q (this amount has no named parts)", m.Part)
			}
			return fmt.Errorf("unknown part %q (parts: %s)", m.Part, strings.Join(names, ", "))
		}
	}
	return nil
}

func walkNode(n Node, fn func(Node)) {
	if n == nil {
		return
	}
	fn(n)
	switch x := n.(type) {
	case *SumNode:
		for _, t := range x.Terms {
			walkNode(t.Node, fn)
		}
	case *GroupNode:
		walkNode(x.Inner, fn)
	case *ScaledNode:
		walkNode(x.Base, fn)
	}
}

// Result is a rolled expression.
type Result struct {
	Expr  Expr
	Total int     // unclamped arithmetic total (D52, for r / :roll)
	Faces [][]int // rolled faces for each DiceNode, in left-to-right order
}

// Roll rolls every die in left-to-right order using r.
func (e Expr) Roll(r *rand.Rand) Result {
	res := Result{Expr: e}
	for _, p := range e.Parts {
		walkNode(p.Sum, func(n Node) {
			if d, ok := n.(*DiceNode); ok {
				faces := make([]int, d.Count)
				for i := range faces {
					faces[i] = r.IntN(d.Sides) + 1
				}
				res.Faces = append(res.Faces, faces)
			}
		})
	}
	res.Total = res.evalTotal()
	return res
}

func (r Result) evalTotal() int {
	cur := 0
	total := 0
	for _, p := range r.Expr.Parts {
		v := p.Sign * evalNode(p.Sum, r.Faces, &cur, false)
		for _, m := range p.Mods {
			v = m.apply(v)
		}
		total += v
	}
	return total
}

// PartTotals returns the unclamped total for each part (for the r roller).
func (r Result) PartTotals() []int {
	cur := 0
	out := make([]int, len(r.Expr.Parts))
	for i, p := range r.Expr.Parts {
		v := p.Sign * evalNode(p.Sum, r.Faces, &cur, false)
		for _, m := range p.Mods {
			v = m.apply(v)
		}
		out[i] = v
	}
	return out
}

// Amount evaluates r as a damage/heal amount with clamping (D52) and optional
// per-target modifiers applied left to right (DD4, D53). Every bracket group
// and every part stops at 0. Returns the total and per-part values.
func (r Result) Amount(mods []TargetMod) (int, []int, error) {
	if err := r.Expr.ValidateTargetMods(mods); err != nil {
		return 0, nil, err
	}
	cur := 0
	parts := make([]int, len(r.Expr.Parts))
	for i, p := range r.Expr.Parts {
		v := evalNode(p.Sum, r.Faces, &cur, true)
		if p.Sign < 0 && p.Name == "" {
			// An unnamed part after " - " adjusts the total as typed
			// ("- 4" takes 4, "- 1d4 + 2" may add); it has no modifiers of
			// its own, and bracket groups inside it already stop at 0.
			parts[i] = -v
			continue
		}
		// A named part is its own damage type: it stops at 0 (D52), so one
		// subtracted with " - " can't take from another type.
		v = max(0, p.Sign*v)
		for _, m := range p.Mods {
			v = max(0, m.apply(v))
		}
		parts[i] = v
	}
	for _, m := range mods {
		if m.Part == "" {
			for i := range parts {
				mod := Mod{Op: m.Op, N: m.N}
				if parts[i] < 0 {
					// A subtracted part scales by its size and stays a
					// subtraction: halving "10 fire - 4" halves the 4 too.
					parts[i] = -min(MaxResult, max(0, mod.apply(-parts[i])))
				} else {
					parts[i] = min(MaxResult, max(0, mod.apply(parts[i])))
				}
			}
		} else {
			for i, p := range r.Expr.Parts {
				if p.Name != "" && strings.EqualFold(p.Name, m.Part) {
					parts[i] = min(MaxResult, max(0, Mod{Op: m.Op, N: m.N}.apply(parts[i])))
				}
			}
		}
	}
	total := 0
	for _, v := range parts {
		total += v
	}
	return max(0, total), parts, nil
}

func evalNode(n Node, faces [][]int, cur *int, clamp bool) int {
	switch x := n.(type) {
	case *DiceNode:
		sum := 0
		if *cur < len(faces) {
			for _, f := range faces[*cur] {
				sum += f
			}
			*cur++
		}
		return sum
	case *NumNode:
		return x.Value
	case *GroupNode:
		v := evalNode(x.Inner, faces, cur, clamp)
		if clamp {
			v = max(0, v)
		}
		return v
	case *ScaledNode:
		v := evalNode(x.Base, faces, cur, clamp)
		for _, m := range x.Mods {
			v = m.apply(v)
		}
		return v
	case *SumNode:
		v := 0
		for _, t := range x.Terms {
			v += t.Sign * evalNode(t.Node, faces, cur, clamp)
		}
		return v
	}
	return 0
}

// String is the result as the status line shows it: "2d6+2+1d4 = 14".
func (r Result) String() string {
	return fmt.Sprintf("%s = %d", r.Expr, r.Total)
}

// PartsSummary formats named part totals as "fire 3, poison 10". Returns ""
// when the expression has no named parts.
func (r Result) PartsSummary(vals []int) string {
	if !r.Expr.HasNames() {
		return ""
	}
	var out []string
	for i, p := range r.Expr.Parts {
		if i >= len(vals) {
			break
		}
		if p.Name != "" {
			out = append(out, fmt.Sprintf("%s %d", p.Name, vals[i]))
		} else {
			out = append(out, strconv.Itoa(vals[i]))
		}
	}
	return strings.Join(out, ", ")
}

// Breakdown lists what each term rolled, in set order (DR4, D48, DD1–DD2):
// plain sums produce "[5 3] +2 [4]", scaled/bracketed/named expressions keep
// brackets, modifiers, and names ("[5 3] +[3]/2", "([4] +3) fire/2 +[5] poison*2").
func (r Result) Breakdown() string {
	cur := 0
	var parts []string
	for i, p := range r.Expr.Parts {
		s := formatSumBreakdown(p.Typed(), r.Faces, &cur)
		if p.Name != "" {
			s += " " + p.Name
			for _, m := range p.Mods {
				s += m.String()
			}
		}
		if i > 0 {
			if p.Sign < 0 {
				s = "-" + s
			} else {
				s = "+" + s
			}
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func formatSumBreakdown(s *SumNode, faces [][]int, cur *int) string {
	parts := make([]string, len(s.Terms))
	for i, t := range s.Terms {
		body := formatNodeBreakdown(t.Node, faces, cur)
		_, isPlainDice := t.Node.(*DiceNode)
		switch {
		case t.Sign < 0:
			parts[i] = "-" + body
		case i > 0 && !isPlainDice:
			parts[i] = "+" + body
		default:
			parts[i] = body
		}
	}
	return strings.Join(parts, " ")
}

func formatNodeBreakdown(n Node, faces [][]int, cur *int) string {
	switch x := n.(type) {
	case *DiceNode:
		if *cur >= len(faces) {
			return "[]"
		}
		fs := faces[*cur]
		*cur++
		s := make([]string, len(fs))
		for i, f := range fs {
			s[i] = strconv.Itoa(f)
		}
		return "[" + strings.Join(s, " ") + "]"
	case *NumNode:
		return strconv.Itoa(x.Value)
	case *GroupNode:
		return "(" + formatSumBreakdown(x.Inner, faces, cur) + ")"
	case *ScaledNode:
		var b strings.Builder
		b.WriteString(formatNodeBreakdown(x.Base, faces, cur))
		for _, m := range x.Mods {
			b.WriteString(m.String())
		}
		return b.String()
	}
	return ""
}

// --- parser -----------------------------------------------------------------

// Parse reads a dice expression (DR1, DD1–DD2, D46, D50–D51):
//
//	amount  := part (('+' | '-') part)*
//	part    := sum [NAME mods]
//	sum     := product (('+' | '-') product)*
//	product := atom mods
//	atom    := NdS | N | '(' sum ')'
//	mods    := (('*' | '/') N)*
func Parse(s string) (Expr, error) {
	p := &parser{src: s, seen: map[string]bool{}}
	p.skipSpace()
	if p.eof() {
		return Expr{}, errors.New("type dice to roll, e.g. 2d6+3")
	}
	var e Expr
	namedCount := 0
	for {
		partSign := 1
		if len(e.Parts) > 0 {
			switch p.peek() {
			case '+':
				p.pos++
			case '-':
				partSign = -1
				p.pos++
			default:
				return Expr{}, p.unexpectedAfter(p.lastToken)
			}
			p.skipSpace()
			if p.eof() {
				return Expr{}, fmt.Errorf("something to add is missing after %q", strings.TrimSpace(p.src[:p.pos]))
			}
		}
		sum, err := p.parseSum(0)
		if err != nil {
			return Expr{}, err
		}
		if partSign < 0 {
			// The minus belongs to the first term only: store the magnitude.
			for i := 1; i < len(sum.Terms); i++ {
				sum.Terms[i].Sign = -sum.Terms[i].Sign
			}
		}
		part := Part{Sign: partSign, Sum: sum}
		// Optional part name: a word of ASCII letters after whitespace or ')'.
		// 'd' followed by a digit is always a die, not a name (DD2).
		hadSpace := p.skipSpace()
		if !p.eof() && isLetter(p.peek()) {
			if p.isDieStart() {
				if hadSpace {
					return Expr{}, fmt.Errorf("put + or - between %q and %q", p.lastToken, p.peekLower())
				}
				return Expr{}, fmt.Errorf("%q can't follow %q", p.peekLower(), p.lastToken)
			}
			if !hadSpace && !p.afterCloseParen {
				return Expr{}, fmt.Errorf("%q can't follow %q", p.peekLower(), p.lastToken)
			}
			name, err := p.parseName()
			if err != nil {
				return Expr{}, err
			}
			key := strings.ToLower(name)
			if p.seen[key] {
				return Expr{}, fmt.Errorf("part %q is named twice", name)
			}
			p.seen[key] = true
			namedCount++
			if namedCount > MaxParts {
				return Expr{}, fmt.Errorf("%d named parts at most", MaxParts)
			}
			part.Name = key
			mods, err := p.parseMods()
			if err != nil {
				return Expr{}, err
			}
			part.Mods = mods
		}
		e.Parts = append(e.Parts, part)
		p.skipSpace()
		if p.eof() {
			break
		}
		if p.peek() == '+' || p.peek() == '-' {
			continue
		}
		if p.peek() == ')' {
			return Expr{}, errors.New("unexpected ')'")
		}
		if isDigit(p.peek()) || p.isDieStart() {
			return Expr{}, fmt.Errorf("put + or - between %q and %q", p.lastToken, p.peekLower())
		}
		return Expr{}, p.unexpectedAfter(p.lastToken)
	}
	bound := 0
	for _, part := range e.Parts {
		b := nodeBound(part.Sum)
		for _, m := range part.Mods {
			b = scaleBound(b, m)
		}
		bound = capBound(bound + b)
	}
	if bound > MaxResult {
		return Expr{}, fmt.Errorf("that could come to more than %d", MaxResult)
	}
	return e, nil
}

// nodeBound is the largest size (positive or negative) n could evaluate to,
// capped just past MaxResult so the arithmetic itself can't overflow.
func nodeBound(n Node) int {
	switch x := n.(type) {
	case *DiceNode:
		return capBound(x.Count * x.Sides)
	case *NumNode:
		return capBound(x.Value)
	case *GroupNode:
		return nodeBound(x.Inner)
	case *ScaledNode:
		b := nodeBound(x.Base)
		for _, m := range x.Mods {
			b = scaleBound(b, m)
		}
		return b
	case *SumNode:
		b := 0
		for _, t := range x.Terms {
			b = capBound(b + nodeBound(t.Node))
		}
		return b
	}
	return 0
}

func scaleBound(b int, m Mod) int {
	if m.Op == '*' {
		return capBound(b * m.N)
	}
	return b
}

func capBound(b int) int { return min(b, MaxResult+1) }

type parser struct {
	src             string
	pos             int
	terms           int
	seen            map[string]bool
	lastToken       string
	afterCloseParen bool
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() byte { return p.src[p.pos] }

func (p *parser) peekLower() rune {
	for _, r := range p.src[p.pos:] {
		return unicode.ToLower(r)
	}
	return 0
}

func (p *parser) skipSpace() bool {
	start := p.pos
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		p.pos++
	}
	return p.pos > start
}

// isDieStart reports whether the current position starts a bare die ("d6", "D20").
func (p *parser) isDieStart() bool {
	if p.pos+1 >= len(p.src) {
		return false
	}
	ch := p.src[p.pos]
	return (ch == 'd' || ch == 'D') && isDigit(p.src[p.pos+1])
}

func (p *parser) parseSum(depth int) (*SumNode, error) {
	sum := &SumNode{}
	for {
		p.skipSpace()
		sign := 1
		if !p.eof() {
			switch p.peek() {
			case '+':
				p.pos++
				p.lastToken += "+"
				p.skipSpace()
				if p.eof() {
					return nil, fmt.Errorf("something to add is missing after %q", p.compactPrefix())
				}
			case '-':
				sign = -1
				p.pos++
				p.lastToken += "-"
				p.skipSpace()
				if p.eof() {
					return nil, fmt.Errorf("something to add is missing after %q", p.compactPrefix())
				}
			default:
				if len(sum.Terms) > 0 {
					return sum, nil
				}
			}
		} else if len(sum.Terms) > 0 {
			return sum, nil
		} else {
			return nil, fmt.Errorf("something to add is missing after %q", p.compactPrefix())
		}

		prod, err := p.parseProduct(depth)
		if err != nil {
			return nil, err
		}
		sum.Terms = append(sum.Terms, SignedTerm{Sign: sign, Node: prod})

		save := p.pos
		p.skipSpace()
		if p.eof() || (p.peek() != '+' && p.peek() != '-') {
			p.pos = save
			return sum, nil
		}
	}
}

func (p *parser) parseProduct(depth int) (Node, error) {
	atom, err := p.parseAtom(depth)
	if err != nil {
		return nil, err
	}
	mods, err := p.parseMods()
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 {
		return atom, nil
	}
	return &ScaledNode{Base: atom, Mods: mods}, nil
}

func (p *parser) parseAtom(depth int) (Node, error) {
	p.skipSpace()
	p.afterCloseParen = false
	if p.eof() {
		return nil, fmt.Errorf("something to add is missing after %q", p.compactPrefix())
	}
	if p.peek() == '(' {
		if depth+1 > MaxDepth {
			return nil, fmt.Errorf("brackets nested %d deep at most", MaxDepth)
		}
		p.pos++
		p.lastToken = "("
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
			if isLetter(p.peek()) && !p.isDieStart() {
				return nil, errors.New("part names can't be inside brackets")
			}
			if isDigit(p.peek()) || p.isDieStart() {
				return nil, fmt.Errorf("put + or - between %q and %q", p.lastToken, p.peekLower())
			}
			return nil, p.unexpectedAfter(p.lastToken)
		}
		p.pos++
		p.lastToken = "(" + inner.format() + ")"
		p.afterCloseParen = true
		return &GroupNode{Inner: inner}, nil
	}

	start := p.pos
	countStr := p.readDigits()
	if countStr == "" {
		if p.eof() || (p.peek() != 'd' && p.peek() != 'D') {
			return nil, p.unexpectedAtStart()
		}
	}
	if !p.eof() && (p.peek() == 'd' || p.peek() == 'D') {
		p.pos++ // consume 'd'
		if p.skipSpace() && !p.eof() && isDigit(p.peek()) {
			return nil, fmt.Errorf("put + or - between %q and %q", strings.ToLower(p.src[start:p.pos-1])+"d", p.peekLower())
		}
		n := 1
		if countStr != "" {
			var err error
			if n, err = parseLimit(countStr, MaxDice, "dice in a term"); err != nil {
				return nil, err
			}
			if n < 1 {
				return nil, fmt.Errorf("%q rolls no dice", strings.ToLower(p.src[start:p.pos]))
			}
		}
		sidesStr := p.readDigits()
		if sidesStr == "" {
			return nil, fmt.Errorf("the number of sides is missing after %q", strings.ToLower(strings.TrimSpace(p.src[start:p.pos])))
		}
		s, err := parseLimit(sidesStr, MaxSides, "sides on a die")
		if err != nil {
			return nil, err
		}
		if s < MinSides {
			return nil, fmt.Errorf("a die needs %d sides or more", MinSides)
		}
		if err := p.countTerm(); err != nil {
			return nil, err
		}
		p.lastToken = strings.ToLower(p.src[start:p.pos])
		return &DiceNode{Count: n, Sides: s}, nil
	}

	// Whole number.
	val, err := parseLimit(countStr, MaxNumber, "a number")
	if err != nil {
		return nil, err
	}
	if err := p.countTerm(); err != nil {
		return nil, err
	}
	p.lastToken = countStr
	return &NumNode{Value: val}, nil
}

func (p *parser) parseMods() ([]Mod, error) {
	var mods []Mod
	for {
		save := p.pos
		p.skipSpace()
		if p.eof() || (p.peek() != '*' && p.peek() != '/') {
			p.pos = save
			return mods, nil
		}
		op := p.peek()
		p.pos++
		p.skipSpace()
		numStr := p.readDigits()
		if numStr == "" {
			return nil, fmt.Errorf("missing number after %q", string(op))
		}
		n, err := parseLimit(numStr, MaxMod, "modifier")
		if err != nil {
			return nil, err
		}
		if op == '/' && n == 0 {
			return nil, errors.New("can't divide by 0")
		}
		mods = append(mods, Mod{Op: op, N: n})
		p.lastToken += fmt.Sprintf("%c%d", op, n)
		p.afterCloseParen = false
	}
}

func (p *parser) parseName() (string, error) {
	start := p.pos
	for !p.eof() && isLetter(p.peek()) {
		p.pos++
	}
	name := p.src[start:p.pos]
	if !p.eof() && isDigit(p.peek()) {
		return "", fmt.Errorf("%q can't follow %q", p.peekLower(), strings.ToLower(name))
	}
	p.lastToken = strings.ToLower(name)
	p.afterCloseParen = false
	return name, nil
}

func (p *parser) countTerm() error {
	p.terms++
	if p.terms > MaxTerms {
		return fmt.Errorf("%d terms at most in a roll", MaxTerms)
	}
	return nil
}

func (p *parser) readDigits() string {
	start := p.pos
	for !p.eof() && isDigit(p.peek()) {
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *parser) compactPrefix() string {
	var b strings.Builder
	for _, r := range p.src[:p.pos] {
		if !unicode.IsSpace(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func (p *parser) unexpectedAtStart() error {
	r := p.peekLower()
	if p.compactPrefix() == "" {
		return fmt.Errorf("a roll can't start with %q", r)
	}
	return fmt.Errorf("%q can't follow %q", r, p.compactPrefix())
}

func (p *parser) unexpectedAfter(prev string) error {
	r := p.peekLower()
	if prev == "" {
		return fmt.Errorf("a roll can't start with %q", r)
	}
	return fmt.Errorf("%q can't follow %q", r, prev)
}

func parseLimit(s string, limit int, what string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n > limit {
		return 0, fmt.Errorf("%d %s at most", limit, what)
	}
	return n, nil
}

func isDigit(b byte) bool  { return b >= '0' && b <= '9' }
func isLetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

// --- per-target modifier parsing (DD4, D53) ---------------------------------

// SplitTargetMod splits a target token with optional modifiers into the
// target name and its modifiers: "g2/2" → ("g2", [/2]), "g3[fire*0]" →
// ("g3", [fire*0]), "mira[/2 poison*2]" → ("mira", [/2, poison*2]).
func SplitTargetMod(raw string) (string, []TargetMod, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil, nil
	}
	if strings.HasSuffix(s, "]") {
		open := strings.LastIndexByte(s, '[')
		if open < 0 {
			return "", nil, fmt.Errorf("unmatched ']' in %q", s)
		}
		name := strings.TrimSpace(s[:open])
		inner := strings.TrimSpace(s[open+1 : len(s)-1])
		mods, err := ParseTargetMods(inner)
		if err != nil {
			return "", nil, err
		}
		return name, mods, nil
	}
	if strings.ContainsRune(s, '[') {
		return "", nil, fmt.Errorf("missing ']' in %q", s)
	}
	// Check for trailing shorthand modifiers like "g2/2" or "g2*2/3".
	idx := len(s)
	for idx > 0 {
		j := idx
		for j > 0 && isDigit(s[j-1]) {
			j--
		}
		if j < idx && j > 0 && (s[j-1] == '*' || s[j-1] == '/') {
			idx = j - 1
			continue
		}
		break
	}
	if idx < len(s) {
		name := strings.TrimSpace(s[:idx])
		if name == "" {
			return s, nil, nil
		}
		mods, err := ParseTargetMods(s[idx:])
		if err != nil {
			return "", nil, err
		}
		return name, mods, nil
	}
	return s, nil, nil
}

// ParseTargetMods parses a sequence of per-target modifiers such as "/2",
// "fire*0", or "/2 poison*2".
func ParseTargetMods(s string) ([]TargetMod, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty target modifier brackets")
	}
	var out []TargetMod
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			break
		}
		part := ""
		if isLetter(s[i]) {
			start := i
			for i < len(s) && isLetter(s[i]) {
				i++
			}
			part = strings.ToLower(s[start:i])
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			if i >= len(s) || (s[i] != '*' && s[i] != '/') {
				return nil, fmt.Errorf("modifier *N or /N is missing after %q", part)
			}
		}
		if i >= len(s) || (s[i] != '*' && s[i] != '/') {
			return nil, fmt.Errorf("invalid target modifier %q (use /2, *2, or fire*0)", s[i:])
		}
		for i < len(s) && (s[i] == '*' || s[i] == '/') {
			op := s[i]
			i++
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			start := i
			for i < len(s) && isDigit(s[i]) {
				i++
			}
			if start == i {
				return nil, fmt.Errorf("missing number after %q in target modifier", string(op))
			}
			n, err := parseLimit(s[start:i], MaxMod, "modifier")
			if err != nil {
				return nil, err
			}
			if op == '/' && n == 0 {
				return nil, errors.New("can't divide by 0")
			}
			out = append(out, TargetMod{Part: part, Op: op, N: n})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("empty target modifier brackets")
	}
	return out, nil
}
