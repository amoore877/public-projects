// Command dungen prints a seeded dungeon map as text, SVG or JSON, with a key
// of numbered rooms for the DM to fill in. "dungen render FILE" draws a map
// saved as JSON; "dungen serve FILE" and "dungen edit FILE" edit one in the
// browser or the terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
	"github.com/amoore877/public-projects/dungen/internal/render"
	"github.com/amoore877/public-projects/dungen/internal/tui"
	"github.com/amoore877/public-projects/dungen/internal/web"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// randomSeed is swapped in tests.
var randomSeed = rand.Uint64

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "help" {
		args = []string{"-h"} // "dungen help" is the usage, as -h
	}
	if len(args) > 0 && args[0] == "render" {
		return runRender(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "serve" {
		return runServe(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "edit" {
		return runEdit(args[1:], stderr)
	}
	return runGenerate(args, stdout, stderr)
}

// output holds the flags shared by generating and rendering.
type output struct {
	format  *string
	depth   *bool
	outPath *string
	force   *bool
}

func outputFlags(fs *flag.FlagSet) output {
	return output{
		format:  fs.String("format", "", "text, svg or json (default from -o's extension, else text)"),
		depth:   fs.Bool("depth", false, "show each room's depth from the entrance in the key"),
		outPath: fs.String("o", "", "write to this file instead of standard output"),
		force:   fs.Bool("force", false, "let -o replace a map that has notes or edits"),
	}
}

// parse reads flags given before or after the positional arguments (G32),
// which it returns: Go's flag package alone stops at the first file name,
// so "dungen render m.json --format svg" used to fail.
func parse(fs *flag.FlagSet, args []string, usage string, stderr io.Writer) (pos []string, ok bool, code int) {
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: "+usage)
		fs.PrintDefaults()
	}
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, false, 0
			}
			return nil, false, 2
		}
		if fs.NArg() == 0 {
			return pos, true, 0
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func runGenerate(args []string, stdout, stderr io.Writer) int {
	args, err := expandStyle(args)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 2
	}
	fs := flag.NewFlagSet("dungen", flag.ContinueOnError)
	g := generateFlags(fs)
	out := outputFlags(fs)
	pos, ok, code := parse(fs, args, "dungen [flags]\n       dungen render [flags] FILE.json\n       dungen serve [--port N] FILE.json\n       dungen edit FILE.json", stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "dungen: unexpected argument %q\n", pos[0])
		return 2
	}
	o, scale, code := g.options(fs, stderr)
	if code >= 0 {
		return code
	}
	if !resolveFormat(out, stderr) {
		return 2
	}
	d, err := dungeon.Generate(o)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	code = write(d, render.Style{Scale: scale, Depth: *out.depth}, out, stdout, stderr)
	if code == 0 && *out.outPath == "" && *out.format != "json" && isTerminal(stderr) {
		// A roll worth keeping needs no retyping (G37).
		fmt.Fprintf(stderr, "\x1b[2mkeep it: %s -o map.json   (or edit it: dungen edit map.json and the same flags)\x1b[0m\n", d.Command(scale))
	}
	return code
}

// isTerminal reports whether w is a terminal; it's swapped in tests.
var isTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// genFlags are the flags that make a map, shared by generating and by
// edit and serve creating a file that doesn't exist yet (G36).
type genFlags struct {
	o                                       dungeon.Options
	seed                                    *string
	winding, merge, connect, oneWay, strict *float64
	scale                                   *int
	names                                   map[string]bool // every flag defined here
}

