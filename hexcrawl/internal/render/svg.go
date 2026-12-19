// Package render draws a region as an SVG map and writes its Markdown hex
// key.
package render

import (
	"fmt"
	"math"
	"strings"

	"github.com/amoore877/public-projects/hexcrawl/internal/hexgrid"
	"github.com/amoore877/public-projects/hexcrawl/internal/region"
)

// Style controls the SVG.
type Style struct {
	Size        float64 // hex circumradius in pixels; 0 means 30
	Interactive bool    // tag hexes for the web view's hover
	Party       string  // hex the party is in, if any
	Trail       []string
}

// Palette.
const (
	ink       = "#3b2f20"
	paper     = "#f4ecd8"
	riverBlue = "#3f74a8"
	roadBrown = "#7b4a26"
	townRed   = "#7a2e1f"
	font      = "'Palatino Linotype', Palatino, 'Book Antiqua', Georgia, serif"
)

var fills = map[region.Biome]string{
	region.Sea: "#a9cbe0", region.Lake: "#9fc8de", region.Plains: "#e7e2a9", region.Scrub: "#ddd29c",
	region.Forest: "#afcb90", region.Taiga: "#a6c2a6", region.Jungle: "#8fbd7f", region.Hills: "#dcc795",
	region.Mountains: "#cbb593", region.Swamp: "#b2c297", region.Desert: "#f1dea4", region.Tundra: "#e6eae4",
}

// hash is a small deterministic mix for placing symbols.
func hash(a, b uint64) uint64 {
	x := a*0x9e3779b97f4a7c15 ^ (b + 0x632be59bd9b4e019)
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return x
}

// jit is a deterministic value in [-1, 1) for hex i, salt k.
func jit(seed uint64, i, k int) float64 {
	return float64(hash(seed+uint64(i)*131, uint64(k))>>11)/float64(1<<53)*2 - 1
}

type drawer struct {
	r    *region.Region
	st   Style
	g    hexgrid.Grid
	l    hexgrid.Layout
	s    float64
	b    strings.Builder
	top  float64
	w, h float64
}

func f1(x float64) string {
	s := fmt.Sprintf("%.1f", x)
	if s == "-0.0" {
		return "0.0"
	}
	return s
}

func (d *drawer) centre(i int) (float64, float64) {
	c, r := d.g.ColRow(i)
	return d.l.Centre(c, r)
}

// wobble is a hex's centre nudged a little, so rivers and roads don't run
// ruler-straight.
func (d *drawer) wobble(i int) (float64, float64) {
	x, y := d.centre(i)
	return x + jit(d.r.Options.Seed, i, 901)*d.s*0.14, y + jit(d.r.Options.Seed, i, 902)*d.s*0.14
}

func (d *drawer) hexPoints(i int, shrink float64) string {
	x, y := d.centre(i)
	var pts []string
	for k := range 6 {
		a := math.Pi / 3 * float64(k)
		pts = append(pts, f1(x+d.s*shrink*math.Cos(a))+","+f1(y+d.s*shrink*math.Sin(a)))
	}
	return strings.Join(pts, " ")
}

func (d *drawer) p(format string, a ...any) { fmt.Fprintf(&d.b, format, a...) }

