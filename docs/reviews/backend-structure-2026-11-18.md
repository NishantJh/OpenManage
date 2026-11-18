# Backend structure review, 2026-11-18

Part of the [plan](../plan.md) · [all reviews](../reviews.md) · companion: [project](project-structure-review-2026-11-18.md), [frontend](frontend-structure-review-2026-11-18.md)

Read-only structure review of `cmd/openmanage` at commit `703914cc`. No code was changed. Raw line counts include blank lines.

**Scope:** 388 `.go` files, all `package main`, in one directory (211 `_test.go`, 54%; ~103.5k total lines, ~65k non-test), plus 93 embedded SQL migrations and two pure-logic subpackages (`settingscatalog`, `autochannel`). Criteria: the QA-of-code "Structuring your project" guidance and Go conventions for large modules (Go wiki "Organizing a Go module"; the popular `project-layout` patterns, with their known caveats).

## 1. Shape

**Startup (`main.go:536-668`):** env config → pgxpool (30 attempts, `MaxConns=10`) → `applyMigrations` (embedded `NNN_*.sql`, each in its own transaction, serialized by the `"OMMIG"` advisory lock; **refuses to start when the DB knows a migration the binary does not**) → admin bootstrap / first-run announce → 271 route registrations → optional RADIUS UDP listener → synchronous recovery of interrupted runs → 10 background loops (monitor, firmware/package recovery, preview cleanup, address-move reconcile, guest pass expiry, bot) → server with timeouts and graceful shutdown.

**Per request:** security headers → SPA fallback → `authMiddleware` (session hash lookup; double-submit CSRF additionally bound to a per-session `csrf_hash`) → mux. Authorization is **not middleware**: every write handler calls `require(w, r, "action")` against one 210-action table (`permissions.go`), and `route_roles_test.go` replays the route table to prove every non-GET route answers 403 to a readonly user before touching the database. Every route gets a 25 s deadline; `handleLong` is the only escape (8 routes, each with its own budget). Bodies are `MaxBytesReader` + `DisallowUnknownFields`.

**Subsystems** (feature = a family of files; handlers, engine and tests colocated):

| Subsystem | Central files (raw lines) |
|---|---|
| Auth / users / sessions / first-run | `main.go` (1347), `users.go` (344), `first_run_setup.go` (210), `login_rate_limit.go` (186) |
| Enrollment + SSH + typed operations | `bootstrap.go` (380), `enrollment.go` (293), `operations.go` (279, the session engine), `ssh_pinned.go` (80), `device_gate.go` (85), `maintenance_ops.go` (238) |
| Device-data store | `devicestate*.go` (one reader, `devicestate.go` 212 + ingest 590, facts 396, outside, refresh, probes), `uci.go` (159), `config_snapshots.go` (334) |
| Settings / config-change engine | `config_changes.go` (401), `config_change_batch.go` (933), `staged_apply.go` (210), `settingscatalog/` (9 files), `device_template.go` (922), `best_practice*.go` (~900), `first_contact.go` (319) |
| Fleet runs | `fleet_run.go` (166), `shared_settings*.go` (987+619), `shared_wifi.go` (799), `roaming_profile*.go` (452+770) |
| Firmware + packages | `firmware_upgrade.go` (985), `firmware_flash.go` (1026), `firmware_plan.go` (859), `firmware_rollout{,_plan,_controller,_resume}.go`, `package_*.go` (5 files) |
| IPAM / DHCP | `ipam.go` (763), `dhcp_reservations.go` (601), `dhcp_reservation_changes.go` (647), `ipam_auto*.go`, `ipam_plan*.go`, `dhcp_check.go` (409) |
| Wi-Fi | `wifi_clients.go` (1007), `wifi_advisor*.go` (934+), `wifi_optimize*.go` (632+630), `auto_channel_run.go` (764), `autochannel/plan.go` (332), `room_presence.go` (546) |
| Guest / bot | `guest_bot.go` (1046), `guest_pass_keys.go` (690), `guest_wifi_qr.go` (405), `psk_file.go` (342) |
| RADIUS | `radius.go` (420), `eap.go` (584), `radius_cert.go` (244), `network_users.go` (414) |
| VLANs / topology | `vlan_plan.go` (1304), `vlan_path.go` (1028), `vlan_discovery.go` (955), `vlan_apply.go` (672), `network_switches.go` (271), `device_wiring.go` (199) |
| Monitoring / schedulers | `monitoring.go` (531), `run_recovery.go` (153), `digest.go` (167), `alert_webhook.go` (133), `coverage.go` (191, the Wi-Fi coverage estimator — not test coverage) |
| Attention / activity / audit | `attention_sources.go` (641), `attention.go` (362), `tidy_up.go` (313), `claim_checks.go` (339), audit writer in `main.go:1170` (157 call sites) |

