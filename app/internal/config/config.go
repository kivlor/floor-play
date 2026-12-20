// Package config persists settings as JSON in the data directory.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"floorplay/internal/calib"
	"floorplay/internal/vision"
)

type Display struct {
	Device string `json:"device"` // "/dev/fb0" or "none"
	Scale  int    `json:"scale"`  // 0 = auto
	FPS    int    `json:"fps"`
	Width  int    `json:"width"` // render size when Device is "none"
	Height int    `json:"height"`
}

type Camera struct {
	Device   string           `json:"device"` // "auto", "sim" or a /dev path
	Width    int              `json:"width"`
	Height   int              `json:"height"`
	FPS      int              `json:"fps"`
	Controls map[string]int32 `json:"controls"` // control id (decimal) -> value
}

type Calibration struct {
	Corners [4][2]float64 `json:"corners"` // camera-space TL, TR, BR, BL of the projection
	Valid   bool          `json:"valid"`
	Method  string        `json:"method,omitempty"`
	Error   float64       `json:"error,omitempty"` // auto-cal RMS error (camera fraction)
	When    string        `json:"when,omitempty"`
}

type Config struct {
	Game        string        `json:"game"`
	Blackout    bool          `json:"blackout"`
	Display     Display       `json:"display"`
	Camera      Camera        `json:"camera"`
	Motion      vision.Params `json:"motion"`
	Mask        []int         `json:"mask"` // ignored mask cells (index into vision.MW*MH)
	Calibration Calibration   `json:"calibration"`
	Password    string        `json:"password,omitempty"` // basic auth for the control surface
}

func Default() Config {
	return Config{
		Game:        "koi",
		Display:     Display{Device: "/dev/fb0", FPS: 30, Width: 640, Height: 360},
		Camera:      Camera{Device: "auto", Width: 320, Height: 240, FPS: 30, Controls: map[string]int32{}},
		Motion:      vision.DefaultParams,
		Calibration: Calibration{Corners: calib.DefaultCorners},
	}
}

// Store guards a Config and saves it atomically.
type Store struct {
	mu   sync.Mutex
	path string
	cfg  Config
}

func Load(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "config.json"), cfg: Default()}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.cfg); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if s.cfg.Camera.Controls == nil {
		s.cfg.Camera.Controls = map[string]int32{}
	}
	return s, nil
}

// Get returns a copy.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyLocked()
}

func (s *Store) copyLocked() Config {
	c := s.cfg
	c.Camera.Controls = map[string]int32{}
	for k, v := range s.cfg.Camera.Controls {
		c.Camera.Controls[k] = v
	}
	c.Mask = append([]int(nil), s.cfg.Mask...)
	return c
}

// Update mutates and saves.
func (s *Store) Update(fn func(c *Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copyLocked()
	fn(&next)
	if err := s.save(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

func (s *Store) save(next Config) error {
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), "config-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil { // survive power cuts
		f.Close()
		return err
	}
	f.Close()
	return os.Rename(tmp, s.path)
}

// Path of the config file.
func (s *Store) Path() string { return s.path }
