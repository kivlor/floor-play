// Package calib holds the camera <-> projector mapping.
package calib

import (
	"errors"
	"math"
)

// H is a 3x3 homography, row-major, mapping (x,y) -> (u,v).
type H [9]float64

// Identity homography.
var Identity = H{1, 0, 0, 0, 1, 0, 0, 0, 1}

// Apply maps a point.
func (h H) Apply(x, y float64) (float64, float64) {
	w := h[6]*x + h[7]*y + h[8]
	if w == 0 {
		return math.Inf(1), math.Inf(1)
	}
	return (h[0]*x + h[1]*y + h[2]) / w, (h[3]*x + h[4]*y + h[5]) / w
}

// Inverse returns the inverse homography.
func (h H) Inverse() (H, error) {
	a, b, c := h[0], h[1], h[2]
	d, e, f := h[3], h[4], h[5]
	g, k, l := h[6], h[7], h[8]
	A := e*l - f*k
	B := -(d*l - f*g)
	C := d*k - e*g
	det := a*A + b*B + c*C
	if math.Abs(det) < 1e-12 {
		return H{}, errors.New("singular homography")
	}
	inv := H{
		A, -(b*l - c*k), b*f - c*e,
		B, a*l - c*g, -(a*f - c*d),
		C, -(a*k - b*g), a*e - b*d,
	}
	for i := range inv {
		inv[i] /= det
	}
	return inv, nil
}

// Solve finds the homography mapping src[i] -> dst[i] (least squares,
// at least 4 points, h33 fixed to 1).
func Solve(src, dst [][2]float64) (H, error) {
	n := len(src)
	if n < 4 || len(dst) != n {
		return H{}, errors.New("need at least 4 point pairs")
	}
	// Normal equations: (A^T A) h = A^T b, 8 unknowns.
	var ata [8][8]float64
	var atb [8]float64
	addRow := func(r [8]float64, b float64) {
		for i := 0; i < 8; i++ {
			for j := 0; j < 8; j++ {
				ata[i][j] += r[i] * r[j]
			}
			atb[i] += r[i] * b
		}
	}
	for i := 0; i < n; i++ {
		x, y := src[i][0], src[i][1]
		u, v := dst[i][0], dst[i][1]
		addRow([8]float64{x, y, 1, 0, 0, 0, -u * x, -u * y}, u)
		addRow([8]float64{0, 0, 0, x, y, 1, -v * x, -v * y}, v)
	}
	sol, err := gauss(ata, atb)
	if err != nil {
		return H{}, err
	}
	return H{sol[0], sol[1], sol[2], sol[3], sol[4], sol[5], sol[6], sol[7], 1}, nil
}

func gauss(a [8][8]float64, b [8]float64) ([8]float64, error) {
	const n = 8
	for col := 0; col < n; col++ {
		p := col
		for r := col + 1; r < n; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[p][col]) {
				p = r
			}
		}
		if math.Abs(a[p][col]) < 1e-12 {
			return b, errors.New("degenerate points (are three of them in a line?)")
		}
		a[col], a[p] = a[p], a[col]
		b[col], b[p] = b[p], b[col]
		for r := col + 1; r < n; r++ {
			f := a[r][col] / a[col][col]
			for c := col; c < n; c++ {
				a[r][c] -= f * a[col][c]
			}
			b[r] -= f * b[col]
		}
	}
	var x [8]float64
	for r := n - 1; r >= 0; r-- {
		s := b[r]
		for c := r + 1; c < n; c++ {
			s -= a[r][c] * x[c]
		}
		x[r] = s / a[r][r]
	}
	return x, nil
}

// ProjCorners are the projector-space corners in TL, TR, BR, BL order.
var ProjCorners = [][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}

// FromCorners builds the cam->proj homography from the camera-space
// positions (normalised 0..1) of the four projector corners.
func FromCorners(cam [4][2]float64) (camToProj H, err error) {
	src := cam[:]
	return Solve(src, ProjCorners)
}

// Default corners: assume camera and projection roughly coincide.
var DefaultCorners = [4][2]float64{{0.1, 0.1}, {0.9, 0.1}, {0.9, 0.9}, {0.1, 0.9}}
