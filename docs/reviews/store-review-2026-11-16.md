# Device-data store review, 2026-11-16

Whole-store review of slices S0-S13 (#592-#603, #605-#607) against [device-data.md](../device-data.md). Read-only review: no code changed. Line numbers are for main at b993be7. Nothing here was run on a real device.

Rules checked: one ingest path; every fact in an exact typed bucket, never read-and-drop; every consumer reads only the store; outside-change check on by default with a card for every change.

Contents: [Verdict](#verdict) · [High](#high) · [Medium](#medium) · [Low](#low) · [Buckets with no reader](#buckets-with-no-reader) · [What is sound](#what-is-sound) · [Fix order](#fix-order)

## Verdict

The core is sound: one transaction per config ingest, typed records, change rows, one reader with a parse cache, read-only toward devices. But four things break his rules today:

1. The outside-change check most likely never runs on a stock device (R1).
2. Typed config records are missing for every device that already had a snapshot (R2).
3. Device status and Wi-Fi client changes no longer reach open pages (R3).
4. About 14 call sites still read the full config and drop it; the guard test cannot see them (R4).

Most typed records are written but nothing reads them yet (see the table near the end). Fix R1-R4 before building one-button setup on the store.

Severity: **High** = wrong data, lost data, or a rule broken for all users. **Medium** = wrong in some cases, or a false card. **Low** = cost, polish, small gaps.

## High

### R1. Outside-change check uses `stat`, which stock OpenWrt does not have

- **Fixed** (PR "Outside-change check without stat"): the stamp is now `sha256sum` per file (`md5sum` fallback), shell builtins only. A check that cannot run is stored (`device / config check`) and shown as an attention card and on "What changed". Tests run the real command text in `sh` and BusyBox ash and parse real BusyBox output. Still open: the lab run on a real OpenWrt rootfs and a check on a real device.

- Where: `cmd/openmanage/devicestate_outside.go:14-19` (`stat -c '%n %Y %s' /etc/config/*`), `:44-46` (a failed command returns silently).
- Problem: OpenWrt's default BusyBox is built without the `stat` applet (`BUSYBOX_DEFAULT_STAT` is `n` in `package/utils/busybox/Config-defaults.in`, checked on OpenWrt main today). On a device without the `coreutils-stat` package the command fails, `readConfigCheck` returns an empty check, and nothing is logged or shown. S3 then never notices an outside change. With scheduled snapshots off by default, the store only learns config from user actions. The tests use a fake session, so CI cannot catch this.
- Check first: `ssh root@<device> "stat -c '%n %Y %s' /etc/config/*"`. If it prints "not found", this is confirmed.
- Fix: use an applet that is in the default build. `sha256sum /etc/config/*` (default `y`) gives a stronger stamp than mtime and size; only digests leave the device. Or `ls -ln --full-time /etc/config`. When the stamp command fails, store a per-device "outside-change check not working" state and show it on the device page.
- Done when: a lab run on a real OpenWrt rootfs (no extra packages) shows a hand-made `uci set` + `uci commit` as a change within one poll; a failing stamp command is visible on the device page; a test runs the real command text against a BusyBox container.

### R2. Typed config records are never built for devices that already have a snapshot

- **Fixed** (PR "Rebuild typed records"): `devices.records_snapshot_id` and `records_version` say what the records were built from; ingest rewrites when either differs from the newest snapshot or `recordsVersion` (`devicestate_parse.go`). A startup pass rebuilds from stored snapshots with no device contact and no change rows. Tidy-up asks nothing about Wi-Fi networks while any device's records lag. R28 fixed in the same PR: text without the `network` and `system` packages is refused (`partial_export`).

- Where: `cmd/openmanage/devicestate_ingest.go:117-122`.
- Problem: records are rewritten when the config changed or when the device has no row in `device_records` at all. The status poll writes a `device/device` fact first (`monitoring.go:494`, before `ingestOutsideChange` at `:495`), so `have` is true and the unchanged-config path skips `writeDeviceRecords`. Every device that had a snapshot before this deploy gets no `wifi`, `network`, `addresses`, `firewall` or `system` records until its config next changes. The same check means a later parser change (new category, new key rule) never rebuilds old records.
- Effect: claim checks stay silent (`claim_checks.go:96`, `HasConfig` false). Tidy-up can show a false card: `tidy_up.go:53-61` treats an SSID as gone when no record names it, and `:91-92` reads only typed records, so an excluded SSID that lives on a not-yet-rebuilt device gets "No device has that Wi-Fi network now". One click on Remove deletes a real roaming exclusion.
- Fix: track which snapshot the records were built from. Add `devices.records_snapshot_id` and a `recordsVersion` constant in `devicestate_parse.go`; rewrite records when the newest snapshot id or the version differs. Add a one-time startup pass that rebuilds records from each newest snapshot (no device contact).
- Done when: DB test: snapshot stored, facts stored, then an unchanged re-read leaves config records present; bumping `recordsVersion` rebuilds on the next ingest; tidy-up asks nothing while any device with a snapshot has no config records.

### R3. Status and client changes do not move `state_version`; pages show old data

- **Fixed** (PR "Status and client changes move the version"): one helper `bumpStateVersion`; `bumpIfStatusChanges` runs in the transaction of every status write (poll, health check, enrollment); the client poll bumps on connect, disconnect and roam, not on signal. R16 fixed (PR "Store leftovers"): ARP entries appearing or expiring no longer move the version; lease changes still do. R30 part: Dashboard and Software sources use the version instead of timers; Map, AP poll status and the ports card keep timers for values the version does not carry.

- Where: `cmd/openmanage/monitoring.go:475-481` (status update, no version bump), `wifi_clients.go` client poll writes (`applyClientPoll`, no bump), `web/src/networkState.tsx:49-62`.
- Problem: before S7 the provider re-read `/api/network-state` every 30 s. Now it re-reads only when `state_version` moves, on window focus, or after Refresh. The version moves on config, fact, observation and user-layer writes only. A device going offline, or a client roaming from one AP to another with no ARP or lease change, moves nothing. `Devices` and `Clients` in the snapshot stay old until something unrelated bumps the version. Design 3.1 lists Status and Clients as store domains.
- Fix: bump `state_version` in the same transaction when `devices.status` changes and when a client poll changes `wifi_client_state` (connect, disconnect, roam; not signal). One helper `bumpStateVersion(ctx, tx)`; replace the five copies of the `UPDATE device_state_meta` text.
- Done when: DB tests: status flip moves the version; a roam moves it; an unchanged poll does not. Web test: version move triggers one snapshot read.

### R4. Full-config reads still dropped; the guard test cannot see them

- **Fixed** (PR "Every full read is stored"): `readDeviceUCIExport` stores what it reads; `exportDeviceConfig` is gone; the pre-write reads in auto channel, the settings batch, DHCP reservation preview and the Wi-Fi password change store their text. Not stored, by design section 4: the three Verify reads between apply and confirm (the apply stores its own read after confirm). Guard: `TestEveryFullConfigReadIsStored` counts export reads and stores per function, any receiver, with an exact allowed number and reason per exception; `TestEveryReadOperationHasABucket` makes every named read operation (through `run`, `runReadInput`, `runBinary`, `runWrite`) name its bucket or the reason it is not stored. Still open: partial `uci get` reads (hosts, interfaces, pools) are listed as not stored; rDNS, OUI and Home Assistant lookups are not covered; reads passed in a local variable are only seen by the older per-function check.

- Where: `cmd/openmanage/config_change_batch.go:208-225` (`readDeviceUCIExport`, `exportDeviceConfig`), `ingest_guard_test.go:17` and `:37-40`, `:71-76`.
- Problem: `exportDeviceConfig` throws the text away. Its callers never store: `auto_channel_run.go:191`, `:725`; `best_practice_fix.go:103`; `best_practice_undo.go:151`; `config_change_batch.go:267`, `:656`, `:752`, `:782`; `device_template.go:173`, `:177`, `:702`, `:804`, `:811`; `dhcp_reservation_changes.go:254`; `wifi_optimize_apply.go:236`, `:418`; `wifi_secret.go:460`. The allow-list says "every caller stores the text through ingestLiveExport", which is not true. Section 9.2 rule 1 allows pre-write safety reads only if they also ingest.
- Guard weaknesses: (a) a function passes if it calls anything named `ingest*`, `capture*`, `store*` or `persist*`, even when three other reads in it are dropped (`ipam_auto_run.go:339-342` reads hosts, interfaces and pools, stores only leases); (b) it only matches `.run(`, not `.runReadInput(`, `.runBinary(` or reads sent through `.runWrite(` (`opUCIGetHosts`, `opUCIGetInterfaces`, `dhcp_pool.go:242`, `:264`); (c) helpers one call away from `session.run` are invisible; (d) rDNS, OUI and Home Assistant lookups (rule 9.2.1) are not covered.
- Fix: make `readDeviceUCIExport` ingest (source refresh, not own change) and delete `exportDeviceConfig`; callers that hold a session use `exportDeviceConfigText` + `ingestLiveExport`. Change the guard to work per read: every operation value passed to a session method must be in a table `operation name -> bucket or reason`, checked by test.
- Done when: grep finds no caller of an export operation whose text does not reach `ingestConfigExportAs`; the guard fails when one read in a function is dropped; allow-list reasons are true.

## Medium

### R5. False "changed outside OpenManage" from reads during an apply

- **Fixed** (PR "Store leftovers"): a read that is not our own change and differs from the stored one is not stored while a change, restore or flash holds the device (`ingestConfigRead`, same result as a stale read). The clear-drift-after-confirm part was not needed, since the false row is never written.

- Where: `devicestate_refresh.go:49-81`, `devicestate_live.go:32-41`, `roaming_profile_runs.go:147`, `wifi_consistency.go:487`, `settings_view.go:85`; compare `devicestate_outside.go:56`.
- Problem: only the poll checks `scheduledJobBusy`. A Refresh, settings editor load, topology refresh or roaming read during the 60 s rollback window ingests the half-applied config with `ownChange=false`. That stores a drift snapshot and outside-change rows. The apply's own read afterwards sees the same digest, so nothing corrects it. If the apply rolls back, a second false change is stored. Design section 4 says a read inside a rollback window is not stored. Same result when the follow-up snapshot fails (`config_change_batch.go:813-815`).
- Fix: in `ingestConfigExportAs`, when `ownChange` is false and `deviceBusy` reports a job, skip the store (return a "busy" result). After an apply confirms, if the newest snapshot is an unreviewed drift row with the same digest, clear its drift flag and mark its change rows own.
- Done when: DB test: ingest during a running `config_changes` row stores nothing; apply then confirms; no drift row, no attention card.

### R6. Two ingests of one device at once write duplicates; merge can lose an update

- **Fixed** (PR "Ingest lock"): both ingest functions and the startup rebuild take one per-device advisory lock first (`deviceIngestLockSQL`), so reads are stored one at a time and a merge reads the old fields under the lock. Callers that know when the read began pass it (`configRead.StartedAt`: poll, snapshot, Refresh, backup); it becomes `read_at`, and a read that began before the newest stored read is not stored (`captureResult.Stale`). Reads through `ingestLiveExport` do not carry a start time yet.

- Where: `devicestate_ingest.go:71-72`, `devicestate_facts.go:81-106`, `:150`, `devicestate_ingest.go:175-178`.
- Problem: `SELECT ... ORDER BY ... LIMIT 1 FOR UPDATE` locks the old newest row. A second ingest waiting on that lock still gets the old row as "previous" after the first commits (the first inserted a new row, it did not change the locked one). It then inserts the same config again with a second set of change rows and a second drift row. A first-ever ingest has no row to lock at all. Triggers: Refresh in two tabs, Refresh while the poll exports, roaming read plus Refresh. `ingestRecords` has no lock either; with `Merge` it writes the Go-merged map (old fields plus new), so a slower writer can put back an old `revision` or `target` that a faster one just changed. Reads are also stored in arrival order, not read order: an export taken before an apply but stored after it becomes "newest".
- Fix: take `lockDeviceSQL` (`firmware_upgrade.go:97`) or `pg_advisory_xact_lock` on the device id as the first statement of both ingest functions. For `Merge`, send only the fields named now to SQL and let `fields || EXCLUDED.fields` merge. Pass the time the read started and refuse a config read older than the newest snapshot's `read_at`.
- Done when: DB test with two concurrent ingests of the same new config gives one snapshot and one set of change rows; an older read does not replace a newer one.

### R7. A long value with non-ASCII text makes ingest fail for that device every time

- **Fixed** (PR "Ingest survives odd text"): `clipValue` cuts between characters; `cleanText` replaces invalid UTF-8 and NUL bytes in record keys, field values and change rows; each change row is written under its own savepoint, so a refused row is logged and skipped. R20 in part: every failed config or fact store is logged with the device id and the error class (database error code, timed out, other), no values. R20 rest (PR "Store leftovers"): Refresh, backup, editor, Wi-Fi and roaming reads that cannot be stored write the `config check` failure, shown as the existing attention card and warning; a line on the device page is still open.

- Where: `devicestate_ingest.go:327-333` (`clipValue` cuts at byte 57), used by `:314-315`.
- Problem: a cut inside a multi-byte character gives invalid UTF-8. PostgreSQL rejects the `device_changes` insert, the transaction rolls back, and the caller only logs "could not store". The previous snapshot stays, so every later read fails the same way. Triggers: a changed option over 60 bytes with accents, CJK, Hindi or emoji (rule names, descriptions, list values). An SSID with bytes that are not UTF-8 breaks the summary the same way (`:254-255`, `recordLabel`).
- Fix: clip on rune boundaries; pass every summary, old and new value through `strings.ToValidUTF8`. A change row that cannot be written must not fail the snapshot: store the snapshot and records, log the row.
- Done when: unit test for `clipValue` with multi-byte input at the cut; DB test: ingest with a 100-byte emoji value and with an invalid-UTF-8 SSID succeeds.

### R8. Secrets and privacy in typed records and change lines

- **Fixed** (PR "Store secrets"): one test `secretOptionName` (name test plus `pincode`, `pin`, `*_pin`, `community`, `param_opt`, `param_enc`, minus an allow-list: `auth_server`, `auth_port`, `acct_*`, `authoritative`, rekey and keepalive timers); any value with `user:pass@` is a digest; every option of `other / uci section` is a digest (names only). Change lines carry values for Admin only (list and attention card). `recordsVersion` 2 rewrites stored records at startup; migration 088 blanks old change rows. Still readable by design: typed categories that pages read (internet login name, firewall rules, address lists).

- Where: `uci.go:140` (`secretOption`), `devicestate_parse.go:77-81`, `devicestate_ingest.go:313-316`, `devicestate_changes.go:33-36`, `permissions.go:80`.
- Problems:
  1. The secret test is by option name: `key|pass|secret|psk|token|private|auth|cred`. It misses `pincode` (SIM PIN on qmi/mbim/ncm/3g), SNMP `community`, DDNS `param_opt` / `param_enc`, and any URL with a password inside (`url`, `update_url`). These land as plain text in `device_records.fields` and in `device_changes.old_value/new_value/summary`.
  2. Every non-secret option of every package is now plain JSONB in `device_records` ("other / uci section"). Design section 4 says config text stays encrypted at rest. PPPoE usernames, MAC lists and firewall rules are now readable from a database dump or backup.
  3. `GET /api/device-changes` is open to every role and its comment says summaries carry no values, but the default summary prints old and new values (`:314`). A read-only user sees e.g. the PPPoE username or a firewall rule change.
  4. The same test over-matches: `auth_server`, `auth_port`, `keepalive`, `authoritative` are stored only as digests, so no typed reader can use them (RADIUS, DHCP claim checks).
- Fix: explicit deny-list of secret options per package plus the name test; add `pincode`, `community`, `param_opt`, `param_enc`, `pin`; redact `user:pass@` in any value. Explicit allow-list for the over-matched names. Either encrypt `fields` for the `other` category or store only its option names there. Serve values in change lines to Admin only; others get "Setting X changed".
- Done when: fixture test: an export with `pincode`, `community` and a URL password produces no plain copy in records or changes; a viewer's change list has no values; `auth_server` is readable from the record.

### R9. The freshness line can be wrong in three ways

- Where: `devicestate.go:194-207`, `network_state.go:70-74`, `devicestate_outside.go:53`, `devicestate_ingest.go:83`, `web/src/stateRefresh.ts:24-34`.
- Problems:
  1. One global value: the newest read of any device. A device not read for days shows "Updated 2 min ago". Design 3.5 asked for `config_read_at` and `config_source` per device.
  2. When the poll's stamp matches, nothing updates `read_at`. A network checked every 5 minutes shows "Updated 3 d ago, from a backup".
  3. After every OpenManage apply the stamp differs, the poll exports, the digest is unchanged, and the unchanged path sets `source='outside_change'`. The line then reads "from a change made outside OpenManage" although nothing was.
- Fix: per-device `read_at`, `read_source` and `checked_at` in the devices list of `/api/network-state`; a matching stamp sets `checked_at` (and `last_verified_at`); the unchanged path keeps the source when the new one is `outside_change`. Cards show the oldest device, or name the stale ones.
- Done when: DB tests for the three cases; the device table shows per-device freshness.

### R10. Change list hides config changes; fact changes are shown nowhere

- Where: `devicestate_changes.go:62-88`, `attention_sources.go:147-166`, `devicestate_facts.go:132-148`.
- Problem: the list query takes `limit*4` newest rows of all kinds and drops non-config rows in Go. One firmware inventory after a flash writes one row per changed package (often over 100), so the device's config changes vanish from "What changed". Fact change rows (package added or removed by hand, release changed) are stored but no page or card ever reads them. A package installed over SSH is an outside change with no card, which misses decision 2 ("every outside change gets an attention card").
- Fix: add a `domain` column to `device_changes` (config, facts) set at write time; filter in SQL. Decide: show fact changes in Activity and raise a card for outside package changes, or stop writing them.
- Done when: DB test: 500 package rows plus 3 config rows returns the 3; an outside package install gives a card or no row at all.

### R11. Claim checks can ask false questions, and one click changes safety inputs

- Where: `claim_checks.go:60-86`, `:96-118`, `:120-129`, `:139-140`, `:162-163`, `:329-331`; used by `config_change_batch.go:691-696`.
- Problems:
  1. "Hands out addresses" is judged from `dhcp` sections only. A plain access point with dnsmasq disabled as a service, or DHCP relay, still has a `lan` section without `ignore`: false question, and "looks like a router" when it also keeps the default `wan` section. A router whose WAN interface is not named `wan*` and is not PPPoE looks like an access point.
  2. "Use what the devices show" writes `devices.role` and `dhcp_host`, which `settingsGuardMessage` uses to block unsafe writes. A wrong guess plus one click weakens a guard.
  3. No age check: a mesh probe record from weeks ago, or records of a device offline for a month, are compared with today's claim.
  4. Only claims with a ledger row are checked (`:139-140`). Roles and wiring set before S9 have no row, so they are never checked.
  5. The records query loads every `network`, `addresses` and `wifi` row of every device, including forwarding table, ARP, leases and scan rows, on each Home load and each answer.
  6. The signature is the card wording (`:94`); rewording a card asks every kept question again.
- Fix: use the stored `device/services` record (dnsmasq running) and the default route from `network/live route` as evidence; ask only when two independent facts agree; skip evidence older than 24 h and show its age on the card; back-fill ledger rows for existing non-default claims in a migration; filter the query by entity; build the signature from kind and values.
- Done when: fixture tests for dumb AP with dnsmasq off, relay, router with `internet` interface, stale evidence; query plan reads only the four entities.

### R12. Address observations lose facts, and consumers read memory, not the store

- Where: `devicestate_facts.go:333-355`, `ipam.go:230-249`, `:733`, `wifi_clients.go:498-516`, `ipam_auto_run.go:354`, `ipam_stale_auto.go:248`, `usage_devices.go:258`, `usage_ports.go:285`, `:363`.
- Problems:
  1. Key is the MAC, one row each: a MAC with several addresses (IPv6, two subnets) keeps one. Design 10.2 keys neighbours by IP. Lease expiry is not stored.
  2. Leases read from a device are dropped unless the user marked it `dhcp_host` (`ipam.go:232`). The claim may be wrong (that is what R11 checks), so this is read-and-drop.
  3. The client poll replaces the device's rows even when the read was cut short; only the stale-rule path checks `sideTablesTruncated`. Rows past the cut are deleted. `ipamObsMax` cuts silently too.
  4. IPAM, reservations, Usage devices and Usage ports read the in-memory `ipamObs`, `leaseNames` and `wifiLabels`. The store copy is only reloaded at start (`:359-400`), and only for `ipamObs`: lease names and interface labels are empty after a restart until the next poll. IPAM auto and stale runs write newer leases to the store but not to memory, so the two differ.
- Fix: key leases by `MAC/IP` and neighbours by IP; store expiry; store leases from every device with a `trusted` field instead of dropping; never `Replace` from a truncated read; make `ipamObs`, `leaseNames`, `wifiLabels` thin caches filled from `device_records` (one loader), or read the store directly.
- Done when: restart keeps Usage port names; a client with IPv4 and IPv6 shows both; truncated poll deletes nothing.

### R13. Unnamed UCI sections are keyed by position

- Where: `uci.go:48-54`, `devicestate_parse.go:107-139`.
- Problem: an unnamed section gets the name `@type[n]`. Firewall forwardings, unnamed rules, `network` `device` sections, routes and `dnsmasq` are usually unnamed. Adding or removing one shifts every later index, so one real change is stored as many "changed" rows with wrong old and new values, and the attention card lists them all.
- Fix: natural keys: forwarding `src->dest`, device `name`, route `interface/target`, bridge-vlan `device.vlan` (done), rule and redirect `name` (done) else a short hash of the section's options.
- Done when: fixture test: inserting one unnamed rule in the middle gives exactly one "New firewall rule" row.

### R14. Facts read and dropped

- Where: `operations.go:71-76` with `inventory.go:49-56`; `devicestate_probes.go:73-104`; `topology_store.go:46-78`; `nrsyncd_status.go:60`.
- Problems: the status poll reads uptime, memory and overlay storage every 5 minutes and keeps only the board (design 10.2 lists them under device). A device's own MAC addresses and BSSIDs are not stored anywhere (design 3.1 Facts; connections C9 needs them to match forwarding rows to devices). Channel scan: the survey is dropped when a scan has 200 or more neighbours (`:82-84` returns before the survey loop), the neighbour SSID is not kept, and an empty scan leaves old rows forever (`:109-111`). The forwarding table keeps one port per MAC (no VLAN). nrsyncd keeps counts, not the neighbour list.
- Fix: parse the three poll outputs into `device/resources`; add `macs` to `device/device` from `ubus call network.device status` or the port read; write survey rows before the neighbour cap and store SSID; let an empty scan clear rows.
- Done when: fixture tests per item; record list in section 10.2 matches what is stored.

## Low

| # | Where | Problem | Fix |
|---|---|---|---|
| R15 | `devicestate_facts.go:81`, `devicestate_ingest.go:179-183` | Every client poll loads all non-config rows of the device (packages, forwarding, scans) and rewrites every lease and neighbour row even when unchanged (`read_at`, `last_seen`). With 1 min polls that is a steady stream of dead rows. | Load only the entities the write owns; skip rows whose fields did not change; keep one `read_at` per device and entity group. |
| R16 | `devicestate_facts.go:112-126`, `:166-176` | Lease and ARP churn moves `state_version`, so every open browser re-reads the whole snapshot, including up to 500 `user_facts`, most minutes. | Separate counter for observations, or bump only when a page-visible value changed. |
| R17 | `devicestate.go:199` | `ORDER BY read_at DESC LIMIT 1` over all snapshots on each snapshot build; no index on `read_at`. | Index, or keep the value in `device_state_meta`. |
| R18 | `devicestate_refresh.go:16-20`, `:164-168` | Fleet Refresh has 25 s in total, 3 at a time, inside one request. Large fleets or a few offline devices give "ran out of time". No joining of two Refresh clicks. It reads config and board only, not ports, leases or packages. | Background run with progress; one run at a time; read the same set as the polls. |
| R19 | `devicestate_refresh.go:76`, `devicestate_ingest.go:127-131` | A user's Refresh is audited as `scheduled: true` with no user. | Pass the user id. |
| R20 | `devicestate_facts.go:237-239`, `devicestate_live.go:38-40`, `device_backups.go:279`, `roaming_profile_runs.go:147` | Store failures are logged without the error or dropped (`_, _ =`). A device that cannot be stored (R7) looks healthy. | Log the error class; count failures per device; show "could not store the last read" on the device page. |
| R21 | `wifi_clients.go:447-448`, `topology_store.go:226-228` | Client poll takes the first 50 devices only; topology cuts at `vlanMaxDevices`. Both silent. | Page through all devices; say when a cap hides something. |
| R22 | `userfacts.go:41-54`, `:65` | Ledger holds who and when only, no value and no audit (design 8.2 rule 5). One row covers role, DHCP and Wi-Fi-absent together, so "You set this, 3 Nov" can name the wrong edit. Only the newest 500 rows are served. | Key per field; serve by key for the page that asks. |
| R23 | `tidy_up.go:180` | `GET /api/tidy-up` deletes ledger rows. | Move the prune to device delete or a daily job. |
| R24 | `migrations/082_device_state_ingest.sql:5` | Old snapshots are labelled source `poll`; they were manual, scheduled or apply. | Default `unknown`. |
| R25 | `maintenance_ops.go:106-118`, `nrsyncd_status.go:44`, `wifi_package_upgrade_api.go:96` | GET handlers still open SSH on page load. They store the answer, but the page does not read the store. | Serve the stored record with its age; Refresh reads live. |
| R26 | `devicestate_changes.go:64`, `migrations/082:28`, `config_snapshots.go:19` | When a drift snapshot is pruned (100 per device), its change rows count as reviewed. | Keep unreviewed drift snapshots out of the prune. |
| R27 | `config_snapshots.go:18` | A config over 512 KB is never stored; silent on the poll. | Show it on the device page. |
| R28 | `devicestate_ingest.go:49-61` | Ingest trusts any UCI text as the full config. A partial export passed by mistake would delete records and raise "Removed ..." rows. | **Fixed with R2.** Refuse text without the `network` and `system` packages. |
| R29 | `devicestate_outside.go:14-19` | The check covers `/etc/config` only. SSH keys, `rc.local`, crontabs and hand-installed packages are not noticed. | Decide scope; say it in the docs. |
| R30 | `web/src/components/Dashboard.tsx:67-71` and 26 other `startPoll` users | Dashboard still polls devices and attention every 30 s next to the version poll; M8 is half fixed. | Move them to `ReloadOnStateChange` once R3 is in. |

Known leftovers (not new): probe storage for the planned rogue-DHCP check; a typed reader for scan records on the Wi-Fi advisor.

## Buckets with no reader

Rule: all consumers read the store. Today the typed store is mostly write-only. Readers still parse UCI text from `stateConfigs` (15 `parseUCIExport` call sites) or use their own tables and memory.

| Records | Written by | Read by |
|---|---|---|
| `wifi/radio`, `wifi/network on AP`, `network/interface`, `addresses/subnet` | config ingest | claim checks, tidy-up only. Wi-Fi page, roaming advisor, IPAM, guest, best practice parse UCI text. |
| `network/VLAN`, `network/route`, `addresses/reservation`, `firewall/*`, `system/settings`, `other/uci section` | config ingest | nobody |
| `device/device` | poll, inventory, Refresh | only to fill `devices.model/firmware` |
| `device/package` | inventory | nobody; Firmware and Software pages read `firmware_inventories` (second copy, rule 9.2.2) |
| `device/resources`, `device/health detail`, `device/services` | inventory, health button, maintenance list | nobody |
| `wifi/radio state`, `wifi/neighbour sync`, `wifi/neighbour AP`, `wifi/channel survey` | inventory, nrsyncd, auto channel | nobody (auto channel reads `wifi_channel_state`) |
| `wifi/mesh uplink` | mesh probe | claim checks |
| `addresses/lease`, `addresses/neighbour` | client poll, IPAM auto | startup reload into memory only |
| `network/port`, `forwarding`, `arp`, `live route`, `port summary` | VLAN reads | topology page |

Decide per row: move the consumer to the record, or drop the record. Roaming advisor, DHCP/IPAM, Map, Usage and the Wi-Fi page are not on typed records yet; Map and Usage do not use the store at all (own tables, own timers).

## What is sound

- One transaction per config ingest: snapshot, records, change rows, version, audit commit together.
- Ingest never contacts a device; the outside-change read reuses the poll session.
- Secret options are keyed digests in records; change lines for them say "value not shown".
- `stateConfigs`: one header query, decrypt and parse only for a new snapshot, a copy per caller.
- Facts, observations and config each own their rows; a config rewrite never deletes a fact.
- A truncated inventory never deletes packages; a failed read keeps the last stored state.
- Claim and tidy-up answers are rechecked on the server and audited; nothing user-made is deleted without a click.
- Migrations 082-086 are additive and safe to roll back.
- Topology opens from the store with no SSH and keeps offline devices drawn.

## Fix order

One PR each, Sonnet, in this order. Each updates plan.md in one line.

1. R1 (check on the AX23 first), with the lab test.
2. R2 + R28.
3. R7 + R20 (ingest cannot fail silently).
4. R6 (device lock in both ingest functions).
5. R3 + R16 + R30 (what moves the version).
6. R4 (reads and guard).
7. R5.
8. R8.
9. R9, R10.
10. R11, R12, R13, R14.
11. Low items when the file is touched.

Then pick per row of "Buckets with no reader" before OB0-OB6 read from the store.
