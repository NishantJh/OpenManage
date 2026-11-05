# Auto channel by congestion (design)

Status: built (plan.md pillar 4, item R9): backend and the Auto channel panel on Configuration. Real-device check pending (AX23, Saturday 2026-11-07).

An optional, off-by-default switch in the Wi-Fi section. When on, OpenManage re-picks the 5 GHz and 6 GHz channel of each access point radio every hour, based on how busy each channel is, and coordinates the fleet so neighbouring access points avoid each other. 2.4 GHz is not touched (only 3 usable channels; changes there rarely help and break more clients).

## Opt-in and wording

A channel change makes that radio's clients drop and rejoin for a few seconds. The switch is the opt-in; there is no other prompt. The text beside it says plainly: "Turn on to let OpenManage change 5 GHz and 6 GHz channels by itself, up to once an hour. Each change briefly disconnects devices on that radio. SSIDs and passwords never change." Choosing the switch does not enable it at once: a confirm box opens with the drop warning: "Devices connected to a radio will lose Wi-Fi for a few seconds each time its channel changes, and on a DFS channel (if allowed) for about a minute. This can happen at any hour unless you set quiet hours." The admin must tick "I understand devices will briefly disconnect" before the Enable button works. The server also rejects enabling without that acknowledgement (`acknowledged_drop: true` in the PUT), and the stored settings record who acknowledged and when. The same warning stays visible under the switch while it is on, and each history row says "devices on this radio reconnected".
Off means no scans and no writes. Turning it off keeps the channels as they are; the history page can restore the previous value of any change. Admin role only; every change and every switch flip is audited.

## Data (read-only, per radio)

Over the existing pinned SSH session, once per cycle and radio:

- `iw phy <phy> info`: allowed channels with their regulatory flags (disabled, no-IR, radar-detection). This is the only source of candidate channels, so the country setting and regulatory limits are enforced by the device, never by us. Width comes from the radio's existing `htmode`; a candidate must fit that width (for example an 80 MHz block).
- `iw dev <iface> survey dump`: busy and active time on the current channel (the survey only covers channels the radio has visited).
- `iw dev <iface> scan`: neighbouring BSSIDs with channel, signal and, when reported, width (an 80 MHz neighbour counts on all four of its channels). Reads are two-phase: a list-only operation first, then a scan of only the radios that are eligible (5 GHz or 6 GHz access-point radios) and have at most 3 devices connected; busy radios are skipped with the reason shown. A scan makes the radio leave its channel for a moment, which is part of what the switch consents to. Scans run only while the switch is on and never in quiet hours. Just before each access point is written the cycle re-reads the enabled setting, quiet hours and DFS permission, and re-counts connected devices, so turning it off (or a device joining) stops or defers a cycle that is already running. The main router's own Wi-Fi radios are included (many homes have Wi-Fi on the router): all enrolled devices are read, access points first and the router last, with the same opt-in, DFS, client and rollback-confirm rules. A device with no Wi-Fi radios (a router without Wi-Fi), or only turned-off radios or radios with every network disabled, is passed over quietly: nothing is run on it and nothing is listed or warned about. A radio that also carries a wireless uplink is skipped on any device and the reason is shown. "Check now" also honours quiet hours, and it and Revert get a 4 minute request deadline because scans and the rollback window outlast the normal 25 seconds.
- Our own radios are recognised by BSSID (from `iw dev`), so fleet APs are not counted as foreign noise.

Parsing is a pure function with fixture tests, so no device is needed to test it. Scan results are not stored: the stability memory is the per-radio streak (the same target proposed on consecutive cycles), kept in `wifi_channel_state`.

## Scoring and fleet coordination

For each radio and each allowed candidate channel, a cost: the sum over foreign networks overlapping the candidate of a weight rising with signal (strong neighbour counts much more than a faint one), plus the measured busy percentage when it is known (current channel only, or visited channels). Lower is better.

Fleet step: radios are decided one at a time, worst first. A channel already chosen for another fleet radio that this radio can hear (seen in its scan, or both APs hear the same clients) is added as a heavy neighbour. APs that cannot hear each other may reuse a channel. This reuses the "can hear each other" evidence already used by the advisor (`channelClashes`). Within one cycle only radios that are actually being written count as moved for the radios decided after them; a radio that is still waiting to confirm, cooling down or held back stays where it is. Within one cycle at most the planned changes are applied, sequentially.

