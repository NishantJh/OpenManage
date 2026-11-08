#!/bin/sh
# Root-owned, fixed-purpose network setup for OpenManage's disposable QEMU test.
# This helper deliberately accepts no interface, address, command, or firewall arguments.
set -eu

PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH

RUNNER_USER=runner
TAP=om-vmtap
# Private range (enrollment only accepts private IPs), unused on the home LAN (192.168.1.0/24).
HOST_CIDR=10.254.77.1/24
NET_CIDR=10.254.77.0/24
STATE_FILE=/run/openmanage-vm-net.ip_forward

fail() {
  echo "openmanage-vm-net: $*" >&2
  exit 1
}

[ "$(id -u)" -eq 0 ] || fail "must be invoked through sudo"
[ "\${SUDO_USER:-}" = "$RUNNER_USER" ] || fail "only the '$RUNNER_USER' runner account may invoke this helper"
[ "$#" -eq 1 ] || fail "usage: openmanage-vm-net {setup|cleanup}"

cleanup() {
  # Remove in reverse insertion order. The INPUT accept permits replies to host-initiated
  # probes (ssh-keyscan/SSH); new connections from the guest to host services are dropped.
  iptables -D INPUT -i "$TAP" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT 2>/dev/null || true
  iptables -D INPUT -i "$TAP" -j DROP 2>/dev/null || true
  iptables -D FORWARD -i "$TAP" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT 2>/dev/null || true
  iptables -D FORWARD -i "$TAP" -j DROP 2>/dev/null || true
  iptables -D FORWARD -o "$TAP" -j ACCEPT 2>/dev/null || true
  iptables -t nat -D POSTROUTING -o "$TAP" -j MASQUERADE 2>/dev/null || true
  ip link del "$TAP" 2>/dev/null || true

  if [ -f "$STATE_FILE" ]; then
    previous="$(cat "$STATE_FILE")"
    case "$previous" in
      0|1) sysctl -q -w "net.ipv4.ip_forward=$previous" >/dev/null || true ;;
      *) echo "openmanage-vm-net: invalid saved forwarding state; leaving it unchanged" >&2 ;;
    esac
    rm -f "$STATE_FILE"
  fi
}

case "$1" in
  setup)
    [ ! -e "$STATE_FILE" ] || fail "stale state exists; run cleanup first"
    if ip link show "$TAP" >/dev/null 2>&1; then
      fail "reserved interface $TAP already exists; refusing to modify it"
    fi

    # Refuse if anything (Docker network, VPN, LAN) already routes this subnet.
    # "table all" covers policy-routing tables; "match" finds equal or wider routes (e.g. a /16 VPN), "root" finds narrower ones; only the main table's default route (no "table" suffix) is expected.
    if { ip -4 route show table all match "$NET_CIDR"; ip -4 route show table all root "$NET_CIDR"; } | awk '!/^default / || / table /{f=1} END{exit !f}'; then
      fail "subnet $HOST_CIDR is already in use on this host; refusing to set up"
    fi

    previous="$(sysctl -n net.ipv4.ip_forward)"
    case "$previous" in 0|1) ;; *) fail "unexpected IPv4 forwarding value: $previous" ;; esac
    printf '%s\n' "$previous" > "$STATE_FILE"
    trap cleanup EXIT

    ip tuntap add dev "$TAP" mode tap user "$RUNNER_USER"
    # The VM uses IPv4 only. Disable IPv6 on the host TAP as well so link-local
    # addressing cannot bypass the IPv4 INPUT/FORWARD isolation rules.
    sysctl -q -w "net.ipv6.conf.$TAP.disable_ipv6=1" >/dev/null
    ip addr add "$HOST_CIDR" dev "$TAP"
    ip link set "$TAP" up
    sysctl -q -w net.ipv4.ip_forward=1 >/dev/null

    # The guest may answer host-initiated SSH probes, but cannot initiate connections
    # to services on the runner host itself.
    iptables -I INPUT -i "$TAP" -j DROP
    iptables -I INPUT -i "$TAP" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT

    # The guest may only answer connections started from the host/containers; it cannot initiate to the LAN.
    # Insert the DROP first, then the ACCEPT above it, so replies pass and anything else from the guest is dropped
    # even when the host's FORWARD policy or later rules would accept it.
    iptables -I FORWARD -i "$TAP" -j DROP
    iptables -I FORWARD -i "$TAP" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
    iptables -I FORWARD -o "$TAP" -j ACCEPT
    iptables -t nat -I POSTROUTING -o "$TAP" -j MASQUERADE

    trap - EXIT
    echo "openmanage-vm-net: QEMU test network is ready"
    ;;
  cleanup)
    cleanup
    echo "openmanage-vm-net: QEMU test network cleaned up"
    ;;
  *)
    fail "usage: openmanage-vm-net {setup|cleanup}"
    ;;
esac
