package combat

import (
	"strings"
	"testing"
)

func TestCues(t *testing.T) {
	e := New(fixedClock())
	thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
	mira, _, _ := e.Add(CombatantSpec{Name: "Mira", Kind: PC, Initiative: ini(t, "14"), MaxHP: 27})
	dragon, _, _ := e.Add(CombatantSpec{Name: "Dragon", Kind: NPC, Initiative: ini(t, "12"), MaxHP: 200})

	// Validation errors.
	if _, _, err := e.AddCue("   ", CueAfterEach); err == nil {
		t.Error("expected error for blank cue name")
	}
	if _, _, err := e.AddCue("Bad", "bogus"); err == nil {
		t.Error("expected error for invalid cue trigger")
	}
	if _, _, err := e.AddCue("Bad", CueAfterCombatant(999)); err == nil {
		t.Error("expected error for unknown combatant cue trigger")
	}

	cPCs, evs, err := e.AddCue("Legendary action (Dragon)", CueAfterPCs)
	if err != nil {
		t.Fatalf("AddCue pcs: %v", err)
	}
	if ev := evs[0].(CueAdded); ev.After != "PC turns" || ev.Name != "Legendary action (Dragon)" {
		t.Errorf("CueAdded = %+v", ev)
	}
	cEach, _, err := e.AddCue("Lair check", CueAfterEach)
	if err != nil {
		t.Fatalf("AddCue each: %v", err)
	}
	cNPCs, _, err := e.AddCue("NPC check", CueAfterNPCs)
	if err != nil {
		t.Fatalf("AddCue npcs: %v", err)
	}
	cThorin, evs, err := e.AddCue("Bless check", CueAfterCombatant(thorin))
	if err != nil {
		t.Fatalf("AddCue combatant: %v", err)
	}
	if ev := evs[0].(CueAdded); ev.After != "Thorin" {
		t.Errorf("CueAdded combatant = %+v", ev)
	}

	// Start does not fire after-turn cues.
	startEvs, err := e.Start()
	if err != nil {
		t.Fatal(err)
	}
	if got := CuesFor(e, startEvs); len(got) != 0 {
		t.Errorf("Start should not fire after-turn cues, got %v", got)
	}

	// Next leaves Thorin (PC): fires cPCs, cEach, cThorin (not cNPCs).
	evs, err = e.Next()
	if err != nil {
		t.Fatal(err)
	}
	got := CuesFor(e, evs)
	if len(got) != 3 || !containsID(got, cPCs) || !containsID(got, cEach) || !containsID(got, cThorin) || containsID(got, cNPCs) {
		t.Errorf("after Thorin cues = %v, want {%d,%d,%d}", got, cPCs, cEach, cThorin)
	}

	// Next leaves Mira (PC): fires cPCs, cEach (not cThorin or cNPCs).
	evs, err = e.Next()
	if err != nil {
		t.Fatal(err)
	}
	got = CuesFor(e, evs)
	if len(got) != 2 || !containsID(got, cPCs) || !containsID(got, cEach) {
		t.Errorf("after Mira cues = %v, want {%d,%d}", got, cPCs, cEach)
	}

	// Next leaves Dragon (NPC): fires cEach, cNPCs.
	evs, err = e.Next()
	if err != nil {
		t.Fatal(err)
	}
	got = CuesFor(e, evs)
	if len(got) != 2 || !containsID(got, cEach) || !containsID(got, cNPCs) {
		t.Errorf("after Dragon cues = %v, want {%d,%d}", got, cEach, cNPCs)
	}

	// Removing Thorin removes Thorin-tied cue in the same op.
	remEvs, err := e.Remove(thorin, KeepEffects)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Cue(cThorin); ok {
		t.Error("cue tied to removed combatant should be gone")
	}
	foundCueRemoved := false
	for _, ev := range remEvs {
		if cr, ok := ev.(CueRemoved); ok && cr.ID == cThorin {
			foundCueRemoved = true
		}
	}
	if !foundCueRemoved {
		t.Errorf("expected CueRemoved event on Remove, got %#v", remEvs)
	}

	// Cancel remaining cue explicitly.
	if _, err := e.RemoveCue(cEach); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RemoveCue(cEach); err == nil {
		t.Error("removing already-removed cue should fail")
	}

	// Cues do not carry over to next fight.
	_ = mira
	_ = dragon
	next := e.NextEncounter(true)
	if len(next.Cues) != 0 {
		t.Errorf("cues should not carry over, got %v", next.Cues)
	}
}

