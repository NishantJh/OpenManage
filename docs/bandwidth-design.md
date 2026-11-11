# Bandwidth and flow tracking: design (B0)

Pillar 6, plan Section 13. Status: B1a-B1c are built; B2 and B3 remain. B0 still needs the 24.10 lab run. Build plan for B2 and B3 (slices, touch points, done-when): [bandwidth-b2-b3.md](bandwidth-b2-b3.md); where it differs from the notes below, it wins.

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
- MACs hashed and masked as elsewhere; no DNS names or URLs stored; flows are read live and never stored (changed 2026-11-11, see the build plan).
- Export and deletion: "delete usage data" button for admins (audited).

## UI (Usage page, new)

1. Overview: WAN throughput chart, attributed share, top 5 devices, per-AP bars.
2. Device detail: 24 h / 7 d / 30 d, protocol split (when nlbwmon is present).
3. Flows (admin): top talkers now.
4. Honest empty states: "collecting data", "offloading hides X%", "install nlbwmon for wired devices".

## Phases

- **B0 (this doc plus measurement probe):** confirm counters and offload behaviour on 24.10 and 25.12 in the lab and on the AX23/main router; record results here. Exit: numbers for attributed share with offload on and off.
- **B1a (built 2026-11-09):** per-interface counters (hourly rollups only, no 5-minute raw table), `GET/DELETE /api/usage`, opt-in setting. **B1b/B1c (built 2026-11-10):** per-client Wi-Fi bytes and the Usage page, with device IPs and sortable tables.
- **B1c UI pass (built 2026-11-10):** the by-port view is device cards with a boxed port faceplate (live LED, clients and totals) and a table toggle. Wi-Fi interfaces use the SSID and band from the device's wireless status (`HomeWiFi · 5 GHz`) instead of `phy0-ap0`. A per-device Wiring card stores an optional physical port count (0 = auto, readable ports only) and the uplink target (auto/router/switch with an optional switch name and port), so APs behind a switch are not mislabelled as router uplinks. Names in Top Wi-Fi devices link to `/floor-plan?device=<hashed client ID>`: that device's dot turns orange, and a device that is not on the plan gets an explanatory note instead of silence. Access-point names stay plain text.
- **B1c port tiles (built 2026-11-10):** an Ethernet port is a tile with the `EthernetPort` icon and its port number (`lan2` -> `2`), so the name line can carry the note. An AP's uplink is not a second tile: the readable row for the uplink port (or its bridge) is labelled `UPLINK` and shows the far end, and a stand-in tile appears only when no row represents it. The device page shows the same bay and lets an administrator click an Ethernet port to edit its note in place; notes are `device_port_labels`, the value already shown under Network -> Devices and ports and used by Usage, so the two pages stay in sync. Only role labels (`WAN`, `UPLINK`) and the SSID are printed; plain Ethernet tiles rely on the icon, the port number and the note. Bridge and virtual interfaces are never drawn as physical ports. Saving wiring on the device page refetches its port card, and the Usage query reads `device_port_labels` directly, so a note saved on either page appears on the other without a second source of truth.
- **Wired client attribution (built 2026-11-11):** the bridge FDB on an uplink port learns every address behind the router, so it cannot say which devices are plugged into the AP. `fillPortClients` now (a) skips port clients on an AP's recorded uplink port (`device_uplinks.local_port`) and skips all AP port clients when no uplink port is recorded, (b) assigns each MAC to one owner only: an AP's local port wins over a router port, so a device wired to an AP is not repeated on the router, and (c) drops connected Wi-Fi clients from wired lists entirely, because a router learns them on the port facing their AP. Routers and switches keep direct per-port attribution for devices no other enrolled device owns. The Usage port tiles and the device page's Connected clients use this one list. The Network topology graph also uses it: each device shows its connected Wi-Fi clients plus these wired clients, and a device behind an unmanaged switch still appears on the port that reaches the switch.
- **B1 (whole):** per-AP/radio counters and per-client Wi-Fi bytes, rollups, Usage overview.
- **B2:** WAN total from the physical port (found but not yet built), nlbwmon per-device totals incl. wired, matched share. Slices B2a-B2d in the build plan.
- **B3:** live connections from the connection table (admin, view-only, nothing stored, no alerts). Slices B3a-B3b.

## B0 measurement

Probe: `scripts/bandwidth-b0-probe.sh` (read-only; no UCI writes, installs or restarts).

```
ssh root@DEVICE 'WINDOW=120 sh -s' < scripts/bandwidth-b0-probe.sh
```

Start a large download on a client during the window. It prints OS release, offload flags, `nf_conntrack_acct`, whether `nlbw` exists, per-interface byte deltas, WAN bytes and (if nlbwmon is installed) `attributed_percent`. Run it twice per device, offload off then on (the user changes offload, not the probe), on the main router, the AX23, and the 24.10 and 25.12 lab images. The lab container shares the host kernel, so only real devices answer the offload question.

Tested so far: the script against stubbed `ubus`/`uci`/`nlbw` (deltas and share math correct). Unverified: `nlbw -c json -g mac` column names on a real device; the probe prints `na` rather than guessing.

### Results

Finding: with software offload on, the virtual `pppoe-wan` counter loses almost all traffic (9 MB vs 496 MB); the physical port under it (`eth0`) and nlbwmon still see it. So OpenManage must read WAN totals from the physical port (`ubus` `device`, not `l3_device`), and only a per-client or per-device split needs nlbwmon. Offload does not hide traffic from nlbwmon here; the offload warning applies to interface-based counters on virtual devices.

| Device / OpenWrt | Offload | WAN bytes | Attributed % |
|---|---|---|---|
| NanoPi R5S main router, 25.12.6 (2026-11-09) | off | pppoe-wan 887 MB (physical eth0 919 MB) | nlbwmon 921 MB, 103% |
| same router | software on | pppoe-wan only 9 MB (virtual device misses offloaded flows); physical eth0 496 MB | nlbwmon 499 MB, about 100% of eth0 |
| AX23 (AP, 25.12.6) | off | no WAN; per-interface counters work: eth0, br-lan, lan4, phy0-ap0, phy0-ap1, phy1-ap0 | n/a (no nlbwmon); little client traffic in window, ap rx stayed 0 so Wi-Fi uplink bytes need the per-client hostapd counters (B1b) |
| 24.10 lab | | pending | pending |

## Decisions (Nishant, 2026-11-05)

1. Per-client Wi-Fi usage and wired per-device usage (nlbwmon) are both needed for a real picture. B1 and B2 stay separate PRs, but the Usage page is not called done until both exist.
2. Retention: 30 days of hourly rollups is fine.
3. Alerts: view-only. No unusual-usage alerts; B3 drops the alert item.

## Non-goals

Per-guest speed limits, QoS/SQM management, deep packet inspection, URL or DNS logging, any cloud export.
