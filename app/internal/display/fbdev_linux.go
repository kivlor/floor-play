package display

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"floorplay/internal/gfx"
)

// Linux framebuffer output. On Raspberry Pi OS with the KMS driver,
// /dev/fb0 is DRM's fbdev emulation; set the HDMI mode with
// video=HDMI-A-1:1280x720@60 on the kernel command line.

const (
	fbioGetVScreenInfo = 0x4600
	fbioGetFScreenInfo = 0x4602
	fbioWaitForVSync   = 0x40044620
	kdSetMode          = 0x4B3A
	kdText             = 0
	kdGraphics         = 1
)

type fbBitfield struct{ Offset, Length, MsbRight uint32 }

type fbVarScreeninfo struct {
	XRes, YRes, XResVirtual, YResVirtual, XOffset, YOffset, BitsPerPixel, Grayscale uint32
	Red, Green, Blue, Transp                                                        fbBitfield
	Nonstd, Activate, Height, Width, AccelFlags                                     uint32
	Pixclock, LeftMargin, RightMargin, UpperMargin, LowerMargin, HsyncLen, VsyncLen uint32
	Sync, Vmode, Rotate, Colorspace                                                 uint32
	Reserved                                                                        [4]uint32
}

type fbFixScreeninfo struct {
	ID                             [16]byte
	SmemStart                      uintptr
	SmemLen, Type, TypeAux, Visual uint32
	XPanStep, YPanStep, YWrapStep  uint16
	LineLength                     uint32
	MmioStart                      uintptr
	MmioLen, Accel                 uint32
	Capabilities                   uint16
	Reserved                       [2]uint16
}

// FB is a framebuffer display with integer upscaling.
type FB struct {
	f      *os.File
	mem    []byte
	fbW    int
	fbH    int
	stride int // bytes
	bpp    int
	bgr    bool
	scale  int
	rw, rh int
	ox, oy int
	row32  []uint32
	row16  []uint16
	tty    *os.File
	vsync  bool
}

func ioctlPtr(fd uintptr, req uintptr, p unsafe.Pointer) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(p))
	if e != 0 {
		return e
	}
	return nil
}

// OpenFB opens a framebuffer. scale 0 picks one automatically so the
// render resolution stays around 640x360 (what a Pi Zero W can fill).
func OpenFB(path string, scale int) (*FB, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var v fbVarScreeninfo
	var fx fbFixScreeninfo
	if err := ioctlPtr(f.Fd(), fbioGetVScreenInfo, unsafe.Pointer(&v)); err != nil {
		f.Close()
		return nil, fmt.Errorf("FBIOGET_VSCREENINFO: %w", err)
	}
	if err := ioctlPtr(f.Fd(), fbioGetFScreenInfo, unsafe.Pointer(&fx)); err != nil {
		f.Close()
		return nil, fmt.Errorf("FBIOGET_FSCREENINFO: %w", err)
	}
	if v.BitsPerPixel != 16 && v.BitsPerPixel != 32 {
		f.Close()
		return nil, fmt.Errorf("unsupported framebuffer depth %d", v.BitsPerPixel)
	}
	size := int(fx.LineLength) * int(v.YRes)
	mem, err := syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("mmap framebuffer: %w", err)
	}
	d := &FB{f: f, mem: mem, fbW: int(v.XRes), fbH: int(v.YRes), stride: int(fx.LineLength), bpp: int(v.BitsPerPixel)}
	d.bgr = v.BitsPerPixel == 32 && v.Red.Offset == 0
	if scale <= 0 {
		switch {
		case d.fbW >= 1600:
			scale = 3
		case d.fbW >= 1000:
			scale = 2
		default:
			scale = 1
		}
	}
	d.scale = scale
	d.rw, d.rh = d.fbW/scale, d.fbH/scale
	d.ox = (d.fbW - d.rw*scale) / 2
	d.oy = (d.fbH - d.rh*scale) / 2
	d.row32 = make([]uint32, d.rw*scale)
	d.row16 = make([]uint16, d.rw*scale)
	// Test vsync support once.
	var zero uint32
	d.vsync = ioctlPtr(f.Fd(), fbioWaitForVSync, unsafe.Pointer(&zero)) == nil

	// Stop the text console drawing over us (needs a VT; best effort).
	// KDSETMODE takes the value directly, not a pointer.
	if tty, err := os.OpenFile("/dev/tty1", os.O_RDWR, 0); err == nil {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, tty.Fd(), kdSetMode, kdGraphics); e == 0 {
			d.tty = tty
		} else {
			tty.Close()
		}
	}
	for i := range d.mem {
		d.mem[i] = 0
	}
	return d, nil
}

func (d *FB) Size() (int, int) { return d.rw, d.rh }

func (d *FB) Info() string {
	return fmt.Sprintf("framebuffer %dx%d %dbpp, render %dx%d x%d, vsync=%v", d.fbW, d.fbH, d.bpp, d.rw, d.rh, d.scale, d.vsync)
}

func (d *FB) Present(c *gfx.Canvas) error {
	if d.vsync {
		var zero uint32
		_ = ioctlPtr(d.f.Fd(), fbioWaitForVSync, unsafe.Pointer(&zero))
	}
	s := d.scale
	w := c.W
	if w > d.rw {
		w = d.rw
	}
	h := c.H
	if h > d.rh {
		h = d.rh
	}
	if d.bpp == 32 {
		fb := unsafe.Slice((*uint32)(unsafe.Pointer(&d.mem[0])), len(d.mem)/4)
		stride := d.stride / 4
		for y := 0; y < h; y++ {
			src := c.Pix[y*c.W : y*c.W+w]
			row := d.row32[:w*s]
			if s == 1 && !d.bgr {
				row = src
			} else {
				i := 0
				for _, p := range src {
					if d.bgr {
						p = p&0x00ff00 | p>>16&0xff | (p&0xff)<<16
					}
					for k := 0; k < s; k++ {
						row[i] = p
						i++
					}
				}
			}
			for k := 0; k < s; k++ {
				o := (d.oy+y*s+k)*stride + d.ox
				copy(fb[o:o+len(row)], row)
			}
		}
		return nil
	}
	fb := unsafe.Slice((*uint16)(unsafe.Pointer(&d.mem[0])), len(d.mem)/2)
	stride := d.stride / 2
	for y := 0; y < h; y++ {
		src := c.Pix[y*c.W : y*c.W+w]
		row := d.row16[:w*s]
		i := 0
		for _, p := range src {
			v := uint16(p>>8&0xf800 | p>>5&0x07e0 | p>>3&0x001f)
			for k := 0; k < s; k++ {
				row[i] = v
				i++
			}
		}
		for k := 0; k < s; k++ {
			o := (d.oy+y*s+k)*stride + d.ox
			copy(fb[o:o+len(row)], row)
		}
	}
	return nil
}

func (d *FB) Close() {
	for i := range d.mem {
		d.mem[i] = 0
	}
	if d.tty != nil {
		syscall.Syscall(syscall.SYS_IOCTL, d.tty.Fd(), kdSetMode, kdText)
		d.tty.Close()
	}
	syscall.Munmap(d.mem)
	d.f.Close()
}