func TestDamageReminders(t *testing.T) {
	// 5e built-in: concentration save DC max(10, half).
	e := New(fixedClock())
	mira, _, _ := e.Add(CombatantSpec{Name: "Mira", Kind: PC, Initiative: ini(t, "15"), MaxHP: 40, TempHP: 5})
	thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
	_, _, _ = e.AddCondition(mira, "Concentrating", nil, "")
	_, _ = e.Start()

	// 8 damage -> half = 4 -> DC 10 (hits temp HP + HP, still fires).
	evs, _ := e.Damage(mira, 8)
	rems := Reminders(e, evs)
	if len(rems) != 1 || rems[0] != "Mira: concentration save DC 10" {
		t.Errorf("5e low dmg reminders = %v", rems)
	}

	// 25 damage -> half = 12 -> DC 12.
	evs, _ = e.Damage(mira, 25)
	rems = Reminders(e, evs)
	if len(rems) != 1 || rems[0] != "Mira: concentration save DC 12" {
		t.Errorf("5e high dmg reminders = %v", rems)
	}

	// 0 damage or healing -> no reminder.
	evs, _ = e.Damage(mira, 0)
	if got := Reminders(e, evs); len(got) != 0 {
		t.Errorf("0 damage should not remind: %v", got)
	}
	evs, _ = e.Heal(mira, 10)
	if got := Reminders(e, evs); len(got) != 0 {
		t.Errorf("heal should not remind: %v", got)
	}

	// Concentration tie (D79) on Thorin counts as Concentrating.
	ten := 10
	_, _, err := e.AddEffect(EffectSpec{Name: "Bless", SourceID: thorin, Rounds: &ten, Tie: TieConc, Targets: []RowID{mira}})
	if err != nil {
		t.Fatal(err)
	}
	evs, _ = e.Damage(thorin, 22)
	rems = Reminders(e, evs)
	if len(rems) != 1 || rems[0] != "Thorin: concentration save DC 11" {
		t.Errorf("TieConc reminder = %v", rems)
	}

	// 3.5e built-in: Concentration check DC 10 + dmg; nonlethal does not fire.
	e35 := New(fixedClock())
	_, _ = e35.SetRuleset("3.5e")
	mialee, _, _ := e35.Add(CombatantSpec{Name: "Mialee", Kind: PC, Initiative: ini(t, "14"), MaxHP: 30})
	_, _, _ = e35.AddCondition(mialee, "Concentrating", nil, "")
	_, _ = e35.Start()

	evs, _ = e35.Damage(mialee, 7)
	rems = Reminders(e35, evs)
	if len(rems) != 1 || rems[0] != "Mialee: Concentration check DC 17" {
		t.Errorf("3.5e dmg reminder = %v", rems)
	}
	evs, _ = e35.NonlethalDamage(mialee, 7)
	if got := Reminders(e35, evs); len(got) != 0 {
		t.Errorf("nonlethal should not trigger damage reminder: %v", got)
	}
}

