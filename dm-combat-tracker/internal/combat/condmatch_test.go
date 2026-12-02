package combat

import (
	"slices"
	"testing"
)

func TestMatchCondition(t *testing.T) {
	rules := New(fixedClock()).Rules() // 5e
	cases := []struct {
		in        string
		name      string
		ambiguous []string
		custom    bool
	}{
		{"Stunned", "Stunned", nil, false},
		{"stunned", "Stunned", nil, false},
		{"stun", "Stunned", nil, false},
		{"  PRO ", "Prone", nil, false},
		{"p", "", []string{"Paralyzed", "Petrified", "Poisoned", "Prone"}, false},
		{"hexed", "hexed", nil, true},
		{"stunnedd", "stunnedd", nil, true},
	}
	for _, c := range cases {
		name, amb, custom := rules.MatchCondition(c.in)
		if name != c.name || !slices.Equal(amb, c.ambiguous) || custom != c.custom {
			t.Errorf("MatchCondition(%q) = %q %v %v; want %q %v %v", c.in, name, amb, custom, c.name, c.ambiguous, c.custom)
		}
	}
}
