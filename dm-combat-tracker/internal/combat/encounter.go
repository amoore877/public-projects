// Package combat is the pure domain model for dm-combat-tracker: turn order,
// HP, conditions, effects and durations. It performs no I/O; every mutating
// operation returns the []Event it produced.
package combat

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// SchemaVersion is the current encounter serialization version.
// Version 2 added Ruleset; version 1 files load as the default ruleset.
const SchemaVersion = 3

// historyCap bounds how many turn advances Previous can rewind.
const historyCap = 50

// RowID identifies a combatant, effect or condition. Zero means "none".
type RowID int

// Status is the encounter lifecycle state.
type Status string

const (
	Setup  Status = "setup"
	Active Status = "active"
	Ended  Status = "ended"
)

// Kind distinguishes player characters from everything else.
type Kind string

const (
	PC  Kind = "pc"
	NPC Kind = "npc"
)

// Clock supplies the current time; injected so tests are deterministic.
type Clock func() time.Time

var (
	ErrNotFound      = errors.New("no such row")
	ErrNotCombatant  = errors.New("row is not a combatant")
	ErrNotEffect     = errors.New("row is not an effect")
	ErrNotActive     = errors.New("combat is not active")
	ErrNotSetup      = errors.New("combat has already started")
	ErrEnded         = errors.New("combat has ended")
	ErrEmpty         = errors.New("no combatants")
	ErrNothingToUndo = errors.New("no earlier turn to go back to")
	ErrInvalid       = errors.New("invalid input")
	ErrNoNonlethal   = errors.New("this ruleset doesn't track nonlethal damage")
)

// Encounter is one fight. All fields are exported for serialization by
// internal/store; mutate it only through its methods.
type Encounter struct {
	SchemaVersion int            `json:"schemaVersion"`
	Status        Status         `json:"status"`
	Ruleset       string         `json:"ruleset"`
	Round         int            `json:"round"`
	Current       RowID          `json:"current"`
	Combatants    []*Combatant   `json:"combatants"`
	Effects       []*Effect      `json:"effects"`
	Timers        []*Timer       `json:"timers,omitempty"`      // standalone round countdowns (RC1, D69)
	Cues          []*Cue         `json:"cues,omitempty"`        // after-turn reminders (CU1, D82)
	Groups        map[string]int `json:"groups,omitempty"`      // numbered group base name → count ever added (D87)
	MoraleNoted   []string       `json:"moraleNoted,omitempty"` // groups whose morale cue has fired (D87)
	MoraleOff     bool           `json:"moraleOff,omitempty"`   // morale cue muted for this fight (D87)
	History       []TurnRecord   `json:"history"`
	// LegacyDelayed is schema v2's list of rows that stepped aside this round
	// (D36). It is read only to upgrade an old file (Upgrade) and never written:
	// v3 tracks turns and countdowns per row instead (D75).
	LegacyDelayed []RowID `json:"delayed,omitempty"`
	LogPath       string  `json:"logPath,omitempty"`
	// EndedKeepPCs records End's carry-over choice (D57) so a restart that
	// finds an Ended file can still seed the next fight with the party.
	EndedKeepPCs bool `json:"endedKeepPcs,omitempty"`
	NextID       int  `json:"nextId"`
	NextSeq      int  `json:"nextSeq"`

	clock Clock
}

// Combatant is a creature in the fight.
type Combatant struct {
	ID         RowID        `json:"id"`
	Name       string       `json:"name"`
	Kind       Kind         `json:"kind"`
	Initiative Initiative   `json:"initiative"`
	HP         int          `json:"hp"`
	MaxHP      int          `json:"maxHp"`
	TempHP     int          `json:"tempHp"`
	Nonlethal  int          `json:"nonlethal,omitempty"` // running total, in rulesets that track it (RS4)
	Conditions []*Condition `json:"conditions"`          // own conditions only; effect-linked ones are derived
	Resources  []*Resource  `json:"resources,omitempty"` // generic named counters / pips (RP1, D66)
	Note       string       `json:"note,omitempty"`
	AddedSeq   int          `json:"addedSeq"`
	// StartedRound is the last round this row's turn started (D75). A row
	// whose turn already started this round is skipped by Next, unless a
	// Delay sets it back so the row acts again at its new count.
	StartedRound int `json:"startedRound,omitempty"`
}

