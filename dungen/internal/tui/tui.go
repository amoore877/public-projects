// Package tui is dungen's terminal editor (G18): the map with a cursor, a
// side panel for what's under it, and keys for every edit the web editor
// makes. Every change goes through the shared edit session (G20) and is
// saved at once.
package tui

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
	"github.com/amoore877/public-projects/dungen/internal/render"
)

// Palette is the order of the paint brushes, picked with 1 to 9.
// Floor comes first, as in the web editor (G33).
var Palette = []string{"floor", "rock", "corridor", "door", "wall", "tunnel", "secret-door", "service", "service-door"}

// WayKinds are the ways w can add, picked with 1 to 8: the in-room kinds,
// then a linked teleport pair and an edge exit (G34).
var WayKinds = dungeon.AddWayKinds

// Seed makes the seed of each re-roll; it's swapped in tests.
var Seed = rand.Uint64

type mode int

const (
	normal  mode = iota
	note         // typing a room's key note
	confirm      // y or n to a delete
	wayKind      // picking the kind of a new way
	export       // t or s
	help
)

// Model is the editor.
type Model struct {
	s      *edit.Session
	w, h   int // terminal size
	cx, cy int // cursor square
	ox, oy int // top-left square in view

	mode    mode
	brush   int            // index into Palette
	stroke  map[[2]int]int // squares of the stroke being painted, in order
	mark    *[2]int        // a corner marked with m
	grab    string         // the label of the way being moved
	padA    *[2]int        // the first pad of a teleport pair being placed
	helpOff int            // first help line shown below the title, when it scrolls
	input   []rune         // the note being typed
	inRoom  int            // the room the note is for
	ask     string         // the delete question
	answer  func()         // what y does
	status  string
	bad     bool // status is an error
	saveErr error
}

// New starts the editor on a session, with the cursor in the entrance.
func New(s *edit.Session) *Model {
	m := &Model{s: s}
	if len(s.Map.Rooms) > 0 {
		m.cx, m.cy = s.Map.Rooms[s.Map.Entrance].Center()
	}
	m.status = "? for help"
	return m
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) d() *dungeon.Dungeon { return m.s.Map }

// Update handles a key, a paste or a resize.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.scroll()
	case tea.PasteMsg:
		if m.mode == note {
			m.input = append(m.input, []rune(strings.ReplaceAll(msg.Content, "\r", ""))...)
		}
	case tea.KeyPressMsg:
		k := msg.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case note:
			m.noteKey(msg)
		case confirm:
			if k == "y" {
				m.answer()
			} else {
				m.say("Kept it")
			}
			m.mode = normal
		case wayKind:
			m.mode = normal
			if i, err := strconv.Atoi(k); err == nil && i >= 1 && i <= len(WayKinds) {
				if WayKinds[i-1] == "teleport" {
					m.padA = &[2]int{m.cx, m.cy}
					m.say("First pad here: move to the other pad's square and press enter (esc cancels)")
					break
				}
				m.do(dungeon.Edit{Op: "add-way", Kind: WayKinds[i-1], X: m.cx, Y: m.cy}, "Added "+wayLabel(WayKinds[i-1]))
			} else {
				m.say("No way added")
			}
		case export:
			m.mode = normal
			m.export(k)
		case help:
			// Arrows and page keys scroll a help taller than the terminal;
			// any other key closes it.
			body := len(strings.Split(helpText, "\n")) - 1
			page := max(1, m.h-2)
			switch k {
			case "down", "j":
				m.helpOff++
			case "up", "k":
				m.helpOff--
			case "pgdown", "space":
				m.helpOff += page
			case "pgup":
				m.helpOff -= page
			case "home", "g":
				m.helpOff = 0
			case "end", "G":
				m.helpOff = body
			default:
				m.mode, m.helpOff = normal, 0
			}
			m.helpOff = max(0, min(m.helpOff, body-page))
		default:
			if k == "q" {
				if m.stroke != nil {
					m.finishStroke() // paint what was stroked, then quit
				}
				return m, tea.Quit
			}
			m.key(k)
		}
		m.scroll()
	}
	return m, nil
}

