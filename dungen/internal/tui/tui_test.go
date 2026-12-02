package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
)

// open makes a map, saves it and opens the editor on it in a 120×40
// terminal.
func open(t *testing.T, o dungeon.Options) (*Model, string) {
	t.Helper()
	d, err := dungeon.Generate(o)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "map.json")
	s := edit.New(d, 10, path)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	m := New(s)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m, path
}

func key(k string) tea.KeyPressMsg {
	codes := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "backspace": tea.KeyBackspace,
	}
	switch {
	case k == "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case strings.HasPrefix(k, "shift+"):
		return tea.KeyPressMsg{Code: codes[k[6:]], Mod: tea.ModShift}
	case strings.HasPrefix(k, "ctrl+"):
		return tea.KeyPressMsg{Code: rune(k[5]), Mod: tea.ModCtrl}
	}
	if c, ok := codes[k]; ok {
		return tea.KeyPressMsg{Code: c}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

// press sends keys; a word in brackets is one key, anything else is typed
// a character at a time.
func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		if strings.HasPrefix(k, "[") {
			_, cmd = m.Update(key(strings.Trim(k, "[]")))
			continue
		}
		for _, r := range k {
			_, cmd = m.Update(key(string(r)))
		}
	}
	return cmd
}

func screen(m *Model) string { return ansi.Strip(m.View().Content) }

func reload(t *testing.T, path string) *dungeon.Dungeon {
	t.Helper()
	s, err := edit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s.Map
}

// rockAt finds where a w×h floor fits with its walls and a square of rock
// all round.
func rockAt(t *testing.T, d *dungeon.Dungeon, w, h int) (int, int) {
	t.Helper()
	for y := 3; y+h+3 < d.H; y++ {
	next:
		for x := 3; x+w+3 < d.W; x++ {
			for yy := y - 2; yy < y+h+2; yy++ {
				for xx := x - 2; xx < x+w+2; xx++ {
					if d.At(xx, yy) != dungeon.Rock {
						continue next
					}
				}
			}
			return x, y
		}
	}
	t.Fatal("no rock for a room")
	return 0, 0
}

func TestViewShowsRoomUnderCursor(t *testing.T) {
	m, _ := open(t, dungeon.Options{Seed: 3})
	d := m.d()
	e := d.Rooms[d.Entrance]
	got := screen(m)
	for _, want := range []string{"map.json · dungen · seed 3", "Room " + strconv.Itoa(e.Num), "entrance", "Note: (no note", "Brush 1: floor", "? help"} {
		if !strings.Contains(got, want) {
			t.Errorf("screen lacks %q:\n%s", want, got)
		}
	}
	// A door shows where it leads.
	x := e.Doors[0]
	m.cx, m.cy = x.X, x.Y
	if got := screen(m); !strings.Contains(got, "Door here: "+x.Side+" →") {
		t.Errorf("no door line:\n%s", got)
	}
	// Tab goes room to room.
	press(m, "[tab]")
	if r := m.room(); r != e.Num%len(d.Rooms)+1 {
		t.Errorf("tab went to room %d", r)
	}
	press(m, "[shift+tab]", "[shift+tab]")
	if r := m.room(); r != (e.Num+len(d.Rooms)-2)%len(d.Rooms)+1 {
		t.Errorf("shift+tab went to room %d", r)
	}
}

func TestMovingAndScrolling(t *testing.T) {
	m, _ := open(t, dungeon.Options{Seed: 1, Width: 160, Height: 60})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m.cx, m.cy = 0, 0
	press(m, "[right]", "l", "[down]", "j")
	if m.cx != 2 || m.cy != 2 {
		t.Fatalf("cursor at %d,%d", m.cx, m.cy)
	}
	press(m, "[shift+right]", "L", "J", "[shift+down]", "H", "[shift+left]", "K", "[shift+up]", "k", "[up]", "h", "[left]")
	if m.cx != 0 || m.cy != 0 {
		t.Fatalf("cursor at %d,%d", m.cx, m.cy)
	}
	press(m, "h", "k") // the edge stops it
	if m.cx != 0 || m.cy != 0 {
		t.Fatalf("cursor left the map: %d,%d", m.cx, m.cy)
	}
	for range 30 {
		press(m, "L", "J")
	}
	if m.cx != 159 || m.cy != 59 {
		t.Fatalf("cursor at %d,%d", m.cx, m.cy)
	}
	if m.ox != 160-m.mapW() || m.oy != 60-m.mapH() {
		t.Fatalf("view at %d,%d", m.ox, m.oy)
	}
	for _, l := range strings.Split(screen(m), "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Fatalf("line %d wide: %q", w, l)
		}
	}
}

