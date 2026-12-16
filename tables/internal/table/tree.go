package table

// Row is one line of a result's expansion tree, ready to draw.
type Row struct {
	Node   *Node
	Prefix string // box-drawing indent, e.g. "│  ├─ "
	Depth  int
}

// Flatten lists n and everything under it, depth first, with tree prefixes.
func Flatten(n *Node) []Row {
	var rows []Row
	var walk func(n *Node, indent string, last bool, depth int)
	walk = func(n *Node, indent string, last bool, depth int) {
		prefix, next := "", ""
		if depth > 0 {
			if last {
				prefix, next = indent+"└─ ", indent+"   "
			} else {
				prefix, next = indent+"├─ ", indent+"│  "
			}
		}
		rows = append(rows, Row{Node: n, Prefix: prefix, Depth: depth})
		kids := n.Children()
		for i, c := range kids {
			walk(c, next, i == len(kids)-1, depth+1)
		}
	}
	walk(n, "", true, 0)
	return rows
}

// Describe is a tree row's text: the label, and for picks the result.
func (r Row) Describe(s *Set) string {
	switch r.Node.Kind {
	case Pick:
		return r.Node.Label(s) + ": " + r.Node.Text()
	case Group:
		return r.Node.Label(s)
	}
	return r.Node.Src + " " + r.Node.Label(s)
}
