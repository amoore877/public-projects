package combat

import "testing"

// Regression tests for the turn-order bugs T1–T6 (milestone 23, D75–D78).

// T1: a Delay that leaves a pinned effect behind must not let the effect
// re-sort after creatures tied with it and take a second turn (D76).
func TestT1DelayKeepsPinnedEffectSlot(t *testing.T) {
	e := newEnc35(t)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Thorin", "15", 44)
	add(t, e, "Goblin", "12", 7)
	bless := addFX(t, e, "Bless", mira, 3)
	must(t)(e.Start()) // R1 Bless
	for range 4 {
		must(t)(e.Next()) // Mira, Thorin, Goblin, R2 Bless (3 -> 2)
	}
	must(t)(e.Next()) // R2 Mira
	must(t)(e.SetInitiative(mira, ini(t, "11"), LeaveEffects))
	if currentName(e) != "Thorin" {
		t.Fatalf("after Delay: turn %s, want Thorin", currentName(e))
	}
	if got := orderNames(e); got != "Bless,Thorin,Goblin,Mira" {
		t.Errorf("order = %s, want Bless,Thorin,Goblin,Mira", got)
	}
	must(t)(e.Next())
	if currentName(e) != "Goblin" || remainingFX(t, e, bless) != 2 {
		t.Errorf("turn %s, Bless %d; want Goblin, Bless 2", currentName(e), remainingFX(t, e, bless))
	}
}

// T2: MoveEffects while the pinned effect holds the turn is a Delay too: the
// creatures between the old and new counts still act (D77).
func TestT2MoveEffectsWhileEffectHoldsTurn(t *testing.T) {
	e := newEnc35(t)
	add(t, e, "Thorin", "18", 44)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Goblin", "12", 7)
	bless := addFX(t, e, "Bless", mira, 3)
	must(t)(e.Start()) // R1 Thorin
	must(t)(e.Next())  // R1 Bless (3 -> 2)
	must(t)(e.SetInitiative(mira, ini(t, "8"), MoveEffects))
	if currentName(e) != "Goblin" {
		t.Fatalf("after moving Mira and Bless: turn %s, want Goblin", currentName(e))
	}
	must(t)(e.Next())
	if currentName(e) != "Bless" || remainingFX(t, e, bless) != 2 {
		t.Fatalf("turn %s, Bless %d; want Bless at 2", currentName(e), remainingFX(t, e, bless))
	}
	must(t)(e.Next())
	if currentName(e) != "Mira" || e.Round != 1 {
		t.Errorf("turn %s round %d, want Mira round 1", currentName(e), e.Round)
	}
}

// T3: a pinned end-of-turn effect that already counted down this round must
// not count down again when a Delay gives its row a second turn (D75).
func TestT3EndOfTurnEffectTicksOncePerRound(t *testing.T) {
	e := newEnc35(t)
	add(t, e, "Thorin", "18", 44)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Goblin", "12", 7)
	bless, _, err := e.AddEffect(EffectSpec{Name: "Bless", SourceID: mira, Rounds: rounds(3), EndOfTurn: true})
	if err != nil {
		t.Fatal(err)
	}
	must(t)(e.Start()) // R1 Thorin
	must(t)(e.Next())  // R1 Bless
	must(t)(e.Next())  // R1 Mira; Bless ends its turn (3 -> 2)
	must(t)(e.SetInitiative(mira, ini(t, "8"), MoveEffects))
	must(t)(e.Next()) // Bless again
	must(t)(e.Next()) // Mira; Bless's second turn ends
	if currentName(e) != "Mira" || remainingFX(t, e, bless) != 2 {
		t.Errorf("turn %s, Bless %d; want Mira, Bless 2", currentName(e), remainingFX(t, e, bless))
	}
}

// T4: removing a source on its own turn and keeping its effect must not let
// the effect count down again on its own row that round (D75).
func TestT4KeptEffectTicksOncePerRound(t *testing.T) {
	e := newEnc()
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Goblin", "12", 7)
	bless := addFX(t, e, "Bless", mira, 3)
	must(t)(e.Start()) // R1 Mira
	must(t)(e.Next())  // Bless
	must(t)(e.Next())  // Goblin
	must(t)(e.Next())  // R2 Mira (3 -> 2)
	must(t)(e.Remove(mira, KeepEffects))
	if currentName(e) != "Bless" || remainingFX(t, e, bless) != 2 {
		t.Errorf("turn %s, Bless %d; want Bless at 2", currentName(e), remainingFX(t, e, bless))
	}
}

