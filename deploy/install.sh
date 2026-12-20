#!/bin/bash
# First-time install of Floor Play on Raspberry Pi OS Lite (32-bit).
# Run from `make install`, or copy this folder to the Pi and:
#   sudo bash install.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
[ "$(id -u)" = 0 ] || { echo "run with sudo"; exit 1; }

echo "== Floor Play install"
grep -q "Raspberry Pi" /proc/device-tree/model 2>/dev/null || { echo "Expected Raspberry Pi OS"; exit 1; }
command -v python3 >/dev/null || { echo "Install python3 first"; exit 1; }
echo "device: $(tr -d '\0' </proc/device-tree/model)"

# --- binary + data ---
install -d -m 755 /opt/floorplay
install -d -m 700 /var/lib/floorplay
BIN="$HERE/floorplay-armv6"
[ -f "$BIN" ] || BIN="$HERE/floorplay"
install -m 755 "$BIN" /opt/floorplay/floorplay.install
/opt/floorplay/floorplay.install -version
systemctl stop floorplay.service 2>/dev/null || true
mv -f /opt/floorplay/floorplay.install /opt/floorplay/floorplay
rm -f /var/lib/floorplay/update-pending.json

# --- service ---
install -m 644 "$HERE/floorplay.service" /etc/systemd/system/floorplay.service

# --- Wi-Fi hotspot fallback (NetworkManager, Bookworm and later) ---
if command -v nmcli >/dev/null; then
  pwfile=/var/lib/floorplay/hotspot-password
  if [ ! -s "$pwfile" ] || grep -qx floorplay "$pwfile"; then
    (umask 077; python3 -c 'import secrets; print(secrets.token_hex(10))' > "$pwfile")
  fi
  chmod 600 "$pwfile"
  install -m 755 "$HERE/floorplay-hotspot.sh" /opt/floorplay/floorplay-hotspot.sh
  install -m 644 "$HERE/floorplay-hotspot.service" /etc/systemd/system/floorplay-hotspot.service
  systemctl enable floorplay-hotspot.service
else
  echo "nmcli not found: skipping hotspot fallback"
fi
install -m 755 "$HERE/probe.sh" /opt/floorplay/probe.sh

# --- display: fixed 720p HDMI even if the projector is off at boot ('D'
# forces the output on), no console cursor/blanking on the projector ---
CMDLINE=/boot/firmware/cmdline.txt
[ -f "$CMDLINE" ] || CMDLINE=/boot/cmdline.txt
if [ -f "$CMDLINE" ]; then
  cp -n "$CMDLINE" "$CMDLINE.floorplay-backup" || true
  line="$(tr -d '\r\n' <"$CMDLINE")"
  line="$(echo "$line" | sed -E 's/ ?vt.global_cursor_default=[^ ]*//; s/ ?consoleblank=[^ ]*//; s/ ?logo\.nologo//')"
  [[ "$line" == *video=HDMI-A-1:* ]] || line+=" video=HDMI-A-1:1280x720@60D"
  echo "$line vt.global_cursor_default=0 consoleblank=0 logo.nologo" >"$CMDLINE"
  echo "cmdline: $(cat "$CMDLINE")"
fi
CONFIG=/boot/firmware/config.txt
[ -f "$CONFIG" ] || CONFIG=/boot/config.txt
if [ -f "$CONFIG" ] && ! grep -q "# floorplay" "$CONFIG"; then
  cat >>"$CONFIG" <<'EOF'

[all]
# floorplay
# no rainbow splash; keep HDMI alive when the projector is switched off
disable_splash=1
hdmi_force_hotplug=1
EOF
fi

# the login prompt would otherwise share tty1 with the projector output
systemctl disable --now getty@tty1.service 2>/dev/null || true

# Wi-Fi power saving makes the control surface laggy on the Zero W
if command -v nmcli >/dev/null; then
  mkdir -p /etc/NetworkManager/conf.d
  printf '[connection]\nwifi.powersave = 2\n' >/etc/NetworkManager/conf.d/floorplay-nopowersave.conf
fi

systemctl daemon-reload
systemctl enable floorplay.service
systemctl restart floorplay.service

# Passwords are generated locally, never printed to the installer log.
if command -v nmcli >/dev/null; then
  systemctl restart floorplay-hotspot.service
  echo '   Hotspot password: sudo cat /var/lib/floorplay/hotspot-password'
fi
for attempt in {1..20}; do
  [ -s /var/lib/floorplay/config.json ] && systemctl is-active --quiet floorplay && break
  sleep 1
done
systemctl is-active --quiet floorplay && [ -s /var/lib/floorplay/config.json ] || {
  echo "Startup failed: journalctl -u floorplay -n 30"; exit 1;
}
echo '   Control login: any username. Read password over SSH:'
echo "   sudo python3 -c 'import json; print(json.load(open(\"/var/lib/floorplay/config.json\"))[\"password\"])'"
IP="$(hostname -I | awk '{print $1}')"
echo
echo "== Done. Control surface: http://$(hostname).local/  (or http://$IP/)"
echo "   A reboot applies the HDMI settings: sudo reboot"
