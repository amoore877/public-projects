package render

import (
	"encoding/xml"
	"flag"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

var update = flag.Bool("update", false, "rewrite golden files")

func small(t *testing.T) *region.Region {
	t.Helper()
	r, err := region.Generate(region.Options{Seed: 7, Cols: 9, Rows: 7, Coast: "west"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if got != string(want) {
		os.WriteFile(path+".got", []byte(got), 0o644)
		t.Fatalf("%s differs from the golden file; see %s.got (go test -update accepts it)", name, path)
	}
}

func TestGoldenSVG(t *testing.T) { golden(t, "seed7.svg", SVG(small(t), Style{})) }

func TestGoldenKey(t *testing.T) { golden(t, "seed7.md", Key(small(t))) }

func wellFormed(t *testing.T, svg string) map[string]int {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	tags := map[string]int{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return tags
		}
		if err != nil {
			t.Fatalf("SVG isn't well-formed XML: %v", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			tags[se.Name.Local]++
		}
	}
}

func TestSVGIsWellFormedAndComplete(t *testing.T) {
	for _, seed := range []uint64{1, 2, 3, 4, 5} {
		r, err := region.Generate(region.Options{Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		svg := SVG(r, Style{Interactive: true, Party: r.Hexes[30].ID, Trail: []string{r.Hexes[30].ID, r.Hexes[31].ID}})
		tags := wellFormed(t, svg)
		if tags["polygon"] != 2*len(r.Hexes) {
			t.Errorf("seed %d: %d polygons for %d hexes (terrain + hover)", seed, tags["polygon"], len(r.Hexes))
		}
		for _, s := range r.Settlements {
			if !strings.Contains(svg, ">"+s.Name+"<") {
				t.Errorf("seed %d: %s not labelled", seed, s.Name)
			}
		}
		for _, id := range []string{`id="party"`, `id="trail"`, `data-hex="0101"`, `id="rivers"`, `id="coast"`} {
			if len(r.Rivers) == 0 && id == `id="rivers"` {
				continue
			}
			if !strings.Contains(svg, id) {
				t.Errorf("seed %d: no %s", seed, id)
			}
		}
	}
}

func TestEscaping(t *testing.T) {
	r := small(t)
	r.Name = `Fen & "Moor" <x>`
	r.Settlements[0].Name = "A<b>"
	svg := SVG(r, Style{})
	wellFormed(t, svg)
	if strings.Contains(svg, "A<b>") {
		t.Fatal("settlement name not escaped")
	}
}

func TestKeySections(t *testing.T) {
	r := small(t)
	r.Hexes[r.Index(r.Settlements[0].Hex)].Note = "market on Tuesdays"
	k := Key(r)
	for _, want := range []string{"# " + r.Name, "## Settlements", "## Points of interest", "## Rivers", "## Roads", "## Hexes",
		"Generate again: `hexcrawl gen --seed 7 --size 9x7 --coast west`", "market on Tuesdays", r.Settlements[0].Name} {
		if !strings.Contains(k, want) {
			t.Errorf("key has no %q", want)
		}
	}
	blank, _ := region.Generate(region.Options{Seed: 7, Cols: 9, Rows: 7, Coast: "west", BlankPOIs: true})
	if !strings.Contains(Key(blank), "_GM's choice_") {
		t.Error("blank POIs aren't marked for the GM")
	}
	r.Settlements[0].Name = "North|Port"
	r.Settlements[0].Note = "line 1\nline 2"
	r.Hexes[r.Index(r.Settlements[0].Hex)].Note = "hex line 1\nhex line 2"
	k2 := Key(r)
	if !strings.Contains(k2, `North\|Port`) || !strings.Contains(k2, "line 1 line 2") || !strings.Contains(k2, "hex line 1 hex line 2") {
		t.Errorf("multiline/pipe escaping failed:\n%s", k2)
	}
}
