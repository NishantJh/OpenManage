# Bandwidth and flow tracking

Part of the plan · all docs

Pillar 6 design (B0) and the B2 and B3 build status.

Status: B1a to B1c and B2a to B2c built. B3a and B3b built, live since 2026-12-03 behind `liveFlowsUnlocked`. B2d (install nlbwmon from OpenManage) optional, not built. B0 still needs the 24.10 lab run.

Contents:

- [Rules that hold](#rules-that-hold)
- [Sources](#sources)
- [Data and collection](#data-and-collection)
- [Built](#built)
- [Findings](#findings)
- [Open](#open)

## Rules that hold

- Answer "who or what is using the bandwidth, on which AP, and is it normal?" from one place, without a new service.
- Off by default. Per-client data also needs client tracking (stated in UI).
- Per-device totals: operator and above. Flows and destinations: admin only, audited on view.
- MACs hashed and masked. No DNS names or URLs stored. Flows are live only, never stored.
- Never changes offloading or `nf_conntrack_acct` by itself. Users may opt in to "Faster routing" ([offload](offload.md)), with hardware recommendation and trade-offs shown first.
- `nlbwmon` and `nf_conntrack_acct` are explicit per-device changes, never automatic.
- Only devices with a WAN are read for nlbwmon, so cascaded routers are not counted twice.
- Alerts: view only. No unusual-usage alerts.
- Non-goals: per-guest speed limits, QoS or SQM management, deep packet inspection, URL or DNS logging, cloud export.
- Retention: 30 days of hourly rollups. Counter resets handled by delta logic, never negative.
- Collection rides the monitoring loop. One read per device per 5 minutes, bounded. A device with one successful read is polled again after about a minute.

## Sources

| Source | Gives | Needs | Blind spots |
| --- | --- | --- | --- |
| Interface counters (`ubus call network.device status`) | bytes per AP, radio, port, WAN | nothing | no per-client split |
| Wi-Fi station stats (`hostapd get_clients`) | rx and tx per Wi-Fi client | client tracking | wired clients |
| `nlbwmon` on main router | bytes per device and protocol, wired too | opt-in package | offload hides flows |
| `/proc/net/nf_conntrack` | live flows | `nf_conntrack_acct=1` | offloaded flows, large tables |

## Data and collection

- `usage_samples` (interface counters), `usage_client_samples` (client by keyed hash), rollups (5-minute raw 7 days, hourly 30 days). Tables can be dropped without touching existing ones.
- Usage device counters: `usage_device_counters`, `usage_device_hourly` (B2b).
- Wired devices get their own table, not `wifi_clients`. Same keyed hash, so names and hidden flags still join.
- Live connections (B3a): nothing stored, no setting, read on demand.

## Built

- **B1a and B1b and B1c:** per-interface and per-client Wi-Fi bytes, Usage page with device cards, port faceplates, notes stored in `device_port_labels`, uplink label. Wi-Fi interface names show SSID and band.
- **Wired client attribution:** each MAC has one owner. An AP's local port wins over a router port. Connected Wi-Fi clients drop out of wired lists. One list feeds Usage, device page and topology.
- **B2a:** WAN total from the physical port under the virtual WAN (`wanphys`). Virtual `pppoe-wan` skipped.
- **B2b:** `nlbw_totals` read (`nlbw -c json -g mac`) on devices with a WAN. Baselines keep their value when a MAC is missing from one read. `GET /api/usage/devices?hours=24` returns WAN bytes, matched percent and top devices (top 100).
- **B2c:** "Top devices (Internet)" on Usage. One note when nlbwmon is missing: add the package on the main router.
- **B3a:** `connection_table` read-only op (8 s, 256 KiB, at most 400 lines biggest first). Parser drops anything invalid. Private or link-local sources only, grouped by device, 10 s cache, admin only, audited `usage.flows.view`, nothing stored. Accounting off shows counts only. Route behind `liveFlowsUnlocked`.
- **B3b:** Live connections card (admin only, hidden unless enabled). One "Show now" button, no polling. States: idle, reading, error, unavailable, empty, accounting off. Caption: "Bytes since each connection opened, not speed."

Decisions (owner, 2026-11-05): per-client Wi-Fi and wired per-device usage both needed; the Usage page is not done until both exist. 30-day hourly retention. View-only alerts.

Install of nlbwmon is a device write and is left as optional B2d: typed admin operation with the fixed package name, confirm dialog, audit, owner's OK.

## Findings

- With software offload on, the virtual `pppoe-wan` counter lost almost all traffic (9 MB vs 496 MB). The physical port under it (`eth0`) and nlbwmon still saw it. So WAN totals come from the physical port. Offload does not hide traffic from nlbwmon. The offload warning applies to interface counters on virtual devices.
- Main router (NanoPi R5S, 25.12.6): nlbwmon matched 103 % with offload off, and about 100 % of `eth0` with offload on.
- AX23 (AP, 25.12.6): per-interface counters work. No nlbwmon. Wi-Fi uplink bytes need per-client hostapd counters.
- Lab router (25.12 snapshot): nlbwmon columns confirmed. `rx_bytes` is download.
- AX23 has no `bridge` command. Sysfs `brforward` matches `brctl showmacs`.

## Open

- B0 on 24.10: no 24.10 device yet. Format of `nlbw` JSON and `nf_conntrack` assumed same as 25.12.
- Real-router checks (hour total within 2 % of `eth0`; wired PC and phone named; 1 GB download raises down; matched share 90 to 100 %) are in the roadmap test list.
- nlbwmon skips flows to private ranges, so matched share must be tested with an Internet download, not a LAN host.
- Hardware offload: no test device yet. The UI only warns; numbers unverified.
- VLAN-tagged WAN under PPPoE (`lower_*` walk) not run on a device.
- Lab must confirm `nf_conntrack` fields on 24.10 and 25.12, and that ten reads in a row leave router CPU and memory unchanged (cache holds).