**Cross-cutting invariants are implemented as single points of truth:** one permission table, one device-busy gate list ("add a new job table here and nowhere else", `device_gate.go`), one staged-apply-with-rollback implementation (`staged_apply.go`, used by every live config change), one audit writer (kept in the same transaction as the write), one UCI parser with secret redaction, one pinned-host-key SSH dialer. SQL is inline in feature files (906 query/exec sites); there is no ORM or data layer — queries live with the feature that owns them.

## 2. Assessment against the guidance

- **Reproducible end-to-end:** migrations are embedded, ordered, guarded and restart-safe; a throwaway-schema test harness applies the real migration path per test; `go mod verify` and digest-pinned builds close the loop. Strong.
- **Filename conventions:** disciplined `feature_role.go`, `NNN_name.sql`, role suffixes (`_api`, `_run`, `_controller`, `_resume`). One wart: the mechanically derived permission keys (BS5).
- **DAG organisation:** device reads flow one way — typed operations → ingest (`devicestate_ingest.go`) → PostgreSQL store → single reader (`devicestate.go`) → JSON. Guard tests (`ingest_guard_test.go`, `userfacts_guard_test.go`) fail when a feature queries private snapshots instead of asking the store. This is the guidance's ingest→process→report shape, enforced better than most.
- **Raw data preserved / outputs disposable:** raw UCI exports are stored (redacted only in diffs); backups are encrypted in the database; migrations are additive by rule.
- **Modules and packages:** the one structural bet of this codebase — everything in `package main` — is now at scale (BS2).
- **Version control:** see the project review; the backend itself has no generated or debris files.