// Resource is a generic named counter on a combatant (Legendary Actions,
// Reactions, Legendary Resistances, spell slots, ammo, etc.; RP1, D66).
// Max is nil for unbounded counters. ResetOnTurn resets Current to *Max at
// the start of this combatant's turn.
type Resource struct {
	Name        string `json:"name"`
	Current     int    `json:"current"`
	Max         *int   `json:"max,omitempty"`
	ResetOnTurn bool   `json:"resetOnTurn,omitempty"`
	ResetRound  int    `json:"resetRound,omitempty"` // last round a turn start reset it (D75)
}

// Bloodied reports whether HP is at or below half (display only).
func (c *Combatant) Bloodied() bool { return c.HP > 0 && c.HP*2 <= c.MaxHP }

// Condition is a status on a combatant. Remaining is nil for indefinite.
type Condition struct {
	ID        RowID  `json:"id"`
	Name      string `json:"name"`
	Remaining *int   `json:"remaining,omitempty"`
	// EndOfTurn makes a timed condition count down when Next leaves its
	// anchor's turn instead of at the start of the turn (ET1–ET2, D72–D73).
	EndOfTurn bool   `json:"endOfTurn,omitempty"`
	Note      string `json:"note,omitempty"`
	// SourceID is the creature that caused the condition (RS7, G8). When set,
	// the duration counts down on the source's turn instead of the bearer's.
	SourceID RowID `json:"sourceId,omitempty"`
	// TriggerID is the combatant whose turn start triggers a Readied action
	// cue (RA1–RA2, D86). Zero when not triggered by a specific creature.
	TriggerID RowID `json:"triggerId,omitempty"`
	// TickedRound is the last round this condition counted down (D75), so it
	// counts down at most once a round however its anchor moves.
	TickedRound int `json:"tickedRound,omitempty"`
}

// Effect is an area spell or ability. It is its own row in the turn order and
// appears as a derived, linked condition on each target (D5).
type Effect struct {
	ID         RowID      `json:"id"`
	Name       string     `json:"name"`
	SourceID   RowID      `json:"sourceId,omitempty"`
	Initiative Initiative `json:"initiative"`
	Remaining  *int       `json:"remaining,omitempty"`
	EndOfTurn  bool       `json:"endOfTurn,omitempty"`
	Targets    []RowID    `json:"targets"`
	Note       string     `json:"note,omitempty"`
	AddedSeq   int        `json:"addedSeq"`
	// Slot is the AddedSeq of the source a pinned effect sorts with (3.5e,
	// D76). It holds after the source moves or leaves, until the effect ends
	// or its own initiative is edited.
	Slot         int `json:"slot,omitempty"`
	Tie          Tie `json:"tie,omitempty"`          // ends with its source or its concentration (D79)
	StartedRound int `json:"startedRound,omitempty"` // see Combatant.StartedRound
	TickedRound  int `json:"tickedRound,omitempty"`  // see Condition.TickedRound
}

// Timer is a standalone countdown reminder that ticks at the start of each
// new round and fires when it reaches 0 (RC1–RC4, D69).
type Timer struct {
	ID        RowID  `json:"id"`
	Name      string `json:"name"`
	Remaining int    `json:"remaining"`
}

// Row is one entry of the turn order: exactly one of Combatant or Effect is set.
type Row struct {
	Combatant *Combatant
	Effect    *Effect
}

// ID returns the row's ID.
func (r Row) ID() RowID {
	if r.Combatant != nil {
		return r.Combatant.ID
	}
	return r.Effect.ID
}

// Name returns the row's display name.
func (r Row) Name() string {
	if r.Combatant != nil {
		return r.Combatant.Name
	}
	return r.Effect.Name
}

// Initiative returns the row's initiative.
func (r Row) Initiative() Initiative {
	if r.Combatant != nil {
		return r.Combatant.Initiative
	}
	return r.Effect.Initiative
}

func (r Row) startedRound() int {
	if r.Combatant != nil {
		return r.Combatant.StartedRound
	}
	return r.Effect.StartedRound
}

func (r Row) setStarted(round int) {
	if r.Combatant != nil {
		r.Combatant.StartedRound = round
	} else {
		r.Effect.StartedRound = round
	}
}

func (r Row) seq() int {
	if r.Combatant != nil {
		return r.Combatant.AddedSeq
	}
	return r.Effect.AddedSeq
}

