# Device data: one store, one update path

Design and audit, 2026-11-15. Status: proposed, not built. Build slices in [section 6](#6-slices). Line numbers are for main at 85488ad.

Contents: [1. The bug](#1-the-bug-and-why-it-is-everywhere) · [2. Audit](#2-audit) · [3. Design](#3-design) · [4. Safety](#4-safety) · [5. Fit with connections](#5-fit-with-connections) · [6. Slices](#6-slices) · [7. Decisions](#7-decisions-his-answers-2026-11-15) · [8. User-entered data](#8-user-entered-data-and-merge-rules) · [9. Buckets](#9-every-fact-in-a-bucket) · [10. Exact place per fact](#10-exact-place-for-every-fact)

## 1. The bug and why it is everywhere

He added an SSID on an AP outside OpenManage, then took a manual backup. "Make my Wi-Fi better" showed the SSID; the Wi-Fi page did not.

- The Wi-Fi page Networks tab reads the newest row in `config_snapshots` (`wifi_consistency.go:505` `loadRoamingDevices`).
- A backup stores only the `sysupgrade -b` tarball (`device_backups.go:182` `captureBackup`). It never writes a config snapshot, so nothing learns from it.
- Scheduled snapshots are off by default (`migrations/006_scheduled_snapshots.sql:3`, `snapshots_enabled DEFAULT FALSE`).
- "Make my Wi-Fi better" reads every AP live (`wifi_optimize.go:409` → `readRoamingLiveAll`, `roaming_profile_runs.go:203`) and throws the result away.
- The Wi-Fi page Refresh button also reads live and stores nothing (`wifi_consistency.go:366-405`, comment "Nothing is stored"). Reload the page and the SSID is gone again.

Same pattern across the app: about 15 features read a device live, use the answer once and drop it, while about 15 others read the last stored copy, which only some actions update. Two pages can disagree for days.

## 2. Audit

### 2.1 Where device data enters today

| Source | Code | Reads | Stores to | Problem |
|---|---|---|---|---|
| Status poll (every 5 min) | `monitoring.go:457` `runPersistentCheck`, ops `operations.go:71` | board, uptime, memory, storage | `devices.status/model/firmware`, `monitoring_checks` | No config change check. |
| Client poll | `wifi_clients.go:445` `runClientBatch`, op `wifi_clients.go:60` | assoc lists, leases, neighbours | `wifi_clients`, `wifi_client_state`, `wifi_client_events`; leases and neighbours to **in-memory** `a.ipamObs` (`main.go:66`, `wifi_clients.go:499`) | IPAM addresses lost on restart. |
| Usage poll | `usage.go:263` `runUsageBatch` | interface counters | `usage_counters`, `usage_hourly` | Fine (time series). |
| Scheduled snapshot | `scheduled_snapshots.go:77` | full `uci export` | `config_snapshots` | **Off by default.** |
| Manual snapshot | `config_snapshots.go:104` | full `uci export` | `config_snapshots` | Only Wi-Fi notice and device page call it. |
| Manual / scheduled backup | `device_backups.go:182`, `scheduled_backups.go:36` | tarball + board | `device_backups` | **Config not read.** The bug. |
| Health check button | `device_health.go:40` | health ops + detail | `devices.status` | Detail not stored. |
| Firmware inventory | `firmware_inventory.go:519` | packages, release | `firmware_inventories` | Second copy of model/release next to `devices`. |
| Applies (batch) | `config_change_batch.go:696` (before), `:806` (after) | `uci export` | `config_snapshots` | Good. |
| Applies (staged, no batch) | `config_changes.go:396/420`, `vlan_apply.go:364/399`, `wifi_secret.go:422/503`, `dhcp_reservation_changes.go:581`, `vlan_path.go:878` | `uci export` | `config_snapshots` | Good, but each calls `captureSnapshot` itself. |
| Restore, flash, upgrade | `device_restore.go:385`, `firmware_flash.go:824`, `firmware_upgrade.go:606` | `uci export` | `config_snapshots` | Good. |
| Writes with **no** read-back | guest keys `guest_pass_keys.go:190`, package install/remove `package_install.go:446`, `package_remove.go`, Wi-Fi package swap `wifi_package_upgrade_run.go:260`, management address move `management_address.go:186`, maintenance/reboot `maintenance_ops.go` | – | own run tables only | Stored config and facts stale after these. |
| Device changed outside OpenManage | – | – | – | **Never noticed** unless a snapshot runs. |

### 2.2 Live reads that are used once and dropped

Each opens SSH, parses, uses, discards. Each should feed the store.

| Feature | Code | Read |
|---|---|---|
| Wi-Fi page Refresh | `wifi_consistency.go:369` | `uci export wireless` |
| Make my Wi-Fi better, roaming profile, shared settings, shared Wi-Fi | `roaming_profile_runs.go:203` (called from `wifi_optimize.go:409`, `roaming_profile_runs.go:273/668`, `shared_settings_runs.go:258/553`, `shared_wifi.go:416`) | wireless + packages |
| Device settings editor | `settings_view.go:73-84` | `uci export` (settings) |
| Topology page | `vlan_discovery.go:726` → `readVLADevice :795-806` | VLAN observation + network export, every page load |
| VLAN plan | `vlan_plan.go:1225-1232` | same reads again |
| VLAN path test | `vlan_path.go:953-964` | settings export |
| Wi-Fi password change | `wifi_secret.go:126-135` | settings export |
| Mesh best practice | `best_practice_mesh.go:178` | mesh probe |
| Auto channel | `auto_channel_run.go:185-222` | radio info + scan (own table `wifi_channel_state`, fine) |
| Neighbour sync status | `nrsyncd_status.go:44`, `wifi_consistency.go:490` | nrsyncd |
| Triage | `triage.go:356` | diagnostics (fine: one-off) |
| Batch preview | `config_change_batch.go:208` | `uci export` (must stay live: safety check) |

### 2.3 Readers of stored config (`config_snapshots`)

Wi-Fi Networks tab + roaming check + advisor radios + optimize device list (`wifi_consistency.go:505`), guest QR (`guest_wifi_qr.go:275/370`), guest pass (`guest_pass.go:108`), guest keys (`guest_pass_keys.go:275`), guest bot (`guest_bot.go:513`), package set plan (`package_set_plan.go:36`), shared settings (`shared_settings.go:186/220/271`), shared Wi-Fi drift (`shared_wifi.go:761`), IPAM reservations and subnets (`ipam.go:704`), best practice (`best_practice.go:330`), drift attention (`attention_sources.go:99`), device list drift flag (`main.go:155`).

Two ways to read it: `latestSnapshotConfig` (`guest_wifi_qr.go:283`) and four private `LEFT JOIN LATERAL` copies (`wifi_consistency.go:508`, `ipam.go:704`, `best_practice.go:330`, `config_snapshots.go:229`). Each decrypts and parses the same text again on every request.

### 2.4 Mismatches the user can see today

| # | Mismatch | Cause |
|---|---|---|
| M1 | New SSID in "Make my Wi-Fi better", not on Wi-Fi page | live vs stored, backup does not store config |
| M2 | Wi-Fi page Refresh shows it, reload hides it | refresh does not store |
| M3 | Device settings editor shows a value; guest QR, IPAM, best practice show the old one | editor live, others stored |
| M4 | Topology / VLAN plan see an interface; IPAM subnets do not | topology live, IPAM stored |
| M5 | IPAM addresses empty after a server restart until the next client poll | `ipamObs` in memory |
| M6 | Package installed; roaming advisor still says "no wpad" | install has no read-back to the store; advisor reads stored config |
| M7 | Model/release differ between device list and Firmware page | `devices.model/firmware` vs `firmware_inventories` |
| M8 | Wi-Fi page and Clients tab show "as of" times that differ by minutes | only the Wi-Fi page uses `NetworkStateProvider` (`WifiPage.tsx:20`); Home, Map, Usage, Addresses each fetch on their own; 21 components run private `startPoll` timers |
| M9 | Change made outside OpenManage never shows as "changed" unless snapshots are on | no change check in the status poll |
| M11 | Topology and VLAN plan never use stored config: every page load reads every device live (`vlan_discovery.go:726-814`, `vlan_plan.go:1219-1240`) and keeps nothing; the only stored input is the user's wiring (`device_uplinks`, `device_port_labels`). A slow or offline AP drops out of the map instead of showing its last known place. | live-and-drop |
| M10 | After an apply, pages show the old value for up to 10 s | `/api/network-state` cache not invalidated on writes (`network_state.go:12`, design note N5 never built) |

## 3. Design

### 3.1 One store, split by kind of fact

One owner per fact. Every page and feature reads through `devicestate` accessors, never SSH and never a private query.

| Domain | Table (owner) | Today |
|---|---|---|
| Config (UCI) | `config_snapshots` (history; newest row = current) | same table, more writers |
| Facts (model, release, board, MACs, radios, ports, packages) | `device_facts` (new; also planned as C9 in [connections](connections.md)) | `devices`, `firmware_inventories`, `device_port_counts` |
| Status | `devices.status`, `last_seen_at` | same |
| Clients | `wifi_client_state` | same |
| Addresses (leases, neighbours) | `device_observations` (new, persisted `ipamObs`) | memory |
| Links | `network_links` ([connections](connections.md) C1) | `device_uplinks` + per-feature guesses |
| Usage | `usage_counters` / `usage_hourly` | same (time series, not "state") |

Each domain row carries `read_at` and `source` (poll, backup, refresh, apply, rollback, restore, flash, preview, outside_change).

### 3.2 One update path

`a.ingest(ctx, deviceID, source, reading)` in `devicestate_ingest.go`. A `reading` holds any of: config export text, facts, status, clients, observations. Ingest:

1. For each part present: compare digest with the stored one. Unchanged → bump `last_verified_at` only. Changed → write a new row.
2. Config changed and source is not OpenManage's own apply → mark drift (today's rule in `captureSnapshot`).
3. Write one `device_changes` row per change with a plain summary built from `diffUCI` (e.g. "New Wi-Fi network Garden on AP2", "Channel 36 → 44 on Hall 5 GHz"). Kept 90 days.
4. Invalidate the `/api/network-state` cache and bump `state_version`.

`captureSnapshot` becomes a thin wrapper over ingest. No other code writes these tables.

### 3.3 Every source goes through ingest

| Source | Change |
|---|---|
| Backup (manual + scheduled) | Same SSH session also runs `uci export`; ingest config with source `backup`. Fixes M1. |
| Status poll | Adds one cheap read: a content digest per file in `/etc/config` (BusyBox `sha256sum`, `md5sum` as fallback; only digests leave the device, no secrets). Not `stat`: stock OpenWrt has no `stat` (store review R1). Stamp differs from stored → full `uci export` + ingest, source `outside_change`. Fixes M9 without turning on full snapshots. A check that cannot run is stored as `device / config check` (state, reason) and shown: attention card plus a warning on "What changed". A read of any other path (Refresh, backup, editor, Wi-Fi) that cannot be stored writes the same record (reason `store_failed`); the next good store clears it (R20). A read that is not our own change, taken while a change, restore or flash holds the device, is not stored (R5). ARP entries coming and going do not move `state_version`; lease changes do (R16). |
| Client poll | Leases + neighbours ingested to `device_observations`. Fixes M5. |
| Every live read in 2.2 (except triage and batch preview check) | Keep the live read where safety needs it, then ingest the result. `readRoamingLiveAll`, `readLiveWireless`, `readVLADevice`, `getDeviceSettings`, `wifi_secret` export. Fixes M2, M3, M4. |
| Writes with no read-back (2.1) | After the write, read export (and packages for installs) and ingest. Fixes M6. |
| Applies, rollback, restore, flash | Already capture; switch call to ingest with the right source. |
| Firmware inventory | Ingest to `device_facts`; `devices.model/firmware` become a view of it. Fixes M7. |

### 3.4 Refresh buttons

One meaning everywhere: "Read the devices now". `POST /api/devices/{id}/refresh` and `POST /api/network-state/refresh` (fleet, 3 at a time, like `readLiveRoamingDevices`). Server reads config + facts, ingests, returns the new `state_version`. The page then re-reads the store. No page keeps a live answer the store does not have.

### 3.5 Web: one provider at the root

- Move `NetworkStateProvider` from `WifiPage.tsx` to `AppShell` so every page shares one snapshot and one timer.
- Add to `/api/network-state`: `state_version`, per device `config_read_at`, `config_source`, `facts`, `links` (C3), and the last 20 `device_changes`.
- Pages poll only `GET /api/network-state/version` (tiny) every 30 s; refetch the snapshot when it moves. Fixes M8, M10.
- Plain UX on every data card: "Updated 3 min ago, from a backup" and a Refresh button. A "What changed" list (device page + Activity): "Changed outside OpenManage: new Wi-Fi network Garden on AP2, seen 14:02." Outside changes also go to the attention feed as one card ("Keep it" acknowledges drift).

### 3.6 Readers

One Go accessor package in the main package, `devicestate.go`:
`a.state.Config(ctx, id) (uciConfig, meta)`, `ConfigAll(ctx)`, `Facts`, `Observations`, `Links`. Parsed config cached in memory by digest, so the 15 readers stop decrypting and parsing per request. Feature code takes `uciConfig` and never queries `config_snapshots`.

### 3.7 Not in scope

No device agent, no push from devices, no WebSocket, no new service. Backups stay tarballs; we read `uci export` in the same session rather than parsing the archive.

## 4. Safety

- Ingest is read-only toward devices. Nothing new writes to a device.
- Scheduled jobs still skip busy devices (`scheduledJobBusy`, `monitoring.go:360`), so a read inside a rollback window is not stored.
- One-button setup preview (OB0) reads only: config via `stateConfigOf`, packages from `device/package` records. The apply (OB1) adds the `setup_runs` table: stages and outcome per run, no secret (the generated Wi-Fi password lives in server memory for the run and reaches the device only through the settings engine). Every stage is a normal settings batch, so its snapshots and records follow the usual apply ingest.
- Home "Finish setting up" card (UX13) reads only: monitoring settings, chat destinations, floor plan placements and guest Wi-Fi groups. It stores nothing; "Hide this" is a browser setting, not a network fact.
- Prepare a new device (OB0b) reads the address plan (`ipamView`) only. It stores nothing: the device does not exist in OpenManage until it is added, and what it learns then goes through the normal add and read path.
- Home hero and network picture (UX4) read only the device list, client list and attention feed Home already holds; no fetch added.
- Setup preview card (OB1) reads only through `POST /api/devices/{id}/setup-plan` (stored config and packages). Ticks are local to the open card and go to the server only as the keys to skip at apply. Next AP (OB2) takes country and Wi-Fi name from the profile the other stored APs agree on, never from a live read.
- Mesh `wpad-mesh-*` package check (OB6a, `mesh_wpad_check.go`) reads only stored `device/package` records (`Facts` bucket) across enrolled APs; it never contacts a device and stores nothing new.
- No store change from first-run setup (N1a): the encryption key it makes lives in a file (`/data/encryption.key`, mode 0600, outside PostgreSQL), never in a table or audit detail; the audit row `setup.first_run` records only that a key was made.
- Config text stays encrypted at rest; summaries never include passphrases or keys (same rule as `diffUCI` today). The full column-by-column list of what the encryption key protects is in [operations](operations.md#protect-the-encryption-key).
- The mtime stamp reads no file content.
- The Wi-Fi radar line (R12) reads only stored data: `GET /api/wifi/auto-channel` adds `radar: [{device_id, device_name, channel, count, last_seen}]` from the `wifi / radar event` records through `loadDeviceRecords`; nothing is read from a device and nothing is stored.

## 5. Fit with connections

`network_links` is the Links domain. Its evidence writers (topology, client, usage polls) call ingest with a links part; the resolver runs after ingest. `device_facts` here is the same table as connections C9; build it once (slice S2 here), and C9 shrinks to "move MAC readers over".

## 6. Slices

One PR each, Sonnet, sequential. Each updates the one-line plan.md entry.

| Slice | What | Done when |
|---|---|---|
| S0 quick fix | Backup also runs `uci export` and stores a snapshot (source backup); Wi-Fi Refresh stores what it reads; `readRoamingLiveAll` stores what it reads. | DB tests: backup of a device with a new SSID → Wi-Fi Networks GET lists it; refresh then plain GET lists it. M1, M2 fixed. |
| S1 ingest core | `devicestate_ingest.go` `ingest()`, `source` + `read_at` columns, `device_changes` table + plain summaries from `diffUCI`; `captureSnapshot` wraps it; network-state cache invalidated and `state_version` bumped. | Unit tests for summaries (SSID add/remove, channel, password changed with no value shown); all existing snapshot tests pass; grep finds no `INSERT INTO config_snapshots` outside ingest. |
| S2 facts + observations (DONE) | Built as typed `device_records` rows, not new tables: `device/device` (model, board, release), `device/package`, `device/resources`, `wifi/radio state`, `addresses/lease`, `addresses/neighbour` (key = MAC), in `devicestate_facts.go`. Fed by status poll, health button, firmware inventory, client poll. MACs and ports are not read by any poll yet: S4 (VLAN reads) and S12 add them. | Restart keeps IPAM addresses; device list and Firmware page show the same model/release; M5, M7 fixed. |
| S3 outside-change check (DONE) | Status poll adds `/etc/config` stamp read; changed → export + ingest (source outside_change); attention card "Changed outside OpenManage" for every change. On by default. | Lab test: `uci set` + commit on the device by hand → within one poll the change is listed and the Wi-Fi page shows it. No extra SSH session (same poll session). M9 fixed. |
| S4 live reads feed the store (DONE) | Every live read in 2.2 (settings editor, topology, VLAN plan/path, Wi-Fi secret, mesh probe, nrsyncd, writes with no read-back) ingests. | Grep test: every `session.run(settingsExportOperation|configExportOperation|wirelessExportOperation|networkExportOperation)` result reaches `ingest` (allow-list: batch preview check, triage). M3, M4, M6 fixed. |
| S5 one reader (DONE) | `devicestate.go` accessors with digest-keyed parse cache; move the 15 readers in 2.3 off private queries. | Grep finds `FROM config_snapshots` only in `devicestate*.go` and config history handlers; feature tests unchanged. |
| S6 refresh API (DONE) | `POST /api/devices/{id}/refresh`, `POST /api/network-state/refresh`, `GET /api/network-state/version`. Every RefreshButton calls these. | API tests; every `<RefreshButton>` (11 today) uses the shared refresh; api.md updated. |
| S7 web provider | Provider in `AppShell`; Home, Map, Usage, Addresses, device page, Wi-Fi read it; version polling replaces private timers for state data. | Network tab shows one 30 s version poll for state; "Updated … from …" line on each data card; screenshots 1440 + 390, light + dark. M8, M10 fixed. |
| S8 what changed (DONE) | Change list on device page + Activity; attention card with "Keep it" (acknowledges drift). | One card per outside change batch; plain words; e2e test. |
| Then | Connections C1-C3 write links through ingest. | – |

S7 as built (partial): `NetworkStateProvider` moved from `WifiPage` into `Dashboard`; it polls `GET /api/network-state/version` every 30 s and reads the snapshot only when the number moved (or on focus / after a Refresh). `GET /api/network-state` now carries `read_at` and `read_source`; `StateFreshness` shows "Updated 2 min ago, from a Refresh." on the device table, Addresses, Wi-Fi networks and Wi-Fi clients. `ReloadOnStateChange` re-reads the device list and attention feed when the version moves. Left for S9-S13 (each page rewire): Home, Map, Usage, device page and Wi-Fi advisor still fetch their own data. No double live read found: only roaming "Check again" reads live, and it does not call the refresh API.

S6 as built: `devicestate_refresh.go` reads config + `system board` over one session per device and ingests both (source refresh). `RefreshButton readDevices` calls it, then the page re-reads the store; used by Wi-Fi, Wi-Fi networks, IPAM, radio plan, device table, best practice. Buttons for backups, firmware rollouts, package sources, monitoring history and the settings editor Reload stay as they are (not store data, or already end in the store via S4).

S5 as built: `a.stateConfigs` / `stateConfigOf` in `devicestate.go` (one header query, decrypt + parse only on a new snapshot, copy per caller). Metadata-only queries stay (drift flag, drift card, snapshot schedule, config history). Readers still parse UCI text; the typed-record reader move is left to the slices that rewire each page (S6-S13).

S9 as built: `userfacts.go` `setUserFact(ctx, tx, kind, key, userID, removed)` upserts a `user_facts` row (kind, key, who, when; removed drops it) and bumps `state_version`, in the same transaction as the write. All 8.1 write sites call it (labels, claims, wiring, switches, notes, plan, rules, dismissals, floor plan, Home Assistant choices, fleet settings, package sets, people, device add/delete). `userfacts_guard_test.go` parses the code and fails when a function writes one of those tables without it; discovery and housekeeping writers are in an allow-list with a reason. Values stay in their own tables; the ledger holds source only, and `/api/network-state` carries `user_facts` (newest 500). `UserFactLine` prints "Set by sam, 3 Nov." on Addresses notes and Wi-Fi client labels. Left: the merged value per field with "Seen on …" for discovered values, and the line on the other pages, come with each page rewire and S10-S12; ledger rows for a deleted device or SSID are left for the S11 tidy-up.

S10 as built: `claim_checks.go`. `checkClaims` compares claims the user made (role, dhcp_host, wifi_absent, wiring) with stored `device_records` (interfaces, dhcp sections, radios, mesh uplink probe); no device contact. `GET /api/claim-checks` returns the one next question; `POST /api/claim-checks/answer` keeps the claim (`claim_answers` holds the evidence signature, asked again only if it changes) or applies what the devices show, through `setUserFact` and an audit event. `ClaimCheckCard` on Home, Admin only. Left: a claim check for wiring needs more evidence (FDB) from S12.

S11 as built: `tidy_up.go`. `GET /api/tidy-up` returns the one next card; `POST /api/tidy-up/answer` (keep or remove) rechecks it server side, audits, and goes through `setUserFact`. Kinds: roaming exclusion for an SSID no stored device config names (asked only when some Wi-Fi config is stored), client label unseen 90 days, Map placement for a deleted device. "Keep it" is stored in `tidy_keeps` (migration 086) and never asked again. Ledger rows (`user_facts`) for deleted devices are pruned silently; they hold no choice. `TidyUpCard` on Home, Admin only. Left: IP notes and port labels (no safe "gone" signal for a planned address; port labels already cascade with the device), Home Assistant anchors.

S8 as built: `GET /api/device-changes?device_id=&limit=` (config changes only, plain summaries, no values) and `POST /api/devices/{id}/changes/keep` (Admin; marks every unreviewed outside change seen, moves `state_version`, writes nothing to the device). `ChangesCard` on the device page overview and Activity; "Keep it" also on the attention card and beside the first New change of each device.

Order reason: S0 ships his bug fix alone; S1-S3 make the store correct; S4-S5 make features use it; S6-S8 are UI.

## 7. Decisions (his answers, 2026-11-15)

1. S3 outside-change check: on by default for every device.
2. Every outside change gets an attention card (not only Wi-Fi, network, DHCP). One card per device per poll batch, listing all changes.
3. Scheduled snapshots stay as a setting; they keep running alongside S3.

## 8. User-entered data and merge rules

The store holds two layers for each fact: what the devices report (discovered) and what the user typed (user). Pages show one merged value plus where it came from ("You set this", "Seen on the device", "Best guess").

### 8.1 What the user enters today

| Kind | Tables (page) |
|---|---|
| Labels and intent | `devices.name`, `wifi_clients.label/hidden` (Map, Clients), `device_port_labels` (wiring card), `ipam_notes` (Addresses), `network_users` (People), `floor_plan` rooms + placements (Map), `ha_areas`, `ha_anchors` (Home Assistant) |
| Map layout (built 2026-11-19, [ui.md section 11](ui.md#11-planned-changes-review-before-build-2026-11-15) item 5; floors built 2026-11-21) | wall material per room side (open, glass, drywall, wood, brick, concrete) and optional floors (id, name; rooms and placements carry a floor id, a missing one is the first floor) inside the `floor_plan` JSON document, used for the Wi-Fi reach estimate; the user enters walls in the Map Walls tab and floors as tabs. The reach result itself is derived on request, never stored |
| Claims about the network | `devices.role`, `dhcp_host`, `wifi_absent` (Add device, device page), `device_uplinks`, `network_switches` (wiring, switches), `ipam_plan_roles/tags` (Address plan) |
| Wanted state (pushed to devices) | `shared_settings`, `shared_wifi_secrets` (fleet Wi-Fi), `device_package_sets` (Software), reservations written through Addresses |
| Choices and rules | `wifi_roaming_excluded`, `ipam_auto_rules`, `ipam_stale_rules`, `wifi_auto_channel_settings`, `wifi_usteer_settings`, `wifi_schedules`, `best_practice_dismissals`, `attention_dismissals` |

App settings (users, chat, firmware settings, monitoring) are not network facts and stay out of scope.

### 8.2 Merge rules

1. **Labels and intent: user always wins.** Discovery never overwrites them. Discovery only fills gaps (lease name, rDNS, vendor guess), marked "Seen" or "Best guess".
2. **Claims about the network: user wins, but is checked.** After each ingest, compare the claim with what the devices show (uplink port, role, has radios, serves DHCP). Disagreement sets `conflict` and raises one ask card: "You said Hall AP plugs into switch port 3. The devices now see it on port 5. Which is right?" Answer updates the user layer. Never a silent overwrite (same as connections rule 6).
3. **Wanted state: the device is the truth about what is running.** OpenManage's own applies come back through ingest. If the device later differs from what the user wanted (outside change, rollback, flash), show it as drift on the existing drift card: "Keep what the device has" (updates the wanted state) or "Put mine back" (normal preview and apply).
4. **Choices and rules** apply as they are, but each is keyed to a real thing (SSID, MAC, device). When that thing disappears (SSID removed, client unseen 90 days, device deleted), raise a tidy-up card. Never auto-delete user data.
5. **One writer.** Every user edit goes through `setUserFact(ctx, tx, kind, key, value, user)`: validates, audits, bumps `state_version`, so all pages see it at once. The value is in `/api/network-state`.
6. **Plain source line** on each field: "You set this, 3 Nov" or "Seen on Hall AP, 2 min ago".

### 8.3 Topology and VLAN plan on the store

- Read `config_snapshots` (network config) and a stored observation (ports, links, neighbours, FDB) from the store instead of SSH on every page load. The observation becomes part of the status poll reading (ingested to `device_observations` with leases and neighbours).
- The user's wiring and switches are the user layer of `network_links`; the resolver merges them with discovered evidence by rule 2.
- Refresh on the topology page = "Read the devices now" (section 3.4), then reload from the store. An offline device keeps its last known place, marked "Last seen 14:02".
- VLAN apply still reads live right before writing (safety), and ingests that read.

### 8.4 Slices (add to section 6)

| Slice | What | Done when |
|---|---|---|
| S9 user layer (DONE) | `setUserFact` writer; every user-entered table in 8.1 writes through it; merged value + source in network-state. | Grep: no direct `INSERT/UPDATE` on the 8.1 tables outside their writer; each page shows the source line. |
| S10 claim checks (DONE) | Rule 2 checks after ingest for role, dhcp_host, wifi_absent, wiring; ask cards. | Fixture tests per claim; one card at a time; answer audited. |
| S11 tidy-up (DONE) | Rule 4 cards for exclusions, notes, labels, placements pointing at gone things. | No user row deleted without a click; tests. |
| S12 topology + VLAN plan from store (DONE, see below) | Section 8.3. | Topology page opens with no SSH; offline device still drawn; Refresh reads live and stores. |

S12 as built: `topology_store.go`. The fixed port read (ports, link state, forwarding table, ARP, routes) is stored as `network/port`, `forwarding`, `arp`, `live route`, `port summary` records (domain observations; ports, forwarding and ARP are volatile, so no change rows and no version bump). Every live VLAN read (topology refresh, VLAN plan read) stores it. `GET /api/network/topology` builds from `stateConfigs` + stored observations, no SSH; `POST /api/network/topology/refresh` is "Read the devices now". Offline or unanswered devices stay drawn with "Last seen". VLAN plan/apply/path reads stay live right before writing and now also store what they saw. Left: user wiring in `device_uplinks` is still its own table (not yet `network_links`); the wiring claim check can now use the stored forwarding table (S10 leftover); Home, Map, Usage ports and roaming read their own data (S13 coverage guard).

S13 as built: `ingest_guard_test.go` parses the code and fails when a function calls `session.run(` and never calls an `ingest*`/`capture*`/`store*` helper, unless it is in `ingestReaderNotStored` with a reason (helpers whose caller stores, pre-write safety re-checks, triage text, usage counters). New in `devicestate_probes.go`: `device/health detail`, `device/services` and `wifi/neighbour AP` + `channel survey` records (volatile, no change rows); IPAM auto reads now store the lease table. rDNS answers already land in `wifi_clients.dhcp_name`; only the 1 h lookup cache is memory. Left: probe results for the planned rogue-DHCP check; typed reader `loadStoredScan` built (`devicestate_scan_read.go`); the advisor does not use it yet.

## 9. Every fact in a bucket

His rule (2026-11-15): every piece of data OpenManage learns, from devices, from the user, from probes and broadcast checks, or any other way, goes into a bucket in the store. Nothing is read and dropped. A feature that learns a fact without storing it is a bug.

### 9.1 Buckets

| Bucket | Holds | Owner table(s) | Fed by |
|---|---|---|---|
| Config | Full UCI per device | `config_snapshots` | polls (on change), backups, Refresh, previews, applies, rollbacks, restores, flashes |
| Facts | Model, board, release, MACs, radios, ports, packages; offload engines and flags (`system / offload`, planned NO0, [offload](offload.md)); board layout from `/etc/board.json` (switch kind, port roles, LEDs; S14 built) | `device_facts` | status poll, firmware inventory, package installs |
| Status | Online, health, uptime, memory, storage | `devices`, `monitoring_checks`, health detail (new) | status poll, health button |
| Observations | Leases, neighbours (ARP), bridge FDB, swconfig switch ARL (planned, C3p), port link state, routes | `device_observations` | client poll, topology reads, VLAN reads |
| Links | What plugs into what | `network_links`, `network_link_evidence` | user wiring, FDB, port probe (C3p), mesh probe, LLDP later |
| Clients | Wi-Fi clients, signal, roams, rooms; planned: link rates and retries from `iw station dump` (G7a quality word) | `wifi_clients`, `wifi_client_state`, `wifi_client_events`, `wifi_signal_hourly`, `wifi_room_stays` | client poll, room calibration |
| Radio environment | Channel scans, neighbour APs, noise; DFS channel state and radar events (R12, stored and used by advisor) | `wifi_channel_state` (+ scan results), `wifi / radar event`, `wifi / DFS channel` records | auto channel scan, advisor |
| Traffic | Byte counters per interface, device, client | `usage_*` | usage poll |
| Probes and tests | Port probe, path test, mesh probe, rogue-DHCP check (planned), neighbour sync, router fingerprint and network sweep ([ap-only-mode](ap-only-mode.md), planned) | `network_link_evidence`, `vlan_path_tests`, probe results (new) | user-started or scheduled checks |
| Outside sources | rDNS names, vendor guess (OUI), Home Assistant areas, anchors, and Zigbee presence hints (`ha_zigbee_hints`, read-only hints only; never `wifi_room_samples`) | name cache (new), `ha_areas`, `ha_anchors`, `ha_zigbee_hints`, `wifi_room_samples` | `rdns.go`, `ipam_device_guess.go`, `ha_api.go`, `room_presence.go` |
| User layer | Everything in section 8.1; planned: offload opt-in per device and kind (wired, Wi-Fi; [offload](offload.md)), mesh key digest and ID (sealed, [one-button-setup](one-button-setup.md) 8.4), `router_kind`, foreign router name, "Reserved on my router" ticks ([ap-only-mode](ap-only-mode.md)), shared guest SSID label ([guest-wifi](guest-wifi.md) E5), Wi-Fi schedule per network ([wifi](wifi.md) R10) | as listed in 8.1 | every page |
| Changes | What changed, when, from where | `device_changes`, `audit_events` | ingest, `setUserFact` |

UX6 (device page), UX7 (Wi-Fi page), OB6a (`MeshWpadCard`), UX12 page polish (Updates cards, Software/Extra packages kit, Guest Wi-Fi, Activity unified feed, Integrations how-tos), DFS radar advisor suggestions (`wifi_advisor.go`), WPA3/OWE security choices (`settings_view.go`, `settings_guards.go`), and 802.11k/usteer setup (`wifi_usteer*.go`, storing `wifi_usteer_settings`, `wifi_usteer_setup`, `wifi_usteer_tuning_history`, `services / usteer setup`, and `wifi / neighbour sync`) keep existing buckets cleanly updated without duplicating store ownership.

### 9.2 Rules

1. **Every reader of a device or outside source ends in `ingest`** (or `setUserFact` for user input). Test: a grep-based Go test lists every `session.run(` and outside lookup and fails if its result does not reach `ingest`. Allow-list only for safety re-checks right before a write (which also ingest) and triage text shown once.
2. **Each fact has one bucket and one owner table.** A second copy is a bug (e.g. `devices.model` vs `firmware_inventories`).
3. **Every row has `source` and `read_at`**, so a page can say where and when.
4. **Raw history stays bounded** (evidence 7 days, changes 90 days, time series as today); the current value never expires, it only goes "last seen".
5. **Derived results** (advisor findings, scores, plans, AP-only `network_mode`, device capabilities from board facts, client quality words) are not buckets. They are recomputed from buckets, so they can never disagree with them.

### 9.3 Slice

| Slice | What | Done when |
|---|---|---|
| S13 coverage guard (DONE, see below) | Go test from 9.2 rule 1; probes, scans, rDNS, OUI and HA results ingested to their buckets. | Test passes on main with an empty allow-list except the two allowed kinds; restart keeps rDNS names and scan results. |
| S14 board facts (**built**, readers not wired yet) | Read `/etc/board.json` and `/sys/class/leds` (stock, word-list test) with the status poll; store `device / board` and `device / led` records; `capabilities(device)` derives switch kind (DSA, swconfig, none), LED for Locate, radios and bands, wpad features. Readers (VLAN detection, C3p, L19, L23, Wi-Fi fields) use it; a field the device cannot do is hidden with the reason. No hand-made board table. Idea from the [openUF review](ideas/openuf-ideas.md). As built: `board_facts.go`. The poll and Refresh run `boardFactsOperation` (`cat /etc/board.json` plus one line per `/sys/class/leds` entry) in the session they already hold; a failed read is not a health failure and an unknown read keeps the stored layout. `device / board` (switch_kind `dsa` when a LAN port name is not `ethN`, `swconfig` when board.json has a `switch` block, else `none`; switch_name, cpu_port, lan_ports, wan_ports, model_id) and `device / led` (role, trigger, brightness; volatile, no change rows) are replaced as a set. `capabilities(records)` / `loadCapabilities` derive switch kind, Locate LED, bands (from `wifi / radio`) and full wpad (from `device / package`); nothing stored. Left: VLAN detection, C3p, L19, L23 and the Wi-Fi fields still use their old detection until each reads `loadCapabilities`. | Fixtures from a DSA, a swconfig and a no-switch device give the right capabilities; restart keeps them; no extra SSH session (rides the poll). |

## 10. Exact place for every fact

His clarification (2026-11-15): a bucket means the exact category and place a fact fits, not a blob. An SSID read from a backup must land as "Wi-Fi network Garden, on Hall AP, 5 GHz radio", the same row the Wi-Fi page reads. Raw UCI text stays only as history for diffs and restore.

### 10.1 How

- Ingest parses each reading once into **typed records**, each with an address: `category / entity / key / field`, e.g. `wifi / network / Garden@hall-ap:radio1 / encryption`.
- Secrets never land readable: `secretOptionName` decides by option name, a value with a URL password counts as secret, and `other / uci section` records keep option names with digests only. Change lines show old and new values to Admin only.
- L0e: the channel list read at preview and apply goes through `ingestChannelScan` like auto channel; the dnsmasq and radio state read around one apply (`apply_health`) is compared and dropped (safety re-check, listed in the ingest guard).
- L0c: more option names count as secret (key, psk, token, passphrase families) in stored records and in the settings editor view; firewall fields in stored records use the zone name, not its position.
- One store write per device at a time (per-device advisory lock in both ingest functions). A config read carries the time it began; one that began before the newest stored read is dropped.
- Records follow the newest snapshot: `devices.records_snapshot_id` and `records_version` say what they were built from; ingest and a startup pass rebuild them when the snapshot or `recordsVersion` (the parser rules) differs. Bump `recordsVersion` with every parser change. Ingest refuses a partial export (no `network` or `system` package).
- One typed table (or JSONB-typed rows in one `device_records` table, decided in S1) per entity. Pages and features read typed records only. No feature parses UCI or command output itself.
- Every record keeps `device_id`, `source`, `read_at`, `first_seen`, `last_seen`, and its user-layer overrides (section 8).
- One parser per source in one place (`devicestate_parse.go`); today's duplicates (`parseUCIExport` callers in 11 files, `wirelessFields`, `parseNetworkConfig`, `radioBand`, `roamingMembers`, `parseVLANObservation`, IPAM `uciSections`) become callers of the typed records.

### 10.2 Category tree

| Category | Entity (key) | Main fields | From |
|---|---|---|---|
| device | device (id) | name, role, model, board, release, MACs, uptime, memory, storage, status | facts, status poll, user |
| device | package (device, name) | version, source | firmware inventory |
| device | port (device, port) | kind (ethernet, wifi, bridge, conduit), link, speed, label | VLAN observation, user label |
| device | board (device) | switch kind (DSA, swconfig, none), switch name, CPU port, port roles (LAN, WAN) | `/etc/board.json` (S14, built) |
| device | led (device, name) | role (running, boot, Wi-Fi, port), trigger, brightness | `/sys/class/leds`, `board.json` (S14, built); its saved setting is the `system / led` record (L19) |
| wifi | radio (device, radio) | band, channel, width, power, country, disabled | UCI `wireless` |
| wifi | network (SSID) | security (WPA2, WPA2/3, WPA3, OWE, open), roaming (r/k/v), hidden, guest, excluded from roaming | UCI `wireless` (all APs merged), user |
| wifi | network on AP (SSID, device, radio) | interface, VLAN/bridge, enabled, key digest | UCI `wireless` |
| wifi | neighbour AP (device, BSSID) | SSID, channel, signal, seen | channel scan |
| wifi | DFS channel (device, channel) **built** | state (usable, available, unavailable) | `iw phy channels` on the auto channel read (R12; stored and used by advisor) |
| wifi | radar event (device, channel) **built** | channel, count ("at least": the log is a ring buffer), last_seen | `logread` on the auto channel read (R12; stored and used by advisor) |
| services | usteer setup (device) **built** | status (`ok`, `partial`, `failed`), `usteer_installed`, `usteer_running`, `nrsyncd_installed`, `nrsyncd_running`, `config_applied` | `wifi_usteer_setup` + `services / usteer setup` & `wifi / neighbour sync` (`POST /api/wifi/usteer/setup`) |
| wifi | usteer tuning (global) **built** | setting, old value, new value, source (`suggestion`, `auto_tune`, `undo`), status, undo reference | `wifi_usteer_settings`, `wifi_usteer_tuning_history` |
| wifi | schedule (SSID) **built** | enabled, weekday windows, paused_until, per-device crontab apply status (`wifi_schedules`, `wifi_schedule_applies`) | user (R10), `wifi_schedules_api.go` |
| firewall | client block or pause (client) | kind (block, pause until), rule section or AP deny-list entry, who set it | UCI `firewall` / `wireless` tagged rule, user (L18, N7, planned) |
| wifi | client (client key) | name, label, owner, type, hidden | client poll, DHCP, rDNS, OUI, user |
| wifi | client on AP (client, device) | signal, link rates, retries (planned, G7a), connected, room, since | client poll, rooms |
| network | interface (device, name) | proto, IP/CIDR, gateway, DNS, device/bridge | UCI `network` |
| network | VLAN (device, id) | ports, tagged/untagged | UCI `network`, VLAN observation |
| network | link (child) | parent, ports, medium, state, confidence | section 8.3, connections |
| network | switch (id) | name, ports, uplink | user |
| network | route (device, prefix) | via | VLAN observation |
| addresses | subnet (device, interface) | CIDR, pool start/end, lease time | UCI `dhcp` + `network` |
| addresses | reservation (device, section) | name, MACs, IP | UCI `dhcp` |
| addresses | lease (device, MAC) | IP, name, expires | lease file |
| addresses | imported lease (MAC) | IP, name, imported on | user paste or upload (AO7, planned) |
| addresses | neighbour (device, IP) | MAC, seen | ARP |
| addresses | address (IP) | merged sources, note, role, tag, conflict | derived from the rows above + user |
| firewall | zone, forwarding, rule (device, section) | name, networks, policy | UCI `firewall` |
| network | bridge multicast (device, bridge) | `igmp_snooping`, `multicast_querier`, seen multicast groups and senders (counts only) | UCI `network`, bridge read (L13, planned) |
| services | watchcat (device) | enabled, ping address, check every, wait before restart, restart limit, restarts in 24 h, last restart | UCI `watchcat`, restart log (L19, planned) |
| system | device certificate (device) | subject name, issuer, expiry, source (self-made, own, ACME); **no key** (sealed path 5.4) | `uhttpd` config and certificate file read (L11, planned) |
| services | WireGuard interface (device, name) | address, port, peer count, last handshake per peer; keys never stored (digest only) | UCI `network`, `wg show` (L21, planned) |
| services | service (device, name) | enabled, running (dnsmasq, hostapd, nrsyncd, usteer) | health, nrsyncd check, usteer setup |
| system | settings (device) | hostname, timezone, NTP, log | UCI `system` |
| system | offload (device) | engines present and active (NSS/ECM, SFE, PPE, WED), `flow_offloading` flags, Wi-Fi offload, build support, SQM active; recommendation is derived, not stored | offload read (NO0, planned) |
| traffic | counters (device/iface/client, hour) | rx, tx | usage poll |
| probes | probe run (id) | kind, result, evidence | port probe, mesh (security: peer authorized, open-mesh check), path test, rogue DHCP |
| probes | speed test (router, time) | down, up, latency idle and loaded, server | app-side test (OB4, planned) |
| network | internet health (router, time) | WAN up or down, outage start and end, gateway latency | status poll (N7, planned) |
| outside | name hint (client) | rDNS, vendor, HA area | rDNS, OUI, Home Assistant |
| home | room, placement, anchor, Zigbee hint | name, shape, position, room occupancy hint (read-only) | user, Home Assistant (`ha_anchors`, `ha_zigbee_hints`) |
| history | change (id) | address of record, old → new (no secrets), source, when | ingest, user writes |

L2 added typed records for the settings catalog (`recordsVersion` 3): `system / ssh access` (dropbear), `system / web access` (uhttpd), `system / time` (timeserver), `system / led`, `system / mount` (fstab), `addresses / dns service` (dnsmasq), `network / device`, `network / globals`, `firewall / defaults`, `firewall / ipset`. The settings GET (`/api/devices/{id}/settings`) reads the newest stored configuration through `stateConfigOf`, opens no SSH session, and returns `read_at` and `read_source`; the page asks `POST /api/devices/{id}/refresh` for a fresh read in the background. Still to come: `system / ssh key`, `system / scheduled task`, `system / startup script`, `services / <package>` and the Status volatile records (L11, L19, L20, L22).

UCI packages with no category yet (e.g. `snmpd`, `ddns`) are stored as raw sections under `other / uci section (device, package, section)` so nothing is dropped; a new category is added when a feature needs it.

### 10.3 Slice

| Slice | What | Done when |
|---|---|---|
| S1b typed records | Parser + typed records for wifi, network, addresses, firewall, system; written by ingest; change rows use record addresses. Part of S1. | Fixture tests: one UCI export produces the expected records; an SSID added by hand appears as a `wifi / network on AP` record and as a change "New Wi-Fi network Garden on Hall AP". |
| S5 (updated) | Readers move to typed records, not to `config_snapshots`. | Grep: `parseUCIExport` called only in `devicestate_parse.go` and config history. |

