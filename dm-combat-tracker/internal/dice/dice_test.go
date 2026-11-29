package dice

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"
)

func seeded() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"4d6+4":           "4d6+4",
		"2d6+2+1d4":       "2d6+2+1d4",
		"d20":             "1d20",
		"d20+5":           "1d20+5",
		"D8 - 1":          "1d8-1",
		" 2D6 + 1d4 - 2 ": "2d6+1d4-2",
		"10-1d4":          "10-1d4",
		"-1d4+10":         "-1d4+10",
		"+3":              "3",
		"7":               "7",
		"100d1000":        "100d1000",
		"d2":              "1d2",
		"1d6+1d6+1d6+1d6": "1d6+1d6+1d6+1d6",
		"2\t+d6":          "2+1d6",
		"  d20":           "1d20",
		"0003d06":         "3d6",
	} {
		e, err := Parse(in)
		if err != nil {
			t.Errorf("Parse(%q): %v", in, err)
			continue
		}
		if got := e.String(); got != want {
			t.Errorf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTerms(t *testing.T) {
	e, err := Parse("2d6+2-d4")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Parts) != 1 || len(e.Parts[0].Sum.Terms) != 3 {
		t.Fatalf("parts = %+v", e.Parts)
	}
	if got := e.String(); got != "2d6+2-1d4" {
		t.Errorf("String = %q, want 2d6+2-1d4", got)
	}
}

func TestParseRefuses(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "type dice to roll",
		"   ":                          "type dice to roll",
		"4d":                           `the number of sides is missing after "4d"`,
		"d":                            `the number of sides is missing after "d"`,
		"4dd6":                         `the number of sides is missing after "4d"`,
		"2d6+":                         `something to add is missing after "2d6+"`,
		"2d6-":                         "something to add is missing",
		"2d6++3":                       `'+' can't follow "2d6+"`,
		"2d6d4":                        `'d' can't follow "2d6"`,
		"2d6 3":                        `put + or - between "2d6" and '3'`,
		"2 d6":                         "put + or - between",
		"2d 6":                         "put + or - between",
		"x":                            "a roll can't start with 'x'",
		"4d6kh3":                       `'k' can't follow "4d6"`,
		"d%":                           "the number of sides is missing",
		"0d6":                          `"0d" rolls no dice`,
		"101d6":                        "100 dice in a term at most",
		"1d1001":                       "1000 sides on a die at most",
		"1d1":                          "a die needs 2 sides or more",
		"1d0":                          "a die needs 2 sides or more",
		"10001":                        "10000 a number at most",
		"99999999999999999999d6":       "100 dice in a term at most",
		"2d6+é":                        `'é' can't follow "2d6+"`,
		strings.Repeat("1+", 20) + "1": "20 terms at most",
		// 15a refusals:
		"2d6/0":               "can't divide by 0",
		"2d6*101":             "100 modifier at most",
		"2d6*":                `missing number after "*"`,
		"2d6/":                `missing number after "/"`,
		"()":                  "empty brackets",
		"(2d6+3":              "missing ')'",
		"2d6+3)":              "unexpected ')'",
		"(((((1d6)))))":       "brackets nested 4 deep at most",
		"1d6 fire + 1d4 fire": `part "fire" is named twice`,
		"1d6 fire + 1d4 FIRE": `part "FIRE" is named twice`,
		"(1d6 fire)":          "part names can't be inside brackets",
		"1d6 fire2":           `'2' can't follow "fire"`,
		"1d6 d4":              "put + or - between",
		"1 a + 1 b + 1 c + 1 d + 1 e + 1 f + 1 g + 1 h + 1 i": "8 named parts at most",
	} {
		_, err := Parse(in)
		if err == nil {
			t.Errorf("Parse(%q) should be refused", in)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q): %q, want it to contain %q", in, err, want)
		}
	}
	if _, err := Parse(strings.Repeat("1+", 19) + "1"); err != nil {
		t.Errorf("20 terms: %v", err)
	}
}

