// Package web serves the control surface and its JSON API.
package web

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"os/exec"
	"strconv"
	"time"

	"floorplay/internal/camera"
	"floorplay/internal/config"
	"floorplay/internal/engine"
	"floorplay/internal/games"
	"floorplay/internal/logbuf"
	"floorplay/internal/update"
	"floorplay/internal/vision"
)

//go:embed static
var staticFS embed.FS

// CameraFactory opens a camera source from config.
type CameraFactory func(c config.Camera) camera.Source

type Server struct {
	Appliance bool
	Eng       *engine.Engine
	Cfg       *config.Store
	Upd       *update.Manager
	Logs      *logbuf.Buffer
	Version   string
	Started   time.Time
	NewCamera CameraFactory
	Sim       *camera.Sim // non-nil in simulator mode
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	files := http.FileServer(http.FS(static))
	mux.Handle("GET /", files)
	mux.HandleFunc("GET /sim", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/sim.html"
		files.ServeHTTP(w, r)
	})

	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/games", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, games.All) })
	mux.HandleFunc("POST /api/game", s.setGame)
	mux.HandleFunc("POST /api/blackout", s.blackout)
	mux.HandleFunc("POST /api/override", s.override)
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("POST /api/motion", s.setMotion)
	mux.HandleFunc("POST /api/mask", s.setMask)
	mux.HandleFunc("POST /api/background", func(w http.ResponseWriter, r *http.Request) { s.Eng.ResetBackground(); ok(w) })
	mux.HandleFunc("POST /api/calibration/floor", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Eng.StartLearnFloor(); err != nil {
			httpErr(w, err, 409)
			return
		}
		ok(w)
	})
	mux.HandleFunc("GET /api/field", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"w": vision.GW, "h": vision.GH, "v": s.Eng.FieldSnapshot()})
	})

	mux.HandleFunc("POST /api/calibration", s.setCalibration)
	mux.HandleFunc("POST /api/calibration/auto", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Eng.StartAutoCalibration(); err != nil {
			httpErr(w, err, 409)
			return
		}
		ok(w)
	})

	mux.HandleFunc("GET /api/camera/devices", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, camera.ListDevices()) })
	mux.HandleFunc("POST /api/camera/device", s.setCameraDevice)
	mux.HandleFunc("GET /api/camera/controls", func(w http.ResponseWriter, r *http.Request) {
		c := s.Eng.Camera().Controls()
		if c == nil {
			c = []camera.Control{}
		}
		writeJSON(w, c)
	})
	mux.HandleFunc("POST /api/camera/control", s.setControl)
	mux.HandleFunc("POST /api/camera/lock", s.lockCamera)
	mux.HandleFunc("POST /api/camera/defaults", s.cameraDefaults)

	mux.HandleFunc("GET /api/system", s.system)
	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Logs.Lines()) })
	if s.Appliance {
		mux.HandleFunc("POST /api/system/update", s.upload)
		mux.HandleFunc("POST /api/system/rollback", s.rollback)
		mux.HandleFunc("POST /api/system/restart", func(w http.ResponseWriter, r *http.Request) {
			ok(w)
			go func() { time.Sleep(300 * time.Millisecond); s.Upd.Restart() }()
		})
		mux.HandleFunc("POST /api/system/reboot", func(w http.ResponseWriter, r *http.Request) { s.power(w, "reboot") })
		mux.HandleFunc("POST /api/system/shutdown", func(w http.ResponseWriter, r *http.Request) { s.power(w, "poweroff") })
		mux.HandleFunc("POST /api/system/password", s.setPassword)
	}

	mux.HandleFunc("POST /api/sim/feet", s.simFeet)

	mux.HandleFunc("GET /stream/projector.mjpg", func(w http.ResponseWriter, r *http.Request) {
		s.Eng.Watchers.Add(1)
		defer s.Eng.Watchers.Add(-1)
		mjpeg(w, r, 12, func(last uint64) ([]byte, uint64) { return s.Eng.ProjectorJPEG(last) })
	})
	mux.HandleFunc("GET /stream/camera.mjpg", func(w http.ResponseWriter, r *http.Request) {
		overlay := r.URL.Query().Get("overlay") == "1"
		mjpeg(w, r, 10, func(last uint64) ([]byte, uint64) { return s.Eng.CameraJPEG(last, overlay) })
	})
	mux.HandleFunc("GET /snapshot/camera.jpg", func(w http.ResponseWriter, r *http.Request) {
		b, _ := s.Eng.CameraJPEG(0, r.URL.Query().Get("overlay") == "1")
		if b == nil {
			http.Error(w, "no camera frame", 503)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
	})
	return http.NewCrossOriginProtection().Handler(s.auth(mux))
}

