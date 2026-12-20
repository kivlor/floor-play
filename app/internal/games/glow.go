package games

import (
	"math"

	"floorplay/internal/gfx"
	"floorplay/internal/vision"
)

// Glow renders the motion field directly as a smooth aurora. It's both
// a toy and the best way to check calibration: the glow should sit
// exactly under whoever is standing on the floor.
type Glow struct {
	w, h   int
	v      []float32
	pal    [256]uint32
	t      float64
	xi, yi []int
	xf, yf []float32
	Debug  bool // draw cell grid (calibration check)
}

func NewGlow(w, h int) Game { return newGlow(w, h) }

// NewMotionView is the calibration "verify" scene.
func NewMotionView(w, h int) Game { g := newGlow(w, h); g.Debug = true; return g }

func newGlow(w, h int) *Glow {
	g := &Glow{w: w, h: h, v: make([]float32, vision.GW*vision.GH)}
	// precompute bilinear sample positions for a half-res pass
	hw, hh := (w+1)/2, (h+1)/2
	g.xi, g.xf = make([]int, hw), make([]float32, hw)
	g.yi, g.yf = make([]int, hh), make([]float32, hh)
	for x := 0; x < hw; x++ {
		f := (float64(x*2)+1)/float64(w)*vision.GW - 0.5
		f = clampF(f, 0, vision.GW-1.001)
		g.xi[x], g.xf[x] = int(f), float32(f-math.Floor(f))
	}
	for y := 0; y < hh; y++ {
		f := (float64(y*2)+1)/float64(h)*vision.GH - 0.5
		f = clampF(f, 0, vision.GH-1.001)
		g.yi[y], g.yf[y] = int(f), float32(f-math.Floor(f))
	}
	return g
}

func (g *Glow) Update(dt float64, in *Input) {
	g.t += dt
	copy(g.v, in.V)
	base := g.t * 0.03
	for i := range g.pal {
		t := float64(i) / 255
		if g.Debug {
			g.pal[i] = gfx.RGB(uint8(t*60), uint8(t*255), uint8(t*120))
			continue
		}
		v := math.Pow(t, 0.7)
		g.pal[i] = hsv(base+t*0.35, 0.9-0.4*t, v)
	}
}

func (g *Glow) Draw(c *gfx.Canvas) {
	hw, hh := len(g.xi), len(g.yi)
	for y := 0; y < hh; y++ {
		r0 := g.yi[y] * vision.GW
		r1 := r0 + vision.GW
		fy := g.yf[y]
		row0 := y * 2 * c.W
		row1 := row0 + c.W
		last := y*2+1 >= c.H
		for x := 0; x < hw; x++ {
			i, fx := g.xi[x], g.xf[x]
			a := g.v[r0+i]*(1-fx) + g.v[r0+i+1]*fx
			b := g.v[r1+i]*(1-fx) + g.v[r1+i+1]*fx
			v := a*(1-fy) + b*fy
			idx := int(v * 255)
			if idx > 255 {
				idx = 255
			}
			p := g.pal[idx]
			px := x * 2
			c.Pix[row0+px] = p
			if px+1 < c.W {
				c.Pix[row0+px+1] = p
			}
			if !last {
				c.Pix[row1+px] = p
				if px+1 < c.W {
					c.Pix[row1+px+1] = p
				}
			}
		}
	}
	if g.Debug {
		grid := gfx.RGB(40, 40, 60)
		for i := 0; i <= 8; i++ {
			x := i * (c.W - 1) / 8
			c.FillRect(x, 0, 1, c.H, grid, 1)
		}
		for i := 0; i <= 4; i++ {
			y := i * (c.H - 1) / 4
			c.FillRect(0, y, c.W, 1, grid, 1)
		}
		c.Rect(0, 0, c.W, c.H, 2, gfx.RGB(200, 200, 200))
	}
}
