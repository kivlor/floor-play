// Package engine runs the frame loop: camera -> motion -> game -> output.
package engine

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"floorplay/internal/calib"
	"floorplay/internal/camera"
	"floorplay/internal/config"
	"floorplay/internal/display"
	"floorplay/internal/games"
	"floorplay/internal/gfx"
	"floorplay/internal/vision"
)

// Override modes take over the output (calibration etc).
const (
	ModeNone    = ""
	ModePattern = "pattern"
	ModeMotion  = "motion"
	ModeBlack   = "black"
	ModeCalib   = "autocal"
)

type Stats struct {
	FPS       float64 `json:"fps"`
	FrameMs   float64 `json:"frameMs"`   // update+draw
	PresentMs float64 `json:"presentMs"` // copy to screen
	MotionMs  float64 `json:"motionMs"`
	Level     float32 `json:"level"`
	Coverage  float64 `json:"coverage"`
}

type Engine struct {
	cfg  *config.Store
	disp display.Display
	W, H int

	mu         sync.Mutex
	cam        camera.Source
	canvas     *gfx.Canvas
	det        vision.Detector
	field      *vision.Field
	params     vision.Params
	game       games.Game
	gameID     string
	gameT      float64
	override   string
	ovScene    games.Game
	dot        *games.Dot
	blackout   bool
	lastSeq    uint64
	lastMotion time.Time
	stats      Stats

	// projected-image change tracking (feedback suppression)
	camToProj  calib.H
	lumRing    [lumHist][]uint8
	lumIdx     int
	lumTmpMin  []uint8
	lumTmpMax  []uint8
	lumScratch []uint8
	lumMin     []uint8
	lumMax     []uint8
	supLUT     []int32
	supW, supH int
	pred       vision.Prediction
	light      *vision.Light
	lightPath  string

	// small projector luma copy for the simulator camera
	lumaMu  sync.Mutex
	luma    []uint8
	lumaW   int
	lumaH   int
	wantLum atomic.Bool

	// preview
	snapMu   sync.Mutex
	snap     *gfx.Canvas
	snapSeq  uint64
	Watchers atomic.Int32
	lastSnap time.Time

	cal calState
}

func New(cfg *config.Store, dataDir string, disp display.Display, cam camera.Source) *Engine {
	w, h := disp.Size()
	c := cfg.Get()
	e := &Engine{
		cfg: cfg, disp: disp, W: w, H: h, cam: cam,
		canvas:     gfx.New(w, h),
		field:      vision.NewField(),
		params:     c.Motion,
		blackout:   c.Blackout,
		lumTmpMin:  make([]uint8, lumW*lumH),
		lumTmpMax:  make([]uint8, lumW*lumH),
		lumScratch: make([]uint8, lumW*lumH),
		lumMin:     make([]uint8, lumW*lumH),
		lumMax:     make([]uint8, lumW*lumH),
		snap:       gfx.New(w, h),
		dot:        &games.Dot{R: float64(h) * 0.05},
	}
	for i := range e.lumRing {
		e.lumRing[i] = make([]uint8, lumW*lumH)
	}
	e.lightPath = filepath.Join(dataDir, "light.bin")
	if lt, err := vision.LoadLight(e.lightPath); err == nil {
		e.light = lt
		log.Printf("light model loaded (%dx%d)", lt.W, lt.H)
	}
	e.applyMask(c.Mask)
	e.applyCalibration(c.Calibration)
	if !e.setGameLocked(c.Game) {
		e.setGameLocked(games.All[0].ID)
	}
	return e
}

// EnableProjectorLuma turns on the downscaled luma copy (sim camera).
func (e *Engine) EnableProjectorLuma() { e.wantLum.Store(true) }

// ProjectorLuma implements camera.ProjectorFeed.
func (e *Engine) ProjectorLuma() ([]uint8, int, int) {
	e.lumaMu.Lock()
	defer e.lumaMu.Unlock()
	return e.luma, e.lumaW, e.lumaH
}

func (e *Engine) applyCalibration(c config.Calibration) {
	h, err := calib.FromCorners(c.Corners)
	if err != nil {
		log.Printf("calibration invalid (%v), using identity", err)
		h = calib.Identity
	}
	e.camToProj = h
	e.supLUT = nil
	e.field.SetCalibration(h)
}

