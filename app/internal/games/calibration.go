package games

import (
	"fmt"

	"floorplay/internal/gfx"
)

// TestPattern helps focus and position the projector.
type TestPattern struct{ w, h int }

func NewTestPattern(w, h int) Game { return &TestPattern{w, h} }

func (t *TestPattern) Update(float64, *Input) {}

func (t *TestPattern) Draw(c *gfx.Canvas) {
	c.Clear(0)
	w, h := c.W, c.H
	grey := gfx.RGB(70, 70, 70)
	for i := 1; i < 10; i++ {
		c.FillRect(i*w/10, 0, 1, h, grey, 1)
		c.FillRect(0, i*h/10, w, 1, grey, 1)
	}
	c.Rect(0, 0, w, h, 3, gfx.RGB(255, 255, 255))
	// centre cross + circle (check the projection isn't stretched)
	cx, cy := w/2, h/2
	c.FillRect(cx-20, cy, 41, 1, gfx.RGB(255, 255, 255), 1)
	c.FillRect(cx, cy-20, 1, 41, gfx.RGB(255, 255, 255), 1)
	c.Ring(float64(cx), float64(cy), float64(h)*0.3, 2, gfx.RGB(255, 255, 255), 1, gfx.Over)
	// corner markers
	cols := []uint32{gfx.RGB(255, 60, 60), gfx.RGB(60, 255, 60), gfx.RGB(80, 140, 255), gfx.RGB(255, 220, 40)}
	labels := []string{"TL", "TR", "BR", "BL"}
	pos := [][2]int{{0, 0}, {w, 0}, {w, h}, {0, h}}
	s := h / 10
	for i, p := range pos {
		x := p[0] - s
		if p[0] == 0 {
			x = 0
		}
		y := p[1] - s
		if p[1] == 0 {
			y = 0
		}
		c.FillRect(x, y, s, s, cols[i], 1)
		c.Text(x+s/2-5, y+s/2-3, 1, labels[i], 0)
	}
	// colour bars
	bars := []uint32{0xffffff, 0xffff00, 0x00ffff, 0x00ff00, 0xff00ff, 0xff0000, 0x0000ff}
	bw := w / 3 / len(bars)
	for i, b := range bars {
		c.FillRect(w/3+i*bw, h*7/10+2, bw, h/12, b, 1)
	}
	c.TextCentered(cx, h*2/10, 2, "FLOOR PLAY", gfx.RGB(255, 255, 255))
	c.TextCentered(cx, h*2/10+20, 1, fmt.Sprintf("%dX%d TEST PATTERN", w, h), gfx.RGB(180, 180, 180))
}

// Dot is used by auto-calibration: one white dot on a flat background.
type Dot struct {
	X, Y, R float64 // normalised position, radius in px
	On      bool
	Level   uint8 // background grey level
}

func (d *Dot) Update(float64, *Input) {}

func (d *Dot) Draw(c *gfx.Canvas) {
	c.Clear(gfx.RGB(d.Level, d.Level, d.Level))
	if d.On {
		c.FillCircle(d.X*float64(c.W), d.Y*float64(c.H), d.R, gfx.RGB(255, 255, 255), 1, gfx.Over)
	}
}

// Black is a blank output.
type Black struct{}

func (Black) Update(float64, *Input) {}
func (Black) Draw(c *gfx.Canvas)     { c.Clear(0) }
