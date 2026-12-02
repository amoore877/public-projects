package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/command"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/dice"
)

// This file holds the editing hotkeys (milestone 4). Each one opens an
// overlay that asks for what it needs, then makes a single session.Apply
// call, so autosave and the log behave exactly as for turn changes.

// selectedCombatant returns the selected row's combatant, or warns and
// returns nil when the selection is empty or an effect row.
func (m *Model) selectedCombatant() *combat.Combatant {
	r, ok := m.sess.Encounter().Row(m.selected)
	switch {
	case !ok:
		m.warn("No combatant selected")
		return nil
	case r.Combatant == nil:
		m.warn("Select a combatant row")
		return nil
	}
	return r.Combatant
}

// --- damage, heal, temp HP, nonlethal, max HP -----------------------------

func (m *Model) rememberAmt(kind, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if m.amtHist == nil {
		m.amtHist = map[string][]string{}
	}
	h := m.amtHist[kind]
	if n := len(h); n > 0 && h[n-1] == line {
		return
	}
	h = append(h, line)
	if len(h) > 100 {
		h = h[1:]
	}
	m.amtHist[kind] = h
}

func (m *Model) promptHP(kind string) overlay {
	c := m.selectedCombatant()
	if c == nil {
		return nil
	}
	id, name := c.ID, c.Name
	p := &inputPrompt{help: "=N sets HP"}
	if kind != "M" {
		if m.amtHist == nil {
			m.amtHist = map[string][]string{}
		}
		h := m.amtHist[kind]
		p.history = &h
		p.histIdx = len(h)
	}
	switch kind {
	case "d":
		p.label = "Damage " + name + ":"
	case "h":
		p.label = "Heal " + name + ":"
	case "t":
		p.label = "Temp HP for " + name + ":"
		if c.TempHP > 0 {
			p.label = fmt.Sprintf("Temp HP for %s (has %d):", name, c.TempHP)
		}
		p.help = "N replaces · +N adds"
	case "D":
		if !m.sess.Encounter().Rules().Nonlethal {
			m.warn(fmt.Sprintf("The %s ruleset doesn't track nonlethal damage", m.sess.Encounter().Rules().Name))
			return nil
		}
		p.label = "Nonlethal damage to " + name + ":"
		if c.Nonlethal > 0 {
			p.label = fmt.Sprintf("Nonlethal damage to %s (has %d):", name, c.Nonlethal)
		}
		p.help = "=N sets the total"
	case "M":
		p.label = fmt.Sprintf("Max HP for %s (now %d):", name, c.MaxHP)
		p.help = "a lower max brings HP down; a higher one doesn't heal · ⏎ alone keeps it"
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		raw := strings.TrimSpace(text)
		if kind == "M" && raw == "" {
			m.info("Max HP unchanged")
			return nil, nil
		}
		set := kind != "t" && kind != "M" && strings.HasPrefix(raw, "=")
		// Setting HP (=N, =NL) and editing max HP (M) stay plain numbers (DD3).
		if kind == "M" || set {
			floor := 0
			switch {
			case set && kind != "D":
				floor = m.sess.Encounter().Rules().HPFloor
			case kind == "M":
				floor = 1
			}
			numText := raw
			if set {
				numText = numText[1:]
			}
			n, err := parseAmount(numText, floor)
			if err != nil {
				return p, err
			}
			_, err = m.run(func(e *combat.Encounter) ([]combat.Event, error) {
				switch {
				case kind == "D" && set:
					return e.SetNonlethal(id, n)
				case kind == "M":
					return e.SetMaxHP(id, n)
				default:
					return e.SetHP(id, n)
				}
			})
			if err != nil {
				return p, err
			}
			if kind != "M" {
				m.rememberAmt(kind, raw)
			}
			return nil, nil
		}

		// Amount prompts (d, h, t, D) accept numbers, dice, modifiers, and named parts (DD3, D49).
		if raw == "" {
			return p, errors.New("Enter a number or dice expression")
		}
		parsed, err := command.ParseAmountExpr(raw, kind == "t")
		if err != nil {
			return p, err
		}
		n := parsed.Value
		var amtRoll *command.AmountRoll
		if !parsed.Plain {
			res := parsed.Expr.Roll(m.rng)
			amt, parts, err := res.Amount(nil)
			if err != nil {
				return p, err
			}
			n = min(amt, combat.MaxAmount)
			verb := map[string]string{"d": "dmg", "h": "heal", "t": "temp", "D": "nl"}[kind]
			amtRoll = &command.AmountRoll{
				Verb:    verb,
				Adding:  parsed.Adding,
				Result:  res,
				Total:   amt,
				Base:    parts,
				Targets: []command.TargetApplied{{Name: name, Amount: n, Parts: parts}},
			}
		}
		_, err = m.run(func(e *combat.Encounter) ([]combat.Event, error) {
			switch {
			case kind == "D":
				return e.NonlethalDamage(id, n)
			case kind == "d":
				return e.Damage(id, n)
			case kind == "h":
				return e.Heal(id, n)
			case parsed.Adding:
				return e.AddTempHP(id, n)
			default:
				return e.SetTempHP(id, n)
			}
		})
		if err != nil {
			return p, err
		}
		m.rememberAmt(kind, raw)
		if amtRoll != nil {
			m.showAmountRoll(amtRoll)
		}
		return nil, nil
	}
	return p
}