func (e *Engine) applyMask(cells []int) {
	for i := range e.field.Ignore {
		e.field.Ignore[i] = false
	}
	for _, c := range cells {
		if c >= 0 && c < len(e.field.Ignore) {
			e.field.Ignore[c] = true
		}
	}
}

func (e *Engine) setGameLocked(id string) bool {
	info, ok := games.Find(id)
	if !ok {
		return false
	}
	e.game = info.New(e.W, e.H)
	e.gameID = id
	e.gameT = 0
	e.canvas.Clear(0)
	return true
}

// Run drives the frame loop until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	fps := e.cfg.Get().Display.FPS
	if fps <= 0 {
		fps = 30
	}
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()
	last := time.Now()
	var frames int
	var accFrame, accPresent, accMotion time.Duration
	statT := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		dt := now.Sub(last).Seconds()
		last = now
		if dt > 0.1 {
			dt = 0.1
		}

		e.mu.Lock()
		t0 := time.Now()
		e.processCamera(dt)
		t1 := time.Now()
		in := &games.Input{W: float64(e.W), H: float64(e.H), V: e.field.V, Onset: e.field.Onset, Level: e.field.Level(), Time: e.gameT}
		scene := e.game
		if e.ovScene != nil {
			scene = e.ovScene
		} else if e.blackout {
			scene = games.Black{}
		} else {
			e.gameT += dt
		}
		scene.Update(dt, in)
		scene.Draw(e.canvas)
		e.trackProjection()
		t2 := time.Now()
		e.mu.Unlock()

		if err := e.disp.Present(e.canvas); err != nil {
			log.Printf("display: %v", err)
		}
		t3 := time.Now()
		e.maybeSnapshot(now)

		frames++
		accMotion += t1.Sub(t0)
		accFrame += t2.Sub(t1)
		accPresent += t3.Sub(t2)
		if el := now.Sub(statT); el >= time.Second {
			e.mu.Lock()
			e.stats.FPS = float64(frames) / el.Seconds()
			e.stats.FrameMs = ms(accFrame) / float64(frames)
			e.stats.PresentMs = ms(accPresent) / float64(frames)
			e.stats.MotionMs = ms(accMotion) / float64(frames)
			e.stats.Level = e.field.Level()
			e.stats.Coverage = e.field.Coverage()
			e.mu.Unlock()
			frames, accFrame, accPresent, accMotion = 0, 0, 0, 0
			statT = now
		}
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func (e *Engine) processCamera(dt float64) {
	if e.cam == nil {
		return
	}
	f := e.cam.Latest()
	if f == nil || time.Since(f.Time) > time.Second {
		e.field.Clear()
		return
	}
	if f.Seq == e.lastSeq || time.Since(e.lastMotion) < motionInterval {
		// no new frame: still let activity decay
		e.field.Update(&e.det, e.params, dt)
		return
	}
	e.lastSeq = f.Seq
	e.lastMotion = time.Now()
	var pred *vision.Prediction
	if e.params.Suppression > 0 && e.override != ModeCalib {
		e.updateLumRange()
		pred = e.predict(f.W, f.H)
	}
	e.det.Process(f.Gray, f.W, f.H, e.params, pred)
	if e.override == ModeCalib {
		e.field.Clear()
		return
	}
	e.field.Update(&e.det, e.params, dt)
}

// motionInterval caps camera processing (feet don't need more than
// ~20Hz, and it halves the vision cost on a Pi Zero).
const motionInterval = 45 * time.Millisecond

// Projector luma is tracked at this resolution, over this many frames.
const (
	lumW, lumH = 160, 90
	lumHist    = 10 // ~330ms at 30fps: covers projector lag + camera latency
)

