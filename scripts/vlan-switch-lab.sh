#!/usr/bin/env bash
set -Eeuo pipefail

# VLAN tagging through managed switches, checked step by step on real OpenWrt userland.
# Needs only docker (privileged containers) and a host kernel with bridge VLAN filtering
# and 802.1Q. Nothing here touches real devices or switches.
#
# Topology (192.168.1.0/24, each "cable" is its own Docker network):
#
#   router .1 --p1[ sw1 .2 ]p2-- apa .3        path A: router - switch - AP
#                  |    |p3-- pc .50           the admin's PC; this port is never changed
#                  |p4
#                  +---p1[ sw2 .230 ]p2-- ap1 .4   path B: router - switch - switch - AP
#
# sw1 and sw2 model a web-managed switch with per-port Access/Trunk modes, a Native VLAN
# and a Trunk VLAN list (Horaco and similar). The model is strict: a Trunk port carries
# only the VLANs in its list, and its native VLAN is untagged only when it is in the list.
# The step order below is the order docs/vlan-switch-setup.md gives the user. After every
# step the PC must still reach every management address, and the new VLAN must come up
# exactly when the last link of a path is set.
image="${OPENWRT_IMAGE:-openwrt/rootfs:x86-64-25.12.6}"
vid="${VLAN_LAB_ID:-20}"
p="omvsw-${GITHUB_RUN_ID:-local}-$$"
nodes=(router sw1 sw2 apa ap1 pc)
# cable name, subnet octet, the two ends as node:port
cables=("rs 1 router:p1 sw1:p1" "sa 2 sw1:p2 apa:p1" "sp 3 sw1:p3 pc:p1" "ss 4 sw1:p4 sw2:p1" "sb 5 sw2:p2 ap1:p1")
declare -A addr=([router]=192.168.1.1 [sw1]=192.168.1.2 [sw2]=192.168.1.230 [apa]=192.168.1.3 [ap1]=192.168.1.4 [pc]=192.168.1.50)
declare -A test_ip=([router]=169.254.255.1 [apa]=169.254.255.2 [ap1]=169.254.255.3)
declare -A ifname mode
pass=0

fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { pass=$((pass + 1)); echo "PASS: $*"; }
x() { docker exec "$p-$1" sh -c "$2"; }
cleanup() {
  status=$?
  [[ "${VLAN_LAB_KEEP:-0}" == 1 ]] && exit "$status"
  for n in "${nodes[@]}"; do docker rm -f "$p-$n" >/dev/null 2>&1 || true; done
  for c in "${cables[@]}"; do docker network rm "$p-${c%% *}" >/dev/null 2>&1 || true; done
  exit "$status"
}
trap cleanup EXIT
# A killed run leaves containers and the fixed cable subnets behind; clear this lab's own names.
docker ps -aq --filter "label=com.openmanage.vlan-lab=true" | xargs -r docker rm -f >/dev/null
docker network ls -q --filter "label=com.openmanage.vlan-lab=true" | xargs -r docker network rm >/dev/null

echo "Starting ${#nodes[@]} OpenWrt containers ($image) ..."
for c in "${cables[@]}"; do
  read -r name octet _ <<<"$c"
  docker network create --label com.openmanage.vlan-lab=true --internal --subnet "10.250.$octet.0/29" "$p-$name" >/dev/null
done
for n in "${nodes[@]}"; do
  created=0
  for c in "${cables[@]}"; do
    read -r name _ end1 end2 <<<"$c"
    [[ "${end1%%:*}" == "$n" || "${end2%%:*}" == "$n" ]] || continue
    if [[ "$created" == 0 ]]; then
      docker create --label com.openmanage.vlan-lab=true --name "$p-$n" --privileged --network "$p-$name" "$image" /sbin/init >/dev/null
      created=1
    else
      docker network connect "$p-$name" "$p-$n"
    fi
  done
  docker start "$p-$n" >/dev/null
done
for n in "${nodes[@]}"; do
  for attempt in $(seq 1 60); do
    x "$n" 'ubus call network.interface.lan status >/dev/null 2>&1' && break
    [[ "$attempt" == 60 ]] && fail "$n did not start netifd"
    sleep 1
  done
