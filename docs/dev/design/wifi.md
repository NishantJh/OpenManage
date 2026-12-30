# Wi-Fi: roaming, channels, Home Assistant

Roaming profile, usteer and 802.11k, multi-AP placement, roaming advisor, auto channel, DFS, schedules, smart-home preset and Home Assistant links. User page: ../../features/wifi.md. Floor plan and client map: [map.md](map.md). DFS detail: [dfs.md](dfs.md). Package swap: [firmware.md](firmware.md) (R1b).

## Rules

- Writes go through the settings batch engine (the Section 3 workflow): live read, version check, staged UCI, apply with 60 s rollback, read-back over a fresh SSH session, confirm, audit. One AP at a time. The first failure stops the run.
- Auto-changes never touch SSIDs, passwords, encryption, `htmode`, country or power. The advisor's power step is preview-gated.
- Every change needs an opt-in and a backup with undo.
- A mode change that drops clients needs the drop acknowledgement. The server enforces it too.
- Advice is read-only. Computing it never contacts a device.
- Client identity is a keyed hash of the MAC. Raw MACs are not logged or put in audit details. The API shows masked MACs. Reveal is audited.
- Skip any radio that carries the device's own uplink (`sta`, `mesh`, `wds`).
- 2.4 GHz is not auto-changed. Only enrolled access points are written.
- Config changes on a device with an open firmware job are refused.
- Code: `cmd/openmanage/wifi_*.go`, `roaming_profile*.go`, `autochannel/`.

## How it works

### Roaming profile (R1)

Turns on 802.11r/k/v for one SSID on every AP that offers it. Preview reads each AP live and changes nothing. An unreadable AP blocks Apply. Apply runs one AP at a time, then reads back. Undo restores saved values and deletes options that were absent. Removal uses `uci delete` on roaming options only.

- Sets `ieee80211r=1`, a shared `mobility_domain`, `ft_over_ds=0`, `ft_psk_generate_local=1` (PSK only), `ieee80211k=1`, and `bss_transition=1` (full hostapd only).
- Eligible: `psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed`. EAP is refused.
- Package, read live per AP: a full build gets r, k and v. `wpad-basic-*` gets r and k. `wpad-mini` is offered an upgrade to `wpad-mbedtls` (unlocks r, k and v; see R1b in [firmware.md](firmware.md)). Unknown packages are skipped.
- Some IoT devices fail with 802.11r on. Put them on a separate SSID.

### Learned roaming (R8, advice only)

`GET /api/wifi/roaming-learned`. Needs 3 days of signal history, 10 roams and 3 roaming devices. The before/after verdict needs 3 days after the change. Transmit power is not included. Auto-tune needs 7 days of history; when roaming gets worse after an Auto-tune step it puts the old value back, then pauses. No threshold is suggested while clients both bounce and cling: the value is shared by all APs.

### usteer and 802.11k (R11 steering)

`GET/PUT /api/wifi/usteer` and `POST /api/wifi/usteer/setup` install and configure `usteer` and `nrsyncd` per device, APs before the router. Observe-only is the default. `hard_kick` is off and needs acknowledgement. Auto-tune applies at most one small step per day and pauses itself if trouble grows. Not yet checked on real APs.

**Install & apply** is off only on proof. `needs_setup` is false when the device is `online`, its setup is `ok` with both services running, and the stored `/etc/config/usteer` holds every value and the `ssid_list` a setup run would write (`usteerConfigMatches`). `needs_11k` is false when `build11kWirelessItems` has nothing to change. Anything unknown counts as work. A device read that fails turns `ok` into `failed` until the next good read.

Installed and running flags come only from the device: a setup run, or the read-only `usteer_state` probe (device refresh, and after a setup run that gave no answer). A failed run keeps the last flags; `wifi_usteer_setup.probed_at` NULL means unknown. The index update is bounded (`om_t`); installs are never killed. `nrsyncd` alone never triggers a feed refresh. Each setup step prints a `STEP:` marker so a timeout can name it. `ubus` calls are limited to 3 s. Devices run in parallel with their own limit (`usteerDeviceTimeout`); 802.11k/v edits stay one at a time. The nrsyncd init script waits 5 minutes for one `hostapd.*` object per enabled AP iface, so the restart is detached when the counts differ (`nrsyncdRestartScript`). API tokens may read `GET /api/wifi/usteer`, `GET /api/wifi/roaming-check` and the roam history (`GET /api/wifi-client-events`). History compares client polls (about every 5 minutes), so a shorter visit to another band or AP is not recorded.