// New returns an empty encounter in Setup. A nil clock means time.Now.
func New(clock Clock) *Encounter {
	e := &Encounter{SchemaVersion: SchemaVersion, Status: Setup, Ruleset: DefaultRuleset}
	e.SetClock(clock)
	return e
}

// HasPCs reports whether the encounter contains at least one PC.
func (e *Encounter) HasPCs() bool {
	for _, c := range e.Combatants {
		if c.Kind == PC {
			return true
		}
	}
	return false
}

// NextEncounter builds the fresh Setup encounter that follows e, keeping its
// ruleset. When keepPCs is true, every PC carries over in AddedSeq order with
// initiative 0, preserving HP, max HP, temp HP, nonlethal damage, notes, and
// indefinite conditions (with SourceID cleared); timed conditions, effects,
// and NPCs are dropped (CP1, CP2, D55, D56).
func (e *Encounter) NextEncounter(keepPCs bool) *Encounter {
	next := New(e.clock)
	if e.Ruleset != "" {
		next.Ruleset = e.Ruleset
	}
	if !keepPCs {
		return next
	}
	var pcs []*Combatant
	for _, c := range e.Combatants {
		if c.Kind == PC {
			pcs = append(pcs, c)
		}
	}
	sort.SliceStable(pcs, func(i, j int) bool {
		return pcs[i].AddedSeq < pcs[j].AddedSeq
	})
	for _, c := range pcs {
		cp := &Combatant{
			ID:        next.newID(),
			Name:      c.Name,
			Kind:      PC,
			HP:        c.HP,
			MaxHP:     c.MaxHP,
			TempHP:    c.TempHP,
			Nonlethal: c.Nonlethal,
			Note:      c.Note,
			AddedSeq:  next.newSeq(),
		}
		for _, cond := range c.Conditions {
			if cond.Remaining != nil {
				continue
			}
			cp.Conditions = append(cp.Conditions, &Condition{
				ID:   next.newID(),
				Name: cond.Name,
				Note: cond.Note,
			})
		}
		for _, res := range c.Resources {
			cur := res.Current
			if res.ResetOnTurn && res.Max != nil {
				cur = *res.Max
			}
			cp.Resources = append(cp.Resources, &Resource{
				Name:        res.Name,
				Current:     cur,
				Max:         copyIntPtr(res.Max),
				ResetOnTurn: res.ResetOnTurn,
			})
		}
		next.Combatants = append(next.Combatants, cp)
	}
	return next
}

// SetClock sets the clock (needed after deserializing). Nil means time.Now.
func (e *Encounter) SetClock(clock Clock) {
	if clock == nil {
		clock = time.Now
	}
	e.clock = clock
}

func (e *Encounter) now() time.Time {
	if e.clock == nil {
		return time.Now()
	}
	return e.clock()
}

func (e *Encounter) newID() RowID {
	e.NextID++
	return RowID(e.NextID)
}

func (e *Encounter) newSeq() int {
	e.NextSeq++
	return e.NextSeq
}

// meta stamps an event with the current round, turn holder and time.
// Meta is the round, turn holder and time as an event made now would carry
// them; the session stamps its own log lines (undo, redo) with it.
func (e *Encounter) Meta() EventMeta { return e.meta() }

func (e *Encounter) meta() EventMeta {
	m := EventMeta{Round: e.Round, At: e.now()}
	if r, ok := e.row(e.Current); ok {
		m.TurnHolder = r.Name()
	}
	return m
}

// Order returns every combatant and effect in turn order: initiative
// descending, combatants before effects, then insertion order. Under a
// FixedAnchor ruleset a sourced effect tied with its source sorts just
// before it instead (D32), so it ends as the source's turn comes up.
func (e *Encounter) Order() []Row {
	rows := make([]Row, 0, len(e.Combatants)+len(e.Effects))
	for _, c := range e.Combatants {
		rows = append(rows, Row{Combatant: c})
	}
	for _, fx := range e.Effects {
		rows = append(rows, Row{Effect: fx})
	}
	keys := make(map[RowID]orderKey, len(rows))
	fixed := e.Rules().FixedAnchor
	for _, r := range rows {
		keys[r.ID()] = e.orderKey(r, fixed)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return keys[rows[i].ID()].before(keys[rows[j].ID()])
	})
	return rows
}

