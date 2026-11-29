package combat

import "strings"

// Tie says what an effect depends on besides its duration (D79).
type Tie string

const (
	TieNone   Tie = ""       // it lasts on its own (today's behaviour)
	TieSource Tie = "source" // it ends if its source leaves combat
	TieConc   Tie = "conc"   // concentration: it ends if its source leaves, goes down or can't concentrate
)

// BrokenTie is a tied effect whose tie a change broke, with why, for the
// DM to decide on (TE2–TE3). Nothing is ended.
type BrokenTie struct {
	Effect RowID
	Reason string // e.g. "Mira is down"
}

// BrokenTies reports the concentration effects that evs broke the tie of:
// their source moved into a health state or gained a condition the ruleset
// lists in BreaksConcentration, or started another concentration effect.
// Removing a source is asked about by Remove's keep-or-end question instead.
func BrokenTies(e *Encounter, evs []Event) []BrokenTie {
	breaks := e.Rules().BreaksConcentration
	breaking := func(name string) bool {
		for _, b := range breaks {
			if strings.EqualFold(b, name) {
				return true
			}
		}
		return false
	}
	var out []BrokenTie
	seen := map[RowID]bool{}
	ask := func(src RowID, except RowID, reason string) {
		for _, fx := range e.EffectsFrom(src) {
			if fx.Tie == TieConc && fx.ID != except && !seen[fx.ID] {
				seen[fx.ID] = true
				out = append(out, BrokenTie{Effect: fx.ID, Reason: reason})
			}
		}
	}
	for _, ev := range evs {
		switch ev := ev.(type) {
		case HealthStateChanged:
			if breaking(ev.To) {
				ask(ev.ID, 0, ev.Name+" is "+strings.ToLower(ev.To))
			}
		case ConditionApplied:
			if breaking(ev.Condition) {
				ask(ev.TargetID, 0, ev.Target+" is "+strings.ToLower(ev.Condition))
			}
		case EffectStarted:
			if fx, ok := e.Effect(ev.ID); ok && fx.Tie == TieConc {
				ask(fx.SourceID, fx.ID, ev.Source+" now concentrates on "+fx.Name)
			}
		}
	}
	return out
}

// HasTied reports whether any of the effects is tied to its source (D79), so
// removing the source should default to ending them.
func (e *Encounter) HasTied(ids []RowID) bool {
	for _, id := range ids {
		if fx, ok := e.Effect(id); ok && fx.Tie != TieNone {
			return true
		}
	}
	return false
}
