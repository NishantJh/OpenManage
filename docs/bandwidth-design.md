# Bandwidth and flow tracking: design (B0)

Pillar 6, plan Section 13. Status: B0 probe built and stub-tested; B1 built 2026-11-09. Device runs for B0 (offload on/off, 24.10 and 25.12) and B2/B3 remain.

## Goal

Answer "who or what is using the bandwidth, on which AP, and is it normal?" from one place, without a new agent or service.

## Sources, cheapest first

| Source | Gives | Needs | Blind spots |
|---|---|---|---|
| Interface counters (`ubus call network.device status`) | bytes/packets per AP, radio, port, WAN | nothing | no per-client split |
| Wi-Fi station stats (`hostapd get_clients`, already polled for client tracking) | rx/tx bytes per client per AP | client tracking on | wired clients; traffic between clients of one AP is seen only there |
| `nlbwmon` on the main router | bytes per device and protocol, wired too | opt-in package install | hardware offloading hides flows from conntrack-based tools |
| `/proc/net/nf_conntrack` | live flows (src, dst, port, bytes if accounting is on) | `nf_conntrack_acct=1` | offloaded flows; large tables |

## Offloading and accuracy

Flow offloading (software or hardware) moves traffic past conntrack and nlbwmon. B0 must measure, on 24.10 and 25.12: with offload on, how much do per-device totals miss compared with the WAN counter? OpenManage then shows the attributed share ("94% of WAN traffic attributed") and says when offloading is on. It never turns offloading off by itself; that is a user-started change through the Section 3 workflow, with the cost (lower routing speed) stated.

## Data model (additive migrations)

- `usage_samples(device_id, iface, ts, rx_bytes, tx_bytes)`: raw 5-minute counter reads. Counter resets (reboot) handled by delta logic, never negative.
- `usage_client_samples(device_id, client_key, ts, rx_bytes, tx_bytes)`: `client_key` is the existing keyed hash of the MAC, same masking as the floor plan.
- Rollups: 5-minute raw kept 7 days, hourly kept 30 days. A pruner reuses the existing retention job pattern.
- Rollback: tables can be dropped; no existing table changes.

## Collection

- Reuses the monitoring poll loop; no new daemon. One SSH/rpcd read per device per 5 minutes, bounded timeout, skipped when the device is unhealthy.
- Whole feature off by default. Per-client data additionally requires client tracking (stated in the UI when it is off).
- `nlbwmon` and `nf_conntrack_acct` are explicit per-device installs/changes, never automatic.

## Privacy and access

- Per-device totals: operator and above. Destinations and flows: admin only, audited on view.
- MACs hashed and masked as elsewhere; no DNS names or URLs stored; flows keep destination IP and port only, 7 days.
- Export and deletion: "delete usage data" button for admins (audited).

## UI (Usage page, new)

1. Overview: WAN throughput chart, attributed share, top 5 devices, per-AP bars.
2. Device detail: 24 h / 7 d / 30 d, protocol split (when nlbwmon is present).
3. Flows (admin): top talkers now.
4. Honest empty states: "collecting data", "offloading hides X%", "install nlbwmon for wired devices".

## Phases

- **B0 (this doc plus measurement probe):** confirm counters and offload behaviour on 24.10 and 25.12 in the lab and on the AX23/main router; record results here. Exit: numbers for attributed share with offload on and off.
- **B1:** per-AP/radio counters and per-client Wi-Fi bytes, rollups, Usage overview.
- **B2:** nlbwmon opt-in install, per-device totals incl. wired, attributed share.
- **B3:** conntrack flows (admin). View-only; no alerts.

## B1 built (2026-11-09)

- **Collection:** reuses the monitoring loop. One fixed read per device per `usage_interval_seconds` (60 to 3600, default 300), three devices at a time: `/sys/class/net/<iface>/statistics/{rx,tx}_bytes` plus hostapd `get_clients` (whose `rx_bytes`/`tx_bytes` are already in the existing client read). No device write, service restart or package install.
- **Storage:** `usage_samples` and `usage_client_samples` keep the raw cumulative counters and the delta since the previous sample, 7 days; `usage_hourly` and `usage_client_hourly` keep the 30-day rollups. The first sample for a counter stores delta 0; a counter reset (reboot, or a client moving AP) stores the new value, never a negative delta. A duplicate timestamp is ignored and does not double-count the rollup.
- **Privacy:** per-client samples exist only when `client_tracking_enabled` is on; they use the existing keyed client hash, and the API joins `wifi_clients` for the masked MAC and the DHCP/label name. Interface totals need no client tracking. No DNS or URL data. The whole feature is off by default.
- **API:** `GET /api/usage?range=24h|7d|30d[&device=<uuid>]` (operator or admin; read-only 403) returns the series, totals, top devices/interfaces/clients, collecting/last-sample times and devices without a sample. `DELETE /api/usage` (admin, audited) deletes samples and rollups.
- **UI:** new Usage section with a range selector, an inline SVG chart, top devices and interfaces, top Wi-Fi clients, honest empty/collecting/off states, and admin controls for the interval, turn-off and delete. Per-device filtering uses the `device` query parameter; a dedicated device page is a later slice.
- **Not done:** B0 device measurements (offload on/off) and the attributed-share card; B2 nlbwmon per-device/wired totals; B3 conntrack flows.

## B0 measurement

Probe: `scripts/bandwidth-b0-probe.sh` (read-only; no UCI writes, installs or restarts).

```
ssh root@DEVICE 'WINDOW=120 sh -s' < scripts/bandwidth-b0-probe.sh
```

Start a large download on a client during the window. It prints OS release, offload flags, `nf_conntrack_acct`, whether `nlbw` exists, per-interface byte deltas, WAN bytes and (if nlbwmon is installed) `attributed_percent`. Run it twice per device, offload off then on (the user changes offload, not the probe), on the main router, the AX23, and the 24.10 and 25.12 lab images. The lab container shares the host kernel, so only real devices answer the offload question.

Tested so far: the script against stubbed `ubus`/`uci`/`nlbw` (deltas and share math correct). Unverified: `nlbw -c json -g mac` column names on a real device; the probe prints `na` rather than guessing.

### Results

| Device / OpenWrt | Offload | WAN bytes | Attributed % |
|---|---|---|---|
| (pending) | | | |

## Decisions (Nishant, 2026-11-05)

1. Per-client Wi-Fi usage and wired per-device usage (nlbwmon) are both needed for a real picture. B1 and B2 stay separate PRs, but the Usage page is not called done until both exist.
2. Retention: 30 days of hourly rollups is fine.
3. Alerts: view-only. No unusual-usage alerts; B3 drops the alert item.

## Non-goals

Per-guest speed limits, QoS/SQM management, deep packet inspection, URL or DNS logging, any cloud export.
