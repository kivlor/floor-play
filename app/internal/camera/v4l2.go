//go:build linux

package camera

// Minimal pure-Go V4L2 capture (no cgo). Struct layouts are written so
// Go's alignment rules reproduce the kernel ABI on both 32-bit ARM (Pi
// Zero) and amd64 (dev machine); ioctl numbers are derived from sizes.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"sort"
	"syscall"
	"unsafe"
)

const (
	iocWrite = 1
	iocRead  = 2
)

func ioc(dir, nr, size uintptr) uintptr {
	return dir<<30 | size<<16 | 'V'<<8 | nr
}

type v4l2Capability struct {
	Driver       [16]byte
	Card         [32]byte
	BusInfo      [32]byte
	Version      uint32
	Capabilities uint32
	DeviceCaps   uint32
	Reserved     [3]uint32
}

type v4l2Fmtdesc struct {
	Index       uint32
	Type        uint32
	Flags       uint32
	Description [32]byte
	PixelFormat uint32
	MbusCode    uint32
	Reserved    [3]uint32
}

type v4l2PixFormat struct {
	Width, Height, PixelFormat, Field, BytesPerLine, SizeImage, Colorspace, Priv uint32
	Flags, YcbcrEnc, Quantization, XferFunc                                      uint32
}

type v4l2Format struct {
	Type uint32
	_    [0]uintptr // union contains pointers: 8-byte aligned on 64-bit
	Fmt  [200]byte
}

type v4l2Frmsizeenum struct {
	Index       uint32
	PixelFormat uint32
	Type        uint32
	U           [6]uint32
	Reserved    [2]uint32
}

type v4l2Requestbuffers struct {
	Count        uint32
	Type         uint32
	Memory       uint32
	Capabilities uint32
	Flags        uint8
	Reserved     [3]uint8
}

type v4l2Buffer struct {
	Index     uint32
	Type      uint32
	BytesUsed uint32
	Flags     uint32
	Field     uint32
	Timestamp syscall.Timeval
	Timecode  [16]byte
	Sequence  uint32
	Memory    uint32
	M         uintptr // offset / userptr / planes / fd union
	Length    uint32
	Reserved2 uint32
	RequestFD uint32
}

type v4l2Streamparm struct {
	Type uint32
	Parm [200]byte
}

type v4l2Captureparm struct {
	Capability   uint32
	CaptureMode  uint32
	Numerator    uint32
	Denominator  uint32
	ExtendedMode uint32
	ReadBuffers  uint32
}

type v4l2Queryctrl struct {
	ID           uint32
	Type         uint32
	Name         [32]byte
	Minimum      int32
	Maximum      int32
	Step         int32
	DefaultValue int32
	Flags        uint32
	Reserved     [2]uint32
}

type v4l2Querymenu struct {
	ID       uint32
	Index    uint32
	Name     [32]byte
	Reserved uint32
}

type v4l2Control struct {
	ID    uint32
	Value int32
}

var (
	vidiocQuerycap      = ioc(iocRead, 0, unsafe.Sizeof(v4l2Capability{}))
	vidiocEnumFmt       = ioc(iocRead|iocWrite, 2, unsafe.Sizeof(v4l2Fmtdesc{}))
	vidiocSFmt          = ioc(iocRead|iocWrite, 5, unsafe.Sizeof(v4l2Format{}))
	vidiocReqbufs       = ioc(iocRead|iocWrite, 8, unsafe.Sizeof(v4l2Requestbuffers{}))
	vidiocQuerybuf      = ioc(iocRead|iocWrite, 9, unsafe.Sizeof(v4l2Buffer{}))
	vidiocQbuf          = ioc(iocRead|iocWrite, 15, unsafe.Sizeof(v4l2Buffer{}))
	vidiocDqbuf         = ioc(iocRead|iocWrite, 17, unsafe.Sizeof(v4l2Buffer{}))
	vidiocStreamon      = ioc(iocWrite, 18, unsafe.Sizeof(int32(0)))
	vidiocStreamoff     = ioc(iocWrite, 19, unsafe.Sizeof(int32(0)))
	vidiocSParm         = ioc(iocRead|iocWrite, 22, unsafe.Sizeof(v4l2Streamparm{}))
	vidiocGCtrl         = ioc(iocRead|iocWrite, 27, unsafe.Sizeof(v4l2Control{}))
	vidiocSCtrl         = ioc(iocRead|iocWrite, 28, unsafe.Sizeof(v4l2Control{}))
	vidiocQueryctrl     = ioc(iocRead|iocWrite, 36, unsafe.Sizeof(v4l2Queryctrl{}))
	vidiocQuerymenu     = ioc(iocRead|iocWrite, 37, unsafe.Sizeof(v4l2Querymenu{}))
	vidiocEnumFramesize = ioc(iocRead|iocWrite, 74, unsafe.Sizeof(v4l2Frmsizeenum{}))
)

