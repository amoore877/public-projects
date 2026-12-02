package dice

import "testing"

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