// showAmountRoll displays a DD5 roll summary on the status line, keeping any
// existing warning (damage reminder or morale cue) ahead of the dice faces so
// narrow terminals cut faces first.
func (m *Model) showAmountRoll(ar *command.AmountRoll) {
	line := command.FormatAmountRoll(ar)
	if line == "" {
		return
	}
	if m.msg == "" {
		m.info(line)
		return
	}
	// Put alerts (reminders/morale) before the trailing faces breakdown.
	if i := strings.LastIndex(line, " · "); i >= 0 {
		m.msg = line[:i] + " · " + m.msg + line[i:]
		return
	}
	m.msg = line + " · " + m.msg
}

// parseAmount reads a whole number of at least floor: 0 for an amount, or
// the ruleset's HP floor for a set HP.
func parseAmount(s string, floor int) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("Enter a number")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < floor || strings.HasPrefix(s, "+") {
		return 0, fmt.Errorf("%q isn't a whole number of %d or more", s, floor)
	}
	return n, nil
}

// --- conditions -----------------------------------------------------------

func (m *Model) promptAddCondition() overlay {
	c := m.selectedCombatant()
	if c == nil {
		return nil
	}
	id, target := c.ID, c.Name
	var name string
	var rounds *int
	var endOfTurn bool
	var source combat.RowID

	note := &inputPrompt{help: "optional, e.g. DC 14 CON save ends"}
	note.submit = func(m *Model, text string) (overlay, error) {
		m.apply(func(e *combat.Encounter) ([]combat.Event, error) {
			_, evs, err := e.AddConditionEnd(id, name, rounds, endOfTurn, source, text)
			return evs, err
		})
		return nil, nil
	}

	dur := &inputPrompt{help: "rounds (e.g. 2 or 1e for end of turn); blank = until removed"}
	dur.submit = func(m *Model, text string) (overlay, error) {
		text = strings.TrimSpace(text)
		rounds = nil
		endOfTurn = false
		if text != "" {
			n, eot, err := combat.ParseDuration(text)
			if err != nil {
				return dur, err
			}
			rounds, endOfTurn = &n, eot
		}
		note.label = fmt.Sprintf("%s on %s · note:", name, target)
		return m.askConditionSource(id, target, rounds, &source, note), nil
	}

	pick := &inputPrompt{label: "Condition on " + target + ":", suggest: m.suggestConditions}
	pick.submit = func(m *Model, text string) (overlay, error) {
		text = strings.TrimSpace(text)
		if text == "" {
			return pick, errors.New("Type a condition name, or tab through the presets")
		}
		var ambiguous []string
		var custom bool
		name, ambiguous, custom = m.sess.Encounter().Rules().MatchCondition(text)
		if len(ambiguous) > 0 {
			return pick, combat.AmbiguousCondition(text, ambiguous)
		}
		dur.label = fmt.Sprintf("%s on %s · duration:", name, target)
		if !custom {
			return dur, nil
		}
		// A name matching no preset is likely a typo: confirm it (D91).
		return &choicePrompt{
			question: fmt.Sprintf("Add custom condition %q? (no preset matches)", name),
			choices: []choice{
				{key: "y", label: "add it", run: func(*Model) overlay { return dur }},
				{key: "n", label: "retype", run: func(*Model) overlay { return pick }},
			},
		}, nil
	}
	return pick
}