// T5: moving the turn holder earlier keeps its turn, and the next turn goes
// to the row that was next before the move, not to one that already acted.
func TestT5MovingEarlierResumesWhereItWas(t *testing.T) {
	e := newEnc()
	add(t, e, "Thorin", "18", 44)
	mira := add(t, e, "Mira", "15", 27)
	gob := add(t, e, "Goblin", "12", 7)
	add(t, e, "Orc", "10", 15)
	if _, _, err := e.AddCondition(mira, "Blessed", rounds(3), ""); err != nil {
		t.Fatal(err)
	}
	must(t)(e.Start()) // Thorin
	must(t)(e.Next())  // Mira (3 -> 2)
	must(t)(e.Next())  // Goblin
	must(t)(e.SetInitiative(gob, ini(t, "20"), AskToMoveEffects))
	if currentName(e) != "Goblin" {
		t.Fatalf("turn %s, want Goblin to keep it", currentName(e))
	}
	must(t)(e.Next())
	if currentName(e) != "Orc" || e.Round != 1 {
		t.Fatalf("turn %s round %d, want Orc round 1", currentName(e), e.Round)
	}
	must(t)(e.Next()) // R2 Goblin at 20
	must(t)(e.Next()) // R2 Thorin
	must(t)(e.Next()) // R2 Mira (2 -> 1)
	c, _ := e.Combatant(mira)
	if currentName(e) != "Mira" || e.Round != 2 || remainingOf(t, c, "Blessed") != 1 {
		t.Errorf("R2: turn %s round %d blessed %d", currentName(e), e.Round, remainingOf(t, c, "Blessed"))
	}
}

// T6: p straight after a Delay undoes the Delay, so the order isn't left
// broken and the next n doesn't skip anyone (D78).
func TestT6PreviousUndoesDelay(t *testing.T) {
	e, mira := delayFight(t)
	must(t)(e.SetInitiative(mira, ini(t, "11"), AskToMoveEffects))
	must(t)(e.Previous())
	c, _ := e.Combatant(mira)
	if currentName(e) != "Mira" || c.Initiative != ini(t, "15") {
		t.Fatalf("after p: turn %s init %s, want Mira at 15", currentName(e), c.Initiative)
	}
	must(t)(e.Next())
	if currentName(e) != "Goblin" || e.Round != 1 || remainingOf(t, c, "Blessed") != 2 {
		t.Errorf("turn %s round %d blessed %d; want Goblin round 1, Blessed 2", currentName(e), e.Round, remainingOf(t, c, "Blessed"))
	}
}

// zeroMarks strips the v3 per-row marks, as a v2 file would have none.
func zeroMarks(e *Encounter) {
	for _, c := range e.Combatants {
		c.StartedRound = 0
		for _, cond := range c.Conditions {
			cond.TickedRound = 0
		}
		for _, r := range c.Resources {
			r.ResetRound = 0
		}
	}
	for _, fx := range e.Effects {
		fx.StartedRound, fx.TickedRound, fx.Slot = 0, 0, 0
	}
}

// A v2 file resumed mid-round: rows before the turn holder have acted, and a
// v2 delayer still gets its turn without a second countdown.
func TestUpgradeFromV2(t *testing.T) {
	e, mira := delayFight(t)
	must(t)(e.SetInitiative(mira, ini(t, "11"), AskToMoveEffects)) // Goblin's turn
	zeroMarks(e)
	e.LegacyDelayed = []RowID{mira}
	e.Upgrade(2)
	if e.LegacyDelayed != nil || e.History != nil {
		t.Fatalf("legacy fields kept: delayed %v history %d", e.LegacyDelayed, len(e.History))
	}
	must(t)(e.Next())
	c, _ := e.Combatant(mira)
	if currentName(e) != "Mira" || e.Round != 1 || remainingOf(t, c, "Blessed") != 2 {
		t.Fatalf("turn %s round %d blessed %d, want Mira round 1 blessed 2", currentName(e), e.Round, remainingOf(t, c, "Blessed"))
	}
	// Moving Mira earlier now must not hand a turn back to Thorin.
	must(t)(e.SetInitiative(mira, ini(t, "20"), AskToMoveEffects))
	must(t)(e.Next())
	if currentName(e) != "Orc" {
		t.Errorf("turn %s, want Orc", currentName(e))
	}

	// Already current: nothing to do.
	before := orderNames(e)
	e.Upgrade(3)
	if orderNames(e) != before {
		t.Error("Upgrade(3) changed the encounter")
	}
}

// Upgrading a 3.5e fight pins effects to their source's slot (D76), and
// end-of-turn items of rows that already finished are marked counted.
func TestUpgradeFromV2FixedAnchor(t *testing.T) {
	e := newEnc35(t)
	add(t, e, "Thorin", "18", 44)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Goblin", "12", 7)
	bless, _, err := e.AddEffect(EffectSpec{Name: "Bless", SourceID: mira, Rounds: rounds(3), EndOfTurn: true})
	if err != nil {
		t.Fatal(err)
	}
	must(t)(e.Start())
	must(t)(e.Next()) // Bless
	must(t)(e.Next()) // Mira; Bless 3 -> 2
	zeroMarks(e)
	e.Upgrade(2)
	fx, _ := e.Effect(bless)
	if fx.Slot == 0 || fx.TickedRound != 1 {
		t.Errorf("Bless slot %d ticked %d, want pinned and counted in round 1", fx.Slot, fx.TickedRound)
	}
}

