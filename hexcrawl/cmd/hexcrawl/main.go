// Command hexcrawl generates hex-crawl regions and tracks a party's journey
// across them.
//
//	hexcrawl gen [flags]               generate a region: JSON, SVG and Markdown key
//	hexcrawl render FILE.json          redraw the SVG and key from a saved region
//	hexcrawl serve [--port N] [FILE]   view a region in the browser, with hover info
//	hexcrawl journey COMMAND ...       track a party's travel (see hexcrawl journey help)
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/amoore877/public-projects/hexcrawl/internal/journey"
	"github.com/amoore877/public-projects/hexcrawl/internal/region"
	"github.com/amoore877/public-projects/hexcrawl/internal/render"
	"github.com/amoore877/public-projects/hexcrawl/internal/web"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = `hexcrawl %s: hex-crawl regions and journeys for tabletop GMs

  hexcrawl gen [flags]                 generate a region (writes BASE.json, BASE.svg, BASE.md)
  hexcrawl render [flags] FILE.json    redraw the map and key from a saved region
  hexcrawl serve [--port N] [--journey FILE] [FILE]   view a region in the browser (no FILE: seed 1)
  hexcrawl journey COMMAND [flags]     track a party's travel; "hexcrawl journey help"
  hexcrawl version

"hexcrawl COMMAND -h" lists a command's flags.
`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, usage, region.Version)
		return 2
	}
	switch args[0] {
	case "gen", "generate":
		return runGen(args[1:], stdout, stderr)
	case "render":
		return runRender(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "journey", "j":
		return runJourney(args[1:], stdout, stderr)
	case "version", "--version":
		fmt.Fprintln(stdout, "hexcrawl", region.Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprintf(stdout, usage, region.Version)
		return 0
	}
	fmt.Fprintf(stderr, "hexcrawl: unknown command %q\n\n", args[0])
	fmt.Fprintf(stderr, usage, region.Version)
	return 2
}

// parse parses flags that may come before or after positional arguments.
func parse(fs *flag.FlagSet, args []string, synopsis string, stderr io.Writer) ([]string, bool, int) {
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: %s\n\n", synopsis)
		fs.PrintDefaults()
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, false, 0
			}
			return nil, false, 2
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	return pos, true, 0
}

type genFlags struct {
	seed                 *uint64
	size                 *string
	miles, sea, wetter   *float64
	coast, climate       *string
	rivers, settle, pois *int
	blank                *bool
}

func addGenFlags(fs *flag.FlagSet) *genFlags {
	return &genFlags{
		seed:    fs.Uint64("seed", 0, "random seed (0 picks one and prints it)"),
		size:    fs.String("size", "24x18", "columns x rows, up to 99x99"),
		miles:   fs.Float64("hex-miles", 6, "miles across one hex"),
		coast:   fs.String("coast", "random", "where the sea is: "+strings.Join(region.Coasts, ", ")),
		sea:     fs.Float64("sea", 0, "share of the map that's sea, 0 to 0.9 (0: by coast)"),
		climate: fs.String("climate", "temperate", "cold, temperate or warm"),
		wetter:  fs.Float64("wetter", 0, "shift moisture, -1 (arid) to 1 (soaking)"),
		rivers:  fs.Int("rivers", 0, "number of rivers (0: by size, -1: none)"),
		settle:  fs.Int("settlements", 0, "number of settlements (0: by size, -1: none)"),
		pois:    fs.Int("pois", 0, "number of points of interest (0: by size, -1: none)"),
		blank:   fs.Bool("blank-pois", false, "leave points of interest unlabelled for the GM"),
	}
}

