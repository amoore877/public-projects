package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/render"
)

const (
	panelW = 38 // the side panel's width
	gutter = 3  // " │ " between map and panel
	minW   = 60
	minH   = 14
	margin = 2 // squares kept in view past the cursor when scrolling
)

// How each kind of square shows.
const (
	sPlain = iota
	sWall
	sDoor
	sSecret
	sService
	sNumber
	sMark // ways, pads and edge exits
	sOutside
	sBox    // inside the marked area
	sStroke // a square of the stroke being painted
	sCursor
)

var styles = []lipgloss.Style{
	sPlain:   lipgloss.NewStyle(),
	sWall:    lipgloss.NewStyle().Foreground(lipgloss.Blue),
	sDoor:    lipgloss.NewStyle().Foreground(lipgloss.Yellow).Bold(true),
	sSecret:  lipgloss.NewStyle().Foreground(lipgloss.Magenta),
	sService: lipgloss.NewStyle().Foreground(lipgloss.Cyan),
	sNumber:  lipgloss.NewStyle().Bold(true),
	sMark:    lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true),
	sOutside: lipgloss.NewStyle().Foreground(lipgloss.BrightBlack),
	sBox:     lipgloss.NewStyle().Background(lipgloss.Blue).Foreground(lipgloss.BrightWhite),
	sStroke:  lipgloss.NewStyle().Background(lipgloss.Yellow).Foreground(lipgloss.Black),
	sCursor:  lipgloss.NewStyle().Reverse(true),
}

var (
	styleTitle = lipgloss.NewStyle().Bold(true)
	styleError = lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true)
	styleFaint = lipgloss.NewStyle().Faint(true)
)

// brushGlyph is how a painted square shows before the stroke is made.
var brushGlyph = map[string]byte{
	"rock": ' ', "floor": '.', "corridor": '#', "door": '+', "wall": '=',
	"tunnel": ':', "secret-door": 'S', "service": ';', "service-door": 's',
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "dungen edit · " + filepath.Base(m.s.Path)
	return v
}

func (m *Model) mapW() int { return max(1, m.w-panelW-gutter) }
func (m *Model) mapH() int { return max(1, m.h-3) }

// scroll keeps the cursor in view.
func (m *Model) scroll() {
	d := m.d()
	m.ox = keepIn(m.ox, m.cx, m.mapW(), d.W)
	m.oy = keepIn(m.oy, m.cy, m.mapH(), d.H)
}

func keepIn(o, c, view, size int) int {
	mg := min(margin, (view-1)/2)
	if c < o+mg {
		o = c - mg
	}
	if c > o+view-1-mg {
		o = c - view + 1 + mg
	}
	return max(0, min(o, size-view))
}

// render draws the whole screen.
func (m *Model) render() string {
	if m.w < minW || m.h < minH {
		return fmt.Sprintf("dungen edit needs a terminal of at least %d×%d (this one is %d×%d).\nq quits.", minW, minH, m.w, m.h)
	}
	if m.mode == help {
		return m.renderHelp()
	}
	d := m.d()
	lines := []string{ansi.Truncate(styleTitle.Render(filepath.Base(m.s.Path)+" · "+render.Header(d)), m.w, "…")}
	rows := m.mapRows()
	panel := m.panel()
	for i := range m.mapH() {
		p := ""
		if i < len(panel) {
			p = panel[i]
		}
		lines = append(lines, rows[i]+styleFaint.Render(" │ ")+p)
	}
	lines = append(lines, m.statusLine(), m.hintLine())
	return strings.Join(lines, "\n")
}

// mapRows draws the part of the map in view, with the cursor, the marked
// area and the stroke being painted.
func (m *Model) mapRows() []string {
	d := m.d()
	grid := render.Grid(d)
	var bx, by, bw, bh int
	if m.mark != nil {
		bx, by, bw, bh = m.box()
	}
	out := make([]string, m.mapH())
	for i := range out {
		y := m.oy + i
		var b strings.Builder
		run, runStyle := []byte{}, -1
		flush := func() {
			if len(run) > 0 {
				b.WriteString(styles[runStyle].Render(string(run)))
			}
			run = run[:0]
		}
		for j := range m.mapW() {
			x := m.ox + j
			ch, st := byte(' '), sPlain
			if y < d.H && x < d.W {
				if x < len(grid[y]) {
					ch = grid[y][x]
				}
				st = squareStyle(d, x, y, ch)
				if _, ok := m.stroke[[2]int{x, y}]; ok {
					ch, st = brushGlyph[Palette[m.brush]], sStroke
				} else if m.mark != nil && x >= bx && x < bx+bw && y >= by && y < by+bh {
					st = sBox
				}
				if x == m.cx && y == m.cy {
					st = sCursor
					if m.grab != "" {
						ch = '@'
					}
				}
			}
			if st != runStyle {
				flush()
				runStyle = st
			}
			run = append(run, ch)
		}
		flush()
		out[i] = b.String()
	}
	return out
}

