# Device data: one store, one update path

How facts about devices enter the store, and how features read them. Rules in sections 3, 4, 8, 9 and 10 still apply to new code. Status is in [section 6](#6-slices). Items marked **planned** are not in code.

User pages: [devices](../features/devices.md), [backups and settings](../features/backups-and-settings.md).

## 3. Design

### 3.1 One store, split by kind of fact

Each fact has one owner. Pages and features read through the `devicestate` accessors. They do not open SSH for a stored fact and do not query another owner's table.

| Domain | Owner table | Notes |
| --- | --- | --- |
| Config (UCI) | `config_snapshots` | Newest row is the current config. Per-device cap = `monitoring_settings.snapshot_retention` (5-500, default 100), separate from the backup limits (`device_backups.source` = scheduled, manual or change, `device_backups.reason` = restore-point label for change backups, e.g. "Before firmware 25.12.6"; limits `backup_retention`, `backup_retention_manual`, `backup_retention_change`, each 1-20, pruned per source; pinned never pruned) |
| Facts (model, release, board, radios, packages, ports) | `device_records`, `device_port_counts` | Typed rows (section 10) |
| Which neighbour access points hear an AP | `device_records` (`wifi` / `heard by`) | Per listener and band: times heard, misses in a row, usual and last signal, channel. Built from idle-radio scans; kept 7 days after last heard |
| Broadcasting Wi-Fi networks | `device_records` (`wifi` / `on air`) | Sections with a hostapd object at the last client poll, plus radar-wait sections and since when. Older than 15 minutes means unknown |
| Device MAC | `device_facts` | Readers take the MAC here, not from ARP |
| Status | `devices.status`, `last_seen_at` | |
| Address mode | `devices.address_mode`, `follow_misses` | A follow-mode AP is found again after 3 misses |
| Clients | `wifi_client_state` and related tables | |
| Addresses (leases, neighbours) | `addresses / lease`, `addresses / neighbour` records (`stale` on a neighbour the kernel has not confirmed) | `device_observations` is **planned**, not in code |
| Links | `network_links`, `network_link_evidence` | Connections C1-C3 |
| Mesh groups | `mesh_groups`, `mesh_group_members` | Built. Written only by the user's commit |
| Internet health | `internet_health_samples` (loss, delay, jitter per gateway, 1.1.1.1, 9.9.9.9; one reading a minute per router; kept 7 days), `internet_health_settings` | Time series, not state. Speed comes from the stored SQM speed tests |
| Usage | `usage_counters`, `usage_hourly` (raw device-side rx/tx; the API swaps them on non-WAN ports) | Time series, not state |
| Country blocks | `geo_blocks` | OpenManage keeps the country list; the router holds only runtime nftables rules (no flash storage) |

Every row carries `read_at` and `source`. Sources: poll, backup, refresh, apply, rollback, restore, flash, preview, outside_change.

### 3.2 One update path

Ingest is `ingestConfigRead` in `devicestate_ingest.go`. For each part of a reading:

1. Compare the digest with the stored one. Unchanged: bump `last_verified_at` only. Changed: write a new row.
2. Config changed and not from OpenManage's own apply: mark drift.
3. Write one `device_changes` row per change, with a plain summary from `diffUCI`. Kept 90 days.
4. Invalidate the `/api/network-state` cache and bump `state_version`.

No other code writes these tables.

### 3.3 Every source goes through ingest

R-numbers in this table are store review items, not Wi-Fi R slices.

| Source | Rule |
| --- | --- |
| Backup | The same SSH session runs `uci export`, stored with source `backup`. |
| Status poll | Reads one digest per file in `/etc/config` (`sha256sum`, `md5sum` fallback). Only digests leave the device. Not `stat`, which stock OpenWrt lacks (R1). A changed digest triggers export and ingest with `outside_change`. |
| Check that cannot run | Stored as `device / config check` and shown. A read that cannot be stored uses reason `store_failed`. The next good store clears it (R20). A partial export is refused and changes nothing (R28). |
| Read during a change | Not stored while a change, restore or flash holds the device, unless it is OpenManage's own change (R5). |
| Churn | ARP changes do not move `state_version`. Lease changes do (R16). |
| Live reads | Keep the live read where safety needs it, then ingest. Triage and the batch preview check are exempt. |
| Writes with no read-back | Read the export (and packages, for installs) after the write, then ingest. Factory reset (`maintenance_ops.go`) has no store fact: the device leaves management; its audit note says `backup_on_file` (a backup under 24 hours old is required, plus the "I am at the device" tick). |
| Applies, rollback, restore, flash | Ingest with the matching source. |

### 3.4 Refresh buttons

One meaning everywhere: read the devices now. `POST /api/devices/{id}/refresh` and `POST /api/network-state/refresh` read, ingest and return `state_version`. Pages then re-read the store. No page keeps a live answer the store lacks.

### 3.5 Web: one provider at the root

`NetworkStateProvider` (`web/src/networkState.tsx`) is mounted in `App.tsx`. It polls `state_version` every 30 seconds and refetches the snapshot only when it moves.

### 3.6 Readers

Accessors are in `devicestate.go` (`stateConfigOf`, `stateConfigs`, `loadStateConfigs`). Parsed config is cached by snapshot ID and digest. Feature code never queries `config_snapshots`. The `a.state.Config(...)` accessor object in earlier drafts is not in code.

## 4. Safety

- Ingest never writes to a device. Scheduled jobs skip busy devices (`scheduledJobBusy`), so a read inside a rollback window is not stored.
- Secrets: `secretOptionName` decides by option name. Passwords and keys never land in records, summaries, logs or audit rows. Change lines show values to Admin only. Encryption key coverage: [operations](../operations.md#protect-the-encryption-key).
- Each probe record write overwrites only its own key (`ingestFactKey`). A config refresh never deletes probe results.
- Router setup returns its generated device password once and stores only "password set". The encryption key is a file outside the database. Wi-Fi key reveal writes a `wifi.key_reveal` audit row without the key.
- Sealed mesh keys never appear in a plan, audit event or log.

## 5. Fit with connections

`network_links` (C1) and `network_link_evidence` (C3, C3p) form the Links domain. The links API and `/api/network-state` read the same rows. Confirmed wiring overrides evidence. Contradictions raise a `conflict` ask card. See [connections](design/connections.md).

## 6. Slices

Status checked against code on 2026-12-08.

| Slice | What | Status |
| --- | --- | --- |
| S0 quick fix | Backup and Wi-Fi Refresh store what they read | Built |
| S1 ingest core | `devicestate_ingest.go`, `source` and `read_at`, `device_changes`, `diffUCI` summaries | Built |
| S1b typed records | Parser and typed records for wifi, network, addresses, firewall, system | Built |
| S2 facts | Typed `device_records`; MACs in `device_facts` (C9) | Built. `device_observations` planned |
| S3 outside change | Digest check in the status poll; attention card per change, on by default | Built |
| S4 live reads | Settings editor, topology, VLAN, Wi-Fi secret, mesh probe, writes with no read-back | Built |
| S5 one reader | Accessors (3.6) replace the 15 readers of stored config (old section 2.3, removed) | Built |
| S6 refresh API | Refresh and version endpoints (3.4) | Built |
| S7 web provider | Provider at app root (3.5) | Built. "Updated from" line on cards not verified |
| S8 what changed | Change list on device page; "Keep it" card | Built |
| S9 user layer | `setUserFact` is the only writer for user input (8.2.5) | Built |
| S10 claim checks | Rule 8.2.2 ask cards | Built (`claim_checks.go`) |
| S11 tidy-up | Rule 8.2.4 cards; no removal without a click | Built (`tidy_up.go`) |
| S12 topology from store | Section 8.3 | Built (`topology_store.go`) |
| S13 coverage guard | Test for rule 9.2.1 | Built (`ingest_guard_test.go`) |
| S14 board facts | Section 9.3 | Built (`board_facts.go`). Reader wiring not verified |

Retired ids still cited in code:

- M1: backup did not store config. Fixed by S0.
- M2: Wi-Fi Refresh showed a value that a reload hid. Fixed by S0.
- M9: outside change not seen unless snapshots were on. Fixed by S3.
- Other M-ids: fixed by S4-S7.

## 8. User-entered data and merge rules

Each fact has two layers: what devices report (discovered) and what the user typed (user). Pages show one merged value and its source ("You set this", "Seen on Hall AP", "Best guess").

### 8.1 What the user enters

| Kind | Tables |
| --- | --- |
| Labels and intent | `devices.name`, `wifi_clients.label`, `device_port_labels`, `ipam_notes`, `network_users`, `user_facts`, `ha_areas`, `ha_anchors` |
| Map layout | `floor_plan` JSON (rooms, walls, doors, floors, AP placements with optional `room_id`). See [map](design/map.md). |
| Claims | `devices.role`, `dhcp_host`, `wifi_absent`, confirmed `network_links`, `network_switches`, IPAM plan roles and tags |
| Wanted state | `shared_settings`, `shared_wifi_secrets`, `guest_network_runs`, `vlan2_runs`, `device_package_sets`, reservations |
| Choices and rules | Roaming exclusions, IPAM rules and dismissals, auto-channel and usteer settings, `wifi_schedules`, `attention_dismissals` |
| UI preferences | `users.ui_prefs`. Display only. Browser-only state is not stored. |

### 8.2 Merge rules

1. **Labels and intent: the user always wins.** Discovery only fills gaps (lease name, rDNS, vendor guess), marked "Seen" or "Best guess".
2. **Claims: the user wins, but is checked.** After each ingest, the claim is compared with what devices show (uplink port, role, radios, DHCP). A disagreement sets `conflict` and raises one ask card. No silent overwrite.
3. **Wanted state: the device is the truth about what runs.** OpenManage's own applies come back through ingest. A later difference (outside change, rollback, flash) shows as drift: "Keep what the device has" updates the wanted state, and "Put mine back" runs a normal preview and apply.
4. **Choices and rules** are keyed to a real thing (SSID, MAC, device). When that thing disappears, raise a tidy-up card. Never auto-delete user data.
5. **One writer.** Every user edit goes through `setUserFact(ctx, tx, kind, key, value, user)`. It validates, audits and bumps `state_version`.
6. **Source line.** Each field shows its source and time.

### 8.3 Topology and VLAN plan on the store

- `GET /api/network/topology` reads stored config, facts and links. It makes no SSH call. An offline device is still drawn.
- **Planned** (C7b): `POST /api/network/vlan-plan` reads config, facts and links from the store, not live per device.
- Apply and the path test still read live before staging (`runStagedApply`). They ingest before and after snapshots.

## 9. Every fact in a bucket

Every fact OpenManage learns goes into a bucket. Nothing is read and dropped. A feature that learns a fact without storing it is a bug.

### 9.1 Buckets

| Bucket | Holds | Owner table(s) | Fed by |
| --- | --- | --- | --- |
| Config | Full UCI per device | `config_snapshots` | Polls on change, backups, Refresh, applies, rollbacks, restores, flashes |
| Facts | Model, board, release, MACs, radios, ports, installed packages (`device / package` via Refresh `apk`/`opkg` read and firmware inventory), offload engines (`system / offload`, NO0) | `device_facts`, `device_records`, `device_port_counts` | Status poll, Refresh, firmware inventory, installs, adopt. A firmware inventory also replaces the release description; `devices.firmware` must name the stored release |
| Status | Online, health, uptime, memory, storage (logs never stored) | `devices`, `monitoring_checks` | Status poll, health button |
| Observations | Leases, neighbours, bridge FDB, port link state, routes | `addresses / *`, `device_observations` (**planned**) | Client poll, topology reads, VLAN reads |
| Links | What plugs into what; per-hop medium, negotiated/backhaul speed (`speed_mbps`, null when unknown) and hop count from router (`topologyLinks`); port link changes and Wi-Fi backhaul rate changes of 25% or more (`port_link_events`, port `wifi_backhaul`, 30 days, 200 rows per device, written only when the rate changed). "I don't know" snoozes are `attention_dismissals` (7 days). | `network_links`, `network_link_evidence`, `wifi_signal_hourly`, `attention_dismissals` | Wiring, topology poll and resolver, port probe |
| Clients | Wi-Fi clients, signal, roams, rooms, link rates and retries (`GET /api/wifi-clients/{id}/signal` reads `wifi_signal_hourly`, 60 s cache, <= 168 hourly points). MAC is sealed. `assoc_started_at` is when the association began, so an entry left on a previous AP is ignored. Each row keeps the network name (`ssid`) and the interface frequency (`freq_mhz`, from the same hostapd answer as the client). Band and channel are served only while the client counts as connected (read within two poll intervals). `wifi_steer_log` keeps 7 days of 5 GHz steering decisions and reasons; it is a log, not a latest sample (no per-poll signal history is kept). | `wifi_clients`, `wifi_client_state`, `wifi_client_events`, `wifi_signal_hourly`, `wifi_steer_log`, `wifi_room_stays` | Client poll, room calibration |
| usteer setup | Installed and running state of usteer and nrsyncd, last setup result (`ok` becomes `failed` when a device read fails) | `wifi_usteer_setup` (`probed_at` NULL: never read) | Setup run, Refresh probe |
| Radio environment | Channel scans, neighbour APs, DFS state, radar events, Map readings | `wifi_channel_state`, `wifi / neighbour AP`, `wifi / radar event`, `wifi / own BSSID`. `regdb_releases` is **planned**. | Auto channel read, Map AP signal read |
| Traffic | Byte counters per interface, device and client; opt-in daily top domains per device (`usage_site_daily`, eTLD+1 only via the public suffix list, HMAC `client_key`, top 20/device/day, 14 days, 5,000-row hard cap, off by default, per-device exclude in `usage_site_excluded`); optional AdGuard Home login (`dns_server_settings`, password encrypted); DNS speed test lists (`dns_test_servers`: the user's servers and the downloaded popular list) | `usage_*`, `usage_site_daily`, `usage_site_excluded` | Usage poll |
| Country blocks | Active country codes for the main router; the router rules are runtime only | `geo_blocks` | User apply, unblock or re-apply |
| Probes and tests | Port, path, mesh, speed and SQM probes | `network_link_evidence`, `vlan_path_tests`, `probe / *` records | User-started or scheduled checks. Speed-test facts carry `shaped` (SQM was on, so the rate is capped). SQM night runs: `sqm_night_runs`. The Home speed card reads `probe / speed / latest` through `GET /sqm` and writes through `POST /sqm/speedtest` (same path as the smooth internet offer) |
| Network health | WAN state and address, gateway and internet ping, DNS lookups, DNSSEC, clock offset, restart history (volatile `device / network health`, key `network`; 15 min background poll + Run check; `GET /api/devices/{id}/network-check` reads the store only; `GET /api/internet-health` reads WAN facts from it for the Internet health card) | `device_records` (`ingestNetHealth`) | background lane in `monitoring.go`, Run check dialog |
| Resource detail | memory, load, CPUs, flash and /tmp use, hottest temperature `temperature_c` and the lowest sensor hot/critical limit `temperature_limit_c` (volatile `device / health detail`, key `detail`; read by the scheduled check on its existing SSH session and by Run check; `GET /api/devices/{id}/health-detail` reads the store only) | `device_records` (`ingestHealthDetail`) | monitoring check in `monitoring.go`, device Health card, `GET /api/devices` and `GET /api/network-state` (temperature only: online or degraded devices, read in the last 2 hours, roles with `get_device_status`) |
| Live WAN device | The device the logical `wan` interface runs on now (`network / wan live`, key `wan`, fields `device`, `read_at`); read live from `ubus network.interface.wan status` (`l3_device`) with each speed test or tuner path check; the stored config is only a fallback | `device_records` (`storeLiveWAN`) | on-device speed test, SQM tuner |
| Device access | SSH key type, comment and fingerprint (never key text) whether root has a password and whether its password file is damaged (`system / ssh key`, `system / device access`; `GET /api/devices/{id}/access` reads the store only) | `device_records` | `POST /api/devices/{id}/access/refresh`, key and password writes |
| Outside sources | rDNS names, vendor guess (OUI), Home Assistant areas, anchors, Zigbee hints (read-only; never room samples) | `ha_areas`, `ha_anchors`, `ha_zigbee_hints`, name cache | rDNS, OUI, Home Assistant |
| User layer | Everything in section 8.1 | As listed in 8.1 | Every page |
| Changes | What changed, when, from where. Digests only for secrets and files. | `device_changes`, `audit_events` (90 days), `secret_changes`. `device_file_changes` is **planned**. | Ingest, `setUserFact` |

Internet backup page reads `network / interface`, `network / device`, `network / multiwan *` (UCI `mwan3`), and volatile live link status `network / wan link` (`POST /api/devices/{id}/mwan3-status/check`, `GET /api/devices/{id}/mwan3-status` reads store only).

Port forwarding page reads `firewall / port forward` (UCI `firewall.redirect`) from the stored settings; no new bucket.

### 9.2 Rules

1. **Every reader of a device or outside source ends in ingest**, or in `setUserFact` for user input. `ingest_guard_test.go` enforces this. The allow-list holds safety re-checks right before a write and triage output shown once.
2. **Each fact has one bucket and one owner table.** A second copy is a bug.
3. **Every row has `source` and `read_at`.**
4. **Raw history is bounded.** Evidence 7 days, changes 90 days. Current values never expire; they go "last seen".
5. **Derived results are never stored.** Advisor findings, scores, plans, AP-only `network_mode` (AO0), link certainty words, capabilities, client quality words and the Wi-Fi quality score (QS1-QS4, see [guided-care](design/guided-care.md)) are recomputed from buckets.
6. **Reads shown once are audited, not stored.** Diagnostics keep target and outcome in `audit_events`. The output is not stored.

### 9.3 Slices

- **S13 coverage guard** (built). The test from rule 9.2.1. Probes, scans, rDNS, OUI and HA results go to their buckets.
- **S14 board facts** (built, `board_facts.go`). The poll and Refresh read `/etc/board.json` and `/sys/class/leds`. Stored as `device / board` and `device / led`. `capabilities` derives switch kind, Locate LED and bands. Unsupported fields are hidden with the reason. No hand-made board table. LED records also keep `max`, `multi`, `can_timer`, `can_pattern` for the status light ([design](design/led-status.md)). `device / light state` (key `state`, volatile) holds the judged state, gateway and internet reach and the default-route driver.

## 10. Exact place for every fact

A bucket is an exact place, not a blob. An SSID read from a backup lands as "Wi-Fi network Garden on Hall AP, 5 GHz radio", the same row the Wi-Fi page reads.

### 10.1 How

- Ingest parses each reading once into **typed records** with an address: `category / entity / key / field`, for example `wifi / network / Garden@hall-ap:radio1 / encryption`. Raw UCI is kept only as history for diffs and restore.
- Every record keeps `device_id`, `source`, `read_at`, `first_seen`, `last_seen` and user-layer overrides (section 8).
- One parser per source in `devicestate_parse.go`. Features read typed records only and never parse UCI or command output.
- Records are rebuilt when the snapshot or `recordsVersion` differs. Bump `recordsVersion` with every parser change. Ingest refuses a partial export (no `network` or `system` package).
- Unknown packages are stored as raw sections under `other / uci section (device, package, section)`.
- One ingest writes a device at a time (advisory lock). A read that began before the newest stored read is dropped.
- Option names such as key, psk, token and passphrase count as secret and are never stored readable.
- Status and L20 reads store volatile `device` records with no change rows: `service` (enabled, running, active, stop_only), and for Scheduled tasks and Startup `cron_job` (schedule, kind, masked command, label, id), `cron_service` (present, enabled, running, device clock), `startup_script` (exists, size, hash; the text of `/etc/rc.local` and the live crontab are never stored) and `task_script` (executable files in `/root`, `/usr/local/bin`, `/etc/scripts`, `/opt`). Reader: `GET /api/devices/{id}/tasks`.

### 10.2 Login data

Login data is not a device fact. TOTP secrets, recovery codes and API tokens live in OpenManage's account tables. Pending secret writes keep only keyed HMAC-SHA256 digests.

## Long action progress

`long_jobs` is app bookkeeping, not a device fact: kind, target device, per-device step, result and times. It is kept for 90 days and gives the usual time (the middle 60% of earlier successful device runs, at least three). A restart marks running jobs interrupted. Firmware, restore and package swap progress is read from their own run tables, not copied here.
