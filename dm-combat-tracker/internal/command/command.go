// Package command parses ":" command-bar input (D9) into combat operations.
// It only turns text into operations; the TUI runs them through the session
// exactly as it runs the hotkeys, so both input paths behave the same.
package command

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/dice"
)

// Op is one domain operation; it has the same shape as session.Op.
type Op func(*combat.Encounter) ([]combat.Event, error)

// Kind tells the UI about commands that need more than running Op.
type Kind int

const (
	Edit      Kind = iota // a plain change; run Op
	Turn                  // :next, :prev, :start: the selection follows the turn (D22)
	Remove                // :rm: run through the UI's remove flow, which asks about sourced effects
	EndCombat             // :endcombat: combat ends and the state file is archived
	Undo                  // :undo: take back the last change (UR1); no Op
	Redo                  // :redo: make the last undone change again (UR2); no Op
	Roll                  // :roll: roll Dice, or the last roll when nil (DR2); no Op, nothing changes (D45)
	InitAll               // :initall: start the quick initiative pass (QI1); no Op
	Pick                  // :pick: pick random combatants (PK1); no Op, nothing changes (D85)
	ReadyUsed             // :ready used: remove Readied, and in FixedAnchor offer move-before-trigger (RA3)
	Mark                  // :mark: bookmark current undo point and write log heading (BM1); no Op
	Back                  // :back: undo back to a bookmark (BM2); no Op
	Marks                 // :marks: list bookmarks on the status line (BM3); no Op
)

// Command is a parsed command.
type Command struct {
	Kind Kind
	Op   Op
	// Focus is the row to select afterwards (the first target), or zero.
	Focus combat.RowID
	// Target is the combatant to remove or mark ready-used, for Kind Remove / ReadyUsed.
	Target combat.RowID
	// Created, if set, holds the first row Op added once it has run (:add, :fx).
	Created *combat.RowID
	// Dice is the expression to roll, for Kind Roll; nil rolls the last one again.
	Dice *dice.Expr
	// Clear is true for `:endcombat clear`, which starts an empty Setup instead
	// of carrying PCs over (D57).
	Clear bool
	// PickPool and PickCount are the eligible targets and count for Kind Pick (PK1).
	PickPool  []combat.RowID
	PickCount int
	// Text is the label for Kind Mark or optional prefix for Kind Back (BM1–BM2).
	Text string
	// InitRolls holds any dice rolls made for initiative in :add or :init (RI3).
	InitRolls   []dice.Result
	InitRollWho string
	// AmountRoll holds a rolled/modified amount summary for :dmg/:heal/:temp/:nl (DD5).
	AmountRoll *AmountRoll
	// Notice is shown after the command runs, e.g. that :cond added a
	// custom condition (D91).
	Notice string
}

// TargetApplied records one target's final amount and per-part split (DD5).
type TargetApplied struct {
	Name   string
	Amount int
	Parts  []int
}

// AmountRoll holds a rolled or modified amount applied to one or more targets (DD3–DD5).
type AmountRoll struct {
	Verb    string // "dmg", "heal", "temp", "nl"
	Adding  bool   // true for +EXPR on temp HP
	Result  dice.Result
	Total   int             // base clamped amount before per-target modifiers
	Base    []int           // base clamped part values before per-target modifiers
	Targets []TargetApplied // per-target final amount and part breakdown
}

// FormatAmountRoll builds the DD5 status-line summary, with dice faces last so
// a narrow terminal cuts them first.
func FormatAmountRoll(a *AmountRoll) string {
	if a == nil || len(a.Targets) == 0 {
		return ""
	}
	hasNames := a.Result.Expr.HasNames()
	breakdown := a.Result.Breakdown()
	if len(a.Targets) == 1 {
		t := a.Targets[0]
		var action string
		switch {
		case a.Verb == "dmg":
			action = fmt.Sprintf("%s took %d damage", t.Name, t.Amount)
		case a.Verb == "heal":
			action = fmt.Sprintf("%s healed %d", t.Name, t.Amount)
		case a.Verb == "nl":
			action = fmt.Sprintf("%s took %d nonlethal", t.Name, t.Amount)
		case a.Adding:
			action = fmt.Sprintf("%s +%d temp HP", t.Name, t.Amount)
		default:
			action = fmt.Sprintf("%s temp HP %d", t.Name, t.Amount)
		}
		if hasNames {
			action += fmt.Sprintf(" (%s)", a.Result.PartsSummary(t.Parts))
		}
		return fmt.Sprintf("%s · %s = %d · %s", action, a.Result.Expr, a.Total, breakdown)
	}
	head := fmt.Sprintf("%s = %d", a.Result.Expr, a.Total)
	anyDiff := false
	perTarget := make([]string, len(a.Targets))
	for i, t := range a.Targets {
		s := fmt.Sprintf("%s %d", t.Name, t.Amount)
		if hasNames && !slices.Equal(t.Parts, a.Base) {
			anyDiff = true
			s += fmt.Sprintf(" (%s)", a.Result.PartsSummary(t.Parts))
		}
		perTarget[i] = s
	}
	if hasNames && !anyDiff {
		return fmt.Sprintf("%s · %s · %s · %s", head, a.Result.PartsSummary(a.Base), strings.Join(perTarget, ", "), breakdown)
	}
	return fmt.Sprintf("%s · %s · %s", head, strings.Join(perTarget, ", "), breakdown)
}

// Spec documents one command, for the help overlay.
type Spec struct {
	Usage   string
	Example string
	Summary string
}

