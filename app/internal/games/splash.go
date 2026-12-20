package games

import (
	"math"
	"math/rand/v2"

	"floorplay/internal/gfx"
)

type particle struct {
	x, y, vx, vy, life, max, r float64
	col                        uint32
}

// Splash: steps burst into fireworks.
type Splash struct {
	w, h  float64
	parts []particle
	rings []ripple
	hue   float64
	idle  float64
}

func NewSplash(w, h int) Game { return &Splash{w: float64(w), h: float64(h)} }

func (s *Splash) burst(x, y float64, n int) {
	s.hue += 0.13
	base := s.hue
	sc := s.w / 640
	for i := 0; i < n && len(s.parts) < 600; i++ {
		a := rand.Float64() * 2 * math.Pi
		sp := (40 + rand.Float64()*110) * sc
		s.parts = append(s.parts, particle{
			x: x, y: y, vx: math.Cos(a) * sp, vy: math.Sin(a) * sp,
			max: 0.8 + rand.Float64()*0.8, r: (1.5 + rand.Float64()*2) * sc,
			col: hsv(base+rand.Float64()*0.12, 0.8, 1),
		})
	}
	if len(s.rings) < 30 {
		s.rings = append(s.rings, ripple{x: x, y: y, max: 60 * sc})
	}
}

func (s *Splash) Update(dt float64, in *Input) {
	in.Onsets(func(x, y float64) { s.burst(x, y, 18) })
	// sparkle trail where people are moving
	in.Active(0.5, func(x, y float64, v float32) {
		if rand.Float64() < float64(v)*dt*3 && len(s.parts) < 600 {
			s.parts = append(s.parts, particle{x: x, y: y, vx: (rand.Float64() - 0.5) * 20, vy: (rand.Float64() - 0.5) * 20,
				max: 0.6, r: 1.5 * s.w / 640, col: hsv(s.hue+rand.Float64()*0.2, 0.5, 1)})
		}
	})
	s.idle -= dt
	if s.idle <= 0 {
		s.idle = 2 + rand.Float64()*2
		if in.Level < 0.01 {
			s.burst(s.w*(0.15+rand.Float64()*0.7), s.h*(0.15+rand.Float64()*0.7), 12)
		}
	}
	live := s.parts[:0]
	drag := math.Pow(0.15, dt)
	for _, p := range s.parts {
		p.life += dt
		p.vx *= drag
		p.vy *= drag
		p.x += p.vx * dt
		p.y += p.vy * dt
		if p.life < p.max {
			live = append(live, p)
		}
	}
	s.parts = live
	lr := s.rings[:0]
	for _, r := range s.rings {
		r.life += dt
		r.r = r.max * math.Sqrt(r.life)
		if r.life < 1 {
			lr = append(lr, r)
		}
	}
	s.rings = lr
}

func (s *Splash) Draw(c *gfx.Canvas) {
	c.Fade(200) // trails
	for _, r := range s.rings {
		c.Ring(r.x, r.y, r.r, 2.5, gfx.RGB(120, 140, 255), (1-r.life)*0.5, gfx.Add)
	}
	for _, p := range s.parts {
		a := 1 - p.life/p.max
		c.FillCircle(p.x, p.y, p.r, p.col, a, gfx.Add)
	}
}
