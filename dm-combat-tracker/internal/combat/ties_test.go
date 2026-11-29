package combat

import (
	"errors"
	"reflect"
	"testing"
)

func tiedFX(t *testing.T, e *Encounter, name string, src RowID, tie Tie) RowID {
	t.Helper()
	id, evs, err := e.AddEffect(EffectSpec{Name: name, SourceID: src, Rounds: rounds(10), Tie: tie})
	if err != nil {
		t.Fatal(err)
	}
	if ev, ok := evs[0].(EffectStarted); !ok || ev.Tie != tie {
		t.Fatalf("EffectStarted = %+v", evs[0])
	}
	return id
}

// What breaks a concentration tie (TE2): going down, a listed condition, or
// a second concentration effect. Nothing is ended (TE3).
func TestBrokenTies(t *testing.T) {
	e := newEnc()
	mira := add(t, e, "Mira", "15", 27)
	gob := add(t, e, "Goblin", "12", 7)
	sg := tiedFX(t, e, "Spirit Guardians", mira, TieConc)
	tiedFX(t, e, "Mage Hand", mira, TieSource)
	must(t)(e.Start())

	if got := BrokenTies(e, must(t)(e.Damage(mira, 5))); got != nil {
		t.Errorf("damage that doesn't drop her: %v", got)
	}
	if got := BrokenTies(e, must(t)(e.Damage(gob, 9))); got != nil {
		t.Errorf("someone else going down: %v", got)
	}
	evs := must(t)(e.Damage(mira, 30))
	want := []BrokenTie{{Effect: sg, Reason: "Mira is down"}}
	if got := BrokenTies(e, evs); !reflect.DeepEqual(got, want) {
		t.Errorf("down: %v, want %v", got, want)
	}
	if _, ok := e.Effect(sg); !ok {
		t.Fatal("a broken tie must not end the effect")
	}

	_, evs, err := e.AddCondition(mira, "stunned", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := BrokenTies(e, evs); len(got) != 1 || got[0].Reason != "Mira is stunned" {
		t.Errorf("stunned: %v", got)
	}
	_, evs, _ = e.AddCondition(mira, "Prone", nil, "")
	if got := BrokenTies(e, evs); got != nil {
		t.Errorf("prone doesn't break concentration: %v", got)
	}

	// A second concentration effect asks about the first, not itself.
	_, evs, err = e.AddEffect(EffectSpec{Name: "Bless", SourceID: mira, Rounds: rounds(10), Tie: TieConc})
	if err != nil {
		t.Fatal(err)
	}
	got := BrokenTies(e, evs)
	if len(got) != 1 || got[0].Effect != sg || got[0].Reason != "Mira now concentrates on Bless" {
		t.Errorf("second concentration: %v", got)
	}
	if !e.HasTied([]RowID{sg}) || e.HasTied(nil) {
		t.Error("HasTied")
	}
}

func TestTiedEffectNeedsASource(t *testing.T) {
	e := newEnc()
	at := ini(t, "10")
	_, _, err := e.AddEffect(EffectSpec{Name: "Fog", Initiative: &at, Tie: TieConc})
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("unsourced conc: %v", err)
	}
	mira := add(t, e, "Mira", "15", 27)
	_, _, err = e.AddEffect(EffectSpec{Name: "Fog", SourceID: mira, Tie: "maybe"})
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown tie: %v", err)
	}
}

// 3.5e lists its own breakers, including the dying health state.
func TestBrokenTies35(t *testing.T) {
	e := newEnc35(t)
	mira := add(t, e, "Mira", "15", 27)
	sg := tiedFX(t, e, "Silence", mira, TieConc)
	must(t)(e.Start())
	got := BrokenTies(e, must(t)(e.Damage(mira, 30)))
	if len(got) != 1 || got[0].Effect != sg || got[0].Reason != "Mira is dying" {
		t.Errorf("dying: %v", got)
	}
}
