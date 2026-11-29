package tui

import (
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/session"
)

// tiedFight: Mira concentrating on Spirit Guardians, a goblin, in combat.
func tiedFight() []session.Op {
	return []session.Op{
		add("Mira", combat.PC, "15", 10),
		add("Goblin", combat.NPC, "12", 7),
		on("Mira", func(e *combat.Encounter, mira combat.RowID) ([]combat.Event, error) {
			_, evs, err := e.AddEffect(combat.EffectSpec{Name: "Spirit Guardians", SourceID: mira, Rounds: ptr(10), Tie: combat.TieConc})
			return evs, err
		}),
		start,
	}
}

func effectCount(m *Model) int { return len(m.sess.Encounter().Effects) }

// Dropping a concentrating caster asks whether to end the effect; y ends
// it, and the source shows Conc: until then (D79, TE3–TE4).
func TestDownedCasterAsksToEndConcentration(t *testing.T) {
	m := sized(New(newSession(t, tiedFight()...), ""), 80, 24)
	if !strings.Contains(screen(m), "Conc: Spirit Guardians") {
		t.Fatalf("source should show Conc:\n%s", screen(m))
	}
	press(m, ":")
	typeText(m, "dmg mira 20")
	press(m, "enter")
	if !strings.Contains(screen(m), "Mira is down · end Spirit Guardians?") {
		t.Fatalf("no question:\n%s", screen(m))
	}
	press(m, "y")
	if effectCount(m) != 0 || m.overlay != nil {
		t.Fatalf("effects %d overlay %T", effectCount(m), m.overlay)
	}
	if strings.Contains(screen(m), "Conc:") {
		t.Error("Conc: still shown after the effect ended")
	}
}

// n keeps it; a hotkey change (the damage prompt) asks too.
func TestKeepConcentrationEffect(t *testing.T) {
	m := sized(New(newSession(t, tiedFight()...), ""), 80, 24)
	selectRow(t, m, "Mira")
	press(m, "d")
	typeText(m, "20")
	press(m, "enter")
	press(m, "n")
	if effectCount(m) != 1 || !strings.Contains(screen(m), "Kept Spirit Guardians") {
		t.Fatalf("effects %d\n%s", effectCount(m), screen(m))
	}
}

// Removing the source of a tied effect defaults to ending it on enter.
func TestRemoveTiedSourceDefaultsToEnd(t *testing.T) {
	m := sized(New(newSession(t, tiedFight()...), ""), 80, 24)
	press(m, ":")
	typeText(m, "rm mira")
	press(m, "enter")
	if !strings.Contains(screen(m), "(enter ends)") {
		t.Fatalf("no default shown:\n%s", screen(m))
	}
	press(m, "enter")
	if effectCount(m) != 0 {
		t.Errorf("effects %d, want the tied one ended", effectCount(m))
	}
}

// The e prompt's duration step takes conc, and refuses it without a source.
func TestEffectPromptTakesConc(t *testing.T) {
	m := sized(New(newSession(t, tiedFight()[:2]...), ""), 80, 24)
	selectRow(t, m, "Mira")
	press(m, "e")
	typeText(m, "Bless")
	press(m, "enter", "enter") // name, then the selected source
	typeText(m, "10 conc")
	press(m, "enter", "enter") // duration, then no targets
	fx := m.sess.Encounter().Effects
	if len(fx) != 1 || fx[0].Tie != combat.TieConc || fx[0].Remaining == nil || *fx[0].Remaining != 10 {
		t.Fatalf("effects = %+v\n%s", fx, screen(m))
	}
}
