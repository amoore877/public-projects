package main

import (
	"strconv"
	"strings"
	"testing"
)

// Each style makes sound maps over many seeds, its remake line has its flags
// spelled out and makes the same map, and flags given with it win.
func TestStyles(t *testing.T) {
	for name, preset := range styles {
		for seed := range 40 {
			s := strconv.Itoa(seed)
			code, out, errOut := call("--style", name, "--seed", s)
			if code != 0 {
				t.Fatalf("%s seed %d: %d %s", name, seed, code, errOut)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			last := lines[len(lines)-1]
			if strings.Contains(last, "--style") {
				t.Fatalf("%s: remake line names the style: %s", name, last)
			}
			if seed == 0 {
				for i := 0; i+1 < len(preset); i += 2 {
					if f := preset[i]; f != "--size" && !strings.Contains(last, f+" "+preset[i+1]) {
						t.Errorf("%s: remake line lacks %s %s: %s", name, f, preset[i+1], last)
					}
				}
				if _, again, _ := call(strings.Fields(last)[1:]...); again != out {
					t.Errorf("%s: remake line gives a different map", name)
				}
			}
		}
	}
	_, out, _ := call("--style", "crypt", "--seed", "1", "--rooms", "5")
	if !strings.Contains(out, "· 5 rooms") {
		t.Errorf("--rooms after --style doesn't win:\n%s", out)
	}
	_, out, _ = call("--rooms", "4", "--style=warren", "--seed", "1")
	if !strings.Contains(out, "· 4 rooms") {
		t.Errorf("--rooms before --style= doesn't win:\n%s", out)
	}
	_, pal, _ := call("--style", "palace", "--seed", "1")
	_, both, _ := call("--style", "crypt", "--style", "palace", "--seed", "1")
	if both != pal {
		t.Error("second --style didn't win over the first")
	}
	for _, args := range [][]string{{"--style", "tomb"}, {"-style=tomb"}} {
		if code, _, errOut := call(args...); code != 2 || !strings.Contains(errOut, `style "tomb": use crypt, keep, labyrinth, mine, palace, prison, sewer, temple, tower, warren, wizard`) {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	// A --style after -- isn't a flag, and a bare --style is left to flag.
	if code, _, errOut := call("--style"); code != 2 || !strings.Contains(errOut, "needs an argument") {
		t.Errorf("bare --style: %d %q", code, errOut)
	}
	if code, _, _ := call("--", "--style", "crypt"); code != 2 {
		t.Errorf("--style after --: %d", code)
	}
}