// squareStyle colours a square by its kind, with room numbers bold and
// ways, pads and exits red.
func squareStyle(d *dungeon.Dungeon, x, y int, ch byte) int {
	if ch >= '0' && ch <= '9' {
		return sNumber
	}
	switch c := d.At(x, y); c {
	case dungeon.Wall:
		return sWall
	case dungeon.Door:
		return sDoor
	case dungeon.Tunnel, dungeon.SecretDoor:
		return sSecret
	case dungeon.Service, dungeon.ServiceDoor:
		return sService
	case dungeon.Floor, dungeon.Corridor:
		if ch != '.' && ch != '#' {
			return sMark
		}
	case dungeon.Rock:
		if d.Opts.Shape != "" && d.Outside(x, y) > 0 {
			return sOutside
		}
	}
	return sPlain
}

// panel is the side panel: the square and room under the cursor, the
// brush, the mark, and history.
func (m *Model) panel() []string {
	d := m.d()
	var p []string
	add := func(s string) { p = append(p, wrap(s, panelW)...) }
	if m.saveErr != nil {
		for _, l := range wrap("Not saved: "+m.saveErr.Error(), panelW) {
			p = append(p, styleError.Render(l))
		}
	}
	add(fmt.Sprintf("Square %d,%d · %s", m.cx, m.cy, cellName(d.At(m.cx, m.cy))))
	if r := m.room(); r > 0 {
		room := d.Rooms[r-1]
		add("")
		p = append(p, styleTitle.Render(fmt.Sprintf("Room %d", r)))
		for _, part := range strings.Split(keyInfo(d, m.s.Scale, r), " · ") {
			add(part)
		}
		n := room.Note
		if n == "" {
			n = "(no note · enter to write one)"
		}
		add("Note: " + strings.ReplaceAll(n, "\n", " ⏎ "))
		for _, x := range room.Doors {
			if x.X == m.cx && x.Y == m.cy {
				add("Door here: " + doorText(x))
			}
		}
	}
	if w, ok := m.wayHere(); ok {
		add(fmt.Sprintf("Way %s here: %s", w.Label, wayLabel(w.Kind)))
	}
	if l, ok := d.PadAt(m.cx, m.cy); ok {
		add("Pad here: " + l.Label)
	}
	add("")
	add(fmt.Sprintf("Brush %d: %s", m.brush+1, Palette[m.brush]))
	if m.stroke != nil {
		add(fmt.Sprintf("Painting: %d squares", len(m.stroke)))
	}
	if m.mark != nil {
		_, _, w, h := m.box()
		add(fmt.Sprintf("Marked %d,%d to here · %d×%d", m.mark[0], m.mark[1], w, h))
	}
	if m.grab != "" {
		add("Moving way " + m.grab)
	}
	add(fmt.Sprintf("%d edits · undo %s · redo %s", len(d.Edits), yes(m.s.CanUndo()), yes(m.s.CanRedo())))
	add("")
	p = append(p, styleTitle.Render("Palette"))
	for i := 0; i < len(Palette); i += 2 {
		line := m.swatch(i)
		if i+1 < len(Palette) {
			line += strings.Repeat(" ", 18-ansi.StringWidth(line)) + m.swatch(i+1)
		}
		p = append(p, line)
	}
	return p
}

// swatch is one brush in the palette, picked out if it's the brush in use.
func (m *Model) swatch(i int) string {
	s := fmt.Sprintf("%d %c %s", i+1, brushGlyph[Palette[i]], Palette[i])
	if i == m.brush {
		return styles[sCursor].Render(s)
	}
	return s
}

// keyInfo is room r's key line without its number and note.
func keyInfo(d *dungeon.Dungeon, scale, r int) string {
	blank := d.Clone()
	for i := range blank.Rooms {
		blank.Rooms[i].Note = ""
	}
	line := render.Key(blank, render.Style{Scale: scale, Depth: true})[r-1]
	return line[strings.Index(line, ". ")+2 : strings.LastIndex(line, ": ")]
}