// SVG draws the region.
func SVG(r *region.Region, st Style) string {
	if st.Size <= 0 {
		st.Size = 30
	}
	d := &drawer{r: r, st: st, g: r.Grid(), s: st.Size}
	const margin = 32.0
	d.top = 66
	d.l = hexgrid.Layout{Size: d.s, OX: margin + d.s, OY: d.top + d.s*math.Sqrt(3)/2}
	mw, mh := d.l.PixelSize(d.g)
	d.w = math.Max(mw+2*margin, 560)
	d.h = d.top + mh + 92
	d.p(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s" font-family="%s">`+"\n",
		f1(d.w), f1(d.h), f1(d.w), f1(d.h), font)
	d.p(`<title>%s</title>`+"\n", esc(r.Name))
	d.p(`<rect width="100%%" height="100%%" fill="%s"/>`+"\n", paper)
	d.p(`<rect x="7" y="7" width="%s" height="%s" fill="none" stroke="%s" stroke-width="1.2"/>`+"\n", f1(d.w-14), f1(d.h-14), ink)
	d.p(`<rect x="11" y="11" width="%s" height="%s" fill="none" stroke="%s" stroke-width="0.5"/>`+"\n", f1(d.w-22), f1(d.h-22), ink)
	d.terrain()
	d.symbols()
	d.grid()
	d.coast()
	d.rivers()
	d.roads()
	d.trail()
	d.pois()
	d.settlements()
	d.numbers()
	d.waterLabels()
	d.party()
	d.title()
	d.legend()
	if st.Interactive {
		d.hover()
	}
	d.p("</svg>\n")
	return d.b.String()
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func (d *drawer) terrain() {
	d.p(`<g id="terrain">` + "\n")
	for i, h := range d.r.Hexes {
		fill := fills[h.Biome]
		if h.Biome == region.Sea && h.Elevation < -0.35 {
			fill = "#98bfd8"
		}
		d.p(`<polygon points="%s" fill="%s"/>`+"\n", d.hexPoints(i, 1.01), fill)
	}
	d.p("</g>\n")
}

// symbols draws a small hand-drawn mark set for each biome.
func (d *drawer) symbols() {
	seed := d.r.Options.Seed
	d.p(`<g id="symbols" stroke-linecap="round" stroke-linejoin="round">` + "\n")
	for i, h := range d.r.Hexes {
		if h.Settlement > 0 {
			continue
		}
		x, y := d.centre(i)
		s := d.s
		j := func(k int) float64 { return jit(seed, i, k) * s * 0.07 }
		// Three spots in a loose triangle under the hex number.
		spots := [][2]float64{{-0.36, 0.12}, {0.34, 0.06}, {-0.02, 0.44}, {0.02, -0.18}}
		at := func(k int) (float64, float64) {
			return x + spots[k][0]*s + j(2*k), y + spots[k][1]*s + j(2*k+1)
		}
		switch h.Biome {
		case region.Forest:
			for k := range 4 {
				px, py := at(k)
				r := s * (0.13 + 0.02*jit(seed, i, 20+k))
				d.p(`<path d="M%s %sv%s" stroke="#5a4127" stroke-width="1.1"/>`, f1(px), f1(py+r*0.6), f1(r*0.9))
				d.p(`<circle cx="%s" cy="%s" r="%s" fill="#7fa865" stroke="#3f5e33" stroke-width="0.9"/>`, f1(px), f1(py), f1(r))
			}
		case region.Taiga:
			for k := range 4 {
				px, py := at(k)
				r := s * 0.15
				d.p(`<path d="M%s %sl%s %sh%sz" fill="#5f8a6a" stroke="#34513e" stroke-width="0.9"/>`,
					f1(px), f1(py-r*1.2), f1(r*0.7), f1(r*1.9), f1(-r*1.4))
			}
		case region.Jungle:
			for k := range 4 {
				px, py := at(k)
				r := s * 0.12
				d.p(`<path d="M%s %sq%s %s %s %sq%s %s %s %s" fill="#4f8a4a" stroke="#2f5a2c" stroke-width="0.8"/>`,
					f1(px-r*1.3), f1(py), f1(r*1.3), f1(-r*1.8), f1(r*2.6), f1(0), f1(-r*1.3), f1(r*0.9), f1(-r*2.6), f1(0))
			}
		case region.Hills:
			for k := range 2 {
				px, py := at(k)
				w := s * 0.42
				d.p(`<path d="M%s %sq%s %s %s 0" fill="none" stroke="#7a6440" stroke-width="1.4"/>`,
					f1(px-w/2), f1(py+s*0.08), f1(w/2), f1(-s*0.34), f1(w))
			}
		case region.Mountains:
			cold := h.Temperature < 0.3
			for k, off := range [][3]float64{{-0.2, 0.18, 0.5}, {0.22, 0.24, 0.4}} {
				px, py := x+off[0]*s+j(k), y+off[1]*s+j(k+3)
				hw, ht := off[2]*s*0.6, off[2]*s*1.05
				d.p(`<path d="M%s %sL%s %sL%s %sZ" fill="#a98f6c" stroke="#4e3d27" stroke-width="1.2"/>`,
					f1(px-hw), f1(py), f1(px), f1(py-ht), f1(px+hw), f1(py))
				d.p(`<path d="M%s %sL%s %sL%s %sZ" fill="#8a7253"/>`,
					f1(px), f1(py-ht), f1(px+hw), f1(py), f1(px+hw*0.15), f1(py))
				if cold {
					d.p(`<path d="M%s %sL%s %sL%s %sL%s %sZ" fill="#fbfbf7" stroke="#4e3d27" stroke-width="0.7"/>`,
						f1(px-hw*0.33), f1(py-ht*0.67), f1(px), f1(py-ht), f1(px+hw*0.33), f1(py-ht*0.67), f1(px), f1(py-ht*0.58))
				}
			}
		case region.Swamp:
			for k := range 3 {
				px, py := at(k)
				w := s * 0.3
				d.p(`<path d="M%s %sh%s M%s %sh%s M%s %sl%s %s M%s %sv%s M%s %sl%s %s" fill="none" stroke="#4f6a46" stroke-width="1"/>`,
					f1(px-w/2), f1(py), f1(w), f1(px-w/3), f1(py+3), f1(w*0.66),
					f1(px-2.5), f1(py-1), f1(-1.5), f1(-4), f1(px), f1(py-1), f1(-5), f1(px+2.5), f1(py-1), f1(1.5), f1(-4))
			}
		case region.Desert:
			for k := range 3 {
				px, py := at(k)
				w := s * 0.3
				d.p(`<path d="M%s %sq%s %s %s 0" fill="none" stroke="#b08a4a" stroke-width="1"/>`,
					f1(px-w/2), f1(py), f1(w/2), f1(-s*0.14), f1(w))
				d.p(`<circle cx="%s" cy="%s" r="0.9" fill="#b08a4a"/>`, f1(px+w*0.7), f1(py+3))
			}
		case region.Plains:
			for k := range 3 {
				if k == 2 && jit(seed, i, 40) < 0 {
					continue
				}
				px, py := at(k)
				d.p(`<path d="M%s %sl-2 -4M%s %sv-5M%s %sl2 -4" fill="none" stroke="#8c8a4a" stroke-width="0.9"/>`,
					f1(px-1), f1(py), f1(px), f1(py), f1(px+1), f1(py))
			}
		case region.Scrub:
			for k := range 4 {
				px, py := at(k)
				d.p(`<circle cx="%s" cy="%s" r="%s" fill="#a39a5a" stroke="#6f6838" stroke-width="0.7"/>`,
					f1(px), f1(py), f1(s*0.06))
			}
		case region.Tundra:
			for k := range 3 {
				px, py := at(k)
				d.p(`<path d="M%s %sh%s" stroke="#8a9a98" stroke-width="1"/><circle cx="%s" cy="%s" r="0.9" fill="#8a9a98"/>`,
					f1(px-s*0.14), f1(py), f1(s*0.2), f1(px+s*0.14), f1(py-2))
			}
		case region.Sea:
			if hash(seed, uint64(i))%4 == 0 && d.offshore(i) {
				px, py := x+j(1), y+s*0.12+j(2)
				d.p(`<path d="M%s %sq3 -3 6 0t6 0" fill="none" stroke="#6f9fbf" stroke-width="0.9"/>`, f1(px-6), f1(py))
			}
		}
		d.p("\n")
	}
	d.p("</g>\n")
}

// offshore reports whether a sea hex has only sea around it.
func (d *drawer) offshore(i int) bool {
	var nb [6]int
	for _, j := range d.g.Neighbours(nb[:0], i) {
		if d.r.Hexes[j].Biome != region.Sea {
			return false
		}
	}
	return true
}

func (d *drawer) grid() {
	var b strings.Builder
	for i := range d.r.Hexes {
		x, y := d.centre(i)
		// Each hex draws its north-west, north and north-east edges, plus
		// the rest where there's no neighbour, so every edge is drawn once.
		for dir := range 6 {
			n := d.g.Neighbour(i, dir)
			if n >= 0 && dir >= 2 && dir <= 4 {
				continue
			}
			a, c := hexgrid.EdgeCorners(dir)
			ax, ay := d.l.Corner(x, y, a)
			cx, cy := d.l.Corner(x, y, c)
			fmt.Fprintf(&b, "M%s %sL%s %s", f1(ax), f1(ay), f1(cx), f1(cy))
		}
	}
	d.p(`<path id="grid" d="%s" fill="none" stroke="%s" stroke-opacity="0.28" stroke-width="0.7"/>`+"\n", b.String(), ink)
}

// coast outlines every edge between land and water.
func (d *drawer) coast() {
	var b strings.Builder
	for i, h := range d.r.Hexes {
		if h.Biome.Water() {
			continue
		}
		x, y := d.centre(i)
		for dir := range 6 {
			n := d.g.Neighbour(i, dir)
			if n < 0 || !d.r.Hexes[n].Biome.Water() {
				continue
			}
			a, c := hexgrid.EdgeCorners(dir)
			ax, ay := d.l.Corner(x, y, a)
			cx, cy := d.l.Corner(x, y, c)
			fmt.Fprintf(&b, "M%s %sL%s %s", f1(ax), f1(ay), f1(cx), f1(cy))
		}
	}
	if b.Len() == 0 {
		return
	}
	d.p(`<path d="%s" fill="none" stroke="#7fb0cf" stroke-opacity="0.6" stroke-width="6" stroke-linecap="round"/>`+"\n", b.String())
	d.p(`<path id="coast" d="%s" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round"/>`+"\n", b.String(), ink)
}

type pt struct{ x, y float64 }

func mid(a, b pt) pt { return pt{(a.x + b.x) / 2, (a.y + b.y) / 2} }

// smooth is a path through pts: straight to the first midpoint, then
// quadratic curves through each midpoint with the points as controls.
func smooth(pts []pt) string {
	if len(pts) < 2 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "M%s %s", f1(pts[0].x), f1(pts[0].y))
	if len(pts) == 2 {
		fmt.Fprintf(&b, "L%s %s", f1(pts[1].x), f1(pts[1].y))
		return b.String()
	}
	m := mid(pts[0], pts[1])
	fmt.Fprintf(&b, "L%s %s", f1(m.x), f1(m.y))
	for k := 1; k < len(pts)-1; k++ {
		m = mid(pts[k], pts[k+1])
		fmt.Fprintf(&b, "Q%s %s %s %s", f1(pts[k].x), f1(pts[k].y), f1(m.x), f1(m.y))
	}
	l := pts[len(pts)-1]
	fmt.Fprintf(&b, "L%s %s", f1(l.x), f1(l.y))
	return b.String()
}

