package engine

import (
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"floorplay/internal/calib"
	"floorplay/internal/camera"
	"floorplay/internal/config"
	"floorplay/internal/vision"
)

// Auto-calibration: flash a white dot at known projector positions, find
// each in the camera image by differencing against a black frame, then
// fit a homography through all of them.

type CalibStatus struct {
	Running bool         `json:"running"`
	Step    int          `json:"step"`
	Total   int          `json:"total"`
	Message string       `json:"message"`
	Error   string       `json:"error,omitempty"`
	Found   [][2]float64 `json:"found,omitempty"` // camera-space dot positions found so far
}

type calState struct {
	mu sync.Mutex
	s  CalibStatus
}

func (c *calState) status() CalibStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.s
	s.Found = append([][2]float64(nil), c.s.Found...)
	return s
}

func (c *calState) set(fn func(s *CalibStatus)) {
	c.mu.Lock()
	fn(&c.s)
	c.mu.Unlock()
}

var calTargets = [][2]float64{
	{0.08, 0.1}, {0.5, 0.1}, {0.92, 0.1},
	{0.08, 0.5}, {0.5, 0.5}, {0.92, 0.5},
	{0.08, 0.9}, {0.5, 0.9}, {0.92, 0.9},
}

// settle is how long after changing the projection we wait before
// trusting camera frames (projector + USB camera latency).
const settle = 450 * time.Millisecond

// StartAutoCalibration runs in the background; poll State().Calib.
func (e *Engine) StartAutoCalibration() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cal.status().Running {
		return errors.New("calibration already running")
	}
	cam := e.cam
	if cam == nil || !cam.Status().OK {
		return errors.New("camera not available")
	}
	e.cal.set(func(s *CalibStatus) {
		*s = CalibStatus{Running: true, Total: len(calTargets) + len(vision.LightLevels), Message: "Measuring dark floor"}
	})
	e.setOverrideLocked(ModeCalib)
	e.dot.On = false
	go func() {
		res, err := e.autoCalibrate(cam)
		if err == nil {
			// the light model is per camera pixel; measure it while the
			// room is set up for calibration anyway
			if lerr := e.measureLight(cam, len(calTargets)); lerr != nil {
				log.Printf("autocal: light model: %v", lerr)
			}
		}
		e.mu.Lock()
		e.setOverrideLocked(ModeNone)
		e.det.Reset()
		e.mu.Unlock()
		if err != nil {
			log.Printf("autocal: %v", err)
			e.cal.set(func(s *CalibStatus) { s.Running = false; s.Error = err.Error(); s.Message = "Failed" })
			return
		}
		if err := e.SetCalibration(res); err != nil {
			e.cal.set(func(s *CalibStatus) { s.Running = false; s.Error = err.Error() })
			return
		}
		e.cal.set(func(s *CalibStatus) {
			s.Running = false
			s.Message = fmt.Sprintf("Done: error %.1f%% of camera width", res.Error*100)
		})
		log.Printf("autocal: ok, rms %.4f, corners %v", res.Error, res.Corners)
	}()
	return nil
}

// grabAverage waits until frames captured after `after` arrive and
// averages n of them.
func grabAverage(cam camera.Source, after time.Time, n int) (*camera.Frame, error) {
	deadline := time.Now().Add(5 * time.Second)
	var acc []int
	var w, h int
	got := 0
	var lastSeq uint64
	for got < n {
		if time.Now().After(deadline) {
			return nil, errors.New("camera stopped delivering frames")
		}
		f := cam.Latest()
		if f == nil || f.Seq == lastSeq || f.Time.Before(after) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		lastSeq = f.Seq
		if acc == nil {
			w, h = f.W, f.H
			acc = make([]int, w*h)
		}
		if f.W != w || f.H != h {
			return nil, errors.New("camera resolution changed")
		}
		for i, v := range f.Gray {
			acc[i] += int(v)
		}
		got++
	}
	out := &camera.Frame{W: w, H: h, Gray: make([]uint8, w*h)}
	for i, v := range acc {
		out.Gray[i] = uint8(v / n)
	}
	return out, nil
}

func (e *Engine) showDot(on bool, x, y float64) time.Time {
	e.mu.Lock()
	e.dot.On, e.dot.X, e.dot.Y, e.dot.Level = on, x, y, 0
	e.mu.Unlock()
	return time.Now().Add(settle)
}

func (e *Engine) showLevel(level int) time.Time {
	e.mu.Lock()
	e.dot.On, e.dot.Level = false, uint8(level)
	e.mu.Unlock()
	return time.Now().Add(settle)
}

