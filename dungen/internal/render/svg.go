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
)

// SVG draws the map as an SVG image, with the header and key under it.
func SVG(d *dungeon.Dungeon, st Style) string {
	key := Key(d, st)
	w, mapH := d.W*cell, d.H*cell
	cmd := wrapWords(d.Command(st.Scale), (w-16)/6) // 10px monospace is about 6px a character
	h := mapH + keyLine*(len(key)+2) + 14*len(cmd) + cell/2 + 4
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" font-family="Georgia, serif">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`+"\n", w, h)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="%s"/>`+"\n", w, mapH, rockFill)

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
	// The way in: an E where the entrance corridor meets the edge.
	for y := range d.H {
		for x := range d.W {
			if d.At(x, y) == dungeon.Corridor && d.OnEdge(x, y) {
				fmt.Fprintf(&b, `<text x="%d" y="%d" fill="#b22222">E</text>`+"\n", x*cell+cell/2, y*cell+cell/2)
			}
		}
	}
	b.WriteString("</g>\n")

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
