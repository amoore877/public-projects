package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/store"
)

// blockArchives takes every archive name for the clock's second, so both
// Archive and SaveArchive fail; the returned func frees them.
func blockArchives(t *testing.T, c *clock) func() {
	t.Helper()
	stem := "dmct-state-" + c.now.Format("20060102-150405")
	var made []string
	for n := 1; n < 1000; n++ {
		name := stem
		if n > 1 {
			name = fmt.Sprintf("%s-%d", stem, n)
		}
		p := name + ".json"
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		made = append(made, p)
	}
	return func() {
		for _, p := range made {
			os.Remove(p)
		}
	}
}

func TestUnarchivedEndIsNeverOverwritten(t *testing.T) {
	c, cfg := setup(t)
	s, _ := open(t, cfg)
	apply(t, s, addOp("Orc", 10, 15))
	apply(t, s, start)
	free := blockArchives(t, c)
	out, err := s.Apply(end)
	if err != nil || out.SaveErr == nil || out.ArchivedTo != "" {
		t.Fatalf("end: out=%+v err=%v, want an archive error", out, err)
	}
	// The next change can't save while the ended fight is unarchived.
	out, err = s.Apply(addOp("Goblin", 12, 7))
	if err != nil || out.SaveErr == nil || !strings.Contains(out.SaveErr.Error(), "isn't archived") {
		t.Fatalf("add: out=%+v err=%v", out, err)
	}
	enc, _ := store.Load(DefaultStatePath, nil)
	if enc == nil || enc.Status != combat.Ended || enc.Combatants[0].Name != "Orc" {
		t.Fatalf("state file lost the ended fight: %+v", enc)
	}
	free()
	// Once archiving works again, the ended fight is archived first.
	apply(t, s, addOp("Kobold", 8, 5))
	archives, _ := filepath.Glob("dmct-state-*.json")
	if len(archives) != 1 {
		t.Fatalf("archives %v", archives)
	}
	arch, err := store.Load(archives[0], nil)
	if err != nil || arch.Status != combat.Ended || arch.Combatants[0].Name != "Orc" {
		t.Fatalf("archive %+v %v", arch, err)
	}
	enc, _ = store.Load(DefaultStatePath, nil)
	if enc.Status != combat.Setup || len(enc.Combatants) != 2 {
		t.Fatalf("state %+v", enc)
	}
}

func TestFailedSaveAtEndArchivesFromMemory(t *testing.T) {
	_, cfg := setup(t)
	s, _ := open(t, cfg)
	apply(t, s, addOp("Orc", 10, 15))
	apply(t, s, start)
	// A directory where the temp file goes makes Save fail but not SaveArchive.
	if err := os.Mkdir(DefaultStatePath+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := s.Apply(end)
	if err != nil || out.ArchivedTo == "" {
		t.Fatalf("end: out=%+v err=%v", out, err)
	}
	arch, _ := store.Load(out.ArchivedTo, nil)
	if arch == nil || arch.Status != combat.Ended {
		t.Fatalf("archive %+v", arch)
	}
}

func TestRestartAfterEndKeepsCarriedPCs(t *testing.T) {
	_, cfg := setup(t)
	s, _ := open(t, cfg)
	apply(t, s, func(e *combat.Encounter) ([]combat.Event, error) {
		_, evs, err := e.Add(combat.CombatantSpec{Name: "Thorin", Kind: combat.PC, Initiative: combat.InitiativeFromInt(18), MaxHP: 44})
		return evs, err
	})
	apply(t, s, addOp("Goblin", 12, 7))
	apply(t, s, start)
	// Crash between saving the Ended state and archiving it.
	if _, err := s.enc.EndWith(true); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(DefaultStatePath, s.enc); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, resumed := open(t, cfg)
	e := s2.Encounter()
	if resumed || e.Status != combat.Setup || len(e.Combatants) != 1 || e.Combatants[0].Name != "Thorin" {
		t.Fatalf("resumed=%v encounter=%+v", resumed, e)
	}
	saved, _ := store.Load(DefaultStatePath, nil)
	if saved == nil || len(saved.Combatants) != 1 {
		t.Fatalf("carried party not saved: %+v", saved)
	}
}
