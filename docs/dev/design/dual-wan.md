# Dual WAN

Plan for a second internet connection on a router: failover (default) or load balance. Built on the OpenWrt `mwan3` package. LuCI parity: Network > Load Balancing. Status: D1, D3, D4 built 2026-12-12 (D5 lab UI run: install, apply, auto-start, failover, balance and Expert passed 2026-12-12 in Docker; rerun after fixes pending). D2 (live link status, carrier and USB detection) planned. User page when built: `docs/features/dual-wan.md`. Plan section: [plan.md 29](../../../plan.md).

## Sources

- OpenWrt `mwan3` package (openwrt/packages `net/mwan3`, 2.12.x) and its default `/etc/config/mwan3`. The wiki page "mwan3" and forum threads give the same practice: one `interface` section per WAN with `track_ip` entries, `member` (metric + weight), `policy`, then a `rule` that uses the policy.
- Practice we follow: three or more `track_ip` hosts, `reliability` of 2, so one lost ping never marks a link down. `interval 5`, `down 3`, `up 3`, `count 1`, `timeout 2`. Each WAN interface has its own unique `network` metric. The default rule points at one policy. Sticky `https` rule stays so TLS sessions keep one exit while balancing.
- Known trap from the forum: failover that only works when the cable is unplugged means `track_ip` is unset or unreachable through that link. We always set trackers and read back the status.
- D1 (Docker lab, OpenWrt 25.12.6 fw4, 2026-12-12): works. `apk add mwan3` gives mwan3 2.12.0-r3 and about 159 packages (13.5 MiB), backend `iptables-nft` next to fw4. Failover, return and 50/50 balance passed. A `CONNMARK is not supported` warning prints on install and status but the rules work. Not yet proven: real hardware (flow offload), IPv6, DHCP wan2, DSA port move.

## Rules

- Typed operations and catalog sections only. No raw `mwan3` or `ip` command from the browser.
- `mwan3` is an extra package. OpenManage asks before installing it. Install reuses `settings-packages/install` (fixed list, administrator types the device name, audited). Never installs `luci-app-mwan3`.
- Needed `mwan3` dependencies come from the same signed index. No single-package upgrade rule applies: if the install needs a newer base package, say "update firmware first".
- Never change the path OpenManage uses to reach the device. A WAN or port that carries the management address cannot be moved or removed. Policy routing never touches traffic to the device itself.
- A port that is plugged in and carries LAN clients is shown with that warning. Moving it needs the reconnect tick (already enforced server side). Nothing is moved on its own.
- Writes follow preview, backup, apply, 60 s rollback, read-back, undo.
- SSIDs, passwords, clients: untouched.
- Existing `/etc/config/mwan3` that differs from the stock file (user-made) is never overwritten. The page shows "Managed by hand" and offers only the catalog editor under Fine-tune.

## Detect (read-only, stored)

One read per device writes typed facts to the store, bucket `network / wan candidate` and `network / wan link`. Consumers read only the store. "Check now" refreshes from the device.

| Fact | Source on device | Notes |
|---|---|---|
| WAN-like interfaces | `network` config (proto dhcp, pppoe, static with gateway; firewall zone `wan`) and `ubus call network.interface dump` | Names are read, never assumed (`wan`, `wan2`, `wanb`, ...). A second one that already exists is used as is |
| Free ports | `network.device` bridge ports and `/sys/class/net/*/carrier` | A DSA port in `br-lan` with no carrier is a safe candidate. One with carrier shows "in use" |
| USB tether or modem | `/sys/class/net/*/device` driver `cdc_ether`, `rndis_host`, `ipheth`, `cdc_ncm` | Offered as proto dhcp. QMI, MBIM, ModemManager need other packages: listed as "not supported yet" |
| Wi-Fi uplink | Out of scope v1 | |
| mwan3 | package installed, `/etc/config/mwan3` stock or edited | Chooses card state |
| Link health | `ubus call mwan3 status` | Per interface: online, offline, tracking, since when. Volatile |

Router only: shown when the device is a router (marked, or has a `wan` interface or masquerading zone), same rule as UPnP and WireGuard.

## What gets written

Network (new second WAN when none exists): move chosen port out of `br-lan` into a new `wan2` interface (proto dhcp by default; the card also offers PPPoE: it asks for the username and queues it; the password is never typed there, the card tells the user to set it in Device secrets after apply; static in Expert), add to the `wan` firewall zone `network` list, set unique metrics (`wan` 10, `wan2` 20 only if unset).

mwan3. Member, policy and rule sections are prefixed `om_`. Interface sections must be named exactly like the netifd interface (`wan`, `wan2`); an `om_` name leaves mwan3 "disabled". So we mark our interface sections with `option om_managed '1'`:

- `interface`: one per WAN, trackers default `1.1.1.1`, `9.9.9.9`, `8.8.8.8` (editable in Fine-tune), IPv4. IPv6 follows the WAN family.
- `member`: `om_<if>_m1_w<weight>` (primary or balance) and `om_<if>_m2_w<weight>` (backup).
- `policy`: `om_failover` (primary m1, backup m2) or `om_balanced` (both m1, weights).
- `rule`: repoint `default_rule_v4` and the stock sticky `https` rule to our policy. IPv6 rule untouched in v1. Stock policies and members that point at removed interfaces are removed on our first write only if the file is the stock file, so no `unreachable` leftovers.
- After a port is relinked, `network reload` is needed; the apply step runs it.

