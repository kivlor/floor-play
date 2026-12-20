package calib

import (
	"math"
	"testing"
)

func TestSolveRoundTrip(t *testing.T) {
	cam := [4][2]float64{{0.18, 0.22}, {0.84, 0.15}, {0.92, 0.86}, {0.10, 0.80}}
	h, err := FromCorners(cam)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cam {
		u, v := h.Apply(c[0], c[1])
		if math.Abs(u-ProjCorners[i][0]) > 1e-9 || math.Abs(v-ProjCorners[i][1]) > 1e-9 {
			t.Fatalf("corner %d -> %v,%v", i, u, v)
		}
	}
	inv, err := h.Inverse()
	if err != nil {
		t.Fatal(err)
	}
	x, y := inv.Apply(0.5, 0.5)
	u, v := h.Apply(x, y)
	if math.Abs(u-0.5) > 1e-9 || math.Abs(v-0.5) > 1e-9 {
		t.Fatalf("inverse round trip %v %v", u, v)
	}
}

func TestSolveLeastSquares(t *testing.T) {
	cam := [4][2]float64{{0.18, 0.22}, {0.84, 0.15}, {0.92, 0.86}, {0.10, 0.80}}
	camToProj, _ := FromCorners(cam)
	projToCam, _ := camToProj.Inverse()
	var src, dst [][2]float64
	for _, py := range []float64{0.1, 0.5, 0.9} {
		for _, px := range []float64{0.1, 0.5, 0.9} {
			cx, cy := projToCam.Apply(px, py)
			src = append(src, [2]float64{px, py})
			dst = append(dst, [2]float64{cx + 0.001, cy - 0.001})
		}
	}
	h, err := Solve(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	cx, cy := h.Apply(0, 0)
	if math.Abs(cx-0.181) > 0.005 || math.Abs(cy-0.219) > 0.005 {
		t.Fatalf("extrapolated corner off: %v %v", cx, cy)
	}
}