// Specs lists every command in the order the help overlay shows them.
var Specs = []Spec{
	{":add NAME [xN] INIT [each] HP [pc|npc] [-- NOTE]", ":add Goblin x4 d20+2 each 7", "add a combatant or group; INIT accepts dice (each rolls per member); HP is MAX or CUR/MAX+TEMP"},
	{":rm TARGET", ":rm goblin 2", "remove a combatant"},
	{":dmg [TARGETS] AMOUNT", ":dmg g1,g2/2 2d6+3", "damage (temp HP first); AMOUNT takes dice, /N, *N, named parts, target mods"},
	{":heal [TARGETS] AMOUNT", ":heal thorin 2d4+2", "heal, up to max HP; AMOUNT takes dice and modifiers"},
	{":hp [TARGET] N", ":hp g2 3", "set HP directly"},
	{":temp [TARGETS] [+]AMOUNT", ":temp mira +1d6+2", "set temp HP; + adds to it; AMOUNT takes dice and modifiers"},
	{":nl [TARGETS] [=]AMOUNT", ":nl orc 1d8+2", "nonlethal damage; =N sets the total (rulesets that track it)"},
	{":maxhp [TARGET] N", ":maxhp orc 24", "set max HP; a lower max brings HP down"},
	{":cond TARGETS NAME [ROUNDS[e]] [by SOURCE] [-- NOTE]", ":cond g3 dazed 1e by mira", "add a condition (trailing e = end of turn; with a source counts on source's turn)"},
	{":uncond TARGET NAME", ":uncond g3 prone", "remove a condition"},
	{":ready TARGET [when TRIGGER] [-- NOTE] | used TARGET", ":ready thorin when g2 -- axe", "ready an action (cues on trigger's turn) or mark it used"},
	{":fx NAME [ROUNDS[e]] [conc|src] [from SOURCE] [at INIT] [on TARGETS]", ":fx Spirit Guardians 10 conc from mira on g1,g3", "start an effect (e = end of turn; conc/src = ends with its source)"},
	{":fxadd FX TARGETS", ":fxadd spirit g2", "add effect targets"},
	{":fxrm FX TARGETS", ":fxrm spirit g1", "remove effect targets"},
	{":end FX [-- REASON]", ":end spirit -- concentration broken", "end an effect early"},
	{":init TARGET VALUE|DICE", ":init g2 d20+2", "set or roll initiative"},
	{":initall", "", "quick initiative pass over every combatant"},
	{":note TARGET TEXT", ":note g1 fleeing", "set the side note (blank clears)"},
	{":rename TARGET NEWNAME", ":rename g2 Goblin Boss", "rename a combatant or effect"},
	{":res TARGET NAME VAL [reset]", ":res boss LA 3/3 reset", "set, adjust (+N/-N), or remove (rm) a counter/resource"},
	{":timer N|rN TEXT | rm NAME", ":timer 3 Bridge collapses", "add a round countdown (in N rounds or at round rN) or cancel one"},
	{":cue after each|pcs|npcs|WHO TEXT | rm NAME", ":cue after pcs Legendary action", "add or cancel an after-turn cue"},
	{":morale on|off", ":morale off", "turn the half-group morale cue on or off for this fight"},
	{":pick [WHO] [N]", ":pick pcs 2", "pick N random combatants (all, pcs, npcs, or list); changes nothing"},
	{":log TEXT", ":log Thorin shoves the goblin", "write a log entry"},
	{":mark TEXT  :back [TEXT]  :marks", ":mark Ambush sprung", "bookmark undo history, undo back to a bookmark, or list bookmarks"},
	{":ruleset NAME", ":ruleset 3.5e", "choose the game ruleset (5e, 3.5e or one from a file); only before combat starts"},
	{":next  :prev  :start  :endcombat [clear]", "", "turn controls; :endcombat keeps PCs unless clear is given"},
	{":undo  :redo", "", "take back the last change / make it again"},
	{":roll [DICE]", ":roll 2d6+2+1d4", "roll dice (d20 is 1d20); no dice rolls the last again. Changes nothing"},
}

// Verbs lists the command names, for completion.
var Verbs = []string{"add", "rm", "dmg", "heal", "hp", "temp", "nl", "maxhp", "cond", "uncond", "ready", "fx", "fxadd", "fxrm", "end", "init", "initall", "note", "rename", "res", "timer", "cue", "morale", "pick", "log", "mark", "back", "marks", "ruleset", "next", "prev", "start", "endcombat", "undo", "redo", "roll"}

var aliases = map[string]string{
	"remove": "rm", "damage": "dmg", "condition": "cond", "effect": "fx",
	"nonlethal": "nl", "max": "maxhp",
	"n": "next", "p": "prev", "previous": "prev",
	"d": "dmg", "h": "heal", "c": "cond", "t": "temp", // as the hotkeys (D96)
}

// Parse reads one command line (with or without the leading ":") against
// the current encounter, resolving names to rows.
func Parse(enc *combat.Encounter, line string) (Command, error) {
	return ParseRand(enc, line, nil)
}

// ParseRand is Parse with an explicit random source for rolled initiatives (D80).
// A nil rng uses a clock-seeded generator.
func ParseRand(enc *combat.Encounter, line string, rng *rand.Rand) (Command, error) {
	return ParseAt(enc, line, rng, 0)
}

// ParseAt is ParseRand for the command bar, which knows the selected row:
// an HP command given only an amount (:dmg 7) acts on it (D96).
func ParseAt(enc *combat.Encounter, line string, rng *rand.Rand, selected combat.RowID) (Command, error) {
	line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ":"))
	verb, rest := line, ""
	if i := strings.IndexFunc(line, unicode.IsSpace); i >= 0 {
		verb, rest = line[:i], line[i:]
	}
	verb = strings.ToLower(verb)
	if a, ok := aliases[verb]; ok {
		verb = a
	}
	rest = strings.TrimSpace(rest)
	words := strings.Fields(rest)

	switch verb {
	case "":
		return Command{}, errors.New("type a command, e.g. :dmg g1 7")
	case "next", "prev", "start", "undo", "redo", "initall", "marks":
		if rest != "" {
			return Command{}, fmt.Errorf(":%s takes no arguments", verb)
		}
		switch verb {
		case "undo":
			return Command{Kind: Undo}, nil
		case "redo":
			return Command{Kind: Redo}, nil
		case "initall":
			return Command{Kind: InitAll}, nil
		case "marks":
			return Command{Kind: Marks}, nil
		case "next":
			return Command{Kind: Turn, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.Next() }}, nil
		case "prev":
			return Command{Kind: Turn, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.Previous() }}, nil
		default:
			return Command{Kind: Turn, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.Start() }}, nil
		}
	case "endcombat":
		clear := false
		if rest != "" {
			if strings.EqualFold(rest, "clear") {
				clear = true
			} else {
				return Command{}, errors.New("usage: :endcombat [clear]")
			}
		}
		keepPCs := !clear
		return Command{Kind: EndCombat, Clear: clear, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.EndWith(keepPCs) }}, nil
	case "roll":
		if rest == "" {
			return Command{Kind: Roll}, nil
		}
		e, err := dice.Parse(rest)
		if err != nil {
			return Command{}, err
		}
		return Command{Kind: Roll, Dice: &e}, nil
	case "add":
		return parseAdd(enc, rest, rng)
	case "rm":
		id, err := resolve(enc, rest, combatantRow)
		if err != nil {
			return Command{}, err
		}
		return Command{Kind: Remove, Target: id}, nil
	case "dmg", "heal", "temp", "hp", "nl", "maxhp":
		if len(words) == 1 && isAmountWord(verb, words[0]) {
			if c, ok := enc.Combatant(selected); ok {
				words = append(strings.Fields(c.Name), words...)
			}
		}
		return parseHP(enc, verb, words, rng)
	case "cond":
		return parseCond(enc, rest)
	case "uncond":
		return parseUncond(enc, words)
	case "ready":
		return parseReady(enc, rest)
	case "fx":
		return parseFX(enc, words)
	case "fxadd", "fxrm":
		return parseFXTargets(enc, verb, words)
	case "end":
		text, reason, _ := strings.Cut(rest, "--")
		id, err := resolve(enc, text, effectRow)
		if err != nil {
			return Command{}, err
		}
		reason = strings.TrimSpace(reason)
		return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.EndEffect(id, reason) }}, nil
	case "init":
		if len(words) < 2 {
			return Command{}, errors.New("usage: :init TARGET VALUE|DICE")
		}
		v, rolled, err := ParseInitiativeRand(words[len(words)-1], rng)
		if err != nil {
			return Command{}, err
		}
		id, err := resolve(enc, strings.Join(words[:len(words)-1], " "), anyRow)
		if err != nil {
			return Command{}, err
		}
		cmd := Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) {
			return e.SetInitiative(id, v, combat.AskToMoveEffects)
		}}
		if rolled != nil {
			cmd.InitRolls = []dice.Result{*rolled}
			if r, ok := enc.Row(id); ok {
				cmd.InitRollWho = r.Name()
			}
		}
		return cmd, nil
	case "note":
		if len(words) == 0 {
			return Command{}, errors.New("usage: :note TARGET TEXT")
		}
		// The note may be empty (clears it), so try the whole line as a name too.
		ids, restWords, err := splitTarget(enc, words, anyRow, 0)
		if err != nil {
			return Command{}, err
		}
		if len(ids) != 1 {
			return Command{}, errors.New(":note takes one target")
		}
		id, note := ids[0], strings.Join(restWords, " ")
		return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.SetNote(id, note) }}, nil
	case "rename":
		if len(words) < 2 {
			return Command{}, errors.New("usage: :rename TARGET NEWNAME")
		}
		ids, restWords, err := splitTarget(enc, words, anyRow, 1)
		if err != nil {
			return Command{}, err
		}
		if len(ids) != 1 {
			return Command{}, errors.New(":rename takes one target")
		}
		id, name := ids[0], strings.Join(restWords, " ")
		return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.Rename(id, name) }}, nil
	case "res":
		if len(words) < 3 {
			return Command{}, errors.New("usage: :res TARGET NAME CUR/MAX|N|+N|-N|rm [reset]")
		}
		ids, restWords, err := splitTarget(enc, words, combatantRow, 2)
		if err != nil {
			return Command{}, err
		}
		if len(ids) != 1 {
			return Command{}, errors.New(":res takes one target")
		}
		op, err := ParseResourceOp(ids[0], restWords)
		if err != nil {
			return Command{}, err
		}
		return Command{Focus: ids[0], Op: op}, nil
	case "timer":
		op, err := ParseTimerOp(enc, words)
		if err != nil {
			return Command{}, err
		}
		return Command{Op: op}, nil
	case "cue":
		op, err := ParseCueOp(enc, words)
		if err != nil {
			return Command{}, err
		}
		return Command{Op: op}, nil
	case "morale":
		switch strings.ToLower(rest) {
		case "on":
			return Command{Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.SetMorale(true) }}, nil
		case "off":
			return Command{Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.SetMorale(false) }}, nil
		default:
			return Command{}, errors.New("usage: :morale on|off")
		}
	case "pick":
		return parsePick(enc, words, rest)
	case "mark":
		if rest == "" {
			return Command{}, errors.New("usage: :mark TEXT")
		}
		return Command{Kind: Mark, Text: rest}, nil
	case "back":
		return Command{Kind: Back, Text: rest}, nil
	case "log":
		if rest == "" {
			return Command{}, errors.New("usage: :log TEXT")
		}
		return Command{Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.LogNote(rest) }}, nil
	case "ruleset":
		if _, ok := combat.LookupRuleset(rest); !ok {
			return Command{}, fmt.Errorf("usage: :ruleset %s (now %s)", strings.Join(combat.RulesetNames(), "|"), enc.Rules().Name)
		}
		return Command{Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.SetRuleset(rest) }}, nil
	}
	return Command{}, fmt.Errorf("unknown command :%s (press ? for the list)", verb)
}

