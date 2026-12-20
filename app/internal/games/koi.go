package games

import (
	"math"
	"math/rand/v2"

	"floorplay/internal/gfx"
)

const koiSegs = 12

var koiProfile = [koiSegs]float64{0.80, 0.97, 1.0, 0.97, 0.9, 0.8, 0.68, 0.56, 0.44, 0.34, 0.26, 0.2}

type koiSpot struct {
	seg  int
	side float64 // lateral offset in body radii
	r    float64 // radius in body radii
	col  uint32
}

type koi struct {
	x, y, heading float64
	speed, base   float64
	size          float64
	spine         [koiSegs][2]float64
	body          uint32
	spots         []koiSpot
	phase         float64
	panic         float64
	wander        float64
}

type ripple struct {
	x, y, r, life, max float64
}

type pad struct {
	x, y, r, rot, drift float64
	flower              bool
}

// Koi is a pond: fish wander, flee motion, steps make ripples.
type Koi struct {
	w, h    float64
	bg      *gfx.Canvas
	fish    []*koi
	ripples []ripple
	pads    []pad
	rain    float64
}

var (
	koiOrange = gfx.RGB(240, 110, 30)
	koiRed    = gfx.RGB(215, 50, 30)
	koiWhite  = gfx.RGB(245, 240, 230)
	koiBlack  = gfx.RGB(25, 25, 30)
	koiGold   = gfx.RGB(250, 190, 60)
)

func NewKoi(w, h int) Game {
	k := &Koi{w: float64(w), h: float64(h)}
	k.bg = gfx.New(w, h)
	k.paintBackground()
	scale := k.w / 640
	n := 7
	for i := 0; i < n; i++ {
		f := &koi{
			x:       rand.Float64()*k.w*0.6 + k.w*0.2,
			y:       rand.Float64()*k.h*0.6 + k.h*0.2,
			heading: rand.Float64() * 2 * math.Pi,
			size:    (14 + rand.Float64()*8) * scale,
			base:    (22 + rand.Float64()*14) * scale,
			phase:   rand.Float64() * 10,
			wander:  rand.Float64()*2 - 1,
		}
		f.speed = f.base
		for s := range f.spine {
			f.spine[s] = [2]float64{f.x - math.Cos(f.heading)*float64(s)*f.size*0.4, f.y - math.Sin(f.heading)*float64(s)*f.size*0.4}
		}
		// Varieties: kohaku (white/red), ogon (gold), showa (black/red/white), orange
		switch i % 4 {
		case 0:
			f.body = koiWhite
			for j := 0; j < 3; j++ {
				f.spots = append(f.spots, koiSpot{seg: 1 + rand.IntN(6), side: rand.Float64() - 0.5, r: 0.5 + rand.Float64()*0.35, col: koiRed})
			}
		case 1:
			f.body = koiGold
		case 2:
			f.body = koiBlack
			for j := 0; j < 3; j++ {
				f.spots = append(f.spots, koiSpot{seg: rand.IntN(7), side: rand.Float64() - 0.5, r: 0.45 + rand.Float64()*0.3, col: koiRed})
			}
			f.spots = append(f.spots, koiSpot{seg: 0, side: 0, r: 0.5, col: koiWhite})
		default:
			f.body = koiOrange
			for j := 0; j < 2; j++ {
				f.spots = append(f.spots, koiSpot{seg: 2 + rand.IntN(5), side: rand.Float64() - 0.5, r: 0.4 + rand.Float64()*0.3, col: koiWhite})
			}
		}
		k.fish = append(k.fish, f)
	}
	for i := 0; i < 5; i++ {
		k.pads = append(k.pads, pad{
			x: rand.Float64() * k.w, y: rand.Float64() * k.h,
			r:   (18 + rand.Float64()*16) * scale,
			rot: rand.Float64() * 2 * math.Pi, drift: (rand.Float64() - 0.5) * 0.05,
			flower: i%2 == 0,
		})
	}
	return k
}