func TestRoll(t *testing.T) {
	e, err := Parse("2d6+2+1d4-1d3")
	if err != nil {
		t.Fatal(err)
	}
	r := e.Roll(seeded())
	// The same seed rolls the same faces in the same order.
	again := e.Roll(seeded())
	if !reflect.DeepEqual(r, again) {
		t.Errorf("not repeatable: %+v vs %+v", r, again)
	}
	if len(r.Faces) != 3 || len(r.Faces[0]) != 2 || len(r.Faces[1]) != 1 || len(r.Faces[2]) != 1 {
		t.Fatalf("faces %+v", r.Faces)
	}
	sides := []int{6, 4, 3}
	for i, fs := range r.Faces {
		for _, f := range fs {
			if f < 1 || f > sides[i] {
				t.Errorf("face %d out of 1–%d", f, sides[i])
			}
		}
	}
	want := r.Faces[0][0] + r.Faces[0][1] + 2 + r.Faces[1][0] - r.Faces[2][0]
	if r.Total != want {
		t.Errorf("total %d, want %d", r.Total, want)
	}
	if got := r.String(); !strings.HasPrefix(got, "2d6+2+1d4-1d3 = ") {
		t.Errorf("String %q", got)
	}
}

// Every face comes up, and nothing outside the die.
func TestRollCoversTheDie(t *testing.T) {
	e, _ := Parse("100d6")
	seen := map[int]bool{}
	r := e.Roll(seeded())
	for _, f := range r.Faces[0] {
		seen[f] = true
	}
	if len(seen) != 6 || !seen[1] || !seen[6] {
		t.Errorf("faces seen %v", seen)
	}
}

func TestRollNumberOnly(t *testing.T) {
	e, _ := Parse("10-3")
	if r := e.Roll(seeded()); r.Total != 7 || r.String() != "10-3 = 7" {
		t.Errorf("%+v", r)
	}
}

func TestBreakdown(t *testing.T) {
	roll := func(expr string, faces ...[]int) Result {
		e, err := Parse(expr)
		if err != nil {
			t.Fatal(err)
		}
		r := Result{Expr: e, Faces: faces}
		r.Total = r.evalTotal()
		return r
	}
	for _, c := range []struct {
		r    Result
		want string
	}{
		{roll("2d6+2+1d4", []int{5, 3}, []int{4}), "[5 3] +2 [4]"},
		{roll("4d6+4", []int{6, 1, 3, 3}), "[6 1 3 3] +4"},
		{roll("1d8-1", []int{6}), "[6] -1"},
		{roll("10-1d4", []int{3}), "10 -[3]"},
		{roll("-1d4+10", []int{2}), "-[2] +10"},
		{roll("-3+d20", []int{20}), "-3 [20]"},
		{roll("7"), "7"},
		{roll("2d6+1d4/2", []int{5, 3}, []int{3}), "[5 3] +[3]/2"},
		{roll("(1d6+3) fire/2 + 1d6 poison*2", []int{4}, []int{5}), "([4] +3) fire/2 +[5] poison*2"},
	} {
		if got := c.r.Breakdown(); got != c.want {
			t.Errorf("%s: %q, want %q", c.r.Expr, got, c.want)
		}
	}
	// A real roll's breakdown matches its faces, in roll order.
	e, _ := Parse("3d20")
	r := e.Roll(seeded())
	f := r.Faces[0]
	if want := fmt.Sprintf("[%d %d %d]", f[0], f[1], f[2]); r.Breakdown() != want {
		t.Errorf("%q, want %q", r.Breakdown(), want)
	}
}

// Across many rolls of every common die (and the largest allowed), every
// face stays within 1..sides, every face comes up, and totals stay in
// range. This runs on a fixed seed and on the clock-seeded source the app
// uses; with about 200 of each face expected, a face missing by chance is
// out of the question (e^-200).
//
// The spread check (chi-square against a fair die) runs on the fixed seed
// only, so the test always gives the same answer.
func TestRollBoundsAndSpread(t *testing.T) {
	const perFace = 200 // expected count of each face
	for _, src := range []struct {
		name   string
		r      *rand.Rand
		spread bool
	}{
		{"seeded", seeded(), true},
		{"clock", rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 1)), false},
	} {
		for _, sides := range []int{2, 3, 4, 6, 8, 10, 12, 20, 100, MaxSides} {
			e, err := Parse(fmt.Sprintf("%dd%d-1", MaxDice, sides))
			if err != nil {
				t.Fatal(err)
			}
			counts := make([]int, sides+1)
			rolls := perFace * sides / MaxDice
			for range rolls {
				res := e.Roll(src.r)
				if lo, hi := MaxDice-1, MaxDice*sides-1; res.Total < lo || res.Total > hi {
					t.Fatalf("%s %s: total %d outside %d–%d", src.name, e, res.Total, lo, hi)
				}
				for _, f := range res.Faces[0] {
					if f < 1 || f > sides {
						t.Fatalf("%s d%d: face %d out of range", src.name, sides, f)
					}
					counts[f]++
				}
			}
			n := float64(rolls * MaxDice)
			want := n / float64(sides)
			chi := 0.0
			for f := 1; f <= sides; f++ {
				if counts[f] == 0 {
					t.Errorf("%s d%d: face %d never came up in %.0f rolls", src.name, sides, f, n)
				}
				d := float64(counts[f]) - want
				chi += d * d / want
			}
			if limit := chiSquareLimit(sides - 1); src.spread && chi > limit {
				t.Errorf("%s d%d: chi-square %.1f over %.1f, faces look uneven: %v", src.name, sides, chi, limit, counts[1:])
			}
		}
	}
}