func TestNotes(t *testing.T) {
	m, path := open(t, dungeon.Options{Seed: 3})
	r := m.room()
	press(m, "[enter]", "Goblin camp", "[backspace]", "p")
	if got := screen(m); !strings.Contains(got, "Note for room") || !strings.Contains(got, "Goblin camp█") {
		t.Fatalf("no note prompt:\n%s", got)
	}
	m.Update(tea.PasteMsg{Content: ", 4 goblins"})
	press(m, "[enter]")
	if n := reload(t, path).Rooms[r-1].Note; n != "Goblin camp, 4 goblins" {
		t.Fatalf("note %q", n)
	}
	// Esc leaves it; ctrl+u clears what's typed.
	press(m, "[enter]", "[ctrl+u]", "gone", "[esc]")
	if n := m.d().Rooms[r-1].Note; n != "Goblin camp, 4 goblins" {
		t.Fatalf("esc changed the note to %q", n)
	}
	// A long note scrolls in the prompt.
	press(m, "[enter]", strings.Repeat("x", 200))
	if l := strings.Split(screen(m), "\n"); !strings.HasPrefix(l[len(l)-2], "…") {
		t.Errorf("long note not scrolled: %q", l[len(l)-2])
	}
	press(m, "[esc]")
	m.cx, m.cy = 0, 0
	press(m, "[enter]")
	if !m.bad || !strings.Contains(m.status, "No room here") {
		t.Errorf("status %q", m.status)
	}
}

func TestPainting(t *testing.T) {
	m, path := open(t, dungeon.Options{Seed: 3})
	d := m.d()
	x, y := rockAt(t, d, 6, 1)
	m.cx, m.cy = x, y
	press(m, "3", "[space]")
	if d := reload(t, path); d.At(x, y) != dungeon.Corridor {
		t.Fatalf("not painted")
	}
	// A stroke shows as it's drawn and is one undo step.
	press(m, "[right]", "b", "[right]", "[right]", "[left]", "[right]", "[right]")
	if got := screen(m); !strings.Contains(got, "Painting: 4 squares") {
		t.Fatalf("no stroke count:\n%s", got)
	}
	press(m, "b")
	for i := range 5 {
		if m.d().At(x+i, y) != dungeon.Corridor {
			t.Fatalf("square %d not painted", i)
		}
	}
	press(m, "u")
	if m.d().At(x+1, y) != dungeon.Rock || m.d().At(x, y) != dungeon.Corridor {
		t.Fatal("undo didn't take back just the stroke")
	}
	press(m, "U")
	if m.d().At(x+4, y) != dungeon.Corridor {
		t.Fatal("redo")
	}
	// Esc cancels a stroke; enter finishes one.
	press(m, "b", "[down]", "[esc]")
	if m.stroke != nil || m.d().At(x+4, y+1) != dungeon.Rock {
		t.Fatal("esc didn't cancel")
	}
	// Floor can't go on rock outside a room, so none of this is made.
	press(m, "1", "b", "[right]", "[enter]") // 1 is floor (G33)
	if !m.bad || !strings.Contains(m.status, "Painted nothing") {
		t.Fatalf("status %q", m.status)
	}
	// Some squares refused, some made: a door can't go on rock, but can go
	// in a room's wall.
	r := m.d().Rooms[0]
	m.cx, m.cy = r.X+1, r.Y+r.H+1
	press(m, "4", "b", "[up]", "[enter]")
	if !strings.Contains(m.status, "Painted 1 squares of door; skipped 1") {
		t.Fatalf("status %q", m.status)
	}
	m.cx, m.cy = x+5, y+3
	press(m, "1", "[space]")
	if !m.bad {
		t.Fatalf("painting floor on rock: %q", m.status)
	}
}

