// Package gfx is a tiny software rasteriser tuned for the Pi Zero W.
//
// Everything draws into a Canvas of 0x00RRGGBB pixels. Primitives are
// span-based (one inner loop per scanline) with cheap horizontal
// anti-aliasing, which is the best quality/cost trade-off on a single
// ARMv6 core.
package gfx

import "math"

// Canvas is a 32-bit XRGB8888 pixel buffer.
type Canvas struct {
	W, H int
	Pix  []uint32
}

func New(w, h int) *Canvas {
	return &Canvas{W: w, H: h, Pix: make([]uint32, w*h)}
}

// RGB packs a colour.
func RGB(r, g, b uint8) uint32 { return uint32(r)<<16 | uint32(g)<<8 | uint32(b) }

// Split unpacks a colour.
func Split(c uint32) (r, g, b uint8) { return uint8(c >> 16), uint8(c >> 8), uint8(c) }

// Lerp mixes two colours, t in [0,1].
func Lerp(a, b uint32, t float64) uint32 {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	return blend(a, b, uint32(t*256))
}

// Scale multiplies a colour's brightness by k (0..1+).
func Scale(c uint32, k float64) uint32 {
	r, g, b := Split(c)
	return RGB(clamp8(float64(r)*k), clamp8(float64(g)*k), clamp8(float64(b)*k))
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// Mode selects how a primitive combines with the canvas.
type Mode uint8

const (
	Over Mode = iota // alpha blend
	Add              // additive, saturating (glows)
)

// blend returns dst*(1-a) + src*a with a in 0..256.
func blend(dst, src, a uint32) uint32 {
	na := 256 - a
	rb := ((src&0xff00ff)*a + (dst&0xff00ff)*na) >> 8 & 0xff00ff
	g := ((src&0x00ff00)*a + (dst&0x00ff00)*na) >> 8 & 0x00ff00
	return rb | g
}

// add returns dst + src*a (saturating) with a in 0..256.
func add(dst, src, a uint32) uint32 {
	sr := ((src >> 16 & 0xff) * a) >> 8
	sg := ((src >> 8 & 0xff) * a) >> 8
	sb := ((src & 0xff) * a) >> 8
	r := (dst >> 16 & 0xff) + sr
	g := (dst >> 8 & 0xff) + sg
	b := (dst & 0xff) + sb
	if r > 255 {
		r = 255
	}
	if g > 255 {
		g = 255
	}
	if b > 255 {
		b = 255
	}
	return r<<16 | g<<8 | b
}

// Clear fills the whole canvas.
func (c *Canvas) Clear(col uint32) {
	if len(c.Pix) == 0 {
		return
	}
	c.Pix[0] = col
	for n := 1; n < len(c.Pix); n *= 2 {
		copy(c.Pix[n:], c.Pix[:n])
	}
}

// CopyFrom copies a same-sized canvas (e.g. a pre-rendered background).
func (c *Canvas) CopyFrom(src *Canvas) { copy(c.Pix, src.Pix) }

// Fade multiplies every pixel by k/256 (motion trails).
func (c *Canvas) Fade(k uint32) {
	for i, p := range c.Pix {
		rb := (p & 0xff00ff) * k >> 8 & 0xff00ff
		g := (p & 0x00ff00) * k >> 8 & 0x00ff00
		c.Pix[i] = rb | g
	}
}

// Set plots a single pixel (bounds checked).
func (c *Canvas) Set(x, y int, col uint32) {
	if x >= 0 && y >= 0 && x < c.W && y < c.H {
		c.Pix[y*c.W+x] = col
	}
}

func (c *Canvas) plot(i int, col uint32, a uint32, m Mode) {
	if m == Add {
		c.Pix[i] = add(c.Pix[i], col, a)
	} else if a >= 256 {
		c.Pix[i] = col
	} else {
		c.Pix[i] = blend(c.Pix[i], col, a)
	}
}

// span fills row y between real x0..x1 with fractional edge coverage.
// alpha is 0..256.
func (c *Canvas) span(y int, x0, x1 float64, col uint32, alpha uint32, m Mode) {
	if y < 0 || y >= c.H || x1 <= x0 || alpha == 0 {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if x1 > float64(c.W) {
		x1 = float64(c.W)
	}
	if x1 <= x0 {
		return
	}
	row := y * c.W
	ix0 := int(x0)
	ix1 := int(x1)
	if ix0 == ix1 { // sub-pixel span
		c.plot(row+ix0, col, uint32(float64(alpha)*(x1-x0)), m)
		return
	}
	// left edge
	if f := float64(ix0+1) - x0; f < 1 {
		c.plot(row+ix0, col, uint32(float64(alpha)*f), m)
		ix0++
	}
	// right edge
	if f := x1 - float64(ix1); f > 0 && ix1 < c.W {
		c.plot(row+ix1, col, uint32(float64(alpha)*f), m)
	}
	if ix0 >= ix1 {
		return
	}
	p := c.Pix[row+ix0 : row+ix1]
	switch {
	case m == Add:
		for i := range p {
			p[i] = add(p[i], col, alpha)
		}
	case alpha >= 256:
		for i := range p {
			p[i] = col
		}
	default:
		for i := range p {
			p[i] = blend(p[i], col, alpha)
		}
	}
}

func alpha8(a float64) uint32 {
	if a <= 0 {
		return 0
	}
	if a >= 1 {
		return 256
	}
	return uint32(a * 256)
}

// FillRect fills an axis aligned rectangle (integer coords).
func (c *Canvas) FillRect(x, y, w, h int, col uint32, a float64) {
	al := alpha8(a)
	for yy := y; yy < y+h; yy++ {
		c.span(yy, float64(x), float64(x+w), col, al, Over)
	}
}

// Rect draws a 1px*t outline.
func (c *Canvas) Rect(x, y, w, h, t int, col uint32) {
	c.FillRect(x, y, w, t, col, 1)
	c.FillRect(x, y+h-t, w, t, col, 1)
	c.FillRect(x, y, t, h, col, 1)
	c.FillRect(x+w-t, y, t, h, col, 1)
}

// FillCircle draws a filled, horizontally anti-aliased circle.
func (c *Canvas) FillCircle(cx, cy, r float64, col uint32, a float64, m Mode) {
	if r <= 0 {
		return
	}
	al := alpha8(a)
	y0 := int(math.Floor(cy - r))
	y1 := int(math.Ceil(cy + r))
	if y0 < 0 {
		y0 = 0
	}
	if y1 > c.H {
		y1 = c.H
	}
	r2 := r * r
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		d := r2 - dy*dy
		if d <= 0 {
			continue
		}
		h := math.Sqrt(d)
		c.span(y, cx-h, cx+h, col, al, m)
	}
}

// SoftCircle draws a circle whose alpha falls off towards the edge
// (quadratic). Good for glows and shadows. Costs one multiply per pixel.
func (c *Canvas) SoftCircle(cx, cy, r float64, col uint32, a float64, m Mode) {
	if r <= 0 || a <= 0 {
		return
	}
	x0, x1 := int(cx-r), int(cx+r)+1
	y0, y1 := int(cy-r), int(cy+r)+1
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > c.W {
		x1 = c.W
	}
	if y1 > c.H {
		y1 = c.H
	}
	inv := 1 / (r * r)
	amax := a * 256
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		dy2 := dy * dy * inv
		row := y * c.W
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - cx
			t := 1 - (dx*dx*inv + dy2)
			if t <= 0 {
				continue
			}
			c.plot(row+x, col, uint32(amax*t*t), m)
		}
	}
}