func (g *genFlags) options() (region.Options, error) {
	var o region.Options
	c, r, ok := strings.Cut(strings.ToLower(*g.size), "x")
	cols, err1 := strconv.Atoi(c)
	rows, err2 := strconv.Atoi(r)
	if !ok || err1 != nil || err2 != nil || cols < 1 || rows < 1 {
		return o, fmt.Errorf("size %q: want COLSxROWS, like 24x18", *g.size)
	}
	if *g.miles <= 0 {
		return o, fmt.Errorf("hex-miles %v: must be more than 0", *g.miles)
	}
	if *g.coast == "" {
		return o, fmt.Errorf("coast %q: want one of %s", *g.coast, strings.Join(region.Coasts, ", "))
	}
	if *g.climate == "" {
		return o, fmt.Errorf("climate %q: want cold, temperate or warm", *g.climate)
	}
	seed := *g.seed
	if seed == 0 {
		seed = randomSeed()
	}
	o = region.Options{Seed: seed, Cols: cols, Rows: rows, HexMiles: *g.miles, Coast: *g.coast, Sea: *g.sea,
		Climate: *g.climate, Wetter: *g.wetter, Rivers: *g.rivers, Settlements: *g.settle, POIs: *g.pois, BlankPOIs: *g.blank}
	return o, o.Defaults().Validate()
}

func runGen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hexcrawl gen", flag.ContinueOnError)
	g := addGenFlags(fs)
	out := fs.String("out", "", "base name for the files (default region-SEED)")
	force := fs.Bool("force", false, "replace an existing region file")
	pos, ok, code := parse(fs, args, "hexcrawl gen [flags]", stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "hexcrawl gen: unexpected %q (use --out to name the files)\n", pos[0])
		return 2
	}
	o, err := g.options()
	if err != nil {
		fmt.Fprintln(stderr, "hexcrawl gen:", err)
		return 2
	}
	base := *out
	if base == "" {
		base = fmt.Sprintf("region-%d", o.Seed)
	}
	base = strings.TrimSuffix(base, ".json")
	if _, err := os.Stat(base + ".json"); err == nil && !*force {
		fmt.Fprintf(stderr, "hexcrawl gen: %s.json exists (--force replaces it, or --out picks another name)\n", base)
		return 2
	}
	r, err := region.Generate(o)
	if err != nil {
		fmt.Fprintln(stderr, "hexcrawl gen:", err)
		return 2
	}
	if err := r.Save(base + ".json"); err != nil {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	if err := writeOutputs(r, base+".svg", base+".md"); err != nil {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s: %d settlements, %d rivers, %d roads, %d points of interest\n",
		r.Name, len(r.Settlements), len(r.Rivers), len(r.Roads), len(r.POIs))
	fmt.Fprintf(stdout, "Wrote %s.json, %s.svg and %s.md\n", base, base, base)
	fmt.Fprintf(stdout, "Again: %s\n", r.Options.Command())
	return 0
}

