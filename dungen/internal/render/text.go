// Package render draws a dungeon as text or SVG, with a key of numbered rooms
// for the DM to fill in.
package render

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

// Header is the line naming the map.
func Header(d *dungeon.Dungeon) string {
	return fmt.Sprintf("dungen · seed %d · %d×%d · %d rooms", d.Seed, d.W, d.H, len(d.Rooms))
}

// Style is how a map is drawn: Scale is feet per square in the key (0 for
// squares), and Depth adds each room's depth from the entrance to the key.
type Style struct {
	Scale int
	Depth bool
}

// Grid draws the map in ASCII: rooms walled with - and |, floor ., corridors
// #, doors +, secret passages : with secret doors S, servants' passages ;
// with their doors s, and each room's number on its floor.
func Grid(d *dungeon.Dungeon) []string {
	rows := make([][]byte, d.H)
	for y := range rows {
		rows[y] = make([]byte, d.W)
		for x := range rows[y] {
			rows[y][x] = glyph(d, x, y)
		}
	}
	for _, r := range d.Rooms {
		cx, cy := r.Center()
		label := strconv.Itoa(r.Num)
		x0 := max(r.X, min(cx-(len(label)-1)/2, r.X+r.W-len(label)))
		copy(rows[cy][x0:], label)
	}
	out := make([]string, d.H)
	for y, row := range rows {
		out[y] = strings.TrimRight(string(row), " ")
	}
	return out
}

func glyph(d *dungeon.Dungeon, x, y int) byte {
	switch d.At(x, y) {
	case dungeon.Floor:
		return '.'
	case dungeon.Corridor:
		if d.OnEdge(x, y) {
			return 'E' // the way in
		}
		return '#'
	case dungeon.Door:
		return '+'
	case dungeon.Tunnel:
		return ':'
	case dungeon.SecretDoor:
		return 'S'
	case dungeon.Service:
		return ';'
	case dungeon.ServiceDoor:
		return 's'
	case dungeon.Wall:
		if d.Horizontal(x, y) {
			return '-'
		}
		return '|'
	}
	return ' '
}

// Key lists each room with its size, where each door's corridors lead, and
// the DM's note or a blank to fill in. The entrance is marked.
func Key(d *dungeon.Dungeon, st Style) []string {
	unit := func(n int) string {
		if st.Scale > 0 {
			return strconv.Itoa(n * st.Scale)
		}
		return strconv.Itoa(n)
	}
	suffix := " squares"
	if st.Scale > 0 {
		suffix = " ft"
	}
	width := len(strconv.Itoa(len(d.Rooms)))
	out := make([]string, 0, len(d.Rooms))
	for i, r := range d.Rooms {
		parts := []string{unit(r.W) + "×" + unit(r.H) + suffix}
		if i == d.Entrance {
			parts = append(parts, "entrance")
		}
		if st.Depth && i != d.Entrance {
			if r.Depth < 0 {
				parts = append(parts, "unreachable")
			} else {
				parts = append(parts, "depth "+strconv.Itoa(r.Depth))
			}
		}
		if len(r.Doors) == 0 {
			parts = append(parts, "no exits")
		}
		for _, x := range r.Doors {
			var to []string
			if x.Outside {
				to = append(to, "outside")
			}
			for _, n := range x.To {
				to = append(to, strconv.Itoa(n))
			}
			if len(to) == 0 {
				to = []string{"dead end"}
			}
			kind := ""
			if x.Kind != "" {
				kind = " (" + x.Kind + ")"
			}
			parts = append(parts, x.Side+" → "+strings.Join(to, ", ")+kind)
		}
		note := r.Note
		if note == "" {
			note = "________________"
		}
		out = append(out, fmt.Sprintf("%*d. %s: %s", width, r.Num, strings.Join(parts, " · "), note))
	}
	return out
}

// Text is the whole text output: header, map, and key.
func Text(d *dungeon.Dungeon, st Style) string {
	var b strings.Builder
	b.WriteString(Header(d))
	if st.Scale > 0 {
		fmt.Fprintf(&b, " · 1 square = %d ft", st.Scale)
	}
	b.WriteString("\n\n")
	for _, row := range Grid(d) {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteString("\nKey\n")
	for _, line := range Key(d, st) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString("\n" + d.Command(st.Scale) + "\n")
	return b.String()
}