// askConditionSource asks whether a timed condition was caused by the
// creature whose turn it is (RS7, G8), then goes on to next. It asks only when
// that is a combatant other than the bearer; otherwise there is no source.
// Typing any other source is left to :cond … by SOURCE.
func (m *Model) askConditionSource(bearer combat.RowID, target string, rounds *int, source *combat.RowID, next overlay) overlay {
	*source = 0
	enc := m.sess.Encounter()
	holder, ok := enc.Combatant(enc.Current)
	if rounds == nil || enc.Status != combat.Active || !ok || holder.ID == bearer {
		return next
	}
	holderID := holder.ID
	return &choicePrompt{
		question: "counts down on whose turn?",
		enter:    "n",
		choices: []choice{
			{key: "s", label: holder.Name + " caused it", run: func(*Model) overlay { *source = holderID; return next }},
			{key: "n", label: target + "'s own", run: func(*Model) overlay { return next }},
		},
	}
}

// suggestConditions lists the ruleset's presets that start with text (all of
// them for an empty text), then any that contain it.
func (m *Model) suggestConditions(text string) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	var prefix, inner []string
	for _, c := range m.sess.Encounter().Rules().Conditions {
		lc := strings.ToLower(c)
		switch {
		case strings.HasPrefix(lc, text):
			prefix = append(prefix, c)
		case strings.Contains(lc, text):
			inner = append(inner, c)
		}
	}
	return append(prefix, inner...)
}

func (m *Model) promptRemoveCondition() overlay {
	c := m.selectedCombatant()
	if c == nil {
		return nil
	}
	if len(c.Conditions) == 0 {
		if len(m.sess.Encounter().LinkedEffects(c.ID)) > 0 {
			m.warn(c.Name + " has only effect conditions; end the effect or change its targets instead")
		} else {
			m.warn(c.Name + " has no conditions")
		}
		return nil
	}
	id, target := c.ID, c.Name
	conds := append([]*combat.Condition(nil), c.Conditions...)
	var names, listed []string
	for i, cond := range conds {
		names = append(names, cond.Name)
		listed = append(listed, fmt.Sprintf("%d %s", i+1, cond.Name))
	}
	p := &inputPrompt{
		label: "Remove from " + target + ":",
		help:  "name or number: " + strings.Join(listed, ", "),
		suggest: func(text string) []string {
			var out []string
			for _, n := range names {
				if strings.HasPrefix(strings.ToLower(n), strings.ToLower(strings.TrimSpace(text))) {
					out = append(out, n)
				}
			}
			return out
		},
	}
	if len(conds) == 1 {
		p.ed = newLineEdit(conds[0].Name)
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		text = strings.TrimSpace(text)
		var cond *combat.Condition
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(conds) {
			cond = conds[n-1]
		} else {
			for _, x := range conds {
				if strings.EqualFold(x.Name, text) {
					cond = x
					break
				}
			}
		}
		if cond == nil {
			return p, fmt.Errorf("%s has no condition %q", target, text)
		}
		condID := cond.ID
		m.apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.RemoveCondition(id, condID) })
		return nil, nil
	}
	return p
}

