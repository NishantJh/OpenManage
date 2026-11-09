#!/bin/sh
# Pillar 6, phase B0: read-only probe of what a device can report about traffic.
# Run on a device: ssh root@DEVICE 'sh -s' < scripts/bandwidth-b0-probe.sh
# Optional env on the device: WINDOW=60 (seconds), generate traffic during the window.
# Changes nothing: no UCI writes, no installs, no service restarts.
# Prints key=value lines; paste them into docs/bandwidth-design.md (Results).
WINDOW="${WINDOW:-60}"

kv() { printf '%s=%s\n' "$1" "$2"; }
num() { case "$1" in ''|*[!0-9]*) echo 0 ;; *) echo "$1" ;; esac; }
# jsonfilter ships with OpenWrt; ubus replies are JSON.
dev_stat() { # dev field
  num "$(ubus call network.device status "{\"name\":\"$1\"}" 2>/dev/null | jsonfilter -e "@.statistics.$2" 2>/dev/null)"
}

kv release "$(. /etc/openwrt_release 2>/dev/null && echo "$DISTRIB_RELEASE")"
kv board "$(ubus call system board 2>/dev/null | jsonfilter -e '@.board_name' 2>/dev/null)"
kv kernel "$(uname -r)"

sw="$(uci -q get firewall.@defaults[0].flow_offloading)"
hw="$(uci -q get firewall.@defaults[0].flow_offloading_hw)"
kv offload_software "${sw:-0}"
kv offload_hardware "${hw:-0}"
kv conntrack_acct "$(cat /proc/sys/net/netfilter/nf_conntrack_acct 2>/dev/null || echo na)"
kv nlbwmon_installed "$(command -v nlbw >/dev/null 2>&1 && echo 1 || echo 0)"

wan="$(ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.l3_device' 2>/dev/null)"
kv wan_device "${wan:-none}"
# l3_device can be a virtual device (pppoe-wan); offloaded traffic bypasses it.
# "device" is the physical port underneath and still counts offloaded bytes.
phys="$(ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.device' 2>/dev/null)"
kv wan_physical_device "${phys:-none}"
if [ -z "$wan" ]; then
  kv note "no WAN interface (access point?): per-interface counters only"
  wan=""
fi

devs="$wan $(ls /sys/class/net 2>/dev/null | grep -vx "${wan:-.}")"
devs="$(echo $devs)"
case " $devs " in *" $phys "*) ;; *) [ -n "$phys" ] && devs="$devs $phys" ;; esac
snap() { for d in $devs; do printf '%s %s %s\n' "$d" "$(dev_stat "$d" rx_bytes)" "$(dev_stat "$d" tx_bytes)"; done; }

nlbw_total() { # sum rx+tx bytes over all rows, by column name
  command -v nlbw >/dev/null 2>&1 || { echo na; return; }
  nlbw -c json -g mac 2>/dev/null | awk '
    BEGIN { RS = "\0" }
    { s = $0
      if (!match(s, /"columns": *\[[^]]*\]/)) { print "na"; exit }
      cols = substr(s, RSTART, RLENGTH); n = split(cols, c, ","); rx = tx = 0
      for (i = 1; i <= n; i++) { if (c[i] ~ /"rx_bytes"/) rx = i; if (c[i] ~ /"tx_bytes"/) tx = i }
      if (!rx || !tx) { print "na"; exit }
      if (!match(s, /"data": *\[.*\]/)) { print 0; exit }
      d = substr(s, RSTART, RLENGTH); gsub(/"data": *\[/, "", d)
      m = split(d, rows, /\],? *\[?/); t = 0
      for (j = 1; j <= m; j++) { k = split(rows[j], f, ","); if (k >= tx) { gsub(/[^0-9]/, "", f[rx]); gsub(/[^0-9]/, "", f[tx]); t += f[rx] + f[tx] } }
      print t }'
}

s0="$(snap)"; n0="$(nlbw_total)"
sleep "$WINDOW"
s1="$(snap)"; n1="$(nlbw_total)"

kv window_seconds "$WINDOW"
echo "$s1" | while read -r d rx1 tx1; do
  line="$(echo "$s0" | grep "^$d ")"; rx0="$(echo "$line" | cut -d' ' -f2)"; tx0="$(echo "$line" | cut -d' ' -f3)"
  rxd=$(( $(num "$rx1") - $(num "$rx0") )); txd=$(( $(num "$tx1") - $(num "$tx0") ))
  [ "$rxd" -lt 0 ] && rxd=0; [ "$txd" -lt 0 ] && txd=0
  kv "delta.$d" "rx=$rxd tx=$txd"
done

if [ -n "$wan" ]; then
  w0="$(echo "$s0" | grep "^$wan ")"; w1="$(echo "$s1" | grep "^$wan ")"
  wan_bytes=$(( $(num "$(echo "$w1" | cut -d' ' -f2)") - $(num "$(echo "$w0" | cut -d' ' -f2)") + $(num "$(echo "$w1" | cut -d' ' -f3)") - $(num "$(echo "$w0" | cut -d' ' -f3)") ))
  kv wan_bytes "$wan_bytes"
  if [ -n "$phys" ]; then
    p0="$(echo "$s0" | grep "^$phys ")"; p1="$(echo "$s1" | grep "^$phys ")"
    wan_bytes=$(( $(num "$(echo "$p1" | cut -d' ' -f2)") - $(num "$(echo "$p0" | cut -d' ' -f2)") + $(num "$(echo "$p1" | cut -d' ' -f3)") - $(num "$(echo "$p0" | cut -d' ' -f3)") ))
    kv wan_physical_bytes "$wan_bytes"
  fi
  if [ "$n0" != na ] && [ "$n1" != na ]; then
    nl=$(( n1 - n0 )); kv nlbwmon_bytes "$nl"
    [ "$wan_bytes" -gt 0 ] && kv attributed_percent "$(( nl * 100 / wan_bytes ))"
  else
    kv nlbwmon_bytes na
  fi
fi