// Appliance mode must never fall back to anonymous access.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		pw := s.Cfg.Get().Password
		if s.Appliance && pw == "" {
			http.Error(w, "missing appliance password", http.StatusServiceUnavailable)
			return
		}
		if pw != "" {
			_, got, okb := r.BasicAuth()
			if !okb || subtle.ConstantTimeCompare([]byte(got), []byte(pw)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Floor Play"`)
				http.Error(w, "password required", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// mjpeg streams JPEG frames as multipart/x-mixed-replace.
func mjpeg(w http.ResponseWriter, r *http.Request, maxFPS int, next func(uint64) ([]byte, uint64)) {
	mw := multipart.NewWriter(w)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+mw.Boundary())
	w.Header().Set("Cache-Control", "no-store")
	flusher, _ := w.(http.Flusher)
	var seq uint64
	tick := time.NewTicker(time.Second / time.Duration(maxFPS))
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		b, ns := next(seq)
		if b == nil {
			continue
		}
		seq = ns
		pw, err := mw.CreatePart(map[string][]string{
			"Content-Type":   {"image/jpeg"},
			"Content-Length": {strconv.Itoa(len(b))},
		})
		if err != nil {
			return
		}
		if _, err := pw.Write(b); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter) { writeJSON(w, map[string]bool{"ok": true}) }

func httpErr(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"version":     s.Version,
		"appliance":   s.Appliance,
		"started":     s.Started.Format(time.RFC3339Nano),
		"uptime":      time.Since(s.Started).Seconds(),
		"sim":         s.Sim != nil,
		"engine":      s.Eng.State(),
		"hasPrevious": s.Upd.HasPrevious(),
		"auth":        s.Cfg.Get().Password != "",
	})
}

func (s *Server) setGame(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	if !s.Eng.SetGame(req.ID) {
		httpErr(w, fmt.Errorf("unknown game %q", req.ID), 404)
		return
	}
	ok(w)
}

func (s *Server) blackout(w http.ResponseWriter, r *http.Request) {
	var req struct{ On bool }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	s.Eng.SetBlackout(req.On)
	ok(w)
}

func (s *Server) override(w http.ResponseWriter, r *http.Request) {
	var req struct{ Mode string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	s.Eng.SetOverride(req.Mode)
	ok(w)
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	c := s.Cfg.Get()
	writeJSON(w, map[string]any{
		"motion":   c.Motion,
		"defaults": vision.DefaultParams,
		"mask":     c.Mask,
		"maskW":    vision.MW,
		"maskH":    vision.MH,
		"camera":   c.Camera,
		"display":  c.Display,
	})
}

func (s *Server) setMotion(w http.ResponseWriter, r *http.Request) {
	p := s.Cfg.Get().Motion
	if err := readJSON(r, &p); err != nil {
		httpErr(w, err, 400)
		return
	}
	s.Eng.SetMotionParams(p)
	ok(w)
}

func (s *Server) setMask(w http.ResponseWriter, r *http.Request) {
	var req struct{ Cells []int }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	s.Eng.SetMask(req.Cells)
	ok(w)
}

func (s *Server) setCalibration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Corners [4][2]float64
		Reset   bool
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	c := config.Default().Calibration
	if !req.Reset {
		c = config.Calibration{Corners: req.Corners, Valid: true, Method: "manual", When: time.Now().Format(time.RFC3339)}
	}
	if err := s.Eng.SetCalibration(c); err != nil {
		httpErr(w, err, 400)
		return
	}
	ok(w)
}

func (s *Server) setCameraDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Device        string
		Width, Height int
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	if s.Sim != nil {
		httpErr(w, fmt.Errorf("running in simulator mode"), 409)
		return
	}
	var cc config.Camera
	_ = s.Cfg.Update(func(c *config.Config) {
		if req.Device != "" {
			if req.Device != c.Camera.Device {
				c.Camera.Controls = map[string]int32{} // controls are per device
			}
			c.Camera.Device = req.Device
		}
		if req.Width > 0 && req.Height > 0 {
			c.Camera.Width, c.Camera.Height = req.Width, req.Height
		}
		cc = c.Camera
	})
	s.Eng.SwapCamera(s.NewCamera(cc))
	ok(w)
}

