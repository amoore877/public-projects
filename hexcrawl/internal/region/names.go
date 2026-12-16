package region

import (
	"math/rand/v2"
	"strings"
)

// namer makes original, English-ish place names from syllables, never
// repeating one within a region.
type namer struct {
	rng  *rand.Rand
	used map[string]bool
}

func newNamer(rng *rand.Rand) *namer { return &namer{rng: rng, used: map[string]bool{}} }

var (
	starts = []string{"Ash", "Bar", "Bel", "Bram", "Brin", "Cal", "Car", "Cor", "Dun", "El", "Fal", "Fen",
		"Gar", "Glen", "Gold", "Hal", "Har", "Hol", "Ing", "Kel", "Kil", "Lan", "Lin", "Mar", "Mil", "Mor",
		"Nor", "Oak", "Pen", "Quen", "Ral", "Red", "Ros", "Sal", "Stan", "Tal", "Thorn", "Tor", "Ul",
		"Val", "Wen", "Whit", "Wil", "Wyn", "Yar"}
	mids = []string{"", "", "", "a", "e", "i", "o", "en", "er", "in", "ow", "el"}
	ends = []string{"bury", "by", "dale", "den", "field", "ham", "hold", "hurst", "ley", "mark", "mere",
		"moor", "stead", "stone", "thorpe", "ton", "wick", "worth", "wood", "gate"}
	riverEnds = []string{"ford", "bridge", "mouth", "brook", "wath"}
	coastEnds = []string{"port", "haven", "strand", "sand", "cliff"}
	hillEnds  = []string{"crag", "fell", "how", "tor", "pike"}
	riverWord = []string{"Afon", "Esk", "Ouse", "Tamar", "Wye", "Lune", "Dart", "Teme", "Nidd", "Ure",
		"Isis", "Calder", "Swale", "Brue", "Frome", "Avon", "Cam", "Kent", "Leven", "Rother"}
	regionWord = []string{"March", "Vale", "Reach", "Downs", "Weald", "Fells", "Shire", "Holt", "Wolds", "Marches"}
)

func (n *namer) pick(xs []string) string { return xs[n.rng.IntN(len(xs))] }

// settlement names a place, with an ending that suits its site.
func (n *namer) settlement(river, coast, hill bool) string {
	for range 50 {
		end := n.pick(ends)
		switch r := n.rng.IntN(3); {
		case coast && r == 0:
			end = n.pick(coastEnds)
		case river && r == 0:
			end = n.pick(riverEnds)
		case hill && r == 0:
			end = n.pick(hillEnds)
		}
		mid := n.pick(mids)
		if mid != "" && strings.ContainsAny(end[:1], "aeiou") {
			mid = ""
		}
		name := n.pick(starts) + mid + end
		if !n.used[name] {
			n.used[name] = true
			return name
		}
	}
	return n.fresh("Newton")
}

// fresh returns base, or base with a number, unused.
func (n *namer) fresh(base string) string {
	name := base
	for k := 2; n.used[name]; k++ {
		name = base + " " + strings.Repeat("I", k)
	}
	n.used[name] = true
	return name
}

// river names a river.
func (n *namer) river() string {
	for range 50 {
		var name string
		if n.rng.IntN(2) == 0 {
			name = n.pick(riverWord)
		} else {
			name = n.pick(starts) + n.pick([]string{"water", "burn", "beck", "rill", "wash", "e", "ey"})
		}
		if !n.used[name] {
			n.used[name] = true
			return name
		}
	}
	return n.fresh("Water")
}

// lake names a lake.
func (n *namer) lake() string {
	for range 50 {
		name := n.pick(starts) + n.pick([]string{"mere", "water", "tarn", "pool"})
		if !n.used[name] {
			n.used[name] = true
			return name
		}
	}
	return n.fresh("Lake")
}

// region names the whole map.
func (n *namer) region() string {
	return "The " + n.pick(starts) + n.pick([]string{"", "", "en", "ish", "ow"}) + " " + n.pick(regionWord)
}
