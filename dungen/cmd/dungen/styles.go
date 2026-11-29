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
func expandStyle(args []string) ([]string, error) {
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
		preset, found := styles[name]
		if !found {
			return nil, fmt.Errorf("style %q: use %s", name, styleNames())
		}
		return append(slices.Clone(preset), args...), nil
	}
	return args, nil
}
