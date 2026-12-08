# AP-to-AP speed test

Part of the plan · all docs

Live behind `apSpeedUnlocked` (`cmd/openmanage/ap_speed_gate.go`), opened 2026-12-03 after lab L16 PASS.

## Rules

- User-started only. The page asks to confirm a link-busy window (about 20 s). Clients may slow; none are disconnected.
- `iperf3` is installed per device only through a typed install that names the device and the device's own feeds. Audited as `device.ap_speed.install`.
- Listener on the peer (`iperf3 -s -D`) stops after the test. A background kill bound to its PID stops it after 45 s even if the stop step never runs. No BusyBox `timeout` dependency.
- Peer address sent on stdin after a private-IP check.
- One test per device at a time. One lab run at a time still applies.
- Peer firewall must accept port 5201. A refused test says so.
- Link kind (wired, wifi, unknown) comes from the stored link tree ([connections](connections.md)): any Wi-Fi hop means wifi; cable hops only mean wired; no shared path means unknown.

## API (admin only, registered only while the gate is open)

- `GET /api/devices/{id}/ap-speed`: stored results only.
- `POST /api/devices/{id}/ap-speed/install`: `{confirm_name}`.
- `POST /api/devices/{id}/ap-speed/run`: `{peer_id, acknowledge_slowdown}`. Answers 409 `needs_install` when the tool is missing.

## Store

`probe / ap_speed / <peer id>` on the client device (link, down and up Mbit/s, retransmits, verdict, time; latest per pair). `probe / ap_speed_tool / iperf3` (installed, version, checked time).

## Grades and UI

Grade: great 500+, good 150+, ok 50+, else slow. A slow wired result hints to check the cable and port. Card `ApSpeedCard.tsx` on the device page. Simple shows grade and two numbers; Expert adds retransmits and per-pair history.

## Open

Result history per pair, scheduled tests, UDP jitter, whole-network matrix.
