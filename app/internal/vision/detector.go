// Package vision turns camera frames into a motion field in projector
// space.
package vision

// Params tune motion detection. Exposed in the web UI.
type Params struct {
	Threshold   int     `json:"threshold"`   // per-pixel diff (0..255) that counts as motion
	LearnRate   float64 `json:"learnRate"`   // background adaptation per frame (0..1)
	Release     float64 `json:"release"`     // how fast motion fades, per second
	Gain        float64 `json:"gain"`        // multiplies cell activity
	Suppression float64 `json:"suppression"` // 0..1 how hard to ignore our own projected animation
}

var DefaultParams = Params{Threshold: 28, LearnRate: 0.03, Release: 2.5, Gain: 2.5, Suppression: 0.8}

// primeFrames is how long (camera frames) the background is learned
// unconditionally after a reset, when the floor is known to be empty.
const primeFrames = 30

// ProcWidth is the target width for motion processing.
const ProcWidth = 160

// Prediction is the range of brightness the projector is expected to
// add to each processing pixel right now (the range covers the last few
// projected frames, because camera and projector latency is unknown).
// Values are in camera grey levels. Nil means "no prediction".
type Prediction struct {
	Lo, Hi []float32
	// Ambient is the expected background (camera level with the
	// projector black) used as the starting guess after a reset.
	Ambient []float32
	// FastLearn: no photometric model, so the range is just a guess;
	// let the background absorb projected changes quickly instead.
	FastLearn bool
}

// Detector does background subtraction on a downscaled grey image.
// The background models only ambient light; the projector's
// contribution comes from the Prediction.
type Detector struct {
	W, H   int
	factor int
	small  []uint8
	bg     []float32
	Mask   []uint8 // 0 or 255 per small pixel
	primed int
}

// Downscale box-filters a grey image by an integer factor.
func Downscale(src []uint8, w, h, f int, dst []uint8) {
	sw, sh := w/f, h/f
	if f == 2 { // the common 320x240 -> 160x120 case
		for y := 0; y < sh; y++ {
			r0 := src[y*2*w : y*2*w+sw*2]
			r1 := src[(y*2+1)*w : (y*2+1)*w+sw*2]
			out := dst[y*sw : y*sw+sw]
			for x := range out {
				out[x] = uint8((int(r0[2*x]) + int(r0[2*x+1]) + int(r1[2*x]) + int(r1[2*x+1]) + 2) >> 2)
			}
		}
		return
	}
	inv := 1.0 / float32(f*f)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			var s int
			for yy := 0; yy < f; yy++ {
				row := (y*f+yy)*w + x*f
				for xx := 0; xx < f; xx++ {
					s += int(src[row+xx])
				}
			}
			dst[y*sw+x] = uint8(float32(s) * inv)
		}
	}
}

// Size returns the processing resolution used for a w x h frame.
func Size(w, h int) (sw, sh, f int) {
	f = w / ProcWidth
	if f < 1 {
		f = 1
	}
	return w / f, h / f, f
}

// Process ingests a full-res grey frame and updates Mask.
func (d *Detector) Process(gray []uint8, w, h int, p Params, pred *Prediction) {
	sw, sh, f := Size(w, h)
	if sw != d.W || sh != d.H || f != d.factor {
		d.W, d.H, d.factor = sw, sh, f
		d.small = make([]uint8, sw*sh)
		d.bg = make([]float32, sw*sh)
		d.Mask = make([]uint8, sw*sh)
		d.primed = 0
	}
	if f == 1 {
		copy(d.small, gray)
	} else {
		Downscale(gray, w, h, f, d.small)
	}
	if pred != nil && (len(pred.Lo) != len(d.small) || len(pred.Hi) != len(d.small)) {
		pred = nil
	}
	if d.primed < 0 { // wait out camera/projector latency after a reset
		d.primed++
		for i := range d.Mask {
			d.Mask[i] = 0
		}
		return
	}
	if d.primed < primeFrames { // floor is known to be empty: learn hard
		for i, v := range d.small {
			fv := float32(v)
			if pred == nil || pred.FastLearn {
				d.bg[i] = fv
			} else {
				lo, hi := fv-pred.Hi[i], fv-pred.Lo[i] // feasible ambient range
				if d.primed == 0 {
					if len(pred.Ambient) == len(d.bg) {
						d.bg[i] = clamp(pred.Ambient[i], lo, hi)
					} else {
						d.bg[i] = (lo + hi) / 2
					}
				} else {
					d.bg[i] = clamp(d.bg[i], lo, hi)
				}
			}
			d.Mask[i] = 0
		}
		d.primed++
		return
	}
	th := float32(p.Threshold)
	lr := float32(p.LearnRate)
	lrFg := lr * 0.15 // people standing still fade in slowly
	fast := pred != nil && pred.FastLearn
	for i, v := range d.small {
		fv := float32(v)
		// Each frame constrains the ambient background to
		// [fv - predHi, fv - predLo]; the distance from the current
		// background to that range is the unexplained change.
		target := fv
		if pred != nil {
			target = clamp(d.bg[i], fv-pred.Hi[i], fv-pred.Lo[i])
		}
		diff := target - d.bg[i]
		if diff < 0 {
			diff = -diff
		}
		if diff > th {
			d.Mask[i] = 255
			d.bg[i] += (target - d.bg[i]) * lrFg
			continue
		}
		d.Mask[i] = 0
		if fast {
			// no photometric model: the range is a guess, so absorb
			// projected changes quickly
			k := (pred.Hi[i] - pred.Lo[i]) / 256
			if k > 0.6 {
				k = 0.6
			}
			if k < lr {
				k = lr
			}
			d.bg[i] += (fv - d.bg[i]) * k
		} else {
			d.bg[i] += (target - d.bg[i]) * lr
		}
	}
}

func clamp(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Reset re-learns the background ("empty floor"). The first frames are
// skipped: they may still show whatever was projected before.
func (d *Detector) Reset() { d.primed = -12 }

// Pixel returns the current processed value and ambient background of
// pixel i (for diagnostics).
func (d *Detector) Pixel(i int) (uint8, float32) { return d.small[i], d.bg[i] }