// orderKey places a row among others at the same initiative: rows sort by
// group (combatants, then effects), then by slot within the group, then by
// lane, then by insertion. A pinned effect takes its source's slot in the
// combatant group, in the lane ahead of it.
type orderKey struct {
	init  Initiative
	group int // 0 combatants (and pinned effects), 1 other effects
	slot  int // AddedSeq of the combatant whose place this is
	lane  int // 0 a pinned effect, 1 the combatant itself
	seq   int
}

func (e *Encounter) orderKey(r Row, fixed bool) orderKey {
	k := orderKey{init: r.Initiative(), seq: r.seq()}
	if r.Combatant != nil {
		k.slot, k.lane = r.Combatant.AddedSeq, 1
		return k
	}
	if fixed && r.Effect.Slot != 0 {
		k.slot = r.Effect.Slot
		return k
	}
	if fixed && r.Effect.SourceID != 0 {
		if src, ok := e.Combatant(r.Effect.SourceID); ok && src.Initiative == r.Effect.Initiative {
			k.slot = src.AddedSeq
			return k
		}
	}
	k.group, k.slot = 1, r.Effect.AddedSeq
	return k
}

func (a orderKey) before(b orderKey) bool {
	switch {
	case a.init != b.init:
		return a.init > b.init
	case a.group != b.group:
		return a.group < b.group
	case a.slot != b.slot:
		return a.slot < b.slot
	case a.lane != b.lane:
		return a.lane < b.lane
	}
	return a.seq < b.seq
}

// Ties returns the IDs of combatants whose initiative exactly equals another
// combatant's. The UI asks the DM to break these with a decimal (R2).
func (e *Encounter) Ties() map[RowID]bool {
	byInit := map[Initiative][]RowID{}
	for _, c := range e.Combatants {
		byInit[c.Initiative] = append(byInit[c.Initiative], c.ID)
	}
	ties := map[RowID]bool{}
	for _, ids := range byInit {
		if len(ids) > 1 {
			for _, id := range ids {
				ties[id] = true
			}
		}
	}
	return ties
}

// Combatant looks up a combatant by ID.
func (e *Encounter) Combatant(id RowID) (*Combatant, bool) {
	for _, c := range e.Combatants {
		if c.ID == id {
			return c, true
		}
	}
	return nil, false
}

// Effect looks up an effect by ID.
func (e *Encounter) Effect(id RowID) (*Effect, bool) {
	for _, fx := range e.Effects {
		if fx.ID == id {
			return fx, true
		}
	}
	return nil, false
}

func (e *Encounter) row(id RowID) (Row, bool) {
	if id == 0 {
		return Row{}, false
	}
	if c, ok := e.Combatant(id); ok {
		return Row{Combatant: c}, true
	}
	if fx, ok := e.Effect(id); ok {
		return Row{Effect: fx}, true
	}
	return Row{}, false
}

// Row looks up any row by ID.
func (e *Encounter) Row(id RowID) (Row, bool) { return e.row(id) }

// LinkedEffects returns the effects targeting a combatant, in turn order.
// These are shown as linked conditions on that combatant.
func (e *Encounter) LinkedEffects(id RowID) []*Effect {
	var out []*Effect
	for _, r := range e.Order() {
		if r.Effect != nil && containsID(r.Effect.Targets, id) {
			out = append(out, r.Effect)
		}
	}
	return out
}

// EffectsFrom returns the effects whose source is the given combatant.
func (e *Encounter) EffectsFrom(id RowID) []*Effect {
	var out []*Effect
	for _, fx := range e.Effects {
		if fx.SourceID == id {
			out = append(out, fx)
		}
	}
	return out
}

func (e *Encounter) mustCombatant(id RowID) (*Combatant, error) {
	if c, ok := e.Combatant(id); ok {
		return c, nil
	}
	if _, ok := e.Effect(id); ok {
		return nil, ErrNotCombatant
	}
	return nil, fmt.Errorf("%w: %d", ErrNotFound, id)
}

func (e *Encounter) mustEffect(id RowID) (*Effect, error) {
	if fx, ok := e.Effect(id); ok {
		return fx, nil
	}
	if _, ok := e.Combatant(id); ok {
		return nil, ErrNotEffect
	}
	return nil, fmt.Errorf("%w: %d", ErrNotFound, id)
}

func (e *Encounter) checkEditable() error {
	if e.Status == Ended {
		return ErrEnded
	}
	return nil
}

func containsID(ids []RowID, id RowID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func intPtr(n int) *int { return &n }

func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	return intPtr(*p)
}
