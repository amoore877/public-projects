package dungeon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// FileVersion is the version of the JSON format written by Marshal (G7).
const FileVersion = 1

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
		Legend: legend, Entrance: d.Rooms[d.Entrance].Num,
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
		case r.W < 1 || r.H < 1 || r.X < 1 || r.Y < 1 || r.X+r.W >= w || r.Y+r.H >= h:
			return nil, 0, bad("room %d's walls don't fit on the map", fr.Num)
		}
		for y := r.Y - 1; y <= r.Y+r.H; y++ {
			for x := r.X - 1; x <= r.X+r.W; x++ {
				c := d.Cells[y*w+x]
				if r.contains(x, y) && c != Floor {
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
	d.finish()
	return d, f.Scale, nil
}

func charCell(b byte) (Cell, bool) {
	for c, ch := range cellChar {
		if ch == b {
			return c, true
		}
	}
	return 0, false
}