func generateFlags(fs *flag.FlagSet) *genFlags {
	g := &genFlags{}
	before := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) { before[f.Name] = true })
	fs.String("style", "", "a preset: "+styleNames()+"; flags given with it win")
	g.seed = fs.String("seed", "", "seed; the same seed and options give the same map (default random)")
	fs.IntVar(&g.o.Width, "width", 60, "map width in squares")
	fs.IntVar(&g.o.Height, "height", 30, "map height in squares")
	fs.IntVar(&g.o.Rooms, "rooms", 8, "number of rooms")
	fs.IntVar(&g.o.Loops, "loops", 0, "extra corridors that make loops (default rooms/4, -1 for none)")
	fs.IntVar(&g.o.MinRoom, "min", 0, "smallest room side in squares (default 3, or from --size)")
	fs.IntVar(&g.o.MaxRoom, "max", 0, "largest room side in squares (default 10, or from --size)")
	fs.StringVar(&g.o.Size, "size", "", "small, medium or large: sets --min, --max and --fill unless given")
	fs.Float64Var(&g.o.Fill, "fill", 0, "0..1: how much of its area each room takes (default 0: random)")
	fs.StringVar(&g.o.Aspect, "aspect", "any", "room shape: any, square, wide, tall, or a width÷height ratio like 1.5")
	fs.Float64Var(&g.o.Hub, "hub", 0, "-1..1: big rooms in the middle (> 0) or at the edges (< 0)")
	fs.StringVar(&g.o.HubFrom, "hub-from", "center", "where --hub measures from: center, or back (the top, away from the entrance)")
	g.winding = fs.Float64("winding", 0.2, "0..1: 0 straight shots, 1 meandering switchbacks")
	g.merge = fs.Float64("merge", 0.8, "0..1: how much corridors share routes; lower gives each link its own passage")
	fs.IntVar(&g.o.DeadEnds, "deadends", 0, "short spurs that lead nowhere")
	g.connect = fs.Float64("connect", -1, "0..1: share of neighbouring rooms joined beyond a tree, instead of --loops; -1 leaves it unset")
	fs.IntVar(&g.o.Shortcuts, "shortcuts", 0, "secret passages from the deepest rooms back to a room 2–3 in from the entrance")
	fs.Float64Var(&g.o.Service, "service", 0, "0..1: share of rooms close on the map but far apart by corridor that get a servants' passage")
	fs.StringVar(&g.o.Entrance, "entrance", "edge", "edge (the room nearest the bottom edge), room:N, an in-room kind like shaft, or room:N:KIND")
	fs.StringVar(&g.o.Ways, "ways", "", "more ways in and out, like edge:2,stairs-down,ladder,shaft,trapdoor,teleport,teleport-out")
	fs.StringVar(&g.o.Layout, "layout", "rooms", "rooms (joined by corridors) or saffron-city (joined only by teleport pads)")
	g.oneWay = fs.Float64("one-way", 0.1, "saffron-city: 0..1, share of pad links that go one way only")
	fs.IntVar(&g.o.TrapPads, "trap-pads", 0, "saffron-city: one-way pads from the deepest rooms back to the entrance")
	fs.StringVar(&g.o.Shape, "shape", "rect", "outline the rooms keep inside: rect, circle, triangle, diamond, hexagon, octagon, cross, or poly:N")
	g.strict = fs.Float64("strict", 1, "0..1: how strictly rooms and corridors keep inside --shape, and how exact --symmetry is")
	fs.StringVar(&g.o.Symmetry, "symmetry", "none", "none, mirror-x (left-right), mirror-y (top-bottom), quad, rot2 or rot4 (needs a square map)")
	g.scale = fs.Int("scale", 5, "feet per square in the key (0 for squares)")
	g.names = map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if !before[f.Name] {
			g.names[f.Name] = true
		}
	})
	return g
}

// given lists the generate flags set on the command line.
func (g *genFlags) given(fs *flag.FlagSet) []string {
	var out []string
	fs.Visit(func(f *flag.Flag) {
		if g.names[f.Name] {
			out = append(out, "--"+f.Name)
		}
	})
	return out
}

