#!/bin/bash
# Hardware report for Floor Play. Run on the Pi: bash probe.sh
echo "== device";   tr -d '\0' </proc/device-tree/model 2>/dev/null; echo; uname -m; grep PRETTY /etc/os-release
echo "== memory";   free -m | head -2
echo "== power";    command -v vcgencmd >/dev/null && { vcgencmd get_throttled; vcgencmd measure_temp; } || echo "vcgencmd n/a"
echo "   (throttled=0x0 is good; 0x50000/0x50005 = under-voltage: get a better PSU)"
echo "== display"
for c in /sys/class/drm/card*-HDMI-*; do [ -e "$c" ] && echo "$(basename "$c"): $(cat "$c/status") modes: $(tr '\n' ' ' <"$c/modes" | cut -c1-120)"; done
command -v fbset >/dev/null && fbset -s | grep -E "mode|geometry" || cat /sys/class/graphics/fb0/virtual_size 2>/dev/null
echo "== cameras"
ls -l /dev/v4l/by-id/ 2>/dev/null
if command -v v4l2-ctl >/dev/null; then
  for d in /dev/video*; do
    caps="$(v4l2-ctl -d "$d" --info 2>/dev/null | grep -A1 'Device Caps' | tail -1)"
    echo "-- $d $(v4l2-ctl -d "$d" --info 2>/dev/null | grep 'Card type')  [$caps]"
    v4l2-ctl -d "$d" --list-formats-ext 2>/dev/null | grep -E "^\s+\[|Size" | head -20
  done
else
  echo "(install v4l-utils for detail: sudo apt install v4l-utils)"; ls /dev/video* 2>/dev/null
fi
echo "   A Logitech Brio usually shows an extra GREY/IR capture device: try it in the"
echo "   Camera tab, since infrared isn't confused by the projector's light."
echo "== floorplay"
systemctl is-active floorplay 2>/dev/null && /opt/floorplay/floorplay -version
