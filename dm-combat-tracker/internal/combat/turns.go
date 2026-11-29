package combat

import "fmt"

// TurnRecord is what Previous needs to undo one Next: the old pointer and
// round, plus every duration change made when the new turn started.
type TurnRecord struct {
	PrevCurrent       RowID              `json:"prevCurrent"`
	PrevRound         int                `json:"prevRound"`
	Ticked            []RowID            `json:"ticked,omitempty"`     // conditions/effects decremented but still present
	TickedPrev        []int              `json:"tickedPrev,omitempty"` // their TickedRound before, by index (D75)
	Started           []StartedRow       `json:"started,omitempty"`    // rows whose StartedRound changed (D75)
	Moved             []MovedRow         `json:"moved,omitempty"`      // a Delay's initiative edits, undone by Previous (D78)
	ExpiredConditions []ExpiredCondition `json:"expiredConditions,omitempty"`
	ExpiredEffects    []Effect           `json:"expiredEffects,omitempty"`
	ResetResources    []ResetResource    `json:"resetResources,omitempty"`
	TickedTimers      []RowID            `json:"tickedTimers,omitempty"`
	ExpiredTimers     []ExpiredTimer     `json:"expiredTimers,omitempty"`
}

// ExpiredTimer is a standalone round countdown removed on expiry, kept for rewind (D69).
type ExpiredTimer struct {
	Index int   `json:"index"`
	Timer Timer `json:"timer"`
}

// StartedRow records a row's StartedRound before a turn change (D75).
type StartedRow struct {
	ID   RowID `json:"id"`
	Prev int   `json:"prev"`
}

// MovedRow records a row's initiative before a Delay moved it (D78).
type MovedRow struct {
	ID   RowID      `json:"id"`
	From Initiative `json:"from"`
}

// ResetResource records a turn-start resource reset so Previous can restore it (D67).
type ResetResource struct {
	OwnerID RowID  `json:"ownerId"`
	Name    string `json:"name"`
	Prev    int    `json:"prev"`
	// PrevRound is its ResetRound before. NoChange marks a resource already at
	// max, whose value Previous leaves alone.
	PrevRound int  `json:"prevRound,omitempty"`
	NoChange  bool `json:"noChange,omitempty"`
}

// ExpiredCondition is a condition removed by a countdown, kept for rewind.
type ExpiredCondition struct {
	OwnerID   RowID     `json:"ownerId"`
	Index     int       `json:"index"`
	Condition Condition `json:"condition"` // as it was before the final tick
}

// Start begins combat: round 1, first row in order. Durations do not tick on
// the opening turn; anything applied during setup starts counting from the
// next turn of its anchor.
func (e *Encounter) Start() ([]Event, error) {
	if e.Status != Setup {
		return nil, ErrNotSetup
	}
	if len(e.Combatants) == 0 {
		return nil, ErrEmpty
	}
	order := e.Order()
	e.Status = Active
	e.Round = 1
	e.Current = order[0].ID()
	order[0].setStarted(1)
	entries := make([]OrderEntry, len(order))
	for i, r := range order {
		entries[i] = OrderEntry{Name: r.Name(), Initiative: r.Initiative(), IsEffect: r.Effect != nil}
	}
	m := e.meta()
	return []Event{
		CombatStarted{EventMeta: m, Order: entries},
		RoundStarted{EventMeta: m},
		TurnStarted{EventMeta: m, ID: e.Current, Name: m.TurnHolder},
	}, nil
}

// End finishes combat and starts the next fight empty. Allowed from Setup or Active.
func (e *Encounter) End() ([]Event, error) {
	return e.EndWith(false)
}

// EndWith finishes combat; when keepPCs is true, the session carries the PCs
// into the next fight's Setup (CP1–CP4). Allowed from Setup or Active.
func (e *Encounter) EndWith(keepPCs bool) ([]Event, error) {
	if e.Status == Ended {
		return nil, ErrEnded
	}
	m := e.meta()
	e.Status = Ended
	e.EndedKeepPCs = keepPCs
	return []Event{CombatEnded{EventMeta: m, Rounds: e.Round, KeepPCs: keepPCs}}, nil
}