func writeOutputs(r *region.Region, svgPath, mdPath string) error {
	if svgPath != "" {
		if err := os.WriteFile(svgPath, []byte(render.SVG(r, render.Style{})), 0o644); err != nil {
			return err
		}
	}
	if mdPath != "" {
		if err := os.WriteFile(mdPath, []byte(render.Key(r)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func runRender(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hexcrawl render", flag.ContinueOnError)
	svg := fs.String("svg", "", "SVG file to write (default FILE.svg; - for stdout)")
	md := fs.String("md", "", "Markdown key to write (default FILE.md; - for stdout)")
	only := fs.String("only", "", "write just svg or md")
	journeyFile := fs.String("journey", "", "journey state file, to draw the party and its trail on the SVG")
	pos, ok, code := parse(fs, args, "hexcrawl render [--svg FILE] [--md FILE] [--only svg|md] [--journey FILE] REGION.json", stderr)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "hexcrawl render: give one region file")
		return 2
	}
	if *only != "" && *only != "svg" && *only != "md" {
		fmt.Fprintf(stderr, "hexcrawl render: --only %q: want svg or md\n", *only)
		return 2
	}
	r, err := region.Load(pos[0])
	if err != nil {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	style := render.Style{}
	if *journeyFile != "" {
		party, trail, err := journeyOverlay(*journeyFile)
		if err != nil {
			fmt.Fprintln(stderr, "hexcrawl:", err)
			return 1
		}
		style.Party, style.Trail = party, trail
	}
	base := strings.TrimSuffix(pos[0], filepath.Ext(pos[0]))
	if *svg == "" {
		*svg = base + ".svg"
	}
	if *md == "" {
		*md = base + ".md"
	}
	switch *only {
	case "":
	case "svg":
		*md = ""
	case "md":
		*svg = ""
	}
	var wrote []string
	for _, out := range []struct {
		path string
		body func() string
	}{{*svg, func() string { return render.SVG(r, style) }}, {*md, func() string { return render.Key(r) }}} {
		switch out.path {
		case "":
		case "-":
			io.WriteString(stdout, out.body())
		default:
			if err := os.WriteFile(out.path, []byte(out.body()), 0o644); err != nil {
				fmt.Fprintln(stderr, "hexcrawl:", err)
				return 1
			}
			wrote = append(wrote, out.path)
		}
	}
	if len(wrote) > 0 {
		fmt.Fprintf(stdout, "Wrote %s\n", strings.Join(wrote, " and "))
	}
	return 0
}

// serveHTTP is swapped in tests.
var serveHTTP = func(ln net.Listener, h http.Handler) error { return http.Serve(ln, h) }

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hexcrawl serve", flag.ContinueOnError)
	port := fs.Int("port", 8078, "port on 127.0.0.1 (0 for any free one)")
	journeyFile := fs.String("journey", "", "journey state file, to show the party and its trail")
	g := addGenFlags(fs)
	pos, ok, code := parse(fs, args, "hexcrawl serve [--port N] [--journey FILE] [REGION.json | generate flags]", stderr)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		fmt.Fprintln(stderr, "hexcrawl serve: give at most one region file")
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(stderr, "hexcrawl serve: port %d: must be 0 to 65535\n", *port)
		return 2
	}
	setGen := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "port" && f.Name != "journey" {
			setGen = true
		}
	})
	var jState *journey.State
	if *journeyFile != "" {
		var err error
		jState, err = journey.Load(*journeyFile)
		if err != nil {
			fmt.Fprintln(stderr, "hexcrawl:", err)
			return 1
		}
	}
	var src web.Source
	if len(pos) == 1 {
		if setGen {
			fmt.Fprintln(stderr, "hexcrawl serve: generate flags can't be used with a region file")
			return 2
		}
		if jState != nil && !samePath(pos[0], jState.RegionPath()) {
			fmt.Fprintf(stderr, "hexcrawl serve: journey %s is for %s, not %s\n", *journeyFile, jState.RegionPath(), pos[0])
			return 2
		}
		src.Path = pos[0]
		if _, err := region.Load(pos[0]); err != nil {
			fmt.Fprintln(stderr, "hexcrawl:", err)
			return 1
		}
	} else if jState != nil {
		if setGen {
			fmt.Fprintln(stderr, "hexcrawl serve: generate flags can't be used with --journey")
			return 2
		}
		src.Path = jState.RegionPath()
	} else {
		if *g.seed == 0 {
			*g.seed = 1
		}
		o, err := g.options()
		if err != nil {
			fmt.Fprintln(stderr, "hexcrawl serve:", err)
			return 2
		}
		r, err := region.Generate(o)
		if err != nil {
			fmt.Fprintln(stderr, "hexcrawl serve:", err)
			return 2
		}
		src.Region = r
	}
	if *journeyFile != "" {
		path := *journeyFile
		src.Overlay = func() (string, []string, error) { return journeyOverlay(path) }
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		hint := ""
		if errors.Is(err, syscall.EADDRINUSE) {
			hint = " (another program has it; --port 0 picks any free port)"
		}
		fmt.Fprintf(stderr, "hexcrawl: %v%s\n", err, hint)
		return 1
	}
	defer ln.Close()
	what := src.Path
	if what == "" {
		what = "a generated region (" + src.Region.Options.Command() + ")"
	}
	fmt.Fprintf(stdout, "Showing %s at http://%s/ (Ctrl-C to stop)\n", what, ln.Addr())
	if err := serveHTTP(ln, web.New(src)); err != nil && !errors.Is(err, net.ErrClosed) {
		fmt.Fprintln(stderr, "hexcrawl:", err)
		return 1
	}
	return 0
}

func samePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if ra, err := filepath.EvalSymlinks(aa); err == nil {
		aa = ra
	}
	if rb, err := filepath.EvalSymlinks(bb); err == nil {
		bb = rb
	}
	return aa == bb
}
