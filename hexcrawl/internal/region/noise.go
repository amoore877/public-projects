package region

import (
	"math"
	"math/rand/v2"
)

// noise is seeded 2D gradient (Perlin) noise.
type noise struct {
	perm [512]uint8
}

func newNoise(rng *rand.Rand) *noise {
	n := &noise{}
	p := rng.Perm(256)
	for i := range 512 {
		n.perm[i] = uint8(p[i&255])
	}
	return n
}

var grads = [8][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1},
	{math.Sqrt2 / 2, math.Sqrt2 / 2}, {-math.Sqrt2 / 2, math.Sqrt2 / 2},
	{math.Sqrt2 / 2, -math.Sqrt2 / 2}, {-math.Sqrt2 / 2, -math.Sqrt2 / 2}}

func fade(t float64) float64 { return t * t * t * (t*(t*6-15) + 10) }

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func (n *noise) grad(ix, iy int, x, y float64) float64 {
	g := grads[n.perm[int(n.perm[ix&255])+(iy&255)]&7]
	return g[0]*x + g[1]*y
}

// at is noise at (x, y), roughly in [-1, 1].
func (n *noise) at(x, y float64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	ix, iy := int(x0), int(y0)
	fx, fy := x-x0, y-y0
	u, v := fade(fx), fade(fy)
	a := n.grad(ix, iy, fx, fy)
	b := n.grad(ix+1, iy, fx-1, fy)
	c := n.grad(ix, iy+1, fx, fy-1)
	d := n.grad(ix+1, iy+1, fx-1, fy-1)
	return lerp(lerp(a, b, u), lerp(c, d, u), v) * 1.4
}

// fbm is fractal noise: octaves halving in size, normalised to about
// [-1, 1].
func (n *noise) fbm(x, y float64, octaves int) float64 {
	sum, amp, norm := 0.0, 1.0, 0.0
	for range octaves {
		sum += amp * n.at(x, y)
		norm += amp
		amp *= 0.5
		x, y = x*2+17.3, y*2-9.1
	}
	return sum / norm
}

// ridge is ridged fractal noise in [0, 1]: high along sharp crests, for
// mountain ranges.
func (n *noise) ridge(x, y float64, octaves int) float64 {
	sum, amp, norm := 0.0, 1.0, 0.0
	for range octaves {
		r := 1 - math.Abs(n.at(x, y))
		sum += amp * r * r
		norm += amp
		amp *= 0.5
		x, y = x*2+5.7, y*2+31.9
	}
	return sum / norm
}
