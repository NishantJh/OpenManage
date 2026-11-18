# RAW backend deep-dive report — 2026-11-18 (verbatim subagent output)

Provenance: read-only exploration agent, session `ses_e1096b92affegroszFr7Myd4Es`, repo at commit `703914cc`, branch `ext/radar-line`. Distilled into [backend-structure-review-2026-11-18.md](backend-structure-review-2026-11-18.md); this file keeps the full detail (line counts, call-site counts, evidence).

---

# Backend structure review — OpenManage (`D:\Git Folders\OpenManage\cmd\openmanage`)

All relative paths below are under `D:\Git Folders\OpenManage\cmd\openmanage\` unless prefixed with the repo root. Raw line counts use `ReadAllLines` (blank lines included).

## 1. Startup and wiring

**`main.go` is 1,347 lines, 30 top-level funcs, 271 route registrations.** It is simultaneously the composition root, the migration runner, the route table, and home to auth, device CRUD and audit code.

Startup sequence (`func main()`, lines 536–668):

1. `env("DATABASE_URL", ...)` → pgxpool with 30 connect attempts / 2 s backoff; pool tuned `MaxConns=10, MinConns=2, MaxConnLifetime=30m` (`main.go:543-570`).
2. `applyMigrations(ctx, pool)` (`main.go:179-250`) — embedded `migrations/*.sql`, sorted by name, each in its own transaction, recorded in `schema_migrations`, serialized by advisory lock `migrationLockKey = 0x4f4d4947 // "OMMIG"`. **Refuses to start if the DB lists a migration the binary doesn't have** (`main.go:221`).
3. `bootstrapAdmin` (env-based first admin or first-run UI path), `announceFirstRunSetup`, `parseTrustedProxies`.
4. Route registration: `registerRoutes(a, mux.HandleFunc)` (`main.go:252-534`) — a single flat list of method-prefixed patterns (`"POST /api/devices/{id}/backups"`), 271 total (263 `handle` + 8 `handleLong`). `registerRoutes` takes the registration func as a parameter purely so tests can replay the table (`route_roles_test.go`, `web_routes_test.go`).
5. Optional RADIUS UDP listener when `OPENMANAGE_RADIUS_LISTEN` is set.
6. Synchronous pre-serve recovery: `recoverInterruptedRuns` (`run_recovery.go:17`), `rebuildStaleRecords`, `loadObservationsAtStartup`.
7. Background goroutines: `monitorLoop`, `recoverFirmwareUpgradesAtStartup`, `recoverPackageInstalls/Removals/WifiPackageUpgrades/ReinstallBatchesAtStartup`, `previewCleanupLoop`, `reconcileAddressMovesAtStartup`, `guestPassExpiryLoop`, `guestBotLoop` — 10 schedulers plus the optional RADIUS serve loop.
8. Handler chain: `securityHeadersWith(frontendFallback(a.authMiddleware(mux)), a.secureCookie)` (`main.go:635`) — security headers → SPA fallback for non-`/api` → auth → mux. Server timeouts: ReadHeader 5 s, Read 15 s, Write 30 s, Idle 60 s; graceful shutdown waits for the monitor loop and RADIUS listener (5 s cap each).

**Middleware chain per request:**

- `authMiddleware` (`main.go:701-736`): skips `/api/healthz`, `/api/auth/login`, `/api/setup`, `/api/setup/status` and all non-API paths; validates `om_session` cookie (SHA-256 hash lookup in `sessions` joined to `users`, expiry + `disabled_at IS NULL`); for POST/PUT/PATCH/DELETE enforces double-submit CSRF (`om_csrf` cookie vs `X-CSRF-Token` header, constant-time compare, additionally bound to the session's `csrf_hash` — migration `076_session_csrf_hash.sql`). Stores `authUser` in context under `userContextKey`.
- Authorization is **not** middleware: every write handler calls `require(w, r, "action")` (`permissions.go:269`) against a single map of ~210 action keys → `rolesAdmin/rolesOperate/rolesAll` (`permissions.go:23-242`). Unknown actions are refused; `actionsFor(role)` feeds UI visibility.
- Deadline middleware `withDeadline` (`main.go:1313`): every route gets `apiRequestTimeout = 25 s`; `handleLong` is the only escape hatch (8 routes: device backup create, package-source create, Wi-Fi optimize apply, network-state refresh, device refresh, auto-channel preview/revert, config-change-batch apply), each with its own timeout plus `longWriteGrace`.
- Body decoding: `decodeJSONBody` (`main.go:1294`) — `MaxBytesReader`, `DisallowUnknownFields`, single-object-only, optional `allowEmpty`. Responses via `writeJSON/writeError/writeErrorCode`.
- `handler_helpers.go` (39 lines) provides the intended modern helpers — `currentUser`, `pathDeviceID`, generic `queryAll` — but its own header concedes partial adoption: *"New handlers use these; old ones move over when a feature is touched."* `main.go` handlers still use raw `r.Context().Value(userContextKey)` and inline `validUUID(r.PathValue("id"))` (e.g. `createDevice` at `main.go:955`, `getDevice` at `main.go:991`).

Login (`main.go:738-814`) includes per-IP and per-name rate limiting (`login_rate_limit.go`, 186 lines), dummy-hash bcrypt for unknown users, and transactional session creation + `auth.login` audit event.

## 2. Subsystem inventory

Non-test distribution of the 177 production files (raw lines): **13 files ≥ 800, 30 files 500–799, 46 files 300–499, 48 files 150–299, ~40 files < 150.**

| Subsystem | What it does | Central files (raw lines) |
|---|---|---|
| Auth / users / sessions | Login, sessions, bcrypt, role model, user CRUD, per-user UI prefs, first-run setup, login rate limiting | `main.go` (1347, login/middleware), `users.go` (344), `first_run_setup.go` (210), `login_rate_limit.go` (186), `ui_prefs.go` (65) |
| Enrollment + SSH + typed ops | Password bootstrap; key enrollment with sealed secrets; every device command is a named server-owned `operation`; per-device job gate | `bootstrap.go` (380), `enrollment.go` (293, incl. `sealSecret`/`openSecret`), `operations.go` (279, `deviceSession` engine), `ssh_pinned.go` (80, `dialPinnedSSH`), `device_gate.go` (85), `maintenance_ops.go` (238) |
| Device-data store (`devicestate_*`) | The one reader/ingester of stored UCI config; user-fact layer (who set what); outside-change detection; snapshot freshness | `devicestate.go` (212, "the one reader"), `devicestate_ingest.go` (590), `devicestate_facts.go` (396), `userfacts.go` (77), `uci.go` (159, UCI export parser + redacting diff), `config_snapshots.go` (334) |
| Settings / config-change engine | Typed single-setting changes, the batch engine, staged rpcd apply with rollback, settings catalog, best-practice checks, templates, one-button setup | `config_changes.go` (401, `writableSettings` + `ubusWriteOperation` set), `config_change_batch.go` (933), `staged_apply.go` (210), `settingscatalog/` subpackage (9 files, ~670), `settings_guards.go` (286), `device_template.go` (922), `best_practice.go` + `_mesh/_fix/_undo` (~900 combined), `setup_profiles.go` (384), `first_contact.go` (319) |
| Fleet / shared-config runs | Multi-device run engines (roaming profile, shared settings, shared Wi-Fi) sharing one framework | `fleet_run.go` (166, shared parts), `shared_settings.go` (987) + `shared_settings_runs.go` (619), `shared_wifi.go` (799), `roaming_profile.go` (452) + `roaming_profile_runs.go` (770) |
| Firmware + packages | Single-device upgrade/flash/verify; staged rollouts (canary + batches); desired package sets; typed install/remove jobs; package sources | `firmware_upgrade.go` (985), `firmware_flash.go` (1026), `firmware_plan.go` (859), `firmware_rollout{,_plan,_controller,_resume}.go` (323/357/771/176), `firmware_inventory.go` (626), `firmware_qualification.go` (377), `package_sources.go` (497), `package_sets.go` (458), `package_install.go` (469), `package_remove.go` (386), `wifi_package_upgrade{,_api,_run}.go` (585/413/382) |
| IPAM / DHCP | Address list from live observations, typed reservations with preview/apply/undo, pool suggestions, DHCP sanity checks, three opt-in automatic rules (I3b conflict, I5 plan-auto, stale removal) | `ipam.go` (763), `dhcp_reservations.go` (601), `dhcp_reservation_changes.go` (647), `ipam_auto_run.go` (437), `ipam_stale_auto.go` (433), `ipam_plan.go` (269) + `_api/_vendor/_auto` shards, `dhcp_check.go` (409) |
| Wi-Fi | Client polling/encryption, advisor, optimize runs, placement, calibration, room presence, roaming learning, auto-channel | `wifi_clients.go` (1007), `wifi_advisor.go` (934) + `_api/_apply/_types`, `wifi_optimize.go` (632) + `_apply` (630), `room_presence.go` (546), `wifi_placement.go` (510), `wifi_consistency.go` (520), `auto_channel_run.go` (764), `autochannel/plan.go` (subpackage, 332) |
| Guest Wi-Fi / bot | Guest pass keys (sealed), QR generation/sending, Telegram bot supervisor | `guest_bot.go` (1046), `guest_pass_keys.go` (690), `guest_wifi_qr.go` (405), `guest_wifi_send.go` (361), `psk_file.go` (342) |
| RADIUS | Built-in PAP-only RADIUS listener, CA/server cert lifecycle, Apple profile, per-device secrets, EAP helpers | `radius.go` (420), `radius_cert.go` (244), `eap.go` (584), `radius_profile.go` (120), `network_users.go` (414) |
| VLANs / topology / switches | Plan builder, discovery, tagged-path tests, router/AP/SSID applies, switch inventory, wiring store | `vlan_plan.go` (1304), `vlan_path.go` (1028), `vlan_discovery.go` (955), `vlan_apply.go` (672), `vlan_ssid.go` (497), `vlan_ap_apply.go` (385), `network_switches.go` (271), `topology_store.go` (222), `device_wiring.go` (199) |
| Floor plan | Floor-plan JSON + image upload (encrypted-at-rest image) | `floor_plan.go` (196), `floor_plan_image.go` (259) |
| Monitoring / schedulers | Poll loop (health, snapshots, backups, client/usage lanes, advisory-lock guarded), run recovery, weekly digest, coverage view, alert webhook | `monitoring.go` (531, `monitorLoop` at :243), `run_recovery.go` (153), `digest.go` (167), `scheduled_snapshots.go` (87), `scheduled_backups.go` (45), `alert_webhook.go` (133), `coverage.go` (191) |
| Unified network state | Canonical page snapshot + short-lived cache + version counter | `network_state.go` (119) |
| Attention / activity / audit | Plain-language attention feed (stored data only), tidy-up cards, claim checks, in-memory command activity log, audit events | `attention_sources.go` (641), `attention.go` (362), `tidy_up.go` (313), `claim_checks.go` (339), `activity.go` (105), audit writer in `main.go:1170` |
| Home Assistant / MQTT | One-shot MQTT room-count publisher; opt-in read-only HA registry client (WebSocket) | `mqtt_paho.go` (147), `home_assistant.go` (653), `ha_api.go` (782, uses `gorilla/websocket`) |
| Triage | In-memory guided runbooks, 10-minute expiry | `triage.go` (561), `triage_checks.go` (359) |
| Usage / backups | Interface byte counters per client/device/port; encrypted backup capture/restore | `usage.go` (509), `usage_ports.go` (349), `device_backups.go` (411), `device_restore.go` (462), `backup_archive.go` (173) |

## 3. Cross-cutting infrastructure

- **`helpers.go` (76 lines)** — deliberately tiny text/path/plural helpers; header: *"Keep feature code out of this file."*
- **`locks.go` (39)** — `keyedMutex` with `lock`/`tryLock`, the in-process per-device serialization used by guest keys, VLAN applies, triage.
- **`permissions.go` (273)** — the single authorization table; see §1.
- **`device_gate.go` (85)** — `deviceBusyChecks`, the one list of job tables that must not overlap on a device (restores, upgrades, packages, batches, Wi-Fi changes, config changes, 4 VLAN kinds, templates), plus `claimDevice` (advisory row lock `lockDeviceSQL = SELECT 1 FROM devices WHERE id=$1 FOR NO KEY UPDATE`, defined in `firmware_upgrade.go:97`) with a `sweep` hook for stale rows. Header: *"Add a new job table here and nowhere else."*
- **`staged_apply.go` (210)** — the one implementation of stage-in-rpcd → apply-with-rollback-timer → fresh-connection read-back → confirm-or-rollback. Used by every live-config-change feature; handles the "lost apply reply" case by read-back instead of blind revert.
- **Audit** — `insertAuditEvent(ctx, tx, ...)` (`main.go:1170-1179`), 157 non-test call sites; write-path features audit inside the same transaction as the state change (per `operations.go`'s `auditPolicy`). One deviation: `enrollment.go:313` issues a direct `INSERT INTO audit_events` (system event outside the helper). `activity.go` is a separate, in-memory-only command log (per-device ring buffer, 100 entries, secret-redacting regex), explicitly not persisted.
- **`digest.go` (167)** — weekly plain-text digest to the alert destination; DB-claimed send slot so two instances can't both send.
- **`uci.go` (159)** — UCI export parser (`parseUCIExport`) and `diffUCI` with `secretOption` redaction; the substrate for snapshots, drift, planning.
- **SSH layer** — `ssh_pinned.go:30` `dialPinnedSSH`: pinned-host-key dialer that walks host-key algorithm families so the negotiated key is always the one whose fingerprint the operator verified, and detects "device accepted login without public-key auth" (`errKeyNotUsed`). Sessions are wrapped by `operations.go` (`openDeviceSession`, `deviceSession.run/runWrite/runReadInput/runBinary`), bounded output buffers and per-op timeouts.
- **Storage layer** — no data layer and no ORM. The pool is created in `main()`; **all SQL is inline strings in feature files** (906 `.Query/.QueryRow/.Exec` call sites in non-test code; 182 `Begin(` transaction sites). The only shared query helpers are `queryAll` (`handler_helpers.go`) and shared column constants (e.g. `deviceColumns` `main.go:156`, `monitoringSettingsColumns` `monitoring.go:61`).
- **`fleet_run.go` (166)** — shared fleet-run engine pieces; its own comment admits incomplete consolidation: *"Shared Wi-Fi, the device template and optimize still have their own copies (code review C4 steps 2 and 3)."*

## 4. Database layer

- **Migrations**: 93 embedded SQL files `001_initial.sql` … `089_config_changes_applied_at.sql`. Applied once each at startup under the `"OMMIG"` advisory lock, in a per-file transaction that also inserts the `schema_migrations` row. Pre-`schema_migrations` databases get one full re-run (files must stay re-runnable — enforced by `migrations_test.go:12`).
- **Duplicate-number guard**: `migrations_test.go:48` fails any number used more than once, **except** a grandfathered `legacy` map `{031, 063, 066, 068}` — the four numbers that were double-issued before the guard existed (hence 93 files but max number 089).
- **Newer-schema refusal**: an older binary against a newer schema stops with a clear message (`main.go:221`, tested in `migrations_test.go:23`).
- **Conventions** (per AGENTS.md, verifiable in the files): additive, restart-safe; explicitly no `DROP CONSTRAINT`/`ADD CONSTRAINT` pairs for status/kind lists (new constraints get new names instead).
- **Transaction pattern**: uniform `tx, err := a.db.Begin(...)`, `defer tx.Rollback(...)`, sequential `if err == nil { err = next }` chains, commit last, with `insertAuditEvent` inside the same tx for write paths (see `createDevice` `main.go:956-985` as the canonical shape). Concurrency control mixes row locks (`FOR NO KEY UPDATE`), transaction-scoped advisory locks (`claimDeviceAddress` `main.go:906`), and cross-instance advisory locks (`monitorAdvisoryLock` `monitoring.go:21`).

## 5. Testing

- **Scale**: 211 of 388 root `.go` files are `_test.go` (54%); 1,140 `func Test*`, 162 `t.Run` subtests, 453 `httptest` references. Total root lines 103,544 (64,966 non-test); largest test file `ipam_auto_db_test.go` (910 raw lines).
- **Style**: predominantly scenario-style sequential tests against `httptest` recorders, not classic table loops (only 37 `for _, tt/tc := range` matches). DB-backed tests are marked by filename: 33 `*_db_test.go` files.
- **Gating**: all PostgreSQL tests skip unless `OPENMANAGE_TEST_DATABASE_URL` is set. `newEnrollmentTestDB` (`enrollment_failure_test.go:145`) creates a **throwaway schema per test** (`enroll_test_<pid>_<n>`, sets `search_path`, applies all embedded migrations, `DROP SCHEMA ... CASCADE` on cleanup) — so every DB test starts from the real migration path.
- **`deadcode`**: CI (`pr-validation.yml:123-141`) runs `deadcode ./...` and must print nothing, then subtracts exact names listed in repo-root **`.deadcode-allow`** — currently two entries, both "G10, wired later (Wi-Fi advisor)": `scanFromRecords` and `app.loadStoredScan`. `deadcode_test_helpers_test.go` exists solely to keep test-only wrapper functions out of production files so deadcode stays clean.
- **Route-level sweeps**: `route_roles_test.go` replays `registerRoutes` and asserts every non-GET route answers 403 to a readonly user **before touching the database** (panic trap; explicit allow-list with reasons); `web_routes_test.go` extracts every `/api/...` string from the web bundle and requires a matching registered route. `migrations_test.go` covers re-runnability, run-once, newer-schema refusal, duplicate numbers.
- **`coverage.go` is not test coverage** — it is the per-room Wi-Fi coverage estimator ("Pillar 11 S5a", `coverage.go:11`), a common misread of the filename.

## 6. Structural findings

**Largest non-test files (raw lines):**

| Lines | File | Character |
|---|---|---|
| 1347 | `main.go` | composition root + auth + device CRUD + audit + route table + HTTP helpers |
| 1304 | `vlan_plan.go` | plan builder + firewall parsing + DB device reads |
| 1046 | `guest_bot.go` | bot supervisor + Telegram client + command parsing + audit |
| 1028 | `vlan_path.go` | tagged-path test lifecycle |
| 1026 | `firmware_flash.go` | flash + verify state machine |
| 1007 | `wifi_clients.go` | parsing + 3 caches + polling + 5 handlers |
| 987 | `shared_settings.go` | validation + planning + 6 handlers |
| 985 | `firmware_upgrade.go` | single-device upgrade lifecycle |
| 955 | `vlan_discovery.go` | discovery engine |
| 934 | `wifi_advisor.go` | advisor rules |
| 933 | `config_change_batch.go` | batch engine |
| 922 | `device_template.go` | template engine |
| 859 | `firmware_plan.go` | plan snapshot/digest logic |
| 799 | `shared_wifi.go` | (next tier: `ha_api.go` 782, `firmware_rollout_controller.go` 771, `roaming_profile_runs.go` 770, `auto_channel_run.go` 764, `ipam.go` 763) |

**Single-package layout.** All 388 root files are `package main` (the extra `package dhcp/wireless/...` matches in a naive grep are UCI-export fixtures inside test strings). Two pure-logic subpackages exist: `settingscatalog` (9 files, ~670 lines, field catalog builders) and `autochannel` (1 file, 332 lines), bridged by `settings_catalog_alias.go`'s type aliases. Pros at this size: zero import-graph friction, every test can reach every symbol (which the route/permission sweeps exploit), one build artifact, no package-boundary bikeshedding. Cons: **no compile-time subsystem boundaries** — anything can call anything, so the invariants AGENTS.md describes (e.g. "features ask devicestate, never query config_snapshots") are enforced only by comments and guard tests (`userfacts_guard_test.go`, `ingest_guard_test.go`); one flat namespace across ~65k lines (hence mechanically-derived names to avoid collisions, below); the single huge test package limits parallel DB-test execution; and any edit recompiles everything.

**`main.go` is a god file.** It mixes ≥13 concerns: the `app` struct (a 121-line service locator holding the pool, 15 in-memory caches, and ~10 test-seam function fields like `installStep`, `triageReach`, `vlanPathDeps`, `digestSend`, `mqtt`, `haAPI`), the migration runner, the full route table, the auth middleware, login/logout/me, device CRUD (`createDevice`/`deleteDevice`/`getDevice`/`listDevices`, `loadDevices`), the audit list endpoint and the audit writer, SPA fallback, security headers, `decodeJSONBody`, `withDeadline`, `writeJSON/writeError`, and `env`. Auth/session and the audit writer are each coherent enough to be their own files at this size.

**Feature-sharding is real but inconsistent.** The pattern named in the review brief — `firmware_rollout{,_plan,_controller,_resume}.go` — is genuine and repeats elsewhere (`wifi_package_upgrade{,_api,_run}.go`, `ipam_auto{,_api,_run,_notify}.go`, `ipam_plan{,_api,_vendor}.go`, `vlan_{plan,apply,path,discovery,ssid,ap_apply}.go`, `devicestate_*`, `best_practice_*`). But two conventions coexist: some features split HTTP handlers into `*_api.go` shards (`wifi_advisor_api.go`, `ipam_plan_api.go`, `setup_plan_api.go`, `roaming_learned_api.go`) while equally large features keep handlers fused with logic (`shared_settings.go` 987 holds `listSharedSettings`/`putSharedSetting`/`adoptSharedSetting` next to planning code; `wifi_clients.go` 1007 holds five handlers next to parsers and caches; `ipam.go` 763 likewise). Test mirroring is also uneven: `roaming_profile.go` ↔ `roaming_profile_test.go` maps cleanly, but `shared_settings.go` + `shared_settings_runs.go` are covered by a single `shared_settings_test.go` (422) plus `shared_settings_db_test.go`.

**Naming consistency.** File naming is disciplined (prefix = feature, suffix = role). The visible wart is the **permissions key derivation**, which mechanically snake-cases Go identifiers and shreds every acronym letter-by-letter: `get_r_a_d_i_u_s_status`, `list_v_l_a_n_a_p_applies`, `put_h_a_a_p_i_anchor`, `get_u_i_prefs`, `get_i_p_a_m_plan` (`permissions.go:60-142`). These keys are grep-hostile and unlike every other name in the codebase. A secondary inconsistency: `dhcp_reservations.go` vs `dhcp_reservation_changes.go` (preview/apply/undo) vs `reservation_undo.go` — three files, three stem conventions for one workflow.

**Self-documented deviations (the code admits its own debt):** `handler_helpers.go:10` ("old ones move over when a feature is touched"), `fleet_run.go:14-15` (three features still have their own run-engine copies, "code review C4 steps 2 and 3"), `.deadcode-allow` (built-but-unwired G10 functions), and `config_changes.go:41-44` (old/new values stored in plain text in `config_changes` and audit, so secret options are barred from `writableSettings` until sealed like `wifi_secret.go` does). Also noteworthy: `ingest_guard_test.go:281` hard-codes the write-operation names as a guard table — adding a write operation requires touching that test, which is by design.

**Comment vocabulary couples code to topic docs, not plan.md.** Files cite slices by code: "Section 3.6" → `docs/device-data.md`, "Pillar 11 S4a" → `docs/guided-care.md`, "OB0b" → `docs/one-button-setup.md`, "R7", "V3/V4/V5", "I3b", "C1", "G10", "L0a". `plan.md` itself now has only 5 headings (`## 1. Summary` … `## 5. Delivery rules`, `## Docs map`), so the section numbers in comments resolve only through the topic docs — durable traceability, but only as durable as `docs/*`.

## 7. Anomalies and dependency notes

- **Nested `D:\Git Folders\OpenManage\OpenManage\` directory**: a full second copy of the repo (391 files: `.github`, `cmd`, `docs`, `scripts`, `web`, its own `.git`, `CODEQUALITY.md` which the outer repo lacks). It is **not git-tracked and not in `git status`**: `.gitignore:13` (`/openmanage`) matches it case-insensitively on Windows. Harmless to git, but a live hazard for any text search or file walk that doesn't exclude it (this review excluded it) and ~unbounded disk duplication.
- **`D:\Git Folders\OpenManage\run413.log`**: 80 KB GitHub Actions "validate" job log dated 2026-11-11 (`d886ec2...`), untracked, covered by `.gitignore:10` (`*.log`). Local debris.
- **`go.mod`**: `module github.com/NishantJh/OpenManage`, `go 1.26.0` with `toolchain go1.27.4` (a very new Go baseline; the Dockerfile builds on `golang:1.27.4-alpine`). Direct deps: `jackc/pgx/v5 v5.13.0`, `golang.org/x/crypto v0.59.0` (SSH + bcrypt), `eclipse/paho.mqtt.golang v1.5.1`, `layeh.com/radius` (pinned 2023-12-13 pseudo-version — the only pseudo-version; used by the built-in RADIUS server), `rsc.io/qr v0.2.0` (guest QR SVGs), `gorilla/websocket v1.5.3` (Home Assistant registry client, `ha_api.go`). No dep stands out as violating the "stay lightweight" constraint; `mqtt_paho.go` is deliberately one-shot (connect/publish/disconnect, no subscription, no inbound handler, fixed error strings that never echo broker data — `mqtt_paho.go:16-20`).
- **Embedded frontend is untracked build output**: `//go:embed all:web/dist` (`main.go:35`) with **zero git-tracked files under `cmd/openmanage/web`** (the dist files exist locally as ignored build artifacts). A fresh clone cannot `go build ./cmd/openmanage` until `cd web && npm run build` has produced the assets; the Dockerfile handles this in its first stage (`Dockerfile:1-15`), and CI prepares assets before Go tests, matching the AGENTS.md note.
- **Migration numbering**: 93 files but numbers end at 089 because four numbers (031, 063, 066, 068) were each issued twice before the duplicate guard existed; the guard (`migrations_test.go:49`) grandfathered exactly those four, so the AGENTS.md rule "use the next free number" is now test-enforced.
- **`.deadcode-allow`** (repo root, 5 lines): two unwired Wi-Fi-advisor functions (`scanFromRecords`, `app.loadStoredScan`, both "G10, wired later"), consumed by name-exact filtering in `pr-validation.yml:123-141`.

### Summary judgment

The backend is a deliberately flat, single-package, inline-SQL Go service whose discipline lives in conventions (one ops engine, one gate list, one permissions map, one staged-apply implementation, per-feature file sharding, guard tests that fail drift) rather than in architectural boundaries. The measurable structural risks are: (1) `main.go` and ~12 other 800+ line files that fuse handlers, engines and caches; (2) the fused-vs-sharded handler split across features; (3) acronym-shredded permission keys; (4) enforcement of subsystem boundaries resting on comments and guard tests rather than package boundaries; and (5) local debris (nested clone, CI log) that can confuse tooling even though git ignores it.