// riverPoints are a river's wobbled hex centres, ending at the shore of
// the water it flows into or at the centre of the river it joins.
func (d *drawer) riverPoints(rv region.River) ([]pt, []int) {
	var pts []pt
	var idx []int
	for _, id := range rv.Hexes {
		i := d.r.Index(id)
		x, y := d.wobble(i)
		pts = append(pts, pt{x, y})
		idx = append(idx, i)
	}
	m := d.r.Index(rv.Mouth)
	last := idx[len(idx)-1]
	if rv.Into == "river" {
		x, y := d.wobble(m)
		pts = append(pts, pt{x, y})
	} else {
		lx, ly := d.centre(last)
		mx, my := d.centre(m)
		pts = append(pts, pt{(lx+mx)/2 + (mx-lx)*0.08, (ly+my)/2 + (my-ly)*0.08})
	}
	idx = append(idx, m)
	return pts, idx
}

func riverWidth(flow int) float64 { return 1.6 + 0.6*math.Min(float64(max(flow, 1)-1), 5) }

func (d *drawer) rivers() {
	d.p(`<g id="rivers" fill="none" stroke="%s" stroke-linecap="round" stroke-linejoin="round">`+"\n", riverBlue)
	for _, rv := range d.r.Rivers {
		pts, idx := d.riverPoints(rv)
		for _, run := range riverRuns(pts, func(k int) int { return d.r.Hexes[idx[k]].River }) {
			d.p(`<path d="%s" stroke-width="%s"/>`+"\n", run.d, f1(riverWidth(run.flow)))
		}
	}
	d.p("</g>\n")
}