Without hard kick nothing usteer does may disconnect a client. Its default `aggressiveness` 3 sends "disconnect imminent" and then deauthenticates, so setup writes `aggressiveness=1` and `load_kick_enabled=0`. An usteer without that option (OpenWrt 24.10) deauthenticates when `roam_kick_delay` runs out, so setup writes a delay it never reaches. `probe_steering=0`: usteer compares raw signals, weaker on 5 GHz. Devices set up earlier get these on the next **Install & apply to APs**.

### Leftover entries (`wifi_leftover.go`)

An access point can keep listing a client that left without disassociating. A client has one association, so a poll or steering read ignores a listed client when another AP holds a newer association (`iw` connected time, stored as `wifi_client_state.assoc_started_at`, migration 143) and this entry has been silent for over 30 s (`iw` inactive time). An ignored entry records no roam, signal or usage, and is not asked to move. Without `iw` the AP is believed. Roams, "bouncing" and "clinging" recorded before this rule age out with their history. Real-AP proof open.

### Band steering to 5 GHz (`band_steer.go`)

usteer (OpenWrt 25.12) moves a 2.4 GHz client only after its signal rose 5 dB since it joined, and its ubus API ignores `band_steering_signal_threshold`. hostapd has no band steering of its own, and other AP-side tools need extra packages. So OpenManage asks such clients itself, on its own 30 s loop (client polls are too far apart for a phone that sleeps and rejoins), when steering and band steering are on.

- Ask: hostapd `bss_transition_request` naming the 5/6 GHz interface with the same network on the same AP. `disassociation_imminent` is false. Nothing is installed on the device. `ubus subscribe` around the request reads the answer.
- Asked: announced 802.11v, 2.4 GHz signal at least `band_steering_min_snr`, a measured 5 GHz signal (if any) of at least -70 dBm, joined at least 10 s ago (`iw` connected time). Having been seen on 5 GHz is not needed: the client answers that.
- Never on a network marked "Never add roaming". At most 4 asks per AP per pass.
- Waits: no answer 2, 5, 15, 60 min, then 6 h; refused 30 min, 6 h, then 24 h; accepted 5 min, or 1 h after 3 accepts in an hour. Being on 5 GHz clears the no-answer and refused counts. A request that could not be sent does not count.
- Cost: one small read per Wi-Fi AP every 30 s, only while steering and band steering are on, over the pooled SSH connection (re-login hourly, so no new log lines per pass). A failed read or one over 5 s backs that AP off: 1, 2, 4, 8, then 10 min.
- State: `wifi_steer_log` (migration 142), 7 days, each decision with its reason (a repeated skip is stored once). Each ask is also audited with the masked address.
- 2.4 GHz power advice (`advisor/band_power.go`): a fixed 2.4 GHz power at or above the 5 GHz power of the same network offers 5 GHz minus 4 dB, through the card's preview, apply and undo. Automatic power makes no claim.
- Real-AP proof open.

### Multi-AP placement (R2, R3)

A client sits in the room of the AP that hears it best. The data comes from usteer node tables (UDP 16720, same layer-2 network). The strongest smoothed AP wins, with a 6 dB margin held for 2 rounds. Confidence: high at a 10 dB lead, medium at 5 dB, low below. Verified on fixtures and the lab shim only. Without usteer data a client is placed at its associated AP (`associated-only`).

### Auto channel (R9)

Off by default. Re-picks the 5 GHz and 6 GHz channel of each enrolled radio hourly. 2.4 GHz is untouched.

