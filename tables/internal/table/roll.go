package table

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/tables/internal/dice"
)

// NewRand is the random source for a seed. The same seed always gives the
// same rolls on the same tables.
func NewRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 0x7461626c6573)) // "tables"
}

// NodeKind says what a Node is.
type NodeKind int

const (
	Pick  NodeKind = iota // one entry picked from a table
	Group                 // {N name}: several picks joined with ", "
	Dice                  // {1d6+1}: an inline roll
)

// Node is one step of a result's expansion tree.
type Node struct {
	Kind   NodeKind
	Table  string       // Pick and Group: the table rolled on
	Entry  int          // Pick: index into the table's Entries
	Roll   *dice.Result // Pick on a ranged table: the die; Dice: the roll; Group: the count, when it had dice
	Count  int          // Group: how many picks
	Unique bool         // Group: no entry twice
	Again  bool         // Group or Pick made by {again}: entries that say again are skipped
	Src    string       // the braces that made this node; "" for the root
	Pieces []Piece      // Pick: the entry text expanded
	Items  []*Node      // Group: the picks

	parent *Node
	depth  int
	count  *dice.Expr // Group: the count as written
	expr   dice.Expr  // Dice
}

// Piece is literal text or a nested node in a Pick.
type Piece struct {
	Text string
	Node *Node
}

// Text is the finished result of the node.
func (n *Node) Text() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *Node) write(b *strings.Builder) {
	switch n.Kind {
	case Dice:
		b.WriteString(strconv.Itoa(n.Roll.Value))
	case Group:
		for i, it := range n.Items {
			if i > 0 {
				b.WriteString(", ")
			}
			it.write(b)
		}
	default:
		for _, p := range n.Pieces {
			if p.Node != nil {
				p.Node.write(b)
			} else {
				b.WriteString(p.Text)
			}
		}
	}
}

// Parent is the node this one sits in, nil for the root.
func (n *Node) Parent() *Node { return n.parent }

// Children are the nested nodes in order.
func (n *Node) Children() []*Node {
	if n.Kind == Group {
		return n.Items
	}
	var out []*Node
	for _, p := range n.Pieces {
		if p.Node != nil {
			out = append(out, p.Node)
		}
	}
	return out
}

// Label is a one-line description for a tree view: what was rolled and
// what came up, without the nested text.
func (n *Node) Label(s *Set) string {
	switch n.Kind {
	case Dice:
		return n.Roll.String()
	case Group:
		c := strconv.Itoa(n.Count)
		if n.Roll != nil {
			c = n.Roll.String()
		}
		u := ""
		if n.Unique {
			u = " unique"
		}
		name := n.Table
		if n.Again {
			name = "again (" + n.Table + ")"
		}
		return fmt.Sprintf("%s × %s%s", c, name, u)
	}
	t, _ := s.Table(n.Table)
	label := n.Table
	if n.Roll != nil && t != nil {
		label += fmt.Sprintf(" %s=%d → %s", n.Roll.Expr, n.Roll.Value, t.RangeString(t.Entries[n.Entry]))
	} else if t != nil {
		label += fmt.Sprintf(" #%d", n.Entry+1)
	}
	return label
}

// Roll rolls once on the named table.
func (s *Set) Roll(name string, r *rand.Rand) (*Node, error) {
	t, ok := s.Table(name)
	if !ok {
		msg := fmt.Sprintf("no table named %q", name)
		if sg := s.Suggest(name); len(sg) > 0 {
			msg += fmt.Sprintf(" (did you mean %s?)", strings.Join(sg, ", "))
		}
		return nil, errors.New(msg)
	}
	ro := &roller{set: s, r: r}
	return ro.pick(t, 0, nil, false)
}

// Reroll rolls n again in place, keeping the rest of its result: a Pick
// gets a fresh entry (still distinct from its siblings in a unique group),
// a Group re-rolls its count and picks, and Dice rolls again. The root's
// text changes to match.
func (s *Set) Reroll(n *Node, r *rand.Rand) error {
	ro := &roller{set: s, r: r}
	// Count the nodes outside n, so the size cap still holds.
	root := n
	for root.parent != nil {
		root = root.parent
	}
	ro.nodes = size(root) - size(n)
	var fresh *Node
	var err error
	switch n.Kind {
	case Dice:
		res := n.expr.Roll(r)
		n.Roll = &res
		return nil
	case Group:
		t, _ := s.Table(n.Table)
		fresh, err = ro.group(t, n.count, n.Unique, n.Again, n.depth)
	default:
		t, _ := s.Table(n.Table)
		var exclude map[int]bool
		if p := n.parent; p != nil && p.Kind == Group && p.Unique {
			exclude = map[int]bool{}
			for _, it := range p.Items {
				if it != n {
					exclude[it.Entry] = true
				}
			}
		}
		noAgain := n.Again
		fresh, err = ro.pick(t, n.depth, exclude, noAgain)
	}
	if err != nil {
		return err
	}
	parent, src := n.parent, n.Src
	*n = *fresh
	n.parent, n.Src = parent, src
	for _, c := range n.Children() {
		c.parent = n
	}
	return nil
}

