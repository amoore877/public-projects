package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/amoore877/public-projects/tables/internal/table"
)

func key(k string) tea.KeyPressMsg {
	switch k {
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func testSet(t *testing.T) *table.Set {
	t.Helper()
	s, err := table.LoadFiles(map[string]string{
		"npc.yaml":     "title: Townsfolk\nentries: ['a {trait} {job}']\n",
		"trait.yaml":   "entries: [nervous, cheerful, grim, sleepy]\n",
		"job.yaml":     "dice: 1d4\nentries:\n  - 1-2: miller\n  - 3-4: guard with {1d4+1} scars\n",
		"weather.yaml": "dice: 2d6\nentries:\n  - 2-6: rain\n  - 7-12: sun\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newModel(t *testing.T) (*Model, *[]string) {
	t.Helper()
	m := New(testSet(t), "test", 1)
	var copied []string
	m.Clip = func(s string) error { copied = append(copied, s); return nil }
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m, &copied
}

func send(m *Model, keys ...string) {
	for _, k := range keys {
		_, cmd := m.Update(key(k))
		runCmd(cmd)
	}
}

// runCmd runs a command and any batch it returns, so the clipboard
// fallback is exercised (OSC 52 messages are just dropped).
func runCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			runCmd(c)
		}
	}
}

func screen(m *Model) string { return ansi.Strip(m.render()) }

func TestSearchRollAndCopy(t *testing.T) {
	m, copied := newModel(t)
	send(m, "/", "w", "e", "enter")
	if len(m.filtered) != 1 || m.filtered[0] != "weather" {
		t.Fatalf("search 'we' kept %v", m.filtered)
	}
	send(m, "enter")
	if len(m.History()) != 1 {
		t.Fatalf("history %d, want 1", len(m.History()))
	}
	got := m.History()[0].Text()
	if got != "rain" && got != "sun" {
		t.Fatalf("weather rolled %q", got)
	}
	if s := screen(m); !strings.Contains(s, "Result ─ weather") || !strings.Contains(s, "weather 2d6=") {
		t.Errorf("screen lacks the result or tree:\n%s", s)
	}
	send(m, "c")
	if len(*copied) != 1 || (*copied)[0] != got {
		t.Errorf("copied %q, want %q", *copied, got)
	}
	send(m, "esc") // clears the filter
	if len(m.filtered) != 4 {
		t.Errorf("after esc %d tables shown", len(m.filtered))
	}
}

func TestRerollOneNestedPart(t *testing.T) {
	m, copied := newModel(t)
	// npc is first in name order? names: job, npc, trait, weather.
	send(m, "down", "enter") // roll npc
	root := m.History()[0]
	if root.Table != "npc" {
		t.Fatalf("rolled %s, want npc", root.Table)
	}
	send(m, "tab", "tab") // list → history → tree
	if m.focus != paneTree {
		t.Fatalf("focus %d, want the tree", m.focus)
	}
	send(m, "down") // the trait row
	trait := m.rows[m.tsel].Node
	if trait.Table != "trait" {
		t.Fatalf("second tree row is %s", trait.Table)
	}
	job := root.Children()[1].Text()
	seen := map[string]bool{trait.Text(): true}
	for range 20 {
		send(m, "r")
		seen[trait.Text()] = true
		if root.Children()[1].Text() != job {
			t.Fatal("re-rolling the trait changed the job")
		}
		if m.rows[m.tsel].Node != trait {
			t.Fatal("selection moved off the re-rolled part")
		}
	}
	if len(seen) < 2 {
		t.Errorf("trait never changed in 20 re-rolls: %v", seen)
	}
	if !strings.HasPrefix(root.Text(), "a "+trait.Text()+" ") {
		t.Errorf("root text %q doesn't use the new trait %q", root.Text(), trait.Text())
	}
	send(m, "C")
	if len(*copied) != 1 || (*copied)[0] != trait.Text() {
		t.Errorf("copied %q, want the part %q", *copied, trait.Text())
	}
	if len(m.History()) != 1 {
		t.Errorf("re-rolling added history entries: %d", len(m.History()))
	}
}

func TestSmallTerminal(t *testing.T) {
	m, _ := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	if s := screen(m); !strings.Contains(s, "at least") {
		t.Errorf("small screen shows %q", s)
	}
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 14})
	send(m, "enter", "enter", "enter")
	for i, line := range strings.Split(screen(m), "\n") {
		if w := ansi.StringWidth(line); w > 50 {
			t.Errorf("line %d is %d wide: %q", i, w, line)
		}
	}
}

// The whole program runs under teatest: keys go through Bubble Tea's own
// loop and the screen shows the rolled result.
func TestProgram(t *testing.T) {
	m := New(testSet(t), "test", 7)
	m.Clip = nil
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(90, 24))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Tables")) })
	tm.Send(key("/"))
	for _, k := range []string{"n", "p", "c", "enter", "enter"} {
		tm.Send(key(k))
	}
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Rolled on npc")) }, teatest.WithDuration(3*time.Second))
	tm.Send(key("q"))
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(2*time.Second)).(*Model)
	if h := fm.History(); len(h) != 1 || !strings.HasPrefix(h[0].Text(), "a ") {
		t.Errorf("final history %v", h)
	}
}

func TestMultilinePasteHelpAndSmallQuit(t *testing.T) {
	s, err := table.LoadFiles(map[string]string{
		"poem.yaml": "entries:\n  - |\n    line one\n    line two\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, "test", 1)
	m.Clip = func(string) error { return nil }
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	send(m, "enter", "c")
	lines := strings.Split(screen(m), "\n")
	if len(lines) != 20 {
		t.Errorf("multiline entry broke height: got %d lines, want 20", len(lines))
	}
	// Help scrolls on a 16-row terminal so the bottom line can be reached.
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	send(m, "?", "pgdown")
	if !strings.Contains(screen(m), "Press any key") {
		t.Errorf("scrolled help should show bottom line:\n%s", screen(m))
	}
	send(m, "esc")
	// Paste into search.
	send(m, "/")
	m.Update(tea.PasteMsg{Content: "poem\n"})
	if m.query != "poem " || len(m.filtered) != 1 {
		t.Errorf("paste search: query=%q filtered=%v", m.query, m.filtered)
	}
	// Small terminal quits on q even while searching.
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	_, cmd := m.Update(key("q"))
	if cmd == nil {
		t.Error("expected quit command on small terminal while searching")
	}
}