type run struct {
	d    string
	flow int
}

// riverRuns cuts the smooth path through pts into pieces (straight to the
// first midpoint, a curve through each inner point, straight to the end)
// and joins neighbouring pieces of the same flow, so a river widens below
// each tributary. flow(k) is the flow at point k; the last piece takes the
// flow of the point before it.
func riverRuns(pts []pt, flow func(int) int) []run {
	m := len(pts) - 1
	if m < 1 {
		return nil
	}
	var runs []run
	var b strings.Builder
	cur := -1
	start := func(p pt, f int) {
		if cur == f {
			return
		}
		if cur >= 0 {
			runs = append(runs, run{b.String(), cur})
			b.Reset()
		}
		cur = f
		fmt.Fprintf(&b, "M%s %s", f1(p.x), f1(p.y))
	}
	if m == 1 {
		start(pts[0], flow(0))
		fmt.Fprintf(&b, "L%s %s", f1(pts[1].x), f1(pts[1].y))
		return append(runs, run{b.String(), cur})
	}
	m01 := mid(pts[0], pts[1])
	start(pts[0], flow(0))
	fmt.Fprintf(&b, "L%s %s", f1(m01.x), f1(m01.y))
	for k := 1; k < m; k++ {
		from, to := mid(pts[k-1], pts[k]), mid(pts[k], pts[k+1])
		start(from, flow(k))
		fmt.Fprintf(&b, "Q%s %s %s %s", f1(pts[k].x), f1(pts[k].y), f1(to.x), f1(to.y))
	}
	start(mid(pts[m-1], pts[m]), flow(m-1))
	fmt.Fprintf(&b, "L%s %s", f1(pts[m].x), f1(pts[m].y))
	return append(runs, run{b.String(), cur})
}