// predict works out, for each detector pixel, the range of brightness
// the projector may currently be adding there.
func (e *Engine) predict(w, h int) *vision.Prediction {
	sw, sh, _ := vision.Size(w, h)
	if sw != e.supW || sh != e.supH || e.supLUT == nil {
		e.supLUT = make([]int32, sw*sh)
		e.pred.Lo = make([]float32, sw*sh)
		e.pred.Hi = make([]float32, sw*sh)
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				u, v := e.camToProj.Apply((float64(x)+0.5)/float64(sw), (float64(y)+0.5)/float64(sh))
				i := y*sw + x
				if u < 0 || v < 0 || u >= 1 || v >= 1 {
					e.supLUT[i] = -1
				} else {
					e.supLUT[i] = int32(int(v*lumH)*lumW + int(u*lumW))
				}
			}
		}
		e.supW, e.supH = sw, sh
	}
	lt := e.light
	if lt != nil && (lt.W != sw || lt.H != sh) {
		lt = nil // measured at another camera resolution
	}
	e.pred.FastLearn = lt == nil
	e.pred.Ambient = nil
	if lt != nil {
		e.pred.Ambient = lt.A
	}
	sup := float32(e.params.Suppression)
	for i, li := range e.supLUT {
		if li < 0 {
			e.pred.Lo[i], e.pred.Hi[i] = 0, 0
			continue
		}
		mn, mx := e.lumMin[li], e.lumMax[li]
		if lt != nil {
			// photometric model: predicted range of projector light here
			b := lt.B[i]
			e.pred.Lo[i], e.pred.Hi[i] = b*lt.Curve[mn], b*lt.Curve[mx]
		} else {
			// no model: just tolerate change where the picture changed
			d := float32(mx-mn) * sup * 1.2
			e.pred.Lo[i], e.pred.Hi[i] = -d, d
		}
	}
	return &e.pred
}

// trackProjection keeps a small luma history of what we projected and
// per-pixel min/max over that history (dilated 3x3 for camera/projector
// misregistration).
func (e *Engine) trackProjection() {
	c := e.canvas
	e.lumIdx = (e.lumIdx + 1) % lumHist
	cur := e.lumRing[e.lumIdx]
	// 2x2 samples per luma pixel so thin lines (ripples) still register
	for y := 0; y < lumH; y++ {
		y0 := (y*4 + 1) * c.H / (lumH * 4)
		y1 := (y*4 + 3) * c.H / (lumH * 4)
		r0, r1 := c.Pix[y0*c.W:], c.Pix[y1*c.W:]
		for x := 0; x < lumW; x++ {
			x0 := (x*4 + 1) * c.W / (lumW * 4)
			x1 := (x*4 + 3) * c.W / (lumW * 4)
			s := int(gfx.Luma(r0[x0])) + int(gfx.Luma(r0[x1])) + int(gfx.Luma(r1[x0])) + int(gfx.Luma(r1[x1]))
			cur[y*lumW+x] = uint8(s >> 2)
		}
	}
	if e.wantLum.Load() {
		buf := append([]uint8(nil), cur...)
		e.lumaMu.Lock()
		e.luma, e.lumaW, e.lumaH = buf, lumW, lumH
		e.lumaMu.Unlock()
	}
}

// updateLumRange computes per-pixel min/max of the projected luma over
// the history window, dilated 3x3. Only needed when a camera frame is
// processed, so it runs at the motion rate, not the render rate.
func (e *Engine) updateLumRange() {
	mn, mx := e.lumTmpMin, e.lumTmpMax
	copy(mn, e.lumRing[0])
	copy(mx, e.lumRing[0])
	for _, fr := range e.lumRing[1:] {
		fr = fr[:len(mn)]
		for i, v := range fr {
			if v < mn[i] {
				mn[i] = v
			}
			if v > mx[i] {
				mx[i] = v
			}
		}
	}
	dilate(mn, e.lumMin, e.lumScratch, false)
	dilate(mx, e.lumMax, e.lumScratch, true)
}

// dilate applies a separable 3x3 max (or min) filter.
func dilate(src, dst, tmp []uint8, max bool) {
	better := func(a, b uint8) bool { return (max && a > b) || (!max && a < b) }
	for y := 0; y < lumH; y++ {
		r := y * lumW
		for x := 0; x < lumW; x++ {
			m := src[r+x]
			if x > 0 && better(src[r+x-1], m) {
				m = src[r+x-1]
			}
			if x < lumW-1 && better(src[r+x+1], m) {
				m = src[r+x+1]
			}
			tmp[r+x] = m
		}
	}
	for y := 0; y < lumH; y++ {
		for x := 0; x < lumW; x++ {
			i := y*lumW + x
			m := tmp[i]
			if y > 0 && better(tmp[i-lumW], m) {
				m = tmp[i-lumW]
			}
			if y < lumH-1 && better(tmp[i+lumW], m) {
				m = tmp[i+lumW]
			}
			dst[i] = m
		}
	}
}

