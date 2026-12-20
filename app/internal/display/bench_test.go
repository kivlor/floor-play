package display

import (
	"testing"

	"floorplay/internal/gfx"
)

func benchFB(b *testing.B, bpp, scale int) {
	fw, fh := 640*scale, 360*scale
	d := &FB{mem: make([]byte, fw*fh*bpp/8), fbW: fw, fbH: fh, stride: fw * bpp / 8, bpp: bpp, scale: scale, rw: 640, rh: 360}
	d.row32 = make([]uint32, 640*scale)
	d.row16 = make([]uint16, 640*scale)
	c := gfx.New(640, 360)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.Present(c)
	}
}

func BenchmarkFB32x2(b *testing.B) { benchFB(b, 32, 2) }
func BenchmarkFB16x2(b *testing.B) { benchFB(b, 16, 2) }
func BenchmarkFB32x3(b *testing.B) { benchFB(b, 32, 3) }