func (d *drawer) roads() {
	if len(d.r.Roads) == 0 {
		return
	}
	var paths []string
	for _, rd := range d.r.Roads {
		var pts []pt
		for _, id := range rd.Hexes {
			x, y := d.wobble(d.r.Index(id))
			pts = append(pts, pt{x, y})
		}
		paths = append(paths, smooth(pts))
	}
	all := strings.Join(paths, "")
	d.p(`<path d="%s" fill="none" stroke="%s" stroke-opacity="0.75" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>`+"\n", all, paper)
	d.p(`<path id="roads" d="%s" fill="none" stroke="%s" stroke-width="1.7" stroke-dasharray="5 2.5" stroke-linecap="round" stroke-linejoin="round"/>`+"\n", all, roadBrown)
}

func (d *drawer) trail() {
	if len(d.st.Trail) < 2 {
		return
	}
	var pts []pt
	for _, id := range d.st.Trail {
		if i := d.r.Index(id); i >= 0 {
			x, y := d.centre(i)
			pts = append(pts, pt{x, y})
		}
	}
	var b strings.Builder
	for k, p := range pts {
		c := "L"
		if k == 0 {
			c = "M"
		}
		fmt.Fprintf(&b, "%s%s %s", c, f1(p.x), f1(p.y))
	}
	d.p(`<path id="trail" d="%s" fill="none" stroke="#b3261e" stroke-width="2.2" stroke-dasharray="1 4" stroke-linecap="round" stroke-linejoin="round"/>`+"\n", b.String())
}

func (d *drawer) party() {
	i := d.r.Index(d.st.Party)
	if d.st.Party == "" || i < 0 {
		return
	}
	x, y := d.centre(i)
	d.p(`<g id="party"><circle cx="%s" cy="%s" r="%s" fill="none" stroke="#b3261e" stroke-width="2.5"/>`, f1(x), f1(y), f1(d.s*0.62))
	d.p(`<path d="M%s %sl4 -8l4 8z" fill="#b3261e" transform="translate(-4 0)"/></g>`+"\n", f1(x), f1(y-d.s*0.62))
}

func halo(w float64) string {
	return fmt.Sprintf(`paint-order="stroke" stroke="%s" stroke-width="%s" stroke-linejoin="round"`, paper, f1(w))
}

func (d *drawer) settlements() {
	d.p(`<g id="settlements">` + "\n")
	for _, s := range d.r.Settlements {
		i := d.r.Index(s.Hex)
		x, y := d.centre(i)
		size, weight := 10.5, "normal"
		switch s.Tier {
		case region.City:
			d.p(`<circle cx="%s" cy="%s" r="8.5" fill="none" stroke="%s" stroke-width="1.4"/>`, f1(x), f1(y), townRed)
			d.p(`<circle cx="%s" cy="%s" r="5.5" fill="%s"/>`, f1(x), f1(y), townRed)
			size, weight = 13.5, "bold"
		case region.Town:
			d.p(`<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.4"/>`, f1(x), f1(y), townRed, paper)
			size, weight = 12, "bold"
		default:
			d.p(`<circle cx="%s" cy="%s" r="3.6" fill="%s" stroke="%s" stroke-width="1.5"/>`, f1(x), f1(y), paper, townRed)
		}
		d.p(`<text x="%s" y="%s" font-size="%s" font-weight="%s" text-anchor="middle" fill="#2b2116" %s>%s</text>`+"\n",
			f1(x), f1(y+d.s*0.42+size*0.62), f1(size), weight, halo(3.2), esc(s.Name))
	}
	d.p("</g>\n")
}

