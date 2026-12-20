package vision

import "floorplay/internal/calib"

// Grid size of the motion field in projector space (16:9).
const (
	GW = 64
	GH = 36
	// Mask is painted at half resolution.
	MW = GW / 2
	MH = GH / 2
)

// Field is per-cell motion activity (0..1) in projector space.
type Field struct {
	V      []float32 // smoothed activity
	Raw    []float32 // this frame's (suppressed) activity
	Onset  []bool    // cells that just became active
	Ignore []bool    // MW*MH painted mask

	lut      []int32 // small camera pixel -> cell index (-1 outside)
	cellPix  []float32
	lutW     int
	lutH     int
	camToPrj calib.H
	cooldown []float32
}

func NewField() *Field {
	return &Field{
		V:        make([]float32, GW*GH),
		Raw:      make([]float32, GW*GH),
		Onset:    make([]bool, GW*GH),
		Ignore:   make([]bool, MW*MH),
		cooldown: make([]float32, GW*GH),
		camToPrj: calib.Identity,
	}
}

// SetCalibration updates the camera->projector mapping.
func (f *Field) SetCalibration(h calib.H) {
	f.camToPrj = h
	f.lutW, f.lutH = 0, 0 // force rebuild
}

func (f *Field) buildLUT(w, h int) {
	f.lut = make([]int32, w*h)
	f.cellPix = make([]float32, GW*GH)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			u, v := f.camToPrj.Apply((float64(x)+0.5)/float64(w), (float64(y)+0.5)/float64(h))
			i := y*w + x
			if u < 0 || v < 0 || u >= 1 || v >= 1 {
				f.lut[i] = -1
				continue
			}
			c := int(v*GH)*GW + int(u*GW)
			f.lut[i] = int32(c)
			f.cellPix[c]++
		}
	}
	f.lutW, f.lutH = w, h
}

// Update integrates a detector mask.
func (f *Field) Update(d *Detector, p Params, dt float64) {
	if d.W == 0 {
		return
	}
	if d.W != f.lutW || d.H != f.lutH {
		f.buildLUT(d.W, d.H)
	}
	for i := range f.Raw {
		f.Raw[i] = 0
	}
	for i, m := range d.Mask {
		if m != 0 {
			if c := f.lut[i]; c >= 0 {
				f.Raw[c]++
			}
		}
	}
	gain := float32(p.Gain)
	rel := float32(p.Release * dt)
	fdt := float32(dt)
	for c := range f.Raw {
		r := float32(0)
		if n := f.cellPix[c]; n > 0 {
			r = f.Raw[c] / n * gain
		}
		if f.Ignore[(c/GW/2)*MW+(c%GW)/2] {
			r = 0
		}
		if r > 1 {
			r = 1
		}
		f.Raw[c] = r
		prev := f.V[c]
		if r > prev {
			f.V[c] = prev + (r-prev)*0.6
		} else {
			f.V[c] = prev - rel*prev - rel*0.05
			if f.V[c] < 0 {
				f.V[c] = 0
			}
		}
		if f.cooldown[c] > 0 {
			f.cooldown[c] -= fdt
		}
		f.Onset[c] = false
		if prev < 0.2 && f.V[c] >= 0.35 && f.cooldown[c] <= 0 {
			f.Onset[c] = true
			f.cooldown[c] = 0.6
		}
	}
	// Fill holes: cells the camera can't see borrow from neighbours so
	// sparse camera coverage doesn't produce a checkerboard.
	for c := range f.V {
		if f.cellPix[c] == 0 {
			x, y := c%GW, c/GW
			var s float32
			var n float32
			for _, o := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				xx, yy := x+o[0], y+o[1]
				if xx >= 0 && yy >= 0 && xx < GW && yy < GH && f.cellPix[yy*GW+xx] > 0 {
					s += f.V[yy*GW+xx]
					n++
				}
			}
			if n > 0 {
				f.V[c] = s / n
			}
		}
	}
}

// Clear zeroes all activity.
func (f *Field) Clear() {
	for i := range f.V {
		f.V[i], f.Raw[i], f.Onset[i] = 0, 0, false
	}
}

// Level is the mean activity.
func (f *Field) Level() float32 {
	var s float32
	for _, v := range f.V {
		s += v
	}
	return s / float32(len(f.V))
}

// Coverage reports the fraction of cells the camera can see.
func (f *Field) Coverage() float64 {
	if f.cellPix == nil {
		return 0
	}
	n := 0
	for _, c := range f.cellPix {
		if c > 0 {
			n++
		}
	}
	return float64(n) / float64(len(f.cellPix))
}