// chiSquareLimit is roughly the value a fair die's chi-square exceeds one
// time in ten million (z = 5.2), by the Wilson–Hilferty approximation. It
// errs high for few degrees of freedom (33.6 against the exact 28.4 for
// one), which only makes the check more lenient.
func chiSquareLimit(df int) float64 {
	k := float64(df)
	c := 2 / (9 * k)
	return k * math.Pow(1-c+5.2*math.Sqrt(c), 3)
}

// The approximation is never stricter than the exact one-in-ten-million
// point (so a fair die can't fail more often than that), and not much looser.
// Exact values computed from the regularized incomplete gamma function.
func TestChiSquareLimit(t *testing.T) {
	for df, exact := range map[int]float64{1: 28.37, 2: 32.24, 5: 40.86, 11: 54.39, 19: 69.78, 99: 190.23, 999: 1249.01} {
		if got := chiSquareLimit(df); got < exact || got > exact*1.2 {
			t.Errorf("df %d: %.2f, want %.2f–%.2f", df, got, exact, exact*1.2)
		}
	}
}

func TestGrammarPrecedenceRoundingAndClamping(t *testing.T) {
	eval := func(src string, faces ...[]int) Result {
		t.Helper()
		e, err := Parse(src)
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		r := Result{Expr: e, Faces: faces}
		r.Total = r.evalTotal()
		return r
	}

	// DD1 precedence: 2d6+1d4/2 vs (2d6+3)/2 vs 2d6+3/2 vs 1d6/2+1d6/2.
	if got := eval("2d6+1d4/2", []int{5, 3}, []int{3}).Total; got != 9 {
		t.Errorf("2d6+1d4/2 = %d, want 9 (8 + 1)", got)
	}
	if got := eval("(2d6+3)/2", []int{5, 3}).Total; got != 5 {
		t.Errorf("(2d6+3)/2 = %d, want 5 (11/2)", got)
	}
	if got := eval("2d6+3/2", []int{5, 3}).Total; got != 9 {
		t.Errorf("2d6+3/2 = %d, want 9 (8 + 1)", got)
	}
	if got := eval("1d6/2+1d6/2", []int{3}, []int{3}).Total; got != 2 {
		t.Errorf("1d6/2+1d6/2 = %d, want 2 (1 + 1)", got)
	}
	if got := eval("24/2").Total; got != 12 {
		t.Errorf("24/2 = %d, want 12", got)
	}
	// D52: roller does NOT clamp, Amount clamps groups and parts at 0.
	r := eval("1d4-3", []int{1})
	if r.Total != -2 {
		t.Errorf("roller 1d4-3 = %d, want -2", r.Total)
	}
	if amt, _, err := r.Amount(nil); err != nil || amt != 0 {
		t.Errorf("Amount 1d4-3 = (%d, %v), want (0, nil)", amt, err)
	}
	// (1d6-10) fire + 1d6 poison: fire clamps at 0 so it doesn't eat poison!
	r = eval("(1d6-10) fire + 1d6 poison", []int{4}, []int{5})
	amt, parts, err := r.Amount(nil)
	if err != nil || amt != 5 || !reflect.DeepEqual(parts, []int{0, 5}) {
		t.Errorf("(1d6-10) fire + 1d6 poison Amount = (%d, %v, %v), want (5, [0 5], nil)", amt, parts, err)
	}
	// 'd' starting a word that isn't a die ("dark") is a valid part name (DD2).
	r = eval("1d6 dark + 1d4 radiant", []int{4}, []int{3})
	if !r.Expr.HasNames() || r.PartsSummary(r.PartTotals()) != "dark 4, radiant 3" {
		t.Errorf("dark/radiant = %q", r.PartsSummary(r.PartTotals()))
	}

	// DD2 part modifiers + DD4 per-target modifiers (left to right, per-part rounding).
	r = eval("1d6+3 fire + 1d6 poison", []int{4}, []int{5}) // fire 7, poison 5
	// Unnamed /2 rounds each part separately: 7/2=3, 5/2=2 -> 5 (D53).
	mods, err := ParseTargetMods("/2")
	if err != nil {
		t.Fatal(err)
	}
	amt, parts, err = r.Amount(mods)
	if err != nil || amt != 5 || !reflect.DeepEqual(parts, []int{3, 2}) {
		t.Errorf("/2 = (%d, %v, %v), want (5, [3 2], nil)", amt, parts, err)
	}
	// [/2 poison*2]: fire 7/2=3, poison (5/2)*2 = 4 -> 7.
	mods, err = ParseTargetMods("/2 poison*2")
	if err != nil {
		t.Fatal(err)
	}
	amt, parts, err = r.Amount(mods)
	if err != nil || amt != 7 || !reflect.DeepEqual(parts, []int{3, 4}) {
		t.Errorf("[/2 poison*2] = (%d, %v, %v), want (7, [3 4], nil)", amt, parts, err)
	}
	// [fire*0]: fire 0, poison 5 -> 5.
	name, mods, err := SplitTargetMod("g3[fire*0]")
	if err != nil || name != "g3" {
		t.Fatalf("SplitTargetMod = (%q, %v, %v)", name, mods, err)
	}
	amt, parts, err = r.Amount(mods)
	if err != nil || amt != 5 || !reflect.DeepEqual(parts, []int{0, 5}) {
		t.Errorf("[fire*0] = (%d, %v, %v), want (5, [0 5], nil)", amt, parts, err)
	}
	// Unknown part name is refused.
	badMods, _ := ParseTargetMods("cold*0")
	if _, _, err := r.Amount(badMods); err == nil || !strings.Contains(err.Error(), `unknown part "cold"`) {
		t.Errorf("unknown part err = %v", err)
	}
	// Shorthand SplitTargetMod.
	if n, ms, err := SplitTargetMod("goblin 2/2"); err != nil || n != "goblin 2" || len(ms) != 1 || ms[0].Op != '/' || ms[0].N != 2 || ms[0].String() != "/2" {
		t.Errorf("SplitTargetMod(goblin 2/2) = (%q, %v, %v)", n, ms, err)
	}
	if got := (TargetMod{Part: "fire", Op: '*', N: 0}).String(); got != "fire*0" {
		t.Errorf("TargetMod.String = %q", got)
	}
	// Formatting, HasDice, IsPlainNumber, negative floor division, and target-mod errors.
	e1, err := Parse("(2d6+3)/2 fire*2 - 1d4 cold")
	if err != nil {
		t.Fatal(err)
	}
	if e1.String() != "(2d6+3)/2 fire*2 - 1d4 cold" || !e1.HasDice() || e1.IsPlainNumber() {
		t.Errorf("e1 = %q HasDice=%v IsPlain=%v", e1.String(), e1.HasDice(), e1.IsPlainNumber())
	}
	if r1 := e1.Roll(seeded()); r1.Breakdown() == "" || len(r1.PartTotals()) != 2 {
		t.Errorf("r1 = %+v", r1)
	}
	ePlain, _ := Parse("7")
	if !ePlain.IsPlainNumber() || ePlain.HasDice() || ePlain.HasNames() {
		t.Errorf("plain 7: plain=%v dice=%v names=%v", ePlain.IsPlainNumber(), ePlain.HasDice(), ePlain.HasNames())
	}
	if eNeg, err := Parse("(-5)/2"); err != nil || eNeg.Roll(seeded()).Total != -3 {
		t.Errorf("(-5)/2 = %v, err=%v", eNeg, err)
	}
	for _, bad := range []string{"g3[", "g3]", "g3[]", "g3[fire]", "g3[fire/]", "g3[fire*101]", "g3[?]", "g3[fire/0]"} {
		if _, _, err := SplitTargetMod(bad); err == nil {
			t.Errorf("SplitTargetMod(%q) should fail", bad)
		}
	}
	if _, err := ParseTargetMods(""); err == nil {
		t.Error("ParseTargetMods empty should fail")
	}
	if _, err := ParseTargetMods("fire/0"); err == nil {
		t.Error("expected error for /0 in target mod")
	}
}