// --- initiative and notes -------------------------------------------------

func (m *Model) promptInitiative() overlay {
	r, ok := m.sess.Encounter().Row(m.selected)
	if !ok {
		m.warn("Nothing selected")
		return nil
	}
	id, name := r.ID(), r.Name()
	p := &inputPrompt{
		label: fmt.Sprintf("Initiative for %s (now %s):", name, r.Initiative()),
		help:  "decimals break ties (e.g. 15.2), or dice (e.g. d20+2) · ⏎ alone keeps it",
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		if strings.TrimSpace(text) == "" {
			m.info("Initiative unchanged")
			return nil, nil
		}
		v, rolled, err := command.ParseInitiativeRand(text, m.rng)
		if err != nil {
			return p, err
		}
		m.setInitiative(id, v, combat.AskToMoveEffects)
		if rolled != nil && m.chain == nil {
			notice := command.FormatInitRolls(name, []dice.Result{*rolled}, nil)
			if m.msg == "" {
				m.info(notice)
			} else {
				m.msg = notice + " · " + m.msg
			}
		}
		return nil, nil
	}
	return p
}

// promptInitPass walks every combatant in the table order at start of the
// pass, prompting only for initiative (QI1–QI4, D59–D61).
func (m *Model) promptInitPass() overlay {
	var ids []combat.RowID
	for _, r := range m.sess.Encounter().Order() {
		if r.Combatant != nil {
			ids = append(ids, r.ID())
		}
	}
	if len(ids) == 0 {
		m.warn("No combatants")
		return nil
	}
	changed := 0
	var rolledParts []string
	finish := func(m *Model) {
		if m.msg != "" {
			return
		}
		if len(rolledParts) > 0 && len(rolledParts) == changed {
			m.info("Rolled " + strings.Join(rolledParts, " · "))
		} else if changed > 0 {
			m.info("Updated " + plural(changed, "initiative", "initiatives"))
		}
	}
	var step func(idx int) overlay
	step = func(idx int) overlay {
		for idx < len(ids) {
			c, ok := m.sess.Encounter().Combatant(ids[idx])
			if !ok {
				idx++
				continue
			}
			id, name := c.ID, c.Name
			cur := c.Initiative
			m.selected = id
			m.syncSelection()
			p := &inputPrompt{
				label:    fmt.Sprintf("Initiative (%d/%d) %s (now %s):", idx+1, len(ids), name, cur),
				help:     "enter alone keeps " + cur.String() + " · decimals or dice (d20+2)",
				onCancel: finish,
			}
			p.submit = func(m *Model, text string) (overlay, error) {
				if strings.TrimSpace(text) == "" {
					return step(idx + 1), nil
				}
				v, rolled, err := command.ParseInitiativeRand(text, m.rng)
				if err != nil {
					return p, err
				}
				if v != cur {
					out, err := m.runMerged(func(e *combat.Encounter) ([]combat.Event, error) {
						return e.SetInitiativeDirect(id, v)
					}, changed > 0)
					if err != nil {
						return p, err
					}
					if len(out.Events) > 0 {
						changed++
						if rolled != nil {
							rolledParts = append(rolledParts, fmt.Sprintf("%s %d (%s)", name, rolled.Total, rolled.Breakdown()))
						}
					}
				} else if rolled != nil {
					rolledParts = append(rolledParts, fmt.Sprintf("%s %d (%s)", name, rolled.Total, rolled.Breakdown()))
				}
				return step(idx + 1), nil
			}
			return p
		}
		finish(m)
		return nil
	}
	return step(0)
}

// setInitiative changes a row's initiative. In a ruleset that pins effects
// to their counts, moving their source first asks whether they move too
// (D33): yes for a mistyped initiative, no for Delay or Ready.
func (m *Model) setInitiative(id combat.RowID, v combat.Initiative, move combat.SourceMove) {
	out, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return e.SetInitiative(id, v, move) })
	var me *combat.MoveEffectsError
	switch {
	case errors.As(err, &me):
		m.chain = m.askMoveEffects(me)
	case err != nil:
		m.fail(err)
	default:
		m.notePassedTurn(out.Events)
	}
	m.syncSelection()
}

