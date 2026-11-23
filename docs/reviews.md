# Audits and reviews

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Security audit, reviews and live-run results. History; findings carry status.

Contents:

- [OpenManage safety audit](#openmanage-safety-audit)
- [Security and risk review, 2026-11-12](#security-and-risk-review-2026-11-12)
- [Settings editor review (pillar 7), 2026-11-11](#settings-editor-review-pillar-7-2026-11-11)
- [Settings editor safety fix plan (P1-1, P1-2, P1-3), 2026-11-12](#settings-editor-safety-fix-plan-p1-1-p1-2-p1-3-2026-11-12)
- [UI review against docs/ui.md (2026-11-13)](#ui-review-against-docsuimd-2026-11-13) (closed: all slices S1-S16a merged)
- [AX23 live run, 2026-11-10](#ax23-live-run-2026-11-10)
- [Full code review, 2026-11-15](reviews/code-review-2026-11-15.md) (separate file: fix slices for cleanup work; mostly done, status block at its top)
- [Device-data store review, 2026-11-16](reviews/store-review-2026-11-16.md) (separate file: findings R1-R30 on slices S0-S13, fix order)
- [Security re-review, 2026-11-16](reviews/security-review-2026-11-16.md) (separate file: earlier fixes checked, new findings N1-N7, design rules P1-P12 for planned work)
- [Goal review, 2026-11-16](reviews/goal-review-2026-11-16.md) (separate file: gaps against "replace LuCI" and "newbies and experts", one roadmap order, decisions)
- [UI v3 audit, 2026-11-17](reviews/ui-v3-audit-2026-11-17.md) (build vs mockups, gap list G1-G13, why the UI rules failed, stronger rules and the UXG layout guard)
- [openUF ideas review, 2026-11-17](ideas/openuf-ideas.md) (separate file: 13 ideas from a GPL AP project, verdicts, where each landed, decisions)
- [Structure reviews, 2026-11-18](reviews/structure-open-items-2026-11-18.md) (open-items list; sources: [project](reviews/project-structure-2026-11-18.md), [frontend](reviews/frontend-structure-2026-11-18.md), [backend](reviews/backend-structure-2026-11-18.md), [raw frontend](reviews/raw-frontend-deep-dive-2026-11-18.md), [raw backend](reviews/raw-backend-deep-dive-2026-11-18.md))
- [Docs structure audit, 2026-11-21](reviews/docs-structure-audit-2026-11-21.md) (proposal for review: link fixes, docs-map ownership rules, handoff lifecycle; no files changed by it)
- [Error strings the server sends](reviews/error-strings.md) (separate file: every `writeError` message, its audience, jargon and plainError coverage; the W7 rewrite list)


## OpenManage safety audit

**Audit date:** 2026-10-20  
**Scope:** repository code and deployment configuration at the `main` revision before the LAN-access and API-role hardening PRs. This is a source review, not a penetration test or a validated production certification. Findings marked pending must be rechecked against the merged code.

### Executive assessment

OpenManage has useful foundations: session tokens are random and stored as hashes, passwords use bcrypt, state-changing API requests require a CSRF cookie/header match, SSH host keys are pinned to an independently supplied fingerprint, SSH private keys are encrypted at rest, enrollment is constrained to private IP literals/TCP 22, and the Compose app runs read-only with dropped Linux capabilities and no-new-privileges.

It is still early-development software and should not be treated as a production management plane. LAN availability is a deployment requirement, but direct HTTP must be understood as an explicitly less-secure mode.

Only open findings are listed below. Findings that were fixed and verified (OM-SAF-01 to OM-SAF-08: API role enforcement, atomic audit writes, login rate limiting, reproducible dependencies, the restore drill, HTTP request limits, and enrollment failure-path tests) were removed on 2026-11-03; their full text and remediation notes are in the git history of this file.

### Open findings

None. OM-SAF-02 (direct HTTP) closed 2026-11-05: HTTPS behind a reverse proxy with `OPENMANAGE_COOKIE_SECURE=true` is the documented default ([docs/operations.md](operations.md#https-deployment-recommended-default)). Direct HTTP remains a supported but less-secure fallback for a trusted, isolated LAN. The cookie-secure default stays `false` on purpose, because a Secure cookie breaks plain-HTTP installs.

### Positive controls observed

- PostgreSQL is not published on a host port by Compose.
- The app container is non-root, read-only, has all capabilities dropped, uses no-new-privileges, and has a small tmpfs.
- The app and database have explicit memory/CPU limits.
- The SSH enrollment transaction couples credential persistence, device status update, and its audit event.
- Private key ciphertext uses AES-GCM with domain-separation associated data and a fresh nonce.
- Arbitrary remote command execution stays disabled: devices are reached only through typed, server-defined operations with policy checks (carried over from OM-SAF-08).
- CI intentionally avoids running untrusted fork pull-request code on any self-hosted runner (WSL2 or the Ubuntu VM).

### Remaining work

Writes and firmware upgrades stay behind typed operations, explicit authorization, and tested recovery.

## Security and risk review, 2026-11-12

Read-only source review of the risky paths: auth and sessions, secrets, device apply, firmware, backups and restore, package installs, outbound integrations, migrations, image build. No code was changed and nothing was run against a device.

- Paths are under `cmd/openmanage/` unless they start with another folder. Line numbers are from commit `76b4cdd` and may drift (`main.go` has since gained 6 route lines).
- Not re-reviewed, already covered: settings editor ([settings-editor-review-2026-11-11.md](#settings-editor-review-pillar-7-2026-11-11)), firmware plan and post-flash checks (firmware review 2026-11-05 and its remaining list). Skipped on purpose: Wi-Fi tuning (auto channel, advisor, roaming), which Pillar 11 rewrites.
- Not reviewed: IPAM, usage, map, Home Assistant sync logic, RADIUS/EAP protocol code beyond secret handling, the frontend beyond a search for risky sinks.

### Verdict

No critical finding. No remote code execution, injection or authentication bypass was found. The foundations are sound (see "What is sound"). The real risks are what a signed-in but lower-trust or hijacked account can do, a few gaps between jobs that must not overlap, and how migrations run.

Severity: **High** = fix before wider use. **Medium** = fix soon. **Low** = fix when nearby. **Smell** = no bug today, will cause one.

| ID | Severity | Area | One line |
|---|---|---|---|
| S1 | High | Auth / backups | An operator can delete a device, which silently deletes every backup of it, pinned ones included |
| S2 | Medium | Auth | Flash, package install and user admin need no password re-check; restore and backup download do |
| S3 | Medium | Device apply | "Device busy" checks differ per path: flash and restore can start during a VLAN or Wi-Fi key change |
| S4 | Medium | Migrations | Every migration re-runs on every start, with no version table and no lock |
| S5 | Medium | Auth | Behind the recommended reverse proxy the login limiter sees one IP: ten bad logins lock everyone out |
| S6 | Medium | Image | The public image would be built on the home runner, unsigned |
| S7 | Low | Firmware | Build server may be plain HTTP on the LAN; image hash comes over the same channel |
| S8 | Low | Secrets | Wi-Fi keys and tokens may leave over plain HTTP (ntfy, Gotify, Home Assistant); any host accepted |
| S9 | Low | Auth | CSRF token is not tied to the session; login reveals valid usernames by timing |
| S10 | Low | Firmware | Flash is sent even if the `flash_sent_at` write matched no row |
| S11 | Low | Restore | Hardware check passes when either side is empty; restore needs an Ed25519 host key |
| S12 | Low | Enrollment | Two requests can add the same address twice; a failed bootstrap leaves a key on the device |
| S13 | Low | Secrets | SSH key ciphertext is not bound to its device row; one key for everything, no rotation tool |
| S14 | Low | Headers | CSP still allows Google Fonts; no HSTS when cookies are Secure |
| C1 | Smell | Auth | Role checks are opt-in per handler; nothing fails if one is forgotten |
| C2 | Smell | Migrations | Four duplicate migration numbers; status lists live in both SQL CHECKs and Go |
| C3 | Smell | Structure | 133 files in one package; same claim/busy/audit block copied into about 14 files |
| C4 | Smell | Audit | Audit list returns the newest 100 only; no paging, no retention (paging and 90-day retention since built) |

### High

#### S1. Deleting a device deletes all its backups, and an operator may do it
- Where: `main.go:831-864` (`deleteDevice`, roles admin and operator); `migrations/015_device_backups.sql:11`, `016_device_restores.sql:9`, `022_firmware_upgrades.sql:8` (all `ON DELETE CASCADE`).
- Now: one `DELETE` request, no typed name, no password, no check for open jobs. The cascade removes every backup (also the pinned pre-flash one), the SSH credential, restores and firmware jobs. Deleting a single backup is admin-only and refuses pinned backups (`device_backups.go:398`, `:417`); deleting the whole device skips both rules.
- Why it matters: a mistaken click or a hijacked operator session destroys the only recovery copy. A device deleted in the middle of a flash leaves the device flashed with no job row, no pinned backup and nobody verifying it.
- Fix: make `deleteDevice` admin-only. Refuse while a firmware job, restore, config change or package job is open (reuse the shared check from S3). Require the typed device name. Either refuse while backups exist, or require an explicit `delete_backups: true` and say how many will be lost.
- Done when: tests show an operator gets 403; delete with an open firmware job gets 409; delete with backups and no opt-in gets 409; the audit event records how many backups were removed.

### Medium

#### S2. No password re-check on the most destructive actions
- Where: `firmware_flash.go:378` (flash), `package_install.go:132`, `package_remove.go:130`, `package_sources.go:344` (confirm a package that runs as root), `users.go:78` (create user), `users.go:233` (reset another user's password), `enrollment.go:135`, `maintenance_ops.go` (reboot).
- Now: restore and backup download call `verifyUserPassword` (`users.go:330`). Flash asks only for the device name. With a hijacked admin session an attacker can flash, install a root package, or create a second admin and keep access after the password is changed.
- Fix: call `verifyUserPassword` in flash, package install/remove/confirm, create user, reset password and role change. Keep it out of low-risk writes so the UI stays simple. UI: one password field on the existing confirm card.
- Done when: each listed endpoint returns 403 without the right password, and wrong tries count toward the login limit (test per endpoint).

#### S3. "Device busy" checks are copied and do not agree
- Where: flash `firmware_flash.go:553-557` (checks restore, config change, package jobs only); firmware prepare `firmware_upgrade.go:789-794` (adds Wi-Fi key change, still no VLAN); restore `device_restore.go:313-344` (no VLAN runs, no path test); config change `config_changes.go:347-381`. The complete list exists once, in `vlanDeviceBusy` (`vlan_ssid.go:327-350`).
- Now: a flash can start while a Wi-Fi passphrase change or a VLAN apply sits in its 60-second rollback window. A restore can start during a VLAN apply. `sysupgrade` keeps the half-applied configuration, and the rollback timer dies with the reboot.
- Fix: one function, for example `deviceBusy(ctx, tx, deviceID, except)`, built from `vlanDeviceBusy`, called after `lockDeviceSQL` by every claim: flash, prepare, restore, config change and batch, Wi-Fi key, template, DHCP reservation, package install/remove/reinstall, Wi-Fi package upgrade, VLAN paths, and device delete (S1). Delete the inline copies.
- Done when: a table-driven DB test starts each job type while each other type is open and expects 409 for every pair; `grep` finds the busy SQL in one file only.

#### S4. Migrations re-run on every start
- Where: `main.go:151-167` (`applyMigrations`: every file, every boot, no `schema_migrations` table, no advisory lock).
- Now: correctness depends on every statement being re-runnable forever. Three files already are not plain "create if missing":
  - `migrations/048_alert_webhook.sql:5-7` drops and re-adds `chat_destinations_kind_check` each boot. The day a later migration allows a fifth kind and a row uses it, 048 fails on the next start and the app will not boot.
  - `migrations/062_ipam_stale_removal.sql:18-20`: same trap for `ipam_auto_changes_rule_check`.
  - `migrations/067_vlan_apply_one_live.sql:4-8` drops and rebuilds two unique indexes each boot.
  Each of these takes an exclusive table lock and re-validates the table at every start. Two app instances starting together can deadlock. An older image started against a newer schema runs without any warning, so a rollback is unguarded.
- Fix: add `schema_migrations(name, applied_at)`; take `pg_advisory_lock` around the run; apply each file once in a transaction; on first run with existing tables, record all current files as applied without running them. Refuse to start if the table lists a file the binary does not have. Until then: new migrations must never use `DROP CONSTRAINT`/`ADD CONSTRAINT` pairs; add this rule to `AGENTS.md`.
- Done when: a second start runs zero migration SQL (test); a DB test with a row of a new kind still boots; starting an older binary on a newer schema fails with a clear message.
- Needs the DB-migration review rule (extra review before merge).

#### S5. Login limiter keys on the socket address
- Where: `main.go:620`, `users.go:331`, `login_rate_limit.go:26-28` (10 failures per IP, 5-minute block).
- Now: `docs/operations.md` makes a reverse proxy the default. Then every user has the proxy's IP. Ten wrong passwords from anyone on the LAN lock out all logins, password changes, backup downloads and restores for five minutes, and can be repeated forever. There is no per-username limit either.
- Fix: add `OPENMANAGE_TRUSTED_PROXY` (an IP or CIDR). Only when the socket peer matches it, take the client address from the last `X-Forwarded-For` hop. Add a second limiter keyed by username. Never trust the header otherwise.
- Done when: tests cover peer trusted (header used), peer untrusted (header ignored), and a per-username block that does not lock other users.

#### S6. Public image: built on the home runner, unsigned
- Where: `.github/workflows/publish-image.yml:24` (`runs-on: ${{ vars.CI_RUNNER || 'ubuntu-latest' }}`), `Dockerfile` (base images by tag, not digest).
- Now: fine while private. Once the GHCR image is public, strangers run a binary that manages their routers as root, built on a WSL or VM runner that also runs PR jobs and lab tests. Nothing lets them verify where it came from.
- Fix, before making the image public: run the publish job on a GitHub-hosted runner only; pin the three base images by digest (Dependabot keeps them fresh); enable build provenance and sign with cosign (keyless); document the verify command in the README.
- Checked and fine: the final image has only the binary and CA certificates; `.dockerignore` excludes `.env` and `.git`; Vite source maps are off; `-trimpath -s -w` is set. Note that Go function names, SQL migrations and API routes are still readable from the binary. That is normal, but "binary only" does not hide the design.
- Done when: the publish job cannot select the self-hosted runner; `cosign verify` passes on a published tag.

### Low

#### S7. Firmware build server over plain HTTP
- Where: `firmware_plan.go:57-72` (`validBuildServerURL` allows `http://` to a private IP), `firmware_upgrade.go:581-586` (hash compared with the value the same server sent).
- Now: with an HTTP build server, anyone able to intercept LAN traffic can supply both a malicious image and its matching hash. The device then flashes it. With the default HTTPS server the trust is TLS plus the upstream build service, which is as good as ASU allows.
- Fix: keep HTTP allowed (self-hosted ASU), but show a plain warning in firmware settings and in the flash confirm card when the URL is `http://`. Record `"insecure_build_server": true` in the flash audit event.
- Done when: the warning shows for an HTTP URL and the audit detail carries the flag (test).

#### S8. Secrets over plain HTTP to integrations
- Where: `alert_webhook.go:30-40` (`validPushURL`: http or https, any host), `ha_api.go:76-92` (`http` becomes `ws://`, token sent in clear), `guest_wifi_send.go:60-70`.
- Now: a guest Wi-Fi key or QR sent to an `http://` ntfy or Gotify URL, and the Home Assistant long-lived token over `ws://`, cross the LAN unencrypted. The push URL also accepts loopback, link-local and Docker-internal hosts, so an admin (only) can make the server send requests there; the response is not returned.
- Fix: refuse loopback, link-local and unspecified addresses for push URLs at dial time (the `publicAddress` dial hook in `package_sources.go:69` shows the pattern; private LAN ranges must stay allowed here). Refuse to send a Wi-Fi key to an `http://` destination; alerts without secrets may still use it. Show "not encrypted" next to an `http://` Home Assistant address.
- Done when: tests cover a refused loopback push URL and a refused key send over HTTP.

#### S9. CSRF token not bound to the session; username timing
- Where: `main.go:576-584` (cookie compared with header only), `main.go:627-633` (bcrypt runs only when the user exists).
- Now: any matching cookie and header pair passes. `SameSite=Strict` makes this hard to reach, but on a plain-HTTP install someone who can write a cookie (another app on a sibling hostname, or an on-path attacker) defeats it. Login for an unknown name returns about one bcrypt faster than for a real one.
- Fix: store a hash of the CSRF token in the `sessions` row and compare against it (additive column). For unknown users compare against a fixed dummy bcrypt hash.
- Done when: a request with a matching but foreign cookie and header gets 403 (test); the unknown-user path calls bcrypt (test with a counter or timing bound).

#### S10. Flash proceeds when its state write matched nothing
- Where: `firmware_flash.go:675` (`UPDATE ... WHERE id=$1 AND status='flashing'`; only `err` is checked, not rows affected).
- Now: if the row is no longer `flashing` (a restart recovery or a second instance moved it), the flash command is still sent and `flash_sent_at` is never stored. The "never a second flash after flash_sent_at" rule then has nothing to rely on.
- Fix: check `RowsAffected() == 1`; otherwise stop as "not flashed".
- Done when: a test that changes the status before this step sees no flash command sent.

#### S11. Restore preflight edge cases
- Where: `device_restore.go:136` (hardware compared only when both values are non-empty), `backup_archive.go:30` and `device_restore.go:149` (only the dropbear Ed25519 host key is recognised).
- Now: if the hardware address cannot be read, only the board name protects against restoring onto a sibling device of the same model. A device pinned by an RSA or ECDSA host key can never be restored ("does not carry the SSH host key"), which only shows up when the restore is needed.
- Fix: treat an unreadable live hardware address as a refusal that needs the same second confirmation as a release mismatch. At backup time, mark a backup whose archive lacks the pinned host key as "cannot be restored" in the list, so it is known in advance; or parse the RSA and ECDSA dropbear key files too.
- Done when: tests cover an empty live hardware address and an RSA-pinned device.

#### S12. Enrollment races and leftovers
- Where: `bootstrap.go:224-234` (count, then insert; `devices.address` has no unique index, `migrations/001_initial.sql:4`), `bootstrap.go:266-281` (key installed, then verify or save can fail).
- Now: two bootstrap or create requests for one address make two device rows that both manage the same device, so per-device locks no longer serialise writes to it. A failed verify or save leaves an `openmanage` key in `authorized_keys` that no row owns; the message tells the admin to remove it by hand.
- Fix: partial unique index on `devices(address)` (check production for existing duplicates first). On failure after install, remove the exact key line over the same password session before closing it.
- Done when: a concurrent-insert DB test yields one row and one 409; a forced save failure leaves no key line (fake device test).

#### S13. Key handling
- Where: `enrollment.go:74` (`sshKeyAAD` is one constant, though the comment at `:84-86` says the AAD names whose secret it is), `enrollment.go:41` (one key for SSH keys, backups, snapshots, RADIUS, chat tokens), `device_backups.go:97` (`backupKeyVersion = 1`, no rotation code).
- Now: someone with database write access can copy device A's SSH key ciphertext onto device B's row and it decrypts. Other secrets bind the row id. There is no way to rotate `OPENMANAGE_ENCRYPTION_KEY` short of re-enrolling everything.
- Fix: new AAD `openmanage:ssh-private-key:v2:<device_id>` for new writes, with a fallback read of v1 that re-seals on success. Write a short rotation procedure (new key env, re-seal all tables in one transaction) before the first paid release.
- Done when: a ciphertext moved to another device row fails to open (test); v1 rows still load.

#### S14. Response headers
- Where: `main.go:981`.
- Now: the CSP allows `fonts.googleapis.com` and `fonts.gstatic.com`, although fonts are bundled and the project rule is "no CDN". No `Strict-Transport-Security` is sent even when `OPENMANAGE_COOKIE_SECURE=true`.
- Fix: drop both hosts from the CSP. Send HSTS when the secure-cookie setting is on.
- Done when: a header test covers both settings; the UI still loads its fonts in the demo build.

### Smells

#### C1. Authorization is opt-in per handler
- Where: `main.go:218-451` (about 230 routes), checks inside each handler (`requireAnyRole`, `requireOperationRoles`, or a hand-written `user.Role != "admin"` in `enrollment.go:141`, `bootstrap.go:127`, `:152`).
- Checked: every write route does reach a role check today (a script matched all routes to their handlers; the six that looked unguarded delegate to a helper that checks). Nothing enforces this for the next route.
- Fix: register routes through a small helper that takes the allowed roles, for example `route(mux, "POST /api/...", roles, handler)`, so a route without roles does not compile. Or, cheaper: a test that walks the route table and fails for any POST/PUT/PATCH/DELETE answered with anything but 403 for a `readonly` user.
- Also: `firmware_flash.go:401` re-checks admin for rollout devices, which `flashOperations` already guarantees. Remove it or note why it stays.

#### C2. Migration hygiene
- Duplicate numbers: `031_*`, `063_*`, `066_*`, `068_*` each exist twice. Order is by full file name, so it works, but two branches adding the same number will merge silently. Add a CI check for unique prefixes.
- Status and kind lists are written twice: SQL `CHECK (status IN (...))` and Go string literals in about 25 tables. A new status added in Go only fails at run time, on the device-write path. Add a DB test per job table that writes every status constant the Go code uses.

#### C3. Structure
- One `main` package with 133 non-test files and a 31-field `app` struct. The claim, busy-check, save-with-fresh-context and audit sequence is hand-copied in each job file (S3 is one result). Before Pillar 11 adds more apply paths, extract one job runner: claim, busy check, run, record, audit.
- `apiDeadline` (`main.go:1025-1056`) picks timeouts by matching URL strings and counting slashes. Set the timeout where the route is registered instead.
- The server-wide `ReadTimeout` of 15 s (`main.go:497`) also covers the 32 MiB package upload (`package_sources.go:201`), which fails on a slow link. Extend the read deadline for that route as the backup route does for writes.

#### C4. Audit log
- Where: `main.go:866-873`.
- Now: `LIMIT 100`, no paging, no filter, no retention or export. After a bad day the relevant events are already out of reach in the UI.
- Fix: add `before_id` paging and a filter by device and action. Decide a retention period.

### What is sound

- Device commands are fixed, server-owned strings. Values travel on stdin as JSON or are checked against strict patterns first (`operations.go`, `psk_file.go:44-48`, `package_remove.go:49`, `auto_channel_scan.go:31`). No request text reaches a shell.
- SSH: host key pinned by fingerprint for every connection; a login that did not use the key is refused (`ssh_pinned.go`); only private IP literals are dialled.
- Sessions: random 256-bit tokens stored hashed, `HttpOnly` and `SameSite=Strict`, revoked on password change, role change and disable. bcrypt for users and RADIUS users. The last admin cannot be removed.
- Secrets at rest: AES-256-GCM with per-purpose and mostly per-row AAD. Wi-Fi passphrases are sealed and wiped on every terminal state. Bot tokens never reach logs or error text.
- Backups: archive parsed in memory with size, entry, symlink and duplicate-path limits; never extracted on the server; restore re-checks the password, board, lockout key and host key; upload is hash-checked on the device.
- Packages: downloads only from GitHub release URLs with a dial-time address check; SHA-256 confirmed by the admin; `apk --allow-untrusted` only with `--no-network`.
- Request limits, JSON strictness (unknown fields and trailing data refused), per-request deadlines, sanitised errors.
- Container: non-root, read-only, all capabilities dropped, database not published.

### Suggested order

1. S1 (small, closes the only High).
2. S3 shared busy check, then S10. Both are device-write paths: lab check and extra review.
3. S2 password re-check (touches the confirm cards; keep the web change small).
4. S4 migration table (own PR, DB-migration review).
5. S5, S9, S14 as one auth-hardening PR.
6. S6 before the image goes public.
7. The rest when nearby. C3 before Pillar 11 adds apply paths.

### Fix status (2026-11-13)

Fixed in PRs #445 (S1), #446 (S3, S10), #447 (S2), #448 (S5, S9, S14), #449 (S4, C2 number check), #450 (S6), #451 (S8, S13), #452 (S11 part, S12 part), #455 (S7, C1, C4).
Follow-ups built 2026-11-23: C2 (`status_lists_db_test.go`: every status value a Go query names must be allowed by a SQL CHECK), C3 (the lock-then-busy block is `claimDevice` in `device_gate.go` for flash prepare, restore, template, the three VLAN applies, path tests and usteer; the Wi-Fi, config and DHCP claims keep their own stale sweeps and call `deviceBusy`), S11 (a backup without an Ed25519 host key carries `cannot_restore`; the list shows CANNOT RESTORE and disables Restore), S12 (a bootstrap that installed the key but could not verify or save takes it off the device again, over the same password login), audit retention 90 days (`pruneAuditEvents`, daily with the monitoring prune), password re-check on enroll, add-access-point and reboot (`admin_password`). Not done: S13 rotation tool (procedure in [key-rotation](key-rotation.md), tool not built).
Deviations: S4 re-runs every file once on an existing database before recording; S12 uses an advisory lock, not a unique index (production may hold duplicates).
New setting: `OPENMANAGE_TRUSTED_PROXY` ([docs/operations.md](operations.md#https-deployment-recommended-default)).

## Settings editor review (pillar 7), 2026-11-11

Scope: batch engine, curated schema, Wi-Fi passphrase path (S4), fleet settings (S1-S3, F1-F4), template copy (T), and the device Settings UI. Reviewed at main `e646400`.

Method: code reading only. Nothing was run on a device or in the lab, and no tests were run. Items marked **(confirm in lab)** rest on OpenWrt behaviour that should be checked on the lab VM before the fix is written.

This file lists findings for another agent to fix. No code was changed. Line numbers are for `e646400`.

### What is sound

- Secrets never enter `config_changes`: `batchEditableField` refuses them, and S4 seals new and old values with a change-bound AAD and wipes both on every terminal state (`wifi_secret.go:372-383`).
- Every write is admin-only, re-reads the device, checks stale versions before and after staging, and takes a baseline snapshot.
- Disruption acknowledgement, SSID/encryption unlock, the typed device name and the AP DHCP guard are enforced on the server, at preview and again at apply.
- Management address moves are careful: conflict probe twice, reconnect at the new address inside the rollback window, pending move row, startup reconciliation (`management_address.go`).
- One apply per device is enforced by the database, and applies are serialised with restore, firmware and package work.

### Priority 1: safety

#### P1-1 Confirm is sent before the device has reloaded (confirm in lab)

- Where: `config_change_batch.go:790-840`, `wifi_secret.go:505-547`, `config_changes.go:450-473`.
- Problem: after `uci apply` the engine at once opens a new SSH session, reads UCI back and sends `uci confirm`. rpcd commits first and reloads services about a second later (procd reload delay), and netifd or Wi-Fi then take more seconds. So the "fresh connection" check usually runs against the old running network. The UCI read-back always matches because the commit is already on disk. A change that cuts management after the reload is confirmed, and the 60 s rollback is cancelled. LuCI waits a hold-off (4 s by default) before it confirms for this reason.
- Reachable today: a netmask-only or gateway-only change on the management interface (no `ipaddr` change, so `batchManagementMove` returns nil and the verify uses the old address at once); `network.<x>.device` on a DHCP management interface not named `lan` (`interfaceIsManagement`, `settings_schema.go:713`).
- Fix: after apply, wait a hold-off (5 s, or until `ubus call network.interface dump` and `service list` settle) before opening the verify session, and keep the whole verify inside the rollback window. For any batch that touches `network`, `wireless`, `firewall` or `dropbear`, verify twice a few seconds apart. Apply the same wait in S4 and the legacy single-change path.
- Done when: a lab test applies a batch that breaks management only after reload (wrong netmask on the management interface) and the result is `rolled_back` with the device back on its old config; the existing essential suite still passes.

#### P1-2 Free-text fields can stop a service and still be confirmed

- Where: `settings_schema.go:257` (`dhcp.lan.interface`), `:261` and `:607` (`leasetime`), `:410` (Wi-Fi `network`), `:685` (interface `device`), `:128-139` and `:433` (`channel`), `:436` (`htmode`), `:439-448` (`country`).
- Problem: these accept almost any string. A bad lease time ("abc") or pool interface stops dnsmasq; a channel that the radio or country does not allow, or a width the band does not support, stops the radio. SSH still works, the UCI value reads back, so the batch is confirmed and DHCP or Wi-Fi stays down. `docs/settings.md` W3 asked for channel validation from the radio's real channel list; it is not built (no `iwinfo freqlist` read exists).
- Fix: validate `leasetime` as `infinite` or number plus `s|m|h|d|w` (minimum 2m); make `dhcp.*.interface` and Wi-Fi `network` a choice of live `network` interface sections, or drop `dhcp.lan.interface` from the editor; validate channel and width against the radio's band and a read-only `iwinfo <radio> freqlist`; make interface `device` a choice of live devices. Add a post-apply health step for the touched service (`pgrep dnsmasq`, radio `up` in `ubus call network.wireless status`) before confirm.
- Done when: unit tests reject each bad value; a lab batch with a channel the radio cannot use is refused at preview; a lab batch that kills dnsmasq is rolled back.

#### P1-3 A stuck "applying" passphrase row blocks the device

- Where: `wifi_secret.go:24` (`wifiChangeBusySQL` has no age limit), `:280-285` (stale rows are only cleared inside `applyWifiSecret`), `shared_wifi.go:561-570` (startup recovery skips `wifi_secret_changes` and `config_changes`).
- Problem: if the server restarts during a passphrase apply, the row stays `applying`. Settings batches, restore, firmware upgrade, package reinstall and VLAN changes on that device then answer "a Wi-Fi passphrase change is running" until someone starts another passphrase change on the same device. The reverse also holds: a stuck `config_changes` row blocks passphrase changes until the next batch claim. Sealed passphrases stay in the row meanwhile.
- Fix: in `recoverChangeRunsAtStartup` fail every `applying` row in `wifi_secret_changes` (wipe both ciphertexts) and `config_changes`; no worker survives a restart. Also bound the busy checks by age.
- Done when: a Postgres test inserts an `applying` row of each kind, runs startup recovery, and a batch claim, a passphrase apply and a restore claim all proceed.

### Priority 2: correctness

#### P2-1 Fleet DNS-server and lease-time keys cannot be applied from the UI

- Where: `shared_settings_runs.go:45-54` (`Disruptive` only counts `wireless.*`), `:507-514`; `web/src/components/FleetSettings.tsx:73,76,125`; engine check `config_change_batch.go:707`.
- Problem: `dhcp.dnsmasq.server` and `dhcp.lan.leasetime` are `riskDisruptive`. The run is not marked disruptive, so the tickbox is hidden and `acknowledge_disruption:false` is sent. Each device batch then ends "disruptive changes were not acknowledged; nothing was applied". It fails closed, but F1 does not work.
- Fix: compute `Disruptive` from the field risk of every item, and word the tickbox for the non-Wi-Fi case.
- Done when: a DB test previews a profile with only `dhcp.lan.leasetime`, claims without the ack (400) and with it (batch carries `disruption_acknowledged`).

#### P2-2 Fleet preview fails for ordinary profiles (12 items, 4 sections)

- Where: `shared_settings_runs.go:388` and `:704` use `configBatchMaxItems` (12) and `configBatchMaxGroups` (4).
- Problem: a profile with timezone, NTP, DNS domain and one Wi-Fi key on two bands touches five sections; roaming helpers on two bands are 12 items before anything else. One device over the limit fails the whole preview with a raw limit message.
- Fix: use the roaming limits (48, 8) here as the roaming runner does, or split one device's plan into several batches. Report an over-limit device as that device's entry, not as a failed run.
- Done when: a unit test plans timezone + NTP + domain + roaming on 2g and 5g for one device and the preview is `previewed`.

#### P2-3 Per-device previews expire in the middle of a fleet run

- Where: `config_change_batch.go:604-605`, `shared_wifi.go:651-653`, `shared_settings_runs.go:499-506`.
- Problem: per-device previews live 10 minutes from the preview. The run claim checks them once; each device claim later expires its own row if the 10 minutes have passed. Apply pressed late, or a run of several devices, stops part-way with "preview expired". For a fleet passphrase this leaves access points on two different passphrases.
- Fix: at run claim require every preview to be inside the TTL, then mark the rows as owned by the run (or refresh `created_at`) so the per-device expiry skips them.
- Done when: a DB test claims a run at minute 9, advances the clock past minute 10, and the second device still claims.

#### P2-4 WPA3-only passphrase lives in `key`, not `sae_password` (confirm in lab)

- Where: `wifi_secret.go:100-101`; design table in `docs/settings.md` (S4).
- Problem: for `encryption 'sae'` the code only looks at `sae_password`. LuCI and stock OpenWrt store the WPA3 passphrase in `key` (`wifi_consistency.go:139` already reads `key` first). A LuCI-made WPA3 network is refused with "the current passphrase is empty; set one in LuCI first".
- Fix: for `sae`, write `key` when present, and `sae_password` only when that option is present; keep the "both present and different" refusal. Correct the design table.
- Done when: a unit test with `encryption sae` + `key` resolves to `key`; lab WPA3 network changes passphrase and a client joins.

#### P2-5 Fleet Wi-Fi run rewrites devices that already match, and skips unreadable ones

- Where: `shared_wifi.go:436-438` and `:459-494`.
- Problem: (a) there is no "already the same passphrase" check, so every device carrying the network gets a change row and counts as "will change"; an in-sync device that fails then stops the run. (b) An unreadable device is only marked skipped and the rest go ahead, which splits the network across two passphrases. The non-secret fleet path refuses to apply in that case (`shared_settings_runs.go:494-498`).
- Fix: constant-time compare with the profile passphrase and mark `unchanged`; refuse apply while any in-scope device is unreadable, or require a second explicit tick that names those devices.
- Done when: unit tests cover both; the preview shows "already matches".

#### P2-6 Template copy sets the SSID before the passphrase

- Where: `device_template.go:632-637`; unused `new_ssid`/`new_encryption` written at `:865` and `shared_wifi.go:474` but never read by `runWifiSecretChange`.
- Problem: the settings batch (with the new SSID) is applied first, the passphrase after. In between, and for good if the passphrase step fails ("partial"), the target broadcasts the live network name with its old passphrase. Nearby clients try it and get "wrong password".
- Fix: copy the passphrase first while the target still has its old SSID, then the SSID; or apply SSID and passphrase in one sealed change (the two unused columns suggest that was the intent). Remove the columns' writes if they stay unused.
- Done when: a run whose passphrase step fails leaves the target SSID unchanged.

#### P2-7 Moving a router's address has no router-specific guard

- Where: `config_change_batch.go:285-331`, `settings_guards.go:46-69`.
- Problem: a LAN address move on the router or DHCP host is accepted like one on an access point. Every client keeps the old gateway and DNS until its lease renews, access points with a static gateway lose their route, and the pool guard only runs when `start` or `limit` is in the batch, so the new address may sit inside the DHCP pool.
- Fix: for `role=router` or `dhcp_host`, add a plain warning with its own tickbox ("every device loses internet until it reconnects"), and run `dhcpPoolRangeGuard` for pools on the moved interface even when the pool is unchanged.
- Done when: unit test for the guard; preview on a router shows the warning and is refused without the tick.

#### P2-8 Firewall "LAN/WAN zone" fields assume zone order

- Where: `settings_schema.go:284-289`.
- Problem: `@zone[0]` is labelled LAN and `@zone[1]` WAN with no check of the zone `name` and no `SectionType`. On a device with another order (or after VLAN zones are added) the "WAN zone forward" field, which is editable, changes a different zone.
- Fix: build firewall fields from live `zone` sections by `name`, like `wirelessFields`, with `SectionType: "zone"`; or make the page read-only until then.
- Done when: a fixture with zones in another order shows the right names, and a write to a non-`zone` section is refused.

#### P2-9 Secret redaction misses some option names

- Where: `uci.go:140`.
- Problem: the pattern does not match `r0kh`, `r1kh` (802.11r keys), `wps_pin`/`ap_pin`, `pincode` (SIM PIN) or `community` (SNMP). These would show in the settings view, drift diffs and Raw UCI.
- Fix: add `pin`, `r0kh`, `r1kh`, `community` to the pattern, with tests. Check `PlainOption` exemptions still hold.
- Done when: `groupSettings` and `diffUCI` tests redact each of these.

#### P2-10 Transmit power "0" is described as the default (confirm in lab)

- Where: `settings_schema.go:425` help text, `:421` (`max_inactivity`), `web/src/components/WifiAdvisor.tsx:95`.
- Problem: in OpenWrt an absent `txpower` means automatic; `0` is 0 dBm, the lowest power. The help says "0 uses the driver default", so a user may shrink coverage to almost nothing. The same claim on `max_inactivity` is unchecked.
- Fix: check both on the lab radio; then make "automatic" a Remove of the option and set the minimum to 1, and correct the help.
- Done when: help text matches observed behaviour; "Automatic" in the UI removes the option.

### Priority 2: newbie UX (input for the "Polish device settings UI" thread)

- **U1 Passphrase result is shown for the wrong device.** `WifiPassphraseCard.tsx:23` loads history for the first device in the list, not the selected one, and never updates the preview after apply. For any other device the card stays on "applying" and "Last change" shows an unrelated row. Fix: load history for `option.deviceID`, match the preview id, show applied or rolled back. Done when a change on the second device shows its real result.
- **U2 One access point at a time breaks a shared network.** The card changes one radio on one device. A network on two bands or several access points ends up with different passphrases, against the "uniform Wi-Fi for roaming" rule. Fix: when the SSID exists elsewhere, say so and offer the fleet Wi-Fi flow as the default.
- **U3 "Interface disabled: Enabled".** `DeviceSettings.tsx:44` shows every 0/1 field as Disabled/Enabled, so negative options read backwards ("DHCP server off", "Interface disabled", "Hidden network"). Fix: per-field wording ("Network: On/Off"), and show "Not set" as its own choice.
- **U4 Raw values and jargon.** Encryption shows `psk2`, `sae-mixed`; width shows `HE80`; previews show `0 → 1`; pages show "UCI", "curated", an HMAC token, and the full raw package tables under every form. Fix: plain labels (WPA2, WPA3, 80 MHz), friendly values in the preview, raw tables only under Raw UCI.
- **U5 Edits on another sub-page are silently left out.** Drafts survive a sub-page switch but only the current page is sent (`DeviceSettings.tsx`, `changedFields`). Fix: clear drafts on switch with a prompt, or show a count of pending edits per page.
- **U6 Undo uses a browser confirm box** for the disconnect warning (`undoBatch`), unlike the tickbox used elsewhere.
- **U7 Template copy always asks for the "Wi-Fi restarts" tick**, even for a timezone-only copy (`device_template.go`, `applyDeviceTemplate`).
- **U8 Generated passphrase can be applied without being copied.** Add "I saved it" to the apply tick.

### Priority 3: smaller items

- **P3-1** `config_change_batch.go:600`, `wifi_secret.go:282`: stale rows are recorded as "the device rolled back on its own timer". That is not known (the crash may have come after confirm). Say "interrupted; check the device".
- **P3-2** `config_change_batch.go:512`: apply runs on the request context, so closing the browser tab mid-apply ends in a rollback. Detach with `context.WithoutCancel` plus the 90 s limit.
- **P3-3** `settings_schema.go:508-522`: `detectDNSService` picks a random section when there are several dnsmasq instances (map order). Pick the first by name and say so.
- **P3-4** `settings_schema.go:258-259,603-605`: pool `start`/`limit` are capped at 254, too small for subnets larger than /24. The range guard already checks the real subnet.
- **P3-5** `settings_schema.go:436`: `htmode` lacks 160 MHz and Wi-Fi 7 modes; a device using one cannot be changed back by undo.
- **P3-6** `settings_schema.go:272`: the server accepts any string as `timezone`; only the browser converts a city to a POSIX string. Validate on the server.
- **P3-7** `settings_guards.go:71-73,84-86`: the pool guard passes when the interface or subnet cannot be read. Refuse instead.
- **P3-8** `shared_wifi.go:86-90`: the passphrase fingerprint uses the raw encryption key as the HMAC key. Derive a labelled key as `keyedDigest` does.
- **P3-9** `wifi_secret.go:262-306`: the apply claim does not check VLAN work in flight (`vlanChangeBusySQL`), unlike the batch claim.
- **P3-10** `uci export` over SSH includes uncommitted CLI changes in `/tmp/.uci`. Stale checks and read-back can then see values that are not committed. Rare; note it in `docs/api.md` or export with an empty save dir.

### Suggested order

P1-1, P1-3, P1-2 (validators first, health step second), then P2-1 to P2-3 (fleet runs), P2-4 to P2-6 (passphrases), the rest. P1-1, P1-2, P2-4 and P2-10 need a lab check before the AX23.

## Settings editor safety fix plan (P1-1, P1-2, P1-3), 2026-11-12

Design only. No code changed. Source findings: [settings-editor-review-2026-11-11.md](#settings-editor-review-pillar-7-2026-11-11). Line numbers checked against main `c5b7778`; all paths are under `cmd/openmanage/` unless noted.

Nothing here was run on a device or in the lab. Items marked **(lab first)** rest on OpenWrt behaviour that must be observed before the code is written.

### Build order and PR split

| PR | Item | Size | Touches device apply | Needs lab first |
| --- | --- | --- | --- | --- |
| A | P1-3 stuck rows | S | No (DB only, one migration) | No |
| B | P1-1 confirm hold-off | M | Yes | Yes |
| C | P1-2a string validators | S | No | No |
| D | P1-2b live choices + health step | M | Yes | Yes |

A and C are safe to build now. B and D wait for the lab check and need a review (device apply path). One PR per row; each updates `plan.md`.

### P1-3 Stuck "applying" rows (PR A)

**Where**

- `shared_wifi.go:561-570` `recoverChangeRunsAtStartup`: clears runs, not `wifi_secret_changes` or `config_changes` rows in `applying`.
- `main.go:486`: recovery runs as a goroutine, so the first requests can race it.
- `wifi_secret.go:24` `wifiChangeBusySQL`: no age limit. Used at `config_change_batch.go:626`, `config_changes.go:370`, `device_restore.go:339`. The same check is written inline at `device_template.go:518`, `firmware_upgrade.go:792`, `package_reinstall_batch.go:213`.
- `config_changes` busy checks, also with no age limit: `wifi_secret.go:307`, `device_restore.go:315`, `device_template.go:517`, `firmware_flash.go:555`, `firmware_rollout_controller.go:383`, `firmware_upgrade.go:791`, `package_reinstall_batch.go:212`, `package_remove.go:180`.
- New finding while planning: `config_changes` has no claim time. The stale sweeps at `config_change_batch.go:599-601`, `config_changes.go:337-339` and `dhcp_reservation_changes.go:505-507` compare `created_at` (preview time) with `staleApplyAfter` (5 min), but a preview may be claimed up to 10 min old (`changePreviewTTL`). A batch claimed 5 to 10 min after its preview can be marked failed by another claim on the same device while it is still applying; the one-apply index then lets the second claim through. `wifi_secret_changes` already has `applied_at` (migration 061).

**Fix**

1. Startup: in `recoverChangeRunsAtStartup` add two updates. `wifi_secret_changes`: every `applying` row becomes `failed`, both ciphertexts set to NULL. `config_changes`: every `applying` row becomes `failed`. Detail for both: "interrupted by a server restart; check the device" (this also fixes review item P3-1 for these rows). Pending address moves stay with `reconcileAddressMovesAtStartup`; do not touch `device_address_moves` here.
2. Call the recovery before the HTTP listener starts, not in a goroutine (it already has a 30 s timeout).
3. Migration (next free number, additive): `ALTER TABLE config_changes ADD COLUMN IF NOT EXISTS applied_at TIMESTAMPTZ`. Set `applied_at=NOW()` in the three claim updates (`config_change_batch.go:643`, `config_changes.go:383`, `dhcp_reservation_changes.go:541`). Old app ignores the column; rollback loses nothing.
4. One shared constant per table for "busy", both bounded by age: `status='applying' AND COALESCE(applied_at,created_at) > NOW() - staleApplyAfter`. Replace every inline copy listed above with the two constants. Change the three stale sweeps to the same `COALESCE(applied_at,created_at)` test, so "stale" and "busy" can never both be true or both be false for a row.
5. Reword the sweep detail to "interrupted while applying; check the device" (P3-1).

`staleApplyAfter` stays 5 min: the longest apply is the 60 s rollback window plus step timeouts.

**Done when**

- After a restart, no row in either table is `applying`, and no sealed passphrase remains on a failed row.
- A device with a row stuck `applying` for more than 5 min accepts a batch, a passphrase change, a restore, a firmware upgrade and a package install without a restart.
- A batch claimed from a 9-minute-old preview is not swept by a second claim one second later.

**Test** (Postgres, no device)

- Insert one `applying` row of each kind; run recovery; assert both `failed`, ciphertexts NULL; then a batch claim, a passphrase claim and a restore claim on that device each pass the busy check.
- Insert an `applying` row with `applied_at` 6 min ago, no recovery: each busy check returns false; with `applied_at` 1 min ago: true.
- Insert a `previewed` batch with `created_at` 9 min ago; claim it; run a second claim on the device; first row still `applying`, second claim gets 409.
- Migration test: column exists, old rows NULL, sweeps still work on NULL via `created_at`.

### P1-1 Confirm sent before the device has reloaded (PR B) (lab first)

**Where** (apply followed at once by verify and confirm)

- `config_change_batch.go:793` apply, `:810-817` verify session, `:836` confirm.
- `wifi_secret.go:505` apply, `:516` verify session, `:548` confirm.
- `config_changes.go:450` apply, `:461` verify, `:470` confirm.
- Same pattern, outside the review's scope but the same engine: `dhcp_reservation_changes.go:681`, `vlan_apply.go:415,442-444`.

**Lab check before code** (lab VM, then spare-router lab)

1. Time from `uci apply` returning to the services reloading: watch `logread -f` for netifd/dnsmasq/hostapd while applying a netmask change, a DHCP change and (on real hardware) a channel change. Record seconds for each.
2. Reproduce the bug: apply a wrong netmask on the management interface through the batch API. Expect today: `applied`, device unreachable. This becomes the regression test.
3. Check that `ubus call network.interface dump` and `ubus call network.wireless status` show the new state only after the reload, so they can be used as the "settled" signal.

**Fix**

1. One shared helper, used by all five apply paths, replaces the bare "open verify session" step: `verifyAfterApply(ctx, target, appliedAt, touched)`.
   - Hold-off: wait 5 s after apply (LuCI waits 4 s) before the first connection. Final figure from lab check 1.
   - Verify 1: fresh SSH session, UCI read-back as today.
   - If the batch touches `network`, `wireless`, `firewall` or `dropbear`: wait until 12 s after apply, then verify 2 over another fresh session (connect + trivial read is enough). The passphrase path always counts as touching `wireless`.
   - Deadline: confirm must be sent by 45 s after apply (`changeRollbackSeconds - 15`). Past the deadline, do not confirm; send rollback if reachable, else let the device timer restore. This generalises the move-only guard at `config_change_batch.go:832`.
2. Address moves keep `openSessionAtAddress` for verify 1 but add the same hold-off and verify 2 at the new address.
3. Result detail says what was checked: "read back twice over fresh connections after the device reloaded".
4. Constants next to `changeRollbackSeconds` in `config_changes.go:28-38`: `changeHoldOff`, `changeSecondVerifyAt`, `changeConfirmDeadline`. No per-device tuning.
5. UI: apply now takes 5 to 15 s longer. Progress text should say "Waiting for the device to reload"; no other UI change.

Not in this PR: detaching the apply from the request context (P3-2). Note that a 15 s apply makes a closed tab more likely to cancel mid-apply, which ends in a safe rollback; do P3-2 right after.

**Done when**

- Lab: a batch that breaks management only after the reload (wrong netmask on the management interface; also `network.<x>.device` on a DHCP management interface not named `lan`) ends `rolled_back` and the device is back on its old config and reachable.
- Lab: a harmless batch (hostname) and a harmless network batch (MTU) end `applied`, total time under 30 s.
- A passphrase change and a single legacy change show the same hold-off in their timing.
- Essential lab suite still passes.

**Test**

- Unit: helper with a fake clock and fake session opener. Cases: verify 1 fails; verify 2 fails; non-network batch skips verify 2; deadline passed means no confirm is sent.
- Lab script (`scripts/openwrt-lab-test.sh`): new case "late management loss rolls back" using the netmask batch; assert status and that the old netmask is back after the window.
- Spare-router lab or AX23: channel change on a real radio still ends `applied` (the lab VM has no radio).

### P1-2 Free-text fields that stop a service (PR C, then PR D)

**Where**

| Field | Line (`settings_schema.go`) | Today |
| --- | --- | --- |
| `dhcp.lan.interface` | `:257` | any string |
| `dhcp.lan.leasetime`, pool `leasetime` | `:261`, `:607` | any string |
| Wi-Fi `network` | `:410` | any string |
| interface `device` | `:685` | any string |
| `channel` | `:128-139`, `:433` | `auto` or 1-233, no band or radio check |
| `htmode` | `:436` | fixed list, no band check |
| `country` | `:439-448` | any two capitals |

Validators today take only the new string (`f.validate(item.NewValue)`, `config_change_batch.go:701`), so they cannot see the device. Device-aware rules belong in `settingsGuardMessage` (`settings_guards.go`), which already gets the live config and runs at preview and again at apply (`config_change_batch.go:716`).

#### PR C: string validators (no device read)

- `leasetime`: accept `infinite`, or a whole number followed by `s`, `m`, `h`, `d` or `w`; refuse under 2 minutes. One `leaseTimeField` used at `:261` and `:607`. Also check the fleet key for lease time uses it (`shared_settings_runs.go`).
- `country`: enum of ISO 3166 alpha-2 codes (static list in code), not just two capitals.
- `dhcp.lan.interface`: remove from the editor (drop `:257`). The pool-to-interface link is not something a home user should edit; it stays visible under Raw UCI.
- Guards in `settings_guards.go` using only the live config already in hand:
  - Wi-Fi `network` must name an existing `network` section of type `interface`.
  - interface `device` must be a device that already appears in the live `network` config (an interface `device`, a `config device` name, or a bridge). Wider choice comes in PR D.
  - `channel` and `htmode` must fit the radio's `band` (2g: 1-14 and 20/40 MHz only; 5g: 36-177; 6g: 1-233). A batch that changes one is checked against the other's live or new value.
- Send the allowed values as `options` in the settings view for `network` and `device` so the UI shows a choice, not a text box (`DeviceSettings.tsx:43-46` already renders `options`). Keep UI edits to that.

Done when: unit tests reject `abc`, `0`, `30s`, `12` and `12 h` as lease times and accept `12h`, `2m`, `infinite`; reject country `XX`; reject Wi-Fi `network` `nosuch`; reject channel 36 on a 2g radio and `VHT80` on 2g; `dhcp.lan.interface` is no longer editable; an undo batch that restores an old valid value still passes. Check that existing lab fixtures and fleet profiles still validate.

#### PR D: live radio list and service health before confirm (lab first)

**Lab check before code**

1. On the spare router or AX23: output format of `iwinfo <radio> freqlist` and whether it marks channels the country forbids. Decide the parse from real output.
2. What `ubus call network.wireless status` shows for a radio with a bad channel (expect `up:false`, possibly `retry_setup_failed`) and for a DFS channel during its 60 s check (expect `up:false` for about a minute).
3. What a bad dnsmasq config looks like: `ubus call service list '{"name":"dnsmasq"}'` with no running instance.

**Fix**

1. New read-only typed operation: `iwinfo <radio> freqlist` for each radio (no session grant, no write). Called at preview and at apply only when the batch changes `channel`, `htmode` or `country`. The channel must be in the radio's list. If the read fails, refuse with "could not read the radio's channel list" (fail closed).
2. Channel choice in the UI comes from that list (settings view adds `options` for `channel`).
3. Health step inside the P1-1 helper, after verify 1 and before confirm, for the services the batch touched:
   - `dhcp`: dnsmasq has a running instance (`ubus call service list`), if it had one before the apply.
   - `wireless`: every radio that was `up` before the apply is `up` again (`ubus call network.wireless status`), polled until the confirm deadline.
   - Take the "before" reading in the pre-apply recheck session (`config_change_batch.go:772`).
   - Not healthy by the deadline means rollback, with a plain reason: "Wi-Fi did not come back up; the old settings were restored".
4. Same health step in the passphrase path (`wifi_secret.go`), since a passphrase change restarts the radio.

**Decided 2026-11-12 (Nishant): DFS channels are refused in the editor for now.** A DFS channel keeps the radio down for about 60 s, longer than the rollback window, so the health step would always roll it back. The guard refuses a DFS channel (52-144 on 5g) at preview with a plain message; auto-channel keeps its own DFS switch. Revisit with Pillar 11 G2 (`allow_dfs`).

Done when: a batch with a channel the radio does not list is refused at preview; a batch that stops dnsmasq is `rolled_back` with DHCP serving again; a batch that leaves a radio down is `rolled_back` with the radio back up; a healthy channel change is `applied`.

Test:

- Unit: freqlist parser from captured real output; health comparison (before/after) table tests; guard refuses on read failure.
- Lab VM: dnsmasq kill case. PR C refuses bad lease times, so drive it with a lab-only wrapper as the forced-rollback test does (`scripts/openwrt-lab-test.sh:673`).
- Real radio only (lab VM has none; it uses a ubus shim at `scripts/openwrt-lab-test.sh:462`): channel refused at preview, radio-down rollback, healthy change. Run in the spare-router lab, then AX23.

### Overlap with Pillar 11 (docs/guided-care.md, as fixed by #433)

No file conflict: #433 (merged 2026-11-12) changed `docs/guided-care.md` and the pillar 11 row in `plan.md`; this plan changes one other line of `plan.md`.

Design overlap, to build once:

- **Every Pillar 11 write goes through the batch engine** (optimize G2, trials, autopilot). They inherit P1-1 and P1-2. Do PR B and D before any Pillar 11 step that applies changes. Read-only steps (attention feed, coverage, client verdict, simple mode) are not blocked.
- **"Wait for the AP to return" in G2** is the same check as the PR D radio health step. Pillar 11 should call that helper, not write a second one.
- **Live radio read.** Pillar 11 needs live transmit power from `iwinfo` (audit finding); PR D needs `iwinfo freqlist`. Make one typed read operation that returns both.
- **Timing.** P1-1 adds 5 to 15 s per device apply. G2 applies one AP at a time, so a three-AP run grows by up to 45 s. The G2 text should say so; preview expiry (review item P2-3) matters more once applies are slower.
- **DFS.** Refused in the editor for now (decided above). G2 `allow_dfs` needs its own answer when it is built.
- **Lab limit.** Both need a real radio for the wireless tests; both wait on the spare-router lab.

### Not in scope

P2 and P3 review items, UI items U1-U8, and any change to the rollback window length (except the DFS option above).

## UI review against docs/ui.md (2026-11-13)

**Status 2026-11-19: closed. All slices S1-S16a are merged (roadmap 6b). The build standard they pointed to now lives in [docs/ui.md](ui.md#ui-build-standard-was-s0).**

Scope: whole web UI on `main` at 7ee8c6a (after UI v2 U0-U13, #435, #439, #440). Review only; nothing changed.

Method: `VITE_DEMO=1` run, every page and tab at 1440 px and 390 px (light) plus key pages in dark; axe-core (WCAG 2 A/AA + best practice) on every page; a mobile overflow probe; code greps for primitives, dates, confirms and labels.

### Summary

| Slice | Theme | Items | Size |
|---|---|---|---|
| S1 | Phone layout | 4 | M |
| S2 | Contrast and keyboard | 6 | S |
| S3 | In-app confirm dialog instead of `window.confirm` | 2 | M |
| S4 | One date format | 1 | M |
| S5 | Wi-Fi page | 7 | M |
| S6 | Device page | 9 | M |
| S7 | Device settings and backups | 5 | S |
| S8 | Firmware pages | 4 | S |
| S9 | Network pages | 4 | S |
| S10 | Visible form labels and plain words | 3 | M |
| S11 | Addresses, Checks, Activity, Guest Wi-Fi, People, Usage, Map | 9 | M |
| S12 | Design-system adoption | 4 | L |
| S13 | Power-user shortcuts | 2 | S |
| S14 | Device ports | - | L |
| S14a | Port LED look | - | S |
| S15 | Same job same component | - | L |
| S16 | Map page | - | L |
| S16a | Map motion | - | M |

Slice bodies removed 2026-11-19; full text: `git show b89f95a:docs/reviews.md`.

## AX23 live run, 2026-11-10

Devices: Archer AX23 (192.168.1.3, 25.12.6, AP), router NanoPi R5S (192.168.1.1), switch 192.168.1.2 (web only), AP3 between switch and AX23. Image under test: main 47337ac.

### Passed
- Lab essential suite 43/43; Go VLAN tests pass.
- Phase 1 read-only (Usage, health, checks); B0 probe skipped.
- S1 fleet timezone (AP first, router last, rollback, undo).
- Reboot via maintenance op; LuCI after flash.
- Flash to 25.12.6 and UI restore drill from backup (admin password + typed name). Hardware qualification deliberately not recorded; fleet flashing stays off.
- W2 DHCP guards: AX23 refuses `dhcp.lan.limit` and `ignore=0`; router refuses limit 300.
- W3 guest SSID `isolate` and `hidden`: applied, read back, undone. Main SSID untouched.
- S4 on `OM-Guest-Test` refused: the network uses a key file (correct guard).

### Failed or found
- VLAN path test (V3), run twice: "no traffic over VLAN 20". Both devices rolled back, no `omvtest` section left. Earlier run blocked on `router_vlan1`/`ap_vlan1` (fixed by #375).
- Likely cause: the switch (Access VLAN 1 ports) or AP3's switch chip dropping tagged frames; not proven. Router, AX23 and AP3 bridges had no VLAN filtering before; the test config looked consistent on both ends.
- Switch ports 1 and 3 set to Trunk (native 1, VLAN 20 tagged) cut off the management PC; the switch had to be reset. Do not repeat on this switch.
- Moving the AX23 cable to the router's spare port took it off the LAN: that port is not in `br-lan`.
- Router `dhcp.lan.start=250` accepted with limit 200 (fixed by #385).
- Template copy (AP3 to AX23, only `system.timezone` ticked) failed twice, 4.5 s each, with an empty reason and item `not_attempted`; nothing was written. Reproduced after the AX23 had been up for several minutes, so not a reboot effect. Each run left a pinned backup (d7ee746f, 24f06d15). #387 adds the failure reason and a release button; the root cause is not yet known (suspect the settings-batch step after the pin).
- Health detail lacks /tmp and services; 23 IPAM conflicts; leftover `OM-Guest-Test` SSID on the AX23.

### Lab reproduction (2026-11-10)

Two disposable OpenWrt 25.12.6 containers on a Linux bridge, with the exact V3 UCI payloads (VLAN 1 `eth0:u*`, VLAN 20 `eth0:t`, test interfaces `169.254.255.1/30` and `.2/30`):

| Bridge/switch setting | VLAN 20 ping | Management (untagged VLAN 1) |
|---|---|---|
| VLAN-transparent bridge (unmanaged switch) | passes | passes |
| VLAN 1 untagged/PVID + VLAN 20 tagged on both ports | passes | passes |
| VLAN 1 only, no VLAN 20 (access port) | fails, exactly "no traffic over VLAN 20" | passes |
| VLAN 20 tagged, VLAN 1 tagged instead of untagged | passes | fails |

A second run made the router's rollback timer expire before a delayed AP apply: with equal 60 s timers the router reverted first and a correct path still reported "no traffic"; with a 120 s router timer the same delay passed. The path test now uses 120 s on the router and 90 s on the AP, and checks management separately. This proves the device-side V3 configuration is correct. The live failure is in the path between the router and the AX23: the switch (SST-WTG4E2S, Access/Trunk/Hybrid) or AP3 is dropping tagged VLAN 20, and the live run's "Trunk" experiment dropped untagged VLAN 1 management. On that switch use **Hybrid** (VLAN 1 untagged/PVID, VLAN 20 tagged) on the router and AP ports, or a trunk that keeps VLAN 1 as the untagged native VLAN. Do not use a Trunk mode that tags VLAN 1. If the switch model is not the cause, recable the AX23 directly to a router port in `br-lan` and run the path test again.

### Not run
V4/V5 on hardware, failure drill, S4 and F2-F4 on a normal-passphrase SSID (use `vguest` after the VLAN test), W1 address move, mesh fix, reservations and DHCP auto-removal. Phase 4 stays paused until a managed switch with known VLAN behaviour, or a direct router-to-AX23 cable on a router port in `lan`, is available.
