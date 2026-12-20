package games

import (
	"math"
	"math/rand/v2"

	"floorplay/internal/gfx"
)

type leaf struct {
	x, y, vx, vy, rot, spin, size float64
	col                           uint32
}

// Leaves: kick through a pile of autumn leaves.
type Leaves struct {
	w, h   float64
	bg     *gfx.Canvas
	leaves []leaf
	wind   float64
	t      float64
}

var leafCols = []uint32{
	gfx.RGB(200, 80, 20), gfx.RGB(220, 140, 30), gfx.RGB(170, 40, 20),
	gfx.RGB(230, 180, 50), gfx.RGB(140, 70, 25), gfx.RGB(190, 110, 40),
}

func NewLeaves(w, h int) Game {
	l := &Leaves{w: float64(w), h: float64(h), bg: gfx.New(w, h)}
	// dark path/grass floor
	l.bg.Clear(gfx.RGB(22, 26, 16))
	for i := 0; i < 400; i++ {
		x, y := rand.Float64()*l.w, rand.Float64()*l.h
		l.bg.FillCircle(x, y, 1+rand.Float64()*4, gfx.RGB(uint8(25+rand.IntN(20)), uint8(32+rand.IntN(20)), uint8(16+rand.IntN(10))), 0.6, gfx.Over)
	}
	sc := l.w / 640
	for i := 0; i < 90; i++ {
		l.leaves = append(l.leaves, leaf{
			x: rand.Float64() * l.w, y: rand.Float64() * l.h,
			rot: rand.Float64() * 2 * math.Pi, size: (6 + rand.Float64()*6) * sc,
			col: leafCols[rand.IntN(len(leafCols))],
		})
	}
	return l
}

func (l *Leaves) Update(dt float64, in *Input) {
	l.t += dt
	l.wind = math.Sin(l.t*0.2)*6 + math.Sin(l.t*0.53)*3
	sc := l.w / 640
	drag := math.Pow(0.08, dt)
	for i := range l.leaves {
		p := &l.leaves[i]
		fx, fy, s := in.Repel(p.x, p.y, 50*sc)
		if s > 0.05 {
			k := s * 900 * sc * dt
			p.vx += fx*k + (rand.Float64()-0.5)*k*0.5
			p.vy += fy*k + (rand.Float64()-0.5)*k*0.5
			p.spin += (rand.Float64() - 0.5) * s * 30 * dt
		}
		p.vx += l.wind * sc * dt
		p.vx *= drag
		p.vy *= drag
		p.spin *= drag
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.rot += p.spin * dt
		// wrap around softly so the floor never empties
		if p.x < -10 {
			p.x += l.w + 20
		} else if p.x > l.w+10 {
			p.x -= l.w + 20
		}
		if p.y < -10 {
			p.y += l.h + 20
		} else if p.y > l.h+10 {
			p.y -= l.h + 20
		}
	}
}

func (l *Leaves) Draw(c *gfx.Canvas) {
	c.CopyFrom(l.bg)
	for _, p := range l.leaves {
		ca, sa := math.Cos(p.rot), math.Sin(p.rot)
		hx, hy := ca*p.size, sa*p.size // half length
		wx, wy := -sa*p.size*0.45, ca*p.size*0.45
		lift := math.Min(1, math.Hypot(p.vx, p.vy)/80)
		so := 2 + lift*5
		c.FillTri(p.x+hx+so, p.y+hy+so, p.x+wx+so, p.y+wy+so, p.x-hx+so, p.y-hy+so, 0, 0.3, gfx.Over)
		c.FillTri(p.x+hx+so, p.y+hy+so, p.x-wx+so, p.y-wy+so, p.x-hx+so, p.y-hy+so, 0, 0.3, gfx.Over)
		c.FillTri(p.x+hx, p.y+hy, p.x+wx, p.y+wy, p.x-hx, p.y-hy, p.col, 1, gfx.Over)
		c.FillTri(p.x+hx, p.y+hy, p.x-wx, p.y-wy, p.x-hx, p.y-hy, gfx.Scale(p.col, 0.8), 1, gfx.Over)
		c.Line(p.x-hx*1.3, p.y-hy*1.3, p.x+hx*0.9, p.y+hy*0.9, 0.8, gfx.Scale(p.col, 0.55), 1)
	}
}
