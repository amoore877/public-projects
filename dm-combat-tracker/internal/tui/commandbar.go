package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/command"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/session"
)

// This file holds the ":" command bar and the "?" help screen (milestone 6).

func (m *Model) promptCommand() overlay {
	p := &inputPrompt{label: ":", help: "? enter lists commands", history: &m.history}
	p.histIdx = len(m.history)
	p.suggest = func(text string) []string {
		if strings.Contains(text, " ") {
			return nil
		}
		var out []string
		for _, v := range command.Verbs {
			if strings.HasPrefix(v, strings.ToLower(strings.TrimPrefix(text, ":"))) {
				out = append(out, v)
			}
		}
		return out
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		if t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), ":")); t == "?" || strings.EqualFold(t, "help") {
			m.help, m.helpOff = true, 0
			return nil, nil
		}
		cmd, err := command.ParseAt(m.sess.Encounter(), text, m.rng, m.selected)
		if err != nil {
			return p, err
		}
		m.remember(text)
		return m.runCommand(cmd, p)
	}
	return p
}

// remember adds a line to the command history, skipping repeats.
func (m *Model) remember(line string) {
	line = strings.TrimSpace(line)
	if n := len(m.history); n > 0 && m.history[n-1] == line {
		return
	}
	m.history = append(m.history, line)
	if len(m.history) > 100 {
		m.history = m.history[1:]
	}
}

// runCommand runs a parsed command. A refused operation keeps the prompt
// open with the reason, like a typo would.
func (m *Model) runCommand(cmd command.Command, p *inputPrompt) (overlay, error) {
	switch cmd.Kind {
	case command.Remove:
		name := ""
		if r, ok := m.sess.Encounter().Row(cmd.Target); ok {
			name = r.Name()
		}
		m.remove(cmd.Target, name, combat.AskAboutEffects)
		return nil, nil
	case command.EndCombat:
		m.endCombat(!cmd.Clear)
		return nil, nil
	case command.Undo, command.Redo:
		m.undo(cmd.Kind == command.Redo)
		return nil, nil
	case command.Roll:
		if err := m.roll(cmd.Dice); err != nil {
			return p, err
		}
		return nil, nil
	case command.InitAll:
		return m.promptInitPass(), nil
	case command.Pick:
		pool := append([]combat.RowID(nil), cmd.PickPool...)
		m.rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		k := min(cmd.PickCount, len(pool))
		picks := pool[:k]
		names := make([]string, 0, k)
		enc := m.sess.Encounter()
		for _, id := range picks {
			if c, ok := enc.Combatant(id); ok {
				names = append(names, c.Name)
			}
		}
		if len(picks) > 0 {
			m.selected = picks[0]
			m.syncSelection()
		}
		m.info(fmt.Sprintf("🎲 Picked %s (of %d)", strings.Join(names, ", "), len(pool)))
		return nil, nil
	case command.Mark:
		out, err := m.sess.Mark(cmd.Text)
		if err != nil {
			return p, err
		}
		m.trackIO(out)
		if m.msg == "" {
			m.info("🔖 Marked: " + cmd.Text)
		}
		return nil, nil
	case command.Back:
		label, count, out, err := m.sess.Back(cmd.Text)
		if err != nil {
			return p, err
		}
		m.trackIO(out)
		if cur := m.sess.Encounter().Current; cur != 0 {
			m.selected = cur
		}
		m.syncSelection()
		if m.msg == "" {
			m.info(fmt.Sprintf("↶ Back to 🔖 %s (%s) · U redoes", label, plural(count, "change", "changes")))
		}
		return nil, nil
	case command.Marks:
		marks := m.sess.Marks()
		if len(marks) == 0 {
			m.info("No bookmarks")
		} else {
			m.info("🔖 " + strings.Join(marks, " · "))
		}
		return nil, nil
	}
	out, err := m.run(session.Op(cmd.Op))
	if err != nil {
		var me *combat.MoveEffectsError
		if errors.As(err, &me) {
			m.selected = cmd.Focus
			m.chain = m.askMoveEffects(me)
			m.syncSelection()
			return nil, nil
		}
		return p, err
	}
	if cmd.Kind == command.ReadyUsed && m.sess.Encounter().Rules().FixedAnchor && m.chain == nil {
		for _, ev := range out.Events {
			if ru, ok := ev.(combat.ReadiedUsed); ok && ru.TriggerID != 0 && ru.Trigger != "" {
				m.chain = m.askMoveBeforeTrigger(ru.TargetID, ru.TriggerID, ru.Target, ru.Trigger)
				break
			}
		}
	}
	switch {
	case m.notePassedTurn(out.Events):
	case cmd.Kind == command.Turn || hasTurnStarted(out.Events):
		m.selected = m.sess.Encounter().Current
		m.turnReminder()
	case cmd.Created != nil && *cmd.Created != 0:
		m.selected = *cmd.Created
	case cmd.Focus != 0:
		m.selected = cmd.Focus
	}
	if len(cmd.InitRolls) > 0 {
		if notice := command.FormatInitRolls(cmd.InitRollWho, cmd.InitRolls, out.Events); notice != "" {
			if m.msg == "" {
				m.info(notice)
			} else {
				m.msg = notice + " · " + m.msg
			}
		}
	}
	if cmd.AmountRoll != nil {
		m.showAmountRoll(cmd.AmountRoll)
	}
	if cmd.Notice != "" {
		if m.msg == "" {
			m.info(cmd.Notice)
		} else {
			m.msg += " · " + cmd.Notice
		}
	}
	m.syncSelection()
	return nil, nil
}

