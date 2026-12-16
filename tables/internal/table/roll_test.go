package table

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The weighted pick follows the weights: a chi-square test over 60,000
// rolls with a fixed seed, so the test is exact and never flaky.
func TestWeightedDistribution(t *testing.T) {
	s := mustLoad(t, map[string]string{"w.yaml": `
entries:
  - {text: a, weight: 1}
  - {text: b, weight: 2}
  - {text: c, weight: 3}
  - {text: d, weight: 6}
`})
	r := NewRand(42)
	const n = 60000
	counts := map[string]int{}
	for range n {
		node, err := s.Roll("w", r)
		if err != nil {
			t.Fatal(err)
		}
		counts[node.Text()]++
	}
	weights := map[string]float64{"a": 1, "b": 2, "c": 3, "d": 6}
	chi := 0.0
	for k, w := range weights {
		exp := n * w / 12
		d := float64(counts[k]) - exp
		chi += d * d / exp
	}
	// 3 degrees of freedom: p = 0.001 at 16.27.
	if chi > 16.27 {
		t.Errorf("chi-square %.2f too high for weights 1:2:3:6; counts %v", chi, counts)
	}
}

// A ranged 2d6 table lands on 7 about 1 time in 6.
func TestRangedFollowsTheDie(t *testing.T) {
	s := mustLoad(t, map[string]string{"b.yaml": "dice: 2d6\nentries:\n  - 2-6: low\n  - 7: seven\n  - 8-12: high\n"})
	r := NewRand(9)
	const n = 36000
	seven := 0
	for range n {
		node, _ := s.Roll("b", r)
		if node.Text() == "seven" {
			seven++
			if node.Roll == nil || node.Roll.Value != 7 {
				t.Fatalf("seven came from roll %v", node.Roll)
			}
		}
	}
	if p := float64(seven) / n; math.Abs(p-1.0/6) > 0.01 {
		t.Errorf("7 came up %.3f of the time, want about %.3f", p, 1.0/6)
	}
}

var nested = map[string]string{
	"npc.yaml": `
entries:
  - "A {trait} {job} carrying {2 unique item}"
`,
	"trait.yaml": "entries: [nervous, cheerful, grim]\n",
	"job.yaml": `
dice: 1d4
entries:
  - 1-2: miller
  - 3: guard with {1d4+1} scars
  - 4: "{trait} priest"
`,
	"item.yaml": "entries: [rope, lantern, chalk, a map]\n",
	"loot.yaml": `
entries:
  - "{1d6*10} coins"
  - gem
  - "roll twice: {2 again}"
`,
}

func TestNestedExpansion(t *testing.T) {
	s := mustLoad(t, nested)
	r := NewRand(5)
	for range 500 {
		n, err := s.Roll("npc", r)
		if err != nil {
			t.Fatal(err)
		}
		text := n.Text()
		if !strings.HasPrefix(text, "A ") || strings.ContainsAny(text, "{}") || !strings.Contains(text, " carrying ") {
			t.Fatalf("bad expansion %q", text)
		}
		kids := n.Children()
		if len(kids) != 3 || kids[0].Table != "trait" || kids[1].Table != "job" || kids[2].Kind != Group {
			t.Fatalf("tree for %q: %+v", text, kids)
		}
		g := kids[2]
		if g.Count != 2 || len(g.Items) != 2 || g.Items[0].Entry == g.Items[1].Entry {
			t.Fatalf("unique group gave %q", g.Text())
		}
		if g.Items[0].Parent() != g || g.Parent() != n {
			t.Fatal("parent links are wrong")
		}
	}
}

func TestAgainSkipsAgainEntries(t *testing.T) {
	s := mustLoad(t, nested)
	r := NewRand(11)
	sawAgain := false
	for range 300 {
		n, err := s.Roll("loot", r)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(n.Text(), "roll twice") {
			sawAgain = true
			if strings.Count(n.Text(), "roll twice") != 1 || len(n.Children()[0].Items) != 2 {
				t.Fatalf("again nested itself: %q", n.Text())
			}
		}
	}
	if !sawAgain {
		t.Error("never rolled the again entry in 300 tries")
	}
}

