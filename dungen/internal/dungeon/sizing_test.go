package dungeon

import (
	"math"
	"testing"
)

// stats generates maps for 60 seeds and averages f over every room.
func stats(t *testing.T, o Options, f func(d *Dungeon, r Room) float64) float64 {
	t.Helper()
	sum, n := 0.0, 0
	for seed := range uint64(60) {
		o.Seed = seed
		d := gen(t, o)
		for _, r := range d.Rooms {
			sum += f(d, r)
			n++
		}
	}
	return sum / float64(n)
}

func ratioOf(_ *Dungeon, r Room) float64 { return float64(r.W) / float64(r.H) }
func areaOf(_ *Dungeon, r Room) float64  { return float64(r.W * r.H) }

func TestSizePresets(t *testing.T) {
	for size, want := range map[string][3]float64{"small": {2, 5, 0.4}, "medium": {3, 10, 0}, "large": {5, 14, 0.75}} {
		o := Options{Size: size}
		if err := o.defaults(); err != nil {
			t.Fatal(err)
		}
		if float64(o.MinRoom) != want[0] || float64(o.MaxRoom) != want[1] || o.Fill != want[2] {
			t.Errorf("%s: %d–%d fill %g", size, o.MinRoom, o.MaxRoom, o.Fill)
		}
	}
	// Flags given alongside win.
	o := Options{Size: "large", MinRoom: 4, Fill: 0.2}
	_ = o.defaults()
	if o.MinRoom != 4 || o.MaxRoom != 14 || o.Fill != 0.2 {
		t.Errorf("overrides: %+v", o)
	}
	small := stats(t, Options{Size: "small", Rooms: 6}, areaOf)
	large := stats(t, Options{Size: "large", Rooms: 6}, areaOf)
	if large < 3*small {
		t.Errorf("large rooms average %.0f squares, small %.0f", large, small)
	}
}

func TestAspect(t *testing.T) {
	for aspect, check := range map[string]func(float64) bool{
		"wide":   func(r float64) bool { return r > 1.6 },
		"tall":   func(r float64) bool { return r < 0.65 },
		"square": func(r float64) bool { return math.Abs(r-1) < 0.15 },
		"1.5":    func(r float64) bool { return r > 1.25 && r < 1.8 },
	} {
		if r := stats(t, Options{Aspect: aspect, Width: 90, Height: 40}, ratioOf); !check(r) {
			t.Errorf("%s: average width÷height %.2f", aspect, r)
		}
	}
}

func TestFill(t *testing.T) {
	lo := stats(t, Options{Fill: 0.1}, areaOf)
	hi := stats(t, Options{Fill: 0.9}, areaOf)
	if hi < 2*lo {
		t.Errorf("fill 0.9 averages %.0f squares, fill 0.1 %.0f", hi, lo)
	}
}

// With --hub 1 the big rooms sit nearer the hub point than with -1: the
// area-weighted distance of rooms from it is smaller.
func TestHub(t *testing.T) {
	weighted := func(o Options) float64 {
		var num, den float64
		for seed := range uint64(60) {
			o.Seed = seed
			d := gen(t, o)
			hx, hy := d.Opts.hubPoint()
			for _, r := range d.Rooms {
				cx, cy := float64(r.X)+float64(r.W)/2, float64(r.Y)+float64(r.H)/2
				a := float64(r.W * r.H)
				num += a * math.Hypot(cx-hx, cy-hy)
				den += a
			}
		}
		return num / den
	}
	for _, from := range []string{"center", "back"} {
		base := Options{Rooms: 12, Width: 80, Height: 40, HubFrom: from}
		in, out := base, base
		in.Hub, out.Hub = 1, -1
		if a, b := weighted(in), weighted(out); a >= b*0.85 {
			t.Errorf("%s: hub 1 gives %.1f, hub -1 gives %.1f; want big rooms nearer the hub", from, a, b)
		}
	}
}
