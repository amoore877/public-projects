package dungeon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// FileVersion is the version of the JSON format written by Marshal (G7).
const FileVersion = 4

// File is a dungeon saved as JSON. Map, Rooms' rectangles, notes and the
// entrance are what Load reads; doors and depth are written for other tools
// to read and worked out again on load, and Options and Command record how
// the map was made.
type File struct {
	Version  int        `json:"version"`
	Command  string     `json:"command"`
	Options  Options    `json:"options"`
	Scale    int        `json:"scale"`    // feet per square in the key; 0 for squares
	Legend   string     `json:"legend"`   // what the Map characters mean
	Map      []string   `json:"map"`      // one string per row
	Entrance int        `json:"entrance"` // the entrance's room number
	Rooms    []FileRoom `json:"rooms"`
	Ways     []Way      `json:"ways,omitempty"` // version 2 (G26); version 1 files have only the entrance
	Pads     []Link     `json:"pads,omitempty"` // version 3: saffron-city's teleport pad links (G29)
	// Edits are the hand edits since the map was generated, version 4
	// (G20). The map above already has them; with Options they make it again.
	Edits []Edit `json:"edits,omitempty"`
}

// FileRoom is one room in a File.
type FileRoom struct {
	Num   int    `json:"num"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Note  string `json:"note"`
	Depth int    `json:"depth"`
	Doors []Exit `json:"doors"`
}

const legend = "' ' rock, '.' floor, '#' corridor, '+' door, 'W' wall, ':' secret passage, 'S' secret door, ';' servants' passage, 's' servants' door"

var cellChar = map[Cell]byte{
	Rock: ' ', Floor: '.', Corridor: '#', Door: '+', Wall: 'W',
	Tunnel: ':', SecretDoor: 'S', Service: ';', ServiceDoor: 's',
}

// Marshal writes d as indented JSON.
func Marshal(d *Dungeon, scale int) ([]byte, error) {
	f := File{
		Version: FileVersion, Command: d.Command(scale), Options: d.Opts, Scale: scale,
		Legend: legend, Entrance: d.Rooms[d.Entrance].Num, Ways: d.Ways, Pads: d.Links, Edits: d.Edits,
	}
	for y := range d.H {
		row := make([]byte, d.W)
		for x := range d.W {
			row[x] = cellChar[d.At(x, y)]
		}
		f.Map = append(f.Map, string(row))
	}
	for _, r := range d.Rooms {
		doors := r.Doors
		if doors == nil {
			doors = []Exit{}
		}
		f.Rooms = append(f.Rooms, FileRoom{Num: r.Num, X: r.X, Y: r.Y, W: r.W, H: r.H, Note: r.Note, Depth: r.Depth, Doors: doors})
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// ErrBadFile means a JSON file isn't a dungeon this version can read.
var ErrBadFile = errors.New("not a dungen map")

// Load reads a dungeon written by Marshal and returns it with its key scale.
func Load(data []byte) (*Dungeon, int, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrBadFile, err)
	}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrBadFile, fmt.Sprintf(format, args...))
	}
	switch {
	case f.Version < 1:
		return nil, 0, bad("missing version")
	case f.Version > FileVersion:
		return nil, 0, bad("version %d is newer than this dungen reads (%d)", f.Version, FileVersion)
	case len(f.Map) == 0 || len(f.Map) > MaxHeight:
		return nil, 0, bad("map has %d rows", len(f.Map))
	case len(f.Rooms) == 0:
		return nil, 0, bad("no rooms")
	case f.Entrance < 1 || f.Entrance > len(f.Rooms):
		return nil, 0, bad("entrance %d isn't a room", f.Entrance)
	case f.Scale < 0:
		return nil, 0, bad("scale %d", f.Scale)
	}
	w, h := len(f.Map[0]), len(f.Map)
	if w == 0 || w > MaxWidth {
		return nil, 0, bad("map is %d wide", w)
	}
	f.Options.loadedDefaults()
	if f.Options.Shape != "" {
		if f.Options.Width != w || f.Options.Height != h || outOfRange(*f.Options.Strict, 0, 1) {
			return nil, 0, bad("shape %q doesn't fit the map", f.Options.Shape)
		}
		var err error
		if f.Options.mask, err = newShape(f.Options); err != nil {
			return nil, 0, bad("shape %q doesn't fit the map", f.Options.Shape)
		}
	}
	d := &Dungeon{W: w, H: h, Seed: f.Options.Seed, Opts: f.Options, Cells: make([]Cell, w*h), owner: make([]int, w*h), Entrance: f.Entrance - 1}
	for y, row := range f.Map {
		if len(row) != w {
			return nil, 0, bad("row %d is %d wide, not %d", y+1, len(row), w)
		}
		for x := range w {
			c, ok := charCell(row[x])
			if !ok {
				return nil, 0, bad("row %d has %q; the legend is %s", y+1, row[x], legend)
			}
			d.Cells[y*w+x] = c
		}
	}
	for i, fr := range f.Rooms {
		r := Rect{fr.X, fr.Y, fr.W, fr.H}
		switch {
		case fr.Num != i+1:
			return nil, 0, bad("room %d is listed as number %d", i+1, fr.Num)
		case r.W < 1 || r.H < 1 || r.X < 1 || r.Y < 1 || r.W >= w-r.X || r.H >= h-r.Y: // subtract: X+W can overflow
			return nil, 0, bad("room %d's walls don't fit on the map", fr.Num)
		}
		for y := r.Y - 1; y <= r.Y+r.H; y++ {
			for x := r.X - 1; x <= r.X+r.W; x++ {
				c := d.Cells[y*w+x]
				if r.contains(x, y) && c != Floor && c != Rock { // rock is a pillar
					return nil, 0, bad("room %d has %q on its floor at %d,%d", fr.Num, cellChar[c], x, y)
				}
				if r.contains(x, y) || c == Wall || IsDoor(c) {
					d.owner[y*w+x] = i
				}
			}
		}
		d.Rooms = append(d.Rooms, Room{Rect: r, Num: fr.Num, Note: strings.TrimSpace(fr.Note)})
		d.rects = append(d.rects, r)
	}
	if f.Version == 1 {
		d.Ways = []Way{d.v1Entrance(f.Entrance)}
	} else if err := d.checkWays(f.Ways, f.Entrance); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrBadFile, err)
	}
	if err := d.checkPads(f.Pads); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrBadFile, err)
	}
	for i, e := range f.Edits {
		if !slices.Contains(EditOps, e.Op) {
			return nil, 0, bad("edit %d is %q, not one of %s", i+1, e.Op, strings.Join(EditOps, ", "))
		}
	}
	d.Edits = f.Edits
	d.finish()
	return d, f.Scale, nil
}

// loadedDefaults fills options an older or hand-written file leaves out,
// as generation would have, so Command and the editors never meet a nil
// pointer or an empty flag: version 1 files have no winding or merge, and
// hand-made ones may skip strict, connect or one-way.
func (o *Options) loadedDefaults() {
	if o.Aspect == "" {
		o.Aspect = "any"
	}
	if o.HubFrom == "" {
		o.HubFrom = "center"
	}
	if o.Entrance == "" {
		o.Entrance = "edge"
	}
	if o.IsSaffron() {
		if o.Connect == nil {
			o.Connect = Float(0.25)
		}
		if o.OneWay == nil {
			o.OneWay = Float(0.1)
		}
	} else {
		if o.Winding == nil {
			o.Winding = Float(0.2)
		}
		if o.Merge == nil {
			o.Merge = Float(0.8)
		}
	}
	if (o.Shape != "" || o.Symmetry != "") && o.Strict == nil {
		o.Strict = Float(1)
	}
}

// v1Entrance makes a version 1 file's entrance into way A: an edge way where
// a corridor meets the edge of the map, or a marked room.
func (d *Dungeon) v1Entrance(room int) Way {
	for y := range d.H {
		for x := range d.W {
			if d.At(x, y) == Corridor && d.OnEdge(x, y) {
				side := map[bool]string{true: "N"}[y == 0]
				switch {
				case y == d.H-1:
					side = "S"
				case x == 0:
					side = "W"
				case x == d.W-1:
					side = "E"
				}
				return Way{Label: "A", Kind: "edge", Room: room, Squares: [][2]int{{x, y}}, Side: side, Main: true}
			}
		}
	}
	return Way{Label: "A", Kind: "", Room: room, Main: true}
}

// checkWays checks a version 2 file's ways and takes them.
func (d *Dungeon) checkWays(ways []Way, entrance int) error {
	if len(ways) == 0 || !ways[0].Main || ways[0].Room != entrance {
		return fmt.Errorf("the first way must be the main entrance, in room %d", entrance)
	}
	labels := map[string]Way{}
	for i, w := range ways {
		switch {
		case w.Label == "" || labels[w.Label].Label != "":
			return fmt.Errorf("way %d has a missing or repeated label %q", i+1, w.Label)
		case w.Kind != "" && !validKind(w.Kind):
			return fmt.Errorf("way %s has unknown kind %q", w.Label, w.Kind)
		case w.Room < 1 || w.Room > len(d.Rooms):
			return fmt.Errorf("way %s is in room %d, which doesn't exist", w.Label, w.Room)
		case i > 0 && w.Main:
			return fmt.Errorf("way %s is a second main entrance", w.Label)
		}
		wantSquares := 1
		switch {
		case w.Kind == "":
			wantSquares = 0
		case strings.HasPrefix(w.Kind, "stairs"):
			wantSquares = 2
		}
		if len(w.Squares) != wantSquares {
			return fmt.Errorf("way %s (%s) has %d squares, want %d", w.Label, w.Kind, len(w.Squares), wantSquares)
		}
		r := d.Rooms[w.Room-1]
		for _, q := range w.Squares {
			x, y := q[0], q[1]
			if w.Kind == "edge" {
				if d.At(x, y) != Corridor || !d.OnEdge(x, y) {
					return fmt.Errorf("way %s's square %d,%d isn't a corridor on the edge", w.Label, x, y)
				}
			} else if !r.contains(x, y) {
				return fmt.Errorf("way %s's square %d,%d isn't on room %d's floor", w.Label, x, y, w.Room)
			}
		}
		labels[w.Label] = w
	}
	for _, w := range ways {
		if w.Link != "" && (w.Link == w.Label || labels[w.Link].Kind != "teleport") {
			return fmt.Errorf("way %s links to %q, which isn't a teleport", w.Label, w.Link)
		}
	}
	d.Ways = ways
	return nil
}

func charCell(b byte) (Cell, bool) {
	for c, ch := range cellChar {
		if ch == b {
			return c, true
		}
	}
	return 0, false
}

// checkPads checks a file's pad links and takes them.
func (d *Dungeon) checkPads(pads []Link) error {
	if len(pads) > MaxLinks {
		return fmt.Errorf("%d pad links, at most %d", len(pads), MaxLinks)
	}
	seen := map[string]bool{}
	for _, l := range pads {
		switch {
		case l.Label == "" || seen[l.Label]:
			return fmt.Errorf("pad link has a missing or repeated label %q", l.Label)
		case l.From < 1 || l.From > len(d.Rooms) || l.To < 1 || l.To > len(d.Rooms) || l.From == l.To:
			return fmt.Errorf("pad link %s joins rooms %d and %d", l.Label, l.From, l.To)
		case !d.Rooms[l.From-1].contains(l.FromSquare[0], l.FromSquare[1]):
			return fmt.Errorf("pad %s's square %v isn't on room %d's floor", l.Label, l.FromSquare, l.From)
		case !d.Rooms[l.To-1].contains(l.ToSquare[0], l.ToSquare[1]):
			return fmt.Errorf("pad %s's square %v isn't on room %d's floor", l.Label, l.ToSquare, l.To)
		case l.Trap && (!l.OneWay || l.To-1 != d.Entrance):
			return fmt.Errorf("trap pad %s must go one way to the entrance", l.Label)
		}
		seen[l.Label] = true
	}
	d.Links = pads
	return nil
}
