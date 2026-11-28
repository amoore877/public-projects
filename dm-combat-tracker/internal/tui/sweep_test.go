package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
)

func TestTooSmallQuitWaitsWhileAutosaveFails(t *testing.T) {
	m := sized(New(newSession(t, fight()...), ""), 80, 24)
	m.saveErr = errFake
	sized(m, 30, 5)
	for _, k := range []tea.KeyPressMsg{key("q"), {Code: 'c', Mod: tea.ModCtrl}} {
		if _, cmd := m.Update(k); cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatalf("%s quit without asking", k)
			}
		}
	}
	m.saveErr = nil
	if _, cmd := m.Update(key("q")); cmd == nil {
		t.Fatal("q should quit once autosave works")
	}
}

func TestPasteIgnoredWhenPromptHidden(t *testing.T) {
	m := sized(New(newSession(t, fight()...), ""), 80, 24)
	press(m, "l")
	sized(m, 30, 5)
	m.Update(pasteMsg("oops"))
	sized(m, 80, 24)
	if p, ok := m.overlay.(*inputPrompt); !ok || p.ed.String() != "" {
		t.Fatalf("hidden prompt got the paste: %#v", m.overlay)
	}
}

func TestPasteDropsControlCharacters(t *testing.T) {
	m := sized(New(newSession(t, fight()...), ""), 80, 24)
	selectRow(t, m, "Goblin 1")
	press(m, "R", "ctrl+u")
	m.Update(pasteMsg("Orc\x1b[2J\x07"))
	if strings.Contains(m.render(), "\x1b[2J") {
		t.Fatal("pasted escape sequence reached the screen")
	}
	press(m, "enter")
	if c := combatant(t, m.sess, "Orc [2J"); c == nil {
		t.Fatal("rename missing")
	}
}

func TestHelpScrollClampedOnResize(t *testing.T) {
	m := sized(New(newSession(t, fight()...), ""), 80, 24)
	press(m, "?")
	special(m, "end")
	sized(m, 80, 60)
	if limit := max(0, len(helpLines())-m.helpBody()); m.helpOff > limit {
		t.Fatalf("helpOff %d > %d", m.helpOff, limit)
	}
}

func TestSetupHintsOnEffectRow(t *testing.T) {
	ops := fight()
	m := sized(New(newSession(t, ops[:len(ops)-1]...), ""), 200, 24)
	selectRow(t, m, "Spirit Guardians")
	h := m.hints(m.sess.Encounter())
	if strings.Contains(h, "x remove") || !strings.Contains(h, "x end early") {
		t.Fatalf("hints %q", h)
	}
}

func TestQuestionMarkInCommandBarOpensHelp(t *testing.T) {
	m := sized(New(newSession(t, fight()...), ""), 80, 24)
	press(m, ":", "?", "enter")
	if !m.help {
		t.Fatal("help not open")
	}
}

func TestNarrowPromptKeepsTypedTextVisible(t *testing.T) {
	m := sized(New(newSession(t, add("Bandit Captain", combat.NPC, "20", 65), add("Thorin", combat.PC, "18", 44)), ""), 43, 20)
	press(m, "I")
	typeText(m, "17")
	if !strings.Contains(m.render(), "17") {
		t.Fatalf("typed text hidden:\n%s", m.render())
	}
}