func (d *drawer) pois() {
	d.p(`<g id="pois" font-size="8.5" font-weight="bold" text-anchor="middle">` + "\n")
	for _, p := range d.r.POIs {
		i := d.r.Index(p.Hex)
		x, y := d.centre(i)
		y += d.s * 0.05
		d.p(`<path d="M%s %sl6.5 6.5l-6.5 6.5l-6.5 -6.5z" fill="#fffaf0" stroke="#8b2d2d" stroke-width="1.3"/>`, f1(x), f1(y-6.5))
		d.p(`<text x="%s" y="%s" fill="#8b2d2d">%d</text>`+"\n", f1(x), f1(y+3), p.ID)
	}
	d.p("</g>\n")
}

func (d *drawer) numbers() {
	d.p(`<g id="numbers" font-size="%s" text-anchor="middle" fill="%s">`+"\n", f1(d.s*0.25), ink)
	for i, h := range d.r.Hexes {
		x, y := d.centre(i)
		op := "0.6"
		if h.Biome == region.Sea {
			op = "0.35"
		}
		d.p(`<text x="%s" y="%s" fill-opacity="%s">%s</text>`+"\n", f1(x), f1(y-d.s*0.56), op, h.ID)
	}
	d.p("</g>\n")
}

// waterLabels names lakes at their middle and rivers along their course.
func (d *drawer) waterLabels() {
	d.p(`<g id="water-labels" font-style="italic" fill="#2f5f8f">` + "\n")
	lakes := map[string][]int{}
	var order []string
	for i, h := range d.r.Hexes {
		if h.Water != "" {
			if _, ok := lakes[h.Water]; !ok {
				order = append(order, h.Water)
			}
			lakes[h.Water] = append(lakes[h.Water], i)
		}
	}
	for _, name := range order {
		var sx, sy float64
		for _, i := range lakes[name] {
			x, y := d.centre(i)
			sx, sy = sx+x, sy+y
		}
		n := float64(len(lakes[name]))
		d.p(`<text x="%s" y="%s" font-size="10.5" text-anchor="middle" %s>%s</text>`+"\n", f1(sx/n), f1(sy/n+d.s*0.2), halo(2.5), esc(name))
	}
	for _, rv := range d.r.Rivers {
		if rv.Name == "" || len(rv.Hexes) < 2 {
			continue
		}
		pts, _ := d.riverPoints(rv)
		if len(pts) < 2 {
			continue
		}
		// Label along the middle of the course, left to right so it reads.
		k := len(pts) / 2
		a, b := pts[k-1], pts[k]
		if a.x > b.x {
			a, b = b, a
		}
		ang := math.Atan2(b.y-a.y, b.x-a.x) * 180 / math.Pi
		if math.Abs(ang) > 60 {
			ang = 0
		}
		m := mid(a, b)
		d.p(`<text x="%s" y="%s" font-size="9.5" text-anchor="middle" transform="rotate(%s %s %s)" %s>%s</text>`+"\n",
			f1(m.x), f1(m.y-5), f1(ang), f1(m.x), f1(m.y), halo(2.5), esc(rv.Name))
	}
	d.p("</g>\n")
}

func (d *drawer) title() {
	o := d.r.Options
	sub := fmt.Sprintf("seed %d · %d×%d hexes · %s · %s climate", o.Seed, d.r.Cols, d.r.Rows, coastPhrase(d.r), o.Climate)
	if d.w < 700 {
		d.p(`<text x="26" y="32" font-size="22" font-variant="small-caps" letter-spacing="1.5" fill="%s">%s</text>`+"\n", ink, esc(d.r.Name))
		d.p(`<text x="26" y="50" font-size="11" font-style="italic" fill="%s">%s</text>`+"\n", ink, esc(sub))
	} else {
		d.p(`<text x="26" y="42" font-size="24" font-variant="small-caps" letter-spacing="1.5" fill="%s">%s</text>`+"\n", ink, esc(d.r.Name))
		d.p(`<text x="%s" y="42" font-size="11" font-style="italic" text-anchor="end" fill="%s">%s</text>`+"\n", f1(d.w-56), ink, esc(sub))
	}
	// Compass.
	cx, cy := d.w-36, 38.0
	d.p(`<g id="compass"><path d="M%s %sl5 14l-5 -4l-5 4z" fill="%s"/><text x="%s" y="%s" font-size="10" text-anchor="middle" fill="%s">N</text></g>`+"\n",
		f1(cx), f1(cy-16), ink, f1(cx), f1(cy+9), ink)
}

