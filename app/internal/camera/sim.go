package camera

import (
	"errors"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"floorplay/internal/calib"
)

// SimCorners is where the simulated camera "sees" the projector corners
// (TL, TR, BR, BL, normalised camera coords): a deliberately skewed
// view so calibration has something real to solve.
var SimCorners = [4][2]float64{{0.18, 0.22}, {0.84, 0.15}, {0.92, 0.86}, {0.10, 0.80}}

// ProjectorFeed returns a downscaled luma copy of the current projector
// image.
type ProjectorFeed func() (luma []uint8, w, h int)

// Sim fakes a camera looking at the projection: it samples the real
// projected image through a perspective warp (so the projector's own
// light shows up as it would in reality), adds floor texture, sensor
// noise, and "feet" placed from the /sim web page.
type Sim struct {
	W, H int
	feed ProjectorFeed

	mu      sync.Mutex
	feet    [][2]float64 // projector-space, normalised
	latest  *Frame
	seq     uint64
	closed  bool
	floor   []uint8
	lut     []int32 // cam pixel -> projector luma index (or -1)
	lutPW   int
	lutPH   int
	camToPj calib.H
	pjToCam calib.H
	fps     float64
}

func NewSim(feed ProjectorFeed) *Sim {
	s := &Sim{W: 320, H: 240, feed: feed}
	s.camToPj, _ = calib.FromCorners(SimCorners)
	s.pjToCam, _ = s.camToPj.Inverse()
	s.floor = make([]uint8, s.W*s.H)
	for y := 0; y < s.H; y++ {
		for x := 0; x < s.W; x++ {
			// wooden-ish floor boards
			v := 70 + 10*math.Sin(float64(x)*0.05+math.Sin(float64(y)*0.02)*3)
			if (y/24)%2 == 0 {
				v += 6
			}
			s.floor[y*s.W+x] = uint8(v)
		}
	}
	go s.run()
	return s
}

// SetFeet replaces the simulated people positions.
func (s *Sim) SetFeet(f [][2]float64) {
	s.mu.Lock()
	s.feet = f
	s.mu.Unlock()
}

func (s *Sim) buildLUT(pw, ph int) {
	s.lut = make([]int32, s.W*s.H)
	for y := 0; y < s.H; y++ {
		for x := 0; x < s.W; x++ {
			u, v := s.camToPj.Apply((float64(x)+0.5)/float64(s.W), (float64(y)+0.5)/float64(s.H))
			if u < 0 || v < 0 || u >= 1 || v >= 1 {
				s.lut[y*s.W+x] = -1
				continue
			}
			s.lut[y*s.W+x] = int32(int(v*float64(ph))*pw + int(u*float64(pw)))
		}
	}
	s.lutPW, s.lutPH = pw, ph
}

func (s *Sim) run() {
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	t0 := time.Now()
	n := 0
	for range tick.C {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		feet := append([][2]float64(nil), s.feet...)
		s.mu.Unlock()

		luma, pw, ph := s.feed()
		if s.lut == nil || pw != s.lutPW || ph != s.lutPH {
			s.buildLUT(pw, ph)
		}
		img := make([]uint8, s.W*s.H)
		for i, f := range s.floor {
			v := int(f)
			if li := s.lut[i]; li >= 0 && luma != nil {
				v += int(luma[li]) * 3 / 4 // projector light on the floor
			}
			v += rand.IntN(7) - 3 // sensor noise
			if v > 255 {
				v = 255
			} else if v < 0 {
				v = 0
			}
			img[i] = uint8(v)
		}
		// Feet: dark blobs (shoes + shadow), ~40cm across.
		for _, f := range feet {
			cx, cy := s.pjToCam.Apply(f[0], f[1])
			px, py := cx*float64(s.W), cy*float64(s.H)
			r := 0.045 * float64(s.W)
			for y := int(py - r); y <= int(py+r); y++ {
				for x := int(px - r); x <= int(px+r); x++ {
					if x < 0 || y < 0 || x >= s.W || y >= s.H {
						continue
					}
					dx, dy := float64(x)-px, float64(y)-py
					if dx*dx+dy*dy < r*r {
						img[y*s.W+x] = uint8(25 + rand.IntN(10))
					}
				}
			}
		}
		s.mu.Lock()
		s.seq++
		s.latest = &Frame{W: s.W, H: s.H, Gray: img, Seq: s.seq, Time: time.Now()}
		n++
		if el := time.Since(t0); el > 2*time.Second {
			s.fps = float64(n) / el.Seconds()
			n = 0
			t0 = time.Now()
		}
		s.mu.Unlock()
	}
}

func (s *Sim) Latest() *Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latest
}

func (s *Sim) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{Device: "sim", Name: "Simulated camera", OK: true, W: s.W, H: s.H, Format: "SIM", FPS: s.fps, Sim: true}
}

func (s *Sim) Controls() []Control { return nil }

func (s *Sim) SetControl(uint32, int32) error { return errors.New("simulated camera has no controls") }

func (s *Sim) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}
