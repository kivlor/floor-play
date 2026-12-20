package vision

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
)

// Light is a photometric model of how the projector's light reaches
// each camera pixel:
//
//	camera ≈ ambient + B[i] * Curve[projectedLuma]
//
// B is measured per (processing-resolution) camera pixel by projecting
// black and white; Curve is the shared response (projector gamma ×
// camera gamma) measured from a few grey levels. With it the detector
// can predict what the camera *should* see and only flag differences:
// feet block projector light, so they show up even on top of animation.
type Light struct {
	W, H  int
	A     []float32 // ambient (camera level with black projected) when measured
	B     []float32
	Curve [256]float32
}

// Levels projected while measuring.
var LightLevels = []int{0, 64, 128, 192, 255}

// ComputeLight builds a model from full-res grey frames, one per
// LightLevels entry.
func ComputeLight(frames [][]uint8, w, h int) (*Light, error) {
	if len(frames) != len(LightLevels) {
		return nil, errors.New("wrong number of frames")
	}
	sw, sh, f := Size(w, h)
	small := make([][]uint8, len(frames))
	for k, fr := range frames {
		small[k] = make([]uint8, sw*sh)
		if f == 1 {
			copy(small[k], fr)
		} else {
			Downscale(fr, w, h, f, small[k])
		}
	}
	black, white := small[0], small[len(small)-1]
	l := &Light{W: sw, H: sh, A: make([]float32, sw*sh), B: make([]float32, sw*sh)}
	lit := 0
	for i := range l.B {
		l.A[i] = float32(black[i])
		b := float32(white[i]) - float32(black[i])
		if b < 0 {
			b = 0
		}
		l.B[i] = b
		if b > 15 {
			lit++
		}
	}
	if lit < len(l.B)/50 {
		return nil, errors.New("the camera can't see the projector's light (is it pointed at the projection? is the room very bright?)")
	}
	// response curve at each measured level
	pts := make([]float32, len(LightLevels))
	pts[len(pts)-1] = 1
	for k := 1; k < len(LightLevels)-1; k++ {
		var s float32
		n := 0
		for i, b := range l.B {
			if b > 15 {
				s += (float32(small[k][i]) - float32(black[i])) / b
				n++
			}
		}
		pts[k] = s / float32(n)
		if pts[k] < pts[k-1] {
			pts[k] = pts[k-1]
		}
		if pts[k] > 1 {
			pts[k] = 1
		}
	}
	for v := 0; v < 256; v++ {
		k := 0
		for k < len(LightLevels)-2 && v > LightLevels[k+1] {
			k++
		}
		a, b := LightLevels[k], LightLevels[k+1]
		t := float32(v-a) / float32(b-a)
		l.Curve[v] = pts[k] + (pts[k+1]-pts[k])*t
	}
	return l, nil
}

// Save writes the model to disk.
func (l *Light) Save(path string) error {
	var buf bytes.Buffer
	buf.WriteString("FPL2")
	binary.Write(&buf, binary.LittleEndian, int32(l.W))
	binary.Write(&buf, binary.LittleEndian, int32(l.H))
	binary.Write(&buf, binary.LittleEndian, l.Curve)
	binary.Write(&buf, binary.LittleEndian, l.A)
	binary.Write(&buf, binary.LittleEndian, l.B)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadLight reads a model saved with Save.
func LoadLight(path string) (*Light, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 12 || string(b[:4]) != "FPL2" {
		return nil, errors.New("bad light model file")
	}
	r := bytes.NewReader(b[4:])
	var w, h int32
	binary.Read(r, binary.LittleEndian, &w)
	binary.Read(r, binary.LittleEndian, &h)
	if w <= 0 || h <= 0 || w*h > 1<<20 {
		return nil, errors.New("bad light model size")
	}
	l := &Light{W: int(w), H: int(h), A: make([]float32, w*h), B: make([]float32, w*h)}
	if err := binary.Read(r, binary.LittleEndian, &l.Curve); err != nil {
		return nil, err
	}
	if err := binary.Read(r, binary.LittleEndian, l.A); err != nil {
		return nil, err
	}
	if err := binary.Read(r, binary.LittleEndian, l.B); err != nil {
		return nil, err
	}
	return l, nil
}
