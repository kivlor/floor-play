package camera

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestCameraClosesOnRestart(t *testing.T) {
	for _, mode := range []int{0, syscall.O_NONBLOCK} {
		fd, err := openVideoFD("/dev/null", mode)
		if err != nil {
			t.Fatal(err)
		}
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		syscall.Close(fd)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			t.Fatalf("mode %d: expected close-on-exec, flags=%d errno=%v", mode, flags, errno)
		}
	}
}

// Sizes from the kernel headers; ioctl numbers encode them, so a
// mismatch means EINVAL/ENOTTY on the device.
func TestABISizes(t *testing.T) {
	want := map[string][2]uintptr{ // {arm32, amd64}
		"v4l2Capability":     {104, 104},
		"v4l2Fmtdesc":        {64, 64},
		"v4l2Format":         {204, 208},
		"v4l2Frmsizeenum":    {44, 44},
		"v4l2Requestbuffers": {20, 20},
		"v4l2Buffer":         {68, 88},
		"v4l2Streamparm":     {204, 204},
		"v4l2Queryctrl":      {68, 68},
		"v4l2Querymenu":      {44, 44},
		"v4l2Control":        {8, 8},
	}
	got := map[string]uintptr{
		"v4l2Capability":     unsafe.Sizeof(v4l2Capability{}),
		"v4l2Fmtdesc":        unsafe.Sizeof(v4l2Fmtdesc{}),
		"v4l2Format":         unsafe.Sizeof(v4l2Format{}),
		"v4l2Frmsizeenum":    unsafe.Sizeof(v4l2Frmsizeenum{}),
		"v4l2Requestbuffers": unsafe.Sizeof(v4l2Requestbuffers{}),
		"v4l2Buffer":         unsafe.Sizeof(v4l2Buffer{}),
		"v4l2Streamparm":     unsafe.Sizeof(v4l2Streamparm{}),
		"v4l2Queryctrl":      unsafe.Sizeof(v4l2Queryctrl{}),
		"v4l2Querymenu":      unsafe.Sizeof(v4l2Querymenu{}),
		"v4l2Control":        unsafe.Sizeof(v4l2Control{}),
	}
	idx := 1
	if runtime.GOARCH == "arm" {
		idx = 0
	} else if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("unchecked arch")
	}
	for k, w := range want {
		if got[k] != w[idx] {
			t.Errorf("%s: size %d, want %d", k, got[k], w[idx])
		}
	}
	// known ioctl constants
	if runtime.GOARCH == "arm" && vidiocQbuf != 0xc044560f {
		t.Errorf("VIDIOC_QBUF = %#x", vidiocQbuf)
	}
	if runtime.GOARCH == "amd64" && vidiocQbuf != 0xc058560f {
		t.Errorf("VIDIOC_QBUF = %#x", vidiocQbuf)
	}
}
