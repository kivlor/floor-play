//go:build arm

package camera

import "unsafe"

// Compile-time ABI checks for 32-bit ARM (Pi Zero): a wrong size fails
// the build instead of failing ioctls on the device.
var (
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Buffer{})-68]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Format{})-204]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Capability{})-104]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Queryctrl{})-68]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Querymenu{})-44]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Frmsizeenum{})-44]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Streamparm{})-204]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Requestbuffers{})-20]
	_ = [1]struct{}{}[unsafe.Sizeof(v4l2Fmtdesc{})-64]
)