func TestRooms(t *testing.T) {
	Seed = func() uint64 { return 42 }
	t.Cleanup(func() { Seed = func() uint64 { return 0 } })
	m, path := open(t, dungeon.Options{Seed: 3, Width: 100, Height: 40, Rooms: 6})
	x, y := rockAt(t, m.d(), 4, 3)
	press(m, "a")
	if !m.bad {
		t.Fatal("a without a mark")
	}
	m.cx, m.cy = x+3, y+2
	press(m, "m")
	m.cx, m.cy = x, y
	if got := screen(m); !strings.Contains(got, "4×3") {
		t.Fatalf("no mark size:\n%s", got)
	}
	press(m, "a")
	if n := len(reload(t, path).Rooms); n != 7 {
		t.Fatalf("%d rooms after adding", n)
	}
	r := m.room()
	if r == 0 || m.status != "Added a 4×3 room" {
		t.Fatalf("room %d, status %q", r, m.status)
	}
	// Delete asks first.
	press(m, "x", "n")
	if len(m.d().Rooms) != 7 {
		t.Fatal("n deleted it")
	}
	press(m, "x")
	if got := screen(m); !strings.Contains(got, "Delete room") {
		t.Fatalf("no question:\n%s", got)
	}
	press(m, "y")
	if len(m.d().Rooms) != 6 {
		t.Fatal("y didn't delete it")
	}
	// The entrance can't go; the reason shows.
	e := m.d().Rooms[m.d().Entrance]
	m.cx, m.cy = e.Center()
	press(m, "x", "y")
	if !m.bad || len(m.d().Rooms) != 6 {
		t.Fatalf("deleted the entrance? %q", m.status)
	}
	// Re-roll the corridors of a room, then an area.
	press(m, "[tab]", "r")
	if m.bad || !strings.Contains(m.status, "corridors") {
		t.Fatalf("re-roll: %q", m.status)
	}
	if last := m.d().Edits[len(m.d().Edits)-1]; last.Op != "reroll-room" || last.Seed != 42 {
		t.Fatalf("edit %+v", last)
	}
	m.cx, m.cy = 0, 0
	press(m, "r", "R")
	if !m.bad {
		t.Fatal("r on rock, R with no mark")
	}
	press(m, "m")
	m.cx, m.cy = 99, 39
	press(m, "[esc]")
	if m.mark != nil {
		t.Fatal("esc kept the mark")
	}
	press(m, "m", "m", "m") // m clears too
	m.cx, m.cy = 0, 0
	press(m, "R")
	if !m.bad || !strings.Contains(m.status, "entrance") {
		t.Fatalf("area with the entrance: %q", m.status)
	}
	// An area round one room that isn't the entrance.
	for i, o := range m.d().Rooms {
		if i != m.d().Entrance {
			m.cx, m.cy = o.X-1, o.Y-1
			press(m, "m")
			m.cx, m.cy = o.X+o.W, o.Y+o.H
			break
		}
	}
	press(m, "R")
	if m.bad || len(m.d().Rooms) != 6 {
		t.Fatalf("area re-roll: %q, %d rooms", m.status, len(m.d().Rooms))
	}
	if n := len(reload(t, path).Edits); n != 4 {
		t.Fatalf("%d edits saved", n)
	}
}

