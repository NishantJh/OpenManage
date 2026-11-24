# Main router day, 2026-11-24

Target: NanoPi R5S "HomeRouter" 192.168.1.1, OpenWrt 25.12.6 (live home network, PPPoE WAN). Test app: Docker instance on the test VM (192.168.1.149, loopback port 8081), current main (`cebeca23`), never production. Status: **Phase 1 (read-only) done; Phase 2 (writes) not started, waiting for approval.**

## Phase 1: read-only facts

All reads over SSH with the host key checked (fingerprint confirmed by the owner on the router). Nothing was written to the router.

| Fact | Value |
| ---- | ----- |
| Board / OS | FriendlyElec NanoPi R5S, OpenWrt 25.12.6 r33311, kernel 6.12.112, aarch64 |
| LAN | `br-lan` = eth1 + eth2, `192.168.1.1/24`, bridge `vlan_filtering 0`, DSA (no `swconfig`) |
| WAN | `eth0` PPPoE (`pppoe-wan`), IPv6 off, MTU 1492, SQM on (ifb4pppoe-wan) |
| DHCP | pool 190 + 40, 12 h, 65 `host` reservations, dnsmasq on port 54 (AdGuard Home in front), 39 leases |
| Wi-Fi | both radios and the `Hall` SSID **disabled** (router is wired only) |
| Offload | no flowtable in nft ruleset; `firewall.defaults` offload flags unset |
| Packages | `nlbwmon` running (`nlbw -c json -g mac` works), `usteer`, `sqm`, `vnstat` |
| Reachable | switch 192.168.1.2 and 192.168.1.230 answer ping (not touched) |
| Space | overlay 64 MB free, 2.6 GB RAM free |
| Extra | static route 192.168.2.0/24 via 192.168.1.214 (kept as is) |

`bridge` is not installed on the router, so the app must not rely on it there (the Connections probe falls back to sysfs; check on first poll).

Test instance: image built from main, `omday-app-1` + `omday-db-1`, healthz 200, generated throwaway admin password and encryption key kept only in the session scratchpad.

## Phase 2: planned steps

Order: backup, enrol, then B2 (reads), IPAM, then VLAN. Stop at the first unexpected result.

### Writes needing approval

| # | Where | Write | Undo |
| - | ----- | ----- | ---- |
| W0 | Router `/etc/dropbear/authorized_keys` | add one new test-only public key (made on the VM, comment `openmanage-test`) so the test app can enrol with a key | delete that one line |
| W1 | Test DB only | enrol router (pinned host key), backups, polls, usage rows | `docker compose down -v` |
| W2 | Router `/tmp` | OpenManage backup runs `sysupgrade -b` into `/tmp` and removes it; plus my read-only `uci export` copies kept on the VM | file removed after read |
| W3 | Router dhcp | IPAM A1: one hand-made reservation for a fake MAC (`02:...`) at an unused address outside the pool (192.168.1.250), preview, apply, undo | undo button or `uci delete`, then dnsmasq reload; no client can move |
| W4 | Router network/dhcp/firewall | VLAN V4 router-only: VLAN 20 `br-lan.20` guest interface `192.168.20.1/24`, DHCP pool, firewall zone and rules; app-side 60 s auto-rollback, then Undo, apply again, Undo | Undo in the app, plus `uci rollback`-style baseline snapshot and the pre-test backup |

Not done on purpose: any write to the Horaco switches (.2, .230), any SSID or password change, RADIUS, I3b/I5 Auto/stale-rule opt-ins, pool suggestion apply, client disconnects.

W4 caveat: with `vlan_filtering 0` on `br-lan`, adding `br-lan.20` may switch the bridge to VLAN filtering and touch LAN ports (brief LAN blip risk). Read the preview diff first. If it changes `lan` or the bridge VLAN setting, I stop and ask.

### Test steps (from the docs)

**B2a/B2b** (bandwidth.md, roadmap 4.6; reads only): after enrol, Usage page. (a) B2a: hourly WAN total counts `eth0` (not `pppoe-wan`), compare with `cat /sys/class/net/eth0/statistics/rx_bytes` deltas over the same hour, within 2 %. (b) B2b: `GET /api/usage/devices?hours=24` returns `enabled`, `available`, named wired and Wi-Fi clients, `matched_percent` 90-100 with a ~1 GB download on a wired PC (needs the owner to run the download).

**IPAM** (roadmap 4.3, addresses.md): read-only first: addresses list, "Check my addresses" queue, DHCP cleanup check (reports only). Then W3 only.

**VLAN 4.9** (roadmap 4.9): steps 1 (preconditions) and 2 (discovery, nothing written) and 3 (plan Guest, preview only) are safe. Step 6 (router apply) is W4. Steps 4, 5, 7-10 need the switch, the AX23 and a phone: **untested recipe only**, switch not touched.

Untested switch recipe (SST-WTG4E2S rules from roadmap 4.9, do not run today): on the switch, VLAN 20 tagged on the router port and the AP port, VLAN 1 untagged/PVID on both, Hybrid mode never Trunk, keep the management port, save; then the path test (V3), then restore the ports.

### Rollback plan

1. Before any write: full `sysupgrade -b` from the OpenManage backup button and `uci export` (network, dhcp, firewall, wireless, system) copied to the VM scratchpad.
2. Every app apply has the 60 s device-side auto-rollback and an Undo button.
3. Manual fallback over SSH from the VM: restore the copied `/etc/config/{network,dhcp,firewall}` files and `reload_config`; delete the test key line.
4. Cleanup: `docker compose -p omday down -v`, remove `openmanage:mainday` and `postgres:17-alpine` if pulled for this run, delete scratchpad env.

## Results

Not run yet.
