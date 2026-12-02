package dice

import (
	"strings"
	"testing"
)

// Chained modifiers can't take an expression past MaxResult, so its value
// never overflows int.
func TestParseRefusesOverflowingExpressions(t *testing.T) {
	refused := []string{
		"10000" + strings.Repeat("*100", 11),
		"100d1000" + strings.Repeat("*100", 7),
		"(((10000*100)*100)*100)*100",
		"10000 fire*100*100*100*100",
		"-10000*100*100*100*100",
	}
	for _, src := range refused {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), "more than") {
			t.Errorf("Parse(%q) err = %v, want refusal", src, err)
		}
	}
	// The largest sensible expressions still parse.
	for _, src := range []string{"100d1000*10", "10000*100*100", "8d6*2 fire + 8d6/2 cold"} {
		if _, err := Parse(src); err != nil {
			t.Errorf("Parse(%q): %v", src, err)
		}
	}
}

// Per-target modifiers saturate at MaxResult instead of wrapping to 0.
func TestTargetModsSaturate(t *testing.T) {
	r := evalFixed(t, "10000*100*100 fire - 5")
	mods := make([]TargetMod, 0, 20)
	for range 10 {
		mods = append(mods, TargetMod{Op: '*', N: 100})
	}
	got, parts, err := r.Amount(mods)
	if err != nil {
		t.Fatal(err)
	}
	if parts[0] != MaxResult || parts[1] != -MaxResult || got != 0 {
		// fire saturates up, the subtraction saturates down.
		t.Errorf("Amount = %d %v, want 0 [%d -%d]", got, parts, MaxResult, MaxResult)
	}
	r = evalFixed(t, "10000*100*100 fire")
	if got, _, _ := r.Amount(mods); got != MaxResult {
		t.Errorf("Amount = %d, want %d", got, MaxResult)
	}
}
