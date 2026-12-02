package combat

import "testing"

// Members removed during Setup are prep fixes, not losses: they don't count
// toward the morale cue. Removed once the fight is on, they still do (D87).
func TestMoraleIgnoresSetupRemovals(t *testing.T) {
	e := New(fixedClock())
	_, _, _ = e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
	gids, _, _ := e.AddGroup(GroupSpec{CombatantSpec: CombatantSpec{Name: "Goblin", Initiative: ini(t, "12"), MaxHP: 7}, Count: 4})
	if _, err := e.Remove(gids[2], KeepEffects); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Remove(gids[3], KeepEffects); err != nil {
		t.Fatal(err)
	}
	if got := e.Groups["Goblin"]; got != 2 {
		t.Fatalf("Groups[Goblin] after two Setup removals = %d, want 2", got)
	}
	if _, err := e.Start(); err != nil {
		t.Fatal(err)
	}
	thorin := e.Combatants[0].ID
	_, _ = e.Damage(thorin, 1)
	if evs := Morale(e); len(evs) != 0 {
		t.Fatalf("morale fired with every goblin standing: %v", evs)
	}
	// One of the two down is half the group: it fires, out of 2.
	_, _ = e.Damage(gids[0], 7)
	evs := Morale(e)
	if len(evs) != 1 {
		t.Fatalf("expected one MoraleNoted, got %v", evs)
	}
	if mn := evs[0].(MoraleNoted); mn.Down != 1 || mn.Total != 2 {
		t.Errorf("MoraleNoted = %+v, want 1 of 2", mn)
	}
}

// Removing the whole group in Setup forgets it, and re-adding a removed
// name counts it once.
func TestMoraleSetupRemoveAndReadd(t *testing.T) {
	e := New(fixedClock())
	gids, _, _ := e.AddGroup(GroupSpec{CombatantSpec: CombatantSpec{Name: "Goblin", Initiative: ini(t, "12"), MaxHP: 7}, Count: 2})
	for _, id := range gids {
		if _, err := e.Remove(id, KeepEffects); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := e.Groups["Goblin"]; ok {
		t.Fatalf("Groups = %v, want Goblin gone", e.Groups)
	}
	_, _, _ = e.Add(CombatantSpec{Name: "Goblin 1", Initiative: ini(t, "12"), MaxHP: 7})
	_, _, _ = e.Add(CombatantSpec{Name: "Goblin 2", Initiative: ini(t, "11"), MaxHP: 7})
	if got := e.Groups["Goblin"]; got != 2 {
		t.Errorf("Groups[Goblin] after re-adding = %d, want 2", got)
	}
}