// options turns the parsed flags into Options and a key scale; code is -1
// when they're fine, else the exit code (the problem already printed).
func (g *genFlags) options(fs *flag.FlagSet, stderr io.Writer) (o dungeon.Options, scale, code int) {
	if *g.seed == "" {
		g.o.Seed = randomSeed()
	} else if s, err := strconv.ParseUint(*g.seed, 10, 64); err != nil {
		fmt.Fprintf(stderr, "dungen: seed %q: must be a whole number\n", *g.seed)
		return dungeon.Options{}, 0, 2
	} else {
		g.o.Seed = s
	}
	// Options that weren't given are left for their layout's defaults, so
	// saffron-city can refuse corridor options only when they're asked for.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["winding"] {
		g.o.Winding = g.winding
	}
	if given["merge"] {
		g.o.Merge = g.merge
	}
	if given["strict"] {
		g.o.Strict = g.strict
	}
	if given["one-way"] {
		g.o.OneWay = g.oneWay
	}
	if given["connect"] {
		g.o.Connect = g.connect
	}
	if *g.scale < 0 {
		fmt.Fprintln(stderr, "dungen: scale can't be negative")
		return dungeon.Options{}, 0, 2
	}
	if given["rooms"] && g.o.Rooms < 1 {
		// 0 would quietly mean the default of 8.
		fmt.Fprintf(stderr, "dungen: rooms %d: must be 1 to %d\n", g.o.Rooms, dungeon.MaxRooms)
		return dungeon.Options{}, 0, 2
	}
	// A bad value is a usage error (2); a map that won't fit is a failure (1).
	if err := g.o.Check(); err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return dungeon.Options{}, 0, 2
	}
	return g.o, *g.scale, -1
}

func runRender(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dungen render", flag.ContinueOnError)
	scale := fs.Int("scale", -1, "feet per square in the key (default the file's)")
	out := outputFlags(fs)
	pos, ok, code := parse(fs, args, "dungen render [flags] FILE.json", stderr)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "dungen render: give one map file")
		return 2
	}
	file := pos[0]
	if !resolveFormat(out, stderr) {
		return 2
	}
	scaleSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "scale" {
			scaleSet = true
		}
	})
	if scaleSet && *scale < 0 {
		fmt.Fprintln(stderr, "dungen: scale can't be negative")
		return 2
	}
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	d, fileScale, err := dungeon.Load(data)
	if err != nil {
		fmt.Fprintf(stderr, "dungen: %s: %v\n", file, err)
		return 1
	}
	if !scaleSet {
		*scale = fileScale
	}
	return write(d, render.Style{Scale: *scale, Depth: *out.depth}, out, stdout, stderr)
}

// extFormats are the -o extensions that say which format to write (G31).
var extFormats = map[string]string{".svg": "svg", ".json": "json", ".txt": "text"}

// resolveFormat checks --format, and without it takes the format from -o's
// extension (text otherwise). A --format that contradicts a known extension
// is refused, so a.svg never holds text (G31).
func resolveFormat(out output, stderr io.Writer) bool {
	f := *out.format
	byExt, known := extFormats[strings.ToLower(filepath.Ext(*out.outPath))]
	switch f {
	case "":
		*out.format = "text"
		if known {
			*out.format = byExt
		}
		return true
	case "text", "svg", "json":
		if known && byExt != f {
			fmt.Fprintf(stderr, "dungen: %s ends in %s but --format is %s\n", *out.outPath, filepath.Ext(*out.outPath), f)
			return false
		}
		return true
	}
	fmt.Fprintf(stderr, "dungen: format %q: use text, svg or json\n", f)
	return false
}

func write(d *dungeon.Dungeon, st render.Style, out output, stdout, stderr io.Writer) int {
	var data []byte
	switch *out.format {
	case "text":
		data = []byte(render.Text(d, st))
	case "svg":
		data = []byte(render.SVG(d, st))
	default:
		var err error
		if data, err = dungeon.Marshal(d, st.Scale); err != nil {
			fmt.Fprintln(stderr, "dungen:", err)
			return 1
		}
	}
	if *out.outPath == "" {
		stdout.Write(data)
		return 0
	}
	if !*out.force {
		if why := editedMap(*out.outPath); why != "" {
			fmt.Fprintf(stderr, "dungen: %s has %s; --force replaces it\n", *out.outPath, why)
			return 1
		}
	}
	if err := os.WriteFile(*out.outPath, data, 0o644); err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	fmt.Fprintf(stderr, "%s → %s\n", render.Header(d), *out.outPath)
	return 0
}

