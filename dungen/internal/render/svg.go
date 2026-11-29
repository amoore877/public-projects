package render

import (
	"fmt"
	"html"
	"strings"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

// Square size and colours of the SVG map: an old-school blue map, with white
// gridded floors.
const (
	cell        = 16
	keyLine     = 18
	rockFill    = "#3d6fb6"
	floorFill   = "#ffffff"
	gridLine    = "#b9cde8"
	wallLine    = "#14284b"
	doorFill    = "#8a5a2b"
	tunnelFill  = "#c9c9c9" // secret passages
	serviceFill = "#efe3c4" // servants' passages
	padColour   = "#6a3d9a" // teleport pads
	outsideFill = "#284e85" // rock outside the --shape outline
)

// Cell is how many SVG pixels a square takes.
const Cell = cell

// SVG draws the map as an SVG image, with the header and key under it.
func SVG(d *dungeon.Dungeon, st Style) string {
	key := Key(d, st)
	if ShowWays(d) {
		key = append(append(key, "", "Ways in and out"), Ways(d)...)
	}
	if len(d.Links) > 0 {
		key = append(append(key, "", "Teleport network"), Network(d)...)
	}
	w, mapH := d.W*cell, d.H*cell
	cmd := wrapWords(d.Command(st.Scale), (w-16)/6) // 10px monospace is about 6px a character
	h := mapH + keyLine*(len(key)+2) + 14*len(cmd) + cell/2 + 4
	if st.MapOnly {
		h = mapH
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" font-family="Georgia, serif">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`+"\n", w, h)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="%s"/>`+"\n", w, mapH, rockFill)

	// Rock outside the --shape outline is darker, so the outline shows.
	if d.Opts.Shape != "" {
		b.WriteString(`<g fill="` + outsideFill + `">` + "\n")
		for y := range d.H {
			for x := range d.W {
				if d.Outside(x, y) > 0 && d.At(x, y) == dungeon.Rock {
					fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d"/>`+"\n", x*cell, y*cell, cell, cell)
				}
			}
		}
		b.WriteString("</g>\n")
	}

	// Open squares, each outlined faintly so the floor reads as a grid.
	b.WriteString(`<g fill="` + floorFill + `" stroke="` + gridLine + `" stroke-width="1">` + "\n")
	for y := range d.H {
		for x := range d.W {
			fill := ""
			switch d.At(x, y) {
			case dungeon.Tunnel, dungeon.SecretDoor:
				fill = ` fill="` + tunnelFill + `"`
			case dungeon.Service, dungeon.ServiceDoor:
				fill = ` fill="` + serviceFill + `"`
			case dungeon.Floor, dungeon.Corridor, dungeon.Door:
			default:
				continue
			}
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d"%s/>`+"\n", x*cell, y*cell, cell, cell, fill)
		}
	}
	b.WriteString("</g>\n")

	// Room walls, then doors drawn across the gaps in them.
	b.WriteString(`<g fill="none" stroke="` + wallLine + `" stroke-width="2.5">` + "\n")
	for _, r := range d.Rooms {
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d"/>`+"\n", r.X*cell, r.Y*cell, r.W*cell, r.H*cell)
	}
	b.WriteString("</g>\n")
	b.WriteString(`<g fill="` + doorFill + `" stroke="` + wallLine + `" stroke-width="1">` + "\n")
	for y := range d.H {
		for x := range d.W {
			c := d.At(x, y)
			if !dungeon.IsDoor(c) {
				continue
			}
			dw, dh := cell-4, cell/3
			if !d.Horizontal(x, y) {
				dw, dh = dh, dw
			}
			style := ""
			switch c {
			case dungeon.SecretDoor: // a dashed outline: there, but hidden
				style = ` fill="none" stroke-dasharray="2 2" stroke-width="1.5"`
			case dungeon.ServiceDoor:
				style = ` fill="` + serviceFill + `"`
			}
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d"%s/>`+"\n", x*cell+(cell-dw)/2, y*cell+(cell-dh)/2, dw, dh, style)
		}
	}
	b.WriteString("</g>\n")

	b.WriteString(`<g fill="` + wallLine + `" font-size="13" font-weight="bold" text-anchor="middle" dominant-baseline="central">` + "\n")
	for _, r := range d.Rooms {
		cx, cy := r.Center()
		fmt.Fprintf(&b, `<text x="%d" y="%d">%d</text>`+"\n", cx*cell+cell/2, cy*cell+cell/2, r.Num)
	}
	// Ways out at the edge: E for the main entrance, letters for the rest.
	for y := range d.H {
		for x := range d.W {
			if d.At(x, y) == dungeon.Corridor && d.OnEdge(x, y) {
				if w, ok := d.WayAt(x, y); ok {
					mark := "E"
					if !w.Main {
						mark = w.Label
					}
					fmt.Fprintf(&b, `<text x="%d" y="%d" fill="#b22222">%s</text>`+"\n", x*cell+cell/2, y*cell+cell/2, html.EscapeString(mark))
				}
			}
		}
	}
	b.WriteString("</g>\n")
	for _, w := range d.Ways {
		drawWay(&b, w)
	}
	for _, l := range d.Links {
		drawPad(&b, l, l.FromSquare, true)
		drawPad(&b, l, l.ToSquare, false)
	}

	if st.MapOnly {
		b.WriteString("</svg>\n")
		return b.String()
	}
	b.WriteString(`<g fill="#222222" font-size="13">` + "\n")
	y := mapH + keyLine + 2
	title := Header(d)
	if st.Scale > 0 {
		title += fmt.Sprintf(" · 1 square = %d ft", st.Scale)
	}
	fmt.Fprintf(&b, `<text x="8" y="%d" font-weight="bold">%s</text>`+"\n", y, html.EscapeString(title))
	for _, line := range key {
		y += keyLine
		fmt.Fprintf(&b, `<text x="8" y="%d">%s</text>`+"\n", y, html.EscapeString(line))
	}
	b.WriteString("</g>\n")
	for i, line := range cmd {
		fmt.Fprintf(&b, `<text x="8" y="%d" fill="#777777" font-size="10" font-family="Menlo, monospace">%s</text>`+"\n", y+keyLine+4+14*i, html.EscapeString(line))
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// wrapWords splits s at spaces into lines of at most width characters,
// keeping each flag with its value.
func wrapWords(s string, width int) []string {
	words := strings.Fields(s)
	var lines []string
	line := ""
	for i := 0; i < len(words); i++ {
		w := words[i]
		if strings.HasPrefix(w, "--") && i+1 < len(words) && !strings.HasPrefix(words[i+1], "--") {
			w += " " + words[i+1]
			i++
		}
		switch {
		case line == "":
			line = w
		case len(line)+1+len(w) <= width:
			line += " " + w
		default:
			lines = append(lines, line)
			line = w
		}
	}
	return append(lines, line)
}

// drawWay draws an in-room way's icon on each of its squares, with its label
// small in the corner (G22).
func drawWay(b *strings.Builder, w dungeon.Way) {
	if w.Kind == "" || w.Kind == "edge" {
		return
	}
	for _, q := range w.Squares {
		x, y := q[0]*cell, q[1]*cell
		switch w.Kind {
		case "stairs-down", "stairs-up":
			// Treads, closer together toward the bottom of the stairs.
			for i, f := range []int{3, 7, 10, 12} {
				if w.Kind == "stairs-up" {
					f = []int{4, 6, 9, 13}[i]
				}
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="1.5"/>`+"\n", x+2, y+f, x+cell-2, y+f, wallLine)
			}
		case "ladder":
			fmt.Fprintf(b, `<path d="M%d %dv%d M%d %dv%d M%d %dh%d M%d %dh%d M%d %dh%d" stroke="%s" stroke-width="1.5"/>`+"\n",
				x+4, y+1, cell-2, x+cell-4, y+1, cell-2, x+4, y+4, cell-8, x+4, y+8, cell-8, x+4, y+12, cell-8, wallLine)
		case "shaft":
			fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="%d" fill="#1a1a1a"/>`+"\n", x+cell/2, y+cell/2, cell/2-2)
		case "trapdoor":
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" fill="none" stroke="%s" stroke-dasharray="2 2"/>`+"\n", x+2, y+2, cell-4, cell-4, wallLine)
			fmt.Fprintf(b, `<path d="M%d %dL%d %d" stroke="%s"/>`+"\n", x+2, y+2, x+cell-2, y+cell-2, wallLine)
		case "teleport", "teleport-out":
			fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="%d" fill="none" stroke="#6a3d9a" stroke-width="1.5"/>`+"\n", x+cell/2, y+cell/2, cell/2-2)
			fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="2" fill="#6a3d9a"/>`+"\n", x+cell/2, y+cell/2)
		}
	}
	if len(w.Squares) == 0 {
		return
	}
	q := w.Squares[0]
	fmt.Fprintf(b, `<text x="%d" y="%d" font-size="7" fill="#b22222">%s</text>`+"\n", q[0]*cell+cell-5, q[1]*cell+7, html.EscapeString(w.Label))
}

// drawPad draws one end of a pad link: a circle with its label, red for a
// trap, with an arrow on the sending end of a one-way link and a dashed
// circle on its arrival end (G28).
func drawPad(b *strings.Builder, l dungeon.Link, q [2]int, from bool) {
	colour := padColour
	if l.Trap {
		colour = "#b22222"
	}
	dash := ""
	if l.OneWay && !from {
		dash = ` stroke-dasharray="2 2"`
	}
	x, y := q[0]*cell, q[1]*cell
	fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="%d" fill="#f3ecfa" stroke="%s" stroke-width="1.5"%s/>`+"\n", x+cell/2, y+cell/2, cell/2-1, colour, dash)
	label := l.Label
	if l.Trap && !from {
		label = "!"
	}
	fmt.Fprintf(b, `<text x="%d" y="%d" font-size="10" font-weight="bold" fill="%s" text-anchor="middle" dominant-baseline="central">%s</text>`+"\n", x+cell/2, y+cell/2, colour, html.EscapeString(label))
	if l.OneWay && from {
		fmt.Fprintf(b, `<path d="M%d %dl4 3l-4 3z" fill="%s"/>`+"\n", x+cell-3, y-1, colour)
	}
}
