package combat

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// DamageReminder is a ruleset-defined text reminder shown when a combatant
// carrying Condition takes damage (RM1–RM3, D84). It never applies a rule.
type DamageReminder struct {
	Condition string `json:"condition"`
	Text      string `json:"text"`
}

// Reminders returns the filled damage-reminder texts for evs, in event order
// (RM2, D84). It fires only on Damaged events with Amount > 0 (not 0 damage,
// not healing, not nonlethal-only) and matches own conditions, effect-linked
// conditions, and concentration ties (D79, matched as "Concentrating").
func Reminders(e *Encounter, evs []Event) []string {
	rems := e.Rules().Reminders
	if len(rems) == 0 {
		return nil
	}
	var out []string
	for _, ev := range evs {
		dmg, ok := ev.(Damaged)
		if !ok || dmg.Amount <= 0 {
			continue
		}
		c, ok := e.Combatant(dmg.ID)
		if !ok {
			continue
		}
		for _, rem := range rems {
			if !e.hasReminderCondition(c, rem.Condition) {
				continue
			}
			text, err := evalReminderTemplate(rem.Text, c.Name, dmg.Amount)
			if err == nil && text != "" {
				out = append(out, text)
			}
		}
	}
	return out
}

func (e *Encounter) hasReminderCondition(c *Combatant, condName string) bool {
	for _, cond := range c.Conditions {
		if strings.EqualFold(cond.Name, condName) {
			return true
		}
	}
	for _, fx := range e.LinkedEffects(c.ID) {
		if strings.EqualFold(fx.Name, condName) {
			return true
		}
	}
	if strings.EqualFold(condName, "Concentrating") {
		for _, fx := range e.EffectsFrom(c.ID) {
			if fx.Tie == TieConc {
				return true
			}
		}
	}
	return false
}

// validateReminderTemplate checks that text uses only valid placeholders:
// {name}, or an arithmetic expression of {dmg}, {half}, whole numbers,
// +, -, max(a,b), and min(a,b) (D84).
func validateReminderTemplate(text string) error {
	_, err := evalReminderTemplate(text, "X", 20)
	return err
}

func evalReminderTemplate(text, name string, dmg int) (string, error) {
	var b strings.Builder
	for i := 0; i < len(text); {
		switch text[i] {
		case '}':
			return "", errors.New(`unexpected "}" in reminder template`)
		case '{':
			end := strings.IndexByte(text[i+1:], '}')
			if end < 0 {
				return "", errors.New(`unclosed "{" in reminder template`)
			}
			expr := strings.TrimSpace(text[i+1 : i+1+end])
			if expr == "" {
				return "", errors.New(`empty "{}" in reminder template`)
			}
			if expr == "name" {
				b.WriteString(name)
			} else {
				p := tmplParser{src: expr, dmg: dmg, half: dmg / 2}
				val, err := p.parseExpr()
				if err != nil {
					return "", err
				}
				p.skipSpace()
				if p.pos < len(p.src) {
					return "", fmt.Errorf("unexpected %q in reminder template", p.src[p.pos:])
				}
				b.WriteString(strconv.Itoa(val))
			}
			i += end + 2
		default:
			b.WriteByte(text[i])
			i++
		}
	}
	return b.String(), nil
}

// tmplParser parses the small integer expression language for D84 reminders:
//
//	expr := term (('+' | '-') term)*
//	term := 'dmg' | 'half' | NUMBER | ('max' | 'min') '(' expr ',' expr ')'
type tmplParser struct {
	src  string
	pos  int
	dmg  int
	half int
}

func (p *tmplParser) skipSpace() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *tmplParser) parseExpr() (int, error) {
	val, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return val, nil
		}
		op := p.src[p.pos]
		if op != '+' && op != '-' {
			return val, nil
		}
		p.pos++
		rhs, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			val += rhs
		} else {
			val -= rhs
		}
	}
}

func (p *tmplParser) parseTerm() (int, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0, errors.New("expected a term in reminder template")
	}
	ch := p.src[p.pos]
	if ch >= '0' && ch <= '9' {
		start := p.pos
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
		n, err := strconv.Atoi(p.src[start:p.pos])
		if err != nil {
			return 0, fmt.Errorf("number %q out of range in reminder template", p.src[start:p.pos])
		}
		return n, nil
	}
	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
		start := p.pos
		for p.pos < len(p.src) && ((p.src[p.pos] >= 'a' && p.src[p.pos] <= 'z') || (p.src[p.pos] >= 'A' && p.src[p.pos] <= 'Z')) {
			p.pos++
		}
		word := p.src[start:p.pos]
		switch word {
		case "dmg":
			return p.dmg, nil
		case "half":
			return p.half, nil
		case "max", "min":
			p.skipSpace()
			if p.pos >= len(p.src) || p.src[p.pos] != '(' {
				return 0, fmt.Errorf("%s expects (a, b) in reminder template", word)
			}
			p.pos++
			a, err := p.parseExpr()
			if err != nil {
				return 0, err
			}
			p.skipSpace()
			if p.pos >= len(p.src) || p.src[p.pos] != ',' {
				return 0, fmt.Errorf("%s expects two arguments in reminder template", word)
			}
			p.pos++
			b, err := p.parseExpr()
			if err != nil {
				return 0, err
			}
			p.skipSpace()
			if p.pos >= len(p.src) || p.src[p.pos] != ')' {
				return 0, fmt.Errorf("missing ')' after %s in reminder template", word)
			}
			p.pos++
			if word == "max" {
				return max(a, b), nil
			}
			return min(a, b), nil
		default:
			return 0, fmt.Errorf("unknown identifier %q in reminder template", word)
		}
	}
	return 0, fmt.Errorf("unexpected %q in reminder template", p.src[p.pos:])
}