// key handles a key in the normal mode.
func (m *Model) key(k string) {
	d := m.d()
	switch k {
	case "left", "h":
		m.move(-1, 0)
	case "right", "l":
		m.move(1, 0)
	case "up", "k":
		m.move(0, -1)
	case "down", "j":
		m.move(0, 1)
	case "shift+left", "H":
		m.move(-8, 0)
	case "shift+right", "L":
		m.move(8, 0)
	case "shift+up", "K":
		m.move(0, -8)
	case "shift+down", "J":
		m.move(0, 8)
	case "tab", "shift+tab":
		m.nextRoom(k == "tab")
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		m.brush = int(k[0] - '1')
		m.say("Brush: " + Palette[m.brush])
	case "space":
		if m.stroke == nil {
			m.do(dungeon.Edit{Op: "paint", X: m.cx, Y: m.cy, Cell: Palette[m.brush]}, "Painted "+Palette[m.brush])
		} else {
			m.say("Painting a stroke: move to paint, b or enter to finish, esc to cancel")
		}
	case "b":
		if m.stroke == nil {
			m.stroke = map[[2]int]int{{m.cx, m.cy}: 0}
			m.say("Painting " + Palette[m.brush] + ": move to paint, b to finish, esc to cancel")
		} else {
			m.finishStroke()
		}
	case "m":
		if m.mark == nil {
			m.mark = &[2]int{m.cx, m.cy}
			m.say("Marked a corner: move to the other, then a to add a room or R to re-roll the rooms inside")
		} else {
			m.mark = &[2]int{m.cx, m.cy} // m again moves the mark; esc clears it
			m.say("Moved the mark here: esc clears it")
		}
	case "a":
		if m.mark == nil {
			m.fail("Mark one corner of the room's floor with m first")
			return
		}
		x, y, w, h := m.box()
		m.mark = nil
		m.do(dungeon.Edit{Op: "add-room", X: x, Y: y, W: w, H: h, Seed: Seed()}, fmt.Sprintf("Added a %d×%d room", w, h)) // the seed digs its corridors (G35)
	case "R":
		if m.mark == nil {
			m.fail("Mark one corner of the area with m first")
			return
		}
		x, y, w, h := m.box()
		m.mark = nil
		m.do(dungeon.Edit{Op: "reroll-area", X: x, Y: y, W: w, H: h, Seed: Seed()}, "Re-rolled the rooms in the area")
	case "r":
		if r := m.room(); r > 0 {
			m.do(dungeon.Edit{Op: "reroll-room", Room: r, Seed: Seed()}, fmt.Sprintf("Re-rolled room %d's corridors", r))
		} else {
			m.fail("No room here to re-roll")
		}
	case "enter":
		if m.padA != nil {
			a := *m.padA
			m.padA = nil
			m.do(dungeon.Edit{Op: "add-way", Kind: "teleport", X: a[0], Y: a[1], X2: m.cx, Y2: m.cy}, "Added a teleport pair")
			return
		}
		if m.grab != "" {
			m.drop()
			return
		}
		if m.stroke != nil {
			m.finishStroke()
			return
		}
		r := m.room()
		if r == 0 {
			m.fail("No room here to write a note for")
			return
		}
		m.mode, m.inRoom = note, r
		m.input = []rune(d.Rooms[r-1].Note)
	case "w":
		m.mode = wayKind
	case "g":
		if m.grab != "" {
			m.drop()
		} else if w, ok := m.wayHere(); ok {
			if w.Kind == "edge" || w.Kind == "" {
				m.fail(fmt.Sprintf("Way %s isn't on a room's floor, so it can't be moved", w.Label))
			} else {
				m.grab = w.Label
				m.say("Moving way " + w.Label + ": move to where it goes, then g or enter")
			}
		} else {
			m.fail("No way here to move")
		}
	case "x":
		if w, ok := m.wayHere(); ok {
			label := w.Label
			m.ask = fmt.Sprintf("Delete way %s (%s)? y or n", label, wayLabel(w.Kind))
			m.answer = func() { m.do(dungeon.Edit{Op: "delete-way", Label: label}, "Deleted way "+label) }
			m.mode = confirm
		} else if r := m.room(); r > 0 {
			m.ask = fmt.Sprintf("Delete room %d? y or n", r)
			m.answer = func() { m.do(dungeon.Edit{Op: "delete-room", Room: r}, fmt.Sprintf("Deleted room %d", r)) }
			m.mode = confirm
		} else {
			m.fail("Nothing here to delete")
		}
	case "u", "ctrl+z":
		if err := m.s.Undo(); err != nil {
			m.fail("Nothing to undo")
			return
		}
		m.stroke, m.grab = nil, ""
		m.save("Undid the last change")
	case "U", "ctrl+r":
		if err := m.s.Redo(); err != nil {
			m.fail("Nothing to redo")
			return
		}
		m.stroke, m.grab = nil, ""
		m.save("Redid it")
	case "e":
		m.mode = export
	case "?":
		m.mode = help
	case "esc":
		switch {
		case m.padA != nil:
			m.padA = nil
			m.say("Teleport pair cancelled")
		case m.stroke != nil:
			m.stroke = nil
			m.say("Stroke cancelled")
		case m.grab != "":
			m.grab = ""
			m.say("Way left where it was")
		case m.mark != nil:
			m.mark = nil
			m.say("Mark cleared")
		}
	}
}

// noteKey types into a note: enter saves it, esc leaves it as it was.
func (m *Model) noteKey(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "enter":
		m.mode = normal
		m.do(dungeon.Edit{Op: "note", Room: m.inRoom, Note: string(m.input)}, fmt.Sprintf("Saved room %d's note", m.inRoom))
	case "esc":
		m.mode = normal
		m.say("Note left as it was")
	case "backspace":
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case "ctrl+u":
		m.input = nil
	default:
		if msg.Text != "" {
			m.input = append(m.input, []rune(msg.Text)...)
		}
	}
}