// Next advances to the next row, wrapping into a new round. End-of-turn
// durations anchored to the leaving row count down first (D73), then
// start-of-turn durations anchored to the incoming row count down (D12).
func (e *Encounter) Next() ([]Event, error) {
	if e.Status != Active {
		return nil, ErrNotActive
	}
	order := e.Order()
	if len(order) == 0 {
		return nil, nil
	}
	idx := indexOf(order, e.Current)
	rec := e.newRecord()
	var evs []Event
	if e.Current != 0 {
		evs = append(evs, e.tickEnd(e.Current, &rec)...)
	}
	newOrder := e.Order()
	if curIdx := indexOf(newOrder, e.Current); curIdx >= 0 {
		evs = append(evs, e.advance(newOrder, curIdx, &rec)...)
	} else {
		// The leaving row (an unsourced end-of-turn effect) expired; continue
		// from the first surviving row that followed it, or wrap into the next round.
		startIdx := len(newOrder) - 1
		for j := idx + 1; j < len(order); j++ {
			if k := indexOf(newOrder, order[j].ID()); k >= 0 {
				startIdx = k - 1
				break
			}
		}
		evs = append(evs, e.advance(newOrder, startIdx, &rec)...)
	}
	if rec.PrevCurrent != 0 {
		// Tag TurnStarted with the row Next just left, for after-turn cues (D82).
		for i := len(evs) - 1; i >= 0; i-- {
			if ts, ok := evs[i].(TurnStarted); ok {
				ts.Prev = rec.PrevCurrent
				evs[i] = ts
				break
			}
		}
		e.pushHistory(rec)
	}
	return evs, nil
}

func (e *Encounter) newRecord() TurnRecord {
	return TurnRecord{PrevCurrent: e.Current, PrevRound: e.Round}
}

func (e *Encounter) pushHistory(rec TurnRecord) {
	e.History = append(e.History, rec)
	if len(e.History) > historyCap {
		e.History = append([]TurnRecord(nil), e.History[len(e.History)-historyCap:]...)
	}
}

// advance starts the turn of the first row after order[idx] whose turn
// hasn't started this round (D75), wrapping into a new round when there is
// none. If that row is an unsourced effect that expires on its own turn, the
// turn moves on.
func (e *Encounter) advance(order []Row, idx int, rec *TurnRecord) []Event {
	var evs []Event
	for {
		if len(order) == 0 {
			e.Current = 0
			return evs
		}
		next := -1
		for j := idx + 1; j < len(order); j++ {
			if order[j].startedRound() < e.Round {
				next = j
				break
			}
		}
		if next < 0 {
			next = 0
			e.Round++
			e.Current = order[0].ID()
			evs = append(evs, RoundStarted{EventMeta: e.meta()})
			evs = append(evs, e.tickTimers(rec)...)
		}
		e.Current = order[next].ID()
		evs = append(evs, e.tick(e.Current, rec)...)
		if r, ok := e.row(e.Current); ok {
			rec.Started = append(rec.Started, StartedRow{ID: r.ID(), Prev: r.startedRound()})
			r.setStarted(e.Round)
			m := e.meta()
			return append(evs, TurnStarted{EventMeta: m, ID: r.ID(), Name: r.Name()})
		}
		// The row expired at the start of its own turn; continue from its slot.
		order = e.Order()
		idx = next - 1
	}
}

// tick counts down start-of-turn durations and resets turn-reset resources
// anchored to row id (D12, RS7, D32, D67).
func (e *Encounter) tick(id RowID, rec *TurnRecord) []Event {
	if cur, ok := e.Combatant(id); ok {
		for _, res := range cur.Resources {
			if !res.ResetOnTurn || res.Max == nil || res.ResetRound == e.Round {
				continue
			}
			rec.ResetResources = append(rec.ResetResources, ResetResource{
				OwnerID: cur.ID, Name: res.Name, Prev: res.Current,
				PrevRound: res.ResetRound, NoChange: res.Current == *res.Max,
			})
			res.Current, res.ResetRound = *res.Max, e.Round
		}
	}
	return e.tickAnchored(id, false, rec)
}

// tickEnd counts down end-of-turn durations anchored to row id as Next leaves
// its turn (ET2, D73).
func (e *Encounter) tickEnd(id RowID, rec *TurnRecord) []Event {
	return e.tickAnchored(id, true, rec)
}

func (e *Encounter) tickAnchored(id RowID, endOfTurn bool, rec *TurnRecord) []Event {
	var evs []Event
	fixed := e.Rules().FixedAnchor
	if _, ok := e.Combatant(id); ok {
		for _, c := range e.Combatants {
			evs = append(evs, e.tickConditions(c, id, endOfTurn, rec)...)
		}
		if !fixed {
			for _, fx := range e.EffectsFrom(id) {
				if fx.EndOfTurn == endOfTurn {
					evs = append(evs, e.tickEffect(fx, rec)...)
				}
			}
		}
		return evs
	}
	if fx, ok := e.Effect(id); ok && (fx.SourceID == 0 || fixed) && fx.EndOfTurn == endOfTurn {
		evs = e.tickEffect(fx, rec)
	}
	return evs
}