// notePassedTurn reports an initiative edit that moved the turn holder past
// the next row (RS10): the turn passed on, and the selection follows it as
// it does for n (D22). It returns whether that happened.
func (m *Model) notePassedTurn(evs []combat.Event) bool {
	var moved string
	for _, ev := range evs {
		switch ev := ev.(type) {
		case combat.InitiativeChanged:
			if moved == "" {
				moved = ev.Name
			}
		case combat.TurnStarted:
			if moved == "" {
				return false // :next, :start
			}
			m.selected = ev.ID
			m.info(moved + " steps aside · turn passes to " + ev.Name)
			return true
		}
	}
	return false
}

func (m *Model) askMoveEffects(me *combat.MoveEffectsError) overlay {
	enc := m.sess.Encounter()
	name := ""
	if c, ok := enc.Combatant(me.Combatant); ok {
		name = c.Name
	}
	var fx []string
	for _, fid := range me.Effects {
		if f, ok := enc.Effect(fid); ok {
			fx = append(fx, f.Name)
		}
	}
	id, v := me.Combatant, me.To
	return &choicePrompt{
		question: fmt.Sprintf("%s is the source of %s: move them too?", name, strings.Join(fx, ", ")),
		choices: []choice{
			{key: "y", label: "move them (a correction)", run: func(m *Model) overlay { m.setInitiative(id, v, combat.MoveEffects); return nil }},
			{key: "n", label: "leave them (delay, ready)", run: func(m *Model) overlay { m.setInitiative(id, v, combat.LeaveEffects); return nil }},
		},
	}
}

func (m *Model) promptNote() overlay {
	r, ok := m.sess.Encounter().Row(m.selected)
	if !ok {
		m.warn("Nothing selected")
		return nil
	}
	id, note := r.ID(), ""
	if r.Combatant != nil {
		note = r.Combatant.Note
	} else {
		note = r.Effect.Note
	}
	p := &inputPrompt{label: "Note for " + r.Name() + ":", ed: newLineEdit(note), help: "blank clears it"}
	p.submit = func(m *Model, text string) (overlay, error) {
		m.apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.SetNote(id, text) })
		return nil, nil
	}
	return p
}

func (m *Model) promptRename() overlay {
	r, ok := m.sess.Encounter().Row(m.selected)
	if !ok {
		m.warn("Nothing selected")
		return nil
	}
	id := r.ID()
	p := &inputPrompt{label: "Rename " + r.Name() + " to:", help: "new name for this row · ⏎ alone keeps it"}
	p.submit = func(m *Model, text string) (overlay, error) {
		if strings.TrimSpace(text) == "" {
			m.info("Name unchanged")
			return nil, nil
		}
		if _, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return e.Rename(id, text) }); err != nil {
			return p, err
		}
		return nil, nil
	}
	return p
}

func (m *Model) promptResource() overlay {
	c := m.selectedCombatant()
	if c == nil {
		return nil
	}
	id, name := c.ID, c.Name
	existing := make([]string, len(c.Resources))
	for i, r := range c.Resources {
		existing[i] = r.Name
	}
	p := &inputPrompt{
		label: "Resource on " + name + ":",
		help:  "NAME CUR/MAX [reset] · NAME +N/-N · NAME rm",
		suggest: func(text string) []string {
			prefix := strings.ToLower(strings.TrimLeft(text, " "))
			var out []string
			for _, n := range existing {
				if strings.HasPrefix(strings.ToLower(n), prefix) {
					out = append(out, n+" ")
				}
			}
			return out
		},
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		words := strings.Fields(text)
		op, err := command.ParseResourceOp(id, words)
		if err != nil {
			return p, err
		}
		if _, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return op(e) }); err != nil {
			return p, err
		}
		return nil, nil
	}
	return p
}