// --- help -------------------------------------------------------------------

var keyHelp = [][2]string{
	{"n", "next turn"},
	{"p", "previous turn (restores durations, not other edits)"},
	{"↑↓ / j k", "move the selection"},
	{"g / G", "first / last row"},
	{"/", "jump to a row by name"},
	{"a", "add a combatant, or a group: Goblin x4"},
	{"x", "remove the combatant / end the effect early"},
	{"d / h", "damage / heal (=N sets HP)"},
	{"t", "temp HP (N replaces, +N adds)"},
	{"D", "nonlethal damage (=N sets the total; rulesets that track it)"},
	{"M", "edit max HP"},
	{"P", "edit counters / resources (e.g. LA 3/3 reset)"},
	{"c / C", "add / remove a condition"},
	{"e", "new effect (source: the selected combatant)"},
	{"T", "change an effect's targets"},
	{"i / I", "edit initiative / quick pass over all combatants"},
	{"N / R", "edit the side note / rename row"},
	{"l", "write a log entry"},
	{"A", "add or cancel a round countdown timer or after-turn cue"},
	{"u / U", "undo / redo the last change (ctrl+r also redoes)"},
	{"r", "roll dice, e.g. 2d6+2+1d4; enter alone rolls the last again"},
	{":", "command bar (↑↓ history, tab completes)"},
	{"S / E", "start / end combat"},
	{"?", "this help"},
	{"q", "quit (state is autosaved; asks first if there is undo history or saving fails)"},
}

// helpLines is the help screen's content.
func helpLines() []string {
	lines := []string{styleTitle.Render(" Keys") + styleHint.Render(" act on the selected row; in a prompt, tab completes and esc cancels")}
	for _, k := range keyHelp {
		lines = append(lines, fmt.Sprintf("   %-10s %s", k[0], k[1]))
	}
	lines = append(lines, "", styleTitle.Render(" Commands")+styleHint.Render(" names match loosely (goblin 2, gob2, g2); TARGETS is a comma list"))
	for _, s := range command.Specs {
		lines = append(lines, "   "+s.Usage)
		detail := styleHint.Render("       " + s.Summary)
		if s.Example != "" {
			detail += styleHint.Render(" · e.g. ") + s.Example
		}
		lines = append(lines, detail)
	}
	return lines
}

// helpBody is the number of help lines that fit between the title and the
// hint line.
func (m *Model) helpBody() int { return max(1, m.height-2) }

// clampHelp keeps the help scroll position in range, e.g. after a resize.
func (m *Model) clampHelp() {
	m.helpOff = min(max(0, m.helpOff), max(0, len(helpLines())-m.helpBody()))
}

func (m *Model) updateHelp(k tea.KeyPressMsg) {
	limit := max(0, len(helpLines())-m.helpBody())
	switch k.String() {
	case "down", "j":
		m.helpOff++
	case "up", "k":
		m.helpOff--
	case "pgdown", "space", "f":
		m.helpOff += m.helpBody()
	case "pgup", "b":
		m.helpOff -= m.helpBody()
	case "home", "g":
		m.helpOff = 0
	case "end", "G":
		m.helpOff = limit
	default:
		m.help = false
		return
	}
	m.helpOff = max(0, min(m.helpOff, limit))
}

func (m *Model) renderHelp() string {
	lines := helpLines()
	body := m.helpBody()
	end := min(len(lines), m.helpOff+body)
	var b strings.Builder
	b.WriteString(styleTitle.Render(fit(" Help", m.width)) + "\n")
	for i := m.helpOff; i < m.helpOff+body; i++ {
		s := ""
		if i < end {
			s = lines[i]
		}
		b.WriteString(fit(s, m.width) + "\n")
	}
	hint := " any key closes"
	if len(lines) > body {
		hint = fmt.Sprintf(" ↑↓/jk scroll · lines %d–%d of %d · any other key closes", m.helpOff+1, end, len(lines))
	}
	b.WriteString(styleHint.Render(fit(hint, m.width)))
	return b.String()
}
