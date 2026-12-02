package dice

import (
	"slices"
	"testing"
)

func evalFixed(t *testing.T, src string, faces ...[]int) Result {
	t.Helper()
	e, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse(%q): %v", src, err)
	}
	r := Result{Expr: e, Faces: faces}
	r.Total = r.evalTotal()
	return r
}

// A " - " after a named part negates only the next term, not the rest of
// the sum (10 fire - 1d4 - 5 is 10 - 1d4 - 5, not 10 - (1d4 - 5)).
func TestMinusAfterNamedPartNegatesOneTerm(t *testing.T) {
	cases := []struct {
		src    string
		faces  [][]int
		total  int
		amount int
		typed  string
		brk    string
	}{
		{"10 fire - 1d4 - 5", [][]int{{3}}, 2, 2, "10 fire - 1d4-5", "10 fire -[3] -5"},
		{"2d6 fire - 1d4 + 2", [][]int{{4, 4}, {1}}, 9, 9, "2d6 fire - 1d4+2", "[4 4] fire -[1] +2"},
		{"10 fire - 3 - 2", nil, 5, 5, "10 fire - 3-2", "10 fire -3 -2"},
		{"10 fire - 1", nil, 9, 9, "10 fire - 1", "10 fire -1"},
	}
	for _, c := range cases {
		r := evalFixed(t, c.src, c.faces...)
		if r.Total != c.total {
			t.Errorf("%q total = %d, want %d", c.src, r.Total, c.total)
		}
		got, _, err := r.Amount(nil)
		if err != nil || got != c.amount {
			t.Errorf("%q amount = %d, %v; want %d", c.src, got, err, c.amount)
		}
		if s := r.Expr.String(); s != c.typed {
			t.Errorf("%q String() = %q, want %q", c.src, s, c.typed)
		}
		if b := r.Breakdown(); b != c.brk {
			t.Errorf("%q Breakdown() = %q, want %q", c.src, b, c.brk)
		}
		// The normalized form parses back to the same value.
		if again := evalFixed(t, r.Expr.String(), c.faces...); again.Total != c.total {
			t.Errorf("%q reparsed from %q totals %d, want %d", c.src, r.Expr.String(), again.Total, c.total)
		}
	}
}

// A named part after " - " is that type's damage with the minus applied,
// stopping at 0 in an amount (D52); it is never added as a positive.
func TestMinusNamedPartInAmount(t *testing.T) {
	cases := []struct {
		src    string
		faces  [][]int
		total  int
		amount int
		parts  []int
	}{
		{"10 fire - 3 cold", nil, 7, 10, []int{10, 0}},
		{"10 fire - 3 cold*2", nil, 4, 10, []int{10, 0}},
		// The name covers the whole part, so cold is -2+1d6.
		{"2d6 fire - 2 + 1d6 cold", [][]int{{3, 3}, {5}}, 9, 9, []int{6, 3}},
		{"2d6 fire - 2 + 1d6 cold/2", [][]int{{3, 3}, {5}}, 7, 7, []int{6, 1}},
		{"2d6 fire - 2 + 1d6 cold", [][]int{{3, 3}, {1}}, 5, 6, []int{6, 0}},
		// An unnamed part after " - " still takes from the total.
		{"10 fire - 4", nil, 6, 6, []int{10, -4}},
		{"10 fire - (1d4-5)", [][]int{{2}}, 13, 10, []int{10, 0}},
	}
	for _, c := range cases {
		r := evalFixed(t, c.src, c.faces...)
		if r.Total != c.total {
			t.Errorf("%q total = %d, want %d", c.src, r.Total, c.total)
		}
		got, parts, err := r.Amount(nil)
		if err != nil || got != c.amount || !slices.Equal(parts, c.parts) {
			t.Errorf("%q amount = %d %v, %v; want %d %v", c.src, got, parts, err, c.amount, c.parts)
		}
	}
}

// An unnamed per-target modifier scales a subtracted part instead of
// zeroing it, so a target that saved doesn't take nearly full damage.
func TestTargetModScalesSubtractedPart(t *testing.T) {
	cases := []struct {
		src   string
		mods  []TargetMod
		total int
		parts []int
	}{
		{"10 fire - 4", []TargetMod{{Op: '/', N: 2}}, 3, []int{5, -2}},
		{"10 fire - 5", []TargetMod{{Op: '/', N: 2}}, 3, []int{5, -2}},
		{"10 fire - 4", []TargetMod{{Op: '*', N: 2}}, 12, []int{20, -8}},
		{"10 fire - 4", []TargetMod{{Op: '*', N: 0}}, 0, []int{0, 0}},
		// A named modifier leaves the subtraction alone.
		{"10 fire - 4", []TargetMod{{Part: "fire", Op: '/', N: 2}}, 1, []int{5, -4}},
		{"3 fire - 4", nil, 0, []int{3, -4}},
	}
	for _, c := range cases {
		r := evalFixed(t, c.src)
		got, parts, err := r.Amount(c.mods)
		if err != nil || got != c.total || !slices.Equal(parts, c.parts) {
			t.Errorf("%q %+v = %d %v, %v; want %d %v", c.src, c.mods, got, parts, err, c.total, c.parts)
		}
	}
}