// tickConditions counts down c's timed conditions anchored to row anchor with
// matching endOfTurn timing.
func (e *Encounter) tickConditions(c *Combatant, anchor RowID, endOfTurn bool, rec *TurnRecord) []Event {
	var evs []Event
	kept := c.Conditions[:0:0]
	for _, cond := range c.Conditions {
		owner := cond.SourceID
		if owner == 0 {
			owner = c.ID
		}
		if cond.Remaining == nil || cond.EndOfTurn != endOfTurn || owner != anchor || cond.TickedRound == e.Round {
			kept = append(kept, cond)
			continue
		}
		if *cond.Remaining <= 1 {
			saved := *cond
			saved.Remaining = copyIntPtr(cond.Remaining)
			rec.ExpiredConditions = append(rec.ExpiredConditions, ExpiredCondition{OwnerID: c.ID, Index: len(kept), Condition: saved})
			evs = append(evs, ConditionExpired{EventMeta: e.meta(), TargetID: c.ID, Target: c.Name, Condition: cond.Name})
			continue
		}
		*cond.Remaining--
		rec.Ticked = append(rec.Ticked, cond.ID)
		rec.TickedPrev = append(rec.TickedPrev, cond.TickedRound)
		cond.TickedRound = e.Round
		kept = append(kept, cond)
	}
	c.Conditions = kept
	return evs
}

// tickEffect counts an effect down by one round, removing it at zero.
func (e *Encounter) tickEffect(fx *Effect, rec *TurnRecord) []Event {
	if fx.Remaining == nil || fx.TickedRound == e.Round {
		return nil
	}
	if *fx.Remaining <= 1 {
		saved := *fx
		saved.Remaining = copyIntPtr(fx.Remaining)
		saved.Targets = append([]RowID(nil), fx.Targets...)
		rec.ExpiredEffects = append(rec.ExpiredEffects, saved)
		ev := EffectExpired{EventMeta: e.meta(), ID: fx.ID, Name: fx.Name}
		e.dropEffect(fx.ID)
		return []Event{ev}
	}
	*fx.Remaining--
	rec.Ticked = append(rec.Ticked, fx.ID)
	rec.TickedPrev = append(rec.TickedPrev, fx.TickedRound)
	fx.TickedRound = e.Round
	return nil
}

// Previous rewinds the latest Next: pointer, round, and its duration changes.
// HP and other edits are not undone (R2).
func (e *Encounter) Previous() ([]Event, error) {
	if e.Status != Active {
		return nil, ErrNotActive
	}
	if len(e.History) == 0 {
		return nil, ErrNothingToUndo
	}
	rec := e.History[len(e.History)-1]
	prevExists := false
	if _, ok := e.row(rec.PrevCurrent); ok {
		prevExists = true
	} else {
		for _, fx := range rec.ExpiredEffects {
			if fx.ID == rec.PrevCurrent {
				prevExists = true
				break
			}
		}
	}
	if !prevExists {
		e.History = nil
		return nil, fmt.Errorf("%w: that row has been removed", ErrNothingToUndo)
	}
	e.History = e.History[:len(e.History)-1]

	for i, id := range rec.Ticked {
		prev := 0
		if i < len(rec.TickedPrev) {
			prev = rec.TickedPrev[i]
		}
		if cond := e.findCondition(id); cond != nil && cond.Remaining != nil {
			*cond.Remaining++
			cond.TickedRound = prev
		} else if fx, ok := e.Effect(id); ok && fx.Remaining != nil {
			*fx.Remaining++
			fx.TickedRound = prev
		}
	}
	for _, x := range rec.ExpiredEffects {
		fx := x
		fx.Remaining = copyIntPtr(x.Remaining)
		fx.Targets = nil
		for _, t := range x.Targets {
			if _, ok := e.Combatant(t); ok {
				fx.Targets = append(fx.Targets, t)
			}
		}
		if fx.SourceID != 0 {
			if _, ok := e.Combatant(fx.SourceID); !ok {
				fx.SourceID = 0
			}
		}
		e.Effects = append(e.Effects, &fx)
	}
	// Indices record each item's slot when removed, so reinsert in reverse order.
	for i := len(rec.ExpiredConditions) - 1; i >= 0; i-- {
		x := rec.ExpiredConditions[i]
		c, ok := e.Combatant(x.OwnerID)
		if !ok {
			continue
		}
		cond := x.Condition
		cond.Remaining = copyIntPtr(x.Condition.Remaining)
		if cond.SourceID != 0 {
			if _, ok := e.Combatant(cond.SourceID); !ok {
				cond.SourceID = 0
			}
		}
		if cond.TriggerID != 0 {
			if _, ok := e.Combatant(cond.TriggerID); !ok {
				cond.TriggerID = 0
			}
		}
		at := min(x.Index, len(c.Conditions))
		c.Conditions = append(c.Conditions[:at], append([]*Condition{&cond}, c.Conditions[at:]...)...)
	}
	for _, x := range rec.ResetResources {
		if c, ok := e.Combatant(x.OwnerID); ok {
			if res := findResource(c, x.Name); res != nil {
				if !x.NoChange {
					res.Current = x.Prev
				}
				res.ResetRound = x.PrevRound
			}
		}
	}
	for _, id := range rec.TickedTimers {
		if t, ok := e.Timer(id); ok {
			t.Remaining++
		}
	}
	for i := len(rec.ExpiredTimers) - 1; i >= 0; i-- {
		x := rec.ExpiredTimers[i]
		tm := x.Timer
		at := min(x.Index, len(e.Timers))
		e.Timers = append(e.Timers[:at], append([]*Timer{&tm}, e.Timers[at:]...)...)
	}

	for i := len(rec.Started) - 1; i >= 0; i-- {
		if r, ok := e.row(rec.Started[i].ID); ok {
			r.setStarted(rec.Started[i].Prev)
		}
	}
	var evs []Event
	for _, mv := range rec.Moved {
		if r, ok := e.row(mv.ID); ok && r.Initiative() != mv.From {
			evs = append(evs, InitiativeChanged{EventMeta: e.meta(), ID: mv.ID, Name: r.Name(), From: r.Initiative(), To: mv.From})
			if r.Combatant != nil {
				r.Combatant.Initiative = mv.From
			} else {
				r.Effect.Initiative = mv.From
			}
		}
	}

	e.Current = rec.PrevCurrent
	e.Round = rec.PrevRound
	m := e.meta()
	return append(evs, TurnRewound{EventMeta: m, ID: e.Current, Name: m.TurnHolder}), nil
}

