#!/bin/bash
# If no known Wi-Fi network is reachable, start an access point so the
# control surface is always reachable at http://10.42.0.1/
#   SSID:     floorplay-XXXX (last 4 of the Wi-Fi MAC)
#   password: in /var/lib/floorplay/hotspot-password (random, set during install)
# Every 10 minutes it drops the hotspot briefly to look for known
# networks again (e.g. the venue Wi-Fi came back) when nobody is connected.
set -u
export LC_ALL=C
IF=wlan0
CON=floorplay-hotspot
PWFILE=/var/lib/floorplay/hotspot-password
[ -s "$PWFILE" ] || { echo 'missing hotspot password'; exit 1; }
PW="$(head -n1 "$PWFILE")"
MAC="$(cat /sys/class/net/$IF/address 2>/dev/null | tr -d ':')"
SSID="floorplay-${MAC: -4}"

connected() { nmcli -t -f DEVICE,STATE,CONNECTION dev | grep -q "^$IF:connected:" && ! hotspot_up; }
hotspot_up() { nmcli -t -f NAME con show --active | grep -qx "$CON"; }
idle() {
  local stations
  stations="$(iw dev "$IF" station dump 2>/dev/null)" || return 1
  [[ "$stations" != *Station* ]]
}

start_hotspot() {
  echo "no Wi-Fi: starting hotspot $SSID"
  nmcli con delete "$CON" >/dev/null 2>&1
  nmcli con add type wifi ifname "$IF" con-name "$CON" autoconnect no ssid "$SSID" \
    802-11-wireless.mode ap 802-11-wireless.band bg ipv4.method shared ipv4.addresses 10.42.0.1/24 \
    wifi-sec.key-mgmt wpa-psk wifi-sec.psk "$PW" >/dev/null && nmcli con up "$CON"
}

sleep 45 # give known networks time to connect at boot
while true; do
  if hotspot_up; then
    sleep 600
    if hotspot_up && idle; then
      echo "hotspot idle: retrying known networks"
      nmcli con down "$CON" >/dev/null 2>&1
      sleep 60
      connected || start_hotspot
    fi
  elif ! connected; then
    start_hotspot
    sleep 30
  else
    sleep 30
  fi
done
