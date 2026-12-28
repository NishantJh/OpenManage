# Bandwidth and flow tracking

Usage collection, per-device totals, WAN totals, live connections and the rules for flow data. User page: ../../features/usage.md. Faster routing (flow offload): [offload.md](offload.md).

## Rules

- Answer "who or what is using the bandwidth, on which AP, and is it normal?" from one place, without a new service.
- Off by default. Per-client data also needs client tracking, and the UI says so.
- Per-device totals: operator and above. Flows and destinations: admin only, audited on view.
- MACs are hashed and masked. No DNS names or URLs are stored. Flows are live only and never stored.
- Never changes offloading or `nf_conntrack_acct` by itself. Faster routing is an opt-in user change through the Section 3 workflow, with the cost shown first.
- `nlbwmon` and `nf_conntrack_acct` are explicit per-device changes, never automatic.
- Only devices with a WAN are read for `nlbwmon`, so cascaded routers are not counted twice.
- Alerts are view only. No unusual-usage alerts.
- Non-goals: per-guest speed limits, QoS or SQM management, deep packet inspection, URL or DNS logging, cloud export.
- Retention: 30 days of hourly rollups. Counter resets are handled by delta logic and never go negative.
- Collection rides the monitoring loop. One read per device per 5 minutes, bounded.
- Code: `cmd/openmanage/usage*.go`, `live_flows_gate.go`.

## How it works

### Sources

| Source | Gives | Needs | Blind spots |
| --- | --- | --- | --- |
| Interface counters (`ubus call network.device status`; rx/tx are the device's own view, so the API swaps them on every non-WAN port except a port set as the device's uplink: rx there = client upload) | Bytes per AP, radio, port, WAN | Nothing | No per-client split |
| Wi-Fi station stats (`hostapd get_clients`) | rx and tx per Wi-Fi client | Client tracking | Wired clients |
| `nlbwmon` on the main router | Bytes per device and protocol, wired too | Opt-in package | Offload hides flows |
| `/proc/net/nf_conntrack` | Live flows | `nf_conntrack_acct=1` | Offloaded flows, large tables |

### Data

- `usage_samples` (interface counters), `usage_client_samples` (client by keyed hash), and rollups (5-minute raw for 7 days, hourly for 30 days).
- Device counters: `usage_device_counters` and `usage_device_hourly` (B2b).
- Wired devices have their own table, not `wifi_clients`. Same keyed hash, so names and hidden flags still join.
- Live connections (B3a) store nothing. They are read on demand.

### Built

- B1a, B1b, B1c: per-interface and per-client Wi-Fi bytes, the Usage page with device cards, port labels, and an uplink label. Wi-Fi interface names show SSID and band. Each MAC has one owner: an AP's local port wins over a router port.
- B2a: WAN total from the physical port under the virtual WAN (`wanphys`). The virtual `pppoe-wan` is skipped.
- B2b: `nlbw_totals` read (`nlbw -c json -g mac`) on devices with a WAN. `GET /api/usage/devices?hours=24` returns WAN bytes, matched percent and the top 100 devices.
- B2c: "Top devices (Internet)" on Usage. One note when `nlbwmon` is missing.
- B2d: install `nlbwmon` from OpenManage. Optional, not built. It would be a typed admin operation with a fixed package name, a confirm dialog, audit and owner approval.
- B3a: `connection_table` read-only operation (8 s, 256 KiB, at most 400 lines, biggest first). Private or link-local sources only, grouped by device, 10 s cache, admin only, audited as `usage.flows.view`, nothing stored. With accounting off it shows counts only.
- B3b: live connections card under **Map > Live connections** (admin only). One "Show now" button, no polling. Caption: "Bytes since each connection opened, not speed." Behind `liveFlowsUnlocked` (open).
- B3c: destination map in the live connections card. Countries come from the embedded DB-IP Lite IPv4 database; IPv6 and private addresses are left off. Live only, nothing stored. Country blocking is in the same **Map > Live connections** tab, below the map: [geo-block.md](geo-block.md).

### Findings

- With software offload on, the virtual `pppoe-wan` counter lost almost all traffic. The physical port under it (`eth0`) and `nlbwmon` still saw it. So WAN totals come from the physical port. The offload warning applies to counters on virtual devices.
- Main router (NanoPi R5S, 25.12.6): `nlbwmon` matched 103 % with offload off, and about 100 % of `eth0` with offload on.
- AX23 access point (25.12.6): per-interface counters work. No `nlbwmon`. Wi-Fi uplink bytes need per-client hostapd counters.
- The AX23 has no `bridge` command. Sysfs `brforward` matches `brctl showmacs`.

## Open work

| id | item | needs |
| --- | --- | --- |
| B0 | Counters and offload behaviour on OpenWrt 24.10 | No 24.10 device yet. `nlbw` JSON and `nf_conntrack` formats are assumed the same as 25.12 |
| B0 | Real-router checks: hour total within 2 % of `eth0`; wired PC and phone named; 1 GB download raises down; matched share 90-100 % | Lab run. Matched share needs an Internet download, since `nlbwmon` skips private ranges |
| B0 | Hardware offload | No test device. The UI only warns; numbers unverified |
| B0 | VLAN-tagged WAN under PPPoE (`lower_*` walk) | Run on a device |
| B0 | `nf_conntrack` fields on 24.10 and 25.12; ten reads in a row leave router CPU and memory unchanged | Lab run |
| B2d | Optional `nlbwmon` install from OpenManage | Only if asked; owner approval |

## Decisions

- Per-client Wi-Fi and wired per-device usage are both needed. The Usage page is complete only when both exist.
- 30-day hourly retention. View-only alerts.
- Flow data is live only. Destinations are admin only.
- With no saved connection, the router's own `data/querylog.json` is read over SSH (`router_querylog.go`, last 240 KB, no login).
- Destination names, in order: the AdGuard Home query log when saved (`dns_server.go`, `GET /control/querylog`, 2000 newest entries, per asking device, private or loopback address only, held in memory), the router DNS log (`logread`, read-only, never enables logging), a home device name. Without a name the row carries `owner` from the embedded DB-IP ASN Lite table (`asn.go`, `asn_data.bin.gz`, rebuilt with the GeoIP workflow).
- No reverse (PTR) lookups of public addresses: they return hosting names and send visited addresses to the upstream resolver.
- Pi-hole 6+ (`dns_server_pihole.go`, tried when the AdGuard path answers 404): `/api/queries` has no answer addresses, so `/api/logs/dnsmasq` (newest 512 lines) is read; sign in per read, sign out after. Checked on Pi-hole 6.7.
- While site history is on, the usage schedule reads the main router every 5 minutes (`collectSiteHistory`). Stored sites are a name or an address; `GET .../sites` groups addresses by owner or as unnamed. Bytes are the largest count seen that day for open connections, not a full total.
- Device totals: Live connections device detail shows 24 h totals from `usage_device_hourly` (nlbwmon), matched by MAC via `clientIPs`; nil when none.
- DNS logging: card shows hint + link to DHCP and DNS settings when `dnslog 0`; catalog field `dhcp.dnsmasq.logqueries` (Log DNS lookups) is the toggle.
- Device card headline = `deviceTraffic` (WAN, else uplink port, else busiest non-bridge row); never the sum of overlapping rows.