func size(n *Node) int {
	s := 1
	for _, c := range n.Children() {
		s += size(c)
	}
	return s
}

type roller struct {
	set   *Set
	r     *rand.Rand
	nodes int
}

// maxTries bounds re-rolling a ranged table's die to dodge entries that a
// unique group already has, or that say again.
const maxTries = 1000

func (ro *roller) count() error {
	ro.nodes++
	if ro.nodes > MaxNodes {
		return fmt.Errorf("the result grew past %d rolls; check for large counts", MaxNodes)
	}
	return nil
}

func (ro *roller) pick(t *Table, depth int, exclude map[int]bool, noAgain bool) (*Node, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("references nest more than %d deep (at %q)", MaxDepth, t.Name)
	}
	if err := ro.count(); err != nil {
		return nil, err
	}
	allowed := func(i int) bool { return !exclude[i] && !(noAgain && t.Entries[i].usesAgain) }
	n := &Node{Kind: Pick, Table: t.Name, Again: noAgain, depth: depth}
	if t.Ranged {
		found := false
		for range maxTries {
			res := t.Dice.Roll(ro.r)
			i := t.lookup(res.Value)
			if i >= 0 && allowed(i) {
				n.Entry, n.Roll, found = i, &res, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("couldn't roll a usable entry on %q in %d tries", t.Name, maxTries)
		}
	} else {
		total := 0
		for i, e := range t.Entries {
			if allowed(i) {
				total += e.Weight
			}
		}
		if total == 0 {
			return nil, fmt.Errorf("no entries left to pick on %q", t.Name)
		}
		x := ro.r.IntN(total)
		for i, e := range t.Entries {
			if !allowed(i) {
				continue
			}
			if x < e.Weight {
				n.Entry = i
				break
			}
			x -= e.Weight
		}
	}
	for _, p := range t.Entries[n.Entry].pieces {
		switch p.kind {
		case pieceLit:
			n.Pieces = append(n.Pieces, Piece{Text: p.lit})
			continue
		case pieceDice:
			if err := ro.count(); err != nil {
				return nil, err
			}
			res := p.dice.Roll(ro.r)
			c := &Node{Kind: Dice, Roll: &res, Src: p.src, parent: n, depth: depth + 1, expr: p.dice}
			n.Pieces = append(n.Pieces, Piece{Node: c})
			continue
		}
		target, again := t, p.name == Again
		if !again {
			target, _ = ro.set.Table(p.name)
		}
		var c *Node
		var err error
		if p.count == nil {
			c, err = ro.pick(target, depth+1, nil, again)
		} else {
			c, err = ro.group(target, p.count, p.unique, again, depth+1)
		}
		if err != nil {
			return nil, err
		}
		c.Src, c.parent = p.src, n
		n.Pieces = append(n.Pieces, Piece{Node: c})
	}
	return n, nil
}

func (ro *roller) group(t *Table, count *dice.Expr, unique, again bool, depth int) (*Node, error) {
	if err := ro.count(); err != nil {
		return nil, err
	}
	g := &Node{Kind: Group, Table: t.Name, Unique: unique, Again: again, depth: depth, count: count}
	res := count.Roll(ro.r)
	g.Count = res.Value
	if count.HasDice() {
		g.Roll = &res
	}
	var exclude map[int]bool
	if unique {
		exclude = map[int]bool{}
	}
	for range g.Count {
		c, err := ro.pick(t, depth+1, exclude, again)
		if err != nil {
			return nil, err
		}
		if unique {
			exclude[c.Entry] = true
		}
		c.parent = g
		g.Items = append(g.Items, c)
	}
	return g, nil
}

// lookup is the entry whose range holds v, or -1.
func (t *Table) lookup(v int) int {
	lo, hi := 0, len(t.byLo)
	for lo < hi {
		m := (lo + hi) / 2
		e := t.Entries[t.byLo[m]]
		switch {
		case v < e.Lo:
			hi = m
		case v > e.Hi:
			lo = m + 1
		default:
			return t.byLo[m]
		}
	}
	return -1
}
