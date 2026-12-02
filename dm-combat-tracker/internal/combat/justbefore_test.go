package combat

import "testing"

// JustBefore only offers a value that really puts the readier right before
// its trigger; when none exists it says so instead of a value that lands
// after the trigger or ahead of a row tied with it.
func TestJustBeforeRefusesImpossiblePlacements(t *testing.T) {
	order := func(e *Encounter) []string {
		var out []string
		for _, r := range e.Order() {
			out = append(out, r.Name())
		}
		return out
	}

	t.Run("no gap above the trigger", func(t *testing.T) {
		e := New(fixedClock())
		thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
		_, _, _ = e.Add(CombatantSpec{Name: "Ogre", Initiative: ini(t, "10.001"), MaxHP: 50})
		gob, _, _ := e.Add(CombatantSpec{Name: "Goblin", Initiative: ini(t, "10"), MaxHP: 7})
		if v, ok := e.JustBefore(gob, thorin); ok {
			t.Errorf("JustBefore = %v, true; want false (no room between 10.001 and 10)", v)
		}
	})

	t.Run("tied row ahead of the trigger", func(t *testing.T) {
		e := New(fixedClock())
		thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
		_, _, _ = e.Add(CombatantSpec{Name: "Ogre", Initiative: ini(t, "10"), MaxHP: 50})
		gob, _, _ := e.Add(CombatantSpec{Name: "Goblin", Initiative: ini(t, "10"), MaxHP: 7})
		if got := order(e); got[1] != "Ogre" || got[2] != "Goblin" {
			t.Fatalf("order = %v, want Ogre ahead of Goblin", got)
		}
		if v, ok := e.JustBefore(gob, thorin); ok {
			t.Errorf("JustBefore = %v, true; want false (any value above 10 passes Ogre too)", v)
		}
	})

	t.Run("tied row behind the trigger is fine", func(t *testing.T) {
		e := New(fixedClock())
		thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
		gob, _, _ := e.Add(CombatantSpec{Name: "Goblin", Initiative: ini(t, "10"), MaxHP: 7})
		_, _, _ = e.Add(CombatantSpec{Name: "Ogre", Initiative: ini(t, "10"), MaxHP: 50})
		v, ok := e.JustBefore(gob, thorin)
		if !ok || v.String() != "10.1" {
			t.Fatalf("JustBefore = %v, %v; want 10.1", v, ok)
		}
		if _, err := e.SetInitiativeDirect(thorin, v); err != nil {
			t.Fatal(err)
		}
		if got := order(e); got[0] != "Thorin" || got[1] != "Goblin" {
			t.Errorf("order = %v, want Thorin right before Goblin", got)
		}
	})

	t.Run("a gap of 0.002 still fits", func(t *testing.T) {
		e := New(fixedClock())
		thorin, _, _ := e.Add(CombatantSpec{Name: "Thorin", Kind: PC, Initiative: ini(t, "18"), MaxHP: 40})
		_, _, _ = e.Add(CombatantSpec{Name: "Ogre", Initiative: ini(t, "10.002"), MaxHP: 50})
		gob, _, _ := e.Add(CombatantSpec{Name: "Goblin", Initiative: ini(t, "10"), MaxHP: 7})
		if v, ok := e.JustBefore(gob, thorin); !ok || v.String() != "10.001" {
			t.Errorf("JustBefore = %v, %v; want 10.001", v, ok)
		}
	})
}
