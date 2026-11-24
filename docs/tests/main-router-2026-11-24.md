# Main router day, 2026-11-24

Target: NanoPi R5S "HomeRouter" 192.168.1.1, OpenWrt 25.12.6 (live home network, PPPoE WAN). Test app: Docker instance on the test VM (192.168.1.149, loopback port 8081), current main (`cebeca23`), never production. Status: **Phase 1 and Phase 2 done (owner approved W0-W4 at 13:52 UTC). B2b 1 GB step run later the same day: passed (see Results).**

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

All on the router 192.168.1.1, test app from main `cebeca23`, 2026-11-24. Router config files compared with the pre-test copy after every phase: `network dhcp firewall wireless system sqm nlbwmon` identical, `uci changes` empty, WAN ping fine throughout. No client dropped, no SSID or password touched, switches untouched.

| Test | Result | Label |
| ---- | ------ | ----- |
| Backup first | app backup (66 files, 20 KB) and own `sysupgrade -b` plus config tar kept on the VM | done |
| Enrol (W0/W1) | host key pinned (fingerprint confirmed by owner), key login ok, health check and snapshot ok, role set router + DHCP host | Proven on device |
| B2a WAN total | app counts `eth0` (physical), `pppoe-wan` skipped. Between two polls 5 min apart: router rx delta 392 279 915 B, app 392 312 983 B (0.008 %); tx 49 966 024 vs 49 981 419 (0.03 %). Within 2 % | Proven on device |
| B2b per device | `/api/usage/devices`: wired hosts named, `matched_percent` 100 at idle. 1 GiB download from `proof.ovh.net` on wired homepc (192.168.1.10), app on main `cebeca23`, same poll window: homepc down app 1,172,303,089 B vs R5S nlbwmon 1,172,303,089 B (100.00 %); up 42,614,318 vs 42,614,318 (100.00 %); WAN total app 1,316,052,539 vs sysfs 1,316,120,016 (0.005 %); `matched_percent` 98 under load; homepc top device. Test key (W0) added then removed, VM images pruned. Compare windows must match the 5 min poll | Proven on device |
| IPAM read | 81 addresses, 1 subnet 192.168.1.0/24 pool .190-.229, 10 `fixed_ip_in_pool` notes, queue 27 items (16 no-name, 10 in-pool, 1 pool). Nothing applied from the queue | Proven on device |
| IPAM A1 reservation | preview (no warnings, no client impact), apply "verified over a new connection, and confirmed", host count 65 to 66; undo (a remove preview, then apply) back to 65, section gone | Proven on device |
| VLAN 4.9 step 3 plan Guest | VLAN 20, 192.168.20.0/24; router-only plan adds `br-guest` bridge (no port moved), interface, DHCP, firewall zone and rules; does not touch `lan` or `br-lan` | Proven on device |
| VLAN V4 router apply | apply: `applied, verified over a fresh connection, and confirmed`; undo; apply again; undo. After the last undo no guest sections remain, configs identical to backup. No guest clients, so no end-to-end guest traffic | Proven on device (router side only) |
| VLAN steps 2, 4, 5, 7-10 | discovery not read (Refresh on a router with no AX23; topology ports empty), path test needs switch and AP, SSID needs Wi-Fi. Switch recipe above | Not run |
| I3b, I5 Auto, stale rule, pool apply | left off on purpose | Not run |

Findings:

- Usage tracking is off by default and the first hourly rows appear only after about 5-6 min (second poll). Fine, but the Usage page shows nothing until then.
- Guest DNS rule opens port 53 on the router. Fine (owner, 2026-11-24): the DNS server on 53 hands internal names to dnsmasq on 54. Not a defect.
- Undo for a DHCP reservation returns a new remove preview that must be applied; a plain `{}` undo does not remove it by itself. Matches the docs, but the first try with an `admin_password` body got a generic "invalid request".
- The router has two older `openmanage` keys in `authorized_keys` (not mine, left alone).

Cleanup done: test key line removed from the router (login with it now refused), Docker stack `omday` and its volumes removed, test image removed. Pulled `postgres:17-alpine` was already on the VM and stays. VM scratchpad holds the throwaway env and backups.

## Next

- AX23 + switch + phone for VLAN steps 4-10 (owner's call on the switch recipe).