// each runs f for every id, concatenating the events. Targets and amounts
// are checked while parsing, so f doesn't fail part way through a list.
func each(ids []combat.RowID, f func(e *combat.Encounter, id combat.RowID) ([]combat.Event, error)) Op {
	return func(e *combat.Encounter) ([]combat.Event, error) {
		var out []combat.Event
		for _, id := range ids {
			evs, err := f(e, id)
			if err != nil {
				return out, err
			}
			out = append(out, evs...)
		}
		return out, nil
	}
}

// ParseResourceOp parses a resource expression ("NAME CUR/MAX [reset]",
// "NAME /MAX [reset]", "NAME N", "NAME +N|-N", or "NAME rm") into an Op on id.
// Shared by `:res` and the TUI `P` prompt (RP3).
func ParseResourceOp(id combat.RowID, words []string) (Op, error) {
	if len(words) < 2 {
		return nil, errors.New("enter NAME and CUR/MAX, N, +N/-N, or rm (e.g. LA 3/3 reset)")
	}
	reset := false
	if last := words[len(words)-1]; strings.EqualFold(last, "reset") || strings.EqualFold(last, "r") {
		if len(words) < 3 {
			return nil, errors.New("enter NAME and CUR/MAX before reset (e.g. LA 3/3 reset)")
		}
		reset = true
		words = words[:len(words)-1]
	}
	val := words[len(words)-1]
	name := strings.TrimSpace(strings.Join(words[:len(words)-1], " "))
	if name == "" {
		return nil, errors.New("resource name is required")
	}
	if strings.EqualFold(val, "rm") {
		if reset {
			return nil, errors.New("rm doesn't take reset")
		}
		return func(e *combat.Encounter) ([]combat.Event, error) { return e.RemoveResource(id, name) }, nil
	}
	if strings.Contains(val, "/") {
		curStr, maxStr, _ := strings.Cut(val, "/")
		maxV, err := strconv.Atoi(maxStr)
		if err != nil || maxV < 1 || strings.HasPrefix(maxStr, "+") {
			return nil, fmt.Errorf("%q isn't a valid CUR/MAX (max must be 1 or more)", val)
		}
		curV := maxV
		if curStr != "" {
			curV, err = strconv.Atoi(curStr)
			if err != nil || curV < 0 || strings.HasPrefix(curStr, "+") {
				return nil, fmt.Errorf("%q isn't a valid CUR/MAX", val)
			}
		}
		mv := maxV
		return func(e *combat.Encounter) ([]combat.Event, error) {
			return e.SetResource(id, name, curV, &mv, reset)
		}, nil
	}
	if reset {
		return nil, errors.New("turn reset requires a max (e.g. LA 3/3 reset)")
	}
	if strings.HasPrefix(val, "+") || strings.HasPrefix(val, "-") {
		delta, err := strconv.Atoi(val)
		if err != nil {
			return nil, fmt.Errorf("%q isn't a whole number adjustment", val)
		}
		return func(e *combat.Encounter) ([]combat.Event, error) {
			return e.AdjustResource(id, name, delta)
		}, nil
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%q isn't a valid counter value (use CUR/MAX, N, +N/-N, or rm)", val)
	}
	return func(e *combat.Encounter) ([]combat.Event, error) {
		return e.SetResourceCurrent(id, name, n)
	}, nil
}

