package dungeon

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Shapes are the --shape outlines (G15), besides rect and poly:N.
var Shapes = []string{"rect", "circle", "triangle", "diamond", "hexagon", "octagon", "cross"}

// shape is a --shape outline over the map (G15): for each square, how far
// outside the outline it is, and how far a room may hang over it (G17).
type shape struct {
	w, h   int
	dist   []int   // 0 inside the outline, else steps (8 ways) to the nearest square inside
	slack  int     // how far outside rooms may go: 0 at strict 1
	strict float64 // G17
	cx, cy float64 // the middle of the inside squares, for --hub
}

// outline returns the test for whether a point is inside the named shape,
// in coordinates where the map runs from -1 to 1 each way.
func outline(name string) (func(u, v float64) bool, error) {
	switch name {
	case "circle":
		return func(u, v float64) bool { return u*u+v*v <= 1 }, nil
	case "cross":
		return func(u, v float64) bool { return math.Abs(u) <= 0.4 || math.Abs(v) <= 0.4 }, nil
	case "triangle":
		return polygon(3, 0), nil
	case "diamond":
		return polygon(4, 0), nil
	case "hexagon":
		return polygon(6, math.Pi/6), nil // flat top and bottom
	case "octagon":
		return polygon(8, math.Pi/8), nil
	}
	if n, ok := strings.CutPrefix(name, "poly:"); ok {
		if k, err := strconv.Atoi(n); err == nil && k >= 3 && k <= 12 {
			return polygon(k, 0), nil
		}
		return nil, fmt.Errorf("shape %q: poly:N needs N from 3 to 12", name)
	}
	return nil, fmt.Errorf("shape %q: use %s, or poly:N", name, strings.Join(Shapes, ", "))
}

// polygon is a regular n-sided outline with a corner at the top (turned by
// rot), stretched to fill the map.
func polygon(n int, rot float64) func(u, v float64) bool {
	pts := make([][2]float64, n)
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for k := range pts {
		a := -math.Pi/2 + rot + 2*math.Pi*float64(k)/float64(n)
		pts[k] = [2]float64{math.Cos(a), math.Sin(a)}
		minX, maxX = min(minX, pts[k][0]), max(maxX, pts[k][0])
		minY, maxY = min(minY, pts[k][1]), max(maxY, pts[k][1])
	}
	for k := range pts {
		pts[k][0] = (pts[k][0]-minX)/(maxX-minX)*2 - 1
		pts[k][1] = (pts[k][1]-minY)/(maxY-minY)*2 - 1
	}
	return func(u, v float64) bool {
		for k, p := range pts {
			q := pts[(k+1)%n]
			if (q[0]-p[0])*(v-p[1])-(q[1]-p[1])*(u-p[0]) < -1e-9 {
				return false
			}
		}
		return true
	}
}

// newShape works out the mask for o's shape, or nil for rect.
func newShape(o Options) (*shape, error) {
	if o.Shape == "" {
		return nil, nil
	}
	in, err := outline(o.Shape)
	if err != nil {
		return nil, err
	}
	w, h := o.Width, o.Height
	s := &shape{w: w, h: h, dist: make([]int, w*h), strict: *o.Strict}
	s.slack = int(math.Round((1 - s.strict) * float64(o.MaxRoom) / 2))
	var queue []int
	n := 0
	for y := range h {
		for x := range w {
			u := (float64(x)+0.5)/float64(w)*2 - 1
			v := (float64(y)+0.5)/float64(h)*2 - 1
			p := y*w + x
			if in(u, v) {
				queue = append(queue, p)
				s.cx += float64(x) + 0.5
				s.cy += float64(y) + 0.5
				n++
			} else {
				s.dist[p] = -1
			}
		}
	}
	if n == 0 {
		return nil, fmt.Errorf("%w: the %s has no squares on a %d×%d map", ErrNoRoom, o.Shape, w, h)
	}
	s.cx, s.cy = s.cx/float64(n), s.cy/float64(n)
	// Distance outside, a ring at a time.
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		x, y := p%w, p/w
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				nx, ny := x+dx, y+dy
				if nx >= 0 && ny >= 0 && nx < w && ny < h && s.dist[ny*w+nx] < 0 {
					s.dist[ny*w+nx] = s.dist[p] + 1
					queue = append(queue, ny*w+nx)
				}
			}
		}
	}
	return s, nil
}

// outside is how far x, y is outside the outline: 0 inside.
func (s *shape) outside(x, y int) int { return s.dist[y*s.w+x] }

// roomFits reports whether a room's square can go at x, y.
func (s *shape) roomFits(x, y int) bool { return s.outside(x, y) <= s.slack }

// cut is the largest rectangle inside r whose squares all fit a room, by
// the histogram method; ties go to the first found, top to bottom.
func cut(r Rect, fits func(x, y int) bool) Rect {
	heights := make([]int, r.W)
	best, bestArea := Rect{}, 0
	for y := r.Y; y < r.Y+r.H; y++ {
		for i := range heights {
			if fits(r.X+i, y) {
				heights[i]++
			} else {
				heights[i] = 0
			}
		}
		// Widest run at least as tall as each column, with a stack.
		var stack []int
		for i := 0; i <= r.W; i++ {
			hgt := 0
			if i < r.W {
				hgt = heights[i]
			}
			for len(stack) > 0 && heights[stack[len(stack)-1]] >= hgt {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				left := 0
				if len(stack) > 0 {
					left = stack[len(stack)-1] + 1
				}
				if a := heights[top] * (i - left); a > bestArea {
					bestArea = a
					best = Rect{r.X + left, y - heights[top] + 1, i - left, heights[top]}
				}
			}
			if i < r.W {
				stack = append(stack, i)
			}
		}
	}
	return best
}

// Outside reports how far the square x, y is outside the map's --shape
// outline: 0 inside it, and always 0 for rect.
func (d *Dungeon) Outside(x, y int) int {
	if d.Opts.mask == nil {
		return 0
	}
	return d.Opts.mask.outside(x, y)
}