// measureLight projects flat grey levels and fits the photometric model.
func (e *Engine) measureLight(cam camera.Source, stepBase int) error {
	var frames [][]uint8
	var w, h int
	for k, lv := range vision.LightLevels {
		e.cal.set(func(s *CalibStatus) {
			s.Step = stepBase + k + 1
			s.Message = fmt.Sprintf("Measuring projector light (%d/%d)", k+1, len(vision.LightLevels))
		})
		f, err := grabAverage(cam, e.showLevel(lv), 3)
		if err != nil {
			return err
		}
		frames = append(frames, f.Gray)
		w, h = f.W, f.H
	}
	e.showLevel(0)
	lt, err := vision.ComputeLight(frames, w, h)
	if err != nil {
		return err
	}
	if err := lt.Save(e.lightPath); err != nil {
		log.Printf("light: save: %v", err)
	}
	e.mu.Lock()
	e.light = lt
	e.mu.Unlock()
	log.Printf("light model: curve 64=%.2f 128=%.2f 192=%.2f", lt.Curve[64], lt.Curve[128], lt.Curve[192])
	return nil
}

// StartLearnFloor measures projector light and re-learns the empty
// floor. Nobody should be standing in the play area.
func (e *Engine) StartLearnFloor() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cal.status().Running {
		return errors.New("calibration already running")
	}
	cam := e.cam
	if cam == nil || !cam.Status().OK {
		return errors.New("camera not available")
	}
	e.cal.set(func(s *CalibStatus) {
		*s = CalibStatus{Running: true, Total: len(vision.LightLevels), Message: "Measuring projector light"}
	})
	e.setOverrideLocked(ModeCalib)
	go func() {
		err := e.measureLight(cam, 0)
		e.mu.Lock()
		e.setOverrideLocked(ModeNone)
		e.det.Reset()
		e.field.Clear()
		e.mu.Unlock()
		if err != nil {
			log.Printf("learn floor: %v", err)
			e.cal.set(func(s *CalibStatus) { s.Running = false; s.Error = err.Error(); s.Message = "Failed" })
			return
		}
		e.cal.set(func(s *CalibStatus) { s.Running = false; s.Message = "Empty floor and projector light learned" })
	}()
	return nil
}

func (e *Engine) autoCalibrate(cam camera.Source) (config.Calibration, error) {
	var res config.Calibration
	ref, err := grabAverage(cam, e.showDot(false, 0, 0), 4)
	if err != nil {
		return res, err
	}
	var src, dst [][2]float64
	for i, t := range calTargets {
		e.cal.set(func(s *CalibStatus) {
			s.Step = i + 1
			s.Message = fmt.Sprintf("Finding dot %d of %d", i+1, len(calTargets))
		})
		img, err := grabAverage(cam, e.showDot(true, t[0], t[1]), 2)
		if err != nil {
			return res, err
		}
		x, y, ok := findDot(ref, img)
		if !ok {
			log.Printf("autocal: dot %d at %v not found", i+1, t)
			continue
		}
		src = append(src, t)
		dst = append(dst, [2]float64{x, y})
		e.cal.set(func(s *CalibStatus) { s.Found = append(s.Found, [2]float64{x, y}) })
	}
	e.showDot(false, 0, 0)
	if len(src) < 4 {
		return res, fmt.Errorf("only found %d of %d dots: is the camera pointed at the projection, and is the room dark enough?", len(src), len(calTargets))
	}
	projToCam, err := calib.Solve(src, dst)
	if err != nil {
		return res, err
	}
	var se float64
	for i := range src {
		x, y := projToCam.Apply(src[i][0], src[i][1])
		se += (x-dst[i][0])*(x-dst[i][0]) + (y-dst[i][1])*(y-dst[i][1])
	}
	res.Error = math.Sqrt(se / float64(len(src)))
	for i, p := range calib.ProjCorners {
		x, y := projToCam.Apply(p[0], p[1])
		res.Corners[i] = [2]float64{x, y}
	}
	res.Valid = true
	res.Method = fmt.Sprintf("auto (%d/%d dots)", len(src), len(calTargets))
	res.When = time.Now().Format(time.RFC3339)
	return res, nil
}

// findDot locates the brightest new blob, returning normalised coords.
func findDot(ref, img *camera.Frame) (float64, float64, bool) {
	w, h := img.W, img.H
	maxd := 0
	for i := range img.Gray {
		if d := int(img.Gray[i]) - int(ref.Gray[i]); d > maxd {
			maxd = d
		}
	}
	if maxd < 25 {
		return 0, 0, false
	}
	th := maxd / 2
	var sx, sy, sw float64
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d := int(img.Gray[y*w+x]) - int(ref.Gray[y*w+x])
			if d > th {
				wt := float64(d - th)
				sx += (float64(x) + 0.5) * wt
				sy += (float64(y) + 0.5) * wt
				sw += wt
				n++
			}
		}
	}
	if n < 3 || sw == 0 {
		return 0, 0, false
	}
	cx, cy := sx/sw, sy/sw
	// reject if the "blob" is scattered (e.g. lights changed)
	var spread float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if int(img.Gray[y*w+x])-int(ref.Gray[y*w+x]) > th {
				spread += math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			}
		}
	}
	if spread/float64(n) > float64(w)*0.08 {
		return 0, 0, false
	}
	return cx / float64(w), cy / float64(h), true
}
