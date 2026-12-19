package dice

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestParseFormatsAndBounds(t *testing.T) {
	cases := []struct {
		in, out  string
		min, max int
	}{
		{"1d100", "1d100", 1, 100},
		{"d6", "1d6", 1, 6},
		{"2d6+1", "2d6+1", 3, 13},
		{" 3D6 - 1d4 ", "3d6-1d4", -1, 17},
		{"(1d6+2)*10", "(1d6+2)*10", 30, 80},
		{"1d6*1000", "1d6*1000", 1000, 6000},
		{"2d4*250", "2d4*250", 500, 2000},
		{"1d6/2", "1d6/2", 0, 3},
		{"7", "7", 7, 7},
		{"-1d4", "-1d4", -4, -1},
		{"10-1d4-5", "10-1d4-5", 1, 4},
	}
	for _, c := range cases {
		e, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if e.String() != c.out || e.Min() != c.min || e.Max() != c.max {
			t.Errorf("Parse(%q) = %s [%d,%d], want %s [%d,%d]", c.in, e, e.Min(), e.Max(), c.out, c.min, c.max)
		}
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"":                      "empty",
		"1d":                    "sides is missing",
		"0d6":                   "rolls no dice",
		"1d1":                   "2 sides or more",
		"1d6+":                  "missing",
		"1d6 x":                 `'x' can't follow "1d6"`,
		"(1d6":                  "missing ')'",
		"1d6)":                  "unexpected ')'",
		"1d6/0":                 "divide by 0",
		"101d6":                 "100 dice",
		"1d2000":                "1000 sides",
		"()":                    "empty brackets",
		"goblin":                "can't start with 'g'",
		"1d6 1d6":               "can't follow",
		"1d100*100*100*100*100": "could come to more than",
	}
	for in, want := range cases {
		_, err := Parse(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) error = %v, want it to contain %q", in, err, want)
		}
	}
}

// Every term carries its own sign: the dm-combat-tracker review's B1 case
// ("10 - 1d4 - 5" coming out as 10 - (d4 - 5)) can't happen here.
func TestMinusAppliesToOneTermOnly(t *testing.T) {
	e := MustParse("10 - 1d4 - 5")
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		res := e.Roll(r)
		if res.Value < 1 || res.Value > 4 {
			t.Fatalf("10-1d4-5 rolled %d (%s)", res.Value, res)
		}
	}
}

func TestRollStaysInBoundsAndIsDeterministic(t *testing.T) {
	e := MustParse("3d6-1d4+(1d8*2)/3")
	a := rand.New(rand.NewPCG(7, 7))
	b := rand.New(rand.NewPCG(7, 7))
	for range 1000 {
		x, y := e.Roll(a), e.Roll(b)
		if x.Value != y.Value || x.String() != y.String() {
			t.Fatalf("same seed gave %s and %s", x, y)
		}
		if x.Value < e.Min() || x.Value > e.Max() {
			t.Fatalf("%s outside [%d,%d]", x, e.Min(), e.Max())
		}
	}
}

func TestBreakdown(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	res := MustParse("2d6+1").Roll(r)
	s := res.String()
	if !strings.HasPrefix(s, "2d6+1 = ") || !strings.Contains(s, "[") || !strings.HasSuffix(s, "+1)") {
		t.Errorf("String() = %q", s)
	}
	if got := MustParse("5").Roll(r).String(); got != "5 = 5" {
		t.Errorf("plain number String() = %q", got)
	}
}
