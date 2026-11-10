# Device location map: design

Status: approved 2026-10-23. The floor plan, client tracking, device names, poll status and roaming history are built (plan.md Section 8); the page is split into Map, Edit rooms and access points, and Room calibration tabs, with a bounded scrolling roaming history (2026-11-10). The lab test with a real hostapd, the privacy items and the optional room pin are still open. Sections below are the design record; the update at the end and the "as built" notes show what changed.

## Goal
On the Wi-Fi floor plan, show each client device as a dot in the room it is in: green = connected now, red = seen in the last 24 h but not connected now, gone after 24 h.

## Starting point
- #25 (draft): browser-only SVG coverage planner, local storage layout. Superseded by #26.
- #26 (draft, 43 commits, 1144 lines, CI not reviewed): persistent floor plan (rooms, walls, AP placements) in Postgres, plus manual `iwinfo` neighbour scans stored 30 days. Built on old main (6e6371b), so it needs a rebase onto current main (migrations 005-010 and the typed operation engine landed since). Its `iwinfo` ops are run as fixed commands; they should be re-declared in `operations.go`.
- Plan: rebase/reduce #26 to "floor plan + AP placement" as PR 1, then add client dots as later PRs. RSSI/heatmap parts of #26 are not needed for dots and can stay parked.

## 1. Placing a client in a room (accuracy honestly)
| Method | Needs | Realistic accuracy |
|---|---|---|
| A. Associated AP | which AP the client is on | Room-level only if each room has its own AP (or APs are in separate rooms). With one AP covering several rooms, you only learn "somewhere in the AP's zone". |
| B. Per-AP RSSI (several APs hear the client) | each AP reports signal for clients it hears (associated only, in hostapd/ubus; probe-request sniffing is not exposed) | Strongest-AP = A. Weighted centroid of 2-3 APs: roughly 3-6 m indoors, walls and phone orientation add large noise. Fine for rooms with different nearest AP, poor for adjacent rooms. |
| C. Trilateration | calibrated path loss per wall/floor | Needs a site survey; 5-8 m error typical in homes. Not worth it. |

Recommendation: **A + B-lite**. Place the dot in the room of the AP the client is associated with, and if a client is associated to one AP but a second AP in the same layout reports a materially stronger neighbour, still stay with the associated AP (clients roam to the strongest, so association already encodes that). Dot is positioned inside the AP's room, offset slightly so several clients do not stack. Explicit label: "Room is the room of the AP it is connected to". Where several rooms share one AP, the dot goes to that AP's room, and the user can optionally pin a device to a room manually ("my iPhone usually lives in Bedroom"); manual pin is only used for the disconnected (red) dot.
With Nishant's setup (home, iPhone, likely a few APs), expect correct room when each room's nearest AP is in or next to it; wrong or ambiguous in open-plan areas.
iPhone caveat: iOS "Private Wi-Fi Address" gives a per-SSID random MAC; it is stable per network, so tracking works, but resets if the network is forgotten. Phones sleeping Wi-Fi may appear disconnected while still in the room.

