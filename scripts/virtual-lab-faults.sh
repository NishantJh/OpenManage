#!/usr/bin/env bash
# Break or heal an OpenWrt rootfs container that stands in for a device, then check
# that every OpenManage screen still says what is true. Lab containers only.
#
# Usage: virtual-lab-faults.sh FAULT CONTAINER [IP]
#   offline   drop the network (heal with: online CONTAINER IP)
#   hang      device answers SSH but uci and ubus never return (heal: unhang)
#   nokey     reject the OpenManage key, as after a reset (remove and add the device again)
#   outside   change the first Wi-Fi name outside OpenManage
# Containers from openwrt/rootfs have no internet or DNS unless you give it to them.
set -euo pipefail
fault="${1:?fault}" c="${2:?container}"
x() { docker exec "$c" sh -c "$1"; }
case "$fault" in
  offline) x 'ip link set eth0 down' ;;
  online)  x "ip link set eth0 up; ip addr add ${3:?ip}/16 dev eth0 2>/dev/null || true" ;;
  hang)    x 'for f in /bin/ubus /sbin/uci; do [ -e $f.real ] || { mv $f $f.real; printf "#!/bin/sh\nsleep 600\n" >$f; chmod +x $f; }; done' ;;
  unhang)  x 'for f in /bin/ubus /sbin/uci; do [ ! -e $f.real ] || mv -f $f.real $f; done; killall sleep 2>/dev/null || true' ;;
  nokey)   x ': > /etc/dropbear/authorized_keys' ;;
  outside) x 'uci set wireless.@wifi-iface[0].ssid=ChangedOutside; uci commit wireless' ;;
  *) echo "unknown fault: $fault" >&2; exit 2 ;;
esac