// move steps the cursor, adding squares to a stroke as it goes.
func (m *Model) move(dx, dy int) {
	d := m.d()
	steps := max(abs(dx), abs(dy))
	for range steps {
		nx, ny := m.cx+sign(dx), m.cy+sign(dy)
		if nx < 0 || ny < 0 || nx >= d.W || ny >= d.H {
			break
		}
		m.cx, m.cy = nx, ny
		if m.stroke != nil {
			if _, ok := m.stroke[[2]int{nx, ny}]; !ok {
				m.stroke[[2]int{nx, ny}] = len(m.stroke)
			}
		}
	}
}

// nextRoom jumps the cursor to the next room's middle, or the one before.
func (m *Model) nextRoom(forward bool) {
	d := m.d()
	if len(d.Rooms) == 0 {
		return
	}
	i := m.room() - 1 // -1 when outside any room
	if forward {
		i = (i + 1) % len(d.Rooms)
	} else if i <= 0 {
		i = len(d.Rooms) - 1
	} else {
		i--
	}
	if m.stroke != nil {
		m.finishStroke() // paint what was stroked before jumping away
	}
	m.cx, m.cy = d.Rooms[i].Center()
}

// finishStroke paints the stroke's squares as one undo step.
func (m *Model) finishStroke() {
	es := make([]dungeon.Edit, len(m.stroke))
	for q, i := range m.stroke {
		es[i] = dungeon.Edit{Op: "paint", X: q[0], Y: q[1], Cell: Palette[m.brush]}
	}
	m.stroke = nil
	made, refused := m.s.ApplyAll(es)
	if made == 0 {
		m.fail("Painted nothing: " + refused[0].Error())
		return
	}
	msg := fmt.Sprintf("Painted %d squares of %s", made, Palette[m.brush])
	if len(refused) > 0 {
		msg += fmt.Sprintf("; skipped %d (%v)", len(refused), refused[0])
	}
	m.save(msg)
}

// drop puts a way being moved down at the cursor.
func (m *Model) drop() {
	label := m.grab
	m.grab = ""
	m.do(dungeon.Edit{Op: "move-way", Label: label, X: m.cx, Y: m.cy}, "Moved way "+label)
}

// do makes an edit and saves, or says why it was refused.
func (m *Model) do(e dungeon.Edit, done string) {
	if err := m.s.Apply(e); err != nil {
		m.fail(capital(err.Error()))
		return
	}
	m.save(done)
}

// save writes the map after a change; a failure stays on screen until a
// save works.
func (m *Model) save(done string) {
	m.saveErr = m.s.Save()
	m.say(done)
	if m.saveErr != nil {
		m.fail("Not saved: " + m.saveErr.Error())
	}
}

// export writes the map with its key beside the map file, as text or SVG.
func (m *Model) export(k string) {
	var ext, body string
	st := render.Style{Scale: m.s.Scale}
	switch k {
	case "t":
		ext, body = ".txt", render.Text(m.d(), st)
	case "s":
		ext, body = ".svg", render.SVG(m.d(), st)
	default:
		m.say("Nothing exported")
		return
	}
	path := strings.TrimSuffix(m.s.Path, filepath.Ext(m.s.Path)) + ext
	write := func() {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			m.fail("Not exported: " + err.Error())
			return
		}
		m.say("Exported " + path)
	}
	if _, err := os.Stat(path); err == nil {
		// It may be an SVG rendered earlier with other options: ask first.
		m.ask = fmt.Sprintf("%s exists; replace it? y or n", filepath.Base(path))
		m.answer = write
		m.mode = confirm
		return
	}
	write()
}

func (m *Model) say(s string)  { m.status, m.bad = s, false }
func (m *Model) fail(s string) { m.status, m.bad = s, true }

// box is the rectangle from the mark to the cursor, both included.
func (m *Model) box() (x, y, w, h int) {
	x, y = min(m.mark[0], m.cx), min(m.mark[1], m.cy)
	return x, y, abs(m.mark[0]-m.cx) + 1, abs(m.mark[1]-m.cy) + 1
}

// room is the number of the room whose floor or wall is under the cursor,
// or 0.
func (m *Model) room() int { return roomAt(m.d(), m.cx, m.cy) }

func roomAt(d *dungeon.Dungeon, x, y int) int {
	for _, r := range d.Rooms {
		if x >= r.X-1 && x <= r.X+r.W && y >= r.Y-1 && y <= r.Y+r.H {
			return r.Num
		}
	}
	return 0
}

// wayHere is the way under the cursor, if any.
func (m *Model) wayHere() (dungeon.Way, bool) {
	w, ok := m.d().WayAt(m.cx, m.cy)
	if !ok || w.Kind == "" {
		return dungeon.Way{}, false
	}
	return w, true
}

func wayLabel(kind string) string {
	switch kind {
	case "teleport":
		return "teleport pair"
	case "edge":
		return "edge exit"
	}
	return strings.ReplaceAll(kind, "-", " ")
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
