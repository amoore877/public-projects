// Package hexgrid is the geometry of a rectangular map of flat-topped hexes:
// axial coordinates for maths, "odd-q" offset columns and rows for storage
// and for the four-digit hex numbers printed on the map (0101 is the top
// left; the first two digits are the column).
package hexgrid

import (
	"fmt"
	"math"
	"strconv"
)

// Axial is a hex in axial coordinates (q, r). For flat-topped hexes q runs
// across the columns and r runs down and to the left.
type Axial struct {
	Q int `json:"q"`
	R int `json:"r"`
}

// Directions are the six neighbours of a flat-topped hex, clockwise from
// north.
var Directions = [6]Axial{{0, -1}, {1, -1}, {1, 0}, {0, 1}, {-1, 1}, {-1, 0}}

// DirectionNames name Directions in order.
var DirectionNames = [6]string{"n", "ne", "se", "s", "sw", "nw"}

// Add is a + b.
func (a Axial) Add(b Axial) Axial { return Axial{a.Q + b.Q, a.R + b.R} }

// Distance is the number of hex steps from a to b.
func Distance(a, b Axial) int {
	dq, dr := a.Q-b.Q, a.R-b.R
	return (abs(dq) + abs(dr) + abs(dq+dr)) / 2
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Grid is a Cols × Rows rectangle of hexes in odd-q layout (odd columns sit
// half a hex lower).
type Grid struct {
	Cols, Rows int
}

// Len is the number of hexes.
func (g Grid) Len() int { return g.Cols * g.Rows }

// Index is the storage index of the hex at col, row (row-major).
func (g Grid) Index(col, row int) int { return row*g.Cols + col }

// ColRow is the column and row of storage index i.
func (g Grid) ColRow(i int) (int, int) { return i % g.Cols, i / g.Cols }

// ToAxial converts a column and row to axial coordinates.
func ToAxial(col, row int) Axial { return Axial{col, row - (col-(col&1))/2} }

// ToOffset converts axial coordinates to a column and row.
func ToOffset(a Axial) (int, int) { return a.Q, a.R + (a.Q-(a.Q&1))/2 }

// Axial is the axial coordinate of storage index i.
func (g Grid) Axial(i int) Axial { return ToAxial(g.ColRow(i)) }

// IndexOf is the storage index of a, or -1 off the map.
func (g Grid) IndexOf(a Axial) int {
	c, r := ToOffset(a)
	if c < 0 || r < 0 || c >= g.Cols || r >= g.Rows {
		return -1
	}
	return g.Index(c, r)
}

// Neighbours appends the on-map neighbours of index i to dst, clockwise
// from north, and returns it.
func (g Grid) Neighbours(dst []int, i int) []int {
	a := g.Axial(i)
	for _, d := range Directions {
		if j := g.IndexOf(a.Add(d)); j >= 0 {
			dst = append(dst, j)
		}
	}
	return dst
}

// Neighbour is the index one step from i in direction d (0..5), or -1.
func (g Grid) Neighbour(i, d int) int { return g.IndexOf(g.Axial(i).Add(Directions[d])) }

// Direction is the direction (0..5) from i to the adjacent hex j, or -1.
func (g Grid) Direction(i, j int) int {
	for d := range Directions {
		if g.Neighbour(i, d) == j {
			return d
		}
	}
	return -1
}

// OnEdge reports whether index i touches the map's border.
func (g Grid) OnEdge(i int) bool {
	c, r := g.ColRow(i)
	return c == 0 || r == 0 || c == g.Cols-1 || r == g.Rows-1
}

// ID is the printed hex number: column then row, both 1-based and two
// digits wide (0312 is column 3, row 12).
func (g Grid) ID(i int) string {
	c, r := g.ColRow(i)
	return fmt.Sprintf("%02d%02d", c+1, r+1)
}

// Parse turns a hex number back into an index.
func (g Grid) Parse(id string) (int, error) {
	if len(id) != 4 {
		return -1, fmt.Errorf("hex %q: want four digits, column then row (like 0312)", id)
	}
	for i := range 4 {
		if id[i] < '0' || id[i] > '9' {
			return -1, fmt.Errorf("hex %q: want four digits, column then row (like 0312)", id)
		}
	}
	c, err1 := strconv.Atoi(id[:2])
	r, err2 := strconv.Atoi(id[2:])
	if err1 != nil || err2 != nil {
		return -1, fmt.Errorf("hex %q: want four digits, column then row (like 0312)", id)
	}
	if c < 1 || r < 1 || c > g.Cols || r > g.Rows {
		return -1, fmt.Errorf("hex %s is off the map (columns 01-%02d, rows 01-%02d)", id, g.Cols, g.Rows)
	}
	return g.Index(c-1, r-1), nil
}

// Layout places hexes on a page: flat-topped hexes of circumradius Size
// pixels, with the top-left hex's centre at (OX, OY).
type Layout struct {
	Size   float64
	OX, OY float64
}

// Centre is the pixel centre of the hex at col, row.
func (l Layout) Centre(col, row int) (float64, float64) {
	x := l.OX + l.Size*1.5*float64(col)
	y := l.OY + l.Size*math.Sqrt(3)*(float64(row)+0.5*float64(col&1))
	return x, y
}

// Corner is corner k (0..5, clockwise from east) of a hex centred at x, y.
func (l Layout) Corner(x, y float64, k int) (float64, float64) {
	a := math.Pi / 3 * float64(k)
	return x + l.Size*math.Cos(a), y + l.Size*math.Sin(a)
}

// EdgeCorners are the two corners of the edge facing direction d.
// Directions run n, ne, se, s, sw, nw; corners run clockwise from east, so
// with y pointing down corner 0 is east, 1 is south-east and so on.
func EdgeCorners(d int) (int, int) {
	switch d {
	case 0: // n
		return 4, 5
	case 1: // ne
		return 5, 0
	case 2: // se
		return 0, 1
	case 3: // s
		return 1, 2
	case 4: // sw
		return 2, 3
	default: // nw
		return 3, 4
	}
}

// PixelSize is the width and height in pixels a whole grid needs, before
// the layout's origin offset.
func (l Layout) PixelSize(g Grid) (float64, float64) {
	w := l.Size*1.5*float64(g.Cols-1) + 2*l.Size
	h := l.Size * math.Sqrt(3) * (float64(g.Rows) + 0.5)
	if g.Cols == 1 {
		h = l.Size * math.Sqrt(3) * float64(g.Rows)
	}
	return w, h
}
