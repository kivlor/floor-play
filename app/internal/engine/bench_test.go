package engine

import (
	"testing"

	"floorplay/internal/config"
	"floorplay/internal/display"
	"floorplay/internal/games"
	"floorplay/internal/gfx"
	"floorplay/internal/vision"
)

// Rough per-frame cost of each stage. A Pi Zero W (ARM11 @1GHz) is very
// roughly 15-25x slower than a modern desktop core for this kind of Go
// code, so multiply accordingly; the budget at 30fps is 33ms.

func benchGame(b *testing.B, id string) {
	info, _ := games.Find(id)
	g := info.New(640, 360)
	c := gfx.New(640, 360)
	in := &games.Input{W: 640, H: 360, V: make([]float32, vision.GW*vision.GH), Onset: make([]bool, vision.GW*vision.GH)}
	for i := 0; i < 200; i += 7 {
		in.V[i+vision.GW*10] = 0.8
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.Update(1.0/30, in)
		g.Draw(c)
	}
}

func BenchmarkKoi(b *testing.B)    { benchGame(b, "koi") }
func BenchmarkSplash(b *testing.B) { benchGame(b, "splash") }
func BenchmarkLeaves(b *testing.B) { benchGame(b, "leaves") }
func BenchmarkGlow(b *testing.B)   { benchGame(b, "glow") }

func BenchmarkVision(b *testing.B) {
	dir := b.TempDir()
	cfg, _ := config.Load(dir)
	e := New(cfg, dir, &display.Null{W: 640, H: 360}, nil)
	frames := make([][]uint8, len(vision.LightLevels))
	for k, lv := range vision.LightLevels {
		frames[k] = make([]uint8, 320*240)
		for i := range frames[k] {
			frames[k][i] = uint8(60 + lv/2)
		}
	}
	e.light, _ = vision.ComputeLight(frames, 320, 240)
	gray := make([]uint8, 320*240)
	for i := range gray {
		gray[i] = uint8(i * 7)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.trackProjection()
		e.updateLumRange()
		pred := e.predict(320, 240)
		e.det.Process(gray, 320, 240, e.params, pred)
		e.field.Update(&e.det, e.params, 1.0/30)
	}
}

func BenchmarkVisionParts(b *testing.B) {
	dir := b.TempDir()
	cfg, _ := config.Load(dir)
	e := New(cfg, dir, &display.Null{W: 640, H: 360}, nil)
	gray := make([]uint8, 320*240)
	b.Run("track", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			e.trackProjection()
		}
	})
	b.Run("range+predict", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			e.updateLumRange()
			e.predict(320, 240)
		}
	})
	b.Run("detect", func(b *testing.B) {
		pred := e.predict(320, 240)
		for i := 0; i < b.N; i++ {
			e.det.Process(gray, 320, 240, e.params, pred)
		}
	})
	b.Run("field", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			e.field.Update(&e.det, e.params, 1.0/30)
		}
	})
}