// Ring draws a circle outline of the given thickness.
func (c *Canvas) Ring(cx, cy, r, thick float64, col uint32, a float64, m Mode) {
	ro := r + thick/2
	ri := r - thick/2
	if ri < 0 {
		ri = 0
	}
	al := alpha8(a)
	y0 := int(math.Floor(cy - ro))
	y1 := int(math.Ceil(cy + ro))
	if y0 < 0 {
		y0 = 0
	}
	if y1 > c.H {
		y1 = c.H
	}
	ro2, ri2 := ro*ro, ri*ri
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - cy
		do := ro2 - dy*dy
		if do <= 0 {
			continue
		}
		ho := math.Sqrt(do)
		di := ri2 - dy*dy
		if di <= 0 {
			c.span(y, cx-ho, cx+ho, col, al, m)
			continue
		}
		hi := math.Sqrt(di)
		c.span(y, cx-ho, cx-hi, col, al, m)
		c.span(y, cx+hi, cx+ho, col, al, m)
	}
}

// FillTri fills a triangle.
func (c *Canvas) FillTri(x0, y0, x1, y1, x2, y2 float64, col uint32, a float64, m Mode) {
	al := alpha8(a)
	ymin := math.Min(y0, math.Min(y1, y2))
	ymax := math.Max(y0, math.Max(y1, y2))
	iy0 := int(math.Floor(ymin))
	iy1 := int(math.Ceil(ymax))
	if iy0 < 0 {
		iy0 = 0
	}
	if iy1 > c.H {
		iy1 = c.H
	}
	xs := [3][4]float64{{x0, y0, x1, y1}, {x1, y1, x2, y2}, {x2, y2, x0, y0}}
	for y := iy0; y < iy1; y++ {
		fy := float64(y) + 0.5
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, e := range xs {
			ay, by := e[1], e[3]
			if (fy < ay) == (fy < by) {
				continue
			}
			x := e[0] + (fy-ay)/(by-ay)*(e[2]-e[0])
			lo = math.Min(lo, x)
			hi = math.Max(hi, x)
		}
		if hi > lo {
			c.span(y, lo, hi, col, al, m)
		}
	}
}

// Line draws a thick line as two triangles.
func (c *Canvas) Line(x0, y0, x1, y1, w float64, col uint32, a float64) {
	dx, dy := x1-x0, y1-y0
	l := math.Hypot(dx, dy)
	if l == 0 {
		return
	}
	nx, ny := -dy/l*w/2, dx/l*w/2
	c.FillTri(x0+nx, y0+ny, x1+nx, y1+ny, x1-nx, y1-ny, col, a, Over)
	c.FillTri(x0+nx, y0+ny, x1-nx, y1-ny, x0-nx, y0-ny, col, a, Over)
}

// Luma returns the approximate brightness (0..255) of a pixel.
func Luma(p uint32) uint8 {
	r := p >> 16 & 0xff
	g := p >> 8 & 0xff
	b := p & 0xff
	return uint8((r*77 + g*150 + b*29) >> 8)
}
