package combat

import (
	"fmt"
	"strings"
	"unicode"
)

// MaxAmount bounds every HP, temp HP, nonlethal, resource and countdown
// value, far above any table's numbers, so arithmetic on them never
// overflows (a pasted 9223372036854775807 would otherwise wrap).
const MaxAmount = 1_000_000

// cleanText trims s and turns control characters (pasted escape sequences,
// tabs, newlines) into spaces, so names and notes can't drive the terminal
// or break a log line.
func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// checkRowName refuses an empty name.
func checkRowName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	return nil
}
