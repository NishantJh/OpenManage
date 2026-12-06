# Wi-Fi: roaming, channels, floor plan

Part of the plan · all docs

Roaming profile, learned roaming, auto channel, schedules and smart-home preset (planned), floor plan and Home Assistant.

Contents:

- [Wi-Fi roaming profile](#wi-fi-roaming-profile)
- [Learned roaming settings (R8)](#learned-roaming-settings-r8)
- [Auto channel by congestion (design)](#auto-channel-by-congestion-design)
- [Wi-Fi schedules and smart-home preset (R10, R11)](#wi-fi-schedules-and-smart-home-preset-r10-r11) (planned)
- [Device location map: design](#device-location-map-design)
- [Home Assistant room presence (plan.md Section 12, R4)](#home-assistant-room-presence-planmd-section-12-r4)
- [Design notes: 4. Roaming: R7 and R8 detail](#design-notes-4-roaming-r7-and-r8-detail)


## Wi-Fi roaming profile

Status: R1 implemented, awaiting review (plan.md Section 12). The Configuration page has a "Roaming profile" panel under the roaming check. It turns on the standard roaming helpers for one SSID on every access point that offers it, with a backup and one-click undo.

### What it sets

Per access-point `wifi-iface` section that offers the chosen SSID (access-point mode, not disabled):

| Option | Value | Why |
| --- | --- | --- |
| `ieee80211r` | `1` | 802.11r fast transition |
| `mobility_domain` | same four hex characters everywhere | clients can only fast-roam inside one domain |
| `ft_over_ds` | `0` | over-the-air fast transition; the more widely compatible mode |
| `ft_psk_generate_local` | `1` (PSK networks only) | derives the keys on each AP, so no r0kh/r1kh lists are needed |
| `ieee80211k` | `1` | neighbour reports (OpenWrt also enables the RRM neighbour and beacon reports) |
| `bss_transition` | `1` (full hostapd only) | 802.11v BSS transition. There is no `ieee80211v` option |

Options already at the wanted value are left alone. AP-side minimum-signal kicks (`rssi_reject_assoc_rssi`) are not offered: sources report sticky clients and reconnect loops.

Mobility domain: if every section being changed already shares one explicit domain it is kept; otherwise the OpenWrt default is used, the first four hex characters of `md5(ssid + "\n")` (`echo "$ssid" | md5sum | head -c 4`), so access points that relied on the default do not change. The preview shows it.

### Which access points qualify

- Security must be a personal-passphrase mode: `psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` (with `+cipher` suffixes). Enterprise (EAP) fast roaming needs key holders and is refused. For SAE networks `ft_psk_generate_local` is not set (hostapd.sh defaults it to 0 for `sae`, and derives the keys from the network key).
- The installed hostapd/wpad package is read live from the access point in the same verified SSH session as its configuration (one extra read-only inventory command), never from a stored firmware inventory:
  - full (`wpad-openssl|wolfssl|mbedtls`, `hostapd-*` equivalents, `wpad-mesh-*`): 802.11r, k and v.
  - basic (`wpad-basic-*`, `hostapd-basic-*`): 802.11r and k. These builds have `CONFIG_IEEE80211R` but not WNM, so 802.11v is not set and the preview says so.
  - mini (`wpad-mini`, `hostapd-mini`): no fast roaming. Skipped.
  - unknown, no wpad/hostapd installed, or an unreadable package list: skipped, with the live reason.
- Where a better package would unlock options, the preview entry carries `package_upgrade` (`from`, `to`, `unlocks`), for example `wpad-basic-mbedtls` to `wpad-mbedtls` unlocking `bss_transition`, and the UI says installing it will be offered in a later update. The preview also shows the same live read's free flash and available RAM (which backs `/tmp`). The package swap itself is not part of R1; it is a separate staged phase (R1b).

### Roaming check

`GET /api/wifi/roaming-check` compares each device's latest saved snapshot. "Check again" uses `POST /api/wifi/roaming-check/refresh`, which reads `uci export wireless` live from every enrolled device (three at a time, 20 second budget) and stores nothing: no snapshot, drift entry or history. The report says `live: true`, `checked_at`, `live_devices`, and `stale_devices` (`device_name` and `captured_at`, or null when no snapshot exists). A device that cannot be read keeps its last saved snapshot and is named in `stale_devices`, so the page never silently mixes live and saved data. The initial page load and the roaming-profile network picker still use saved snapshots, which is why both views say so.

### Flow

1. Preview (`POST /api/wifi/roaming-profile/preview`, returns 202): in the background every enrolled device is read over verified SSH (live `uci export`, 4 at a time, 5 minute budget) and membership is decided from the live configuration, so an AP that started offering the SSID after its last snapshot is included. Snapshots only fill the SSID picker. The result is compared, one ordinary settings-batch preview per access point is stored with its own base-version check, plus one run row holding the plan and the backup of every changed option (old value or "absent"). Nothing is changed. The batches are stored unacknowledged. A device that could not be read is listed as `unreadable` with a warning, and Apply is blocked until a new preview reads it.
2. One tickbox: "each access point's Wi-Fi restarts briefly and devices reconnect". Apply records the acknowledgement on the batches and starts the run.
3. Apply runs in the background, strictly one access point at a time through the existing batch engine: rpcd session, staged UCI, apply with the 60 s rollback, read-back over a fresh SSH connection, confirm, audit. The first failed or rolled-back access point stops the run; later ones are marked not changed and the result lists which were. If an access point changed after the preview, its batch fails without staging anything and the run stops.
4. Undo (`POST /api/wifi/roaming-profile/{run}/undo`) rereads each changed access point, restores the backed-up values and deletes options that were absent, with the same sequential rule, and is recorded as a separate `undo` run. Options someone changed after the apply are flagged in the run warnings and still restored. An older run cannot be undone while a newer active run for the same SSID exists. Undo also prepares in the background; if an access point cannot be reached the undo run ends failed before anything changes. If the 45 minute run limit ends a run between access points, it finishes as partial (or failed if none changed) and the rest are marked not changed.

Only one roaming run can be applying at a time (a partial unique index); a run interrupted by a restart is marked failed after 50 minutes and each access point's own rollback timer has already restored it.

### Option deletion

The settings batch engine now accepts `remove: true` on a change for fields marked removable (only the roaming options). It stages rpcd `uci delete` with `{config, section, option}` using the fixed `uci_delete` operation (rpcd's `rpc_uci_delete` deletes the named option and returns not-found when it is absent, so a removal is only accepted for an option present at preview and rechecked just before applying). Read-back requires the option to be absent. Setting an empty value is never used.

### Risks

- Some older or IoT devices fail to connect when 802.11r is on. Keep a separate non-roaming SSID for them if needed. The preview always shows this warning.
- Each access point restarts its Wi-Fi once; clients on it reconnect.
- Access points skipped by the profile keep their old settings, so moving between them and the others is a normal reconnect.
- Rollback of the migration: `roaming_profile_runs` is additive; older app versions never read it. Dropping it loses only the history and undo backups, not device configuration. A batch row with `remove: true` read by an older app version fails its validation and is not applied.

### Sources

OpenWrt 24.10 `package/network/config/wifi-scripts/files/lib/netifd/hostapd.sh` (UCI options, defaults, FT key derivation) and the `package/network/services/hostapd` Makefile and build configs (`wpad-basic*`: `CONFIG_IEEE80211R` without WNM; full builds: both; `*-mini`: neither). rpcd `uci.c` for `delete` semantics. Network targets: only enrolled devices that carry the SSID, over SSH port 22 with the pinned host key.

## Learned roaming settings (R8)

Advice only. `GET /api/wifi/roaming-learned` (admin, operator) reads the hourly signal summaries and roaming history that the advisor (R5) uses, over the last 30 days. It contacts no device, writes nothing and adds no table (no migration).

- **Collecting data:** no suggestion until there are at least 3 days of signal history, 10 roams and 3 devices that roamed. The panel shows the progress.
- **Suggestion:** once ready, if there are back-and-forth roams or client-hours stuck on a weak access point, it suggests the R1 roaming profile (802.11r/k/v) for each network (personal security, 2 or more access points) that has no applied profile. Evidence is shown. Applying goes through the Roaming profile panel: preview, one confirmation, backup, undo.
- **Before/after:** for the newest applied, not undone, profile run per network: trouble per day (back-and-forth roams plus stuck client-hours) in the 7 days before versus since. A verdict (better, worse, similar, at 20 %) needs 3 days of history after the change. Signal history is not stored per network, so the figures cover all networks.
- **Not included yet:** transmit power.

### 802.11k neighbour sharing and usteer steering (built)

Enabling steering on **Wi-Fi > Roaming** ("802.11k neighbour sharing and usteer steering") lets OpenManage install and configure both `usteer` and `nrsyncd` on each enrolled Wi-Fi device (`POST /api/wifi/usteer/setup`, APs before router, storing `services / usteer setup` and `wifi / neighbour sync` records with per-device Retry, and ingesting the resulting config export so `/etc/config/usteer` changes do not trigger outside-change drift alerts). Default is observe-only plus optional soft 802.11v hints (`ask_to_move`) and band steering (`band_steering`); `hard_kick` is off by default and requires explicit acknowledgement. `suggestUsteerTuning` surfaces a bounded `usteer_suggestion` once enough data is collected (`POST /api/wifi/usteer/tune/apply`, `POST /api/wifi/usteer/tune/{id}/undo`), waiting at least 3 days after any applied step so stale history cannot trigger repeated daily steps. Optional daily `auto_tune` claims its 24 h slot atomically in PostgreSQL, applies at most one small threshold step per day (never enabling `hard_kick`), and pauses itself with an audit event if trouble worsens after 3+ days. The **Wi-Fi > Networks** Suggestions card exposes `"Fix roaming automatically"` to jump directly into the preview/confirm/apply/undo optimize flow.

Not yet checked against real APs (Saturday AX23 validation).

## Auto channel by congestion (design)

Status: built (plan.md pillar 4, item R9): backend and the Auto channel panel on Configuration. Real-device check pending (AX23, Saturday 2026-11-07).

An optional, off-by-default switch in the Wi-Fi section. When on, OpenManage re-picks the 5 GHz and 6 GHz channel of each access point radio every hour, based on how busy each channel is, and coordinates the fleet so neighbouring access points avoid each other. 2.4 GHz is not touched (only 3 usable channels; changes there rarely help and break more clients).

### Opt-in and wording

A channel change makes that radio's clients drop and rejoin for a few seconds. The switch is the opt-in; there is no other prompt. The text beside it says plainly: "Turn on to let OpenManage change 5 GHz and 6 GHz channels by itself, up to once an hour. Each change briefly disconnects devices on that radio. SSIDs and passwords never change." Choosing the switch does not enable it at once: a confirm box opens with the drop warning: "Devices connected to a radio will lose Wi-Fi for a few seconds each time its channel changes, and on a DFS channel (if allowed) for about a minute. This can happen at any hour unless you set quiet hours." The admin must tick "I understand devices will briefly disconnect" before the Enable button works. The server also rejects enabling without that acknowledgement (`acknowledged_drop: true` in the PUT), and the stored settings record who acknowledged and when. The same warning stays visible under the switch while it is on, and each history row says "devices on this radio reconnected".
Off means no scans and no writes. Turning it off keeps the channels as they are; the history page can restore the previous value of any change. Admin role only; every change and every switch flip is audited.

### Data (read-only, per radio)

Over the existing pinned SSH session, once per cycle and radio:

- `iw phy <phy> info`: allowed channels with their regulatory flags (disabled, no-IR, radar-detection). This is the only source of candidate channels, so the country setting and regulatory limits are enforced by the device, never by us. Width comes from the radio's existing `htmode`; a candidate must fit that width (for example an 80 MHz block).
- `iw dev <iface> survey dump`: busy and active time on the current channel (the survey only covers channels the radio has visited).
- `iw dev <iface> scan`: neighbouring BSSIDs with channel, signal and, when reported, width (an 80 MHz neighbour counts on all four of its channels). Reads are two-phase: a list-only operation first, then a scan of only the radios that are eligible (5 GHz or 6 GHz access-point radios) and have at most 3 devices connected; busy radios are skipped with the reason shown. A scan makes the radio leave its channel for a moment, which is part of what the switch consents to. Scans run only while the switch is on and never in quiet hours. Just before each access point is written the cycle re-reads the enabled setting, quiet hours and DFS permission, and re-counts connected devices, so turning it off (or a device joining) stops or defers a cycle that is already running. The main router's own Wi-Fi radios are included (many homes have Wi-Fi on the router): all enrolled devices are read, access points first and the router last, with the same opt-in, DFS, client and rollback-confirm rules. A device with no Wi-Fi radios (a router without Wi-Fi), or only turned-off radios or radios with every network disabled, is passed over quietly: nothing is run on it and nothing is listed or warned about. A radio that also carries a wireless uplink is skipped on any device and the reason is shown. "Check now" also honours quiet hours, and it and Revert get a 4 minute request deadline because scans and the rollback window outlast the normal 25 seconds.
- Our own radios are recognised by BSSID (from `iw dev`), so fleet APs are not counted as foreign noise.

Parsing is a pure function with fixture tests, so no device is needed to test it. Scan results are not stored: the stability memory is the per-radio streak (the same target proposed on consecutive cycles), kept in `wifi_channel_state`.

### Scoring and fleet coordination

For each radio and each allowed candidate channel, a cost: the sum over foreign networks overlapping the candidate of a weight rising with signal (strong neighbour counts much more than a faint one), plus the measured busy percentage when it is known (current channel only, or visited channels). Lower is better.

Fleet step: radios are decided one at a time, worst first. A channel already chosen for another fleet radio that this radio can hear (seen in its scan, or both APs hear the same clients) is added as a heavy neighbour. APs that cannot hear each other may reuse a channel. This reuses the "can hear each other" evidence already used by the advisor (`channelClashes`). Within one cycle only radios that are actually being written count as moved for the radios decided after them; a radio that is still waiting to confirm, cooling down or held back stays where it is. Within one cycle at most the planned changes are applied, sequentially.

### Hysteresis (no flapping)

A radio changes channel only if all hold:

1. Its current channel cost is above a floor ("actually congested").
2. The best candidate is at least 30 % cheaper and cheaper by a minimum absolute amount.
3. The same candidate won in the last 2 cycles (smoothing against a single noisy scan).
4. The radio has not been changed in the last 6 hours (cooldown), and not in the last 24 hours after a failed or rolled-back change.

So the hourly check mostly does nothing. The thresholds are constants in one place, covered by tests.

### DFS and radar

- Default: DFS channels are excluded, by the device's radar flag and also by the fixed list 5 GHz 52-144 (`autochannel.StaticDFS`, the one list that auto channel, the advisor and the settings editor call), because some regulatory domains report no flag (lab AX23 showed 52 unflagged). An admin tickbox "Allow DFS channels" (off) adds them.
- When allowed: weather-radar channels (120 to 128) stay excluded; DFS channels flagged by the device as unavailable (recent radar, non-occupancy period) are never candidates; the preview and text warn that a move to a DFS channel makes the radio silent for the channel availability check (about 1 minute), longer than a normal change. A radio already on a DFS channel is never moved because of radar events, since hostapd handles those itself; we only re-evaluate it on the next normal cycle.
- **Settings editor (built dark).** While the compile-time gate `dfsUnlocked` is false the editor refuses every DFS channel exactly as before. With the gate open, the same "Allow DFS channels" switch governs the editor: switch off keeps the refusal and says where to turn it on; switch on accepts a channel only when the live list allows it, its state is not `unavailable`, the width fits, and no weather channel is covered. The preview names the radio and the connected-device count (never a MAC) and says the radio is silent for about 1 minute; the normal client-drop acknowledgement is still required. The gate flips only after the lab timings (settings-full 5.6, ext-dfs).
- **No radar region (India, IN1, built dark).** The same channel-list read runs `iw reg get` and parses the radar region per phy (`ETSI`, `FCC`, `JP`, `UNSET`, `unknown`). A country whose block has DFS flags but no region tag prints `DFS-UNSET`; the kernel then has no radar rules and a DFS channel cannot start (lab AX23, country IN). With the gate open the editor refuses a DFS channel at preview with the country named ("this device's country (IN) has no radar rules in its regulatory database..."), and auto channel marks every DFS channel unavailable even when the switch is on. An unreadable answer fails closed. The region is stored with the radio state (`wifi_channel_state.dfs_region`, `country`); the BSS state is still read live only during an apply. [dfs-india](dfs-india.md) IN1.
- **Plain India message (IN2, built dark).** When the API says a radio's country has no radar rules, Simple shows one calm line ("DFS is not available with your country setting. A fix is planned.") and hides the DFS switch, Expert names the `DFS-UNSET` fact and disables the DFS chips with the reason, and the Channels card row carries the same plain line. No raw `iw` text is shown. [dfs-india](dfs-india.md) IN2.
- **Apply with the gate open (DFS2, built dark).** A DFS batch arms its own 180 s window and polls the radio's hostapd state every 4 s until every interface on it reports `ENABLED`; every other radio and dnsmasq must stay exactly as before, and a drop there rolls back at once. `ENABLED` on another channel means hostapd moved the radio after radar: OpenManage confirms the change as it is, names the new channel in the outcome and stores the event through the existing radar read, never setting the channel again. A radio that never comes up rolls back and the outcome says the old channel was restored. A DFS change on a radio that also carries an uplink or mesh link is refused (the same rule auto channel uses), because that radio is the device's only network path. The BSS state is read live and not stored (device-data).
- **Switch and picker (DFS3, built dark).** While the gate is closed the Wi-Fi page and the device Settings tab are exactly as before. With it open, the one "Allow DFS channels" switch in Wi-Fi > Channels also governs the device Settings channel picker: 5 GHz DFS chips carry a "radar" badge and say about 1 minute, Simple hides them when the switch is off, and Expert shows them disabled with the reason. The apply card counts the radar check down ("Checking for radar, about 40 s") and then shows the plain result lines from DFS2. Weather channels 120-128 are never offered, and a channel the device reports unavailable is refused when the change is previewed.
- DFS state is read from `iw phy <phy> channels`: a channel the device reports as `unavailable` (radar non-occupancy period) is never a candidate, and when the state cannot be read at all every DFS channel is treated as unavailable (fail closed).
- **Radar events (R12, built).** The auto channel read reads radar lines from the device log (`logread | grep DFS-RADAR | tail -n 200`, stock BusyBox; `logread -e` is not a stock option) and the DFS state per channel (`iw phy <phy> channels`), and stores both in the Radio environment bucket (device-data 10.2: `wifi / radar event`, `wifi / DFS channel`); both are volatile facts, never change rows. A device without `logread` or a log with no radar lines stores nothing and is not an error. Only hostapd lines count (kernel drivers print the same marker for the same detection). The log is a ring buffer, so the count reads "at least"; `last_seen` keeps the stored time until the count rises, and rotated-out events disappear on the next read. The Wi-Fi page's Channels card shows "Radar seen 3 times on channel 52, last 2 min ago" on the radio's row (muted, no button); after 3+ hits on a DFS channel the advisor (`dfs_radar`) warns and suggests a free non-DFS channel, which Apply-all plans through the normal channel batch. Nothing moves by itself: no nightly reset to a pinned channel (dropped in the openUF review, decision 4); hostapd already leaves a channel on radar. The settings editor keeps refusing DFS channels while the gate is closed (lab timings pending).
- **WPA3 and open-encrypted (OWE) choices (built).** `wireless.<iface>.encryption` offers `psk2`, `psk2+ccmp`, `psk-mixed`, `sae`, `sae-mixed`, and `owe`. When stored `firmware_inventories` show a `-mini` or `-basic` hostapd/wpad package, SAE and OWE options are hidden in the UI (preserving any existing setting) and refused on preview/apply until upgraded to a full `wpad` build. Switching a passwordless interface (`none` or `owe`) to PSK/SAE when no passphrase is set is also refused. Selecting WPA3-only (`sae`) or `owe` displays a client-compatibility warning (naming stored smart-home client counts when present); WPA3-only is never pre-selected.
- 6 GHz has no DFS. Preferred scanning channels (PSC) are favoured as tie-breakers because clients find them faster. Radios without a 6 GHz channel list from `iw phy info` are skipped.

### Client protection

Skipped, with the reason shown, when: the radio has a wireless uplink or backhaul interface (`sta`, `mesh`, `wds`), because moving it would cut the access point's own link; the radio is disabled; or its channel option is not a plain number or `auto` we understand. A change is deferred while the radio has associated clients unless the current channel is badly congested (a higher second threshold); an empty radio is preferred. Optional quiet hours: "Do not scan or change channels between HH:MM and HH:MM" (server local time, off by default). Deferred changes retry next hour.

### Writing (Section 3 workflow)

Each change is an ordinary settings-batch change to `wireless.<radio>.channel` (an existing disruptive field), applied through the existing batch engine: live read, version check, staged UCI, apply with the 60 second rollback timer, read-back over a fresh SSH connection, confirm, audit. One access point at a time; the first failure or rollback stops the cycle and starts that radio's 24 hour cooldown. If a radio was on `auto`, the first change writes an explicit number (recorded as the old value, so revert restores `auto`). Only the `channel` option is written. SSIDs, passwords, encryption, `htmode`, country and power are never touched.

### Storage and scheduling

Additive migration: `wifi_auto_channel_settings` (single row: enabled, allow_dfs, quiet window, who acknowledged and when, last run), `wifi_channel_state` (per radio: streak, last change and failure times, last verdict), `wifi_channel_changes` (device, radio, from, to, time, score before/after, status, batch id). Rollback of the migration loses only history. The cycle runs from the existing monitoring scheduler under its lock, at most once per hour, and survives restarts (last run time is stored).

### API and UI

- `GET/PUT /api/wifi/auto-channel` (settings; PUT admin only, audited).
- `POST /api/wifi/auto-channel/preview`: a dry run that scans and shows what would change and why, writes nothing.
- `GET /api/wifi/auto-channel/changes`, `POST .../changes/{id}/revert` (revert uses the same write path).
- Wi-Fi section: the switch with the plain warning, the DFS tickbox, quiet hours, last run, per-radio status (current channel, cost, "kept: change too small" and similar), and recent changes with Revert.

### Build slices

1. Planner: scoring, fleet coordination, hysteresis, DFS filter, with unit tests on fixture data (no device).
2. Collector: `iw`/`iwinfo` parsers with fixtures, scan storage.
3. Settings, scheduler and apply through the batch engine, with fake-device tests.
4. UI and docs.

Slices 1 to 3 can be one backend PR, slice 4 a second.

### Validation

- Unit and fake-device tests in CI; lab step in the OpenWrt lab script where the simulated radios allow (scan output may be empty; the lab checks the write and rollback path only).
- Real device, Saturday AX23 list: parse real `iw phy info`, survey and scan output; one forced channel change with rollback-confirm; confirm clients rejoin; check DFS flags on the real radio; confirm a scan does not drop a connected phone for long.

### Non-goals

2.4 GHz, channel width changes, transmit power, per-client steering, any change on devices that are not enrolled access points.

## Wi-Fi schedules and smart-home preset (R10, R11)

Status: built (`093_wifi_schedules.sql`, `wifi_schedules*.go`, `wifi_smarthome.go`, `WifiScheduleDrawer.tsx`, `SmartHomeNetworkDrawer.tsx`, `wifi_advisor.go`). Owner of both is **Wi-Fi > Networks** (one place per Wi-Fi network, every AP the same).

### R10: on-times per network and "Pause now" (built)

- **What.** Each Wi-Fi network has weekday on-times (`GET/PUT/DELETE /api/wifi/schedules/{ssid}`, `POST .../apply`), plus timed `"Pause now"` (`POST .../pause`) and `"Resume"` (`POST .../resume`) inside the On-times drawer.
- **Opt-in & consent.** Off until set; the drawer displays `"Devices on this network lose Wi-Fi at the off time."` Saving writes the user-layer schedule (`ufWifiSchedule` + audit); applying writes one tagged block (`# BEGIN OPENMANAGE WIFI SCHEDULE <slug>`) into `/etc/crontabs/root` using stock BusyBox tools (`awk` + `uci` + `/sbin/wifi reload`) so it runs autonomously even if OpenManage is offline. A timed pause adds one resume line that removes itself (no `#` in cron commands: BusyBox crond cuts a command at it). Pause/Resume immediately toggles `wireless.<sec>.disabled` and ingests the live `uci export` via `ingestLiveExport(ingestSourceApply, ownChange=true)` so no false outside-change drift alert is raised. NTP/timezone warnings are surfaced from stored `system` config and live device clock checks.

### R11: smart-home preset and plain tuning advice (built)

- **Preset.** `"Add smart-home network"` on **Wi-Fi > Networks** (`POST /api/wifi/smart-home/preview`, `POST /api/wifi/smart-home/apply`): 2.4 GHz only, WPA2 (`psk2`), PMF optional (`ieee80211w=1`), fast roaming off (`ieee80211r=0`; 802.11v is off when `bss_transition` is absent, and the preset deletes it but never writes it, because `wpad-basic` rejects the key and then the whole radio fails to start), DTIM 3. Default creates a new 2.4 GHz network with a 20-character generated password passed over SSH stdin (`runWriteRaw`, never in argv/logs/DB) and displayed once via `SecretOnceCard`. Applying to an existing network refuses the detected primary home SSID, warns before disabling 5/6 GHz sections, and automatically excludes the smart-home SSID from `wifi_roaming_excluded`.
- **Tuning advice.** `smartHomeTuningAdvice` in `wifi_advisor.go` checks stored 2.4 GHz and smart-home SSIDs for risky settings (`sae`, `ieee80211w=2`, `ieee80211r=1`, `legacy_rates=0`) and surfaces one clear `smart_home_tuning` suggestion when found.

## Device location map: design

Status: approved 2026-10-23. The floor plan, client tracking, device names, poll status and roaming history are built (plan.md Section 8); the page is split into Map, Edit rooms and access points, and Room calibration tabs, with a bounded scrolling roaming history (2026-11-10). The lab test with a real hostapd, the privacy items and the optional room pin are still open. Sections below are the design record; the update at the end and the "as built" notes show what changed.

### Goal
On the Wi-Fi floor plan, show each client device as a dot in the room it is in: green = connected now, red = seen in the last 24 h but not connected now, gone after 24 h.

### Starting point
- #25 (draft): browser-only SVG coverage planner, local storage layout. Superseded by #26.
- #26 (draft, 43 commits, 1144 lines, CI not reviewed): persistent floor plan (rooms, walls, AP placements) in Postgres, plus manual `iwinfo` neighbour scans stored 30 days. Built on old main (6e6371b), so it needs a rebase onto current main (migrations 005-010 and the typed operation engine landed since). Its `iwinfo` ops are run as fixed commands; they should be re-declared in `operations.go`.
- Plan: rebase/reduce #26 to "floor plan + AP placement" as PR 1, then add client dots as later PRs. RSSI/heatmap parts of #26 are not needed for dots and can stay parked.

### 1. Placing a client in a room (accuracy honestly)
| Method | Needs | Realistic accuracy |
|---|---|---|
| A. Associated AP | which AP the client is on | Room-level only if each room has its own AP (or APs are in separate rooms). With one AP covering several rooms, you only learn "somewhere in the AP's zone". |
| B. Per-AP RSSI (several APs hear the client) | each AP reports signal for clients it hears (associated only, in hostapd/ubus; probe-request sniffing is not exposed) | Strongest-AP = A. Weighted centroid of 2-3 APs: roughly 3-6 m indoors, walls and phone orientation add large noise. Fine for rooms with different nearest AP, poor for adjacent rooms. |
| C. Trilateration | calibrated path loss per wall/floor | Needs a site survey; 5-8 m error typical in homes. Not worth it. |

Recommendation: **A + B-lite**. Place the dot in the room of the AP the client is associated with, and if a client is associated to one AP but a second AP in the same layout reports a materially stronger neighbour, still stay with the associated AP (clients roam to the strongest, so association already encodes that). Dot is positioned inside the AP's room, offset slightly so several clients do not stack. Explicit label: "Room is the room of the AP it is connected to". Where several rooms share one AP, the dot goes to that AP's room, and the user can optionally pin a device to a room manually ("my iPhone usually lives in Bedroom"); manual pin is only used for the disconnected (red) dot.
With Nishant's setup (home, iPhone, likely a few APs), expect correct room when each room's nearest AP is in or next to it; wrong or ambiguous in open-plan areas.
iPhone caveat: iOS "Private Wi-Fi Address" gives a per-SSID random MAC; it is stable per network, so tracking works, but resets if the network is forgotten. Phones sleeping Wi-Fi may appear disconnected while still in the room.

### 2. Data source on OpenWrt (typed ops only)
Two fixed read-only operations through the existing engine (no generic shell, bounded output/timeout):
- `wifi_ap_list`: `ubus list 'hostapd.*'` to find AP interfaces.
- `wifi_clients`: `ubus call hostapd.<iface> get_clients` for each interface returned by the allow-listed pattern `^hostapd\.[A-Za-z0-9_.-]{1,32}$` (name validated server-side, never user supplied). Returns client MAC, auth/assoc flags, signal (RSSI), rx/tx bytes.
- Plan image (built): the floor plan can have one background picture (PNG or JPEG, up to 5 MB and 8000 px a side) uploaded with `PUT /api/floor-plan/image` (admin/operator; `DELETE` removes it, `GET` serves it). It is stored in `floor_plan_image` (migration 018), its type is decided from the bytes (never SVG) and it is served with `nosniff` and a locked-down CSP. The layout keeps only where it sits (`image.x`, `image.y`, `image.width_m`, metres; height follows the picture's aspect). The UI sets the scale by typing the width in feet or dragging a corner; rooms and APs are drawn over it. A new picture lands on the top-left corner of the canvas. Every load also pulls the whole plan (picture, rooms, APs) back so its top-left-most item sits on the corner, which fixes layouts saved before this behaviour; this shows as unsaved changes until saved. Crop trims empty margins without changing the stored file: the layout keeps `image.crop` (`x`, `y`, `w`, `h` as fractions of the picture, each side at least 5%), `x`/`y`/`width_m` then describe the shown part, and a new upload resets the crop. Applying a crop, and the "Snap to corner" button, move the picture, rooms and APs together so the top-left-most of them sits on the corner. An older app version ignores `crop` and shows the whole picture. The picture must be at most 10:1 in aspect and its height on the plan at most 500 m. Rolling back the app loses the picture's placement if an older version saves the layout; the picture itself stays and comes back at the default placement.
- Device names (built): the same `wifi_clients` op also prints two capped side tables, `/tmp/dhcp.leases` (MAC and hostname) and `ip -4 neigh show` (MAC and IP). Names come from, in order: the user's label; the lease file of a device marked **DHCP host** (`PATCH /api/devices/{id}` with `dhcp_host`; leases from other devices are ignored; a router that is not an AP can name clients seen on any AP); reverse DNS (PTR) of the client's IP from the AP's neighbour table, private IPv4 only, 1 s timeout, at most 16 uncached lookups per poll, cached in memory (1 h hit, 5 min miss). Only plain hostnames are kept. A bridge AP may know few client IPs, so reverse DNS is best effort.
Run by the existing opt-in monitoring loop (same advisory lock, 3 workers), at the monitoring interval (suggest 60 s min; default 5 min), so no new service. Opt-in toggle `client_tracking_enabled` in monitoring settings, default off.

### 3. Storage and 24 h retention
One additive migration, `wifi_client_sightings`:
- `client_key` (HMAC of MAC, see 4), `device_id` (AP), `ssid`, `signal_dbm`, `first_seen`, `last_seen`, `connected bool`.
- Upsert one row per (client_key, device_id): update `last_seen` and signal while connected. When a poll no longer lists the client on that AP, mark `connected=false` (keeps `last_seen`).
- Display rule: green if connected in the latest poll; red if `last_seen` within 24 h; hidden otherwise. Prune rows with `last_seen` older than 24 h on every poll. Raw sightings history is not kept (just current state + last location), which is the smallest privacy footprint.
- Migration is additive; old app version ignores the table. Rollback loses only the transient sightings.

### 4. Privacy of MACs
- Store a keyed HMAC-SHA-256 of the MAC (key derived from `OPENMANAGE_ENCRYPTION_KEY`) as the identity; the raw MAC is stored encrypted (AES-GCM, same as snapshots) only so the owner can see and label it. API returns MAC only to admin/operator, masked (`aa:bb:cc:••:••:••`) by default; reveal on click is audited.
- Users label a device ("Nishant's iPhone"); unlabeled ones show as "Unknown device" with vendor-less masked MAC.
- Never logged, never in audit details. Feature off by default; 24 h hard cap; a "Clear client data" button deletes all rows.
- Home use caveat: guests' phones will appear as unknown dots; there is a per-device "hide" flag.

### 5. Dot behaviour
- Green: `connected` in the latest poll (age < 2x poll interval), shown at the associated AP's room. Hover: label, SSID, signal, connected-since.
- Red: not connected now, last seen < 24 h; positioned at last known AP room, tooltip "last seen 3 h ago in Bedroom".
- Hidden: last seen > 24 h, or user hid it. Dot reappears green if it reconnects.
- Roaming: when it moves between APs the dot moves to the new room on the next poll (up to one interval of lag).
- Legend shows "estimated from the connected AP, not measured position".

### PR breakdown (small, no new services)
1. Rebase floor plan from #26 onto main (layout + AP placement only, DB-persisted, audited). Replaces #25/#26.
2. Client tracking backend: ops, migration, monitoring hook, retention, tests (lab test with `get_clients`).
3. UI: dots, legend, labels, hide/clear.
4. Optional: manual room pin, weighted-centroid refinement if you want sub-room placement.
Avoids RADIUS files (radius*.go, eap.go, network_users.go, WifiSection.tsx). New code in `wifi_layout.go`, `wifi_clients.go`, `floorplan/MapPage.tsx`; touches `monitoring.go` lightly.

### Questions for Nishant (answered)
1. "Room of the connected AP" is accurate enough for now (answered in the update below).
2. Poll interval: 5 min default, adjustable from 60 s to 10 min (answered in the update below).
3. Supersede #25/#26 by a rebased PR 1: agreed.

### Addendum: does it need distance from the AP?
Not for room-level dots. Option A (room of the associated AP) needs no distance at all. Distance only matters if you want position inside or between rooms.
- **RSSI to distance** (log-distance path loss): d = 10^((RSSI0 - RSSI)/(10n)). Indoors n varies 2.5-4 and each wall costs 3-10 dB, so error is easily 2x the true distance. Phone orientation, a hand over the antenna, and iOS power saving swing RSSI by 5-10 dB. Usable only as "near / mid / far" from one AP, not metres.
- **Multi-AP fingerprinting**: record RSSI vectors from each AP while standing in each room (calibration walk, one sample per room), then match live vectors to the closest room (k-NN). Best accuracy for room choice in a house with 2+ APs (often 80-90% room-correct after calibration), but needs the calibration step and re-calibration if APs move. Needs the same client heard by several APs; hostapd `get_clients` only reports clients associated to that AP, so for other APs we would need beacon/probe reports (802.11k) which not all phones answer. iPhones do support 802.11k/v/r neighbour reports on some APs, but via `hostapd_cli rrm_beacon_req` it is fiddly and not default-on.
- **802.11mc FTM (fine timing measurement)**: true ranging, ~1-2 m accuracy. Needs AP and client support. iPhones do not expose FTM responses to APs for third-party use, and few OpenWrt APs support FTM responder in hostapd for stock builds. Not viable for an iPhone today.

Recommendation: ship A first (no distance). Fingerprinting (calibrated, optional "train this room" button) is the realistic upgrade if A is not accurate enough. Skip FTM and pure RSSI trilateration.

### Update 2026-10-23: Nishant's answer to Q1
Start with room-of-connected-AP; more precise location (fingerprinting) is a real later goal. AP association history is also wanted for roaming tests, so the 24 h rule applies to the map dots only, not to roaming history:
- Add `wifi_client_roams` (client_key, from_device, to_device, signal_dbm, at): one row each time a client's associated AP changes, plus first connect/disconnect events. Kept 30 days (matches monitoring history), shown as a per-client timeline ("iPhone: Hall AP -> Bedroom AP, 21:04").
- Also store RSSI with each association change so later fingerprinting has data to learn from.
- Privacy: still keyed-hash identity and masked MACs; "Clear client data" wipes both tables. Roam history retention is a documented, configurable setting (default 30 days, minimum 24 h).
- Defaults: 5 min poll, adjustable from 60 s up to 10 min if 5 min is too noisy (Nishant, 2026-10-23), #25/#26 closed after the rebased floor plan lands. Note a 5 min poll can miss quick roams; roam tests may want a 60 s poll.

- Poll status (built): the server remembers the outcome of each AP's latest Wi-Fi poll in memory (`GET /api/wifi-clients/status`: `ok`, a fixed `error` message, client count). The Devices panel names any AP that could not be read ("AP3 could not be read: ..."). Devices marked `wifi_absent` (no Wi-Fi by design, acknowledged on the device Overview) are left out of this list. The `wifi_clients` operation output limit is 1 MiB because hostapd prints a long block per client; a busy AP exceeded the old 64 KB and its poll was dropped silently. An access point with no SSH key stored is never polled, so the status also lists it ("no SSH key is stored"); otherwise a device that moved to it just turns red, "last on" the AP it left.

### Multi-AP placement (plan.md Section 12, R2 and R3; implemented, awaiting review)
Replaces "room of the connected AP" with "room of the AP that hears the client best" where the data exists. Read-only; no device is changed.

**Why usteer.** hostapd `get_clients` lists only clients associated to that AP, so it gives one signal per client. usteer (`openwrt/usteer`) keeps a table of every client any AP hears (probe requests and associations) and shares it between its nodes over UDP 16720 (broadcast/multicast), so each AP can report what the others hear. It is not in the default image. OpenManage installs it only after the opt-in switch (decision 7c), never otherwise.

**Requirements.**
- usteer must run on every device with Wi-Fi radios. Today it is installed by hand (`apk add usteer` on 25.12, `opkg install usteer` on 24.10, then `service usteer enable && service usteer start`). Planned (decision 7c): one opt-in switch, "Let OpenManage manage steering", and OpenManage then installs and sets up usteer itself on every device with Wi-Fi radios, through the package operations (apk or opkg by release), pushes a base config (network, thresholds off or soft), enables and starts the service, and verifies it with `ubus call usteer get_clients`. Access points added later get it automatically while the switch is on. Per-device result is stored; partial or failed devices show one attention card ("usteer not set up on AP2: reason, retry") and the rest keep working. Turning the switch off stops steering and offers (never forces) removal. Install and config go through preview, backup and undo like other changes.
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

### Roaming advisor (R5, built)

**List layout (2026-12-03).** One header row: sentence, primary "Make my Wi-Fi better", then a status line with "Updated" and a small Refresh. Findings with the same code, severity and suggested setting are grouped into one card (e.g. three "bounce between APx and APy" pairs): one title, the shared sentence once, a per-pair list, the suggested setting once, one Evidence fold-out holding every pair's evidence. Badges are the kit `StatusPill` with dot; the redundant "Setting" badge is gone (only "Physical" notes say a site change is needed). Evidence uses the kit `Disclosure`. Grouping is in `WifiAdvisor.tsx` (`groupSuggestions`, `sharedText`).

As built. Read-only advice; computing suggestions never contacts or changes a device. `GET /api/wifi/advisor` (any signed-in role) computes suggestions from three stored sources: the hourly signal summaries, the roaming history (`wifi_client_events`) and the latest config snapshots (channel numbers only, decrypted in memory). A separate admin-only `GET /api/wifi/advisor/radio-plan` builds the combined radio plan from those same snapshots; it also writes nothing.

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

### Room stays (R4, built)

As built. Read-only; it never contacts a device. Migration 038 adds `wifi_room_stays`: one row per period a tracked client was placed in one floor plan room (room ID, the room name when the stay opened, start, last seen, end; `ended_at` is null while open, and at most one stay per client is open). It is keyed by the hashed client ID like the other client tables, holds no MAC, and is removed with the client ("Clear client data") or after 30 days, in `pruneWifiClients` with the roaming history.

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

Home Assistant room counts built on the same placement are described in [home-assistant.md](#home-assistant-room-presence-planmd-section-12-r4).

### Room calibration and room pin (R6, built)

As built. Read-only toward devices. On the floor plan page (edit section), pick a tracked device that two or more access points hear and the room you stand in, then press Calibrate (`POST /api/wifi/calibration`, admin/operator). The device picker lists every connected tracked device with the number of access points that hear it; a device with fewer than two is shown but cannot be calibrated, with the reason. Each press confirms the sample count (for example "Sample 2 of 3") and the room row shows progress dots; at three samples the room is marked Ready, and more samples from different spots improve the match. The smoothed signal per access point is stored as one fingerprint in `wifi_room_samples` (migration 049): no client identity, no MAC, at most 30 per room, removed by Reset (`DELETE /api/wifi/calibration?room_id=`). `GET /api/wifi/calibration` lists samples per room (any role).

**Matching** (`matchCalibratedRoom`, run each placement round for connected clients): the live vector is the fresh smoothed readings (needs 2+ access points). A room needs 3+ fingerprints; its score is the mean absolute dB difference over shared access points of its 3 nearest fingerprints. The best room wins only if its score is at most 9 dB and it beats the runner-up by 2 dB; otherwise the room of the strongest access point is used as before. The result is stored in `wifi_client_state.est_room_id` and used by the map, room stays and Home Assistant counts. A room deleted from the plan is ignored. No extra hysteresis beyond the signal smoothing; not yet tested on real APs.

**Room pin.** `PATCH /api/wifi-clients/{id}` with `pinned_room_id` ("" clears). The pin is a manual choice: the dot, the room stay and the Home Assistant counts use it whether the device is connected or not, and it wins over calibration, a name guess and its access point. A pin to a room that is no longer on the plan is ignored. Home Assistant room counts use the same placement. A device that is a Home Assistant anchor with a mapped area is placed in that area's room ahead of the pin and calibration (see [home-assistant.md](#home-assistant-room-presence-planmd-section-12-r4)); only while the Home Assistant link is enabled and the anchor is not excluded.

**Focus from Usage.** `/floor-plan?device=<hashed client ID>` highlights one Wi-Fi device: its dot turns orange (the marker keeps its normal size) and a note says which device it is, or why it has no position (not seen for 24 h, hidden, no room, or an unreadable plan). `Clear` drops the query. Access points are not highlighted; their names stay plain text in Usage.

## Home Assistant room presence (plan.md Section 12, R4)

Optional and off by default. OpenManage publishes, for each room on the floor plan, how many
tracked Wi-Fi devices are placed there, so Home Assistant can show "people home" style sensors
or drive automations. Administrator-only settings: Configuration, "Home Assistant".

### What is sent

Per room, to the one MQTT broker you configure:

- `<topic prefix>/room/<room id>/count` (retained): the integer count of tracked devices
  currently connected and placed in that room, for example `2`. Rooms with nobody send `0`.
- `<discovery prefix>/sensor/openmanage/<room id>/config` (retained): the Home Assistant MQTT
  discovery config for one sensor per room (`state_class: measurement`, unit `devices`,
  `expire_after` 15 minutes, all under one "OpenManage" device).
- `<topic prefix>/test` (not retained): only when you press Send test.

Never sent: MAC addresses, device names, hostnames, labels, client IDs, signal figures or
anything else per device. The only per-device information that leaves OpenManage is that it is
included in one integer. Room IDs and names are the text you typed on the floor plan. Devices
hidden on the map are not counted. A device counts when it is connected and its access point was
polled recently (the same rule as the green dot), in the room of the access point that hears it
best after the placement hysteresis (R3).

Messages are sent when a count or the room list changes, and at least every 5 minutes. If
OpenManage stops sending, Home Assistant marks the sensors unavailable after 15 minutes. Counts
are published from the client tracking loop, so device tracking (switched on from the floor plan page) must
be on.

### Network targets

The feature reaches one host and port: the broker you enter (default port 8883 for TLS, 1883
without). It is outbound only. OpenManage never subscribes, never listens, and ignores anything
the broker sends. Each publish is one connection (connect, QoS 1 publish, disconnect) with an
8 s connect timeout and a 20 s limit for the whole cycle. After a failure it waits 2 minutes
before the next attempt, so an unreachable broker cannot stall the monitoring loop for long.

### Settings

| Setting | Notes |
|---|---|
| Enable | Off by default. Disabling stops publishing and clears the retained topics (see below). |
| Broker host, port | Hostname or IP address only; no scheme or path. |
| TLS | On by default. Certificates are always verified; there is no skip-verify option. Turning TLS off sends the password and counts in clear text and shows a warning. |
| CA certificate | Optional PEM for a broker signed by your own authority. It replaces the system roots. A public certificate, so the API returns it. |
| Username, password | Optional. Stored encrypted (AES-256-GCM with `OPENMANAGE_ENCRYPTION_KEY`, authenticated data bound to this setting). The API only says whether they are set. Leave the fields empty to keep them; "Remove" clears them. A password needs a username. |
| Topic prefix | Default `openmanage`. Letters, digits, `-`, `_`, up to four `/`-separated parts. |
| Discovery prefix | Default `homeassistant` (Home Assistant's default). |

#### Broker account

Two kinds of login work, depending on the broker:

- **Home Assistant user.** With the Mosquitto app's default `logins: []`, the app authenticates
  against Home Assistant's own user database. Create a dedicated user under Settings → People →
  Users (for example `openmanage`) with a username and password. Any active user is accepted:
  the account does not need to be an administrator, because it only publishes MQTT messages.
  `homeassistant` and `addons` are reserved for Home Assistant itself and cannot be used by a
  client.
- **Local MQTT login.** The Mosquitto app can also hold its own users (`logins:` in its
  configuration). Those are not Home Assistant users and need no Home Assistant account.

The Mosquitto app grants any accepted user full publish/subscribe access unless ACLs are enabled.
With ACLs, the OpenManage user needs read/write on the topic prefix and the discovery prefix;
`homeassistant` and `addons` keep their unrestricted access. Home Assistant's MQTT integration
connects with its own account, so nothing here changes how Home Assistant itself reaches the broker.

Ports: the app listens on 1883 without TLS, and on 8883 with TLS only when `certfile` and
`keyfile` are configured. A default install therefore needs port 1883 and TLS off. Use the Home
Assistant host's IP address; `homeassistant.local` is mDNS and does not resolve inside the app
container.

The audit log records each settings change (enabled, host, port, TLS, prefixes, whether
credentials were set or cleared) and each test, never the credentials.

### Status, test and disabling

The settings page shows the outcome of the last attempt: worked, or a fixed message such as
"the broker refused the username or password", "the TLS handshake with the broker failed" or
"could not connect to the broker". Messages never contain broker output or credentials, and
failures are logged without detail. Send test publishes one non-retained message using the saved
settings, whether or not the feature is enabled, so you can check the connection first.

Disabling, or changing the broker, credentials or either prefix, empties the retained discovery
and state topics of every room it published, using the old settings, if the old broker can be
reached. If it cannot, the list of published rooms is kept and the loop retries while the feature
is off and tracking is on. A room removed from the floor plan is cleared on the next publish.
After pointing at a different broker while the old one was down, the old topics cannot be
cleared and the list is dropped; clear them on that broker with any MQTT client.

While retained topics are still waiting to be cleared, a save that turns publishing off and also
changes the broker, TLS, CA, credentials or a prefix is refused (409). Disable first; once the
clear succeeds, change the broker.

### Why the Paho client

MQTT 3.1.1 over TLS with QoS 1 acknowledgements is easy to get subtly wrong by hand (packet
framing, keep-alive, acknowledgement handling, TLS dialling). `github.com/eclipse/paho.mqtt.golang`
is the Eclipse Foundation's reference Go client, widely deployed and maintained, with a small
dependency set (`gorilla/websocket`, `golang.org/x/net`, `golang.org/x/sync`). Only the plain
`tcp://` and `ssl://` transports are configured. Its logging is left disabled, so no connection
detail reaches the log. The alternative, hand-rolled protocol code, would be more code to review
than the dependency.

### Rollback

Migration 038 is additive. An older app version ignores `home_assistant_settings`. Rolling back
loses the settings only; retained topics already on the broker stay until cleared (turn the
feature off in a version that has it first, or clear them with an MQTT client).

### Update: placement hints from Home Assistant devices (plan.md Section 12, R7)

Separate from the MQTT room counts above, and opt-in. Configuration page, "Home Assistant room hints". Read-only: nothing is ever written to Home Assistant.

**Link.** Address (`http://host:8123` or `https://…`, no path or login) and a long-lived access token of a Home Assistant administrator (only administrators can list the registries). The token is sealed with the instance key (AAD `openmanage:home-assistant-api:v1`), never returned, never in the audit log. An optional private CA is supported; certificates are always checked. With plain `http` the token crosses the LAN in clear text (the form warns).

**Sync.** About hourly, and on "Read areas now" (works before turning it on), the app opens one WebSocket to `/api/websocket`, authenticates, runs `config/area_registry/list`, `config/device_registry/list`, `config/entity_registry/list`, and `get_states`, and closes. A device is an anchor when it is enabled, sits in a known area and has a `mac` connection. Only the keyed hash of the address (the Wi-Fi client key) is stored, in `ha_anchors`, with the device name. Areas that vanish, and anchors that vanish, are dropped with their fingerprints. Enabled Zigbee `binary_sensor` entities (occupancy, motion, or presence) on Zigbee devices without a `mac` connection are stored separately in `ha_zigbee_hints` (`092_ha_zigbee_hints.sql`) and surfaced as read-only presence hints on the Home Assistant card and the Map room detail panel (only while enabled); Zigbee sensors never enter `ha_anchors` or `wifi_room_samples`.

**Anchors.** Each HA area is mapped once to a floor plan room (`PUT /api/home-assistant/api/areas/{id}`; changing it drops that area's anchor fingerprints). While a non-excluded anchor with a mapped room is connected and two or more access points hear it, its signals are stored as one fingerprint in `wifi_room_samples` (`anchor_key`, migration 050), refreshed at most every 10 minutes. These count toward the 3 fingerprints per room and use the R6 matching unchanged. Exclude a device that moves (`PUT …/anchors/{id}`); that removes its fingerprint. Calibration Reset removes hand-made fingerprints only. Turning the feature off removes all anchor fingerprints.

An anchor is also a tracked Wi-Fi client, so its own mapped area places it directly: the Map shows it in that room, and the room counts and stays use the same room, **ahead of the room pin and calibration**. This is the administrator's manual choice and does not wait for a fingerprint match. It applies only while the link is on and the anchor is not excluded; a mapping to a room that no longer exists on the floor plan is ignored.

**Limits.** Endpoints are administrator only. A wrong area in Home Assistant gives a wrong fingerprint: check the list. Not tested against a real Home Assistant or real APs.

**Rollback.** Migrations 050 and 092 (`ha_zigbee_hints`) are additive. Rolling back loses the settings, the mapping, the anchor list, Zigbee hints, and anchor fingerprints; hand-made calibration stays.

## Design notes: 4. Roaming: R7 and R8 detail

- **R7:** OpenManage reads HA areas and devices (read-only API token, stored encrypted). HA Wi-Fi devices with a room (plugs, bulbs, TVs) are matched by MAC and become fixed calibration anchors, so calibration needs no walking around. Zigbee devices give room presence hints only. Each HA area is mapped to a floor-plan room once. Nothing is written to HA. Areas and device MACs are not in MQTT messages; expected from HA's WebSocket API (area and device registries), to be confirmed in design. Integrations that do not report a MAC cannot be anchors.
- **R8:** collect signal and roam data until enough exists (minimum days, roams and distinct devices, set in design), show "collecting data" until then, then recalculate roaming settings (802.11r/k/v, usteer thresholds, transmit power) and suggest them with evidence. "Apply to all APs" uses the R1 flow (one preview, one opt-in, backup, undo, per-AP rollback). After a change, compare roam quality before and after. Nothing applies by itself.
- **R1b:** typed per-AP upgrade to full wpad (opkg / 24.10 only; apk refused until redesigned).

- Setup plan and unused Wi-Fi (2026-12-06): `buildSetupPlan` skips radios, networks and the roaming/wpad hint when the device is `wifi_absent`, or when the device is already set up (adopt mode) and none of its AP networks is on. A network someone switched off is never switched on by setup. An already-named device (host name not `OpenWrt`) is never renamed. The restart confirmation is required only when a ticked item is not under `system.`; plan values read On/Off in the UI (`setupPlainValue.ts`). Best-practice Wi-Fi findings (`wifi_*`, `mesh_*`) are hidden for `wifi_absent` devices.
