# Bandwidth and flow tracking

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Design (B0) and the B2/B3 build plan.

Contents:

- [Bandwidth and flow tracking: design (B0)](#bandwidth-and-flow-tracking-design-b0)
- [Bandwidth B2 and B3: build plan](#bandwidth-b2-and-b3-build-plan)
- [Design notes: 6. Bandwidth and flow tracking](#design-notes-6-bandwidth-and-flow-tracking)


## Bandwidth and flow tracking: design (B0)

Pillar 6, plan Section 13. Status: B1a-B1c are built; B2 and B3 remain. B0 still needs the 24.10 lab run. Build plan for B2 and B3 (slices, touch points, done-when): [bandwidth-b2-b3.md](#bandwidth-b2-and-b3-build-plan); where it differs from the notes below, it wins.

### Goal

Answer "who or what is using the bandwidth, on which AP, and is it normal?" from one place, without a new agent or service.

### Sources, cheapest first

| Source | Gives | Needs | Blind spots |
|---|---|---|---|
| Interface counters (`ubus call network.device status`) | bytes/packets per AP, radio, port, WAN | nothing | no per-client split |
| Wi-Fi station stats (`hostapd get_clients`, already polled for client tracking) | rx/tx bytes per client per AP | client tracking on | wired clients; traffic between clients of one AP is seen only there |
| `nlbwmon` on the main router | bytes per device and protocol, wired too | opt-in package install | hardware offloading hides flows from conntrack-based tools |
| `/proc/net/nf_conntrack` | live flows (src, dst, port, bytes if accounting is on) | `nf_conntrack_acct=1` | offloaded flows; large tables |

### Offloading and accuracy

Flow offloading (software or hardware) moves traffic past conntrack and nlbwmon. B0 must measure, on 24.10 and 25.12: with offload on, how much do per-device totals miss compared with the WAN counter? OpenManage then shows the attributed share ("94% of WAN traffic attributed") and says when offloading is on. It never turns offloading off by itself; that is a user-started change through the Section 3 workflow, with the cost (lower routing speed) stated.

### Data model (additive migrations)

- `usage_samples(device_id, iface, ts, rx_bytes, tx_bytes)`: raw 5-minute counter reads. Counter resets (reboot) handled by delta logic, never negative.
- `usage_client_samples(device_id, client_key, ts, rx_bytes, tx_bytes)`: `client_key` is the existing keyed hash of the MAC, same masking as the floor plan.
- Rollups: 5-minute raw kept 7 days, hourly kept 30 days. A pruner reuses the existing retention job pattern.
- Rollback: tables can be dropped; no existing table changes.

### Collection

- Reuses the monitoring poll loop; no new daemon. One SSH/rpcd read per device per 5 minutes, bounded timeout, skipped when the device is unhealthy.
- Whole feature off by default. Per-client data additionally requires client tracking (stated in the UI when it is off).
- `nlbwmon` and `nf_conntrack_acct` are explicit per-device installs/changes, never automatic.

### Privacy and access

- Per-device totals: operator and above. Destinations and flows: admin only, audited on view.
- MACs hashed and masked as elsewhere; no DNS names or URLs stored; flows are read live and never stored (changed 2026-11-11, see the build plan).
- Export and deletion: "delete usage data" button for admins (audited).

### UI (Usage page, new)

1. Overview: WAN throughput chart, attributed share, top 5 devices, per-AP bars.
2. Device detail: 24 h / 7 d / 30 d, protocol split (when nlbwmon is present).
3. Flows (admin): top talkers now.
4. Honest empty states: "collecting data", "offloading hides X%", "install nlbwmon for wired devices".

### Phases

- **B0 (this doc plus measurement probe):** confirm counters and offload behaviour on 24.10 and 25.12 in the lab and on the AX23/main router; record results here. Exit: numbers for attributed share with offload on and off.
- **B1a (built 2026-11-09):** per-interface counters (hourly rollups only, no 5-minute raw table), `GET/DELETE /api/usage`, opt-in setting. **B1b/B1c (built 2026-11-10):** per-client Wi-Fi bytes and the Usage page, with device IPs and sortable tables.
- **B1c UI pass (built 2026-11-10):** the by-port view is device cards with a boxed port faceplate (live LED, clients and totals) and a table toggle. Wi-Fi interfaces use the SSID and band from the device's wireless status (`HomeWiFi · 5 GHz`) instead of `phy0-ap0`. A per-device Wiring card stores an optional physical port count (0 = auto, readable ports only) and the uplink target (auto/router/switch with an optional switch name and port), so APs behind a switch are not mislabelled as router uplinks. Names in Top Wi-Fi devices link to `/floor-plan?device=<hashed client ID>`: that device's dot turns orange, and a device that is not on the plan gets an explanatory note instead of silence. Access-point names stay plain text.
- **B1c port tiles (built 2026-11-10):** an Ethernet port is a tile with the `EthernetPort` icon and its port number (`lan2` -> `2`), so the name line can carry the note. An AP's uplink is not a second tile: the readable row for the uplink port (or its bridge) is labelled `UPLINK` and shows the far end, and a stand-in tile appears only when no row represents it. The device page shows the same bay and lets an administrator click an Ethernet port to edit its note in place; notes are `device_port_labels`, the value already shown under Network -> Devices and ports and used by Usage, so the two pages stay in sync. Only role labels (`WAN`, `UPLINK`) and the SSID are printed; plain Ethernet tiles rely on the icon, the port number and the note. Bridge and virtual interfaces are never drawn as physical ports. Saving wiring on the device page refetches its port card, and the Usage query reads `device_port_labels` directly, so a note saved on either page appears on the other without a second source of truth.
- **Wired client attribution (built 2026-11-11):** the bridge FDB on an uplink port learns every address behind the router, so it cannot say which devices are plugged into the AP. `fillPortClients` now (a) skips port clients on an AP's recorded uplink port (`device_uplinks.local_port`) and skips all AP port clients when no uplink port is recorded, (b) assigns each MAC to one owner only: an AP's local port wins over a router port, so a device wired to an AP is not repeated on the router, and (c) drops connected Wi-Fi clients from wired lists entirely, because a router learns them on the port facing their AP. Routers and switches keep direct per-port attribution for devices no other enrolled device owns. The Usage port tiles and the device page's Connected clients use this one list. The Network topology graph also uses it: each device shows its connected Wi-Fi clients plus these wired clients, and a device behind an unmanaged switch still appears on the port that reaches the switch.
- **B1 (whole):** per-AP/radio counters and per-client Wi-Fi bytes, rollups, Usage overview.
- **B2:** WAN total from the physical port (found but not yet built), nlbwmon per-device totals incl. wired, matched share. Slices B2a-B2d in the build plan.
- **B3:** live connections from the connection table (admin, view-only, nothing stored, no alerts). Slices B3a-B3b.

### B0 measurement

Probe: `scripts/bandwidth-b0-probe.sh` (read-only; no UCI writes, installs or restarts).

```
ssh root@DEVICE 'WINDOW=120 sh -s' < scripts/bandwidth-b0-probe.sh
```

Start a large download on a client during the window. It prints OS release, offload flags, `nf_conntrack_acct`, whether `nlbw` exists, per-interface byte deltas, WAN bytes and (if nlbwmon is installed) `attributed_percent`. Run it twice per device, offload off then on (the user changes offload, not the probe), on the main router, the AX23, and the 24.10 and 25.12 lab images. The lab container shares the host kernel, so only real devices answer the offload question.

Tested so far: the script against stubbed `ubus`/`uci`/`nlbw` (deltas and share math correct). Unverified: `nlbw -c json -g mac` column names on a real device; the probe prints `na` rather than guessing.

#### Results

Finding: with software offload on, the virtual `pppoe-wan` counter loses almost all traffic (9 MB vs 496 MB); the physical port under it (`eth0`) and nlbwmon still see it. So OpenManage must read WAN totals from the physical port (`ubus` `device`, not `l3_device`), and only a per-client or per-device split needs nlbwmon. Offload does not hide traffic from nlbwmon here; the offload warning applies to interface-based counters on virtual devices.

| Device / OpenWrt | Offload | WAN bytes | Attributed % |
|---|---|---|---|
| NanoPi R5S main router, 25.12.6 (2026-11-09) | off | pppoe-wan 887 MB (physical eth0 919 MB) | nlbwmon 921 MB, 103% |
| same router | software on | pppoe-wan only 9 MB (virtual device misses offloaded flows); physical eth0 496 MB | nlbwmon 499 MB, about 100% of eth0 |
| AX23 (AP, 25.12.6) | off | no WAN; per-interface counters work: eth0, br-lan, lan4, phy0-ap0, phy0-ap1, phy1-ap0 | n/a (no nlbwmon); little client traffic in window, ap rx stayed 0 so Wi-Fi uplink bytes need the per-client hostapd counters (B1b) |
| 24.10 lab | | pending | pending |

### Decisions (Nishant, 2026-11-05)

1. Per-client Wi-Fi usage and wired per-device usage (nlbwmon) are both needed for a real picture. B1 and B2 stay separate PRs, but the Usage page is not called done until both exist.
2. Retention: 30 days of hourly rollups is fine.
3. Alerts: view-only. No unusual-usage alerts; B3 drops the alert item.

### Non-goals

Per-guest speed limits, QoS/SQM management, deep packet inspection, URL or DNS logging, any cloud export.

## Bandwidth B2 and B3: build plan

Pillar 6, plan Section 13. Parent design: [bandwidth-design.md](#bandwidth-and-flow-tracking-design-b0). This is the handoff for the build threads: six small PRs, each with touch points and a done-when. Line numbers are from main at `e646400` (2026-11-11); re-check before editing.

### What exists

- `usage.go`: op `interface_counters` (`:39`), parser (`:72`), delta rule `counterDelta` (`:94`), store `applyUsage` (`:173`), poll `pollUsage` (`:248`), prune (`:296`), `GET /api/usage` (`:341`), `DELETE /api/usage` (`:402`).
- `usage_clients.go`: Wi-Fi client bytes from hostapd, keyed by `clientKey` (`wifi_clients.go:255`); MAC to IP joined in memory (`:120-125`).
- `usage_ports.go`: in-memory per-device cache pattern (`portClients`, `main.go:49`).
- `web/src/components/Usage.tsx`: sections Tracking (`:197`), Internet traffic (`:202`), By device and port (`:209`), Top Wi-Fi devices (`:226`).

### Gap found: WAN is still read from the virtual device

B0 found that with software offload on, `pppoe-wan` misses almost all traffic and the physical port under it does not. The code was not changed: `usage.go:40` still reads `l3_device`, so on the main router the "Internet traffic" chart reads `pppoe-wan`. `eth0` is stored too, but only as a plain port. B2 needs a correct WAN total for the matched share, so this is fixed first (B2a).

### Decisions in this plan

1. **No install button in B2.** nlbwmon is already on the main router. OpenManage detects it and reads it; when it is missing the page says how to add it (LuCI Software, or the device's package set `official_packages`, `package_sets.go:29`, so it survives a flash). A one-click install is a device write and is left as optional B2d.
2. **Only devices with a WAN are read for nlbwmon.** One router in a home; reading two cascaded routers would count a device twice.
3. **New tables, not `wifi_clients`.** Wired devices have no Wi-Fi row, and adding them there would put them on the map and other Wi-Fi lists. Rows use the same keyed MAC hash, so names and the hidden flag still join. No MAC is stored, only the masked hint.
4. **Flows are live only, nothing stored.** This replaces "keep 7 days" in the parent design: no table, no retention, less private data. History can be added later if wanted.
5. **OpenManage never changes offload or `nf_conntrack_acct`.** It reports what it finds.

### B2a: WAN from the physical port (backend, no migration)

- Op (`usage.go:39-45`): also print `wanphys NAME` and `offload SW HW`.
  - `wanphys`: start from `ubus call network.interface.wan status` field `device`, then follow `/sys/class/net/NAME/lower_*` down while the lower device has exactly one `upper_*` (so a port shared with the LAN is never picked).
  - `offload`: `uci -q get firewall.@defaults[0].flow_offloading` and `flow_offloading_hw`, `0` when unset.
- `parseUsage` (`:72`): return `wanphys` and the two flags; validate with `usageIfaceName` (`:54`).
- `pollUsage` (`:265-279`): when `wanphys` is set and differs from `wan`, the physical port is the WAN: pass it to `dropConduits`, `applyUsage` and `deleteVirtualUsage` in place of `wan`, so the virtual device is skipped like other virtual interfaces (`:61`). Otherwise behave as today.
- Keep the offload flags in memory per device (same pattern as `portClients`) and add `offload_software`, `offload_hardware` to `usageView` (`:333`).
- `Usage.tsx:202`: replace the fixed "With hardware offload on, counters may read low" with that note only when `offload_hardware` is true.
- Tests: extend `TestParseUsage` and `TestParseUsageSkipsVirtualInterfaces` (`usage_test.go:24`, `:64`) with a PPPoE fixture (`wan pppoe-wan`, `wanphys eth0`); `TestUsageOperationIsReadOnly` (`:12`) must still pass.

Done when: unit tests pass; on the main router with software offload on, the Internet traffic total for an hour matches `eth0` (not `pppoe-wan`) within 2%; an AP (no WAN) is unchanged.

History note: `eth0` hourly rows already exist on the main router, so the chart keeps its past data; old `pppoe-wan` rows are deleted by `deleteVirtualUsage` (`:205`).

### B2b: nlbwmon per-device totals (backend)

- New op `nlbw_totals` (read-only, `readOperation`, 8 s, output limit 256 KiB): `command -v nlbw >/dev/null || exit 0; nlbw -c json -g mac`. Run in the same SSH session as the counters (`usage.go:260-261`), only when the device printed a `wan` line.
- New file `usage_devices.go`:
  - Parser: JSON `{"columns":[...],"data":[[...]]}`; find `mac`, `rx_bytes`, `tx_bytes` by column name (as the probe does); skip `00:00:00:00:00:00`, bad MACs and rows past 1024. Down = `rx_bytes`, up = `tx_bytes` (to be confirmed on the device, see done-when).
  - Store: same shape as `applyClientUsage` (`usage_clients.go:24`), reusing `counterDelta`. First read sets the baseline. Do not delete baselines of MACs that are missing from one read: nlbwmon empties its table at each accounting period, and `counterDelta` already treats a lower value as a reset.
  - In memory per device: `nlbwmon found: yes/no`.
- Migration (next free number, additive, restart-safe; rollback = drop both tables):
  - `usage_device_counters(device_id UUID REFERENCES devices ON DELETE CASCADE, client_key BYTEA, down_bytes BIGINT, up_bytes BIGINT, read_at TIMESTAMPTZ, PRIMARY KEY(device_id, client_key))`
  - `usage_device_hourly(client_key BYTEA, hour TIMESTAMPTZ, mac_hint TEXT, down_bytes BIGINT, up_bytes BIGINT, PRIMARY KEY(client_key, hour))` plus an index on `hour`.
- `GET /api/usage/devices?hours=24` (operator and admin, same `hours` rule as `usage.go:345-353`):
  `{enabled, available, hours, wan_bytes, matched_percent, devices:[{id, name, mac_hint, ip, wifi, down_bytes, up_bytes}]}`.
  - `available`: nlbwmon was found on a device with a WAN.
  - Name: `wifi_clients` label, then DHCP name (LEFT JOIN on `client_key`), then the in-memory lease names hashed the way `usage_clients.go:120-125` hashes IPs. Hidden clients left out. `wifi` is true when a `wifi_clients` row exists. Top 100.
  - `wan_bytes`: sum of `usage_hourly` rows whose counter `is_wan`, same window. `matched_percent` = device bytes / WAN bytes, capped at 100, absent when WAN bytes are 0.
- Add both tables to `pruneUsage` (`usage.go:299-302`) and `clearUsage` (`:413-422`). Route in `main.go:444-446`. Document in `docs/api.md:229-231`.
- Tests: parser (real output saved under `testdata/`, plus reordered columns, zero MAC, garbage); DB test like `TestUsageStoreAndAPI` (`usage_test.go:88`) for baseline, delta, reset, prune, clear, role check.

Done when: tests pass; on the main router a wired PC and a phone both appear with names; a 1 GB download on the wired PC raises its **down** by about 1 GB within two polls; `matched_percent` is 90 to 100 with software offload on; a device without nlbwmon returns `available:false` and no error.

### B2c: Usage page (UI, small)

- `Usage.tsx`: one new section "Top devices (Internet)" between By device and port (`:209`) and Top Wi-Fi devices (`:226`), same sortable table as the Wi-Fi one (`:235`): Device, IP, Down, Up, Total, with a small "Wi-Fi" or "Wired" tag. One line under Internet traffic (`:202`): "96% of Internet traffic matched to devices".
- When `available` is false: one plain note, "To see wired devices too, add the nlbwmon package on the main router", no table.
- Change the Top Wi-Fi devices help text to say it includes traffic inside the home, which is why its numbers can be higher.
- `web/src/types.ts:163-166` new types; `web/src/demo.ts:123` demo data.
- Another person is rebuilding the UI: add the section only, no layout or style changes.

Done when: `npm run build` passes; demo mode shows the section and the note state; screenshots at 1440 and 390 wide in the PR.

### B2d (optional, only if asked): install nlbwmon from OpenManage

A typed admin op with the fixed package name from the official signed feed (`apk add nlbwmon` / `opkg install nlbwmon`), confirm dialog, audited, per device. It is a device write: needs the owner's OK and a review. Not needed for his network.

### B3a: live connections (backend, no migration)

- New op `connection_table` (read-only, 8 s, 256 KiB): one `awk` over `/proc/net/nf_conntrack` that prints at most 400 lines `flow PROTO SRC DST DPORT UP DOWN OFFLOAD`, biggest first. `SRC`, `DST`, `DPORT` and `UP` come from the first (original) tuple, `DOWN` is the `bytes=` of the reply tuple, `OFFLOAD` is 1 when the line has `[OFFLOAD]` or `[HW_OFFLOAD]`. Also print `acct 0|1` from `/proc/sys/net/netfilter/nf_conntrack_acct` and `total N` (line count). If the file is missing print `missing`.
- New file `usage_flows.go`:
  - Parser: validate IPs with `net.ParseIP`, protocol against `tcp|udp|icmp|icmpv6`, port 0 to 65535; drop anything else.
  - Keep flows whose source is a private or link-local address (a home device started it). Group by source IP; map IP to device name through the in-memory `clientIPs` and lease names (`main.go:55`); unknown IPs keep the IP as the name.
  - `GET /api/usage/flows` (admin only): picks the device whose counter `is_wan`; reads once; answer cached in memory for 10 s so repeated clicks do not hit the router; writes audit event `usage.flows.view` (`insertAuditEvent`, `main.go:891`).
  - Answer: `{available, accounting, total_connections, read_at, devices:[{name, ip, connections, up_bytes, down_bytes, top:[{dst, port, proto, service, up_bytes, down_bytes, offloaded}]}]}`, 50 devices at most, 10 `top` rows each. `service` from a small fixed port map (443 HTTPS, 53 DNS, 123 time, 22 SSH, and so on). No DNS lookups, so nothing leaks to a resolver.
  - `accounting:false` (no byte counts because `nf_conntrack_acct` is 0): return connection counts only. nlbwmon turns accounting on, so B2 users have bytes.
- Nothing is stored. No setting: the read happens only when an admin asks.
- Tests: parser with saved lines (TCP, UDP, IPv6, offloaded, no `bytes=` fields, garbage); handler role and cache test; op read-only test like `usage_test.go:12`.

Done when: tests pass; on the main router the answer lists the test PC with its open connections and a running download as the top row; an operator gets 403; the audit log has the view; the router's CPU and memory are unchanged after ten reads in a row (the 10 s cache holds).

### B3b: Live connections card (UI, admin only)

- `Usage.tsx`, last section: "Live connections" with one button "Show now". Result is one row per device ("Laptop: 42 connections, 1.2 GB so far"); click a row for its top 10 destinations (address, service, bytes). Bytes are totals since each connection opened, not speed; say so in one line.
- States: not available (no router with Internet port, or file missing), no byte counts ("install nlbwmon for sizes"), reading, error.
- `types.ts`, `demo.ts` as in B2c.

Done when: build passes; demo mode works; operator does not see the card; screenshots in the PR.

### Order and review

B2a, B2b, B2c, then B3a, B3b. One PR each, Sonnet. All ops are read-only, so none needs the device-write review; B2b carries a migration (review per AGENTS.md). Real-router checks are read-only and can run in a live test thread after each backend PR.

### Not checked yet (confirm during build)

- nlbwmon direction: that `rx_bytes` is download for the home device.
- Hardware offload: no test device has it. The UI only warns; numbers are unverified.
- VLAN-tagged WAN (`eth0.35` under PPPoE): the `lower_*` walk is by design, not run on a device.
- OpenWrt 24.10: `nlbw` JSON and `/proc/net/nf_conntrack` format assumed the same as 25.12 (B0 on 24.10 is still open).

## Design notes: 6. Bandwidth and flow tracking

- **Per AP and radio:** interface byte counters, no package.
- **Per Wi-Fi client per AP:** byte counts from the client-tracking poll; accurate regardless of router offloading.
- **Per device, wired too:** `nlbwmon` on the main router (opt-in install), totals per device and protocol.
- **Flows:** periodic reads of the connection table. NetFlow-style recording later.
- **Accuracy:** hardware (and maybe software) offloading hides traffic from connection counters. OpenManage detects offloading, compares per-device totals with the WAN counter, and shows the attributed share (for example "94%"). Traffic between two clients of one AP is seen by that AP only.
- **Storage:** 5-minute and hourly rollups in PostgreSQL, 30 days. **Privacy:** off by default; destinations admin-only; MACs hashed and masked.
- Phases: B0 design (check counters with offloading on 24.10 and 25.12), B1 per-AP and per-client, B2 per-device with nlbwmon, B3 flows.