## 2. Data source on OpenWrt (typed ops only)
Two fixed read-only operations through the existing engine (no generic shell, bounded output/timeout):
- `wifi_ap_list`: `ubus list 'hostapd.*'` to find AP interfaces.
- `wifi_clients`: `ubus call hostapd.<iface> get_clients` for each interface returned by the allow-listed pattern `^hostapd\.[A-Za-z0-9_.-]{1,32}$` (name validated server-side, never user supplied). Returns client MAC, auth/assoc flags, signal (RSSI), rx/tx bytes.
- Plan image (built): the floor plan can have one background picture (PNG or JPEG, up to 5 MB and 8000 px a side) uploaded with `PUT /api/floor-plan/image` (admin/operator; `DELETE` removes it, `GET` serves it). It is stored in `floor_plan_image` (migration 018), its type is decided from the bytes (never SVG) and it is served with `nosniff` and a locked-down CSP. The layout keeps only where it sits (`image.x`, `image.y`, `image.width_m`, metres; height follows the picture's aspect). The UI sets the scale by typing the width in feet or dragging a corner; rooms and APs are drawn over it. A new picture lands on the top-left corner of the canvas. Every load also pulls the whole plan (picture, rooms, APs) back so its top-left-most item sits on the corner, which fixes layouts saved before this behaviour; this shows as unsaved changes until saved. Crop trims empty margins without changing the stored file: the layout keeps `image.crop` (`x`, `y`, `w`, `h` as fractions of the picture, each side at least 5%), `x`/`y`/`width_m` then describe the shown part, and a new upload resets the crop. Applying a crop, and the "Snap to corner" button, move the picture, rooms and APs together so the top-left-most of them sits on the corner. An older app version ignores `crop` and shows the whole picture. The picture must be at most 10:1 in aspect and its height on the plan at most 500 m. Rolling back the app loses the picture's placement if an older version saves the layout; the picture itself stays and comes back at the default placement.
- Device names (built): the same `wifi_clients` op also prints two capped side tables, `/tmp/dhcp.leases` (MAC and hostname) and `ip -4 neigh show` (MAC and IP). Names come from, in order: the user's label; the lease file of a device marked **DHCP host** (`PATCH /api/devices/{id}` with `dhcp_host`; leases from other devices are ignored; a router that is not an AP can name clients seen on any AP); reverse DNS (PTR) of the client's IP from the AP's neighbour table, private IPv4 only, 1 s timeout, at most 16 uncached lookups per poll, cached in memory (1 h hit, 5 min miss). Only plain hostnames are kept. A bridge AP may know few client IPs, so reverse DNS is best effort.
Run by the existing opt-in monitoring loop (same advisory lock, 3 workers), at the monitoring interval (suggest 60 s min; default 5 min), so no new service. Opt-in toggle `client_tracking_enabled` in monitoring settings, default off.

## 3. Storage and 24 h retention
One additive migration, `wifi_client_sightings`:
- `client_key` (HMAC of MAC, see 4), `device_id` (AP), `ssid`, `signal_dbm`, `first_seen`, `last_seen`, `connected bool`.
- Upsert one row per (client_key, device_id): update `last_seen` and signal while connected. When a poll no longer lists the client on that AP, mark `connected=false` (keeps `last_seen`).
- Display rule: green if connected in the latest poll; red if `last_seen` within 24 h; hidden otherwise. Prune rows with `last_seen` older than 24 h on every poll. Raw sightings history is not kept (just current state + last location), which is the smallest privacy footprint.
- Migration is additive; old app version ignores the table. Rollback loses only the transient sightings.

## 4. Privacy of MACs
- Store a keyed HMAC-SHA-256 of the MAC (key derived from `OPENMANAGE_ENCRYPTION_KEY`) as the identity; the raw MAC is stored encrypted (AES-GCM, same as snapshots) only so the owner can see and label it. API returns MAC only to admin/operator, masked (`aa:bb:cc:••:••:••`) by default; reveal on click is audited.
- Users label a device ("Nishant's iPhone"); unlabeled ones show as "Unknown device" with vendor-less masked MAC.
- Never logged, never in audit details. Feature off by default; 24 h hard cap; a "Clear client data" button deletes all rows.
- Home use caveat: guests' phones will appear as unknown dots; there is a per-device "hide" flag.

## 5. Dot behaviour
- Green: `connected` in the latest poll (age < 2x poll interval), shown at the associated AP's room. Hover: label, SSID, signal, connected-since.
- Red: not connected now, last seen < 24 h; positioned at last known AP room, tooltip "last seen 3 h ago in Bedroom".
- Hidden: last seen > 24 h, or user hid it. Dot reappears green if it reconnects.
- Roaming: when it moves between APs the dot moves to the new room on the next poll (up to one interval of lag).
- Legend shows "estimated from the connected AP, not measured position".

## PR breakdown (small, no new services)
1. Rebase floor plan from #26 onto main (layout + AP placement only, DB-persisted, audited). Replaces #25/#26.
2. Client tracking backend: ops, migration, monitoring hook, retention, tests (lab test with `get_clients`).
3. UI: dots, legend, labels, hide/clear.
4. Optional: manual room pin, weighted-centroid refinement if you want sub-room placement.
Avoids RADIUS files (radius*.go, eap.go, network_users.go, WifiSection.tsx). New code in `wifi_layout.go`, `wifi_clients.go`, `FloorPlan.tsx`; touches `monitoring.go` lightly.

## Questions for Nishant (answered)
1. "Room of the connected AP" is accurate enough for now (answered in the update below).
2. Poll interval: 5 min default, adjustable from 60 s to 10 min (answered in the update below).
3. Supersede #25/#26 by a rebased PR 1: agreed.

## Addendum: does it need distance from the AP?
Not for room-level dots. Option A (room of the associated AP) needs no distance at all. Distance only matters if you want position inside or between rooms.
- **RSSI to distance** (log-distance path loss): d = 10^((RSSI0 - RSSI)/(10n)). Indoors n varies 2.5-4 and each wall costs 3-10 dB, so error is easily 2x the true distance. Phone orientation, a hand over the antenna, and iOS power saving swing RSSI by 5-10 dB. Usable only as "near / mid / far" from one AP, not metres.
- **Multi-AP fingerprinting**: record RSSI vectors from each AP while standing in each room (calibration walk, one sample per room), then match live vectors to the closest room (k-NN). Best accuracy for room choice in a house with 2+ APs (often 80-90% room-correct after calibration), but needs the calibration step and re-calibration if APs move. Needs the same client heard by several APs; hostapd `get_clients` only reports clients associated to that AP, so for other APs we would need beacon/probe reports (802.11k) which not all phones answer. iPhones do support 802.11k/v/r neighbour reports on some APs, but via `hostapd_cli rrm_beacon_req` it is fiddly and not default-on.
- **802.11mc FTM (fine timing measurement)**: true ranging, ~1-2 m accuracy. Needs AP and client support. iPhones do not expose FTM responses to APs for third-party use, and few OpenWrt APs support FTM responder in hostapd for stock builds. Not viable for an iPhone today.

Recommendation: ship A first (no distance). Fingerprinting (calibrated, optional "train this room" button) is the realistic upgrade if A is not accurate enough. Skip FTM and pure RSSI trilateration.

## Update 2026-10-23: Nishant's answer to Q1
Start with room-of-connected-AP; more precise location (fingerprinting) is a real later goal. AP association history is also wanted for roaming tests, so the 24 h rule applies to the map dots only, not to roaming history:
- Add `wifi_client_roams` (client_key, from_device, to_device, signal_dbm, at): one row each time a client's associated AP changes, plus first connect/disconnect events. Kept 30 days (matches monitoring history), shown as a per-client timeline ("iPhone: Hall AP -> Bedroom AP, 21:04").
- Also store RSSI with each association change so later fingerprinting has data to learn from.
- Privacy: still keyed-hash identity and masked MACs; "Clear client data" wipes both tables. Roam history retention is a documented, configurable setting (default 30 days, minimum 24 h).
- Defaults: 5 min poll, adjustable from 60 s up to 10 min if 5 min is too noisy (Nishant, 2026-10-23), #25/#26 closed after the rebased floor plan lands. Note a 5 min poll can miss quick roams; roam tests may want a 60 s poll.

- Poll status (built): the server remembers the outcome of each AP's latest Wi-Fi poll in memory (`GET /api/wifi-clients/status`: `ok`, a fixed `error` message, client count). The Devices panel names any AP that could not be read ("AP3 could not be read: ..."). Devices marked `wifi_absent` (no Wi-Fi by design, acknowledged on the device Overview) are left out of this list. The `wifi_clients` operation output limit is 1 MiB because hostapd prints a long block per client; a busy AP exceeded the old 64 KB and its poll was dropped silently. An access point with no SSH key stored is never polled, so the status also lists it ("no SSH key is stored"); otherwise a device that moved to it just turns red, "last on" the AP it left.

## Multi-AP placement (plan.md Section 12, R2 and R3; implemented, awaiting review)
Replaces "room of the connected AP" with "room of the AP that hears the client best" where the data exists. Read-only; no device is changed.

**Why usteer.** hostapd `get_clients` lists only clients associated to that AP, so it gives one signal per client. usteer (`openwrt/usteer`) keeps a table of every client any AP hears (probe requests and associations) and shares it between its nodes over UDP 16720 (broadcast/multicast), so each AP can report what the others hear. It is not in the default image and OpenManage never installs it automatically.

**Requirements.**
- Install it on every access point, by hand: `apk add usteer` on OpenWrt 25.12, `opkg install usteer` on 24.10; then `service usteer enable && service usteer start`. Installing through OpenManage's package operations is a possible follow-up.
- All APs must be on the same layer-2 network, so the UDP 16720 broadcast reaches them.
- Each AP must be polled by OpenManage (SSH key stored). Each AP reports only its own radios' measurements; a client's reading from AP B comes from B's own poll.
- Without usteer on an AP, its clients are placed as before (room of the connected AP, confidence `associated-only`). The Devices panel says which APs return usteer data.

**Collection.** The fixed `wifi_clients` command also runs `ubus call usteer get_clients` (output capped at 512 KiB, ignored if usteer is absent). The operation's output limit is 1 MiB for hostapd plus the two capped sections (512 KiB usteer and 64 KiB wireless status), so a truncated section fails the poll instead of silently dropping clients. usteer names its nodes by the key of its node tree: a node of the AP itself is its hostapd ubus object name (`hostapd.phy0-ap0`); a node learned from another AP is `<that AP's address>#<its node name>`. OpenManage uses only the polled AP's own (`hostapd.*`) nodes, so no node-to-device guess is needed. Per client, the strongest signal over the AP's own radios is that AP's reading. For a client associated to the polled AP, the hostapd signal is used (source `hostapd`), otherwise usteer's (source `usteer`). Device output is untrusted: at most 512 clients and 16 nodes per client, signals clamped to -120..0 dBm, positive values (including usteer's 255 "no signal") dropped.

**Interface names.** The same poll appends `ubus call network.wireless status` (capped at 64 KiB) and keeps an in-memory map of each AP's wireless interfaces to "SSID · band". `GET /api/wifi-clients` adds `interface_label` for the associated interface, so a device page shows "HomeWiFi (5 GHz)" above the raw `phy0-ap0`; placement still uses the raw name. An unreadable wireless read keeps the previous labels, and they are empty after a restart until that AP is polled again.

**Smoothing.** Per (client, AP): exponential moving average, alpha 0.3, restarted when the previous reading is more than 10 minutes old.

**Placement.** Once per poll round, for each client:
- Readings older than max(3 poll intervals, 5 min) are ignored. If no fresh `usteer` reading exists, or the client is not connected, the estimate is the associated AP with confidence `associated-only`.
- Otherwise the strongest smoothed AP wins, with hysteresis: the current estimate is kept unless another AP leads it by at least 6 dB on 2 consecutive rounds. A different challenger or a smaller lead restarts the count. A round only counts when the challenger's or the current AP's reading was refreshed since the last counted one, so one measurement seen by two rounds is one poll. Every recent client is re-estimated each round, in pages of 500. If the estimate's AP has no fresh reading, it moves at once.
- Confidence is the estimate's lead over the strongest other AP: `high` at 10 dB or more, `medium` from 5 dB, `low` below 5 dB or when only one AP has a reading.
- The floor plan puts the dot in the room of the estimated AP (the associated AP if the estimated one is not placed on the plan), drawn fainter at low confidence. Each client lists its per-AP signals as a bar list.

**Privacy and retention.** `wifi_client_signals` is keyed by the same keyed hash as `wifi_clients` and holds no MAC. Rows exist only for clients already tracked (associated to an enrolled AP at least once), so devices that merely probe near an AP, such as neighbours' phones, are never stored. Rows older than 24 hours are deleted with the map state, and "Clear client data" removes them with the clients. The API returns AP names, never MACs. Nothing new is logged.

**Not measured.** This is room-level and still an estimate: walls, antenna orientation and phone power saving move signals by 5-10 dB. Per-room fingerprint calibration is a later option. Verified only against fixtures built from the usteer source (`ubus.c`, `remote.c`, `local_node.c`) and the lab shim; not yet against a real usteer deployment.

## Update: roaming advisor (plan.md Section 12, R5)

Read-only advice; computing suggestions never contacts or changes a device. `GET /api/wifi/advisor` (any signed-in role) computes suggestions from three stored sources: the hourly signal summaries, the roaming history (`wifi_client_events`) and the latest config snapshots (channel numbers only, decrypted in memory). A separate admin-only `GET /api/wifi/advisor/radio-plan` builds the combined radio plan from those same snapshots; it also writes nothing.

**Hourly summaries.** Migration 036 adds `wifi_signal_hourly`: one row per tracked client (keyed hash, no MAC), AP and UTC hour with sample count, associated-sample count, exact min and max, and a 61-bucket histogram (2 dB buckets, -120..0 dBm). Each poll that stores a signal (`applySignalPoll`) adds one sample in the same transaction, only for clients already in `wifi_clients`. The median is read from the histogram (middle of its bucket, at most 1 dB off, clamped to min and max), so a row has constant size at any poll rate and hours merge by adding counts. Rows older than 30 days are deleted with the roaming history in `pruneWifiClients`; clearing client data removes them by foreign key. Rolling back the app loses only this evidence.

**Rules** (named constants in `wifi_advisor.go`, evidence window 7 days, an hour needs 2+ samples):
- Sticky clients: connected AP median below -75 dBm while another AP is 10 dB or more stronger, in 3+ hours (setting: 802.11v / usteer steering, or slightly lower power).
- Weak coverage: the strongest AP of a place (its floor plan room, else the AP) is below -75 dBm in 90% or more of at least 6 client-hours (physical, informational).
- AP overlap: both APs above -67 dBm and within 6 dB in half or more of at least 10 shared client-hours (setting: lower power on one).
- Ping-pong: A to B and back to A within 15 minutes, 3+ times for a pair; roam counts for the pair are in the evidence (setting: check 802.11k/v, usteer threshold). Per-type grouping is below.
- Channels: two APs on the same band with the same channel (5/6 GHz) or channels fewer than 5 apart (2.4 GHz), from snapshots; automatic channels are skipped. A warning when the pair also hears common clients, otherwise a note, since distant APs may reuse a channel.

- Device type (R5 gap): `wifi_client_types.go` guesses phone, tablet, laptop, TV/streamer, smart home or other from the device's label, else its DHCP hostname (word list, nothing stored, no vendor lookup; renaming fixes a guess). The report adds `types`: per type the device count, roams, back-and-forth roams and "clinging" hours (same test as sticky clients) out of connected hours. A note `type_sticky` is raised for a type with 2+ devices and 10+ connected hours that clings in 25% or more of them and at least twice as often as all other types together (setting: 802.11k/v, usteer; never a forced disconnect). The Wi-Fi page shows the table under "Roaming by device type".

Each suggestion lists its time range, affected client count with up to 10 masked hints (keyed ID, label, masked MAC) and the signal figures. Physical suggestions have no controls. Setting suggestions are applied by the one "Apply all suggestions" action described next.

**Apply all.** Admin-only. The preview combines one roaming-profile run per SSID (802.11r/k/v, where the installed package supports them) with a radio plan from the latest snapshots: transmit power drops 3 dB on the AP named by a sticky-client or overlap suggestion, clamped at 6 dBm, and a radio on automatic power is skipped because there is no known value to lower. For a channel clash the later AP moves to the lowest allowed channel whose whole width (from `htmode`) is free of every other fleet radio in that band; DFS and weather-radar channels are not chosen. A value the field validator rejects, a missing snapshot or a band with no free channel is listed as skipped with its reason. Apply runs the roaming runs and then one settings batch per device, APs before the router, sequentially and stops at the first failure. Each roaming run and each batch keeps its own backup and undo.

## Update: room stays (plan.md Section 12, R4)

Read-only; it never contacts a device. Migration 038 adds `wifi_room_stays`: one row per period a tracked client was placed in one floor plan room (room ID, the room name when the stay opened, start, last seen, end; `ended_at` is null while open, and at most one stay per client is open). It is keyed by the hashed client ID like the other client tables, holds no MAC, and is removed with the client ("Clear client data") or after 30 days, in `pruneWifiClients` with the roaming history.

**Derivation.** Once per monitoring tick, after the placements are updated, `updateRoomStays` reads each client's stored estimate (`est_device_id`, which already has the R3 hysteresis, falling back to the associated AP) and maps it to a room exactly as the map draws the dot: the room that holds the AP, one picked by the client ID when the AP is on a wall shared by two rooms, else the nearest room; an estimate whose AP is not on the plan falls back to the associated AP. Then, per client (`advanceStay`, pure):
- No stay open: open one now.
- Same room: refresh its last-seen time. Two APs in one room are one stay.
- Different room: close the stay now and open the next at the same instant. Because the room comes from the held estimate, a flicker inside the 6 dB margin never splits a stay, and a real move shows up after the hold (two polls).
- AP not on the plan, client hidden, or client cleared: close the stay.
- Unseen for longer than `roomStayUnseenTimeout` (15 min, raised to three poll intervals when the poll interval is longer): close the stay at the last time the client was seen, not when the gap was noticed, so the gap is not counted. A client that disconnected for less than that (a phone asleep) keeps its stay. If the app itself was stopped for longer than the timeout, the old stay ends where it was last refreshed and a new one starts.
A stay's start and end are therefore accurate to about one monitoring tick (15 s) plus the poll interval for the last-seen time.

**API.** `GET /api/wifi/room-stays?from=&to=&client=` (RFC 3339 times; default last 24 h; at most 30 days). Any signed-in role can read it, like the floor plan and the client list. It returns `rooms` (per room: time, entries, distinct devices), `clients` (per device: label, masked MAC hint and hashed ID, total time and entries, and the per-room split; at most 200) and, with `client=<id>`, that device's `timeline` of stays, newest first, at most 500. Time is clipped to the range; an entry counts when the stay started inside it; an open stay counts up to now. Hidden clients are left out. No MAC is returned.

**UI.** Under the floor plan, "Time in rooms": a range picker (24 h, 7 d, 30 d), a per-room summary, a per-device list and a per-device timeline.

**Not measured.** A stay is the room of the best-hearing AP, so it inherits the placement caveats above: adjacent rooms and open plans are ambiguous.

Home Assistant room counts built on the same placement are described in [home-assistant.md](home-assistant.md).

## Update: room calibration and room pin (plan.md Section 12, R6)

Read-only toward devices. On the floor plan page (edit section), pick a tracked device that two or more access points hear and the room you stand in, then press Calibrate (`POST /api/wifi/calibration`, admin/operator). The device picker lists every connected tracked device with the number of access points that hear it; a device with fewer than two is shown but cannot be calibrated, with the reason. Each press confirms the sample count (for example "Sample 2 of 3") and the room row shows progress dots; at three samples the room is marked Ready, and more samples from different spots improve the match. The smoothed signal per access point is stored as one fingerprint in `wifi_room_samples` (migration 049): no client identity, no MAC, at most 30 per room, removed by Reset (`DELETE /api/wifi/calibration?room_id=`). `GET /api/wifi/calibration` lists samples per room (any role).

**Matching** (`matchCalibratedRoom`, run each placement round for connected clients): the live vector is the fresh smoothed readings (needs 2+ access points). A room needs 3+ fingerprints; its score is the mean absolute dB difference over shared access points of its 3 nearest fingerprints. The best room wins only if its score is at most 9 dB and it beats the runner-up by 2 dB; otherwise the room of the strongest access point is used as before. The result is stored in `wifi_client_state.est_room_id` and used by the map, room stays and Home Assistant counts. A room deleted from the plan is ignored. No extra hysteresis beyond the signal smoothing; not yet tested on real APs.

**Room pin.** `PATCH /api/wifi-clients/{id}` with `pinned_room_id` ("" clears). Shown only for a device that is not connected (red dot). A connected device is placed by calibration, its name or its access point, so its room stay ignores the pin; for a disconnected device the pinned room is the one shown, and the one recorded during the unseen grace. Home Assistant room counts use the same placement. A device that is a Home Assistant anchor with a mapped area is placed in that area's room ahead of calibration and the pin (see [home-assistant.md](home-assistant.md)); only while the Home Assistant link is enabled and the anchor is not excluded.

**Focus from Usage.** `/floor-plan?device=<hashed client ID>` highlights one Wi-Fi device: its dot turns orange (the marker keeps its normal size) and a note says which device it is, or why it has no position (not seen for 24 h, hidden, no room, or an unreadable plan). `Clear` drops the query. Access points are not highlighted; their names stay plain text in Usage.
