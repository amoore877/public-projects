package tui

import (
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

// esc in the add flow steps back a prompt with its text kept; ctrl+c, or
// esc on the first prompt, closes and says so (D94).
func TestAddFlowEscStepsBack(t *testing.T) {
	s := newSession(t, add("Thorin", combat.PC, "18", 44))
	m := sized(New(s, ""), 100, 24)
	press(m, "a")
	typeText(m, "Orc x2")
	press(m, "enter")
	typeText(m, "10")
	press(m, "enter")
	typeText(m, "15")
	press(m, "enter")
	if !strings.Contains(screen(m), "Add Orc ×2 · kind?") {
		t.Fatalf("kind step:\n%s", screen(m))
	}
	press(m, "esc")
	if got := promptText(t, m); got != "15" {
		t.Fatalf("esc on kind → HP with 15 kept, got %q", got)
	}
	press(m, "esc")
	if got := promptText(t, m); got != "10" {
		t.Fatalf("esc on HP → initiative with 10 kept, got %q", got)
	}
	// Changing a step and going on uses the new value.
	special(m, "ctrl+u")
	typeText(m, "11")
	press(m, "enter", "enter", "n")
	if c := combatant(t, s, "Orc 1"); !strings.HasPrefix(c.Initiative.String(), "11") || c.MaxHP != 15 { // a group at 11 fills 11.2, 11.1
		t.Errorf("Orc 1: init %s max %d", c.Initiative, c.MaxHP)
	}

	// ctrl+c closes the whole flow from any step.
	press(m, "a")
	typeText(m, "Bat")
	press(m, "enter")
	special(m, "ctrl+c")
	if m.overlay != nil || !strings.Contains(m.msg, "Add cancelled") {
		t.Errorf("ctrl+c: overlay %v msg %q", m.overlay, m.msg)
	}
	// esc on the name closes too.
	press(m, "a", "esc")
	if m.overlay != nil || !strings.Contains(m.msg, "Add cancelled") {
		t.Errorf("esc on name: overlay %v msg %q", m.overlay, m.msg)
	}
	if n := len(s.Encounter().Combatants); n != 3 {
		t.Errorf("combatants = %d, want 3", n)
	}
}

// The effect flow steps back too, through the source question and the
// target picker.
func TestEffectFlowEscStepsBack(t *testing.T) {
	s := newSession(t, add("Mira", combat.PC, "15", 27), add("Goblin", combat.NPC, "12", 7), start)
	m := sized(New(s, ""), 100, 24)
	selectRow(t, m, "Mira")
	press(m, "e")
	typeText(m, "Bless")
	press(m, "enter")
	if !strings.Contains(screen(m), "Bless · source?") {
		t.Fatalf("source step:\n%s", screen(m))
	}
	press(m, "s")
	typeText(m, "10")
	press(m, "enter")
	if _, ok := m.overlay.(*targetPicker); !ok {
		t.Fatalf("expected the target picker, got %T", m.overlay)
	}
	press(m, "esc")
	if got := promptText(t, m); got != "10" {
		t.Fatalf("esc on targets → duration with 10 kept, got %q", got)
	}
	press(m, "esc")
	if !strings.Contains(screen(m), "Bless · source?") {
		t.Fatalf("esc on duration → source question:\n%s", screen(m))
	}
	press(m, "esc")
	if got := promptText(t, m); got != "Bless" {
		t.Fatalf("esc on source → name, got %q", got)
	}
	press(m, "esc")
	if m.overlay != nil || len(s.Encounter().Effects) != 0 || !strings.Contains(m.msg, "Effect cancelled") {
		t.Errorf("closed: overlay %v effects %d msg %q", m.overlay, len(s.Encounter().Effects), m.msg)
	}
}

// A key that isn't a choice says which keys answer, as a warning.
func TestChoicePromptWrongKeyHints(t *testing.T) {
	s := newSession(t, add("Thorin", combat.PC, "18", 44), add("Goblin", combat.NPC, "12", 7), start)
	m := sized(New(s, ""), 100, 24)
	press(m, "E")
	press(m, "enter")
	if !strings.Contains(screen(m), "Press k or c") {
		t.Fatalf("enter on k/c should hint:\n%s", screen(m))
	}
	if _, warn := m.overlay.hint(); !warn {
		t.Error("the hint should be a warning")
	}
	press(m, "esc")
	selectRow(t, m, "Goblin")
	press(m, "x", "z")
	if !strings.Contains(screen(m), "Press y or n") {
		t.Errorf("x then z should hint:\n%s", screen(m))
	}
}

// The amount prompts mention ↑ once there's an earlier amount to bring back.
func TestAmountPromptMentionsHistory(t *testing.T) {
	s := newSession(t, add("Thorin", combat.PC, "18", 44))
	m := sized(New(s, ""), 120, 24)
	selectRow(t, m, "Thorin")
	press(m, "d")
	if strings.Contains(screen(m), "↑ earlier amounts") {
		t.Error("no history yet, no hint")
	}
	typeText(m, "3")
	press(m, "enter", "d")
	if !strings.Contains(screen(m), "↑ earlier amounts") {
		t.Errorf("hint missing:\n%s", screen(m))
	}
}