// ParseTimerOp parses a timer expression ("N TEXT", "rN TEXT", "@N TEXT", or
// "rm NAME") into a combat Op. Shared by `:timer` and the TUI `A` prompt (RC3).
func ParseTimerOp(enc *combat.Encounter, words []string) (Op, error) {
	if len(words) < 2 {
		return nil, errors.New("usage: N TEXT (in N rds), rN TEXT (at round N), or rm NAME")
	}
	first := words[0]
	rest := strings.TrimSpace(strings.Join(words[1:], " "))
	if strings.EqualFold(first, "rm") {
		id, err := resolveTimer(enc, rest)
		if err != nil {
			return nil, err
		}
		return func(e *combat.Encounter) ([]combat.Event, error) { return e.RemoveTimer(id) }, nil
	}
	if strings.HasPrefix(strings.ToLower(first), "r") || strings.HasPrefix(first, "@") {
		r, err := strconv.Atoi(first[1:])
		if err != nil || r < 1 || strings.HasPrefix(first[1:], "+") {
			return nil, fmt.Errorf("%q isn't a round number (e.g. r4 Reinforcements)", first)
		}
		return func(e *combat.Encounter) ([]combat.Event, error) {
			_, evs, err := e.AddTimerAtRound(rest, r)
			return evs, err
		}, nil
	}
	n, err := strconv.Atoi(first)
	if err != nil || n < 1 || strings.HasPrefix(first, "+") {
		return nil, fmt.Errorf("%q isn't a number of rounds (1 or more, or rN for target round)", first)
	}
	return func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.AddTimer(rest, n)
		return evs, err
	}, nil
}

func resolveTimer(enc *combat.Encounter, query string) (combat.RowID, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0, errors.New("name the timer to cancel")
	}
	var exact, prefix []*combat.Timer
	for _, t := range enc.Timers {
		n := strings.ToLower(t.Name)
		if n == q {
			exact = append(exact, t)
		} else if strings.HasPrefix(n, q) {
			prefix = append(prefix, t)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = prefix
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("no timer matching %q", query)
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, t := range matches {
			names[i] = t.Name
		}
		return 0, fmt.Errorf("%q matches more than one timer: %s", query, strings.Join(names, ", "))
	}
	return matches[0].ID, nil
}

// ParsedAmount is either a plain non-negative whole number or a dice/modifier
// expression (DD3). When Plain is true, Value holds the integer directly.
type ParsedAmount struct {
	Plain  bool
	Value  int
	Adding bool
	Expr   dice.Expr
}

// ParseAmountExpr parses a damage, heal, temp HP, or nonlethal amount (DD3).
// Plain numbers (including large numbers up to combat.MaxAmount) return
// Plain=true; dice expressions, modifiers, brackets, and named parts return
// Plain=false with Expr populated. Leading '-' or '=' are refused; leading '+'
// is accepted only when allowAdd is true (temp HP).
func ParseAmountExpr(raw string, allowAdd bool) (ParsedAmount, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedAmount{}, errors.New("enter a number or dice expression (e.g. 2d6+3)")
	}
	adding := false
	text := s
	if strings.HasPrefix(text, "+") {
		if !allowAdd {
			return ParsedAmount{}, fmt.Errorf("%q isn't a whole number of 0 or more", s)
		}
		adding = true
		text = strings.TrimSpace(text[1:])
		if text == "" || strings.HasPrefix(text, "+") || strings.HasPrefix(text, "-") {
			return ParsedAmount{}, fmt.Errorf("%q isn't a whole number of 0 or more", s)
		}
	}
	if strings.HasPrefix(text, "-") || strings.HasPrefix(text, "=") {
		return ParsedAmount{}, fmt.Errorf("%q isn't a whole number of 0 or more", s)
	}
	if n, err := strconv.Atoi(text); err == nil && n >= 0 {
		return ParsedAmount{Plain: true, Value: n, Adding: adding}, nil
	}
	expr, err := dice.Parse(text)
	if err != nil {
		return ParsedAmount{}, err
	}
	if expr.IsPlainNumber() {
		v := expr.Parts[0].Sum.Terms[0].Node.(*dice.NumNode).Value
		return ParsedAmount{Plain: true, Value: v, Adding: adding}, nil
	}
	return ParsedAmount{Adding: adding, Expr: expr}, nil
}

// isAmountWord reports whether w reads as the amount for an HP verb, so a
// lone word can default its target to the selection (D96) while a lone
// target name still gets the usage message.
func isAmountWord(verb, w string) bool {
	switch verb {
	case "hp", "maxhp":
		_, err := strconv.Atoi(w)
		return err == nil
	case "nl":
		w = strings.TrimPrefix(w, "=")
	}
	_, err := ParseAmountExpr(w, verb == "temp")
	return err == nil
}