func TestWays(t *testing.T) {
	m, path := open(t, dungeon.Options{Seed: 3})
	d := m.d()
	r := d.Rooms[0]
	m.cx, m.cy = r.X, r.Y
	press(m, "w")
	if got := screen(m); !strings.Contains(got, "1 stairs down") {
		t.Fatalf("no kinds:\n%s", got)
	}
	press(m, "4")
	if n := len(reload(t, path).Ways); n != 2 {
		t.Fatalf("%d ways", n)
	}
	if got := screen(m); !strings.Contains(got, "Way B here: shaft") {
		t.Fatalf("no way line:\n%s", got)
	}
	press(m, "w", "z")
	if len(m.d().Ways) != 2 {
		t.Fatal("z added a way")
	}
	// Move it with g; esc puts it back.
	press(m, "g", "[right]", "[esc]")
	if w, _ := m.d().WayAt(r.X, r.Y); w.Label != "B" {
		t.Fatal("esc moved it")
	}
	m.cx, m.cy = r.X, r.Y
	press(m, "g", "[right]")
	if !strings.Contains(screen(m), "Moving way B") {
		t.Fatal("not moving")
	}
	press(m, "g")
	if w, ok := m.d().WayAt(r.X+1, r.Y); !ok || w.Label != "B" {
		t.Fatalf("not moved: %q", m.status)
	}
	press(m, "g", "[right]", "[enter]")
	if _, ok := m.d().WayAt(r.X+2, r.Y); !ok {
		t.Fatalf("enter didn't drop it: %q", m.status)
	}
	press(m, "x", "y")
	if len(m.d().Ways) != 1 {
		t.Fatal("not deleted")
	}
	m.cx, m.cy = 0, 0
	press(m, "g")
	if !m.bad {
		t.Fatal("g on rock")
	}
	press(m, "x")
	if !m.bad {
		t.Fatal("x on rock")
	}
	// Edge ways show in the panel, can't be moved with g, and non-main ones
	// can be deleted with x.
	em, _ := open(t, dungeon.Options{Seed: 3, Ways: "edge"})
	ew := em.d().Ways[1]
	em.cx, em.cy = ew.Squares[0][0], ew.Squares[0][1]
	if got := screen(em); !strings.Contains(got, "Way B here: edge") {
		t.Fatalf("edge way not shown:\n%s", got)
	}
	press(em, "g")
	if !em.bad || em.grab != "" || !strings.Contains(em.status, "can't be moved") {
		t.Fatalf("g on edge way: bad=%v grab=%q status=%q", em.bad, em.grab, em.status)
	}
	press(em, "x", "y")
	if len(em.d().Ways) != 1 {
		t.Fatalf("edge way not deleted: %+v", em.d().Ways)
	}
	// Undo clears an in-progress stroke or grabbed way.
	press(em, "b", "[down]", "u")
	if em.stroke != nil {
		t.Fatal("undo kept stroke")
	}
}

func TestUndoRedoAndExport(t *testing.T) {
	m, path := open(t, dungeon.Options{Seed: 3})
	press(m, "u")
	if !m.bad {
		t.Fatal("undo with nothing")
	}
	press(m, "U")
	if !m.bad {
		t.Fatal("redo with nothing")
	}
	press(m, "[enter]", "a", "[enter]", "[ctrl+z]")
	if m.d().Rooms[m.room()-1].Note != "" {
		t.Fatal("ctrl+z")
	}
	press(m, "[ctrl+r]")
	if m.d().Rooms[m.room()-1].Note != "a" {
		t.Fatal("ctrl+r")
	}
	press(m, "e", "t", "e", "s", "e", "x")
	base := strings.TrimSuffix(path, ".json")
	txt, err := os.ReadFile(base + ".txt")
	if err != nil || !strings.Contains(string(txt), ": a\n") {
		t.Fatalf("text export: %v\n%s", err, txt)
	}
	if svg, err := os.ReadFile(base + ".svg"); err != nil || !strings.HasPrefix(string(svg), "<svg") {
		t.Fatalf("svg export: %v", err)
	}
	if m.status != "Nothing exported" {
		t.Fatalf("status %q", m.status)
	}
	// Exporting again asks before replacing; n keeps the file.
	os.WriteFile(base+".svg", []byte("mine"), 0o644)
	press(m, "e", "s")
	if !strings.Contains(screen(m), "map.svg exists; replace it? y or n") {
		t.Fatalf("no replace question:\n%s", screen(m))
	}
	press(m, "n")
	if b, _ := os.ReadFile(base + ".svg"); string(b) != "mine" {
		t.Fatal("n replaced the file")
	}
	press(m, "e", "s", "y")
	if b, _ := os.ReadFile(base + ".svg"); !strings.HasPrefix(string(b), "<svg") || !strings.Contains(m.status, "Exported") {
		t.Fatalf("y didn't replace it: %q", m.status)
	}
	m.s.Path = filepath.Join(t.TempDir(), "gone", "map.json")
	press(m, "e", "t")
	if !m.bad || !strings.Contains(m.status, "Not exported") {
		t.Fatalf("status %q", m.status)
	}
	// A failed save stays on screen until a save works.
	press(m, "[enter]", "b", "[enter]")
	if m.saveErr == nil || !strings.Contains(screen(m), "Not saved") {
		t.Fatal("no save error")
	}
	m.s.Path = path
	press(m, "u")
	if m.saveErr != nil {
		t.Fatal("save error stayed")
	}
}

