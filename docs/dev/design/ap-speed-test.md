# AP-to-AP speed test

Live: `apSpeedUnlocked` (`cmd/openmanage/ap_speed_gate.go`) opened 2026-12-03 after lab L16 PASS.

## What it does
Admin picks a device and a second enrolled device. OpenManage runs `iperf3` between them, both directions, 8 s each, over whatever path joins them (cable or Wi-Fi link). Result: down and up Mbit/s, resent packets, a plain grade (great 500+, good 150+, ok 50+, else slow; a slow cable hints to check cable and port).

## Rules
- User-started only. The page ticks "link busy ~20 s" first. No client is disconnected; they may slow.
- First time: `iperf3` is missing on a device. `POST .../ap-speed/run` answers 409 with `needs_install` (device ids). The page asks per device; the admin types the device name; `POST .../ap-speed/install` runs `opkg install iperf3` or `apk add iperf3` (fixed text, device's own feeds, audited `device.ap_speed.install`).
- Listener: `iperf3 -s -D` on the peer (serves both direction runs), stopped after them; a background sleep+kill bound to its PID stops it after 45 s even if the stop step never runs. No BusyBox `timeout` dependency (stock OpenWrt lacks it). Peer address travels on stdin after a private-IP check.
- One test per device at a time (in-memory claim). One lab run at a time still applies.
- Firewall: the peer's LAN zone must accept port 5201. A refused test says so.
- Link kind (wired / wifi / unknown) is read from `network_links` by walking both devices up the stored tree (through switch or router hops) to their first shared node: any Wi-Fi hop means wifi, all cable hops mean wired, no shared path means unknown.

## API (admin only, registered only while the gate is true)
- `GET /api/devices/{id}/ap-speed`: store only: `enabled`, `installed`, `results[]` (newest first).
- `POST /api/devices/{id}/ap-speed/install`: `{confirm_name}`.
- `POST /api/devices/{id}/ap-speed/run`: `{peer_id, acknowledge_slowdown}` -> result, or 409 `needs_install`.

## Store
`probe / ap_speed / <peer id>` on the client device (link, down_mbps, up_mbps, retransmits, verdict, tested_at; latest per pair) and `probe / ap_speed_tool / iperf3` (installed, version, checked_at). `GET` reads only these plus `device / package`.

## UI
`ApSpeedCard.tsx` on the device page (all enrolled online devices with another enrolled online device). Simple: grade and two numbers. Expert adds resent packets and per-pair history. Mockup: `docs/mockups/ui-v3/html/ap-speed.html`.

## Left
Result history per pair, scheduled tests, UDP jitter, a whole-network matrix.