func (k *Koi) paintBackground() {
	c := k.bg
	top := gfx.RGB(8, 44, 52)
	bot := gfx.RGB(4, 26, 36)
	for y := 0; y < c.H; y++ {
		col := gfx.Lerp(top, bot, float64(y)/float64(c.H))
		for x := 0; x < c.W; x++ {
			c.Pix[y*c.W+x] = col
		}
	}
	// pebbles and dark rocks on the pond floor
	for i := 0; i < 140; i++ {
		x, y := rand.Float64()*float64(c.W), rand.Float64()*float64(c.H)
		r := 2 + rand.Float64()*6
		c.SoftCircle(x, y, r*1.6, gfx.RGB(0, 0, 0), 0.25, gfx.Over)
		c.FillCircle(x, y, r, gfx.RGB(uint8(20+rand.IntN(25)), uint8(50+rand.IntN(25)), uint8(55+rand.IntN(20))), 0.5, gfx.Over)
	}
	for i := 0; i < 6; i++ {
		x, y := rand.Float64()*float64(c.W), rand.Float64()*float64(c.H)
		c.SoftCircle(x, y, 40+rand.Float64()*50, gfx.RGB(0, 10, 14), 0.5, gfx.Over)
	}
	// vignette
	cx, cy := float64(c.W)/2, float64(c.H)/2
	maxd := math.Hypot(cx, cy)
	for y := 0; y < c.H; y += 1 {
		for x := 0; x < c.W; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy) / maxd
			if d > 0.6 {
				i := y*c.W + x
				c.Pix[i] = gfx.Scale(c.Pix[i], 1-(d-0.6)*1.2)
			}
		}
	}
}

func (k *Koi) addRipple(x, y, size float64) {
	if len(k.ripples) > 40 {
		return
	}
	k.ripples = append(k.ripples, ripple{x: x, y: y, life: 0, max: (1.4 + rand.Float64()*0.6) * size})
}

func (k *Koi) Update(dt float64, in *Input) {
	margin := math.Min(k.w, k.h) * 0.12
	fleeR := k.w * 0.16
	for _, f := range k.fish {
		f.phase += dt * (3 + f.panic*10)
		// wander
		f.wander += (rand.Float64() - 0.5) * dt * 2
		f.wander = clampF(f.wander, -1, 1)
		f.heading += f.wander * dt * 0.8

		// stay in the pond
		if f.x < margin || f.x > k.w-margin || f.y < margin || f.y > k.h-margin {
			to := math.Atan2(k.h/2-f.y, k.w/2-f.x)
			f.heading = turnToward(f.heading, to, dt*2.2)
		}
		// flee feet
		fx, fy, s := in.Repel(f.x, f.y, fleeR)
		if s > 0.08 {
			f.heading = turnToward(f.heading, math.Atan2(fy, fx), dt*(5+s*4))
			f.panic = math.Min(1, f.panic+s*dt*6)
		}
		f.panic = math.Max(0, f.panic-dt*0.5)
		target := f.base * (1 + 3.5*f.panic)
		f.speed += (target - f.speed) * math.Min(1, dt*4)

		f.x += math.Cos(f.heading) * f.speed * dt
		f.y += math.Sin(f.heading) * f.speed * dt
		f.x = clampF(f.x, -20, k.w+20)
		f.y = clampF(f.y, -20, k.h+20)

		// spine follows head, with a swimming wiggle
		wig := math.Sin(f.phase) * f.size * 0.12
		f.spine[0] = [2]float64{f.x - math.Sin(f.heading)*wig*0.3, f.y + math.Cos(f.heading)*wig*0.3}
		seg := f.size * 0.4
		for s := 1; s < koiSegs; s++ {
			px, py := f.spine[s-1][0], f.spine[s-1][1]
			dx, dy := f.spine[s][0]-px, f.spine[s][1]-py
			d := math.Hypot(dx, dy)
			if d > 0 {
				f.spine[s] = [2]float64{px + dx/d*seg, py + dy/d*seg}
			}
		}
	}

	in.Onsets(func(x, y float64) { k.addRipple(x, y, k.w*0.06) })

	// gentle raindrops when nobody is around (attract mode)
	k.rain -= dt
	if k.rain <= 0 {
		k.rain = 1.5 + rand.Float64()*3
		if in.Level < 0.01 {
			k.addRipple(rand.Float64()*k.w, rand.Float64()*k.h, k.w*0.04)
		}
	}

	live := k.ripples[:0]
	for _, r := range k.ripples {
		r.life += dt
		r.r = r.max * math.Sqrt(r.life/1.6)
		if r.life < 1.6 {
			live = append(live, r)
		}
	}
	k.ripples = live

	for i := range k.pads {
		p := &k.pads[i]
		p.rot += p.drift * dt
		// pads bob away from feet a little
		fx, fy, s := in.Repel(p.x, p.y, p.r*2.5)
		p.x += fx * s * dt * 30
		p.y += fy * s * dt * 30
		p.x = clampF(p.x, 0, k.w)
		p.y = clampF(p.y, 0, k.h)
	}
}

