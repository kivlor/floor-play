# Floor Play

An interactive projected floor for the Raspberry Pi Zero W v1.1 (ARMv6), a USB webcam and an HDMI projector. The Pi runs one Go binary: it captures greyscale frames, maps activity to the floor, renders directly to `/dev/fb0`, and serves a mobile controller. There is no desktop, browser kiosk, cloud service or Node build on the Pi.

- **Koi Pond** — scatter the fish and create ripples.
- **Splash** — trigger bursts of colour with each step.
- **Autumn Leaves** — push leaves around the floor.
- **Aurora** — draw glowing trails; useful for checking alignment.

The desktop simulator and ARM cross-build are tested. The Zero W, Brio, projector, hotspot and boot sequence still need a physical trial. **720p HDMI is the starting point, not a measured performance guarantee.**

## Try it on a Linux computer

From the project root, with Go 1.25+ and GNU Make:

```sh
make dev
```

1. Open [Calibrate](http://127.0.0.1:8080/#calibrate). Leave the virtual floor empty and tap **Auto-calibrate**. Wait for the dot sequence and light measurement to finish.
2. Open [the simulator](http://127.0.0.1:8080/sim) in a second tab. Press and drag to walk. Shift-click or double-tap to pin a foot; **Clear feet** removes all feet.
3. Use [Play](http://127.0.0.1:8080/#play) to switch games. The simulated camera sees the projected animation as well as the feet, so this exercises the detector, not just the game logic.

Stop with Ctrl+C. `make cam` instead uses a real V4L2 webcam with browser previews only. Camera controls change the actual webcam; note your settings before locking them. Simulator and webcam settings live in `.devdata/` and `.devdata-cam/` respectively. Development is loopback-only by default and deliberately omits updates, password changes and power commands.

## Install on a microSD card

The installer goes **on top of Raspberry Pi OS**. `dist/floorplay-install.tar.gz` is an installer archive, **not** an image to flash.

1. In Raspberry Pi Imager, select the original **Zero W** and **Raspberry Pi OS Lite (32-bit)** compatible with ARMv6. Set hostname `floorplay`, a user, SSH access, Wi-Fi country and a private **2.4 GHz** network. Use a dedicated operator network, not visitor Wi-Fi.
2. Connect the projector to mini-HDMI, the Brio to the **USB** data port via OTG, and a good 5 V supply to **PWR IN**. Use a powered USB hub if the webcam disconnects or the Pi reports undervoltage. Boot and verify SSH access. The installer expects systemd, Python 3 and a sudo-capable account. Hotspot fallback uses NetworkManager (`nmcli`) and `iw` for idle checks.
3. From the development machine, substitute your Imager username and optionally set `PI` to the Pi's IP address:

   ```sh
   make install SSH_USER=youruser PI=floorplay.local
   make ssh SSH_USER=youruser PI=floorplay.local
   ```

   Alternatively, run `make bundle`, copy `dist/floorplay-install.tar.gz` to the Pi and run these commands **on the Pi** in a new directory:

   ```sh
   tar xzf /path/to/floorplay-install.tar.gz
   sudo bash install.sh
   ```

4. On the Pi, retrieve the generated credentials privately over SSH. Use any username for the controller. The second command is only for installations with hotspot fallback.

   ```sh
   sudo python3 -c 'import json; print(json.load(open("/var/lib/floorplay/config.json"))["password"])'
   sudo cat /var/lib/floorplay/hotspot-password
   sudo reboot
   ```

5. Open **http://floorplay.local/** (or the IP address) on your phone. Check **System → Device** for framebuffer output, then **Camera** for a moving picture. On NetworkManager installations, if known Wi-Fi is unavailable after boot, look for `floorplay-XXXX` and browse to **http://10.42.0.1/**. The hotspot periodically retries known networks when idle. Keep both credentials before moving the installation.

The installer configures automatic startup, disables the tty1 login prompt and Wi-Fi power saving, and sets HDMI to `1280x720@60D` unless an HDMI-A-1 mode is already specified. It backs up the original kernel command line with a `.floorplay-backup` suffix. Use a dedicated card; keep SSH available for recovery.

## Calibrate in the room

Run setup without visitors present. Calibration flashes dots and full-screen brightness levels. Secure the mount and cables before testing.

1. **Calibrate → Show test pattern**. Aim and focus the projector. Ensure the camera sees all four corners with a margin. Set the room lighting to the normal operating level.
2. **Camera**. Begin with the visible camera at 320×240. Run a game, let exposure settle, then **Lock auto settings**. Adjust exposure so bright areas are not clipped and the floor is still visible.
3. **Calibrate → Auto-calibrate**. Stand clear until the nine dots and empty-floor measurements finish. Verify the outline in the camera preview. If the camera cannot see the dots, use **Tap corners** in red, green, blue, yellow order, drag the handles, **Save**, then **Learn empty floor**. A Brio IR feed is optional and not guaranteed to see the projection.
4. **Start motion check**. Step at the centre and each corner. Confirm the response follows the foot and the empty floor stays quiet. Adjust sensitivity and paint exclusion masks for furniture or moving edges. Stop the check and select a game.
5. Recalibrate after moving the camera or projector, changing camera mode, or changing HDMI geometry. Repeat **Learn empty floor** after significant lighting or exposure changes. **Quick reset** only refreshes the background. Allow a few seconds for it to settle.

## Updates and recovery

- `make pi` builds `dist/floorplay-armv6` (`GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0`). Upload **that binary**, not the archive, via **System → Update software**. Or run `make deploy PI=floorplay.local` and enter the controller password. Set `VERSION=trial-2` on the make command for a distinct label.
- **Trust boundary:** HTTP Basic authentication is not encryption. The Pi service runs as root and executes the upload to read its version. Architecture and version checks do **not** authenticate the publisher. Use only your own trusted binaries and an isolated management network. Never expose this service to the internet. Protect backups: the configuration contains the controller password.
- Check the new version, camera, projector and games after restart. **Roll back** restores the previous binary. A pending build is confirmed after 45 seconds of process uptime; a fourth start before confirmation restores the previous binary. This catches repeated early crashes, not a frozen process, a broken display or a binary that cannot reach startup. Re-run `make install` from known-good source over SSH for recovery. Binary rollback does not revert settings.
- Back up `/var/lib/floorplay/` securely: `config.json` contains calibration, camera controls, game, mask and password; `light.bin` holds the measured projector response. The executable lives in `/opt/floorplay/`. Use **System → Shut down** before cutting power. The filesystem is writable, not an immutable kiosk image.

## Hardware checks and development

```sh
make probe SSH_USER=youruser    # power, HDMI modes, webcam and service state
make logs SSH_USER=youruser     # follow the service journal
make test                       # shell syntax, host + ARM vet, Go tests including simulated feet
make bench                      # host-only timings, not Pi performance
```

- **No picture:** check the projector input, `/dev/fb0` and **System → Display**. `none (preview only)` means the framebuffer did not open. After correcting HDMI or driver settings, reboot with the projector connected.
- **Slow animation:** close preview tabs and check FPS and power. Both 720p (2×) and 1080p (3×) render the games internally at 640×360. 1080p writes 2.25× as many output pixels. Only try it after measuring 720p: replace the HDMI argument in `/boot/firmware/cmdline.txt` (older OS: `/boot/cmdline.txt`) with `video=HDMI-A-1:1920x1080@60D`, keep the file on one line and reboot. If needed, try a lower projector-supported mode.
- **Before unattended use:** cold-boot with the projector off and on, reconnect the webcam, try the hotspot without venue Wi-Fi, test the four corners, and measure idle false triggers and frame rate over an extended run.

Source: `app/cmd/floorplay` (entry point), `app/internal/` (camera, vision, calibration, games, renderer, web and updates), `deploy/` (installer and services), `cad/` (mount and fit-test models), `reference/` (measurements and sketches). The embedded frontend uses the standalone Preact + HTM module from `htm@3.1.1`; licenses are in `app/internal/web/static/vendor/`.
