# AP-to-AP speed test

Scope: a user-started `iperf3` test between two enrolled devices, over whatever path joins them. User page: [AP speed test](../../features/ap-speed-test.md).

Status: live (`apSpeedUnlocked` is open, `ap_speed_gate.go`). Lab row L16 passed.

## Rules

- User-started only. The page asks the user to confirm a link-busy window (about 20 s) first. Clients may slow down; none are disconnected.
- `iperf3` is installed per device only through a typed install that names the device and uses the device's own feeds (`opkg install iperf3` or `apk add iperf3`). Audited as `device.ap_speed.install`.
- The listener on the peer (`iperf3 -s -D`) stops after the test. A background sleep-and-kill bound to its PID stops it after 45 s even if the stop step never runs. No BusyBox `timeout` dependency; stock OpenWrt lacks it.
- The peer address is sent on stdin after a private-IP check. Port 5201 must be accepted by the peer's LAN firewall zone; a refused test says so.
- One test per device at a time. One lab run at a time still applies.
- Link kind (wired, wifi, unknown) comes from the stored link tree ([connections](connections.md)). Walk both devices up to their first shared node. Any Wi-Fi hop means wifi; all cable hops mean wired; no shared path means unknown.
- Only admins may use it.

## How it works

Admin picks a device and a second enrolled device. OpenManage runs `iperf3` between them in both directions, 8 s each. Result: down and up Mbit/s, resent packets, and a grade.

Grades: great 500+ Mbit/s, good 150+, ok 50+, otherwise slow. A slow wired result hints to check the cable and port.

### API (admin only)

- `GET /api/devices/{id}/ap-speed`: stored results only (`enabled`, `installed`, `results`, newest first).
- `POST /api/devices/{id}/ap-speed/install`: body `{confirm_name}`.
- `POST /api/devices/{id}/ap-speed/run`: body `{peer_id, acknowledge_slowdown}`. Answers 409 `needs_install` (with device IDs) when the tool is missing.

### Store

- `probe / ap_speed / <peer id>` on the client device: link, down and up Mbit/s, retransmits, verdict, time. Latest per pair.
- `probe / ap_speed_tool / iperf3`: installed, version, checked time.
- `GET` reads only these, plus `device / package`.

### UI

`ApSpeedCard.tsx` on the device page and in Diagnostics (`diagnostics/LanSpeed.tsx` adds the **From** field), listed for each enrolled online device that has another enrolled online device. The card shows the grade, two numbers and the per-pair history. Fine-tune shows resent packets. Installing the test tool needs the typed device name.

## Open work

| id | Item | Needs |
| --- | --- | --- |
| Hist | Result history per pair | Build |
| Sched | Scheduled tests | Build; must respect the busy window |
| UDP | UDP jitter | Build |
| Matrix | Whole-network speed matrix | Build |

## Decisions

- Admin only, user-started, no scheduled runs yet.
- No client disconnects during a test.