func TestReminderTemplateValidation(t *testing.T) {
	good := []string{
		`{"name":"t1","reminders":[{"condition":"Focused","text":"{name}: DC {max(10, half)} or {min(dmg - 2, 20) + 1}"}]}`,
		`{"name":"t2","reminders":[{"condition":"Blessed","text":"{name} took {dmg} ({half})"}]}`,
	}
	for _, raw := range good {
		if _, err := ParseRuleset([]byte(raw)); err != nil {
			t.Errorf("expected valid ruleset %s, got error: %v", raw, err)
		}
	}

	bad := []string{
		`{"name":"b1","reminders":[{"condition":"","text":"hi"}]}`,
		`{"name":"b2","reminders":[{"condition":"X","text":""}]}`,
		`{"name":"b3","reminders":[{"condition":"X","text":"{unclosed"}]}`,
		`{"name":"b4","reminders":[{"condition":"X","text":"{name"} ]}`,
		`{"name":"b5","reminders":[{"condition":"X","text":"stray }"}]}`,
		`{"name":"b6","reminders":[{"condition":"X","text":"{}"}]}`,
		`{"name":"b7","reminders":[{"condition":"X","text":"{name + 1}"}]}`,
		`{"name":"b8","reminders":[{"condition":"X","text":"{dmg * 2}"}]}`,
		`{"name":"b9","reminders":[{"condition":"X","text":"{max(10)}"}]}`,
		`{"name":"b10","reminders":[{"condition":"X","text":"{max(10, 20, 30)}"}]}`,
		`{"name":"b11","reminders":[{"condition":"X","text":"{foo}"}]}`,
	}
	for _, raw := range bad {
		if _, err := ParseRuleset([]byte(raw)); err == nil {
			t.Errorf("expected invalid ruleset %s to fail", raw)
		}
	}
}

func TestReadiedActions(t *testing.T) {
	e := New(fixedClock())
	thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
	g1, _, _ := e.Add(CombatantSpec{Name: "Goblin 1", Kind: NPC, Initiative: ini(t, "12.4"), MaxHP: 7})
	g2, _, _ := e.Add(CombatantSpec{Name: "Goblin 2", Kind: NPC, Initiative: ini(t, "12.3"), MaxHP: 7})
	_, _ = e.Start()

	// Self-trigger is refused.
	if _, _, err := e.Ready(thorin, thorin, "nope"); err == nil {
		t.Error("expected error when trigger == readier")
	}

	condID, evs, err := e.Ready(thorin, g2, "axe when it moves")
	if err != nil {
		t.Fatalf("Ready: %v", err)
	}
	if ca := evs[0].(ConditionApplied); ca.Condition != "Readied" || ca.Trigger != "Goblin 2" || ca.Note != "axe when it moves" {
		t.Errorf("ConditionApplied = %+v", ca)
	}

	// Next -> Goblin 1 (not trigger).
	evs, _ = e.Next()
	if cues := CuesFor(e, evs); len(cues) != 0 {
		t.Errorf("Goblin 1 should not trigger readied cue: %v", cues)
	}

	// Next -> Goblin 2 (trigger!): fires condID cue.
	evs, _ = e.Next()
	if cues := CuesFor(e, evs); len(cues) != 1 || cues[0] != condID {
		t.Errorf("Goblin 2 should trigger readied cue %d, got %v", condID, cues)
	}

	// JustBefore between Goblin 1 (12.4) and Goblin 2 (12.3) -> 12.31.
	jb, ok := e.JustBefore(g2, thorin)
	if !ok || jb.String() != "12.31" {
		t.Errorf("JustBefore(g2, thorin) = %v (%v), want 12.31", jb, ok)
	}
	// JustBefore Goblin 1 (12.4) with Thorin ignored -> 12.5.
	jb1, ok := e.JustBefore(g1, thorin)
	if !ok || jb1.String() != "12.5" {
		t.Errorf("JustBefore(g1, thorin) = %v (%v), want 12.5", jb1, ok)
	}

	// UseReadied removes Readied and returns trigger metadata.
	useEvs, err := e.UseReadied(thorin)
	if err != nil {
		t.Fatalf("UseReadied: %v", err)
	}
	ru := useEvs[0].(ReadiedUsed)
	if ru.Target != "Thorin" || ru.TriggerID != g2 || ru.Trigger != "Goblin 2" {
		t.Errorf("ReadiedUsed = %+v", ru)
	}
	if _, err := e.UseReadied(thorin); err == nil {
		t.Error("second UseReadied should fail")
	}

	// Unused readied expires at start of Thorin's next turn.
	_, _, err = e.Ready(thorin, g2, "second ready")
	if err != nil {
		t.Fatal(err)
	}
	evs, _ = e.Next() // wraps to Round 2, Thorin's turn -> expires
	expired := false
	for _, ev := range evs {
		if ce, ok := ev.(ConditionExpired); ok && ce.TargetID == thorin && ce.Condition == "Readied" {
			expired = true
		}
	}
	if !expired {
		t.Errorf("Readied should expire on Thorin's next turn: %#v", evs)
	}

	// Removing trigger clears TriggerID while keeping Readied condition.
	_, _, _ = e.Ready(thorin, g2, "watch g2")
	_, _ = e.Remove(g2, KeepEffects)
	th, _ := e.Combatant(thorin)
	cond, ok := th.FindCondition("Readied")
	if !ok || cond.TriggerID != 0 {
		t.Errorf("removing trigger should keep Readied with TriggerID=0, got %+v", cond)
	}
}