- Enable needs the switch, a confirm box and `acknowledged_drop: true`. The server rejects enable without it.
- Reads: `iw phy info` (candidates), `iw dev survey dump` (busy time), and `iw dev scan ap-force` (mac80211 refuses a plain scan on a beaconing AP) on eligible radios with at most 3 clients; an automatic cycle outside the change window scans only radios with none. A failed or skipped scan is unknown, keeps the stored neighbours and is shown with its reason (busy, DFS, not supported, unfinished). Scan results are not stored. Own BSSIDs are excluded.
- Score: foreign networks that overlap the candidate, weighted by signal, plus busy percentage. The fleet step handles the worst radio first.
- Hysteresis: current cost above a floor; best candidate at least 30 % cheaper and by a minimum gap; same winner in the last 2 cycles; 6 h cooldown, 24 h after a failure.
- Clients: defer while clients are connected, unless the channel is badly congested. Change window (default on, 02:00-05:00 in `window_tz`, the browser zone saved with the settings): outside it the cycle only observes and a radio with devices is never moved. Optional blackout hours (never scan or change), same zone.
- DFS: excluded by radar flag and by the static list 52-144 (`autochannel.StaticDFS`) unless "Allow DFS channels" is on. Weather channels 120-128 are always out. A channel the device reports `unavailable` is never a candidate. Unreadable state means every DFS channel is unavailable.
- Storage: `wifi_auto_channel_settings`, `wifi_channel_state`, `wifi_channel_changes`. Revert uses the same write path.
- Radar history (audit m6): `applyRadarRepeat` marks a DFS channel `Radio.RadarRepeat` when the stored radar record (`wifi/radar_event`) has count >= 2 and `last_seen` within 14 days; `Usable` then refuses any block holding it. 2.4 GHz planning and peak-hour busy weighting (m7) are not built.
- API: `GET/PUT /api/wifi/auto-channel` (PUT admin, audited), `POST .../preview` (writes nothing), `GET .../changes`, `POST .../changes/{id}/revert`.

### Channel congestion

`GET /api/wifi/channel-congestion` reads the stored channel scans and radio settings only; it never contacts a device. Each device gets one section per band with one tile per channel: fill height and colour show busy percentage, the current channel is outlined, and estimated bars use a hatch. Measured busy time comes from the stored survey; channels without a survey use the same neighbour signal weight as the auto-channel planner. The Channels tab shows the large card with device pills, summary pills, channel lanes, a spectrum strip and busiest/clearest/current insight cards. The Networks tab's **Air around you** card shows a compact preview and links to Channels. Any role can read it.

### DFS (R12 and the DFS gate)

The DFS gate `dfsUnlocked` is open. Regulatory design and India detail are in [dfs.md](dfs.md).

- Radar events (R12): read from `logread` `DFS-RADAR` lines (hostapd lines only) and per-channel DFS state. Stored as volatile facts. The advisor warns after 3 or more hits on a DFS channel. Nothing moves by itself.
- A DFS apply arms a 180 s window and polls hostapd until each interface is `ENABLED`. A drop on any other radio rolls back at once. A DFS change on a radio with an uplink or mesh link is refused.
- Editor and picker: DFS channels need the "Allow DFS channels" switch. 6 GHz has no DFS.
- India (IN): a radio whose region is `UNSET` or `unknown` refuses DFS. Simple shows one plain line. See [dfs.md](dfs.md).

### Schedules and smart-home preset (R10, R11)

- On-times per network (`/api/wifi/schedules/{ssid}`), opt-in. Apply writes one tagged block into `/etc/crontabs/root` with BusyBox tools, so it runs without OpenManage. A timed pause adds one self-removing resume line. Cron commands must not contain `#`.
- Smart-home preset (`/api/wifi/smart-home/preview` and `.../apply`): 2.4 GHz, `ieee80211r=0`, DTIM 3. A new network is `psk2` with optional PMF; an existing network keeps its encryption and key (never downgraded, SAE keeps its PMF) and only options that differ are written. It never writes `bss_transition` on basic wpad, because that breaks the radio. Apply runs through the staged apply (`applyVLANOps`: baseline snapshot, 60 s rollback, fresh read-back, confirm) under the per-device AP lock, one access point at a time; the first one that does not confirm stops the run and the rest are "not attempted". Stopping the 5/6 GHz copy of an existing network needs the `disable_other_bands` opt-in. The new password is a secret op value, shown once. The primary home SSID is refused.
- The advisor flags risky smart-home settings (`sae`, `ieee80211w=2`, `ieee80211r=1`, `legacy_rates=0`).

### Roaming advisor (R5)

`GET /api/wifi/advisor` computes read-only suggestions from hourly signal summaries (30 days), roaming history and config snapshots. Rules cover sticky clients, weak coverage, AP overlap, ping-pong and channel clashes. Device types (`wifi_client_types.go`) group roaming by type. Ping-pong warnings, per-client bounce flags, learned-roaming bounce counts and the Wi-Fi score's ping-pong metric only look at static devices; phones, tablets and laptops are ignored because roaming is normal for them. Each setting suggestion carries `fix` (items of the optimize preview, or `why` not), filled by `buildAdvisorRadioPlan`; the card's Review runs that preview and shows only those items. Plan rules: never lower an AP that a sticky finding moves devices to, or that a weak-coverage finding names; 2.4 GHz moves only to 1, 6 or 11. The advisor API ignores history from before the newest applied radio or roaming change on an AP. An optimize run previews one roaming run per SSID, a 3 dB power drop (floor 6 dBm) and channel moves, then applies one item at a time, APs first, stopping at the first failure.