func TestHelpSizeAndQuit(t *testing.T) {
	m, _ := open(t, dungeon.Options{Seed: 3})
	press(m, "?")
	if got := screen(m); !strings.Contains(got, "dungen edit · keys") {
		t.Fatalf("no help:\n%s", got)
	}
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 15})
	if got := screen(m); len(strings.Split(got, "\n")) > 15 {
		t.Fatal("help taller than the terminal")
	}
	press(m, "x") // any key closes it
	if m.mode != normal {
		t.Fatal("help stayed")
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if got := screen(m); !strings.Contains(got, "needs a terminal of at least") {
		t.Fatalf("too small:\n%s", got)
	}
	if v := m.View(); !v.AltScreen || v.WindowTitle != "dungen edit · map.json" {
		t.Fatal("view settings")
	}
	if m.Init() != nil {
		t.Fatal("init")
	}
	for _, k := range []string{"q", "[ctrl+c]"} {
		if cmd := press(m, k); cmd == nil {
			t.Fatalf("%s didn't quit", k)
		}
	}
	// ctrl+c quits from a prompt too, q doesn't.
	press(m, "[enter]")
	if cmd := press(m, "q"); cmd != nil {
		t.Fatal("q quit from the note prompt")
	}
	if cmd := press(m, "[ctrl+c]"); cmd == nil {
		t.Fatal("ctrl+c")
	}
}

func TestStyles(t *testing.T) {
	seen := map[int]bool{}
	var d *dungeon.Dungeon
	for _, o := range []dungeon.Options{
		{Seed: 5, Shape: "circle"},
		{Seed: 5, Rooms: 20, Width: 100, Height: 44, Connect: dungeon.Float(0.5), Shortcuts: 2, Service: 1},
	} {
		m, _ := open(t, o)
		d = m.d()
		for y := range d.H {
			for x := range d.W {
				ch := byte(' ')
				if c := d.At(x, y); c != dungeon.Rock {
					ch = '.'
				}
				seen[squareStyle(d, x, y, ch)] = true
			}
		}
	}
	for _, st := range []int{sPlain, sWall, sDoor, sSecret, sService, sOutside} {
		if !seen[st] {
			t.Errorf("style %d never used", st)
		}
	}
	if squareStyle(d, 0, 0, '7') != sNumber {
		t.Error("number")
	}
	if cellName(dungeon.Cell(99)) != "rock" {
		t.Error("unknown cell")
	}
	if w := wrap("", 5); len(w) != 1 {
		t.Error("wrap empty")
	}
	if w := wrap("abcdefghij kl", 4); strings.Join(w, "|") != "abcd|efgh|ij|kl" {
		t.Errorf("wrap long word: %q", w)
	}
	if w := wrap("aaa🔥b", 4); strings.Join(w, "|") != "aaa|🔥b" {
		t.Errorf("wrap wide rune: %q", w)
	}
	// Export and confirm status lines fit a 60-column terminal.
	m60, _ := open(t, dungeon.Options{Seed: 3})
	m60.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	press(m60, "e")
	for _, l := range strings.Split(screen(m60), "\n") {
		if w := ansi.StringWidth(l); w > 60 {
			t.Errorf("export line %d wide (>60): %q", w, l)
		}
	}
	press(m60, "[esc]", "x")
	for _, l := range strings.Split(screen(m60), "\n") {
		if w := ansi.StringWidth(l); w > 60 {
			t.Errorf("confirm line %d wide (>60): %q", w, l)
		}
	}
	if capital("") != "" {
		t.Error("capital")
	}
	if doorText(dungeon.Exit{Side: "N", Outside: true}) != "N → outside" || doorText(dungeon.Exit{Side: "S", Kind: "secret"}) != "S → dead end (secret)" {
		t.Error("door text")
	}
}

