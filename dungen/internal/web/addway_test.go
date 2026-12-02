package web

import (
	"fmt"
	"testing"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

// The web editor's add-way carries the second pad of a teleport pair (G34).
func TestAddTeleportPairOverHTTP(t *testing.T) {
	srv, _ := newServer(t, dungeon.Options{Seed: 3, Rooms: 6})
	_, st := do(t, srv, "GET", "/api/map", "", nil)
	a, b := st.Rooms[0], st.Rooms[3]
	body := fmt.Sprintf(`{"op":"add-way","kind":"teleport","x":%d,"y":%d,"x2":%d,"y2":%d}`, a.X, a.Y, b.X+b.W-1, b.Y+b.H-1)
	rec, st2 := do(t, srv, "POST", "/api/edit", body, nil)
	if rec.Code != 200 || len(st2.WayList) != len(st.WayList)+2 {
		t.Fatalf("pair: %d, %d ways (was %d)", rec.Code, len(st2.WayList), len(st.WayList))
	}
	n := len(st2.WayList)
	if p, q := st2.WayList[n-2], st2.WayList[n-1]; p.Kind != "teleport" || q.Kind != "teleport" || p.Room != 1 || q.Room != 4 {
		t.Errorf("pair: %+v %+v", p, q)
	}
}
