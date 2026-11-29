// Package render draws a dungeon as text or SVG, with a key of numbered rooms
// for the DM to fill in.
package render

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

// Header is the line naming the map, so it can be made again.
func Header(d *dungeon.Dungeon) string {
	return fmt.Sprintf("dungen · seed %d · %d×%d · %d rooms", d.Seed, d.W, d.H, len(d.Rooms))
}

// Command is the dungen command line that makes this map again, scale
// included, so the inputs travel with the output.
func Command(d *dungeon.Dungeon, scale int) string {
	o := d.Opts
	return fmt.Sprintf("dungen --seed %d --width %d --height %d --rooms %d --loops %d --min %d --max %d --scale %d",
		d.Seed, o.Width, o.Height, o.Rooms, o.Loops, o.MinRoom, o.MaxRoom, scale)
}

// Grid draws the map in ASCII: rooms walled with - and |, floor ., corridors
// #, doors +, and each room's number on its floor.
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
		return '#'
	case dungeon.Door:
		return '+'
	case dungeon.Wall:
		if d.Horizontal(x, y) {
			return '-'
		}
		return '|'
	}
	return ' '
}

// Key lists each room with its size and where its corridors lead, and a
// blank for the DM's description. scale is feet per square; 0 gives squares.
func Key(d *dungeon.Dungeon, scale int) []string {
	unit := func(n int) string {
		if scale > 0 {
			return strconv.Itoa(n * scale)
		}
		return strconv.Itoa(n)
	}
	suffix := " squares"
	if scale > 0 {
		suffix = " ft"
	}
	width := len(strconv.Itoa(len(d.Rooms)))
	out := make([]string, 0, len(d.Rooms))
	for _, r := range d.Rooms {
		exits := "no exits"
		if len(r.Doors) > 0 {
			parts := make([]string, len(r.Doors))
			for i, x := range r.Doors {
				to := "dead end"
				if len(x.To) > 0 {
					nums := make([]string, len(x.To))
					for j, n := range x.To {
						nums[j] = strconv.Itoa(n)
					}
					to = strings.Join(nums, ", ")
				}
				parts[i] = x.Side + " → " + to
			}
			exits = strings.Join(parts, " · ")
		}
		out = append(out, fmt.Sprintf("%*d. %s×%s%s · %s: ________________", width, r.Num, unit(r.W), unit(r.H), suffix, exits))
	}
	return out
}

// Text is the whole text output: header, map, and key.
func Text(d *dungeon.Dungeon, scale int) string {
	var b strings.Builder
	b.WriteString(Header(d))
	if scale > 0 {
		fmt.Fprintf(&b, " · 1 square = %d ft", scale)
	}
	b.WriteString("\n\n")
	for _, row := range Grid(d) {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteString("\nKey\n")
	for _, line := range Key(d, scale) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString("\n" + Command(d, scale) + "\n")
	return b.String()
}