func parseHP(enc *combat.Encounter, verb string, words []string, rng *rand.Rand) (Command, error) {
	// The same words as the help (Specs); TARGETS defaults to the selected
	// row in the command bar (D96).
	usage := map[string]string{"temp": "[TARGETS] [+]AMOUNT", "nl": "[TARGETS] [=]AMOUNT", "hp": "[TARGET] N", "maxhp": "[TARGET] N"}[verb]
	if usage == "" {
		usage = "[TARGETS] AMOUNT"
	}
	if len(words) < 2 {
		return Command{}, fmt.Errorf("usage: :%s %s", verb, usage)
	}
	if verb == "nl" && !enc.Rules().Nonlethal {
		return Command{}, fmt.Errorf("%w (%s)", combat.ErrNoNonlethal, enc.Rules().Name)
	}
	// :hp, :maxhp, and :nl =N take plain numbers only (DD3).
	if verb == "hp" || verb == "maxhp" || (verb == "nl" && strings.HasPrefix(words[len(words)-1], "=")) {
		raw := words[len(words)-1]
		text := raw
		setting := verb == "nl" && strings.HasPrefix(text, "=")
		if setting {
			text = text[1:]
		}
		floor := 0
		switch verb {
		case "hp":
			floor = enc.Rules().HPFloor
		case "maxhp":
			floor = 1
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < floor || strings.HasPrefix(text, "+") {
			return Command{}, fmt.Errorf("%q isn't a whole number of %d or more", raw, floor)
		}
		ids, err := resolveList(enc, strings.Join(words[:len(words)-1], " "), combatantRow)
		if err != nil {
			return Command{}, err
		}
		if (verb == "hp" || verb == "maxhp") && len(ids) > 1 {
			return Command{}, fmt.Errorf(":%s takes one target", verb)
		}
		op := each(ids, func(e *combat.Encounter, id combat.RowID) ([]combat.Event, error) {
			switch verb {
			case "hp":
				return e.SetHP(id, n)
			case "maxhp":
				return e.SetMaxHP(id, n)
			default:
				return e.SetNonlethal(id, n)
			}
		})
		return Command{Focus: ids[0], Op: op}, nil
	}

	// :dmg, :heal, :temp, :nl accept dice, modifiers, named parts, and per-target mods (DD1–DD4).
	targets, amtWords, err := splitTargetAmounts(enc, words)
	if err != nil {
		return Command{}, err
	}
	amtText := strings.Join(amtWords, " ")
	parsed, err := ParseAmountExpr(amtText, verb == "temp")
	if err != nil {
		return Command{}, err
	}

	anyTargetMods := false
	for _, t := range targets {
		if len(t.Mods) > 0 {
			anyTargetMods = true
			break
		}
	}

	// Plain number without any per-target modifiers: quiet fast path (keeps existing behavior).
	if parsed.Plain && !anyTargetMods {
		ids := make([]combat.RowID, len(targets))
		for i, t := range targets {
			ids[i] = t.ID
		}
		n, adding := parsed.Value, parsed.Adding
		op := each(ids, func(e *combat.Encounter, id combat.RowID) ([]combat.Event, error) {
			return applyHPVerb(e, verb, adding, id, n)
		})
		return Command{Focus: ids[0], Op: op}, nil
	}

	expr := parsed.Expr
	if parsed.Plain {
		expr = dice.Expr{Parts: []dice.Part{{Sign: 1, Sum: &dice.SumNode{Terms: []dice.SignedTerm{{Sign: 1, Node: &dice.NumNode{Value: parsed.Value}}}}}}}
	}
	// Validate every target's modifiers before rolling or mutating anything (DD4, D28).
	for _, t := range targets {
		if err := expr.ValidateTargetMods(t.Mods); err != nil {
			return Command{}, err
		}
	}
	// Roll once and compute each target's clamped amount (DD3–DD4, D49).
	res := expr.Roll(ensureRand(rng))
	baseTotal, baseParts, err := res.Amount(nil)
	if err != nil {
		return Command{}, err
	}
	applied := make([]TargetApplied, len(targets))
	amounts := make([]int, len(targets))
	for i, t := range targets {
		amt, parts, err := res.Amount(t.Mods)
		if err != nil {
			return Command{}, err
		}
		amt = min(amt, combat.MaxAmount)
		amounts[i] = amt
		applied[i] = TargetApplied{Name: t.Name, Amount: amt, Parts: parts}
	}
	adding := parsed.Adding
	op := func(e *combat.Encounter) ([]combat.Event, error) {
		var out []combat.Event
		for i, t := range targets {
			evs, err := applyHPVerb(e, verb, adding, t.ID, amounts[i])
			if err != nil {
				return out, err
			}
			out = append(out, evs...)
		}
		return out, nil
	}
	return Command{
		Focus: targets[0].ID,
		Op:    op,
		AmountRoll: &AmountRoll{
			Verb:    verb,
			Adding:  adding,
			Result:  res,
			Total:   baseTotal,
			Base:    baseParts,
			Targets: applied,
		},
	}, nil
}

func applyHPVerb(e *combat.Encounter, verb string, adding bool, id combat.RowID, n int) ([]combat.Event, error) {
	switch {
	case verb == "dmg":
		return e.Damage(id, n)
	case verb == "heal":
		return e.Heal(id, n)
	case verb == "nl":
		return e.NonlethalDamage(id, n)
	case adding:
		return e.AddTempHP(id, n)
	default:
		return e.SetTempHP(id, n)
	}
}

func parseCond(enc *combat.Encounter, rest string) (Command, error) {
	head, note, _ := strings.Cut(rest, "--")
	words := strings.Fields(head)
	if len(words) < 2 {
		return Command{}, errors.New("usage: :cond TARGETS NAME [ROUNDS] [by SOURCE] [-- NOTE]")
	}
	ids, nameWords, err := splitTargetList(enc, words, combatantRow, 1)
	if err != nil {
		return Command{}, err
	}
	spec, err := condSpec(enc, nameWords, note)
	if err != nil {
		return Command{}, err
	}
	op := each(ids, func(e *combat.Encounter, id combat.RowID) ([]combat.Event, error) {
		_, evs, err := e.AddConditionEnd(id, spec.Name, spec.Rounds, spec.EndOfTurn, spec.Source, spec.Note)
		return evs, err
	})
	cmd := Command{Focus: ids[0], Op: op}
	if spec.Custom {
		cmd.Notice = fmt.Sprintf("%q is a custom condition (no preset matches) · u undoes", spec.Name)
	}
	return cmd, nil
}

// CondSpec is a condition as typed after :cond's targets (or in the c
// prompt, D93): NAME [ROUNDS] [by SOURCE] [-- NOTE].
type CondSpec struct {
	Name      string
	Rounds    *int // nil for until removed
	EndOfTurn bool
	Source    combat.RowID // 0 unless "by SOURCE" was typed
	Note      string
	Custom    bool // no preset matched (D91)
}

// ParseCondSpec reads NAME [ROUNDS] [by SOURCE] [-- NOTE] (D93).
func ParseCondSpec(enc *combat.Encounter, text string) (CondSpec, error) {
	head, note, _ := strings.Cut(text, "--")
	words := strings.Fields(head)
	if len(words) == 0 {
		return CondSpec{}, errors.New("type a condition name, or tab through the presets")
	}
	return condSpec(enc, words, note)
}

func condSpec(enc *combat.Encounter, nameWords []string, note string) (CondSpec, error) {
	spec := CondSpec{Note: strings.TrimSpace(note)}
	var err error
	for k := len(nameWords) - 2; k >= 1; k-- {
		if strings.EqualFold(nameWords[k], "by") {
			if spec.Source, err = resolve(enc, strings.Join(nameWords[k+1:], " "), combatantRow); err != nil {
				return CondSpec{}, fmt.Errorf("source: %w", err)
			}
			nameWords = nameWords[:k]
			break
		}
	}
	if len(nameWords) > 1 {
		last := nameWords[len(nameWords)-1]
		if n, eot, err := combat.ParseDuration(last); err == nil {
			spec.Rounds, spec.EndOfTurn, nameWords = &n, eot, nameWords[:len(nameWords)-1]
		} else if _, err := strconv.Atoi(trimOneE(last)); err == nil {
			return CondSpec{}, errors.New("duration must be at least 1 round")
		}
	}
	typed := strings.Join(nameWords, " ")
	name, ambiguous, custom := enc.Rules().MatchCondition(typed)
	if len(ambiguous) > 0 {
		return CondSpec{}, combat.AmbiguousCondition(typed, ambiguous)
	}
	spec.Name, spec.Custom = name, custom
	return spec, nil
}

func parseUncond(enc *combat.Encounter, words []string) (Command, error) {
	if len(words) < 2 {
		return Command{}, errors.New("usage: :uncond TARGET NAME")
	}
	// Try each split, longest target first, keeping the first that has the condition.
	var lastErr error
	noCond := false
	for k := len(words) - 1; k >= 1; k-- {
		id, err := resolve(enc, strings.Join(words[:k], " "), combatantRow)
		if err != nil {
			if lastErr == nil || (k == 1 && !noCond) {
				lastErr = err
			}
			continue
		}
		c, _ := enc.Combatant(id)
		name := strings.Join(words[k:], " ")
		cond, ok := c.FindCondition(name)
		if !ok {
			lastErr, noCond = fmt.Errorf("%s has no condition %q", c.Name, name), true
			continue
		}
		condID := cond.ID
		return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) { return e.RemoveCondition(id, condID) }}, nil
	}
	return Command{}, lastErr
}

// ParseTie reads the word after an effect's duration that ties it to its
// source (D79): "conc" for concentration, "src" to end with the source.
func ParseTie(word string) (combat.Tie, bool) {
	switch strings.ToLower(word) {
	case "conc":
		return combat.TieConc, true
	case "src":
		return combat.TieSource, true
	}
	return combat.TieNone, false
}