func (k *Koi) drawFish(c *gfx.Canvas, f *koi, shadow bool) {
	ox, oy := 0.0, 0.0
	alpha := 1.0
	if shadow {
		ox, oy = f.size*0.5, f.size*0.7
		alpha = 0.35
	}
	col := func(c uint32) uint32 {
		if shadow {
			return 0
		}
		return c
	}
	tail := f.spine[koiSegs-1]
	prev := f.spine[koiSegs-2]
	ang := math.Atan2(tail[1]-prev[1], tail[0]-prev[0]) + math.Sin(f.phase-1.5)*0.5
	tl := f.size * 0.9
	spread := 0.55
	finCol := gfx.Lerp(f.body, gfx.RGB(255, 255, 255), 0.3)
	c.FillTri(tail[0]+ox, tail[1]+oy,
		tail[0]+math.Cos(ang-spread)*tl+ox, tail[1]+math.Sin(ang-spread)*tl+oy,
		tail[0]+math.Cos(ang+spread)*tl+ox, tail[1]+math.Sin(ang+spread)*tl+oy,
		col(finCol), alpha*0.75, gfx.Over)
	// pectoral fins
	p := f.spine[2]
	h := math.Atan2(f.spine[1][1]-f.spine[3][1], f.spine[1][0]-f.spine[3][0])
	flap := math.Sin(f.phase*0.7) * 0.3
	for _, side := range []float64{-1, 1} {
		a := h + side*(2.2+flap)
		fl := f.size * 0.75
		c.FillTri(p[0]+ox, p[1]+oy,
			p[0]+math.Cos(a)*fl+ox, p[1]+math.Sin(a)*fl+oy,
			p[0]+math.Cos(a+side*0.5)*fl*0.7+ox, p[1]+math.Sin(a+side*0.5)*fl*0.7+oy,
			col(finCol), alpha*0.6, gfx.Over)
	}
	// body, tail first
	bodyCol := col(f.body)
	if shadow {
		// one soft pass is cheaper and looks better for shadows
		for s := koiSegs - 1; s >= 0; s -= 2 {
			r := f.size * 0.5 * koiProfile[s]
			c.FillCircle(f.spine[s][0]+ox, f.spine[s][1]+oy, r*1.1, 0, alpha*0.6, gfx.Over)
		}
		return
	}
	for s := koiSegs - 1; s >= 0; s-- {
		r := f.size * 0.5 * koiProfile[s]
		c.FillCircle(f.spine[s][0], f.spine[s][1], r, bodyCol, 1, gfx.Over)
		if s > 0 { // in-between circle keeps the outline smooth
			r2 := f.size * 0.25 * (koiProfile[s] + koiProfile[s-1])
			c.FillCircle((f.spine[s][0]+f.spine[s-1][0])/2, (f.spine[s][1]+f.spine[s-1][1])/2, r2, bodyCol, 1, gfx.Over)
		}
	}
	for _, sp := range f.spots {
		a, b := f.spine[sp.seg], f.spine[sp.seg+1]
		dx, dy := a[0]-b[0], a[1]-b[1]
		d := math.Hypot(dx, dy) + 1e-6
		nx, ny := -dy/d, dx/d
		br := f.size * 0.5 * koiProfile[sp.seg]
		c.FillCircle(a[0]+nx*sp.side*br, a[1]+ny*sp.side*br, br*sp.r, sp.col, 1, gfx.Over)
	}
	// eyes
	hd := f.spine[0]
	ex, ey := math.Cos(h), math.Sin(h)
	for _, side := range []float64{-1, 1} {
		c.FillCircle(hd[0]+ex*f.size*0.2-ey*side*f.size*0.22, hd[1]+ey*f.size*0.2+ex*side*f.size*0.22, f.size*0.06+0.6, gfx.RGB(10, 10, 10), 1, gfx.Over)
	}
}

