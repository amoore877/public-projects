package main

import (
	"fmt"
	"slices"
	"strings"
)

// styles are the --style presets (G19): flags that go before the ones given,
// so any flag given alongside a style wins. The printed remake command lists
// the flags themselves, not the style, so a preset can change later without
// changing old maps.
var styles = map[string][]string{
	// Small square cells on straight halls, with few loops.
	"crypt": {"--size", "small", "--aspect", "square", "--winding", "0", "--merge", "0.9", "--loops", "1", "--rooms", "10", "--width", "60", "--height", "30"},
	// Many small rooms, winding halls, dense connections and dead ends.
	"warren": {"--size", "small", "--rooms", "20", "--width", "80", "--height", "40", "--winding", "0.8", "--merge", "0.4", "--connect", "0.6", "--deadends", "6"},
	// A mirrored plan with a great hall at the entrance and servants' passages.
	"palace": {"--symmetry", "mirror-x", "--rooms", "11", "--width", "71", "--height", "40", "--hub", "1", "--fill", "0.6", "--winding", "0", "--service", "0.5"},
	// An octagonal keep around a central hall, with a secret way back.
	"keep": {"--shape", "octagon", "--rooms", "9", "--width", "50", "--height", "50", "--hub", "1", "--fill", "0.7", "--winding", "0.1", "--shortcuts", "1"},
	// A few chambers on long winding tunnels, each dug its own way, with
	// many dead ends.
	"mine": {"--rooms", "6", "--width", "80", "--height", "40", "--size", "medium", "--winding", "0.9", "--merge", "0.2", "--loops", "1", "--deadends", "10"},
	// Four-fold symmetry around a central sanctum, with a secret way back.
	"temple": {"--symmetry", "quad", "--rooms", "9", "--width", "61", "--height", "61", "--hub", "1", "--fill", "0.7", "--winding", "0", "--shortcuts", "1"},
	// Long wide chambers on straight, densely joined halls, with servants'
	// passages as maintenance ducts.
	"sewer": {"--aspect", "wide", "--rooms", "10", "--width", "80", "--height", "36", "--winding", "0", "--merge", "1", "--connect", "0.8", "--service", "0.6"},
	// Many small rooms on meandering halls with only one route between any
	// two, and many dead ends.
	"labyrinth": {"--size", "small", "--rooms", "24", "--width", "80", "--height", "40", "--winding", "1", "--merge", "0.3", "--connect", "0", "--deadends", "12"},
	// One floor of a round tower, turning about a central hall, with stairs
	// up and down.
	"tower": {"--shape", "circle", "--symmetry", "rot4", "--rooms", "9", "--width", "45", "--height", "45", "--hub", "1", "--fill", "0.6", "--winding", "0", "--ways", "stairs-up,stairs-down"},
	// A round wizard's sanctum of sealed rooms joined only by teleport pads,
	// some one-way, some traps.
	"wizard": {"--layout", "saffron-city", "--shape", "circle", "--rooms", "12", "--width", "50", "--height", "50", "--one-way", "0.3", "--trap-pads", "2"},
	// Mirrored blocks of identical small cells off straight halls, a guard
	// hall at the gate, and a secret escape tunnel.
	"prison": {"--symmetry", "mirror-x", "--rooms", "17", "--width", "71", "--height", "36", "--min", "3", "--max", "9", "--fill", "0.05", "--hub", "1", "--aspect", "square", "--winding", "0", "--merge", "1", "--loops", "-1", "--shortcuts", "1"},
}

func styleNames() string {
	names := make([]string, 0, len(styles))
	for n := range styles {
		names = append(names, n)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// expandStyle finds --style NAME in args and puts its flags in front.
// When given more than once, the last one wins, like other flags.
func expandStyle(args []string) ([]string, error) {
	var preset []string
	for i, a := range args {
		if a == "--" {
			break
		}
		name, ok := "", false
		switch {
		case a == "--style" || a == "-style":
			if i+1 < len(args) {
				name, ok = args[i+1], true
			}
		case strings.HasPrefix(a, "--style="), strings.HasPrefix(a, "-style="):
			_, name, _ = strings.Cut(a, "=")
			ok = true
		}
		if !ok {
			continue
		}
		p, found := styles[name]
		if !found {
			return nil, fmt.Errorf("style %q: use %s", name, styleNames())
		}
		preset = p
	}
	if preset != nil {
		return append(slices.Clone(preset), args...), nil
	}
	return args, nil
}