func (s *Server) setControl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    uint32
		Value int32
	}
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	if err := s.Eng.Camera().SetControl(req.ID, req.Value); err != nil {
		httpErr(w, err, 400)
		return
	}
	_ = s.Cfg.Update(func(c *config.Config) { c.Camera.Controls[strconv.FormatUint(uint64(req.ID), 10)] = req.Value })
	ok(w)
}

// lockCamera turns off every "auto" so the image stays stable while the
// projection changes, then saves all current values.
func (s *Server) lockCamera(w http.ResponseWriter, r *http.Request) {
	cam := s.Eng.Camera()
	ctrls := cam.Controls()
	if len(ctrls) == 0 {
		httpErr(w, camera.ErrNoControls, 409)
		return
	}
	done := []string{}
	for _, c := range ctrls {
		var err error
		switch c.ID {
		case camera.CIDExposureAuto:
			err = cam.SetControl(c.ID, camera.ExposureManual)
		case camera.CIDWhiteBalanceAuto, camera.CIDFocusAuto, camera.CIDExposureAutoPrio, camera.CIDAutogain:
			err = cam.SetControl(c.ID, 0)
		default:
			continue
		}
		if err == nil {
			done = append(done, c.Name)
		}
	}
	saved := map[string]int32{}
	for _, c := range cam.Controls() {
		saved[strconv.FormatUint(uint64(c.ID), 10)] = c.Value
	}
	_ = s.Cfg.Update(func(c *config.Config) { c.Camera.Controls = saved })
	log.Printf("camera: locked %v", done)
	writeJSON(w, map[string]any{"ok": true, "locked": done})
}

func (s *Server) cameraDefaults(w http.ResponseWriter, r *http.Request) {
	cam := s.Eng.Camera()
	ctrls := cam.Controls()
	// autos first so dependent controls accept values
	for pass := 0; pass < 2; pass++ {
		for _, c := range ctrls {
			_ = cam.SetControl(c.ID, c.Default)
		}
	}
	_ = s.Cfg.Update(func(c *config.Config) { c.Camera.Controls = map[string]int32{} })
	ok(w)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	var src io.Reader = r.Body
	if ct := r.Header.Get("Content-Type"); len(ct) >= 19 && ct[:19] == "multipart/form-data" {
		f, _, err := r.FormFile("binary")
		if err != nil {
			httpErr(w, err, 400)
			return
		}
		defer f.Close()
		src = f
	}
	ver, err := s.Upd.Install(src)
	if err != nil {
		httpErr(w, err, 400)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "version": ver})
	go func() { time.Sleep(500 * time.Millisecond); s.Upd.Restart() }()
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	if err := s.Upd.Rollback(); err != nil {
		httpErr(w, err, 400)
		return
	}
	ok(w)
	go func() { time.Sleep(500 * time.Millisecond); s.Upd.Restart() }()
}

func (s *Server) power(w http.ResponseWriter, action string) {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		httpErr(w, fmt.Errorf("systemctl not available"), 500)
		return
	}
	ok(w)
	go func() {
		time.Sleep(500 * time.Millisecond)
		if out, err := exec.Command(path, action).CombinedOutput(); err != nil {
			log.Printf("%s failed: %v %s", action, err, out)
		}
	}()
}

func (s *Server) setPassword(w http.ResponseWriter, r *http.Request) {
	var req struct{ Password string }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	if len(req.Password) < 12 {
		httpErr(w, fmt.Errorf("use at least 12 characters"), 400)
		return
	}
	if err := s.Cfg.Update(func(c *config.Config) { c.Password = req.Password }); err != nil {
		httpErr(w, err, 500)
		return
	}
	ok(w)
}

func (s *Server) simFeet(w http.ResponseWriter, r *http.Request) {
	if s.Sim == nil {
		httpErr(w, fmt.Errorf("not in simulator mode"), 409)
		return
	}
	var req struct{ Feet [][2]float64 }
	if err := readJSON(r, &req); err != nil {
		httpErr(w, err, 400)
		return
	}
	s.Sim.SetFeet(req.Feet)
	ok(w)
}
