package render

import (
	"fmt"
	"strings"

	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

// Key writes the region's hex key as Markdown: settlements, points of
// interest, rivers, roads, then every land hex with room for notes.
func Key(r *region.Region) string {
	var b strings.Builder
	o := r.Options
	fmt.Fprintf(&b, "# %s\n\n", r.Name)
	land, sea, lake := 0, 0, 0
	for _, h := range r.Hexes {
		switch h.Biome {
		case region.Sea:
			sea++
		case region.Lake:
			lake++
		default:
			land++
		}
	}
	fmt.Fprintf(&b, "%d×%d hexes, %s miles across · %d land, %d lake, %d sea · %s climate.\n\n",
		r.Cols, r.Rows, trimNum(r.HexMiles), land, lake, sea, o.Climate)
	fmt.Fprintf(&b, "Generate again: `%s`\n\n", o.Command())

	rivers := r.RiverNames()
	fmt.Fprintf(&b, "## Settlements\n\n")
	if len(r.Settlements) == 0 {
		b.WriteString("None.\n\n")
	} else {
		b.WriteString("| Name | Size | Hex | Terrain | Notes |\n|---|---|---|---|---|\n")
		for _, s := range r.Settlements {
			i := r.Index(s.Hex)
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", cell(s.Name), s.Tier, s.Hex, site(r, i, rivers), cell(s.Note))
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## Points of interest\n\n")
	if len(r.POIs) == 0 {
		b.WriteString("None.\n\n")
	} else {
		b.WriteString("| # | Hex | Terrain | What | Notes |\n|---:|---|---|---|---|\n")
		for _, p := range r.POIs {
			kind := p.Kind
			if kind == "" {
				kind = "_GM's choice_"
			}
			fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", p.ID, p.Hex, site(r, r.Index(p.Hex), rivers), cell(kind), cell(p.Note))
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## Rivers\n\n")
	if len(r.Rivers) == 0 {
		b.WriteString("None.\n\n")
	}
	for _, rv := range r.Rivers {
		name := rv.Name
		if name == "" {
			name = fmt.Sprintf("Stream %d", rv.ID)
		}
		end := ""
		switch rv.Into {
		case "sea":
			end = "into the sea at " + rv.Mouth
		case "lake":
			end = "into a lake at " + rv.Mouth
			if lk := r.Hexes[r.Index(rv.Mouth)].Water; lk != "" {
				end = "into " + lk + " at " + rv.Mouth
			}
		case "river":
			other := "another river"
			if n := rivers[r.Index(rv.Mouth)]; n != "" && n != rv.Name {
				other = "the " + n
			}
			end = "joins " + other + " at " + rv.Mouth
		}
		fmt.Fprintf(&b, "- **%s**: rises in %s, %d hexes, %s.\n", name, rv.Hexes[0], len(rv.Hexes), end)
	}
	if len(r.Rivers) > 0 {
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## Roads\n\n")
	if len(r.Roads) == 0 {
		b.WriteString("None.\n\n")
	}
	for _, rd := range r.Roads {
		a, c := r.SettlementByID(rd.From), r.SettlementByID(rd.To)
		an, cn := fmt.Sprint(rd.From), fmt.Sprint(rd.To)
		if a != nil {
			an = a.Name
		}
		if c != nil {
			cn = c.Name
		}
		steps := len(rd.Hexes) - 1
		fmt.Fprintf(&b, "- %s to %s: %d hexes, about %s miles (%s to %s).\n", an, cn, steps,
			trimNum(float64(steps)*r.HexMiles), rd.Hexes[0], rd.Hexes[len(rd.Hexes)-1])
	}
	if len(r.Roads) > 0 {
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## Hexes\n\nEvery land hex, column by column. Sea hexes are left out.\n\n")
	g := r.Grid()
	for c := range r.Cols {
		for row := range r.Rows {
			i := g.Index(c, row)
			h := r.Hexes[i]
			if h.Biome == region.Sea {
				continue
			}
			parts := []string{site(r, i, rivers)}
			if h.Road {
				parts = append(parts, "road")
			}
			if h.Settlement > 0 {
				if s := r.SettlementByID(h.Settlement); s != nil {
					parts = append(parts, fmt.Sprintf("**%s** (%s)", s.Name, s.Tier))
				}
			}
			if h.POI > 0 {
				if p := r.POIByID(h.POI); p != nil {
					what := p.Kind
					if what == "" {
						what = "?"
					}
					parts = append(parts, fmt.Sprintf("point of interest %d: %s", p.ID, what))
				}
			}
			line := fmt.Sprintf("- **%s** %s", h.ID, strings.Join(parts, " · "))
			if h.Note != "" {
				line += " — " + singleLine(h.Note)
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// site describes a hex's terrain: biome, height, river, coast.
func site(r *region.Region, i int, rivers map[int]string) string {
	h := r.Hexes[i]
	s := title(string(h.Biome))
	if h.Biome == region.Lake {
		if h.Water != "" {
			s = h.Water
		}
		return s
	}
	if ft := h.Feet(); ft >= 500 {
		s += fmt.Sprintf(", %s ft", thousands(ft))
	}
	if h.River > 0 {
		if n := rivers[i]; n != "" {
			s += ", the " + n
		} else {
			s += ", stream"
		}
	}
	g := r.Grid()
	var nb []int
	coast := false
	for _, j := range g.Neighbours(nb, i) {
		if r.Hexes[j].Biome == region.Sea {
			coast = true
		}
	}
	if coast {
		s += ", coast"
	}
	return s
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	return s[:len(s)-3] + "," + s[len(s)-3:]
}

var lineReplacer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

func singleLine(s string) string { return lineReplacer.Replace(s) }

func cell(s string) string { return strings.ReplaceAll(singleLine(s), "|", `\|`) }
