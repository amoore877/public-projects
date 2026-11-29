// Command dungen prints a seeded dungeon map as text or SVG, with a key of
// numbered rooms for the DM to fill in.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/render"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// randomSeed is swapped in tests.
var randomSeed = rand.Uint64

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dungen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o dungeon.Options
	seed := fs.String("seed", "", "seed; the same seed and options give the same map (default random)")
	fs.IntVar(&o.Width, "width", 60, "map width in squares")
	fs.IntVar(&o.Height, "height", 30, "map height in squares")
	fs.IntVar(&o.Rooms, "rooms", 8, "number of rooms")
	fs.IntVar(&o.Loops, "loops", 0, "extra corridors that make loops (default rooms/4, -1 for none)")
	fs.IntVar(&o.MinRoom, "min", 3, "smallest room side in squares")
	fs.IntVar(&o.MaxRoom, "max", 10, "largest room side in squares")
	format := fs.String("format", "text", "text or svg")
	scale := fs.Int("scale", 5, "feet per square in the key (0 for squares)")
	outPath := fs.String("o", "", "write to this file instead of standard output")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: dungen [flags]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "dungen: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *seed == "" {
		o.Seed = randomSeed()
	} else if _, err := fmt.Sscan(*seed, &o.Seed); err != nil {
		fmt.Fprintf(stderr, "dungen: seed %q: must be a whole number\n", *seed)
		return 2
	}
	if *scale < 0 {
		fmt.Fprintln(stderr, "dungen: scale can't be negative")
		return 2
	}
	var draw func(*dungeon.Dungeon, int) string
	switch *format {
	case "text":
		draw = render.Text
	case "svg":
		draw = render.SVG
	default:
		fmt.Fprintf(stderr, "dungen: format %q: use text or svg\n", *format)
		return 2
	}
	d, err := dungeon.Generate(o)
	if err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	out := draw(d, *scale)
	if *outPath == "" {
		fmt.Fprint(stdout, out)
		return 0
	}
	if err := os.WriteFile(*outPath, []byte(out), 0o644); err != nil {
		fmt.Fprintln(stderr, "dungen:", err)
		return 1
	}
	fmt.Fprintf(stderr, "%s → %s\n", render.Header(d), *outPath)
	return 0
}
