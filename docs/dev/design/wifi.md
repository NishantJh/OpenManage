# Wi-Fi: roaming, channels, floor plan

Part of the plan · all docs

Roaming profile, learned roaming, auto channel, DFS, schedules, smart-home preset, floor plan, client tracking and Home Assistant links. Built features are summarised with a code pointer. Rules, open items and data facts stay here.

Contents:

- [Rules that hold](#rules-that-hold)
- [Roaming profile (built)](#roaming-profile-built)
- [Auto channel (built, dark parts noted)](#auto-channel-built-dark-parts-noted)
- [DFS (built dark, gate `dfsUnlocked`)](#dfs-built-dark-gate-dfsunlocked)
- [Schedules and smart-home preset (built)](#schedules-and-smart-home-preset-built)
- [Device location map and client tracking](#device-location-map-and-client-tracking)
- [Home Assistant](#home-assistant)
- [Open items](#open-items)

## Rules that hold

- Writes go through the settings batch engine: live read, version check, staged UCI, apply with 60 s rollback, read-back over a fresh SSH session, confirm, audit. One AP at a time. First failure stops the run.
- Auto-changes never touch SSIDs, passwords, encryption, `htmode`, country or power (except the advisor's optional power step, which is preview-gated).
- Every change needs an opt-in and a backup with undo.
- Any mode change that drops clients needs the explicit drop acknowledgement. The server enforces it too.
- Nothing applies by itself. Advice is read-only and computing it never contacts a device.
- Client identity is a keyed hash of the MAC. Raw MACs are not logged or put in audit details. API shows masked MACs; reveal is audited.
- Wi-Fi restarts on each AP once. Skip any radio that carries the device's own uplink (sta, mesh, wds).
- Only enrolled access points are written. 2.4 GHz is not auto-changed.
- Config changes on a device with an open firmware job are refused.
- Code: `cmd/openmanage/wifi_*.go`, `web/src/…/Wifi*.tsx`.

## Roaming profile (built)

Panel under Configuration > Roaming check. Turns on 802.11r/k/v helpers for one SSID on every AP that offers it.

- Sets: `ieee80211r=1`, shared `mobility_domain` (kept if all sections share one; else OpenWrt default from md5 of SSID), `ft_over_ds=0`, `ft_psk_generate_local=1` (PSK only; not for SAE), `ieee80211k=1`, `bss_transition=1` (full hostapd only).
- Eligibility: personal passphrase modes only (psk, psk2, psk-mixed, sae, sae-mixed). EAP refused.
- Package read live per AP: full build gets 802.11r, k and v. `wpad-basic-*` gets r and k only (no WNM). `wpad-mini` skipped. Unknown skipped. Preview shows `package_upgrade` where a swap unlocks options (R1b).
- Flow: preview (reads live, one batch per AP, nothing changed; unreadable AP blocks Apply) then one tickbox then apply one AP at a time then read-back. Undo restores backed-up values and deletes options that were absent.
- Removal uses `uci delete` (`remove: true`, roaming options only).
- Risks: some IoT devices fail with 802.11r on. Keep a separate SSID for them. Preview always says this.
- Sources: OpenWrt `hostapd.sh`, `wpad` Makefile build flags, rpcd `uci.c`.

### Learned roaming (R8, advice only)

`GET /api/wifi/roaming-learned`. Needs 3 days of signal history, 10 roams and 3 roaming devices. Suggests the roaming profile when ping-pong or stuck clients show. Before/after verdict needs 3 days after the change. Not yet: transmit power.

### 802.11k neighbour sharing and usteer (built)

Steering on Wi-Fi > Roaming installs `usteer` and `nrsyncd` per device. Observe-only default. `hard_kick` off by default and needs acknowledgement. Auto-tune is at most one small step per day and pauses itself if trouble grows. Not yet checked on real APs.

### Multi-AP placement and usteer data (R2, R3)

Placement uses usteer node data (UDP 16720 between APs, same L2 network). Installed by hand until the opt-in switch is built (decision 7c). Strongest smoothed AP wins with 6 dB hysteresis on 2 rounds. Confidence high at 10 dB lead, medium at 5, low below. Verified against fixtures and the lab shim only.

## Auto channel (built, dark parts noted)

Off by default on Wi-Fi. Re-picks 5 and 6 GHz channel hourly to reduce congestion. 2.4 GHz untouched.

- Opt-in: switch plus confirm box. Admin must tick "I understand devices will briefly disconnect". Server rejects enable without `acknowledged_drop: true`.
- Reads: `iw phy info` for candidates (the device decides regulatory), `iw dev survey dump` for busy time, `iw dev scan` only on eligible radios (≤3 clients, not in quiet hours). Scan results are not stored. Own BSSIDs are excluded from foreign noise.
- Scoring: foreign networks overlapping the candidate, weighted by signal, plus busy %. Fleet step decides worst radio first and treats fleet channels that neighbours can hear as heavy.
- Hysteresis: current cost above floor; best candidate ≥30 % cheaper and minimum absolute gap; same winner in last 2 cycles; 6 h cooldown, 24 h after a failure.
- Client protection: skip radios with uplink, disabled radios, unknown channel syntax. Defer if clients connected unless badly congested. Optional quiet hours (server time, off by default).
- Storage: `wifi_auto_channel_settings`, `wifi_channel_state`, `wifi_channel_changes`. Revert uses the same write path.
- API: `GET/PUT /api/wifi/auto-channel` (PUT admin, audited), `POST …/preview`, `GET …/changes`, `POST …/changes/{id}/revert`.
- Not qualified: real-AX23 check (parse real `iw` output, one forced change with rollback, phone stays connected through scan).

## DFS (built dark, gate `dfsUnlocked`)

- Default: DFS excluded by radar flag and by static list 52-144. Admin switch "Allow DFS channels" adds them. Weather radar 120-128 always excluded.
- Radar events (R12, built): read from `logread` DFS-RADAR lines and per-channel DFS state. Stored as volatile facts in the radio environment bucket. Advisor warns after 3+ hits. Nothing moves by itself.
- Gate closed: editor refuses DFS channels exactly as before.
- Gate open: DFS apply arms a 180 s window, polls hostapd `ENABLED`, rolls back other radios on drop. DFS change on an uplink radio refused.
- **India (IN):** regdb has no radar region (`DFS-UNSET`), so DFS cannot start. Editor refuses with the country named. Simple shows one plain line. Fail-closed when unreadable. See [dfs-india](dfs-india.md).
- DFS state unreadable: treat every DFS channel as unavailable.
- 6 GHz has no DFS. Preferred scanning channels favoured.

## Schedules and smart-home preset (built)

Owner: **Wi-Fi > Networks**.

- On-times per network (`/api/wifi/schedules/{ssid}`). Opt-in. Applies one tagged block to `/etc/crontabs/root` using BusyBox tools, so it runs without OpenManage. Timed pause adds one self-removing resume line. Cron commands have no `#`.
- Smart-home preset (`/api/wifi/smart-home/…`): 2.4 GHz, `psk2`, PMF optional, `ieee80211r=0`, never writes `bss_transition` on basic wpad (it would break the radio), DTIM 3. Password passed over SSH stdin, shown once. Refuses the primary home SSID.
- Advisor flags risky smart-home settings (sae, `ieee80211w=2`, `ieee80211r=1`, `legacy_rates=0`).

## Device location map and client tracking

Floor plan (rooms, walls, doors, AP placements, one background picture) saved in Postgres. Client dots: green connected now, red seen in last 24 h, hidden after.

- Client data: `wifi_clients`, `wifi_client_sightings`, `wifi_client_roams` (30 days), `wifi_client_signals` (24 h, no MAC), `wifi_signal_hourly` (30 days, histogram only), `wifi_room_stays` (30 days). "Clear client data" deletes all. Off by default.
- Reads: fixed ops `wifi_ap_list`, `wifi_clients` (hostapd `get_clients`, usteer node table, DHCP leases, neighbour table, wireless status). Output cap 1 MiB. Names from label, DHCP-host lease, or private reverse DNS.
- Placement: room of the AP that hears the client best, else associated AP. Calibration fingerprints (`wifi_room_samples`, ≥3 per room, ≤9 dB match, 2 dB margin) can override. Manual room pin wins over calibration. Confidence shown on the dot.
- Honest accuracy: room-level only. Walls, phone orientation and power saving move RSSI 5-10 dB. iOS private MACs reset when the network is forgotten.
- Room stays and roam timeline: derived per monitoring tick, 15 min unseen timeout.
- Focus from Usage: `/floor-plan?device=<key>` highlights one device.
- Not yet tested on a real hostapd or real usteer deployment.

## Home Assistant

Two opt-in links, both off by default. Configuration > Home Assistant.

- **MQTT room counts (R4).** Publishes per-room count (retained) and HA MQTT discovery to one broker. Never sends MACs, names or per-device data. Outbound only. TLS on by default, verified. Credentials encrypted. Disable clears retained topics. Unreachable broker keeps the list and retries.
- **Room hints (R7).** Read-only Home Assistant API token (admin). Hourly sync of areas, devices and entities. Wi-Fi devices with a MAC and an area become anchors and feed calibration. Zigbee presence sensors are display hints only, never stored as fingerprints. Admin maps each HA area to a floor-plan room. An anchor's mapped room wins over pin and calibration. Not tested on a real HA or real APs.
- Rollback: migrations 038, 050, 092 are additive; rolling back loses the settings and mapping, not device config.

## Open items

- Real AX23 and real-hostapd tests for auto channel, roaming, usteer and client placement.
- Saturday AX23 list (auto channel): parse real `iw` output; confirm a scan does not drop a phone for long.
- Learned roaming: transmit power not included.
- DFS gate: open only after lab timings (settings-full 5.6). India needs the regdb fix or a country change (see [dfs-india](dfs-india.md)).
- Usteer opt-in switch ("Let OpenManage manage steering", decision 7c): planned, not built.
- Non-goals: 2.4 GHz channel changes, channel width, transmit power auto-tuning (except advisor power step), per-client steering, any device not enrolled.