func parseFX(enc *combat.Encounter, words []string) (Command, error) {
	// Spell names can contain the keywords ("Protection from Evil and Good"),
	// so if splitting at the first keywords fails, read the earliest ones as
	// part of the name and try again, keeping the first error if none works.
	var firstErr error
	for literal := 0; literal <= len(words); literal++ {
		cmd, err, more := parseFXSplit(enc, words, literal)
		if err == nil {
			return cmd, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		if !more {
			break
		}
	}
	return Command{}, firstErr
}

// parseFXSplit parses :fx with the first literal keyword words read as part
// of the effect name. more reports whether a further keyword word exists.
func parseFXSplit(enc *combat.Encounter, words []string, literal int) (_ Command, _ error, more bool) {
	usage := errors.New("usage: :fx NAME [ROUNDS] [conc|src] [from SOURCE] [at INIT] [on TARGETS]")
	// Split at the keywords; the name is everything before the first one.
	parts := map[string][]string{}
	cur := "name"
	keywords, totalKW := 0, 0
	for _, w := range words {
		switch strings.ToLower(w) {
		case "from", "at", "on":
			totalKW++
		}
	}
	for _, w := range words {
		switch lw := strings.ToLower(w); lw {
		case "from", "at", "on":
			keywords++
			if keywords <= literal && cur == "name" {
				break
			}
			if _, seen := parts[lw]; !seen && cur != lw {
				cur = lw
				parts[cur] = []string{}
				continue
			}
		}
		parts[cur] = append(parts[cur], w)
	}
	nameWords := parts["name"]
	if len(nameWords) == 0 {
		return Command{}, usage, false
	}
	spec := combat.EffectSpec{}
	if len(nameWords) > 1 {
		if tie, ok := ParseTie(nameWords[len(nameWords)-1]); ok {
			spec.Tie, nameWords = tie, nameWords[:len(nameWords)-1]
		}
	}
	if len(nameWords) > 1 {
		last := nameWords[len(nameWords)-1]
		if n, eot, err := combat.ParseDuration(last); err == nil {
			spec.Rounds, spec.EndOfTurn, nameWords = &n, eot, nameWords[:len(nameWords)-1]
		} else if _, err := strconv.Atoi(trimOneE(last)); err == nil {
			return Command{}, errors.New("duration must be at least 1 round"), totalKW > literal
		}
	}
	spec.Name = strings.Join(nameWords, " ")
	if src, ok := parts["from"]; ok {
		id, err := resolve(enc, strings.Join(src, " "), combatantRow)
		if err != nil {
			return Command{}, fmt.Errorf("source: %w", err), totalKW > literal
		}
		spec.SourceID = id
	}
	if at, ok := parts["at"]; ok {
		v, err := combat.ParseInitiative(strings.Join(at, ""))
		if err != nil {
			return Command{}, err, totalKW > literal
		}
		spec.Initiative = &v
	}
	if spec.Tie != combat.TieNone && spec.SourceID == 0 {
		return Command{}, errors.New("a conc or src effect needs a source (from NAME)"), totalKW > literal
	}
	if spec.SourceID == 0 && spec.Initiative == nil {
		return Command{}, errors.New("an effect needs a source (from NAME) or an initiative (at N)"), totalKW > literal
	}
	if on, ok := parts["on"]; ok {
		ids, err := resolveList(enc, strings.Join(on, " "), combatantRow)
		if err != nil {
			return Command{}, err, totalKW > literal
		}
		spec.Targets = ids
	}
	created := new(combat.RowID)
	return Command{Created: created, Op: func(e *combat.Encounter) ([]combat.Event, error) {
		id, evs, err := e.AddEffect(spec)
		*created = id
		return evs, err
	}}, nil, false
}

func parseFXTargets(enc *combat.Encounter, verb string, words []string) (Command, error) {
	if len(words) < 2 {
		return Command{}, fmt.Errorf("usage: :%s FX TARGETS", verb)
	}
	fx, rest, err := splitTarget(enc, words, effectRow, 1)
	if err != nil {
		return Command{}, err
	}
	if len(fx) != 1 {
		return Command{}, fmt.Errorf(":%s takes one effect", verb)
	}
	ids, err := resolveList(enc, strings.Join(rest, " "), combatantRow)
	if err != nil {
		return Command{}, err
	}
	id := fx[0]
	return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) {
		if verb == "fxadd" {
			return e.AddTargets(id, ids)
		}
		return e.RemoveTargets(id, ids)
	}}, nil
}

// groupToken matches a group size such as "x4" or "×4".
var groupToken = regexp.MustCompile(`^[xX×](\d+)$`)

func parseAdd(enc *combat.Encounter, rest string, rng *rand.Rand) (Command, error) {
	usage := errors.New("usage: :add NAME [xN] INIT [each] HP [pc|npc] [-- NOTE]")
	head, note, _ := strings.Cut(rest, "--")
	words := strings.Fields(head)
	kind := combat.NPC
	if n := len(words); n > 0 {
		switch strings.ToLower(words[n-1]) {
		case "pc":
			kind, words = combat.PC, words[:n-1]
		case "npc":
			words = words[:n-1]
		}
	}
	if len(words) < 3 {
		return Command{}, usage
	}
	hpText := strings.TrimSuffix(strings.ToLower(words[len(words)-1]), "hp")
	beforeHP := words[:len(words)-1]
	initStart := len(beforeHP) - 1
	initText := ""
	if initStart >= 1 && strings.EqualFold(beforeHP[initStart], "each") {
		initStart--
		if initStart == 0 {
			return Command{}, usage
		}
		initText = beforeHP[initStart] + " each"
	} else {
		for initStart > 0 && (strings.HasPrefix(beforeHP[initStart], ",") || strings.HasSuffix(beforeHP[initStart-1], ",")) {
			initStart--
		}
		if initStart == 0 {
			return Command{}, usage
		}
		initText = strings.Join(beforeHP[initStart:], "")
	}
	nameWords := beforeHP[:initStart]

	count := 0
	if g := groupToken.FindStringSubmatch(nameWords[len(nameWords)-1]); g != nil && len(nameWords) > 1 {
		count, _ = strconv.Atoi(g[1])
		if count < 1 || count > 999 {
			return Command{}, errors.New("group size must be 1–999")
		}
		nameWords = nameWords[:len(nameWords)-1]
	}
	name := strings.Join(nameWords, " ")

	cur, maxHP, temp, err := ParseHP(hpText, enc.Rules().HPFloor)
	if err != nil {
		return Command{}, err
	}
	init, inits, rolls, err := ParseAddInitiativeRand(initText, count, rng)
	if err != nil {
		return Command{}, err
	}
	spec := combat.CombatantSpec{Name: name, Kind: kind, Initiative: init, MaxHP: maxHP, HP: cur, TempHP: temp, Note: strings.TrimSpace(note)}
	created := new(combat.RowID)
	cmd := Command{Created: created, InitRolls: rolls, Op: func(e *combat.Encounter) ([]combat.Event, error) {
		if count == 0 {
			id, evs, err := e.Add(spec)
			*created = id
			return evs, err
		}
		ids, evs, err := e.AddGroup(combat.GroupSpec{CombatantSpec: spec, Count: count, Initiatives: inits})
		if len(ids) > 0 {
			*created = ids[0]
		}
		return evs, err
	}}
	if len(rolls) == 1 {
		if count > 0 {
			cmd.InitRollWho = fmt.Sprintf("%s ×%d", name, count)
		} else {
			cmd.InitRollWho = name
		}
	}
	return cmd, nil
}