func TestDeterministicPerSeed(t *testing.T) {
	s := mustLoad(t, nested)
	run := func(seed uint64) []string {
		r := NewRand(seed)
		var out []string
		for range 50 {
			n, err := s.Roll("npc", r)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, n.Text())
		}
		return out
	}
	a, b, c := run(123), run(123), run(124)
	if strings.Join(a, "|") != strings.Join(b, "|") {
		t.Error("the same seed gave different results")
	}
	if strings.Join(a, "|") == strings.Join(c, "|") {
		t.Error("different seeds gave the same 50 results")
	}
	// Loading again (map order differs between runs) doesn't change rolls.
	s2 := mustLoad(t, nested)
	r := NewRand(123)
	for i := range 50 {
		n, _ := s2.Roll("npc", r)
		if n.Text() != a[i] {
			t.Fatalf("roll %d differs after reloading: %q vs %q", i, n.Text(), a[i])
		}
	}
}

func TestRerollOnePart(t *testing.T) {
	s := mustLoad(t, nested)
	r := NewRand(77)
	n, err := s.Roll("npc", r)
	if err != nil {
		t.Fatal(err)
	}
	trait := n.Children()[0]
	before := n.Text()
	jobText := n.Children()[1].Text()
	changed := false
	for range 30 {
		old := trait.Text()
		if err := s.Reroll(trait, r); err != nil {
			t.Fatal(err)
		}
		if n.Children()[1].Text() != jobText {
			t.Fatal("re-rolling the trait changed the job")
		}
		if trait.Text() != old {
			changed = true
		}
		if trait.Parent() != n || n.Children()[0] != trait {
			t.Fatal("re-roll broke the tree")
		}
	}
	if !changed || n.Text() == "" {
		t.Errorf("trait never changed (was %q)", before)
	}
	// Re-rolling an item of a unique group keeps it distinct.
	g := n.Children()[2]
	for range 50 {
		if err := s.Reroll(g.Items[0], r); err != nil {
			t.Fatal(err)
		}
		if g.Items[0].Entry == g.Items[1].Entry {
			t.Fatalf("unique group now repeats: %q", g.Text())
		}
	}
}

func TestDepthCap(t *testing.T) {
	// A chain longer than MaxDepth: no cycle, but too deep to roll.
	files := map[string]string{}
	for i := 0; i <= MaxDepth+1; i++ {
		next := "end"
		if i <= MaxDepth {
			next = "{t" + itoa(i+1) + "}"
		}
		files["t"+itoa(i)+".yaml"] = "entries: ['" + next + "']\n"
	}
	files["t"+itoa(MaxDepth+2)+".yaml"] = "entries: [end]\n"
	s := mustLoad(t, files)
	if _, err := s.Roll("t"+itoa(0), NewRand(1)); err == nil || !strings.Contains(err.Error(), "nest more than") {
		t.Errorf("deep chain: %v", err)
	}
	if n, err := s.Roll("t"+itoa(2), NewRand(1)); err != nil || n.Text() != "end" {
		t.Errorf("chain within the cap: %v %v", n, err)
	}
}

func TestSizeCap(t *testing.T) {
	s := mustLoad(t, map[string]string{
		"a.yaml": "entries: ['{100 b}']\n",
		"b.yaml": "entries: ['{100 c}']\n",
		"c.yaml": "entries: [x]\n",
	})
	if _, err := s.Roll("a", NewRand(1)); err == nil || !strings.Contains(err.Error(), "grew past") {
		t.Errorf("huge result: %v", err)
	}
}

func TestUnknownTableSuggests(t *testing.T) {
	s := mustLoad(t, nested)
	_, err := s.Roll("itme", NewRand(1))
	if err == nil || !strings.Contains(err.Error(), "did you mean item") {
		t.Errorf("err = %v", err)
	}
}

func itoa(i int) string { return fmt.Sprintf("%02d", i) }