func (m *Model) promptLog() overlay {
	p := &inputPrompt{label: "Log:", help: "a line for the combat log"}
	p.submit = func(m *Model, text string) (overlay, error) {
		if strings.TrimSpace(text) == "" {
			return p, errors.New("Type something to log, or esc to cancel")
		}
		m.apply(func(e *combat.Encounter) ([]combat.Event, error) { return e.LogNote(text) })
		return nil, nil
	}
	return p
}

func (m *Model) promptTimer() overlay {
	p := &inputPrompt{
		label: "Timer / cue:",
		help:  "N TEXT · rN TEXT · after each|pcs|npcs|WHO TEXT · rm NAME",
		suggest: func(text string) []string {
			lower := strings.ToLower(text)
			if !strings.HasPrefix(lower, "rm ") {
				return nil
			}
			prefix := strings.TrimSpace(lower[3:])
			enc := m.sess.Encounter()
			var out []string
			for _, t := range enc.Timers {
				if strings.HasPrefix(strings.ToLower(t.Name), prefix) {
					out = append(out, "rm "+t.Name)
				}
			}
			for _, c := range enc.Cues {
				if strings.HasPrefix(strings.ToLower(c.Name), prefix) {
					out = append(out, "rm "+c.Name)
				}
			}
			return out
		},
	}
	p.submit = func(m *Model, text string) (overlay, error) {
		words := strings.Fields(text)
		enc := m.sess.Encounter()
		var op command.Op
		var err error
		if len(words) > 0 && strings.EqualFold(words[0], "after") {
			op, err = command.ParseCueOp(enc, words)
		} else if len(words) >= 2 && strings.EqualFold(words[0], "rm") {
			op, err = command.ParseTimerOp(enc, words)
			if err != nil && strings.HasPrefix(err.Error(), "no timer matching ") {
				if cueOp, cueErr := command.ParseCueOp(enc, words); cueErr == nil {
					op, err = cueOp, nil
				} else if !strings.HasPrefix(cueErr.Error(), "no cue matching ") {
					err = cueErr
				}
			}
		} else {
			op, err = command.ParseTimerOp(enc, words)
		}
		if err != nil {
			return p, err
		}
		if _, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return op(e) }); err != nil {
			return p, err
		}
		return nil, nil
	}
	return p
}

// --- adding ---------------------------------------------------------------

// groupName matches "Goblin x4" / "Goblin ×4".
var groupName = regexp.MustCompile(`^(.+?)\s+[xX×]\s*(\d+)$`)

