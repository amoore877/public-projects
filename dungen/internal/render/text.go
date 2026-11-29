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
	h := fmt.Sprintf("dungen · seed %d · %d×%d · %d rooms", d.Seed, d.W, d.H, len(d.Rooms))
	if d.Opts.IsSaffron() {
		h += " · " + dungeon.Saffron
	}
	if d.Opts.Shape != "" {
		h += " · " + d.Opts.Shape
	}
	if d.Opts.Symmetry != "" {
		h += " · " + d.Opts.Symmetry
	}
	return h
}

// Style is how a map is drawn: Scale is feet per square in the key (0 for
// squares), and Depth adds each room's depth from the entrance to the key.
type Style struct {
	Scale int
	Depth bool
	// MapOnly draws just the map in SVG, without the header, key and
	// command under it, for the editor (G21).
	MapOnly bool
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
	for _, w := range d.Ways {
		if m, ok := wayMarks[w.Kind]; ok {
			for _, q := range w.Squares {
				rows[q[1]][q[0]] = m
			}
		}
	}
	for _, l := range d.Links {
		rows[l.FromSquare[1]][l.FromSquare[0]] = l.Label[0]
		to := l.Label[0]
		if l.Trap {
			to = '!' // where every trap pad arrives
		}
		rows[l.ToSquare[1]][l.ToSquare[0]] = to
	}
	for _, r := range d.Rooms {
		x0, y, _ := r.NumberAt()
		copy(rows[y][x0:], strconv.Itoa(r.Num))
	}
	out := make([]string, d.H)
	for y, row := range rows {
		out[y] = strings.TrimRight(string(row), " ")
	}
	return out
}

// wayMarks are how in-room ways show on the text map (G22).
var wayMarks = map[string]byte{
	"stairs-down": '>', "stairs-up": '<', "ladder": 'H', "shaft": 'O',
	"trapdoor": 'T', "teleport": '*', "teleport-out": '*',
}

// wayName is a kind as the key says it.
func wayName(kind string) string {
	switch kind {
	case "teleport-out":
		return "teleport (leads off the map)"
	case "trapdoor":
		return "trapdoor (hidden)"
	}
	return strings.ReplaceAll(kind, "-", " ")
}

// ShowWays reports whether the map has more to say about ways than the one
// edge entrance every map has had since v0.2, so plain maps read as before.
func ShowWays(d *dungeon.Dungeon) bool {
	return len(d.Ways) > 1 || (len(d.Ways) == 1 && d.Ways[0].Kind != "edge")
}

// Ways lists the ways in and out (G25).
func Ways(d *dungeon.Dungeon) []string {
	sides := map[string]string{"N": "north", "E": "east", "S": "south", "W": "west"}
	byLabel := map[string]dungeon.Way{}
	for _, w := range d.Ways {
		byLabel[w.Label] = w
	}
	var out []string
	for _, w := range d.Ways {
		var parts []string
		if w.Main {
			parts = append(parts, "entrance")
		}
		room := d.Rooms[w.Room-1]
		depth := fmt.Sprintf("depth %d", room.Depth)
		if room.Depth < 0 {
			depth = "unreachable"
		}
		switch {
		case w.Kind == "edge":
			parts = append(parts, fmt.Sprintf("edge, %s, into room %d", sides[w.Side], w.Room))
		case w.Kind == "":
			parts = append(parts, fmt.Sprintf("room %d", w.Room))
		case w.Link != "":
			o := byLabel[w.Link]
			parts = append(parts, fmt.Sprintf("%s · room %d (%s) ↔ %s in room %d", wayName(w.Kind), w.Room, depth, o.Label, o.Room))
		default:
			parts = append(parts, fmt.Sprintf("%s · room %d (%s)", wayName(w.Kind), w.Room, depth))
		}
		out = append(out, w.Label+". "+strings.Join(parts, " · "))
	}
	return out
}

func glyph(d *dungeon.Dungeon, x, y int) byte {
	switch d.At(x, y) {
	case dungeon.Floor:
		return '.'
	case dungeon.Corridor:
		if d.OnEdge(x, y) {
			if w, ok := d.WayAt(x, y); ok {
				if w.Main {
					return 'E' // the way in
				}
				return w.Label[0]
			}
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
		for _, w := range d.Ways {
			if w.Room == r.Num && w.Kind != "" && w.Kind != "edge" {
				parts = append(parts, fmt.Sprintf("%s (%s)", strings.ReplaceAll(w.Kind, "-", " "), w.Label))
			}
		}
		if pads := Pads(d, r.Num); len(pads) > 0 {
			parts = append(parts, "pads: "+strings.Join(pads, " · "))
		} else if len(r.Doors) == 0 {
			parts = append(parts, "no exits")
		}
		for _, x := range r.Doors {
			var to []string
			if x.Outside {
				if ShowWays(d) {
					to = append(to, "outside ("+strings.Join(x.Via, ", ")+")")
				} else {
					to = append(to, "outside")
				}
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

// Pads lists room num's teleport pads for its key line (G28): where each
// sends the party, or for the far end of a one-way link, where it's from.
func Pads(d *dungeon.Dungeon, num int) []string {
	var out []string
	for _, l := range d.Links {
		switch {
		case l.From == num:
			out = append(out, l.Label+" "+padArrow(l)+" "+padRoom(d, l.To)+padKind(l))
		case l.To == num && l.OneWay:
			out = append(out, l.Label+" ← "+strconv.Itoa(l.From)+padKind(l))
			if l.Trap {
				out[len(out)-1] += ", arriving at !"
			}
		case l.To == num:
			out = append(out, l.Label+" ↔ "+strconv.Itoa(l.From))
		}
	}
	return out
}

func padArrow(l dungeon.Link) string {
	if l.OneWay {
		return "→"
	}
	return "↔"
}

func padRoom(d *dungeon.Dungeon, num int) string {
	if num-1 == d.Entrance {
		return strconv.Itoa(num) + ", the entrance"
	}
	return strconv.Itoa(num)
}

func padKind(l dungeon.Link) string {
	switch {
	case l.Trap:
		return " (trap)"
	case l.OneWay:
		return " (one-way)"
	}
	return ""
}

// Network lists every pad link (G28).
func Network(d *dungeon.Dungeon) []string {
	out := make([]string, 0, len(d.Links))
	for _, l := range d.Links {
		out = append(out, fmt.Sprintf("%s. %d %s %s%s", l.Label, l.From, padArrow(l), padRoom(d, l.To), padKind(l)))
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
	if ShowWays(d) {
		b.WriteString("\nWays in and out\n")
		for _, line := range Ways(d) {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	if len(d.Links) > 0 {
		b.WriteString("\nTeleport network\n")
		for _, line := range Network(d) {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteString("\n" + d.Command(st.Scale) + "\n")
	return b.String()
}