func TestMoraleCue(t *testing.T) {
	e := New(fixedClock())
	_, _, _ = e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
	gids, _, _ := e.AddGroup(GroupSpec{CombatantSpec: CombatantSpec{Name: "Goblin", Initiative: ini(t, "12"), MaxHP: 7}, Count: 4})

	// Setup doesn't trigger morale.
	_, _ = e.Damage(gids[0], 7)
	_, _ = e.Damage(gids[1], 7)
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("Setup should not fire morale: %v", evs)
	}
	_, _ = e.Heal(gids[0], 7)
	_, _ = e.Heal(gids[1], 7)
	_, _ = e.Start()

	// 1 of 4 down -> no cue.
	_, _ = e.Damage(gids[0], 7)
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("1/4 should not fire morale: %v", evs)
	}
	// Removing the already-down goblin still leaves 1 of 4 down -> no cue!
	_, _ = e.Remove(gids[0], KeepEffects)
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("removing already-down goblin should still be 1/4: %v", evs)
	}
	// Removing a second goblin -> 2 of 4 down -> FIRES once!
	_, _ = e.Remove(gids[1], KeepEffects)
	evs := Morale(e)
	if len(evs) != 1 {
		t.Fatalf("expected 1 MoraleNoted, got %v", evs)
	}
	mn := evs[0].(MoraleNoted)
	if mn.Group != "Goblin" || mn.Down != 2 || mn.Total != 4 {
		t.Errorf("MoraleNoted = %+v", mn)
	}
	// Dropping a third goblin does NOT fire again.
	_, _ = e.Damage(gids[2], 7)
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("morale should fire only once per group, got %v", evs)
	}

	// :morale off suppresses future groups.
	if _, err := e.SetMorale(false); err != nil {
		t.Fatal(err)
	}
	oids, _, _ := e.AddGroup(GroupSpec{CombatantSpec: CombatantSpec{Name: "Orc", Initiative: ini(t, "10"), MaxHP: 10}, Count: 2})
	_, _ = e.Damage(oids[0], 10)
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("morale off should suppress Orcs: %v", evs)
	}
	if _, err := e.SetMorale(true); err != nil {
		t.Fatal(err)
	}
	if evs := Morale(e); len(evs) != 1 || evs[0].(MoraleNoted).Group != "Orc" {
		t.Errorf("morale back on should fire for Orcs: %v", evs)
	}

	// Rename adjusts group count so renaming isn't mistaken for going down.
	wids, _, _ := e.AddGroup(GroupSpec{CombatantSpec: CombatantSpec{Name: "Wolf", Initiative: ini(t, "11"), MaxHP: 11}, Count: 2})
	_, _ = e.Rename(wids[0], "Alpha Wolf")
	if evs := Morale(e); len(evs) != 0 {
		t.Errorf("renaming a wolf shouldn't trigger morale: %v", evs)
	}

	if PluralGroup("Goblin") != "Goblins" || PluralGroup("Boss") != "Boss" || !strings.HasPrefix(PluralGroup("Orc"), "Orcs") {
		t.Errorf("PluralGroup unexpected")
	}
}
