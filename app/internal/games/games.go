// Package games contains the interactive floor scenes.
//
// A game is two methods: Update (advance by dt seconds, reading the
// motion field) and Draw (render into the canvas). Everything is in
// canvas pixel coordinates; the engine already mapped camera motion
// into projector space, so a game never needs to know about the camera.
package games

import (
	"math"

	"floorplay/internal/gfx"
	"floorplay/internal/vision"
)

// Input is what a game sees of the world each frame.
type Input struct {
	W, H  float64   // canvas size in pixels
	V     []float32 // motion activity per cell, vision.GW x vision.GH, 0..1
	Onset []bool    // cells where someone just stepped in
	Level float32   // mean activity (0 = empty floor)
	Time  float64   // seconds since the game started
}

// Game is a scene.
type Game interface {
	Update(dt float64, in *Input)
	Draw(c *gfx.Canvas)
}

// Info describes a registered game.
type Info struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	New         func(w, h int) Game `json:"-"`
}

// All lists the games shown in the control surface, in order.
var All = []Info{
	{ID: "koi", Name: "Koi Pond", Description: "Koi glide under lily pads and scatter from footsteps; every step leaves a ripple.", New: NewKoi},
	{ID: "splash", Name: "Splash", Description: "Every step bursts into colourful fireworks on a night-time floor.", New: NewSplash},
	{ID: "leaves", Name: "Autumn Leaves", Description: "Kick through a pile of leaves; they swirl away from feet.", New: NewLeaves},
	{ID: "glow", Name: "Aurora", Description: "A glowing trail follows everyone. Also a handy calibration check.", New: NewGlow},
}

// Find returns a game by id.
func Find(id string) (Info, bool) {
	for _, g := range All {
		if g.ID == id {
			return g, true
		}
	}
	return Info{}, false
}

func (in *Input) cell(x, y float64) (int, int) {
	gx := int(x / in.W * vision.GW)
	gy := int(y / in.H * vision.GH)
	if gx < 0 {
		gx = 0
	} else if gx >= vision.GW {
		gx = vision.GW - 1
	}
	if gy < 0 {
		gy = 0
	} else if gy >= vision.GH {
		gy = vision.GH - 1
	}
	return gx, gy
}

// At samples motion at a canvas position.
func (in *Input) At(x, y float64) float32 {
	gx, gy := in.cell(x, y)
	return in.V[gy*vision.GW+gx]
}

// Repel returns a unit-ish direction pointing away from nearby motion,
// and its strength (0 = nothing nearby).
func (in *Input) Repel(x, y, radius float64) (fx, fy, strength float64) {
	cw := in.W / vision.GW
	ch := in.H / vision.GH
	gx0, gy0 := in.cell(x-radius, y-radius)
	gx1, gy1 := in.cell(x+radius, y+radius)
	r2 := radius * radius
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			v := float64(in.V[gy*vision.GW+gx])
			if v < 0.05 {
				continue
			}
			cx := (float64(gx) + 0.5) * cw
			cy := (float64(gy) + 0.5) * ch
			dx, dy := x-cx, y-cy
			d2 := dx*dx + dy*dy
			if d2 > r2 {
				continue
			}
			d := math.Sqrt(d2) + 1
			w := v * (1 - d/radius)
			fx += dx / d * w
			fy += dy / d * w
			strength += w
		}
	}
	if l := math.Hypot(fx, fy); l > 0 {
		fx, fy = fx/l, fy/l
	}
	return
}

// Onsets calls fn for each cell where activity just started.
func (in *Input) Onsets(fn func(x, y float64)) {
	cw := in.W / vision.GW
	ch := in.H / vision.GH
	for i, on := range in.Onset {
		if on {
			fn((float64(i%vision.GW)+0.5)*cw, (float64(i/vision.GW)+0.5)*ch)
		}
	}
}

// Active calls fn for each cell above a threshold.
func (in *Input) Active(th float32, fn func(x, y float64, v float32)) {
	cw := in.W / vision.GW
	ch := in.H / vision.GH
	for i, v := range in.V {
		if v >= th {
			fn((float64(i%vision.GW)+0.5)*cw, (float64(i/vision.GW)+0.5)*ch, v)
		}
	}
}

// --- small helpers shared by games ---

func wrapAngle(a float64) float64 {
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a < -math.Pi {
		a += 2 * math.Pi
	}
	return a
}

func turnToward(h, target, maxStep float64) float64 {
	d := wrapAngle(target - h)
	if d > maxStep {
		d = maxStep
	} else if d < -maxStep {
		d = -maxStep
	}
	return h + d
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// HSV to colour, h in [0,1).
func hsv(h, s, v float64) uint32 {
	h = h - math.Floor(h)
	i := int(h * 6)
	f := h*6 - float64(i)
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float64
	switch i % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return gfx.RGB(uint8(r*255), uint8(g*255), uint8(b*255))
}
