package engine

import (
	"context"
	"math"
	"testing"
	"time"

	"floorplay/internal/camera"
	"floorplay/internal/config"
	"floorplay/internal/display"
	"floorplay/internal/vision"
)

// End-to-end through the simulated camera (which sees the real projected
// animation): auto-calibrate, then check the empty floor stays quiet
// while the koi swim, and that a foot is detected in the right place and
// keeps being detected even though the game reacts to it with ripples.
func TestSimPipeline(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := New(cfg, dir, &display.Null{W: 640, H: 360}, nil)
	e.EnableProjectorLuma()
	sim := camera.NewSim(e.ProjectorLuma)
	e.SwapCamera(sim)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Run(ctx)
	time.Sleep(500 * time.Millisecond)

	if err := e.StartAutoCalibration(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300 && e.cal.status().Running; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if s := e.cal.status(); s.Error != "" || s.Running {
		t.Fatalf("calibration: %+v", s)
	}
	c := cfg.Get().Calibration
	for i, p := range camera.SimCorners {
		if d := math.Hypot(c.Corners[i][0]-p[0], c.Corners[i][1]-p[1]); d > 0.01 {
			t.Errorf("corner %d off by %.3f", i, d)
		}
	}
	if e.light == nil {
		t.Fatal("no light model after auto-calibration")
	}

	time.Sleep(4 * time.Second)
	if lvl := level(e); lvl > 0.01 {
		t.Errorf("empty floor level %.3f, want ~0", lvl)
	}

	sim.SetFeet([][2]float64{{0.3, 0.5}})
	for _, after := range []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second} {
		time.Sleep(after)
		v := e.FieldSnapshot()
		fx, fy := vision.GW*3/10, vision.GH/2
		var mx float32
		for y := fy - 2; y <= fy+2; y++ {
			for x := fx - 2; x <= fx+2; x++ {
				mx = max(mx, v[y*vision.GW+x])
			}
		}
		t.Logf("foot: max %.2f, level %.3f", mx, level(e))
		if mx < 0.5 {
			t.Errorf("foot not detected (max %.2f)", mx)
		}
	}
	sim.SetFeet(nil)
	time.Sleep(3 * time.Second)
	if lvl := level(e); lvl > 0.01 {
		t.Errorf("level after leaving %.3f", lvl)
	}
}

func level(e *Engine) float32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.field.Level()
}