func ensureRand(rng *rand.Rand) *rand.Rand {
	if rng != nil {
		return rng
	}
	n := uint64(time.Now().UnixNano())
	return rand.New(rand.NewPCG(n, n>>1|1))
}

// ParseInitiativeRand reads one initiative, rolling a dice expression when
// text contains 'd' or 'D' (RI1, D80).
func ParseInitiativeRand(text string, rng *rand.Rand) (combat.Initiative, *dice.Result, error) {
	s := strings.TrimSpace(text)
	if strings.ContainsAny(s, "dD") {
		expr, err := dice.Parse(s)
		if err != nil {
			return 0, nil, err
		}
		res := expr.Roll(ensureRand(rng))
		return combat.InitiativeFromInt(res.Total), &res, nil
	}
	v, err := combat.ParseInitiative(s)
	return v, nil, err
}

// ParseAddInitiative reads one initiative, or for a group (count > 0) either
// one whole number to share with auto-filled decimals or one value per
// member, comma-separated (D25).
func ParseAddInitiative(text string, count int) (combat.Initiative, []combat.Initiative, error) {
	v, inits, _, err := ParseAddInitiativeRand(text, count, nil)
	return v, inits, err
}

// ParseAddInitiativeRand is ParseAddInitiative with dice rolling (RI1–RI2, D80).
// A dice expression rolls once to share across a group; a trailing "each" rolls
// once per member.
func ParseAddInitiativeRand(text string, count int, rng *rand.Rand) (combat.Initiative, []combat.Initiative, []dice.Result, error) {
	s := strings.TrimSpace(text)
	fields := strings.Fields(s)
	if len(fields) >= 1 && strings.EqualFold(fields[len(fields)-1], "each") {
		if count == 0 {
			return 0, nil, nil, errors.New("each is only for groups (e.g. Goblin x4 d20+2 each 7)")
		}
		exprText := strings.TrimSpace(strings.Join(fields[:len(fields)-1], " "))
		if !strings.ContainsAny(exprText, "dD") {
			return 0, nil, nil, errors.New("each needs a dice roll (e.g. d20+2 each)")
		}
		expr, err := dice.Parse(exprText)
		if err != nil {
			return 0, nil, nil, err
		}
		r := ensureRand(rng)
		inits := make([]combat.Initiative, count)
		rolls := make([]dice.Result, count)
		for i := range count {
			res := expr.Roll(r)
			inits[i] = combat.InitiativeFromInt(res.Total)
			rolls[i] = res
		}
		return inits[0], inits, rolls, nil
	}
	if !strings.Contains(s, ",") && strings.ContainsAny(s, "dD") {
		expr, err := dice.Parse(s)
		if err != nil {
			return 0, nil, nil, err
		}
		res := expr.Roll(ensureRand(rng))
		v := combat.InitiativeFromInt(res.Total)
		if count > 0 {
			if _, err := combat.GroupFill(v, count); err != nil {
				return 0, nil, nil, err
			}
		}
		return v, nil, []dice.Result{res}, nil
	}
	parts := strings.Split(s, ",")
	if count == 0 || len(parts) == 1 {
		v, err := combat.ParseInitiative(s)
		if err != nil {
			return 0, nil, nil, err
		}
		if count > 0 {
			if _, err := combat.GroupFill(v, count); err != nil {
				return 0, nil, nil, errors.New("a shared group initiative must be a whole number; or give one value per member, separated by commas")
			}
		}
		return v, nil, nil, nil
	}
	if len(parts) != count {
		return 0, nil, nil, fmt.Errorf("need %d initiatives, got %d", count, len(parts))
	}
	out := make([]combat.Initiative, count)
	for i, p := range parts {
		v, err := combat.ParseInitiative(p)
		if err != nil {
			return 0, nil, nil, err
		}
		out[i] = v
	}
	return out[0], out, nil, nil
}

// FormatInitRolls builds the status-line notice for rolled initiatives (RI3, D81).
func FormatInitRolls(who string, rolls []dice.Result, evs []combat.Event) string {
	if len(rolls) == 0 {
		return ""
	}
	if len(rolls) == 1 {
		r := rolls[0]
		return fmt.Sprintf("%s rolled %d (%s: %s)", who, r.Total, r.Expr, r.Breakdown())
	}
	var names []string
	for _, ev := range evs {
		if a, ok := ev.(combat.CombatantAdded); ok {
			names = append(names, a.Name)
		}
	}
	parts := make([]string, len(rolls))
	faces := make([]string, len(rolls))
	for i, r := range rolls {
		name := fmt.Sprintf("#%d", i+1)
		if i < len(names) {
			name = names[i]
		}
		parts[i] = fmt.Sprintf("%s %d", name, r.Total)
		faces[i] = r.Breakdown()
	}
	return fmt.Sprintf("%s (%s: %s)", strings.Join(parts, " · "), rolls[0].Expr, strings.Join(faces, ", "))
}

// ParseCueOp parses a cue expression ("after each|pcs|npcs|WHO TEXT" or
// "rm NAME") into a combat Op. Shared by `:cue` and the TUI `A` prompt (CU1, CU3).
func ParseCueOp(enc *combat.Encounter, words []string) (Op, error) {
	usage := errors.New("usage: after each|pcs|npcs|WHO TEXT, or rm NAME")
	if len(words) < 2 {
		return nil, usage
	}
	if strings.EqualFold(words[0], "rm") {
		id, err := ResolveCue(enc, strings.Join(words[1:], " "))
		if err != nil {
			return nil, err
		}
		return func(e *combat.Encounter) ([]combat.Event, error) { return e.RemoveCue(id) }, nil
	}
	if !strings.EqualFold(words[0], "after") {
		return nil, usage
	}
	args := words[1:]
	if len(args) < 2 {
		return nil, usage
	}
	var after, name string
	switch strings.ToLower(args[0]) {
	case "each", "pcs", "npcs":
		after = strings.ToLower(args[0])
		name = strings.TrimSpace(strings.Join(args[1:], " "))
	default:
		ids, restWords, err := splitTarget(enc, args, combatantRow, 1)
		if err != nil {
			return nil, err
		}
		if len(ids) != 1 {
			return nil, errors.New("cue after takes one combatant")
		}
		after = combat.CueAfterCombatant(ids[0])
		name = strings.TrimSpace(strings.Join(restWords, " "))
	}
	if name == "" {
		return nil, errors.New("cue text is required")
	}
	return func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.AddCue(name, after)
		return evs, err
	}, nil
}

