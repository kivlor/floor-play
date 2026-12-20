// floorplay: interactive projected floor for Raspberry Pi.
//
//	floorplay -sim -data ./data   # desktop simulator
//	floorplay -appliance -addr :80  # on the Pi (systemd)
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"floorplay/internal/camera"
	"floorplay/internal/config"
	"floorplay/internal/display"
	"floorplay/internal/engine"
	"floorplay/internal/logbuf"
	"floorplay/internal/update"
	"floorplay/internal/web"
)

var version = "dev"

func main() {
	var (
		showVersion = flag.Bool("version", false, "print version and exit")
		dataDir     = flag.String("data", "/var/lib/floorplay", "settings directory")
		appliance   = flag.Bool("appliance", false, "require a password and enable Pi system management")
		addr        = flag.String("addr", "127.0.0.1:8080", "control surface listen address")
		sim         = flag.Bool("sim", false, "simulator: fake camera + no display (watch the browser)")
		camFlag     = flag.String("camera", "", "override camera device (auto, sim, /dev/videoN)")
		dispFlag    = flag.String("display", "", "override display device (/dev/fb0, none)")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println("floorplay " + version)
		return
	}

	logs := logbuf.New(500)
	log.SetOutput(io.MultiWriter(os.Stderr, logs))
	log.SetFlags(log.Ltime)
	log.Printf("floorplay %s starting", version)

	upd, err := update.New(*dataDir, version)
	if err != nil {
		log.Fatal(err)
	}
	if upd.Startup() {
		upd.Restart()
	}
	cfg, err := config.Load(*dataDir)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if *appliance && cfg.Get().Password == "" {
		if err := cfg.Update(func(c *config.Config) { c.Password = rand.Text() }); err != nil {
			log.Fatalf("creating control password: %v", err)
		}
	}

	c := cfg.Get()
	if *sim {
		c.Camera.Device = "sim"
		c.Display.Device = "none"
	}
	if *camFlag != "" {
		c.Camera.Device = *camFlag
	}
	if *dispFlag != "" {
		c.Display.Device = *dispFlag
	}

	var disp display.Display
	if c.Display.Device != "none" && c.Display.Device != "" {
		fb, err := display.OpenFB(c.Display.Device, c.Display.Scale)
		if err != nil {
			log.Printf("display: %v (continuing without projector output)", err)
		} else {
			disp = fb
		}
	}
	if disp == nil {
		w, h := c.Display.Width, c.Display.Height
		if w <= 0 || h <= 0 {
			w, h = 640, 360
		}
		disp = &display.Null{W: w, H: h}
		engine.SetPreviewFPS(15)
	} else {
		engine.SetPreviewFPS(4) // spare the Pi's CPU
	}
	defer disp.Close()
	log.Printf("display: %s", disp.Info())

	var simCam *camera.Sim
	newCamera := func(cc config.Camera) camera.Source {
		ctrls := map[uint32]int32{}
		for k, v := range cc.Controls {
			if id, err := strconv.ParseUint(k, 10, 32); err == nil {
				ctrls[uint32(id)] = v
			}
		}
		return camera.OpenV4L2(cc.Device, cc.Width, cc.Height, cc.FPS, ctrls)
	}

	eng := engine.New(cfg, *dataDir, disp, nil)
	if c.Camera.Device == "sim" {
		eng.EnableProjectorLuma()
		simCam = camera.NewSim(eng.ProjectorLuma)
		eng.SwapCamera(simCam)
		log.Printf("camera: simulator (open /sim to place feet)")
	} else {
		eng.SwapCamera(newCamera(c.Camera))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := &web.Server{Appliance: *appliance, Eng: eng, Cfg: cfg, Upd: upd, Logs: logs, Version: version, Started: time.Now(), NewCamera: newCamera, Sim: simCam}
	hs := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("control surface on http://%s", displayAddr(*addr))
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http: %v", err)
			stop()
		}
	}()

	eng.Run(ctx)
	log.Printf("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = hs.Shutdown(sctx)
	if cam := eng.Camera(); cam != nil {
		cam.Close()
	}
}

func displayAddr(a string) string {
	if len(a) > 0 && a[0] == ':' {
		h, _ := os.Hostname()
		return h + a
	}
	return a
}