// w 7 places a teleport pair: the first pad here, enter at the second; w 8
// makes an edge exit; esc cancels a half-placed pair (G34).
func TestAddTeleportPairAndEdge(t *testing.T) {
	m, _ := open(t, dungeon.Options{Seed: 3, Rooms: 6, Ways: "edge:2"})
	d := m.d()
	free := func(room int) (int, int) {
		r := d.Rooms[room]
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if _, ok := d.WayAt(x, y); !ok {
					return x, y
				}
			}
		}
		return -1, -1
	}
	n := len(d.Ways)
	m.cx, m.cy = free(0)
	press(m, "w", "7")
	if m.padA == nil || !strings.Contains(m.status, "First pad here") {
		t.Fatalf("status %q", m.status)
	}
	press(m, "[esc]")
	if m.padA != nil || !strings.Contains(m.status, "cancelled") {
		t.Fatalf("esc: %q", m.status)
	}
	press(m, "w", "7")
	m.cx, m.cy = free(2)
	press(m, "[enter]")
	if len(m.d().Ways) != n+2 || !strings.Contains(m.status, "Added a teleport pair") {
		t.Fatalf("pair: %d ways, %q", len(m.d().Ways), m.status)
	}
	// An edge exit on an edge way's square once that way is deleted.
	var edge dungeon.Way
	for _, w := range m.d().Ways[1:] {
		if w.Kind == "edge" {
			edge = w
		}
	}
	m.s.Apply(dungeon.Edit{Op: "delete-way", Label: edge.Label})
	m.cx, m.cy = edge.Squares[0][0], edge.Squares[0][1]
	press(m, "w", "8")
	if !strings.Contains(m.status, "Added edge exit") {
		t.Errorf("edge: %q", m.status)
	}
}

// A stroke is painted, not dropped, when tab jumps away or q quits; space
// during a stroke says what's going on; m again moves the mark.
func TestStrokeIsKeptAndMarkMoves(t *testing.T) {
	m, path := open(t, dungeon.Options{Seed: 3})
	r := m.d().Rooms[0]
	m.cx, m.cy = r.X, r.Y
	press(m, "2", "b", "[right]")
	press(m, "[space]")
	if !strings.Contains(m.status, "Painting a stroke") {
		t.Errorf("space mid-stroke: %q", m.status)
	}
	press(m, "[tab]")
	if m.stroke != nil || !strings.Contains(m.status, "Painted 2 squares of rock") {
		t.Fatalf("tab mid-stroke: %q", m.status)
	}
	m.cx, m.cy = r.X, r.Y+1
	press(m, "b", "[right]")
	if _, cmd := m.Update(key("q")); cmd == nil {
		t.Fatal("q should still quit")
	}
	back, _ := edit.Open(path)
	if back.Map.At(r.X+1, r.Y+1) != dungeon.Rock {
		t.Error("q mid-stroke dropped the stroke")
	}

	m.cx, m.cy = 5, 5
	press(m, "m")
	m.cx, m.cy = 7, 8
	press(m, "m")
	if m.mark == nil || *m.mark != [2]int{7, 8} || !strings.Contains(m.status, "Moved the mark") {
		t.Errorf("second m: mark %v status %q", m.mark, m.status)
	}
}

// On a short terminal the help scrolls instead of losing its last lines.
func TestHelpScrolls(t *testing.T) {
	m, _ := open(t, dungeon.Options{Seed: 3})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	press(m, "?")
	if !strings.Contains(screen(m), "lines 1–22 of") || strings.Contains(screen(m), "quit; every change") {
		t.Fatalf("first page:\n%s", screen(m))
	}
	press(m, "G")
	if !strings.Contains(screen(m), "quit; every change is already saved") {
		t.Fatalf("end:\n%s", screen(m))
	}
	press(m, "[up]")
	if m.mode != help {
		t.Fatal("up should scroll, not close")
	}
	press(m, "x")
	if m.mode == help {
		t.Fatal("another key should close")
	}
}