const (
	bufTypeCapture = 1
	memoryMmap     = 1
	capCapture     = 0x00000001
	capStreaming   = 0x04000000
	capDeviceCaps  = 0x80000000
	ctrlNext       = 0x80000000
	ctrlDisabled   = 0x0001
	ctrlReadOnly   = 0x0004
	ctrlInactive   = 0x0010
)

func fourcc(s string) uint32 {
	return uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24
}

func fourccString(v uint32) string {
	return string([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)})
}

var (
	fmtYUYV = fourcc("YUYV")
	fmtGREY = fourcc("GREY")
	fmtMJPG = fourcc("MJPG")
)

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		if e == syscall.EINTR {
			continue
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// DeviceInfo describes a capture device for the UI.
type DeviceInfo struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Bus     string   `json:"bus"`
	Formats []string `json:"formats"` // e.g. "YUYV 320x240"
}

// Both discovery and capture handles must close on exec. Otherwise a
// restarted app inherits the old stream and can't set the camera format.
func openVideoFD(path string, flags int) (int, error) {
	return syscall.Open(path, syscall.O_RDWR|syscall.O_CLOEXEC|flags, 0)
}

// ListDevices enumerates V4L2 capture devices.
func ListDevices() []DeviceInfo {
	var out []DeviceInfo
	byID := map[string]string{}
	if ents, err := os.ReadDir("/dev/v4l/by-id"); err == nil {
		for _, e := range ents {
			p := "/dev/v4l/by-id/" + e.Name()
			if t, err := os.Readlink(p); err == nil {
				byID["/dev/"+lastElem(t)] = p
			}
		}
	}
	for i := 0; i < 16; i++ {
		path := fmt.Sprintf("/dev/video%d", i)
		fd, err := openVideoFD(path, syscall.O_NONBLOCK)
		if err != nil {
			continue
		}
		var c v4l2Capability
		if ioctl(fd, vidiocQuerycap, unsafe.Pointer(&c)) == nil {
			caps := c.Capabilities
			if caps&capDeviceCaps != 0 {
				caps = c.DeviceCaps
			}
			if caps&capCapture != 0 {
				info := DeviceInfo{Path: path, Name: cstr(c.Card[:]), Bus: cstr(c.BusInfo[:])}
				if id, ok := byID[path]; ok {
					info.Path = id
				}
				for _, f := range enumFormats(fd) {
					info.Formats = append(info.Formats, f)
				}
				out = append(out, info)
			}
		}
		syscall.Close(fd)
	}
	return out
}

