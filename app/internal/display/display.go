// Package display puts a gfx.Canvas on the projector.
package display

import "floorplay/internal/gfx"

// Display presents frames.
type Display interface {
	// Size is the render (canvas) size the display wants.
	Size() (w, h int)
	Present(c *gfx.Canvas) error
	Info() string
	Close()
}

// Null discards frames (desktop dev: watch /stream/projector instead).
type Null struct{ W, H int }

func (n *Null) Size() (int, int)          { return n.W, n.H }
func (n *Null) Present(*gfx.Canvas) error { return nil }
func (n *Null) Info() string              { return "none (preview only)" }
func (n *Null) Close()                    {}