## Hysteresis (no flapping)

A radio changes channel only if all hold:

1. Its current channel cost is above a floor ("actually congested").
2. The best candidate is at least 30 % cheaper and cheaper by a minimum absolute amount.
3. The same candidate won in the last 2 cycles (smoothing against a single noisy scan).
4. The radio has not been changed in the last 6 hours (cooldown), and not in the last 24 hours after a failed or rolled-back change.

So the hourly check mostly does nothing. The thresholds are constants in one place, covered by tests.

## DFS and radar

- Default: DFS channels are excluded. An admin tickbox "Allow DFS channels" (off) adds them.
- When allowed: weather-radar channels (120 to 128) stay excluded; DFS channels flagged by the device as unavailable (recent radar, non-occupancy period) are never candidates; the preview and text warn that a move to a DFS channel makes the radio silent for the channel availability check (about 1 minute), longer than a normal change. A radio already on a DFS channel is never moved because of radar events, since hostapd handles those itself; we only re-evaluate it on the next normal cycle.
- DFS state is read from `iw phy <phy> channels`: a channel the device reports as `unavailable` (radar non-occupancy period) is never a candidate, and when the state cannot be read at all every DFS channel is treated as unavailable (fail closed).
- 6 GHz has no DFS. Preferred scanning channels (PSC) are favoured as tie-breakers because clients find them faster. Radios without a 6 GHz channel list from `iw phy info` are skipped.

## Client protection

Skipped, with the reason shown, when: the radio has a wireless uplink or backhaul interface (`sta`, `mesh`, `wds`), because moving it would cut the access point's own link; the radio is disabled; or its channel option is not a plain number or `auto` we understand. A change is deferred while the radio has associated clients unless the current channel is badly congested (a higher second threshold); an empty radio is preferred. Optional quiet hours: "Do not scan or change channels between HH:MM and HH:MM" (server local time, off by default). Deferred changes retry next hour.

## Writing (Section 3 workflow)

Each change is an ordinary settings-batch change to `wireless.<radio>.channel` (an existing disruptive field), applied through the existing batch engine: live read, version check, staged UCI, apply with the 60 second rollback timer, read-back over a fresh SSH connection, confirm, audit. One access point at a time; the first failure or rollback stops the cycle and starts that radio's 24 hour cooldown. If a radio was on `auto`, the first change writes an explicit number (recorded as the old value, so revert restores `auto`). Only the `channel` option is written. SSIDs, passwords, encryption, `htmode`, country and power are never touched.

## Storage and scheduling

Additive migration: `wifi_auto_channel_settings` (single row: enabled, allow_dfs, quiet window, who acknowledged and when, last run), `wifi_channel_state` (per radio: streak, last change and failure times, last verdict), `wifi_channel_changes` (device, radio, from, to, time, score before/after, status, batch id). Rollback of the migration loses only history. The cycle runs from the existing monitoring scheduler under its lock, at most once per hour, and survives restarts (last run time is stored).

## API and UI

- `GET/PUT /api/wifi/auto-channel` (settings; PUT admin only, audited).
- `POST /api/wifi/auto-channel/preview`: a dry run that scans and shows what would change and why, writes nothing.
- `GET /api/wifi/auto-channel/changes`, `POST .../changes/{id}/revert` (revert uses the same write path).
- Wi-Fi section: the switch with the plain warning, the DFS tickbox, quiet hours, last run, per-radio status (current channel, cost, "kept: change too small" and similar), and recent changes with Revert.

## Build slices

1. Planner: scoring, fleet coordination, hysteresis, DFS filter, with unit tests on fixture data (no device).
2. Collector: `iw`/`iwinfo` parsers with fixtures, scan storage.
3. Settings, scheduler and apply through the batch engine, with fake-device tests.
4. UI and docs.

Slices 1 to 3 can be one backend PR, slice 4 a second.

## Validation

- Unit and fake-device tests in CI; lab step in the OpenWrt lab script where the simulated radios allow (scan output may be empty; the lab checks the write and rollback path only).
- Real device, Saturday AX23 list: parse real `iw phy info`, survey and scan output; one forced channel change with rollback-confirm; confirm clients rejoin; check DFS flags on the real radio; confirm a scan does not drop a connected phone for long.

## Non-goals

2.4 GHz, channel width changes, transmit power, per-client steering, any change on devices that are not enrolled access points.
