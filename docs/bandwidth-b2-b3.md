# Bandwidth B2 and B3: build plan

Pillar 6, plan Section 13. Parent design: [bandwidth-design.md](bandwidth-design.md). This is the handoff for the build threads: six small PRs, each with touch points and a done-when. Line numbers are from main at `e646400` (2026-11-11); re-check before editing.

## What exists

- `usage.go`: op `interface_counters` (`:39`), parser (`:72`), delta rule `counterDelta` (`:94`), store `applyUsage` (`:173`), poll `pollUsage` (`:248`), prune (`:296`), `GET /api/usage` (`:341`), `DELETE /api/usage` (`:402`).
- `usage_clients.go`: Wi-Fi client bytes from hostapd, keyed by `clientKey` (`wifi_clients.go:255`); MAC to IP joined in memory (`:120-125`).
- `usage_ports.go`: in-memory per-device cache pattern (`portClients`, `main.go:49`).
- `web/src/components/Usage.tsx`: sections Tracking (`:197`), Internet traffic (`:202`), By device and port (`:209`), Top Wi-Fi devices (`:226`).

## Gap found: WAN is still read from the virtual device

B0 found that with software offload on, `pppoe-wan` misses almost all traffic and the physical port under it does not. The code was not changed: `usage.go:40` still reads `l3_device`, so on the main router the "Internet traffic" chart reads `pppoe-wan`. `eth0` is stored too, but only as a plain port. B2 needs a correct WAN total for the matched share, so this is fixed first (B2a).

## Decisions in this plan

1. **No install button in B2.** nlbwmon is already on the main router. OpenManage detects it and reads it; when it is missing the page says how to add it (LuCI Software, or the device's package set `official_packages`, `package_sets.go:29`, so it survives a flash). A one-click install is a device write and is left as optional B2d.
2. **Only devices with a WAN are read for nlbwmon.** One router in a home; reading two cascaded routers would count a device twice.
3. **New tables, not `wifi_clients`.** Wired devices have no Wi-Fi row, and adding them there would put them on the map and other Wi-Fi lists. Rows use the same keyed MAC hash, so names and the hidden flag still join. No MAC is stored, only the masked hint.
4. **Flows are live only, nothing stored.** This replaces "keep 7 days" in the parent design: no table, no retention, less private data. History can be added later if wanted.
5. **OpenManage never changes offload or `nf_conntrack_acct`.** It reports what it finds.

## B2a: WAN from the physical port (backend, no migration)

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

## B2b: nlbwmon per-device totals (backend)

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

## B2c: Usage page (UI, small)

- `Usage.tsx`: one new section "Top devices (Internet)" between By device and port (`:209`) and Top Wi-Fi devices (`:226`), same sortable table as the Wi-Fi one (`:235`): Device, IP, Down, Up, Total, with a small "Wi-Fi" or "Wired" tag. One line under Internet traffic (`:202`): "96% of Internet traffic matched to devices".
- When `available` is false: one plain note, "To see wired devices too, add the nlbwmon package on the main router", no table.
- Change the Top Wi-Fi devices help text to say it includes traffic inside the home, which is why its numbers can be higher.
- `web/src/types.ts:163-166` new types; `web/src/demo.ts:123` demo data.
- Another person is rebuilding the UI: add the section only, no layout or style changes.

Done when: `npm run build` passes; demo mode shows the section and the note state; screenshots at 1440 and 390 wide in the PR.

## B2d (optional, only if asked): install nlbwmon from OpenManage

A typed admin op with the fixed package name from the official signed feed (`apk add nlbwmon` / `opkg install nlbwmon`), confirm dialog, audited, per device. It is a device write: needs the owner's OK and a review. Not needed for his network.

## B3a: live connections (backend, no migration)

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

## B3b: Live connections card (UI, admin only)

- `Usage.tsx`, last section: "Live connections" with one button "Show now". Result is one row per device ("Laptop: 42 connections, 1.2 GB so far"); click a row for its top 10 destinations (address, service, bytes). Bytes are totals since each connection opened, not speed; say so in one line.
- States: not available (no router with Internet port, or file missing), no byte counts ("install nlbwmon for sizes"), reading, error.
- `types.ts`, `demo.ts` as in B2c.

Done when: build passes; demo mode works; operator does not see the card; screenshots in the PR.

## Order and review

B2a, B2b, B2c, then B3a, B3b. One PR each, Sonnet. All ops are read-only, so none needs the device-write review; B2b carries a migration (review per AGENTS.md). Real-router checks are read-only and can run in a live test thread after each backend PR.

## Not checked yet (confirm during build)

- nlbwmon direction: that `rx_bytes` is download for the home device.
- Hardware offload: no test device has it. The UI only warns; numbers are unverified.
- VLAN-tagged WAN (`eth0.35` under PPPoE): the `lower_*` walk is by design, not run on a device.
- OpenWrt 24.10: `nlbw` JSON and `/proc/net/nf_conntrack` format assumed the same as 25.12 (B0 on 24.10 is still open).