func (m *Model) promptAdd() overlay {
	var (
		name  string
		count int // 0 for a single combatant
		init  combat.Initiative
		inits []combat.Initiative
		rolls []dice.Result
		maxHP int
		hp    *int
		temp  int
		who   string // "Goblin ×4", for the step labels
	)

	finish := func(m *Model, kind combat.Kind) overlay {
		var added []combat.RowID
		spec := combat.CombatantSpec{Name: name, Kind: kind, Initiative: init, MaxHP: maxHP, HP: hp, TempHP: temp}
		out, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) {
			if count == 0 {
				id, evs, err := e.Add(spec)
				added = []combat.RowID{id}
				return evs, err
			}
			ids, evs, err := e.AddGroup(combat.GroupSpec{CombatantSpec: spec, Count: count, Initiatives: inits})
			added = ids
			return evs, err
		})
		if err != nil {
			m.fail(err)
			return nil
		}
		if len(added) > 0 {
			m.selected = added[0]
			m.syncSelection()
		}
		if len(rolls) > 0 && m.msg == "" {
			m.info(command.FormatInitRolls(who, rolls, out.Events))
		}
		return nil
	}

	kind := &choicePrompt{enter: "n", choices: []choice{
		{key: "n", label: "NPC", run: func(m *Model) overlay { return finish(m, combat.NPC) }},
		{key: "p", label: "PC", run: func(m *Model) overlay { return finish(m, combat.PC) }},
	}}

	hpStep := &inputPrompt{help: "max HP, or CURRENT/MAX; +N adds temp HP"}
	hpStep.submit = func(m *Model, text string) (overlay, error) {
		cur, mx, tmp, err := command.ParseHP(text, m.sess.Encounter().Rules().HPFloor)
		if err != nil {
			return hpStep, err
		}
		maxHP, hp, temp = mx, cur, tmp
		kind.question = "Add " + who + " · kind?"
		return kind, nil
	}

	initStep := &inputPrompt{}
	initStep.submit = func(m *Model, text string) (overlay, error) {
		var err error
		init, inits, rolls, err = command.ParseAddInitiativeRand(text, count, m.rng)
		if err != nil {
			return initStep, err
		}
		hpStep.label = "Add " + who + " · HP:"
		return hpStep, nil
	}

	nameStep := &inputPrompt{label: "Add — name:", help: "Goblin x4 adds a numbered group"}
	nameStep.submit = func(m *Model, text string) (overlay, error) {
		text = strings.TrimSpace(text)
		name, count = text, 0
		if g := groupName.FindStringSubmatch(text); g != nil {
			n, err := strconv.Atoi(g[2])
			if err != nil || n < 1 || n > 999 {
				return nameStep, errors.New("Group size must be 1–999")
			}
			name, count = strings.TrimSpace(g[1]), n
		}
		if name == "" {
			return nameStep, errors.New("Enter a name")
		}
		who = name
		if count > 0 {
			who = fmt.Sprintf("%s ×%d", name, count)
			initStep.help = fmt.Sprintf("whole number or dice (d20+2 [each]), or %d comma-separated values", count)
		} else {
			initStep.help = "decimals break ties (e.g. 15.2), or dice (e.g. d20+2)"
		}
		initStep.label = "Add " + who + " · initiative:"
		return initStep, nil
	}
	return nameStep
}

// --- removing and ending --------------------------------------------------

func (m *Model) promptRemove() overlay {
	r, ok := m.sess.Encounter().Row(m.selected)
	if !ok {
		m.warn("Nothing selected")
		return nil
	}
	id, name := r.ID(), r.Name()
	return confirm("Remove "+name+" from combat?", func(m *Model) { m.remove(id, name, combat.AskAboutEffects) })
}

func hasTurnStarted(evs []combat.Event) bool {
	for _, ev := range evs {
		if _, ok := ev.(combat.TurnStarted); ok {
			return true
		}
	}
	return false
}

// remove takes a combatant out; if it is the source of effects, it asks
// whether to keep or end them (R5) before changing anything.
func (m *Model) remove(id combat.RowID, name string, sourced combat.SourcedEffects) {
	out, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return e.Remove(id, sourced) })
	var nd *combat.NeedsDecisionError
	switch {
	case errors.As(err, &nd):
		var fx []string
		for _, fid := range nd.Effects {
			if f, ok := m.sess.Encounter().Effect(fid); ok {
				fx = append(fx, f.Name)
			}
		}
		ask := &choicePrompt{
			question: fmt.Sprintf("%s is the source of %s: keep or end?", name, strings.Join(fx, ", ")),
			choices: []choice{
				{key: "k", label: "keep (unsourced)", run: func(m *Model) overlay { m.remove(id, name, combat.KeepEffects); return nil }},
				{key: "e", label: "end them", run: func(m *Model) overlay { m.remove(id, name, combat.EndEffects); return nil }},
			},
		}
		if m.sess.Encounter().HasTied(nd.Effects) {
			ask.enter = "e" // a tied effect ends with its source unless kept (TE2)
			ask.question = fmt.Sprintf("%s is the source of %s: keep or end? (enter ends)", name, strings.Join(fx, ", "))
		}
		m.chain = ask
	case err != nil:
		m.fail(err)
	case hasTurnStarted(out.Events):
		m.selected = m.sess.Encounter().Current
		m.turnReminder()
	}
	m.syncSelection()
}