Client makers come from the bundled IEEE OUI database (`oui.go`, `oui_data.tsv.gz`: MA-L, MA-M and MA-S, no network call). The server resolves the maker from the sealed full MAC when the key is available, so MA-M and MA-S prefixes work, and falls back to the masked hint and a clear device name. The server returns a short maker name; `BrandBadge` shows the brand logo for common makers and a neutral initial badge for unknown ones. The same maker and badge appear on Wi-Fi clients, Home connected devices, device pages, Usage, the Map device list, the topology graph, IPAM holders and the ping sweep.

### Networks marked "Never add roaming" (`wifi_roaming_excluded`)

Every roaming finding, count and writer obeys the mark:

- Poll rows keep the network name (`ssid` on state, events and hourly signal). `loadRoamSkip` (`roaming_skip.go`) says which client hours and roams are on a marked network; rows without a name count as the client's current network.
- The advisor's roaming rules run on `Input.RoamingOnly()` (sticky, overlap, ping-pong, device types, learned settings, usteer auto-tune). Coverage, channel and radar rules use everything.
- Per-client diagnosis, the digest's Wi-Fi trouble list, the Wi-Fi score's ping-pong and the Roams tab skip the same rows.
- The roaming check drops the network's issues. Setup, roaming profile and the 802.11k/v opt-in leave it alone.
- usteer setup writes `ssid_list` with the other networks (and `om_ssid_list=1`, so only a list OpenManage wrote is removed later).

Neighbour report sync is reported as not running only when every access point's stored fact says so; never read means no claim.

### Room calibration (R6)

An admin or operator calibrates a tracked device while standing in a room. Each capture reads every device with Wi-Fi radios at that moment (`wifi_calibration_read.go`), because the client poll can be minutes old and usteer on an AP forgets a phone it only heard after about 2 minutes. The answer names each AP: heard, not heard, no usteer, or could not be read, and the dialog gives the next step. A capture that no AP heard is not stored. One heard by a single AP is stored for the coverage model only; it does not count towards Ready and is dropped first. Three samples from two or more APs make a room Ready. Samples are stored as fingerprints in `wifi_room_samples` with no MAC, at most 30 per room. A match needs 3 fingerprints per room, at most 9 dB distance and a 2 dB margin. A manual room pin wins over calibration. The UI is on the map page ([map.md](map.md)).

### Home Assistant (R4, R7)

Two opt-in links, both off by default (Configuration > Home Assistant).

- R4 MQTT room counts: a retained count per room and HA discovery to one broker. Never MACs, names or per-device data. Outbound only. TLS on by default. Credentials encrypted. Disable clears the retained topics.
- R7 room hints: a read-only HA token. Hourly sync of areas, devices and entities. Wi-Fi devices with a MAC and an area become anchors that feed calibration. Zigbee presence sensors are display hints only. An anchor's mapped room wins over a pin and calibration.
- Migrations 038, 050 and 092 are additive. Rolling back loses settings and mappings, not device config.
- Not tested on a real HA or real APs.

### Kick a client (L18 base)

`POST /api/wifi-clients/{id}/kick` (`kick_client.go`) runs the typed operation `wifi_client_kick` on the AP and interface in `wifi_client_state`. It calls hostapd ubus `del_client` with `deauth` and reason 5. `ban_time` is in milliseconds; the API takes `ban_seconds` (0 to 3600) so "Block device" can reuse it, but the UI sends 0. With no ubus object it falls back to `hostapd_cli deauthenticate`, never with a ban. The MAC is opened from the sealed row on the server; the browser sends no address. One click plus a confirm; never automatic. UI: `KickClientButton` on the Wi-Fi Clients table and the device page "Connected now" list. Lab row open.

### Device detail drawer (B1-B3)

`WhyDrawer` (Wi-Fi & mesh > Clients > **Why?**) opens `DeviceDetailDrawer`: Signal, Roams, Data, Why & health tabs. Drawer on desktop, bottom sheet on phone. All reads come from the store, with a 60 s browser cache per client and tab, and no new poll or device read.