func (e *Engine) maybeSnapshot(now time.Time) {
	if e.Watchers.Load() <= 0 || now.Sub(e.lastSnap) < previewInterval {
		return
	}
	e.lastSnap = now
	e.snapMu.Lock()
	copy(e.snap.Pix, e.canvas.Pix)
	e.snapSeq++
	e.snapMu.Unlock()
}

// --- control API (called from the web server) ---

type State struct {
	Game     string             `json:"game"`
	Blackout bool               `json:"blackout"`
	Override string             `json:"override"`
	Stats    Stats              `json:"stats"`
	Camera   camera.Status      `json:"camera"`
	Render   [2]int             `json:"render"`
	Display  string             `json:"display"`
	Calib    CalibStatus        `json:"calibrating"`
	Calibr   config.Calibration `json:"calibration"`
	Light    bool               `json:"lightModel"`
}

func (e *Engine) State() State {
	e.mu.Lock()
	s := State{Game: e.gameID, Blackout: e.blackout, Override: e.override, Stats: e.stats,
		Render: [2]int{e.W, e.H}, Display: e.disp.Info(), Light: e.light != nil && e.light.W == e.det.W && e.light.H == e.det.H}
	cam := e.cam
	e.mu.Unlock()
	if cam != nil {
		s.Camera = cam.Status()
	}
	s.Calib = e.cal.status()
	s.Calibr = e.cfg.Get().Calibration
	return s
}

func (e *Engine) SetGame(id string) bool {
	e.mu.Lock()
	ok := e.setGameLocked(id)
	e.mu.Unlock()
	if ok {
		_ = e.cfg.Update(func(c *config.Config) { c.Game = id })
	}
	return ok
}

func (e *Engine) SetBlackout(on bool) {
	e.mu.Lock()
	e.blackout = on
	e.mu.Unlock()
	_ = e.cfg.Update(func(c *config.Config) { c.Blackout = on })
}

// SetOverride switches calibration/test scenes on and off.
func (e *Engine) SetOverride(mode string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.override == ModeCalib && mode != ModeCalib {
		return // let auto-calibration finish
	}
	e.setOverrideLocked(mode)
}

func (e *Engine) setOverrideLocked(mode string) {
	e.override = mode
	switch mode {
	case ModePattern:
		e.ovScene = games.NewTestPattern(e.W, e.H)
	case ModeMotion:
		e.ovScene = games.NewMotionView(e.W, e.H)
	case ModeBlack:
		e.ovScene = games.Black{}
	case ModeCalib:
		e.ovScene = e.dot
	default:
		e.override = ModeNone
		e.ovScene = nil
	}
}

func (e *Engine) SetMotionParams(p vision.Params) {
	e.mu.Lock()
	e.params = p
	e.mu.Unlock()
	_ = e.cfg.Update(func(c *config.Config) { c.Motion = p })
}

func (e *Engine) SetMask(cells []int) {
	e.mu.Lock()
	e.applyMask(cells)
	e.mu.Unlock()
	_ = e.cfg.Update(func(c *config.Config) { c.Mask = cells })
}

func (e *Engine) SetCalibration(c config.Calibration) error {
	if _, err := calib.FromCorners(c.Corners); err != nil {
		return err
	}
	e.mu.Lock()
	e.applyCalibration(c)
	e.field.Clear()
	e.mu.Unlock()
	return e.cfg.Update(func(cfg *config.Config) { cfg.Calibration = c })
}

// ResetBackground re-learns the empty floor.
func (e *Engine) ResetBackground() {
	e.mu.Lock()
	e.det.Reset()
	e.field.Clear()
	e.mu.Unlock()
}

// Camera returns the current camera source.
func (e *Engine) Camera() camera.Source {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cam
}

// SwapCamera replaces the camera source (device changed in the UI).
func (e *Engine) SwapCamera(src camera.Source) {
	e.mu.Lock()
	old := e.cam
	e.cam = src
	e.lastSeq = 0
	e.det.Reset()
	e.field.Clear()
	e.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// MotionMask returns a copy of the detector mask (camera space, small).
func (e *Engine) MotionMask() ([]uint8, int, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]uint8(nil), e.det.Mask...), e.det.W, e.det.H
}

// FieldSnapshot returns a copy of the motion field (projector space).
func (e *Engine) FieldSnapshot() []float32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]float32(nil), e.field.V...)
}