func (e *Encounter) findCondition(id RowID) *Condition {
	for _, c := range e.Combatants {
		for _, cond := range c.Conditions {
			if cond.ID == id {
				return cond
			}
		}
	}
	return nil
}

func indexOf(order []Row, id RowID) int {
	for i, r := range order {
		if r.ID() == id {
			return i
		}
	}
	return -1
}

// Upgrade brings an encounter saved under an older schema up to date. A v2
// file has no per-row turn or countdown marks (D75): rows up to the turn
// holder are marked as having started this round, along with what counted
// down on their turns, and v2's Delayed rows are marked as still owed their
// turn. Turn history is dropped, since v2 records can't rewind v3 marks.
func (e *Encounter) Upgrade(from int) {
	if from >= 3 {
		return
	}
	if e.Status == Active {
		order := e.Order()
		cur := indexOf(order, e.Current)
		for i, r := range order {
			if i > cur {
				break
			}
			r.setStarted(e.Round)
			e.markTicked(r.ID(), false)
			if i < cur {
				e.markTicked(r.ID(), true)
			}
		}
		for _, id := range e.LegacyDelayed {
			if r, ok := e.row(id); ok {
				r.setStarted(e.Round - 1)
				e.markTicked(id, false)
			}
		}
	}
	e.LegacyDelayed = nil
	e.History = nil
	e.pinSlots()
}

// markTicked marks what row id's turn counts down (start or end of turn) as
// already counted this round, matching tickAnchored's anchoring.
func (e *Encounter) markTicked(id RowID, endOfTurn bool) {
	fixed := e.Rules().FixedAnchor
	if c, ok := e.Combatant(id); ok {
		if !endOfTurn {
			for _, res := range c.Resources {
				res.ResetRound = e.Round
			}
		}
		for _, x := range e.Combatants {
			for _, cond := range x.Conditions {
				owner := cond.SourceID
				if owner == 0 {
					owner = x.ID
				}
				if owner == id && cond.EndOfTurn == endOfTurn {
					cond.TickedRound = e.Round
				}
			}
		}
		if !fixed {
			for _, fx := range e.EffectsFrom(id) {
				if fx.EndOfTurn == endOfTurn {
					fx.TickedRound = e.Round
				}
			}
		}
		return
	}
	if fx, ok := e.Effect(id); ok && (fx.SourceID == 0 || fixed) && fx.EndOfTurn == endOfTurn {
		fx.TickedRound = e.Round
	}
}