// Editing a pinned effect's own initiative frees it from its source's slot.
func TestEditingEffectInitiativeClearsSlot(t *testing.T) {
	e := newEnc35(t)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Thorin", "15", 44)
	add(t, e, "Goblin", "9", 7)
	bless := addFX(t, e, "Bless", mira, 3)
	must(t)(e.SetInitiative(mira, ini(t, "11"), LeaveEffects))
	fx, _ := e.Effect(bless)
	if fx.Slot == 0 || orderNames(e) != "Bless,Thorin,Mira,Goblin" {
		t.Fatalf("slot %d order %s", fx.Slot, orderNames(e))
	}
	must(t)(e.SetInitiative(bless, ini(t, "9"), AskToMoveEffects))
	if fx.Slot != 0 || orderNames(e) != "Thorin,Mira,Goblin,Bless" {
		t.Errorf("slot %d order %s, want Bless after Goblin", fx.Slot, orderNames(e))
	}
}

// p over a MoveEffects Delay puts both rows back and returns the turn to the
// effect (T2, D78).
func TestT2Rewinds(t *testing.T) {
	e := newEnc35(t)
	add(t, e, "Thorin", "18", 44)
	mira := add(t, e, "Mira", "15", 27)
	add(t, e, "Goblin", "12", 7)
	bless := addFX(t, e, "Bless", mira, 3)
	must(t)(e.Start())
	must(t)(e.Next()) // Bless (3 -> 2)
	must(t)(e.SetInitiative(mira, ini(t, "8"), MoveEffects))
	evs := must(t)(e.Previous())
	wantKinds(t, evs, "InitiativeChanged", "InitiativeChanged", "TurnRewound")
	if currentName(e) != "Bless" || orderNames(e) != "Thorin,Bless,Mira,Goblin" || remainingFX(t, e, bless) != 2 {
		t.Fatalf("after p: turn %s order %s Bless %d", currentName(e), orderNames(e), remainingFX(t, e, bless))
	}
	must(t)(e.Next())
	if currentName(e) != "Mira" || remainingFX(t, e, bless) != 2 {
		t.Errorf("turn %s Bless %d, want Mira, Bless 2", currentName(e), remainingFX(t, e, bless))
	}
}

// p after a move earlier steps back to the mover, and n goes forward again to
// the same row (T5).
func TestT5Rewinds(t *testing.T) {
	e := newEnc()
	add(t, e, "Thorin", "18", 44)
	add(t, e, "Mira", "15", 27)
	gob := add(t, e, "Goblin", "12", 7)
	add(t, e, "Orc", "10", 15)
	must(t)(e.Start())
	must(t)(e.Next())
	must(t)(e.Next()) // Goblin
	must(t)(e.SetInitiative(gob, ini(t, "20"), AskToMoveEffects))
	must(t)(e.Next()) // Orc
	must(t)(e.Previous())
	if currentName(e) != "Goblin" {
		t.Fatalf("after p: %s", currentName(e))
	}
	must(t)(e.Next())
	if currentName(e) != "Orc" || e.Round != 1 {
		t.Errorf("turn %s round %d, want Orc round 1", currentName(e), e.Round)
	}
}

// A turn-reset resource resets once a round, even when a Delay gives its
// owner a second turn, and p restores the reset mark.
func TestResourceResetsOncePerRound(t *testing.T) {
	e, mira := delayFight(t)
	one := 1
	c, _ := e.Combatant(mira)
	c.Resources = append(c.Resources, &Resource{Name: "Rxn", Current: 1, Max: &one, ResetOnTurn: true, ResetRound: 1})
	c.Resources[0].Current = 0 // used on her first turn
	must(t)(e.SetInitiative(mira, ini(t, "11"), AskToMoveEffects))
	must(t)(e.Next()) // her second turn
	if c.Resources[0].Current != 0 {
		t.Fatalf("Rxn reset twice in one round: %d", c.Resources[0].Current)
	}
	must(t)(e.Next()) // Orc
	must(t)(e.Next()) // R2 Thorin
	must(t)(e.Next()) // Goblin
	must(t)(e.Next()) // Mira: resets
	if c.Resources[0].Current != 1 || c.Resources[0].ResetRound != 2 {
		t.Fatalf("R2: Rxn %d reset %d", c.Resources[0].Current, c.Resources[0].ResetRound)
	}
	c.Resources[0].Current = 0
	must(t)(e.Previous()) // back to Goblin: the value from before the reset and the old mark
	if c.Resources[0].Current != 0 || c.Resources[0].ResetRound != 1 {
		t.Errorf("after p: Rxn %d reset %d, want 0 and 1", c.Resources[0].Current, c.Resources[0].ResetRound)
	}
}