## 3. Findings

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| BS1 | Medium | `main.go` (1347 lines) is a god file: the `app` service locator (pool, 15 caches, ~10 test seams), migration runner, full 271-route table, auth middleware, login/logout/me, device CRUD, audit writer and audit list endpoint, SPA fallback, security headers, JSON helpers. | Any edit re-reads unrelated concerns; auth/session and the audit writer are each file-sized on their own. |
| BS2 | Medium | No compile-time subsystem boundaries: one flat package over ~65k lines lets anything call anything. The store invariants AGENTS.md describes are enforced only by comments and guard tests. | E.g. "features ask devicestate, never query config_snapshots" is a comment plus `ingest_guard_test.go`; nothing structural prevents the next contributor from bypassing it. Navigation and "which file owns X" cost grows with the file count. |
| BS3 | Medium | Thirteen files exceed 800 raw lines and fuse handlers, engines, caches and parsers: `vlan_plan.go` 1304, `guest_bot.go` 1046, `vlan_path.go` 1028, `firmware_flash.go` 1026, `wifi_clients.go` 1007, `shared_settings.go` 987, `firmware_upgrade.go` 985, `vlan_discovery.go` 955, `wifi_advisor.go` 934, `config_change_batch.go` 933, `device_template.go` 922, `firmware_plan.go` 859, `shared_wifi.go` 799. | Compare the shards that work well: `firmware_rollout{,_plan,_controller,_resume}.go`, `ipam_auto{,_api,_run,_notify}.go`. |
| BS4 | Low | Handler sharding is inconsistent: some features split HTTP into `*_api.go` (`wifi_advisor_api.go`, `ipam_plan_api.go`), equally large ones keep handlers fused with planning code (`shared_settings.go`, `wifi_clients.go`, `ipam.go`). Test mirroring drifts the same way (`shared_settings.go` + `_runs.go` share one 422-line test file). | Visible in any grep for `func handle` outside `_api.go`. |
| BS5 | Low | Permission keys mechanically snake-case Go identifiers and shred acronyms: `get_r_a_d_i_u_s_status`, `list_v_l_a_n_a_p_applies`, `put_h_a_a_p_i_anchor`, `get_u_i_prefs`, `get_i_p_a_m_plan` (`permissions.go:60-142`). | Grep-hostile, unlike every other name in the codebase; they surface in the API and in web `can()` calls, so they are load-bearing. |
| BS6 | Low | One workflow, three file stems: `dhcp_reservations.go` / `dhcp_reservation_changes.go` / `reservation_undo.go`. | Rename cost is small; do it when the reservation work is next touched. |
| BS7 | Low | Self-documented debt (all admitted in comments — good, but each is a real gap): `handler_helpers.go:10` (helpers adopted only by new handlers), `fleet_run.go:14` (three features still carry private run-engine copies, review C4 steps 2-3), `.deadcode-allow` (two built-but-unwired advisor functions). | The files say so themselves; this row exists so the review tracks them in one place. |
| BS8 | Info | `config_changes.go:41-44`: old/new values are stored in plain text, so secret options are barred from `writableSettings` until sealed like `wifi_secret.go`. A deliberate, documented constraint, not a bug. | Any new settings writer must re-learn this from the comment. |
| BS9 | Info | Four migration numbers (031, 063, 066, 068) were each issued twice before the duplicate guard existed; the guard grandfathered exactly these four, so 93 files end at `089`. | Known and test-enforced; recorded here because AGENTS.md's "use the next free number" now has a ratchet. |
| BS10 | Info | One audit deviation: `enrollment.go:313` writes a system audit event with a direct `INSERT` instead of `insertAuditEvent`. | Harmless (no transaction to couple to), but it is the one place the audit writer is bypassed. |

## 4. What is already strong (facts)

- Single-point-of-truth infrastructure: permissions, device gate, staged apply, audit-in-transaction, UCI redaction, one SSH dialer with a host-key-algorithm walk and "key not used" detection.
- Migration discipline: run-once, re-runnable, advisory-locked, newer-schema refusal, duplicate-number guard — each with a test.
- The store (S0–S13) is the best-documented DAG in the repo, and its boundaries are guarded by tests rather than hopes.
- Test posture: 54% of files are tests; DB tests run the real migration path in throwaway schemas; route-role and web-routes sweeps catch entire classes of drift; `deadcode` must print nothing outside a two-entry allowlist.
- Dependency set is deliberately small (pgx, x/crypto, paho MQTT one-shot, gorilla/websocket, rsc.io/qr, layeh/radius pinned) and matches the "stay lightweight" constraint.

## 5. Recommendations (incremental; each its own PR; no big-bang rewrite)

1. **Split `main.go` by moving code, not changing it** — `routes.go`, `auth.go` (middleware + login), `audit.go` (writer + list endpoint), `http_helpers.go` already half-exists as `handler_helpers.go`. Mechanical, reviewable in an afternoon, removes the worst navigation cost immediately.
2. **Make the device-data store a real package** when it is next touched (`internal/devicestate` or `cmd/openmanage/devicestate`): it already has the guard tests that define its boundary, so the move converts tested conventions into compile-time ones. Do this one subsystem at a time, starting with the one that already behaves like a package.
3. **Adopt the `_api.go` shard convention** for `shared_settings.go`, `wifi_clients.go` and `ipam.go` when each is next touched (the repo's own "move over when a feature is touched" doctrine).
4. **Stop shredding new acronyms in permission keys** now (hand-write the new ones), and schedule one mechanical rename of the existing keys with a coordinated backend+web change list.
5. Track BS7 items to zero as part of the code-cleanup slices they already belong to (`C3`, `C4`, G10 wiring).

The flat single-package layout was a reasonable bet at 20k lines and is a defensible trade-off even now (one artifact, zero import friction, every test reaches everything — which the route sweeps exploit). The recommendations keep that simplicity while adding boundaries only where tests already draw them.
