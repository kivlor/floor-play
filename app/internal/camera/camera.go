// Package camera provides grey frames from a V4L2 webcam or a simulator.
package camera

import (
	"errors"
	"log"
	"os"
	"sort"
	"sync"
	"time"
)

// Frame is an immutable grey image.
type Frame struct {
	W, H int
	Gray []uint8
	Seq  uint64
	Time time.Time
}

// Status is reported to the UI.
type Status struct {
	Device string  `json:"device"`
	Name   string  `json:"name"`
	OK     bool    `json:"ok"`
	Error  string  `json:"error,omitempty"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	Format string  `json:"format"`
	FPS    float64 `json:"fps"`
	Sim    bool    `json:"sim"`
}

// Source is anything that produces frames.
type Source interface {
	Latest() *Frame
	Status() Status
	Controls() []Control
	SetControl(id uint32, v int32) error
	Close()
}

var ErrNoControls = errors.New("camera has no controls")

// Well-known control IDs (linux/v4l2-controls.h).
const (
	CIDWhiteBalanceAuto = 0x0098090c
	CIDExposureAuto     = 0x009a0901
	CIDExposureAutoPrio = 0x009a0903
	CIDFocusAuto        = 0x009a090c
	CIDAutogain         = 0x00980912
	ExposureManual      = 1
)

// V4L2 is a self-healing camera: if the device disappears (USB cable
// knocked) it keeps retrying in the background.
type V4L2 struct {
	path      string
	w, h, fps int
	initCtrls map[uint32]int32

	mu     sync.Mutex
	dev    *device
	latest *Frame
	status Status
	closed bool
	seq    uint64
}

// OpenV4L2 starts capturing. path "auto" picks the first capture device.
func OpenV4L2(path string, w, h, fps int, controls map[uint32]int32) *V4L2 {
	c := &V4L2{path: path, w: w, h: h, fps: fps, initCtrls: controls}
	c.status.Device = path
	go c.run()
	return c
}

func (c *V4L2) resolve() string {
	if c.path != "" && c.path != "auto" {
		return c.path
	}
	devs := ListDevices()
	sort.SliceStable(devs, func(i, j int) bool { return len(devs[i].Formats) > len(devs[j].Formats) })
	if len(devs) == 0 {
		return ""
	}
	return devs[0].Path
}

func (c *V4L2) setErr(err error) {
	c.mu.Lock()
	c.latest = nil
	c.status.OK = false
	c.status.Error = err.Error()
	c.status.FPS = 0
	c.mu.Unlock()
}

func (c *V4L2) run() {
	backoff := time.Second
	for {
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			return
		}
		path := c.resolve()
		if path == "" {
			c.setErr(errors.New("no camera found"))
			time.Sleep(backoff)
			continue
		}
		if _, err := os.Stat(path); err != nil {
			c.setErr(err)
			time.Sleep(backoff)
			continue
		}
		dev, err := openDevice(path, c.w, c.h, c.fps)
		if err != nil {
			log.Printf("camera: open %s: %v", path, err)
			c.setErr(err)
			time.Sleep(backoff)
			if backoff < 10*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		c.applyControls(dev)
		c.mu.Lock()
		c.dev = dev
		c.status = Status{Device: path, Name: dev.name, OK: true, W: dev.w, H: dev.h, Format: fourccString(dev.pixfmt)}
		c.mu.Unlock()
		log.Printf("camera: %s (%s) %dx%d %s", path, dev.name, dev.w, dev.h, fourccString(dev.pixfmt))
		err = c.capture(dev)
		c.mu.Lock()
		c.dev = nil
		c.mu.Unlock()
		dev.close()
		if err != nil {
			log.Printf("camera: lost %s: %v", path, err)
			c.setErr(err)
		}
		time.Sleep(backoff)
	}
}

func (c *V4L2) applyControls(dev *device) {
	if len(c.initCtrls) == 0 {
		return
	}
	ids := make([]uint32, 0, len(c.initCtrls))
	for id := range c.initCtrls {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	// Two passes: some controls (focus/exposure absolute) only accept
	// values once their "auto" partner is off.
	var failed []uint32
	for _, id := range ids {
		if dev.setControl(id, c.initCtrls[id]) != nil {
			failed = append(failed, id)
		}
	}
	for _, id := range failed {
		_ = dev.setControl(id, c.initCtrls[id])
	}
}

func (c *V4L2) capture(dev *device) error {
	count := 0
	t0 := time.Now()
	for {
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			return nil
		}
		buf := make([]uint8, dev.w*dev.h)
		if err := dev.grab(buf); err != nil {
			return err
		}
		c.mu.Lock()
		c.seq++
		c.latest = &Frame{W: dev.w, H: dev.h, Gray: buf, Seq: c.seq, Time: time.Now()}
		count++
		if el := time.Since(t0); el > 2*time.Second {
			c.status.FPS = float64(count) / el.Seconds()
			count = 0
			t0 = time.Now()
		}
		c.mu.Unlock()
	}
}

func (c *V4L2) Latest() *Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

func (c *V4L2) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *V4L2) Controls() []Control {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dev == nil {
		return nil
	}
	return c.dev.controls()
}

func (c *V4L2) SetControl(id uint32, v int32) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dev == nil {
		return errors.New("camera not connected")
	}
	if err := c.dev.setControl(id, v); err != nil {
		return err
	}
	if c.initCtrls == nil {
		c.initCtrls = map[uint32]int32{}
	}
	c.initCtrls[id] = v // re-applied after reconnects
	return nil
}

func (c *V4L2) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
}