Then `mwan3` enable and restart through the existing service control. All edits are catalog sections through the safe change workflow.

## UI

- Path: **Internet > Dual WAN** tab (`/internet?tab=dual-wan`, [task-hubs](task-hubs.md) H2). Also a "Backup internet" chip on the router card on Home when a second WAN is online or when one is offered. Both listed in docs/dev/ui.md.
- Simple: one guided card at a time.
  1. "Add a second internet connection". Shows what was found ("Port 4 is free", "USB phone found"). Pick one.
  2. "How should it work?" Two choices: **Backup only** (default, recommended) or **Use both**.
  3. Package card if `mwan3` is missing (ask, type the device name).
  4. Review changes, apply, then a status card: each connection Online/Offline and which one is in use.
  Plain words: "Connection 1", "Connection 2", with the port or modem name underneath. No `mwan3` words.
- Fine-tune holds: tracking hosts, interval, down/up counts, metric, weights, interface protocol for the new port, rule list (future: send one device out Connection 2, planned), raw status table.
- Status card uses "Check now" which reads live from the device.
- Empty state: no router, no free port, no tether: says what to plug in, no dead buttons.

## Rollback

Safe change workflow 60 s rollback. Undo restores the port to `br-lan`, removes `om_` mwan3 sections, restores the default rule policy, stops mwan3. Package stays installed (removal is a separate typed op, already in Software). A failed automatic change is not retried.

## Data

New store facts `network / wan candidate`, `network / wan link` (volatile). Added to [device-data.md](../device-data.md) when built. No migration if facts fit existing `device_facts` bucket shape; confirm in D2.

## Slices

| Id | Slice | Needs |
|---|---|---|
| D0 | This design + plan line | none |
| D1 | Lab check: `mwan3` on 25.12 fw4 | Done in Docker; real hardware row left for D5 |
| D2 | Detect read + store + candidate API | D1 |
| D3 | Catalog sections (mwan3 interface/member/policy/rule), guards (management path, stock-config check, unique metric), package install entry | D1 |
| D4 | Page: Line flow, Fine-tune fields, status, Home chip | D2, D3 |
| D5 | Lab UI run: failover (unplug), return, balance split, undo | lab, gate `dualWanUnlocked` closed until pass |

## Lab test

Virtual lab only (owner has no second device): Docker OpenWrt rootfs with two uplink networks, static proto (no DHCP in Docker). Failover = `docker network disconnect` of the primary. Hardware items stay open. For a real device: the lab router (LAN 192.168.2.1) reaches the main LAN through its WAN (192.168.1.214). A second WAN needs a second uplink: a spare lab LAN port cabled to the main LAN as `wan2` (DHCP) or a USB tether. The run must not use `lan4` (the uplink to the main LAN) and never touches 192.168.1.1. Failover is tested by unplugging the primary and checking `ubus call mwan3 status` plus a client ping through the router. The management address is reachable over WAN 1, so the run uses the 60 s rollback as the safety net and the device session asks before the first write.

## Built

- Catalog: `settingscatalog/mwan3.go` (interface, member, policy, rule; page `mwan3`). Lists `track_ip` and `use_member` are list options. Section ops allowed in `settings_section_ops.go`; records are `network / multiwan <type>`.
- Guard: `mwan3SectionGuardWithConfig` refuses `lan`, `loopback`, `guest`, interfaces on `br-lan`, and networks belonging only to non-WAN firewall zones.
- Live status (D2): `POST /api/devices/{id}/mwan3-status/check` runs `ubus call mwan3 status` and stores volatile `network / wan link` facts; `GET /api/devices/{id}/mwan3-status` reads the store only. DualWanCard shows per-line Online/Offline badges with a Check now button.
- Stock leftovers: `buildDualWanOps` deletes unused stock sections (`wan6`, `wanb`, `wanb6`, stock policies, `default_rule_v6`) on first write of a stock config, and the catalog lists hide unused stock leftovers.
- Hand-edited detection: `handEdited` flags non-stock interface names as well as stock-named interfaces with customised `track_ip` or `reliability` (when not `om_managed`).
- Install: `mwan3` entry in `device_settings_package.go` (typed device name, audited).
- UI: `InternetBackupPage` + `DeviceSettings focus="internet-backup"`, Simple card `settings/DualWanCard.tsx`, pure plan builder `settings/dualWanModel.ts`. Reads only stored settings: lines are networks in a masquerading zone or named `wan*`; free ports are `br-lan` ports (never the last).
- Route priority: each internet line gets its own `network` metric (primary keeps its own or gets 10, backup primary+10). Two default routes at one metric make netifd drop one and mwan3 marks a line offline (lab D5).
- Switching Backup only to Use both re-uses the same card: only values that differ are edited.
- A "Managed by hand" state when the device has an interface section that is neither stock nor ours.
- No feature gate: like UPnP and WireGuard it is on, lab UI row pending. Our interface sections carry `om_managed 1`.

## Open

- Carrier and USB tether detection (D2 remaining).
- Does `ubus uci apply` restart mwan3 on config change? The lab UI run checks it; if not, the apply adds an `/etc/init.d/mwan3 restart`.
- Whether USB tether detection is worth v1 without a phone in the lab: kept in design, may ship behind "found" only.