// ResolveCue matches a cue by exact name or unique prefix (case-insensitive).
func ResolveCue(enc *combat.Encounter, query string) (combat.RowID, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0, errors.New("name the cue to cancel")
	}
	var exact, prefix []*combat.Cue
	for _, c := range enc.Cues {
		n := strings.ToLower(c.Name)
		if n == q {
			exact = append(exact, c)
		} else if strings.HasPrefix(n, q) {
			prefix = append(prefix, c)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = prefix
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("no cue matching %q", query)
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, c := range matches {
			names[i] = c.Name
		}
		return 0, fmt.Errorf("%q matches more than one cue: %s", query, strings.Join(names, ", "))
	}
	return matches[0].ID, nil
}

func parsePick(enc *combat.Encounter, words []string, rest string) (Command, error) {
	count := 1
	var candidates []combat.RowID
	collect := func(filter func(*combat.Combatant) bool) {
		for _, r := range enc.Order() {
			if r.Combatant != nil && filter(r.Combatant) {
				candidates = append(candidates, r.Combatant.ID)
			}
		}
	}
	switch len(words) {
	case 0:
		collect(func(*combat.Combatant) bool { return true })
	case 1:
		switch strings.ToLower(words[0]) {
		case "all":
			collect(func(*combat.Combatant) bool { return true })
		case "pcs":
			collect(func(c *combat.Combatant) bool { return c.Kind == combat.PC })
		case "npcs":
			collect(func(c *combat.Combatant) bool { return c.Kind == combat.NPC })
		default:
			if n, err := strconv.Atoi(words[0]); err == nil && !strings.HasPrefix(words[0], "+") {
				if n < 1 {
					return Command{}, errors.New("pick count must be at least 1")
				}
				count = n
				collect(func(*combat.Combatant) bool { return true })
			} else {
				ids, err := resolveList(enc, words[0], combatantRow)
				if err != nil {
					return Command{}, err
				}
				candidates = ids
			}
		}
	default:
		switch strings.ToLower(words[0]) {
		case "all", "pcs", "npcs":
			if len(words) != 2 {
				return Command{}, errors.New("usage: :pick [all|pcs|npcs|TARGETS] [N]")
			}
			n, err := strconv.Atoi(words[1])
			if err != nil || n < 1 || strings.HasPrefix(words[1], "+") {
				return Command{}, fmt.Errorf("%q isn't a pick count of 1 or more", words[1])
			}
			count = n
			switch strings.ToLower(words[0]) {
			case "all":
				collect(func(*combat.Combatant) bool { return true })
			case "pcs":
				collect(func(c *combat.Combatant) bool { return c.Kind == combat.PC })
			case "npcs":
				collect(func(c *combat.Combatant) bool { return c.Kind == combat.NPC })
			}
		default:
			// Try resolving the whole string first (e.g. ":pick goblin 2"),
			// otherwise read a trailing number as N (e.g. ":pick g1,g2 2").
			if ids, err := resolveList(enc, rest, combatantRow); err == nil {
				candidates = ids
			} else if n, numErr := strconv.Atoi(words[len(words)-1]); numErr == nil && !strings.HasPrefix(words[len(words)-1], "+") {
				if n < 1 {
					return Command{}, errors.New("pick count must be at least 1")
				}
				ids, err := resolveList(enc, strings.Join(words[:len(words)-1], " "), combatantRow)
				if err != nil {
					return Command{}, err
				}
				candidates, count = ids, n
			} else {
				return Command{}, err
			}
		}
	}
	var pool []combat.RowID
	for _, id := range candidates {
		c, ok := enc.Combatant(id)
		if !ok {
			continue
		}
		if st := enc.HealthState(c); st != nil && strings.EqualFold(st.Name, "dead") {
			continue
		}
		pool = append(pool, id)
	}
	if len(pool) == 0 {
		return Command{}, errors.New("no eligible combatants to pick from")
	}
	return Command{Kind: Pick, PickPool: pool, PickCount: count}, nil
}

func parseReady(enc *combat.Encounter, rest string) (Command, error) {
	usage := errors.New("usage: :ready TARGET [when TRIGGER] [-- NOTE] | :ready used TARGET")
	head, note, _ := strings.Cut(rest, "--")
	note = strings.TrimSpace(note)
	words := strings.Fields(head)
	if len(words) == 0 {
		return Command{}, usage
	}
	if strings.EqualFold(words[0], "used") {
		if len(words) < 2 || note != "" {
			return Command{}, errors.New("usage: :ready used TARGET")
		}
		id, err := resolve(enc, strings.Join(words[1:], " "), combatantRow)
		if err != nil {
			return Command{}, err
		}
		return Command{Kind: ReadyUsed, Focus: id, Target: id, Op: func(e *combat.Encounter) ([]combat.Event, error) {
			return e.UseReadied(id)
		}}, nil
	}
	whenIdx := -1
	for i, w := range words {
		if strings.EqualFold(w, "when") {
			whenIdx = i
			break
		}
	}
	var id, trigger combat.RowID
	var err error
	if whenIdx >= 0 {
		if whenIdx == 0 {
			return Command{}, errors.New("missing combatant before when")
		}
		if whenIdx == len(words)-1 {
			return Command{}, errors.New("missing trigger after when")
		}
		id, err = resolve(enc, strings.Join(words[:whenIdx], " "), combatantRow)
		if err != nil {
			return Command{}, err
		}
		trigger, err = resolve(enc, strings.Join(words[whenIdx+1:], " "), combatantRow)
		if err != nil {
			return Command{}, fmt.Errorf("trigger: %w", err)
		}
	} else {
		id, err = resolve(enc, strings.Join(words, " "), combatantRow)
		if err != nil {
			return Command{}, err
		}
	}
	return Command{Focus: id, Op: func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.Ready(id, trigger, note)
		return evs, err
	}}, nil
}

// ParseHP reads "44" (full health) or "31/44", either with an optional
// "+5" of temp HP on the end (R3). The current HP can go down to floor, the
// ruleset's HP floor, so "-4/22" is accepted in 3.5e (RS2).
func ParseHP(text string, floor int) (cur *int, maxHP, temp int, err error) {
	text, tempS, hasTemp := strings.Cut(strings.TrimSpace(text), "+")
	if hasTemp {
		temp, err = strconv.Atoi(strings.TrimSpace(tempS))
		if err != nil || temp < 0 {
			return nil, 0, 0, errors.New("temp HP must be a whole number of 0 or more")
		}
	}
	curS, maxS, split := strings.Cut(text, "/")
	if !split {
		maxS = curS
	}
	maxHP, err = strconv.Atoi(strings.TrimSpace(maxS))
	if err != nil || maxHP < 1 {
		return nil, 0, 0, errors.New("max HP must be a whole number of 1 or more")
	}
	if split {
		n, err := strconv.Atoi(strings.TrimSpace(curS))
		if err != nil || n < floor || n > maxHP {
			if floor < 0 {
				return nil, 0, 0, fmt.Errorf("current HP must be from %d to %d", floor, maxHP)
			}
			return nil, 0, 0, fmt.Errorf("current HP must be %d–%d", floor, maxHP)
		}
		cur = &n
	}
	return cur, maxHP, temp, nil
}

// trimOneE drops one trailing end-of-turn marker, so "1ee" stays invalid.
func trimOneE(s string) string {
	if strings.HasSuffix(s, "e") || strings.HasSuffix(s, "E") {
		return s[:len(s)-1]
	}
	return s
}
