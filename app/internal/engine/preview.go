package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"time"
)

var previewInterval = 200 * time.Millisecond

// SetPreviewFPS limits how often projector previews are captured.
func SetPreviewFPS(fps int) {
	if fps > 0 {
		previewInterval = time.Second / time.Duration(fps)
	}
}

// ProjectorJPEG encodes the latest projector snapshot. Returns the
// snapshot sequence so streams only send new frames.
func (e *Engine) ProjectorJPEG(lastSeq uint64) ([]byte, uint64) {
	e.snapMu.Lock()
	seq := e.snapSeq
	if seq == lastSeq {
		e.snapMu.Unlock()
		return nil, seq
	}
	img := image.NewRGBA(image.Rect(0, 0, e.snap.W, e.snap.H))
	for i, p := range e.snap.Pix {
		img.Pix[i*4] = uint8(p >> 16)
		img.Pix[i*4+1] = uint8(p >> 8)
		img.Pix[i*4+2] = uint8(p)
		img.Pix[i*4+3] = 255
	}
	e.snapMu.Unlock()
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70})
	return buf.Bytes(), seq
}

// CameraJPEG encodes the latest camera frame, optionally tinting
// detected motion red.
func (e *Engine) CameraJPEG(lastSeq uint64, overlay bool) ([]byte, uint64) {
	cam := e.Camera()
	if cam == nil {
		return nil, lastSeq
	}
	f := cam.Latest()
	if f == nil || f.Seq == lastSeq {
		return nil, lastSeq
	}
	var buf bytes.Buffer
	if !overlay {
		img := &image.Gray{Pix: f.Gray, Stride: f.W, Rect: image.Rect(0, 0, f.W, f.H)}
		_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70})
		return buf.Bytes(), f.Seq
	}
	mask, mw, mh := e.MotionMask()
	img := image.NewRGBA(image.Rect(0, 0, f.W, f.H))
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			g := f.Gray[y*f.W+x]
			c := color.RGBA{g, g, g, 255}
			if mw > 0 {
				mx, my := x*mw/f.W, y*mh/f.H
				if mask[my*mw+mx] != 0 {
					c = color.RGBA{255, g / 3, g / 3, 255}
				}
			}
			o := (y*f.W + x) * 4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = c.R, c.G, c.B, 255
		}
	}
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70})
	return buf.Bytes(), f.Seq
}
