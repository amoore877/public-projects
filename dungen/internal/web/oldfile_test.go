package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
	"github.com/amoore877/public-projects/dungen/internal/edit"
)

// The editor loads and edits a real version 1 file (no winding or merge)
// instead of panicking in /api/map or on save.
func TestServesVersion1File(t *testing.T) {
	data, err := os.ReadFile("../dungeon/testdata/v1-79ee4e9.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(s)
	rec, st := do(t, srv, "GET", "/api/map", "", nil)
	if rec.Code != 200 || len(st.Rooms) != 8 {
		t.Fatalf("map: %d, %d rooms", rec.Code, len(st.Rooms))
	}
	rec, st = do(t, srv, "POST", "/api/edit", `{"op":"note","room":1,"note":"old door"}`, nil)
	if rec.Code != 200 || st.Rooms[0].Note != "old door" {
		t.Fatalf("note: %d", rec.Code)
	}
	if _, err := edit.Open(path); err != nil {
		t.Fatalf("reopen after save: %v", err)
	}
}

// A huge add-room size is refused promptly; it used to overflow the bounds
// check and hang the server while holding its lock.
func TestHugeAddRoomRefused(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 1})
	done := make(chan int, 1)
	go func() {
		rec, _ := do(t, srv, "POST", "/api/edit", `{"op":"add-room","x":1,"y":1,"w":9223372036854775807,"h":1}`, nil)
		done <- rec.Code
	}()
	select {
	case code := <-done:
		if code == 200 {
			t.Error("huge add-room accepted")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("huge add-room hung the server")
	}
	if rec, _ := do(t, srv, "GET", "/api/map", "", nil); rec.Code != 200 {
		t.Errorf("map after refusal: %d", rec.Code)
	}
}