func doorText(x dungeon.Exit) string {
	var to []string
	if x.Outside {
		to = append(to, "outside")
	}
	for _, n := range x.To {
		to = append(to, fmt.Sprint(n))
	}
	if len(to) == 0 {
		to = []string{"dead end"}
	}
	s := x.Side + " → " + strings.Join(to, ", ")
	if x.Kind != "" {
		s += " (" + x.Kind + ")"
	}
	return s
}

func cellName(c dungeon.Cell) string {
	for name, k := range dungeon.CellNames {
		if k == c {
			return name
		}
	}
	return "rock"
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// statusLine is the prompt being answered, or the last thing that
// happened.
func (m *Model) statusLine() string {
	switch m.mode {
	case note:
		text := fmt.Sprintf("Note for room %d: %s█", m.inRoom, strings.ReplaceAll(string(m.input), "\n", "⏎"))
		tail := "  · enter saves · esc cancels"
		avail := max(1, m.w-ansi.StringWidth(tail))
		if w := ansi.StringWidth(text); w > avail {
			text = "…" + ansi.TruncateLeft(text, w-avail+1, "")
		}
		return text + styleFaint.Render(tail)
	case confirm:
		return ansi.Truncate(styleError.Render(m.ask), m.w, "…")
	case wayKind:
		var ks []string
		for i, k := range WayKinds {
			ks = append(ks, fmt.Sprintf("%d %s", i+1, wayLabel(k)))
		}
		return ansi.Truncate("Add a way here: "+strings.Join(ks, " · ")+" · any other key cancels", m.w, "…")
	case export:
		return ansi.Truncate("Export beside the map file: t text · s SVG · any other key cancels", m.w, "…")
	}
	if m.bad {
		return ansi.Truncate(styleError.Render(m.status), m.w, "…")
	}
	return ansi.Truncate(m.status, m.w, "…")
}

func (m *Model) hintLine() string {
	return ansi.Truncate(styleFaint.Render("? help · enter note · 1-9 brush · space paint · b stroke · m mark · a room · r/R re-roll · w way · g move · x delete · u undo · e export · q quit"), m.w, "…")
}

var helpText = `dungen edit · keys

Moving
  arrows or h j k l     move the cursor (shift or H J K L: 8 squares)
  tab, shift+tab        jump to the next or previous room

Rooms and notes
  enter                 write the note for the room under the cursor
                        (enter saves, esc cancels, ctrl+u clears)
  m                     mark a corner; m again moves it, esc clears it
  a                     add a room whose floor runs from the mark to here
  x                     delete the way, or else the room, under the cursor
  r                     re-roll the corridors of the room under the cursor
  R                     re-roll the rooms inside the marked area

Painting
  1 to 9                pick the brush (see the palette in the panel)
  space                 paint the square under the cursor
  b                     start a stroke: move to paint, b or enter to finish,
                        esc to cancel; a stroke undoes in one step

Ways
  w                     add a way here (stairs, ladder, …, teleport pair, edge exit)
  g                     pick up the way here; g or enter puts it down

Everything else
  u, U (or ctrl+r)      undo, redo (100 steps)
  e                     export the map and key as text or SVG
  q                     quit; every change is already saved

Arrows and page keys scroll; any other key closes this.`

func (m *Model) renderHelp() string {
	lines := strings.Split(helpText, "\n")
	if len(lines) > m.h {
		// Title, a window of the rest, and where it is (a 31-line help on
		// an 80×24 terminal used to lose its last keys).
		body := lines[1:]
		page := max(1, m.h-2)
		off := max(0, min(m.helpOff, len(body)-page))
		end := min(len(body), off+page)
		lines = append([]string{lines[0]}, body[off:end]...)
		lines = append(lines, styleFaint.Render(fmt.Sprintf("↑↓ pgup pgdn scroll · lines %d–%d of %d · any other key closes", off+1, end, len(body))))
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.w, "…")
	}
	lines[0] = styleTitle.Render(lines[0])
	return strings.Join(lines, "\n")
}

// wrap breaks s into lines of at most width cells at spaces.
func wrap(s string, width int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		switch {
		case line == "":
			line = w
		case ansi.StringWidth(line)+1+ansi.StringWidth(w) <= width:
			line += " " + w
		default:
			out = append(out, line)
			line = w
		}
		for ansi.StringWidth(line) > width {
			head := ansi.Truncate(line, width, "")
			if head == "" {
				_, size := utf8.DecodeRuneInString(line)
				head = line[:size]
			}
			out = append(out, head)
			line = line[len(head):]
		}
	}
	return append(out, line)
}