// editedMap describes the notes and edits in the dungen map at path ("3
// notes and 5 edits"), or returns "" when there is no such file, it isn't a
// map, or the map has neither: re-running a remake line with -o must not
// silently drop work done in an editor (G30).
func editedMap(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	d, _, err := dungeon.Load(data)
	if err != nil {
		return ""
	}
	notes := 0
	for _, r := range d.Rooms {
		if r.Note != "" {
			notes++
		}
	}
	var parts []string
	if notes > 0 {
		parts = append(parts, plural(notes, "note"))
	}
	edits := 0
	for _, e := range d.Edits {
		if e.Op != "note" { // notes are counted above
			edits++
		}
	}
	if edits > 0 {
		parts = append(parts, plural(edits, "edit"))
	}
	return strings.Join(parts, " and ")
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// serveHTTP is swapped in tests.
var serveHTTP = func(ln net.Listener, h http.Handler) error { return http.Serve(ln, h) }

// runServe opens a saved map in the web editor, on 127.0.0.1 only (G21).
func runServe(args []string, stdout, stderr io.Writer) int {
	args, err := expandStyle(args)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 2
	}
	fs := flag.NewFlagSet("dungen serve", flag.ContinueOnError)
	port := fs.Int("port", 8077, "port on 127.0.0.1 to serve the editor on (0 for any free one)")
	g := generateFlags(fs)
	pos, ok, code := parse(fs, args, "dungen serve [--port N] FILE.json [generate flags, to make FILE if it doesn't exist]", stderr)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "dungen serve: give one map file (a new name makes it)")
		return 2
	}
	file := pos[0]
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(stderr, "dungen serve: port %d: must be 0 to 65535\n", *port)
		return 2
	}
	s, code := openOrCreate(fs, g, file, stderr)
	if s == nil {
		return code
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		hint := ""
		if errors.Is(err, syscall.EADDRINUSE) {
			hint = " (another program has it; --port 0 picks any free port)"
		}
		fmt.Fprintf(stderr, "dungen: %v%s\n", err, hint)
		return 1
	}
	defer ln.Close()
	fmt.Fprintf(stdout, "Editing %s at http://%s/ (Ctrl-C to stop; every change is saved)\n", file, ln.Addr())
	if err := serveHTTP(ln, web.New(s)); err != nil && !errors.Is(err, net.ErrClosed) {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	return 0
}

// openOrCreate opens the map at path for editing. If there's no file there
// it generates one from the generate flags (random seed by default) and saves
// it first; generate flags with an existing file are refused, so they never
// look as if they did something (G36). A nil session comes with an exit code.
func openOrCreate(fs *flag.FlagSet, g *genFlags, path string, stderr io.Writer) (*edit.Session, int) {
	if _, err := os.Stat(path); err == nil {
		if given := g.given(fs); len(given) > 0 {
			fmt.Fprintf(stderr, "dungen: %s exists; %s only make a new file\n", path, strings.Join(given, ", "))
			return nil, 2
		}
		s, err := edit.Open(path)
		if err != nil {
			fmt.Fprintf(stderr, "dungen: %s: %v\n", path, err)
			return nil, 1
		}
		return s, 0
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "dungen:", err)
		return nil, 1
	}
	o, scale, code := g.options(fs, stderr)
	if code >= 0 {
		return nil, code
	}
	d, err := dungeon.Generate(o)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return nil, 1
	}
	s := edit.New(d, scale, path)
	if err := s.Save(); err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return nil, 1
	}
	fmt.Fprintf(stderr, "Made %s: %s\n", path, d.Command(scale))
	return s, 0
}

// runTUI is swapped in tests.
var runTUI = func(m tea.Model) error {
	_, err := tea.NewProgram(m).Run()
	return err
}

// runEdit opens a saved map in the terminal editor (G18).
func runEdit(args []string, stderr io.Writer) int {
	args, err := expandStyle(args)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 2
	}
	fs := flag.NewFlagSet("dungen edit", flag.ContinueOnError)
	g := generateFlags(fs)
	pos, ok, code := parse(fs, args, "dungen edit FILE.json [generate flags, to make FILE if it doesn't exist]", stderr)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "dungen edit: give one map file (a new name makes it)")
		return 2
	}
	file := pos[0]
	s, code := openOrCreate(fs, g, file, stderr)
	if s == nil {
		return code
	}
	if err := runTUI(tui.New(s)); err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	return 0
}
