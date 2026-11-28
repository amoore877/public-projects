package combat

import (
	"errors"
	"testing"
)

func TestAmountsAreBounded(t *testing.T) {
	e := newEnc()
	id := add(t, e, "Orc", "10", 15)
	_, err := e.Heal(id, MaxAmount+1)
	wantErr(t, err, ErrInvalid)
	_, err = e.SetMaxHP(id, MaxAmount+1)
	wantErr(t, err, ErrInvalid)
	_, _, err = e.Add(CombatantSpec{Name: "Tarrasque", MaxHP: MaxAmount + 1})
	wantErr(t, err, ErrInvalid)
	_, _, err = e.Add(CombatantSpec{Name: "Tarrasque", MaxHP: 5, TempHP: MaxAmount + 1})
	wantErr(t, err, ErrInvalid)
	_, _, err = e.AddTimer("Bell", MaxAmount+1)
	wantErr(t, err, ErrInvalid)

	// Stacking adds saturate instead of overflowing.
	for i := 0; i < 3; i++ {
		must(t)(e.AddTempHP(id, MaxAmount))
	}
	c, _ := e.Combatant(id)
	if c.TempHP != MaxAmount {
		t.Errorf("temp HP %d", c.TempHP)
	}

	_, err = e.SetResource(id, "Ammo", MaxAmount+1, nil, false)
	wantErr(t, err, ErrInvalid)
	m := MaxAmount + 1
	_, err = e.SetResource(id, "LA", 1, &m, false)
	wantErr(t, err, ErrInvalid)
	must(t)(e.SetResource(id, "Ammo", 5, nil, false))
	must(t)(e.AdjustResource(id, "Ammo", int(^uint(0)>>1)))
	if r := findResource(c, "Ammo"); r.Current != MaxAmount {
		t.Errorf("ammo %d", r.Current)
	}
	must(t)(e.AdjustResource(id, "Ammo", -int(^uint(0)>>1)))
	if r := findResource(c, "Ammo"); r.Current != 0 {
		t.Errorf("ammo %d", r.Current)
	}
}

func TestNonlethalSaturates(t *testing.T) {
	e := newEnc()
	if _, err := e.SetRuleset("3.5e"); err != nil {
		t.Fatal(err)
	}
	id := add(t, e, "Orc", "10", 15)
	must(t)(e.NonlethalDamage(id, MaxAmount))
	must(t)(e.NonlethalDamage(id, MaxAmount))
	c, _ := e.Combatant(id)
	if c.Nonlethal != MaxAmount {
		t.Errorf("nonlethal %d", c.Nonlethal)
	}
}

func TestControlCharactersAreStripped(t *testing.T) {
	e := newEnc()
	id, _, err := e.Add(CombatantSpec{Name: "Orc\x1b[2J\x07", MaxHP: 5, Note: "line\none"})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := e.Combatant(id)
	if c.Name != "Orc [2J" || c.Note != "line one" {
		t.Errorf("name %q note %q", c.Name, c.Note)
	}
	must(t)(e.Rename(id, "\tGoblin\r"))
	if c.Name != "Goblin" {
		t.Errorf("renamed %q", c.Name)
	}
	_, err = e.Rename(id, "\x1b\x07")
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("control-only rename: %v", err)
	}
}