func (m *Model) promptEndCombat() overlay {
	enc := m.sess.Encounter()
	q := "End combat? The state file is archived and a new combat begins."
	if enc.Status == combat.Active {
		q = fmt.Sprintf("End combat after %s? The state file is archived.", plural(enc.Round, "round", "rounds"))
	}
	if enc.HasPCs() {
		return &choicePrompt{
			question: q,
			choices: []choice{
				{key: "k", label: "keep PCs", run: func(m *Model) overlay { m.endCombat(true); return nil }},
				{key: "c", label: "clear all", run: func(m *Model) overlay { m.endCombat(false); return nil }},
			},
		}
	}
	return confirm(q, func(m *Model) { m.endCombat(false) })
}

// endCombat ends the fight; the session archives the state file and a new
// combat begins in Setup (D13), optionally carrying PCs over (D55–D58).
func (m *Model) endCombat(keepPCs bool) {
	out, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) { return e.EndWith(keepPCs) })
	if err != nil {
		m.fail(err)
		return
	}
	m.selected, m.selIdx, m.offset = 0, 0, 0
	m.syncSelection()
	if m.msg == "" {
		n := len(m.sess.Encounter().Combatants)
		switch {
		case n > 0 && out.ArchivedTo != "":
			m.info(fmt.Sprintf("Combat ended · %s carried over · archived as %s", plural(n, "PC", "PCs"), out.ArchivedTo))
		case n > 0:
			m.info(fmt.Sprintf("Combat ended · %s carried over", plural(n, "PC", "PCs")))
		case out.ArchivedTo != "":
			m.info("Combat ended · archived as " + out.ArchivedTo)
		}
	}
}

// askEndTied asks, one effect at a time, whether to end the concentration
// effects a change broke the tie of (D79, TE3). Nothing ends unless the DM
// says so; esc keeps the rest.
func (m *Model) askEndTied(ties []combat.BrokenTie) overlay {
	for ; len(ties) > 0; ties = ties[1:] {
		fx, ok := m.sess.Encounter().Effect(ties[0].Effect)
		if !ok {
			continue
		}
		id, name, rest := fx.ID, fx.Name, ties[1:]
		return &choicePrompt{
			question: fmt.Sprintf("%s · end %s?", ties[0].Reason, name),
			choices: []choice{
				{key: "y", label: "end it", run: func(m *Model) overlay {
					if _, err := m.run(func(e *combat.Encounter) ([]combat.Event, error) {
						return e.EndEffect(id, "concentration broken")
					}); err != nil {
						m.fail(err)
					}
					return m.askEndTied(rest)
				}},
				{key: "n", label: "keep it", run: func(m *Model) overlay {
					m.info("Kept " + name)
					return m.askEndTied(rest)
				}},
			},
		}
	}
	return nil
}

// askMoveBeforeTrigger asks in 3.5e (FixedAnchor) whether to move a combatant
// who just used a readied action to just before its trigger (RA3, D86).
func (m *Model) askMoveBeforeTrigger(targetID, triggerID combat.RowID, targetName, triggerName string) overlay {
	v, ok := m.sess.Encounter().JustBefore(triggerID, targetID)
	if !ok {
		note := fmt.Sprintf("no initiative fits just before %s (tied, or no gap above it); move %s with i if needed", triggerName, targetName)
		if m.msg != "" {
			m.msg += " · " + note
		} else {
			m.info(strings.ToUpper(note[:1]) + note[1:])
		}
		return nil
	}
	return &choicePrompt{
		question: fmt.Sprintf("Move %s to just before %s (%s)?", targetName, triggerName, v),
		choices: []choice{
			{key: "y", label: "move", run: func(m *Model) overlay { m.setInitiative(targetID, v, combat.AskToMoveEffects); return nil }},
			{key: "n", label: "leave as is", run: func(*Model) overlay { return nil }},
		},
	}
}