func coastPhrase(r *region.Region) string {
	switch c := coastName(r); c {
	case "island":
		return "an island"
	case "no":
		return "inland"
	default:
		return c + " coast"
	}
}

func coastName(r *region.Region) string {
	switch r.Coast {
	case "", "random":
		return "random"
	case "island":
		return "island"
	case "none":
		return "no"
	}
	return r.Coast
}

func (d *drawer) legend() {
	y := d.h - 50
	x := 30.0
	d.p(`<g id="legend" font-size="11" fill="%s">`+"\n", ink)
	d.p(`<circle cx="%s" cy="%s" r="8.5" fill="none" stroke="%s" stroke-width="1.4"/><circle cx="%s" cy="%s" r="5.5" fill="%s"/>`, f1(x), f1(y), townRed, f1(x), f1(y), townRed)
	d.p(`<text x="%s" y="%s">City</text>`, f1(x+14), f1(y+4))
	x += 62
	d.p(`<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.4"/><text x="%s" y="%s">Town</text>`, f1(x), f1(y), townRed, paper, f1(x+11), f1(y+4))
	x += 58
	d.p(`<circle cx="%s" cy="%s" r="3.6" fill="%s" stroke="%s" stroke-width="1.5"/><text x="%s" y="%s">Village</text>`, f1(x), f1(y), paper, townRed, f1(x+10), f1(y+4))
	x += 66
	d.p(`<path d="M%s %sh26" stroke="%s" stroke-width="1.7" stroke-dasharray="5 2.5"/><text x="%s" y="%s">Road</text>`, f1(x), f1(y), roadBrown, f1(x+32), f1(y+4))
	x += 70
	d.p(`<path d="M%s %sq7 -6 13 0t13 0" fill="none" stroke="%s" stroke-width="2"/><text x="%s" y="%s">River</text>`, f1(x), f1(y), riverBlue, f1(x+32), f1(y+4))
	x += 72
	d.p(`<path d="M%s %sl6.5 6.5l-6.5 6.5l-6.5 -6.5z" fill="#fffaf0" stroke="#8b2d2d" stroke-width="1.3"/><text x="%s" y="%s">Point of interest (see key)</text>`, f1(x), f1(y-6.5), f1(x+12), f1(y+4))
	// Scale bar: flat-to-flat hex width (centre-to-centre neighbour distance).
	hexW := d.s * math.Sqrt(3)
	n := 4
	miles := float64(n) * d.r.HexMiles
	sx := 30.0
	sy := d.h - 24
	d.p(`<g id="scale"><path d="M%s %sh%s" stroke="%s" stroke-width="2"/>`, f1(sx), f1(sy), f1(hexW*float64(n)), ink)
	for k := 0; k <= n; k++ {
		d.p(`<path d="M%s %sv-5" stroke="%s" stroke-width="1.2"/>`, f1(sx+hexW*float64(k)), f1(sy), ink)
	}
	d.p(`<text x="%s" y="%s">%s miles · one hex is %s miles across</text></g>`, f1(sx+hexW*float64(n)+10), f1(sy+4), trimNum(miles), trimNum(d.r.HexMiles))
	d.p("\n</g>\n")
}

func trimNum(x float64) string {
	s := fmt.Sprintf("%.1f", x)
	return strings.TrimSuffix(s, ".0")
}

// hover lays invisible hexes over everything for the web view.
func (d *drawer) hover() {
	d.p(`<g id="hover" fill="#000" fill-opacity="0" stroke="none">` + "\n")
	for i, h := range d.r.Hexes {
		d.p(`<polygon class="hx" data-hex="%s" points="%s"/>`+"\n", h.ID, d.hexPoints(i, 1))
	}
	d.p("</g>\n")
}