func (k *Koi) Draw(c *gfx.Canvas) {
	c.CopyFrom(k.bg)
	for _, f := range k.fish {
		k.drawFish(c, f, true)
	}
	for _, f := range k.fish {
		k.drawFish(c, f, false)
	}
	for _, r := range k.ripples {
		a := 1 - r.life/1.6
		c.Ring(r.x, r.y, r.r, 2, gfx.RGB(180, 230, 230), a*0.55, gfx.Add)
		if r.r > 8 {
			c.Ring(r.x, r.y, r.r*0.6, 1.5, gfx.RGB(180, 230, 230), a*0.35, gfx.Add)
		}
	}
	padCol := gfx.RGB(40, 120, 50)
	padDark := gfx.RGB(25, 85, 35)
	for _, p := range k.pads {
		c.SoftCircle(p.x+p.r*0.25, p.y+p.r*0.35, p.r*1.2, 0, 0.35, gfx.Over)
		c.FillCircle(p.x, p.y, p.r, padCol, 1, gfx.Over)
		c.FillCircle(p.x-p.r*0.15, p.y-p.r*0.15, p.r*0.6, gfx.Lerp(padCol, gfx.RGB(90, 170, 80), 0.4), 0.4, gfx.Over)
		// the notch
		c.FillTri(p.x, p.y,
			p.x+math.Cos(p.rot-0.25)*p.r*1.1, p.y+math.Sin(p.rot-0.25)*p.r*1.1,
			p.x+math.Cos(p.rot+0.25)*p.r*1.1, p.y+math.Sin(p.rot+0.25)*p.r*1.1,
			k.bg.Pix[clampIdx(k.bg, p.x+math.Cos(p.rot)*p.r*0.7, p.y+math.Sin(p.rot)*p.r*0.7)], 1, gfx.Over)
		c.Line(p.x, p.y, p.x+math.Cos(p.rot+math.Pi)*p.r*0.85, p.y+math.Sin(p.rot+math.Pi)*p.r*0.85, 1, padDark, 0.6)
		if p.flower {
			fx, fy := p.x-math.Cos(p.rot)*p.r*0.3, p.y-math.Sin(p.rot)*p.r*0.3
			for i := 0; i < 6; i++ {
				a := float64(i) * math.Pi / 3
				c.FillCircle(fx+math.Cos(a)*p.r*0.22, fy+math.Sin(a)*p.r*0.22, p.r*0.18, gfx.RGB(250, 180, 210), 1, gfx.Over)
			}
			c.FillCircle(fx, fy, p.r*0.14, gfx.RGB(255, 220, 90), 1, gfx.Over)
		}
	}
}

func clampIdx(c *gfx.Canvas, x, y float64) int {
	xi := int(clampF(x, 0, float64(c.W-1)))
	yi := int(clampF(y, 0, float64(c.H-1)))
	return yi*c.W + xi
}