done
# Docker does not promise interface order, so find each cable's interface by its MAC.
for c in "${cables[@]}"; do
  read -r name _ end1 end2 <<<"$c"
  for end in "$end1" "$end2"; do
    n="${end%%:*}"
    mac="$(docker inspect -f "{{(index .NetworkSettings.Networks \"$p-$name\").MacAddress}}" "$p-$n")"
    ifname[$end]="$(x "$n" "grep -il '$mac' /sys/class/net/eth*/address | cut -d/ -f5")"
    [[ -n "${ifname[$end]}" ]] || fail "could not find the interface of $end"
  done
done

ports_of() { for k in "${!ifname[@]}"; do [[ "$k" == "$1:"* ]] && echo "${ifname[$k]}"; done | sort; }

# base_config NODE: a default OpenWrt LAN (bridge br-lan over every port, no VLANs).
base_config() {
  # Real OpenWrt devices do not pass bridged frames through the firewall (no br_netfilter),
  # and only the lab's own addresses may exist: no WAN client and no DHCP server.
  local n="$1" cmd="for f in /proc/sys/net/bridge/bridge-nf-call-*; do echo 0 > \$f; done 2>/dev/null;"
  cmd+=" /etc/init.d/dnsmasq stop >/dev/null 2>&1; /etc/init.d/odhcpd stop >/dev/null 2>&1;"
  cmd+=" uci -q delete network.wan; uci -q delete network.wan6; uci -q delete network.@device[0]; uci set network.brlan=device; uci set network.brlan.name=br-lan; uci set network.brlan.type=bridge;"
  for port in $(ports_of "$n"); do cmd+=" uci add_list network.brlan.ports=$port;"; done
  cmd+=" uci set network.lan.device=br-lan; uci -q delete network.lan.ipaddr; uci add_list network.lan.ipaddr=${addr[$n]}/24;"
  cmd+=" uci -q delete network.lan.ip6assign; uci commit network; /etc/init.d/network reload"
  x "$n" "$cmd"
}

# device_vlan NODE SHAPE TRUNK: what an OpenWrt device gets for the path test.
#   fixed: VLAN 1 untagged/PVID on every port, test VLAN tagged on TRUNK, and lan moved to
#          br-lan.1 so the device's own address stays in VLAN 1.
#   bare:  the same, but lan left on br-lan (the shape that cut management, kept as a check).
device_vlan() {
  local n="$1" shape="$2" trunk="${ifname[$1:$3]}" cmd=""
  cmd+="uci set network.omv_vlan1=bridge-vlan; uci set network.omv_vlan1.device=br-lan; uci set network.omv_vlan1.vlan=1;"
  cmd+=" uci -q delete network.omv_vlan1.ports;"
  for port in $(ports_of "$n"); do cmd+=" uci add_list network.omv_vlan1.ports='$port:u*';"; done
  cmd+=" uci set network.omv_vlan=bridge-vlan; uci set network.omv_vlan.device=br-lan; uci set network.omv_vlan.vlan=$vid;"
  cmd+=" uci -q delete network.omv_vlan.ports; uci add_list network.omv_vlan.ports='$trunk:t';"
  cmd+=" uci set network.omvtest=interface; uci set network.omvtest.proto=static; uci set network.omvtest.device=br-lan.$vid;"
  cmd+=" uci set network.omvtest.ipaddr=${test_ip[$n]}; uci set network.omvtest.netmask=255.255.255.248;"
  cmd+=" uci set firewall.omvtest_zone=zone; uci set firewall.omvtest_zone.name=omvtest; uci set firewall.omvtest_zone.input=ACCEPT;"
  cmd+=" uci set firewall.omvtest_zone.output=ACCEPT; uci set firewall.omvtest_zone.forward=REJECT; uci set firewall.omvtest_zone.network=omvtest;"
  if [[ "$shape" == fixed ]]; then cmd+=" uci set network.lan.device=br-lan.1;"; else cmd+=" uci set network.lan.device=br-lan;"; fi
  cmd+=" uci commit; /etc/init.d/network reload; /etc/init.d/firewall reload >/dev/null 2>&1 || true"
  x "$n" "$cmd"
}

# switch_apply SW: writes the modelled port modes of one switch.
# mode[sw:pN] is "access PVID" or "trunk NATIVE LIST" (LIST is comma separated).
switch_apply() {
  local sw="$1" cmd="" v key port m native list
  declare -A members=()
  for key in "${!mode[@]}"; do
    [[ "$key" == "$sw:"* ]] || continue
    port="${ifname[$key]}"
    read -r m native list <<<"${mode[$key]}"
    if [[ "$m" == access ]]; then
      members[$native]+=" $port:u*"
    else
      for v in ${list//,/ }; do
        if [[ "$v" == "$native" ]]; then members[$v]+=" $port:u*"; else members[$v]+=" $port:t"; fi
      done
    fi
  done
  [[ -n "${members[1]:-}" ]] || members[1]=""
  cmd="while uci -q delete network.@bridge-vlan[0]; do :; done;"
  for v in "${!members[@]}"; do
    cmd+=" uci set network.v$v=bridge-vlan; uci set network.v$v.device=br-lan; uci set network.v$v.vlan=$v;"
    for port in ${members[$v]}; do cmd+=" uci add_list network.v$v.ports='$port';"; done
  done
  # The switch's own web/management address lives in VLAN 1, like the real one.
  cmd+=" uci set network.lan.device=br-lan.1; uci commit network; /etc/init.d/network reload"
  x "$sw" "$cmd"
}

reaches() { x "$1" "ping -c 2 -W 1 $2 >/dev/null 2>&1 || ping -c 2 -W 1 $2 >/dev/null 2>&1"; }
settle() { sleep "${VLAN_LAB_SETTLE:-4}"; }

# expect LABEL MGMT A B: MGMT lists the nodes the PC must reach (others must be lost when
# prefixed with !), A and B say whether the test VLAN must work on each path (yes/no).
expect() {
  local label="$1" mgmt="$2" a="$3" b="$4" n want
  settle
  for n in $mgmt; do
    want=yes; [[ "$n" == !* ]] && { want=no; n="${n#!}"; }
    if reaches pc "${addr[$n]}"; then got=yes; else got=no; fi
    [[ "$got" == "$want" ]] || fail "$label: PC reaches $n = $got, expected $want"
  done
  for pair in "apa:$a" "ap1:$b"; do
    n="${pair%%:*}"; want="${pair##*:}"
    [[ "$want" == skip ]] && continue
    if reaches router "${test_ip[$n]}"; then got=yes; else got=no; fi
    [[ "$got" == "$want" ]] || fail "$label: VLAN $vid router to $n = $got, expected $want"
  done
  ok "$label"
}
all="router sw1 sw2 apa ap1"

echo "Configuring a plain LAN (every switch port Access VLAN 1) ..."
for n in router apa ap1 pc; do base_config "$n"; done
for sw in sw1 sw2; do
  base_config "$sw"
  for port in p1 p2 p3 p4; do [[ -n "${ifname[$sw:$port]:-}" ]] && mode[$sw:$port]="access 1"; done
  switch_apply "$sw"
done
expect "baseline: plain LAN, PC reaches every device" "$all" skip skip

echo "== OpenWrt side =="
device_vlan apa bare p1
expect "bridge-vlan with lan left on br-lan cuts that device's own address (the Phase 4 failure)" "router sw1 sw2 !apa ap1" skip skip
device_vlan apa fixed p1
device_vlan ap1 fixed p1
device_vlan router fixed p1
expect "bridge-vlan with lan on br-lan.1 keeps management; VLAN $vid blocked by Access ports" "$all" no no

echo "== Path A: router - sw1 - AP =="
mode[sw1:p2]="trunk 1 1,$vid"; switch_apply sw1
expect "A1 sw1 port to the AP: Trunk, native 1, list 1,$vid" "$all" no no
mode[sw1:p1]="trunk 1 1,$vid"; switch_apply sw1
expect "A2 sw1 port to the router: Trunk, native 1, list 1,$vid; VLAN $vid now reaches the AP" "$all" yes no

echo "== Path B: router - sw1 - sw2 - AP1 =="
mode[sw2:p2]="trunk 1 1,$vid"; switch_apply sw2
expect "B1 sw2 port to AP1: Trunk, native 1, list 1,$vid" "$all" yes no
mode[sw2:p1]="trunk 1 1,$vid"; switch_apply sw2
expect "B2 sw2 port to sw1: Trunk, native 1, list 1,$vid" "$all" yes no
mode[sw1:p4]="trunk 1 1,$vid"; switch_apply sw1
expect "B3 sw1 port to sw2: Trunk, native 1, list 1,$vid; VLAN $vid now reaches AP1" "$all" yes yes

echo "== Mistakes the checks must catch, and their recovery =="
mode[sw1:p4]="access 1"; switch_apply sw1
expect "one hop left on Access: VLAN $vid fails behind it only, management stays" "$all" yes no
mode[sw1:p4]="trunk 1 1,$vid"; switch_apply sw1
expect "recovery: hop set back to Trunk" "$all" yes yes
mode[sw1:p1]="trunk 1 $vid"; switch_apply sw1
expect "Trunk list without VLAN 1 on the router port: router lost, switch still reachable from the PC" "!router sw1 sw2 apa ap1" skip skip
mode[sw1:p1]="trunk 1 1,$vid"; switch_apply sw1
expect "recovery: VLAN 1 back in the list" "$all" yes yes
mode[sw2:p1]="trunk $vid 1,$vid"; switch_apply sw2
expect "native VLAN set to $vid on the sw2 uplink: sw2 lost, the rest of sw1 stays" "router sw1 !sw2 apa" yes skip
mode[sw2:p1]="trunk 1 1,$vid"; switch_apply sw2
expect "recovery (on a real switch: power-cycle before saving)" "$all" yes yes

echo "== Undo, reverse order =="
for key in sw1:p4 sw2:p1 sw2:p2 sw1:p1 sw1:p2; do mode[$key]="access 1"; switch_apply "${key%%:*}"; done
expect "every port back to Access VLAN 1: management stays, VLAN $vid gone" "$all" no no

echo "All $pass VLAN switch lab checks passed."