- **Signal**: `GET /api/wifi-clients/{id}/signal?range=24h|7d` (`client_signal.go`) merges `wifi_signal_hourly` into at most 168 hourly points (median dBm from the histogram, min and max, link rate, retry %). Simple shows a sentence and band. Expert adds the chart and numbers.
- **Roams**: `GET /api/wifi-clients/{id}/roams` (`client_roams.go`) returns the newest 50 roams from `wifi_client_events` inside `roam_history_days`, roams per day, ping-pong count, time on each AP. Clients now on a marked network show a notice and no bounces.
- **Data**: `GET /api/wifi-clients/{id}/usage?days=7|30` (`client_usage_daily.go`) sums `usage_client_hourly` or `usage_device_hourly` into at most 30 days. Without nlbwmon the tab says so and links to Usage.
- **Sites** (B4): opt-in `site_history_enabled` (Settings > General > Sites visited, default off). `GET /api/wifi-clients/{id}/sites` reads `usage_site_daily` (main domain only, HMAC client key, top 20 per device per day, 14 days, 5,000-row cap) and needs `get_client_usage`. Per-device exclude in `usage_site_excluded`; `DELETE /api/usage/sites` clears all. Rows are folded from the existing flows read, never an extra poll. Read time groups hosting domains into owner rows. The response carries the last reading's name source and why bytes may be uncounted (memory only). The router log parser gives CNAME chain addresses the name asked for. Client lists link client names to details and access point names to the device page (`ClientLinks.tsx`).
- Build screenshots: `designs/ui-v3/device-detail/`. Lab UI run open for Sites.

## Open work

| id | item | needs |
| --- | --- | --- |
| W1 | Real AX23 and real-hostapd tests: auto channel, roaming, usteer, client placement | Saturday AX23 list: parse real `iw` output; confirm a scan does not drop a phone for long |
| W2 | Learned roaming: transmit power | Add tx power to the advisor first |
| W3 | Usteer opt-in switch "Let OpenManage manage steering" (decision 7c) | Owner go-ahead; then preview, backup and undo like other changes |
| W4 | Real HA and real AP test for R4, R7 | A lab HA instance and a real AP |

## Decisions

- 7: usteer observe-only by default; `hard_kick` off and acknowledged. In force. The original wording is not in the repo; behaviour is in `wifi_usteer.go`.
- 7b: auto-tune is bounded to one small step per day and pauses on trouble. In force. Same note as 7.
- Apply suggestion: `POST /api/wifi/usteer/tune/apply` decodes only `setting`, `new_value`, `reason` (unknown fields rejected); the UI must not post the whole suggestion.
- 7c: one opt-in switch for usteer. Not built.
- Non-goals: 2.4 GHz channel changes, channel width, transmit power auto-tuning (except the advisor power step), per-client steering, any device that is not an enrolled AP.

## Progress while applying

Apply to APs records a `long_jobs` row with one entry per access point and its current step. `LongJobProgress` reads it, so the view survives a reload.

## Band and channel per client

`ubus call hostapd.<iface> get_clients` answers with `freq` (MHz) next to the clients, so the client poll needs no extra command. `wifiBandChannel` turns it into band and channel (2.4, 5 and 6 GHz). A frequency change moves the state version, so open pages re-read. A client that is not connected, or whose reading is older than two poll intervals, gets no band or channel: nothing is better than a wrong one. The web helper `bandChannel.ts` words it everywhere. The Topology radio label prefers this channel over the stored radio setting.

## Neighbour check

`wifi_heard.go`. "Status up" does not prove a radio is on the air, so other access points listen for its beacons.

- Listening is the AP neighbour read (`ap_readings.go`) with `iw scan ap-force`; mac80211 refuses a scan on a beaconing AP without it. A radio with any station (clients, mesh, uplink) is never scanned. DFS radios may refuse to leave their channel; that reads as unknown.
- When: hourly in the router's learned quiet hours (else 03:00 to 06:00), hourly elsewhere only to confirm one first miss, and on a health check (up to 3 neighbours).
- Normal picture: a neighbour counts after 3 reads over at least 20 hours. Two misses in a row, or two reads 15 dB below usual, by every counting neighbour that listened in the last 48 hours, is a warning. One that still hears it is enough to be fine. A miss counts only when that listener's scan of the band returned something. Not heard for 7 days: forgotten.
- Never heard, one access point, not scanned: unknown, not a fault. A channel other than the set one is shown as text only (radar fallback is normal).
- Warns only (attention item, health row `wifi_heard`). Auto-repair does not read it. Off switch: user fact `wifi_listen_off`.
