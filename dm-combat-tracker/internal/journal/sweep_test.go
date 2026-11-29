package journal

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// After an undone round start, earlier-round entries get their own heading
// again instead of landing under the later round's.
func TestResyncToEarlierRoundRewritesHeading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.md")
	clk := newClock()
	f := newFight(t, path, clk)
	f.add("Mira", combat.PC, "15", 27)
	f.add("Orc", combat.NPC, "12", 5)
	f.do(f.enc.Start())
	f.do(f.enc.Next())
	f.do(f.enc.Next()) // round 2 heading written
	f.w.Resync(Resume{Header: true, Round: 1})
	m := f.enc.Meta()
	m.Round = 1
	if err := f.w.Entry(m, "back in round 1"); err != nil {
		t.Fatal(err)
	}
	f.w.Close()
	got := strings.Join(logLines(t, path), "\n")
	if !strings.Contains(got, "## Round 2\n## Round 1\n- ") || !strings.Contains(got, "back in round 1") {
		t.Errorf("round 1 entry not under a Round 1 heading:\n%s", got)
	}
}

func TestEffectStartedNamesTheTie(t *testing.T) {
	for tie, want := range map[combat.Tie]string{
		combat.TieConc:   "Effect started: Bless (Mira, concentration)",
		combat.TieSource: "Effect started: Bless (Mira, ends with Mira)",
	} {
		got, _ := logText(combat.EffectStarted{Name: "Bless", Source: "Mira", Tie: tie})
		if got != want {
			t.Errorf("%q: %q, want %q", tie, got, want)
		}
	}
}