func lastElem(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

func enumFormats(fd int) []string {
	var out []string
	for i := uint32(0); i < 32; i++ {
		d := v4l2Fmtdesc{Index: i, Type: bufTypeCapture}
		if ioctl(fd, vidiocEnumFmt, unsafe.Pointer(&d)) != nil {
			break
		}
		for _, s := range frameSizes(fd, d.PixelFormat) {
			out = append(out, fmt.Sprintf("%s %dx%d", fourccString(d.PixelFormat), s[0], s[1]))
		}
	}
	return out
}

func frameSizes(fd int, pf uint32) [][2]uint32 {
	var out [][2]uint32
	for i := uint32(0); i < 64; i++ {
		f := v4l2Frmsizeenum{Index: i, PixelFormat: pf}
		if ioctl(fd, vidiocEnumFramesize, unsafe.Pointer(&f)) != nil {
			break
		}
		if f.Type == 1 { // discrete
			out = append(out, [2]uint32{f.U[0], f.U[1]})
		} else { // stepwise/continuous: min and max
			out = append(out, [2]uint32{f.U[0], f.U[2]}, [2]uint32{f.U[1], f.U[3]})
			break
		}
	}
	return out
}

// device is an open, streaming V4L2 capture device.
type device struct {
	fd      int
	bufs    [][]byte
	w, h    int
	stride  int
	pixfmt  uint32
	name    string
	ctrlIDs []uint32
}

// chooseFormat picks the best pixel format and the frame size closest to
// the requested one. Uncompressed formats win: decoding MJPEG on a Pi
// Zero costs far too much CPU.
func chooseFormat(fd int, wantW, wantH int) (uint32, int, int, error) {
	avail := map[uint32][][2]uint32{}
	for i := uint32(0); i < 32; i++ {
		d := v4l2Fmtdesc{Index: i, Type: bufTypeCapture}
		if ioctl(fd, vidiocEnumFmt, unsafe.Pointer(&d)) != nil {
			break
		}
		avail[d.PixelFormat] = frameSizes(fd, d.PixelFormat)
	}
	for _, pf := range []uint32{fmtGREY, fmtYUYV, fmtMJPG} {
		sizes, ok := avail[pf]
		if !ok {
			continue
		}
		if len(sizes) == 0 {
			return pf, wantW, wantH, nil
		}
		sort.Slice(sizes, func(i, j int) bool {
			return absDiff(sizes[i], wantW, wantH) < absDiff(sizes[j], wantW, wantH)
		})
		return pf, int(sizes[0][0]), int(sizes[0][1]), nil
	}
	return 0, 0, 0, errors.New("camera offers no supported format (need GREY, YUYV or MJPG)")
}

func absDiff(s [2]uint32, w, h int) int {
	d := int(s[0])*int(s[1]) - w*h
	if d < 0 {
		d = -d
	}
	return d
}

func openDevice(path string, wantW, wantH, fps int) (*device, error) {
	fd, err := openVideoFD(path, 0)
	if err != nil {
		return nil, err
	}
	d := &device{fd: fd}
	fail := func(err error) (*device, error) { d.close(); return nil, err }

	var c v4l2Capability
	if err := ioctl(fd, vidiocQuerycap, unsafe.Pointer(&c)); err != nil {
		return fail(fmt.Errorf("querycap: %w", err))
	}
	caps := c.Capabilities
	if caps&capDeviceCaps != 0 {
		caps = c.DeviceCaps
	}
	if caps&capCapture == 0 || caps&capStreaming == 0 {
		return fail(errors.New("not a streaming capture device"))
	}
	d.name = cstr(c.Card[:])

	pf, w, h, err := chooseFormat(fd, wantW, wantH)
	if err != nil {
		return fail(err)
	}
	var f v4l2Format
	f.Type = bufTypeCapture
	pix := (*v4l2PixFormat)(unsafe.Pointer(&f.Fmt[0]))
	pix.Width, pix.Height, pix.PixelFormat, pix.Field = uint32(w), uint32(h), pf, 1
	if err := ioctl(fd, vidiocSFmt, unsafe.Pointer(&f)); err != nil {
		return fail(fmt.Errorf("set format: %w", err))
	}
	d.w, d.h, d.pixfmt, d.stride = int(pix.Width), int(pix.Height), pix.PixelFormat, int(pix.BytesPerLine)
	if d.stride == 0 {
		d.stride = d.w * 2
	}

	if fps > 0 {
		var sp v4l2Streamparm
		sp.Type = bufTypeCapture
		cp := (*v4l2Captureparm)(unsafe.Pointer(&sp.Parm[0]))
		cp.Numerator, cp.Denominator = 1, uint32(fps)
		_ = ioctl(fd, vidiocSParm, unsafe.Pointer(&sp)) // best effort
	}

	rb := v4l2Requestbuffers{Count: 4, Type: bufTypeCapture, Memory: memoryMmap}
	if err := ioctl(fd, vidiocReqbufs, unsafe.Pointer(&rb)); err != nil {
		return fail(fmt.Errorf("reqbufs: %w", err))
	}
	for i := uint32(0); i < rb.Count; i++ {
		b := v4l2Buffer{Index: i, Type: bufTypeCapture, Memory: memoryMmap}
		if err := ioctl(fd, vidiocQuerybuf, unsafe.Pointer(&b)); err != nil {
			return fail(fmt.Errorf("querybuf: %w", err))
		}
		mem, err := syscall.Mmap(fd, int64(uint32(b.M)), int(b.Length), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
		if err != nil {
			return fail(fmt.Errorf("mmap: %w", err))
		}
		d.bufs = append(d.bufs, mem)
		if err := ioctl(fd, vidiocQbuf, unsafe.Pointer(&b)); err != nil {
			return fail(fmt.Errorf("qbuf: %w", err))
		}
	}
	t := int32(bufTypeCapture)
	if err := ioctl(fd, vidiocStreamon, unsafe.Pointer(&t)); err != nil {
		return fail(fmt.Errorf("streamon: %w", err))
	}
	return d, nil
}

// grab blocks for the next frame and converts it to grey into dst.
func (d *device) grab(dst []uint8) error {
	b := v4l2Buffer{Type: bufTypeCapture, Memory: memoryMmap}
	if err := ioctl(d.fd, vidiocDqbuf, unsafe.Pointer(&b)); err != nil {
		return err
	}
	src := d.bufs[b.Index][:b.BytesUsed]
	err := d.toGray(src, dst)
	if qerr := ioctl(d.fd, vidiocQbuf, unsafe.Pointer(&b)); qerr != nil {
		return qerr
	}
	return err
}

func (d *device) toGray(src, dst []uint8) error {
	w, h := d.w, d.h
	switch d.pixfmt {
	case fmtYUYV:
		for y := 0; y < h; y++ {
			row := src[y*d.stride:]
			out := dst[y*w : y*w+w]
			for x := range out {
				out[x] = row[x*2]
			}
		}
	case fmtGREY:
		stride := d.stride
		if stride < w {
			stride = w
		}
		for y := 0; y < h; y++ {
			copy(dst[y*w:y*w+w], src[y*stride:])
		}
	case fmtMJPG:
		img, err := jpeg.Decode(bytes.NewReader(src))
		if err != nil {
			return err
		}
		b := img.Bounds()
		if yc, ok := img.(*image.YCbCr); ok {
			for y := 0; y < h && y < b.Dy(); y++ {
				copy(dst[y*w:y*w+w], yc.Y[y*yc.YStride:])
			}
			return nil
		}
		for y := 0; y < h && y < b.Dy(); y++ {
			for x := 0; x < w && x < b.Dx(); x++ {
				r, g, bb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				dst[y*w+x] = uint8((r*77 + g*150 + bb*29) >> 16)
			}
		}
	}
	return nil
}

func (d *device) close() {
	if d.fd <= 0 {
		return
	}
	t := int32(bufTypeCapture)
	_ = ioctl(d.fd, vidiocStreamoff, unsafe.Pointer(&t))
	for _, b := range d.bufs {
		_ = syscall.Munmap(b)
	}
	d.bufs = nil
	syscall.Close(d.fd)
	d.fd = -1
}

// Control is a camera setting exposed to the UI.
type Control struct {
	ID       uint32   `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type"` // int, bool, menu, button
	Min      int32    `json:"min"`
	Max      int32    `json:"max"`
	Step     int32    `json:"step"`
	Default  int32    `json:"default"`
	Value    int32    `json:"value"`
	Menu     []string `json:"menu,omitempty"` // index = value; "" = unavailable
	Inactive bool     `json:"inactive"`
}

func (d *device) controls() []Control {
	var out []Control
	id := uint32(ctrlNext)
	for n := 0; n < 200; n++ {
		q := v4l2Queryctrl{ID: id}
		if ioctl(d.fd, vidiocQueryctrl, unsafe.Pointer(&q)) != nil {
			break
		}
		id = q.ID | ctrlNext
		if q.Flags&ctrlDisabled != 0 || q.Flags&ctrlReadOnly != 0 {
			continue
		}
		c := Control{ID: q.ID, Name: cstr(q.Name[:]), Min: q.Minimum, Max: q.Maximum, Step: q.Step, Default: q.DefaultValue, Inactive: q.Flags&ctrlInactive != 0}
		switch q.Type {
		case 1:
			c.Type = "int"
		case 2:
			c.Type = "bool"
		case 3:
			c.Type = "menu"
			for i := q.Minimum; i <= q.Maximum && i < 64; i++ {
				m := v4l2Querymenu{ID: q.ID, Index: uint32(i)}
				name := ""
				if ioctl(d.fd, vidiocQuerymenu, unsafe.Pointer(&m)) == nil {
					name = cstr(m.Name[:])
				}
				for len(c.Menu) < int(i) {
					c.Menu = append(c.Menu, "")
				}
				c.Menu = append(c.Menu, name)
			}
		default:
			continue
		}
		ctl := v4l2Control{ID: q.ID}
		if ioctl(d.fd, vidiocGCtrl, unsafe.Pointer(&ctl)) == nil {
			c.Value = ctl.Value
		}
		out = append(out, c)
	}
	return out
}

func (d *device) setControl(id uint32, v int32) error {
	ctl := v4l2Control{ID: id, Value: v}
	return ioctl(d.fd, vidiocSCtrl, unsafe.Pointer(&ctl))
}
