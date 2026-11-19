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
| C4 | Smell | Audit | Audit list returns the newest 100 only; no paging, no retention |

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
Not done: C2 status-list DB test, C3 structure, S11 RSA/ECDSA host keys and backup flag, S12 key cleanup after a failed bootstrap, S13 rotation procedure, audit retention, password re-check on enroll and reboot (S2 list).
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

**Status 2026-11-19: closed. All slices S1-S16a are merged (roadmap 6b). The slice bodies below are kept as the record of what changed. The build standard they pointed to now lives in [docs/ui.md](ui.md#ui-build-standard-was-s0).**

Scope: whole web UI on `main` at 7ee8c6a (after UI v2 U0-U13, #435, #439, #440). Review only; nothing changed.

Method: `VITE_DEMO=1` run, every page and tab at 1440 px and 390 px (light) plus key pages in dark; axe-core (WCAG 2 A/AA + best practice) on every page; a mobile overflow probe; code greps for primitives, dates, confirms and labels.

### How to use this file

- One slice = one PR = one thread. Sonnet (or DeepSeek Flash) can do each item alone: every item names the file, the problem, the principle (P1-P14 from `docs/ui.md`), the fix and a check.
- Line numbers are for 7ee8c6a. If a line moved, search for the quoted text.
- Rules: no feature removed (moving is fine), old URLs keep working, `cd web && npm ci && npm run build` green, before/after screenshots at 1440 and 390 with `VITE_DEMO=1`, plan.md 6b line updated. Ask Nishant before merging (these are code PRs).
- Order: S1 and S2 first (broken layout, accessibility). The rest in any order. S12 is the largest; do it last.

Principles: P1 Clarity, P2 Consistency, P3 Visual hierarchy, P4 Feedback, P5 Accessibility, P6 Simplicity, P7 Flexibility, P8 Error prevention, P9 Affordance, P10 User control, P11 Efficiency, P12 Familiarity, P13 Closure, P14 Progressive disclosure.

### Relation to UI v2 (docs/ui.md)

U0-U13 are merged. Several flow-audit items in `docs/ui.md` section 2 are only partly done. These findings finish them:
F3 Wi-Fi Overview (S5.1), F5 Activity text (S11.5), F6 machine dates (S4), F8 dead-end empty states (S8.3, S11.2), F9 repeated paragraphs (S5.3, S9.3, S10.2), F11 subtitle repeated as card title (S11.7). Everything else is new.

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

---

### S1. Phone layout (branch `fix/ui-phone-layout`)

**S1.1 Pages scroll sideways on phones.** P7, P12
- Where: `web/src/styles.css:1` (inside the narrow-screen media rule: `table{min-width:800px}`), `web/src/components/ui/ui.css:30` (`.ui-card`).
- Problem: at 390 px, `/`, `/devices/d1`, `/people` are 852 px wide and `/devices` 771 px. Every bare `table` gets `min-width:800px`; the `.ui-card` grid item has `min-width:auto`, so the card grows to 836 px instead of letting `.ui-table-wrap` scroll.
- Fix: add `min-width:0` to `.ui-card`; change the global rule to `.table-scroll table,.ui-table-wrap table{min-width:640px}` so only the table scrolls inside its card.
- Done when: `document.documentElement.scrollWidth === 390` on `/`, `/devices`, `/devices/d1`, `/people`, `/usage` at 390x844; tables scroll inside their card.

**S1.2 Bottom bar has 11 items and hides People, Activity, Settings.** P12, P11
- Where: `web/src/components/Dashboard.tsx:110` (`<nav className="mobile-nav">` maps every section); `web/src/theme.css:1536-1537` overrides the 6-column grid in `styles.css:367` with a sideways scroller.
- Problem: tabs are 25-44 px wide, labels wrap ("Firmware updates"), the last items are off screen, and nothing tells you to scroll.
- Fix: render 4 sections (Home, Devices, Wi-Fi, Map) plus a fifth "More" button (lucide `Menu`) that opens a sheet listing the other sections (reuse `Modal` from `components/ui/kit.tsx:127`). Delete `theme.css:1536-1537`; keep `styles.css:367` with `repeat(5,1fr)`. "More" shows active when the current section is in the sheet.
- Done when: 5 items, each at least 44x44 px, every section reachable in 2 taps, no sideways scroll in the bar.

**S1.3 Phone top bar has no search and no page name.** P12, P7
- Where: `Dashboard.tsx:110` (topbar) and the phone rule that hides `GlobalSearch`.
- Problem: at 390 px the top bar shows only theme, bell and avatar. Search is gone and nothing says which page you are on.
- Fix: on narrow screens show the section label on the left and a search icon button that opens `GlobalSearch` full width (autofocus, Escape closes).
- Done when: at 390 px the page name is visible and search opens from the top bar.

**S1.4 Floating "Activity" pill covers content.** P3, P9
- Where: `web/src/components/ActivityWindow.tsx:31` (pill), `web/src/styles.css:416-422` (fixed bottom-right).
- Problem: on the device page it sits over the "Ready to save?" card and the Details card edge at 1440x900, and over content on phones.
- Fix: drop the fixed pill. Render a ghost `Button` "Activity" (icon `Terminal`, busy dot kept) in the device header actions (`DevicePage.tsx:82-86`) that opens the existing window. Keep the window itself fixed.
- Done when: nothing overlaps page content on `/devices/d1`, `/settings/d1`, `/devices/d1/backups` at 1440 and 390.

### S2. Contrast and keyboard (branch `fix/ui-contrast-keyboard`)

All from axe-core; ratio needed is 4.5:1.

**S2.1 Avatar initials fail contrast.** P5
- Where: `web/src/theme.css:1521` (`.account-btn .avatar`, 3.97:1 light, 4.31:1 dark), `components/ui/ui.css:252` (`.ui-avatar`, pink 2.93:1, People page), `components/ui/ui.css:103` and `styles.css:577-581` (`.ui-feed-avatar` tones, 3.87:1 on Activity).
- Fix: use the darker shade token of each hue for the text (the `-700`/strong variant in `theme.css`), keep the soft background; in dark use the lighter shade.
- Done when: axe shows no `color-contrast` on `/`, `/people`, `/activity` in light and dark.

**S2.2 Small grey text in port bays and backup table headers.** P5
- Where: `styles.css:495` and `styles.css:609` (`.usage-bay-badge`, 3.92:1), `styles.css:517` (`.usage-link` on the bay background, 4.22:1), the `.table-card th` rule used by `DeviceBackups.tsx:35` (3.76:1, `#667085` on `#dce0ea`).
- Fix: badge and th text to `var(--muted)` that passes on that background (or lighten the bay/th background); `.usage-link` to the darker primary.
- Done when: axe clean on `/devices/d1`, `/devices/d1/backups`, `/usage`.

**S2.3 Empty table headers.** P5
- Where: `components/Ipam.tsx:127` (`{isAdmin&&<th></th>}`), the action column in `DeviceBackups.tsx` and `IpamPlan.tsx`.
- Fix: `<th><span className="sr-only">Actions</span></th>`.
- Done when: axe `empty-table-header` gone on `/devices/d1/backups`, `/addresses?tab=addresses`, `/addresses?tab=plan`.

**S2.4 Address rows open only by mouse.** P5
- Where: `components/Ipam.tsx:128` (`<tr onClick>` toggles the detail row, no `tabIndex`, no key handler).
- Fix: put a `<button className="ipam-row-toggle" aria-expanded={open}>` around the address in the first cell; remove `onClick` and `cursor:pointer` from the `tr`.
- Done when: Tab reaches each row, Enter/Space opens and closes the detail, `aria-expanded` changes.

**S2.5 Tabs ignore arrow keys.** P5, P12
- Where: `components/ui/kit.tsx:62-71` (`Tabs`).
- Problem: `role="tab"` without roving focus; every tab is a Tab stop and arrows do nothing (WAI-ARIA tabs pattern).
- Fix: selected tab `tabIndex=0`, others `-1`; ArrowLeft/Right/Home/End move focus and call `onChange`. Keep the `href` variant working.
- Done when: on `/configuration` Tab lands on the selected tab, arrows switch tabs.

**S2.6 Small tap targets on phones.** P5
- Where: chip buttons (`Chips`, `kit.tsx:73`, 30 px high), support links, tab buttons.
- Fix: inside the narrow-screen media rule set `min-height:44px` on `.ui-chip`, `.ui-tabs button,.ui-tabs a`, `.support-btn`.
- Done when: at 390 px no button or link under 44 px tall on `/devices`, `/configuration`, `/`.

### S3. In-app confirm dialog (branches `feat/ui-confirm-dialog`, then `refactor/ui-confirm-rest`)

**S3.1 Add `ConfirmDialog` and use it in the first 10 places.** P2, P8, P10
- Problem: 19 destructive or disruptive actions use the browser's `window.confirm`: unstyled, says "OK/Cancel" instead of the action, can be blocked by the browser, differs from the in-app confirm on the device page (`DevicePage.tsx:89-92`).
- Fix: add `ConfirmDialog({title, body, confirmLabel, danger, onConfirm, onCancel})` to `components/ui/kit.tsx` built on `Modal` + `useDialog` (`ui/dialog.ts`); Cancel gets focus first; the confirm button names the action ("Delete data", "Remove user"). Add a small `useConfirm()` hook returning `confirm(opts): Promise<boolean>` so call sites change little. Replace in: `Usage.tsx:185`, `UsersSection.tsx:26`, `DeviceBackups.tsx:29`, `FloorPlan.tsx:148`, `FloorPlan.tsx:221`, `RoomCalibration.tsx:32`, `NetworkTopology.tsx:115`, `IpamPlan.tsx:36`, `IpamPlan.tsx:111`, `DeviceSettings.tsx:165`.
- Done when: those 10 use the dialog, Escape cancels, focus returns to the trigger.

**S3.2 Replace the rest.** P2
- Where: `WifiSection.tsx:21-22`, `SharedWifiSettings.tsx:69`, `ChatDestinations.tsx:55,130,137`, `DesiredPackageSet.tsx:65`, `FleetSettings.tsx:108`, `SoftwareSources.tsx:36`.
- Done when: `grep -rn "window.confirm" web/src` returns nothing.

### S4. One date format (branch `fix/ui-dates`) — finishes F6

**S4.1 Dates appear in four formats.** P2, P1
- Problem: `11/13/2026, 6:59:30 AM` (`toLocaleString()`), `Nov 13, 03:50 AM`, `7:02:35 AM` and `3 h ago` all on the same pages (Wi-Fi checks, settings "Last read", backups, Guest Wi-Fi). About 45 calls.
- Where: `toLocaleString/DateString/TimeString` in `DeviceBackups.tsx` (7), `WifiRoaming.tsx` (3), `DeviceFirmware.tsx` (3), `AutoChannel.tsx` (3), `WifiSection.tsx` (3), `SoftwareSources.tsx`, `GuestPassKeys.tsx`, `DeviceSettings.tsx`, `ConfigModal.tsx`, `BestPractice.tsx` (2 each), and one each in `WifiPackageUpgrade`, `WifiAdvisor`, `Usage`, `UpgradeJob`, `TemplateCopy`, `SharedWifiSettings`, `RoomPresence`, `RoamingProfile`, `RestoreModal`, `LearnedRoaming`, `IpamReservations`, `IpamReservationHistory`, `IpamPlan`, `ActivityWindow`.
- Fix: in `components/ui/time.ts` add `shortTime(iso)` → "Nov 13, 06:59" (24 h, no seconds, year only when not this year). Rule: lists and cards show `timeAgo(iso)` with `title={fullTime(iso)}`; sentences ("snapshot from …") use `shortTime`. Live clocks (ActivityWindow, UpgradeJob log) may keep `HH:MM:SS`.
- Done when: `grep -rn "toLocale" web/src/components | grep -v ui/time.ts` lists only ActivityWindow and UpgradeJob time-of-day stamps.

### S5. Wi-Fi page (branch `fix/ui-wifi-page`) — finishes F3

**S5.1 "Networks" tab lists no networks.** P1, P6
- Where: `components/WifiPage.tsx:44-64`.
- Problem: the tab shows device KPI tiles (the same as Devices) and the Roaming check (also on the Roaming tab, line 69). The user never sees their SSIDs.
- Fix: Networks tab = one card "Your Wi-Fi networks": a row per SSID from the roaming report (`/api/...` already loaded by `WifiRoaming`; reuse its fetch or lift it) with SSID, bands, number of access points, security (use `friendly` map in `DeviceSettings.tsx:55`) and a "Same on all access points / Differs" pill linking to the Roaming tab. Below: `WifiPassphraseCard`, Best-practice checks, RADIUS. Remove the 3 KPI tiles and the Roaming check from this tab.
- Done when: Networks tab shows "HomeWiFi" in demo with its bands and AP count; Roaming check appears only on Roaming.

**S5.2 Page subtitle describes roaming only.** P1
- Where: `components/Dashboard.tsx:60` area, page info for `configuration` ("Check that phones can move between your access points…").
- Fix: "Your Wi-Fi networks, who is connected, roaming and channels."

**S5.3 RADIUS has two headings and the same sentence twice.** P3, P6
- Where: `WifiPage.tsx:60` wraps `WifiSection` in a `Section` titled "Wi-Fi sign-in (RADIUS)"; `WifiSection.tsx:29` renders a `<details>` titled "Advanced: Wi-Fi sign-in (RADIUS)" with an "ADVANCED" tag and the same description. The summary text is larger than the section h2.
- Fix: remove the outer `Section` in `WifiPage.tsx:60-62`; keep the disclosure; summary text at h3 size ("Wi-Fi sign-in (RADIUS)"), keep the "Advanced" tag, one description line.
- Done when: one heading and one description for RADIUS.

**S5.4 Wi-Fi tab is not in the address.** P10, P2
- Where: `WifiPage.tsx:36` (`useState<Tab>("networks")`).
- Problem: reload or Back always returns to Networks; links cannot open Roaming. Addresses and Settings already use `?tab=`.
- Fix: read/write `?tab=` the same way as `Ipam.tsx` (search `searchParams.set("tab",t)`); pass `href` to `Tabs` items.
- Done when: `/configuration?tab=roaming` opens Roaming; Back returns to the previous tab.

**S5.5 "No snapshot yet for: Garage AP" twice, with no way out.** P6, P13
- Where: `WifiRoaming.tsx:43` and `BestPractice.tsx:71`.
- Fix: show it once at the top of the Wi-Fi page as a `Callout` with a button "Take snapshot" (same call as the device page snapshot) per missing device; remove the two inline notices.
- Done when: the notice appears once and the button takes a snapshot in demo.

**S5.6 Passphrase uses its placeholder as its label, and the text is cut off.** P1
- Where: `WifiPassphraseCard.tsx:53` (placeholder "New passphrase, or leave blank to generate", truncated to "…or leave").
- Fix: visible label "New passphrase" above the field; placeholder "Leave blank to generate one". The help line under it stays.

**S5.7 Same advice sentence repeated under every roaming suggestion.** P6
- Where: `WifiAdvisor.tsx:185` ("Use 'Apply all suggestions' above…" inside each setting suggestion).
- Fix: keep the sentence once under "Apply all suggestions" (line 139); each suggestion shows only "Suggested setting: …". Also drop the two orphan "Change in Settings" rows in `WifiPage.tsx:58-59` (Settings is in the sidebar) or merge them into one "Related settings" line.

### S6. Device page (branch `fix/ui-device-page`)

**S6.1 "Back up now" does not back up.** P1, P4
- Where: `components/DevicePage.tsx:84` (navigates to the Backups tab). The Backups tab has its own "Back up this device" (`DeviceBackups.tsx:31`).
- Fix: make the header button start the backup (same API call and busy state as "Back up this device"), show a success message with a link "See backups". Keep the Backups tab button.
- Done when: clicking it in demo adds a backup and shows feedback without leaving Overview.

**S6.2 Header is stacked and "Remove" sits next to everyday actions.** P3, P8
- Where: `DevicePage.tsx:76-86`, `.ui-device-header` CSS.
- Problem: at 1440 the icon is above the name, actions are under the meta line, and the tabs touch the buttons. The red "Remove" has the same size as "Run check".
- Fix: one row (icon | name+meta | actions) at ≥1024 px; 16 px gap before the tabs. Move Remove into a "More" menu button (`MoreHorizontal`) in the header, or a "Remove device" card at the bottom of Overview. Keep the existing confirm (`DevicePage.tsx:89-92`). (Typed-name confirm for delete is tracked in the security review, not here.)
- Done when: header fits one row at 1440; Remove is not a top-level button.

**S6.3 Details card uses unstyled `dl`.** P2
- Where: `DevicePage.tsx:116-125`.
- Problem: browser default indentation; labels and values on separate lines; looks unlike every other card.
- Fix: grid two columns (`dt` muted left, `dd` right-aligned) like the subnet card on Addresses; add `.ui-dl` to `ui.css`.

**S6.4 KPI tiles use different words from the pills.** P2
- Where: `DevicePage.tsx:103` (Role tile "Router" / footer "DHCP host") vs the pill "Main router"; the "Last check" tile footer shows the raw status "online".
- Fix: Role tile value "Main router" or "Access point" (same as the pill); Last check footer `statusText[...]` ("Online").

**S6.5 "Checks, last 24" and a one-bar chart.** P1
- Where: `DevicePage.tsx:128`.
- Fix: title "Checks, last 24 hours"; show `BarStrip` only when there are at least 6 checks, else just "1 of 1 passed"; legend inline left, not split to the right.

**S6.6 "Acknowledge a device without Wi-Fi once" is unclear.** P1
- Where: `DevicePage.tsx:131-133`.
- Fix: title "No Wi-Fi on this device?", subtitle "Hide Wi-Fi warnings for a device that has no radios. You can turn them back on." Show the card only for access points with no radios read, or behind a `Disclosure`.

**S6.7 Five "not read" tiles and a hint outside the bay.** P6
- Where: port tiles (`PortTiles.tsx`), `DevicePortsCard.tsx:76`, card subtitle "…shared with Network → Devices and ports".
- Fix: unreadable ports collapse into one tile "+5 not readable"; move "Click an Ethernet port…" into the bay footer; subtitle "What is plugged into each port."

**S6.8 Wiring card takes free text where choices are known.** P8
- Where: `DeviceWiringCard.tsx:39` (Physical ports number, "0 means auto"), `:42` and `:45` (local port free text), `:47` (uplink port).
- Fix: Physical ports = `select` "Auto (readable ports only)", 1-52. Local port = `select` of the device's read port names plus "Other…" which reveals the text box.
- Done when: no "0 means auto" text; a typo in the port name is not possible for read ports.

**S6.9 Bottom link cards repeat the tabs.** P6
- Where: `DevicePage.tsx:141` (Settings, Backups, Firmware cards).
- Fix: remove them; the tabs are 1 cm above.

### S7. Device settings and backups (branch `fix/ui-device-settings-backups`)

Note: the settings editor has open safety work (#434) and Nishant wants to rework it. Keep these items visual only.

**S7.1 "Ready to save?" shows when nothing changed.** P4, P3
- Where: `DeviceSettings.tsx:221`.
- Fix: render the card only when at least one field changed, as a sticky footer: "2 changes · Review changes". When nothing changed, show nothing.

**S7.2 Field labels are UCI names.** P1
- Where: labels come from `cmd/openmanage/settings_schema.go:675` (`section+" protocol"`, also "device", "IPv4 address").
- Fix (frontend only): in `DeviceSettings.tsx` map the leading section name to a friendly name (`lan`→"LAN", `wan`→"Internet (WAN)", `guest`→"Guest") and capitalise the rest: "LAN: how it gets its address". Do not change the API.

**S7.3 Read-only values look like inputs.** P9
- Where: read-only rows (monospace grey box, e.g. "Not on this device").
- Fix: render read-only values as plain muted text without a box; keep monospace only for real config values.

**S7.4 Backups empty state is a broken table.** P13, P2
- Where: `DeviceBackups.tsx:35`.
- Problem: shaded header with an empty column and the message off-centre.
- Fix: when there are no backups, render `EmptyState` (kit) with "No backups yet" and the "Back up this device" button; table only when rows exist.

**S7.5 Device-settings picker shows section tabs with none selected.** P12
- Where: `DevicePickerPage.tsx` (`/settings`, `/backups`), section tabs from `nav.ts:31`.
- Fix: mark "Devices" as the active tab on these pages; status pills use `statusText` ("Online", not "online").

### S8. Firmware pages (branch `fix/ui-firmware-pages`)

Do not touch the typed-name flash confirm.

**S8.1 Stepper says step 1 is done before anything is read.** P4, P13
- Where: `DeviceFirmware.tsx:36` (`state: deviceId ? "done" : "current"`; a device is preselected).
- Fix: step 1 is done only when the inventory is read and a release is chosen; otherwise current.

**S8.2 Three headings say the same thing.** P6, P3
- Where: page subtitle (`Dashboard.tsx:60`), card "Update one device" (`UpgradeJob.tsx:35`), section "Update a device" (`DeviceFirmware.tsx:40`).
- Fix: keep the card with the stepper; remove the "Update a device" heading and move its device select and "Read from device" button into that card; page subtitle one short line.

**S8.3 Empty state far from its button.** P13 (F8)
- Where: "No inventory yet. Read from device…" below the card on `/firmware` and at the bottom of `/firmware/software`.
- Fix: show it inside the card next to the "Read from device" button.

**S8.4 Software tab: literal `\n` in placeholders and grey enabled boxes.** P1, P9
- Where: `DesiredPackageSet.tsx:82-83` (`placeholder={"luci-app-example\\n"}`), `:91` ("on the Updates tab"; the tab is "Firmware updates").
- Fix: placeholders `"luci-app-example"` and `"ppp"`; enabled textareas use the normal input background; text "in Extra packages (Firmware updates)". Replace "Package intent" with "Packages for the next firmware" and drop "Names are validated by the API".

### S9. Network pages (branch `fix/ui-network-pages`)

**S9.1 "Managed switches" and "Switches" list the same switch.** P1, P6
- Where: `NetworkTopology.tsx:175` (title "Managed switches", text says switches recorded by hand, OpenManage never configures them) and `:219` ("Switches").
- Fix: one card "Switches": the list, each row with its AP count and edit/delete; "Add switch" button opens the form (progressive disclosure).

**S9.2 Add-switch form looks filled in and its button is disabled without a reason.** P8, P9
- Where: the add form under `NetworkTopology.tsx:175` (placeholders "192.168.1.20", "0").
- Fix: placeholders start with "e.g."; Ports empty by default; helper text "Enter a name to add" while disabled.

**S9.3 "Read-only" callout repeats the subtitle and is wrong.** P1, P6
- Where: `NetworkTopology.tsx:270`; page subtitle "…Read-only." while the page adds and deletes switches and port notes.
- Fix: remove the callout; subtitle "Ports, VLANs and how your devices connect. OpenManage never configures a switch."

**S9.4 VLAN plan form: "(optional)" on its own line under every label; expert fields up front.** P14, P6
- Where: `NetworkPlan.tsx:288-331`.
- Fix: write "(optional)" inline in the label; put DNS, NTP and DHCP servers in a `Disclosure` "Advanced: servers for this VLAN"; remove the second copy of the guest sentence.

### S10. Visible labels and plain words (branch `fix/ui-form-labels`)

**S10.1 Fields with only a placeholder.** P1, P5
- Where (aria-label only, no visible label): `FleetSettings.tsx:78,81,97,98`; `SharedWifiSettings.tsx` (SSID, band, security, passphrase, scope row); `WifiFleetSettings.tsx`; `HomeAssistantSettings.tsx:51-56`; `HomeAssistantPlacement.tsx:49-50`; `DhcpCheck.tsx:70,72,88`; `Ipam.tsx:75` and `:156-157` (From/To); `ChangeSettingPanel.tsx:23`; `BackupSettingsCard.tsx:22`.
- Fix: add a kit `Field({label, help, children})` that renders `<label className="field"><span>label</span>{children}{help}</label>`; wrap each control. Placeholders become examples only ("e.g. Asia/Kolkata").
- Done when: every input/select on `/preferences` (all tabs), `/addresses` (all tabs) has visible text above it.

**S10.2 Settings > General says "fleet" three times.** P6 (F9)
- Where: `AppSettings.tsx:38` ("Fleet defaults" intro card), `:39` ("Fleet time and NTP" section), plus the description inside `FleetSettings`.
- Fix: drop the intro card; keep one section head "Time and NTP for all devices" with one line.

**S10.3 Jargon in labels.** P1
- Where: Settings and Wi-Fi forms: "POSIX TZ string", "802.11w", "sealed", "scope", "Drift from profile".
- Fix: "Time zone (city or UTC offset)"; "Protected management frames (802.11w)"; "stored encrypted"; "Applies to"; "Different from the shared value". Keep the technical term in brackets where people search for it.

### S11. Smaller pages (branch `fix/ui-page-polish`; split if over ~300 lines)

**S11.1 "Yes, use it" looks like plain text; "No thanks" looks like the main button.** P9, P3
- Where: `IpamPoolSuggest.tsx:53`.
- Fix: "Yes, use it" `className="primary"`; "No thanks" ghost; "Why?" link style.

**S11.2 Reservations tab is empty when no router hands out addresses.** P13 (F8)
- Where: `Ipam.tsx:151` (`isAdmin&&routers.length>0&&…`), demo shows only "Find a free address for me".
- Fix: when `routers.length===0` show `EmptyState` "No router is marked as handing out addresses yet" with a button to the Overview "Check my DHCP"; list existing reservations above the finder.

**S11.3 Every address status has the same colour.** P2, P5
- Where: `Ipam.tsx:131` (`.ipam-source`).
- Fix: use `StatusPill`: Reserved ok, DHCP info, Fixed mute, Seen only warn (text stays, so colour is not the only signal).

**S11.4 Checks page wording.** P1
- Where: `MonitoringHistory.tsx:16-21`.
- Fix: "Uptime" → "Passed" (it is the pass rate of recorded checks); "Checks recorded / Newest first" → footer "in history"; subtitle "Every check OpenManage ran, newest first."; Result column uses `StatusPill` with `statusText` ("Online"); remove the device id line ("d1") under the name.

**S11.5 Activity says "demo login device".** P1 (F5)
- Where: `web/src/activity.ts:3-22`, `:28-36`.
- Fix: verbs `login`→"signed in", `logout`→"signed out", `user.create`→"added user", `user.update`→"changed user", `user.disable`→"turned off user"; for `login/logout/auth.*` show no subject; when the subject would be the bare `resource_type`, look up the device name (pass a name map) or drop it. `activityKind`: `login`/`logout` → "people". `activityCategoryLabel("wifi")` → "Wi-Fi".
- Done when: demo Activity reads "demo signed in", "demo added Living room AP"; People chip counts logins; chip says "Wi-Fi".

**S11.6 Guest Wi-Fi buttons and headings.** P2
- Where: `GuestWifiQR.tsx:82` (raw buttons; "Show QR" bordered square, "Send to chat." with a period), `GuestPassKeys.tsx:28` (h3 outside the card padding).
- Fix: kit `Button` for both, label "Send to chat"; pass-key headings inside the card body with normal padding.

**S11.7 People title twice.** P6 (F11)
- Where: People page header + `UsersSection` card "People / Who can sign in…".
- Fix: card without title; actions (Refresh, Add user) move to the page header.

**S11.8 Usage: "Delete data" looks harmless; chart has no scale.** P8, P1
- Where: `Usage.tsx:212-213` (both secondary), `Usage.tsx:111` (SVG chart, no axis labels), `Usage.tsx:221` (legend with ■ and inline colours).
- Fix: "Delete data" `danger` variant (confirm via S3); chart gets start/middle/end hour labels and a max-value label; legend uses kit legend dots (as on Home).

**S11.9 Map details.** P1, P9, P14
- Where: `FloorPlan.tsx:336` ("Clear" with trash icon), room size labels ("19.69 × 13.12 ft"), legend chips, the long paragraph under the map.
- Fix: label "Clear tracked devices"; sizes to 1 decimal; legend items non-interactive styling (no border) except the "Estimated range" toggle; paragraph into a `Disclosure` "How placement works".

### S12. Design-system adoption (branches `refactor/ui-kit-<area>`, one area per PR)

**S12.1 Raw buttons.** P2. 290 `<button>` vs 61 kit `<Button>`. Largest: `FloorPlan.tsx` 19, `ChatDestinations.tsx` 17, `SoftwareSources.tsx` 15, `Ipam.tsx` 14, `WifiSection.tsx`, `FirmwareRollouts.tsx`, `BestPractice.tsx` 12. Replace with `Button` (variant primary/secondary/ghost/danger, `busy`).
**S12.2 Raw tables.** P2. ~35 `<table>` vs 1 `DataTable`. Move list tables to `DataTable` (gives empty state, keyboard rows, scroll wrapper).
**S12.3 `.notice/.error` divs.** P2. ~180 vs 1 `Callout`. Add `tone="error"|"ok"` to `Callout` and use it; errors get `role="alert"`.
**S12.4 Inline styles.** P2. 144 `style={{…}}`, most in `Ipam.tsx` 25, `IpamAuto.tsx` 19, `FloorPlan.tsx`, `Usage.tsx`, `AddApWizard.tsx` 12. Move to classes using tokens.
- Area order: Addresses (Ipam*), Wi-Fi (Wifi*, BestPractice, Roaming*), Firmware (FirmwareRollouts, SoftwareSources, DesiredPackageSet), Settings (ChatDestinations, FleetSettings, HomeAssistant*), Map (FloorPlan, Room*).
- Done when per area: no raw `<button>`/`<table>`/`.notice` and no inline `style` in that area's files; screenshots unchanged or better.

### S13. Shortcuts (branch `feat/ui-shortcuts`, optional)

**S13.1 No keyboard way to search.** P7, P11. `GlobalSearch.tsx`: `/` or Ctrl/Cmd+K focuses search (not while typing in a field); show the hint "/" in the box.
**S13.2 Pickers forget the device.** P11. Firmware, Software and Backups device selects (`DeviceFirmware.tsx:40`, `DeviceBackups.tsx:31`) start at the first device; remember the last choice in `localStorage` (`om_last_device`).

### Checked and fine

Device remove has an in-app confirm; firmware flash keeps the typed name; modals trap focus and close on Escape (`ui/dialog.ts`); `DataTable` rows are keyboard links; settings writes show a preview with automatic undo; dark theme passes contrast except S2.1; no axe `label` violations (labels exist for screen readers; S10 is about visible labels).

### S0. Build-in rules (apply to every slice above)

Source: Nishant's "UI Development Rules for Large, Complex Applications" (2026-11-13). Each slice must meet these in the files it touches. Do not add new third-party UI or icon packages without his approval.

**Design system (rule 1)**
- No new hex colours, px font sizes or z-index numbers in touched code. Use tokens from `theme.css` (for example `styles.css` has literals today: `grep -nE "#[0-9a-f]{6}" web/src/styles.css` lists them for a later token slice, S12.4).
- Reuse `components/ui` (kit `Button`, `Callout`, `DataTable`, `Field`, `ConfirmDialog`) before writing new markup.
- Use the 8 pt spacing scale. No negative margins, no fixed heights on text, no `position:absolute` outside overlays, badges and tooltips.
- Mobile first with `rem`, `%`, `dvh`. Reusable widgets (KPI tiles, cards, tables) use container queries, not only the viewport (feeds S1).

**Component size and structure (rule 2)**
- Keep each component under 150-200 lines. Many files here pack several statements per line, so also treat a file over ~12 KB as over the limit (`wc -c`). Files over that today and to split when touched: `NetworkPlan.tsx` 526, `FloorPlan.tsx` 374, `Usage.tsx` 266, `DeviceSettings.tsx` 244, `FirmwareRollouts.tsx` 246, `NetworkTopologyGraph.tsx` 254, `NetworkTopology.tsx` 274, `Ipam.tsx` 181 (near limit), `DevicePage.tsx` 150 (ok).
- Split presentational views from containers and hooks (API calls live in hooks such as `useDeviceRoute` pattern).
- Co-locate by feature only for new code. Do not move existing files in a UI slice.
- Props typed explicitly. No `any`. No spreading unvalidated `...rest` onto DOM nodes (check `kit.tsx` `Button` and `Field`).

**State (rule 3)**
- Replace overlapping booleans with a discriminated union in touched flows. Examples: `ActivityWindow` (`open`, `failed`, `running`), `DeviceSettings` apply/confirm flow, `WifiPassphraseCard`, `IpamPoolSuggest` (`busy`, `needsAck`, `record`). Use `IDLE | LOADING | SUCCESS | ERROR`.
- Server data stays in components or hooks, not a global store. (The app has no global store today; keep it that way.)
- Shareable UI state goes in the URL. Already done for Addresses (`?tab=`) and Settings (`?tab=`). Add to Wi-Fi (S5.4), device tabs (already in path), Usage range (`?range=24h`), Activity filter (`?kind=`), Checks range, Map room focus.

**Four UI states on every data view (rule 4)**
- Loading: layout-matched skeleton, not a spinner. Add `Skeleton` to `ui/kit.tsx` (new file-level primitive, no dependency) and use it on Home KPIs, device table, Wi-Fi roaming check, Usage chart.
- Empty: message plus one primary CTA. Covered by S8.3, S11.2, S7.4; check every `DataTable` `empty` prop.
- Error: human message plus a Retry button, inside an error boundary per widget. New `WidgetBoundary` (class component with `componentDidCatch`) in `components/ui/`; wrap each card in `Home`, `DevicePage` sections, `WifiPage` sections, `Usage`, `FloorPlan`. Today one thrown error blanks the whole page. Check: `grep -rn ErrorBoundary web/src` returns nothing.
- Populated: `line-clamp`/ellipsis on long names (device names, SSIDs, client names), avatar fallback when there is no initial, paginate or virtualise lists over 100 rows (Activity, Addresses, Clients, Checks history).
- Optimistic feedback on every mutation: disable and show `busy` on the button (kit `Button` already has `busy`; the raw buttons in S12.1 do not).
- Destructive actions: in-app confirm only (S3).

**Accessibility (rule 5)**
- No `onClick` on `div`/`span`. Known: `kit.tsx:144` (`tr` with `role="link"`, keyboard handled, acceptable for now; prefer a real link in the first cell), `Ipam.tsx:128` and `:133` (fix in S2.4). Run `grep -rn "<div[^>]*onClick\|<span[^>]*onClick" web/src` before each PR.
- Contrast: 4.5:1 text, 3:1 large text and interactive borders. Borders on inputs and chips must pass 3:1 (check `--line` against `--surface` in `theme.css`; add to S2).
- `:focus-visible` on every interactive element. Check `theme.css` for `:focus-visible` coverage on `.ui-chip`, `.ui-tabs button`, `.ui-table-wrap tr`.
- Modals and drawers trap focus and restore it (`ui/dialog.ts` does this; use it for `ConfirmDialog`, `GlobalSearch` and the mobile "More" sheet, S1.2).
- `aria-label` on every icon-only button. Check `grep -rn "<button[^>]*>\s*<[A-Z][a-zA-Z]* size" web/src` for icon-only buttons without `aria-label`; fix in the slice that touches the file.

**Workflow (rule 6)**
- Spec before code for any new view or multi-component feature: write a short component tree, state union and edge-case list in the PR body. S5.1 (Networks tab), S6.2 (header), S11.5 (Activity) need this.
- No new dependencies. Use lucide-react and existing utilities only.
- Before each PR: `cd web && npx tsc -b` (type check), `npm run build`, lint if configured (none today: say so in the PR), no unused imports, no `console.log`, no `TODO` left in touched lines. Use `grep -rn "console.log\|TODO" web/src` to confirm.
- Component tests: the web app has no test runner today. Add one only with Nishant's approval (it is a new dependency). Until then the PR states that the check is manual, with before/after screenshots.

**Done when (whole rules slice)**
- Each touched file meets rules 1-6 above, or the PR lists the exception with a reason.
- The grep checks in this section return nothing new.

### S0-HOWTO. Step-by-step for Sonnet or DeepSeek (read before any slice)

Use this for every slice. Do the steps in order. If a step says STOP, stop and report.

#### Per-PR checklist (copy into the PR body)
1. `git fetch origin && git checkout -b <branch> origin/main`. Branch name is the function, no "claude" (for example `fix/ui-contrast-keyboard`).
2. Open only the files named in the slice. Do not refactor other files.
3. Make the change in the smallest form that meets done-when.
4. Run: `cd web && npm ci && npx tsc -b && npm run build`. STOP if either fails and fix it first.
5. Run the grep checks listed in the slice and in S0. Each must return what the slice says.
6. Run `VITE_DEMO=1 npm run dev` in `web/`. Take before and after screenshots at 1440x900 and 390x844 (deviceScaleFactor 2). Attach them to the PR.
7. Update the plan.md 6b line for this slice (add `✓ S<n>` text).
8. PR body: summary, slice id, done-when result, screenshots, "no new dependencies", "manual check: keyboard and screen reader on touched controls".
9. Open a draft PR, then mark it ready (CI and review start on ready). Wait until every run on the final head commit is green. Do not merge; Nishant OKs every code PR.

#### Primitive signatures (add these to `web/src/components/ui/` only if a slice needs them)

`Skeleton` (file `ui/kit.tsx`, export):
```tsx
export function Skeleton({ rows = 3, label = "Loading" }: { rows?: number; label?: string }) {
  return <div className="ui-skeleton" role="status" aria-label={label}>
    {Array.from({ length: rows }, (_, i) => <span key={i} className="ui-skeleton-bar" />)}
  </div>;
}
```
CSS (add to `ui/ui.css`): `.ui-skeleton{display:grid;gap:8px}` and `.ui-skeleton-bar{display:block;height:1rem;border-radius:8px;background:var(--surface-2);animation:ui-pulse 1.2s ease-in-out infinite}`; `@keyframes ui-pulse{50%{opacity:.5}}`; wrap in `@media (prefers-reduced-motion: reduce){.ui-skeleton-bar{animation:none}}`. No new tokens; `--surface-2` already exists.

`Field` (file `ui/kit.tsx`, export):
```tsx
export function Field({ label, help, children }: { label: ReactNode; help?: ReactNode; children: ReactNode }) {
  return <label className="ui-field">
    <span className="ui-field-label">{label}</span>
    {children}
    {help && <span className="ui-field-help">{help}</span>}
  </label>;
}
```
Use it in S10.1. Placeholders become examples only. Do not put `aria-label` on a control that already has a visible `Field` label.

`WidgetBoundary` (new file `ui/WidgetBoundary.tsx`):
```tsx
import { Component } from "react";
import type { ReactNode } from "react";

export class WidgetBoundary extends Component<{ name: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch(error: unknown) { console.error(this.props.name, error); }
  render() {
    if (!this.state.failed) return this.props.children;
    return <div className="ui-card-body" role="alert">
      <p>{this.props.name} could not load.</p>
      <button type="button" className="ui-btn ui-btn-secondary" onClick={() => this.setState({ failed: false })}>Retry</button>
    </div>;
  }
}
```
`console.error` in `componentDidCatch` is the one allowed console call (rule 6 bans `console.log`, not error reporting from a boundary). Each boundary resets on Retry; if the child throws again it shows the error again. Wrap each card body in S0 rule 4 (Home, WifiPage sections, Usage, FloorPlan, DevicePage sections).

`ConfirmDialog` (S3.1): use `Modal` and `useDialog` from `ui/kit.tsx` and `ui/dialog.ts`. Props: `{ title: string; body: ReactNode; confirmLabel: string; danger?: boolean; onConfirm: () => void; onCancel: () => void }`. Cancel button is the first focusable element. Confirm button text is the action name.

#### Worked example: S2.1 (avatar contrast)
Problem: `.ui-avatar` text `--pink` (#ee46bc) on `--pink-soft` (#fdeaf7) = 2.93:1.

1. Open `web/src/theme.css`. In the light block (`:root`, near line 83) add `--pink-ink: #a3157a;` on the line after `--pink:`. In the dark block (`[data-theme="dark"]`, near line 472) add `--pink-ink: #f9a8d4;`.
2. Make the same change for `--violet-ink: #5b3fd9;` (light, after `--violet:` near line 77) and `--violet-ink: #c4b5fd;` (dark). Use `--indigo-ink: #4338ca;` / `#a5b4fc` for `--indigo` the same way.
3. Open `web/src/components/ui/ui.css` line 252. Change `.ui-avatar` `color:var(--pink)` to `color:var(--pink-ink)`. Keep `background:var(--pink-soft)`.
4. Add `--primary-text: #2f4be0;` (light, after `--primary-soft:` near line 71) and `--primary-text: #8fb0ff;` (dark). Do not reuse `--primary-ink`: it is white button text. Open `web/src/styles.css` lines 577-579 and `web/src/components/ui/ui.css:103` (`.ui-feed-avatar`). Change `color:var(--primary)` to `var(--primary-text)`, `var(--indigo)` to `var(--indigo-ink)`, `var(--violet)` to `var(--violet-ink)`. Lines 580-581 (teal, warn) pass today; leave them. The rgba backgrounds stay (they are existing literals; S12.4 tokenizes them later).
5. Open `web/src/theme.css` line 1521 (`.account-btn .avatar`) and set its `color` to `var(--primary-text)`.
6. Light values above were checked against their soft backgrounds: pink-ink 6.2:1, violet-ink 5.8:1, indigo-ink 6.9:1, primary-text 5.8:1. Check: `cd web && npm run build`. Then run axe in the browser on `/`, `/people`, `/activity` in light and dark (Playwright + axe-core). Expected: no `color-contrast` violations on `.avatar`, `.ui-avatar`, `.ui-feed-avatar`.
7. Done when the axe check above is clean and the screenshots show no visual change except slightly darker initials.

If a value above fails the 4.5:1 check on its soft background, use a darker value and re-run axe. Do not change backgrounds to pass.

#### Rules for weaker models
- Do not invent tokens. Only add a token when a slice names it, and add it to both light and dark blocks.
- Do not change behaviour in a styling slice. If a slice needs a behaviour change, STOP and report.
- Do not add a dependency. If one seems needed, STOP and report.
- One slice per PR. Do not fix other things you notice; list them in the PR body under "Noticed, not changed".

### S14. Device ports: professional redesign (supersedes S6.7; branches `refactor/ports-split`, then `fix/ports-tiles`, then `fix/ports-note-editor`)

Scope: the "Ports" card on `/devices/<id>` (`DevicePortsCard.tsx`) and the same bay on `/usage` (`Usage.tsx`). Both use `PortsGrid` in `PortTiles.tsx`. One design, used in both places.

#### What is wrong today (file:line, 7ee8c6a)
1. **Looks like a skeuomorphic toy.** Each port is a gradient box with an inset highlight and a drop shadow (`styles.css:600-606` light, `:614-619` dark), plus a glowing LED dot (`styles.css:512-515`). The rest of the app is flat cards. (Superseded by S14a: keep a token-built LED glow; drop the hard-coded gradients and shadow stack.)
2. **Hard-coded colours.** rgba and hex literals in `styles.css:500-502`, `:600-619` (for example `#c7b4f1`, `rgba(34,211,238,.35)`, `#263a53`). These break rule 1 (tokens only) and do not follow the theme.
3. **Tiny and low-contrast text.** The port type label (`small`) is 9 px uppercase (`styles.css:504`), below the 11 px floor used elsewhere. The traffic/client line is cyan 10 px (`:552`, fails 4.5:1 on the light tile). The port number badge is 8.5 px (`:508`).
4. **Horizontal scroller hides ports.** `.usage-ports` is `flex-wrap:nowrap; overflow-x:auto` (`styles.css:497`). On a laptop, ports past the fold are invisible with no cue. Phones scroll sideways inside the card.
5. **Four different things in one tile, no hierarchy.** Number badge, icon, type label, name in `em`, and sub line all compete at similar weight (`PortTiles.tsx:36-58`). A reader cannot tell what the port is, what is plugged in, and whether it is live.
6. **Placeholder tiles are dashed boxes that say "not read".** `PortsGrid` lines 175-179. Twelve of them can appear. They look broken, not like information.
7. **Names are cryptic.** `lan1`, `eth1`, `br-lan`, "live · auto", "2 of 8 ports readable". No legend. Jargon.
8. **Edit is hidden.** The only way to name a port is to click a tile that does not look clickable (`usage-port.editable` has only a hover border). The note editor (`DevicePortsCard.tsx:77-84`) has a placeholder-only input and a loose layout.
9. **Duplicate code paths.** Radios are drawn with the same `PortTile` but a different row class; the uplink tile has its own component (`UplinkTile`, `PortTiles.tsx:72-81`). Two components render nearly the same markup.
10. **Header noise.** "Radios and ports" plus a badge "3 live · 8 total" repeats the card title and the footer "2 of 8 ports readable". Three ways to say one thing.

#### Target design (what to build)
A single **Port grid** of cards, one per physical port or radio, in a responsive CSS grid. No horizontal scroll. Each card shows, in this order:
- Row 1: port label (`LAN 1`, `WAN`, `Uplink`, `2.4 GHz`, `5 GHz`) as text, plus a status dot with text (`Connected`, `No link`, `Not read`). Colour is never the only signal (rule 5).
- Row 2: what is plugged in, as the main line (the port note if set, else the connected device name, else "Nothing connected"). Font 14 px, weight 600. Truncate with `text-overflow: ellipsis` and a `title` attribute with the full text.
- Row 3: one muted line: client count and traffic (`2 clients · 1.2 GB today`), 12 px, `--muted`. Never cyan.
- Icon: lucide `EthernetPort` for Ethernet, `Cable` for WAN/uplink, `Wifi` for radios. 18 px, `--muted`.
- Editable (admins, Ethernet ports only): the whole card is a `<button>` with an accessible name `Edit note for LAN 1`, a visible pencil icon (`Pencil`, 14 px) top right, and a visible focus ring.

Radios: same card, no edit, row 2 is the SSID, row 3 is clients on that band.

Placeholders: **drop the "not read" tiles.** Replace with one line under the grid: "3 more ports are not readable by OpenManage." (Count from `port_count - readable`.) Nothing dashed.

Header: card title "Ports". Subtitle one line: "What is plugged into each port. Click a port to name it." (admins) or "What is plugged into each port." (others). Remove the "Radios and ports" bay head and the "N live · auto" badge. Footer link "Open Network ports" stays at the bottom right.

Legend: one line under the grid, 12 px, muted: status dots (Connected, No link) and "Click a port to name it".

Editor: when a card is clicked, a `Modal` (kit, `useDialog` for focus) with:
- Title "Name this port"; subtitle the port id (`lan1`) in `<code>`.
- A visible `Field` label "What is plugged into this port?", placeholder "e.g. Living room TV", `maxLength={80}`, help text "Shown on the port card. Nothing is sent to the device."
- Buttons: "Save note" (primary, `busy` while saving), "Cancel" (ghost). Enter saves, Escape cancels, focus returns to the card.
- Empty text saves as "remove note" with label "Remove note" when a note exists.

#### Component split (rule 2: each file under 150-200 lines)
- `web/src/components/ports/PortCard.tsx` (new): presentational. Props: `{ label: string; kind: "ethernet" | "wan" | "uplink" | "radio"; status: "connected" | "nolink" | "unread"; live: boolean; title: string; meta: string; onEdit?: () => void }` (final shape; S14a adds `kind` and `live`, and `kind` picks the icon). Renders a `<div>` or `<button>` (when `onEdit`). No data logic.
- `web/src/components/ports/PortGrid.tsx` (new): takes `rows: UsageInterface[]`, `onEdit?`. Maps rows to `PortCard` props using the existing helpers (`physicalPorts`, `wifiParts`, `portNumber`, `bytesText`, `portTileCount` from `PortTiles.tsx`). Also renders the "N more not readable" line.
- `web/src/components/ports/PortNoteDialog.tsx` (new): the editor. Props `{ port: string; initial: string; busy: boolean; error?: string; onSave(text: string): void; onCancel(): void }`. Keeps its own text state.
- `web/src/components/ports/portState.ts` (new): the editor state union:
  ```ts
  export type PortEdit =
    | { phase: "idle" }
    | { phase: "editing"; port: string; text: string }
    | { phase: "saving"; port: string; text: string }
    | { phase: "error"; port: string; text: string; message: string };
  ```
  Use it in `DevicePortsCard.tsx` in place of `editing`, `busy`, `error`. This removes the overlapping booleans (rule 3).
- `PortTiles.tsx`: delete `PortTile`, `UplinkTile` and `PortsGrid` after the new files are used by both callers. Keep the exported helpers (`portNumber`, `wifiParts`, `physicalPorts`, `portTileCount`, `portGridColumns`) because `Usage.tsx` uses them. Check with `grep -rn "PortTiles" web/src`.
- `DevicePortsCard.tsx` (currently 87 lines): switch to `PortGrid` and `PortNoteDialog`. Keep the fetch.
- `Usage.tsx`: switch its bay to `PortGrid`. Keep its bay wrapper and the "Edit wiring" link.

#### CSS (`web/src/components/ports/ports.css`, imported by `PortGrid.tsx`)
**Do not use this block. S14a replaces it.** Kept only to show the base layout.
Use tokens only. No hex, no rgba, no px font sizes below 11.
```css
.port-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(var(--port-min,148px),1fr));gap:8px}
.port-card{display:grid;gap:4px;align-content:start;min-height:96px;padding:10px 12px;border:1px solid var(--line);border-radius:12px;background:var(--surface);color:var(--text);text-align:left;font:inherit;position:relative}
.port-card[role="button"],button.port-card{cursor:pointer}
.port-card:hover{border-color:var(--primary)}
.port-card:focus-visible{outline:2px solid var(--primary);outline-offset:2px}
.port-card-head{display:flex;align-items:center;gap:6px;font-size:12px;font-weight:600;color:var(--text-soft)}
.port-card-title{font-size:14px;font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.port-card-meta{font-size:12px;color:var(--muted)}
.port-status{display:inline-flex;align-items:center;gap:6px}
.port-status::before{content:"";width:8px;height:8px;border-radius:50%;background:var(--ok)}
.port-status[data-status="nolink"]::before{background:var(--muted)}
.port-status[data-status="unread"]{color:var(--muted)}
.port-status[data-status="unread"]::before{background:transparent;border:1px solid var(--muted)}
.port-edit-icon{position:absolute;top:10px;right:10px;color:var(--muted)}
.port-grid-note{font-size:12px;color:var(--muted);margin-top:8px}
```
`--port-min` is the only variable; set it to `132px` on phones with a container query on the card (`@container (max-width: 420px) { .port-grid { --port-min: 128px; } }`) and `.port-card-title` 13 px there. Remove all `usage-port*`, `usage-led*`, `usage-port-no`, `usage-ports` rules in `styles.css:497-620` once no caller uses them. Check with `grep -rn "usage-port\|usage-led" web/src` first.

Light and dark: nothing is written per theme. The tokens already switch. Do not add `[data-theme="dark"]` port rules.

#### Accessibility
- Every card has text for status (not colour alone).
- Editable card is a real `<button>`; its accessible name includes the port label.
- Dialog uses `Modal` + `useDialog`: focus moves in, Escape closes, focus returns to the card.
- The status dot is `aria-hidden`; the status text is in the DOM.
- Contrast: `--muted` on `--surface` must pass 4.5:1 (check in light and dark; S2.2 covers the token).

#### Done when
- `grep -rn "usage-port\|usage-led\|usage-bay-badge" web/src` returns nothing.
- `grep -nE "#[0-9a-fA-F]{3,6}|rgba\(" web/src/components/ports` returns nothing.
- On `/devices/d1` at 1440 and 390 px: all ports visible without horizontal scroll; no dashed "not read" tiles; one line for unreadable ports.
- Clicking a port card as admin opens "Name this port"; saving updates the card and the same note shows on `/usage` and `/network`.
- As a viewer (`role=viewer`), cards are not buttons and show no pencil icon.
- axe: no violations on `/devices/d1` and `/usage` in light and dark.
- Before and after screenshots at 1440x900 and 390x844 (2x) attached to the PR.
- plan.md 6b updated.

#### Order of PRs
1. `refactor/ports-split`: add `PortCard`, `PortGrid`, `PortNoteDialog`, `portState.ts`; switch `DevicePortsCard` and `Usage` to them; delete old `PortTile`/`UplinkTile`/`PortsGrid`. No visual change target: screenshots should match the old look, so this slice is safe to review on its own.
2. `fix/ports-tiles`: CSS only. Remove gradients and LEDs, add the new card styles, remove the scroller, remove placeholder tiles, change header and footer text.
3. `fix/ports-note-editor`: the dialog and state union behaviour, the viewer rules, and the done-when checks.

### S14a. Look: keep the glowing LEDs, make it polished (amends S14 "Target design" and CSS; supersedes S14 "remove LEDs")

Nishant wants the lit LEDs kept and the bay to feel exciting. S14 said to remove them. This section replaces that. The rule is unchanged: tokens only, no hex, no rgba literal. Glow is built from tokens with `color-mix()`.

#### Visual rules
1. **Live LED.** A 8 px dot with a token glow. Connected = `--ok`; no link = `--muted`; not read = hollow ring. The glow is one `box-shadow` built from the same token.
2. **Surface.** Flat `--surface` card with a 1 px `--line` border. A very light top sheen is allowed through a token gradient: `linear-gradient(180deg, var(--surface), var(--surface-2))`. No inset white highlight and no drop shadow stack.
3. **Accent bar.** 2 px top bar by kind: radio `--violet`, WAN `--cyan`, uplink `--teal` (always shown), Ethernet `--ok` only when connected. Idle Ethernet ports have no bar. Kind wins over status, so a connected radio stays violet.
4. **Typography.** Port label 11 px, weight 600, uppercase, letter-spacing .08em, `--muted` (meets 4.5:1 on `--surface`; check). Title 14 px, weight 600. Meta 12 px `--muted`. No text under 11 px.
5. **Motion.** A slow pulse on the LED only when traffic is flowing (`rx+tx` changed in the last poll). `@keyframes port-pulse { 0%,100% { opacity:1 } 50% { opacity:.55 } }`, 2.4 s, `animation: port-pulse 2.4s ease-in-out infinite`. Wrap in `@media (prefers-reduced-motion: reduce) { .port-led.live { animation: none } }`.
6. **Hover and focus.** Hover lifts the card 1 px (`transform: translateY(-1px)`) and sets border `--primary`. Focus ring as in S14.
7. **Bay.** Put the grid in a panel with `background: var(--surface-2)`, 12 px padding, 1 px `--line` border, 12 px radius. The bay shows a summary strip at the top: "3 connected · 1 no link · 2 not read", each with its LED. This replaces the old badge.

#### CSS replacement (replace the S14 CSS block with this; still tokens only)
```css
.port-bay{display:grid;gap:12px;padding:12px;border:1px solid var(--line);border-radius:12px;background:var(--surface-2)}
.port-summary{display:flex;flex-wrap:wrap;gap:12px;font-size:12px;color:var(--muted)}
.port-summary span{display:inline-flex;align-items:center;gap:6px}
.port-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(var(--port-min,148px),1fr));gap:10px}
.port-card{position:relative;display:grid;gap:4px;align-content:start;min-height:104px;padding:12px;border:1px solid var(--line);border-radius:12px;background:linear-gradient(180deg,var(--surface),var(--surface-2));color:var(--text);text-align:left;font:inherit;overflow:hidden;transition:transform .15s ease,border-color .15s ease}
.port-card::before{content:"";position:absolute;left:0;right:0;top:0;height:2px;background:var(--port-accent,transparent)}
.port-card[data-kind="radio"]{--port-accent:var(--violet)}
.port-card[data-kind="wan"]{--port-accent:var(--cyan)}
.port-card[data-kind="uplink"]{--port-accent:var(--teal)}
.port-card[data-kind="ethernet"][data-status="connected"]{--port-accent:var(--ok)}
button.port-card{cursor:pointer}
button.port-card:hover{transform:translateY(-1px);border-color:var(--primary)}
.port-card:focus-visible{outline:2px solid var(--primary);outline-offset:2px}
.port-card-head{display:flex;align-items:center;gap:8px;font-size:11px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;color:var(--muted)}
.port-card-title{font-size:14px;font-weight:600;color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.port-card-meta{font-size:12px;color:var(--muted)}
.port-led{width:8px;height:8px;border-radius:50%;flex:none;background:var(--muted)}
.port-led.connected{background:var(--ok);box-shadow:0 0 0 3px color-mix(in srgb,var(--ok) 22%,transparent),0 0 10px color-mix(in srgb,var(--ok) 60%,transparent)}
.port-led.nolink{background:var(--muted)}
.port-led.unread{background:transparent;border:1px solid var(--muted)}
.port-led.live{animation:port-pulse 2.4s ease-in-out infinite}
@keyframes port-pulse{0%,100%{opacity:1}50%{opacity:.55}}
@media (prefers-reduced-motion: reduce){.port-led.live{animation:none}button.port-card{transition:none}}
.port-edit-icon{position:absolute;top:10px;right:10px;color:var(--muted)}
.port-grid-note{font-size:12px;color:var(--muted)}
@container (max-width:420px){.port-grid{--port-min:128px}.port-card-title{font-size:13px}}
```
Set `container-type:inline-size` on `.port-bay`. The `color-mix()` call is supported in current Chrome, Firefox and Safari. Add a fallback: if a build target is older, the LED still shows the solid `--ok` background without the glow.

#### Component changes
- `PortCard.tsx` gains `kind: "ethernet" | "wan" | "uplink" | "radio"` and `status: "connected" | "nolink" | "unread"` and `live: boolean`. It renders `<span className="port-led {status} {live && 'live'}">` first, then head, title, meta.
- Data fact: `UsageInterface` has only totals for the window (no time series), the server reads devices every 5 minutes, and `DevicePortsCard.tsx:27` fetches once. So: re-fetch `/api/usage?hours=1` every 5 minutes while the card is mounted and `document.visibilityState==="visible"`; `live` = this port's `rx_bytes+tx_bytes` grew since the previous fetch (keep the previous totals in a `useRef` map by port name). First render: no pulse. Usage page reuses the same rule. Do not poll faster; the server data does not change faster.
- `PortGrid.tsx` renders the summary strip from the same counts.

#### Done when (additions to S14's list)
- `grep -nE "#[0-9a-fA-F]{3,6}|rgba\(" web/src/components/ports` returns nothing (color-mix with tokens is allowed).
- LEDs glow in light and dark. Pulse only when traffic changes. Reduced-motion stops the pulse.
- Summary strip counts match the grid.
- axe clean in light and dark; the LED is not the only status signal (text is present).
- Screenshots at 1440 and 390 attached, plus one dark-mode screenshot.

#### Order (unchanged)
1. `refactor/ports-split` (no visual change).
2. `fix/ports-tiles` (this CSS).
3. `fix/ports-note-editor`.

### S15. Same job, same component (branches `feat/ui-kit-controls`, then one `refactor/ui-controls-<area>` per area)

Nishant: "drop down menus are differently styled in many places." Confirmed. S12 covered buttons, tables, notices and inline styles. This slice covers every other control. The rule: **one job = one kit component = one look, on every page.** No page-level CSS may restyle a kit control.

#### Inventory (7ee8c6a)
| Job | Today | Variants found |
|---|---|---|
| Dropdown (pick one value) | 65 raw `<select>` | 41 use `className="secondary"` (a button class, `theme.css:1414`), 24 have no class. Styled by `theme.css:1103`, `:1402`, `:1414`, `styles.css:287`, plus 14 page overrides: `styles.css:46-47, 132, 158, 167-168, 173, 200, 206, 214, 255, 345, 408, 423, 452, 528`. Screens show at least 4 looks: grey filled (VLAN plan preset, Software source), white bordered (Firmware device), pill (Wi-Fi passphrase network), tiny inline (Map "Usually in"). |
| On/off | 65 raw `type="checkbox"` vs 3 `<Toggle>` | Checkbox for some settings, Toggle for others, "Turn off" buttons for others (Usage tracking). |
| Pick one of a few (segmented) | Usage range `24 hours / 7 days / 30 days` and `Cards / Table` as primary/secondary buttons (`Usage.tsx:13`, `:224`); Map interval `1 min / 5 min / 10 min`; Devices filter uses `Chips` (3 uses). | 3 looks for the same job. |
| Row actions menu | `<details className="ipam-menu">` with inline styles (`Ipam.tsx:133`), account menu (`Dashboard.tsx:110`), icon buttons elsewhere (Network switch edit/delete). | 3 patterns. |
| Text input | raw `<input>` everywhere, sizes set per page (`.port-note-edit input` 30 px, `.wiring-field input`, `.network-plan-form input`, `.ipam-free input`). | Heights 30-40 px vary by page. |
| Search box | `GlobalSearch`, Devices "Search by name", Addresses "Filter addresses" | Different widths, icons and borders (seen on `/devices` and `/addresses`). |
| Status label | `StatusPill` (kit) vs `.ipam-source`, lowercase pills on Checks and device picker, `Differs` pill on roaming | 3 looks. |

#### Kit components to add or finish (`web/src/components/ui/kit.tsx`; split into `ui/controls.tsx` if kit passes 200 lines)
Signatures. Each forwards `id`, `name`, `disabled`, `aria-describedby`; no `...rest` spread.
- `Select<T extends string>({ value, onChange, options, label?, size = "md", disabled })` where `options: { value: T; label: string; disabled?: boolean }[]`. Renders a native `<select className="ui-select ui-select-{size}">` (native keeps keyboard and phone pickers). Custom chevron with lucide `ChevronDown` positioned in a wrapper `span.ui-select-wrap`. If `label` is given it renders inside `Field`.
- `TextInput({ value, onChange, type = "text", size = "md", placeholder, invalid, ... })` → `input.ui-input`. `invalid` sets `aria-invalid` and the error border.
- `SearchInput({ value, onChange, label, placeholder })` → `TextInput` with lucide `Search` icon; one width rule (fills its container, max 320 px on toolbars).
- `Checkbox({ checked, onChange, label, help })` → native checkbox styled with `accent-color: var(--primary)`, label on the right. For list selection and "I understand" acks only.
- `Toggle` (exists, `kit.tsx:55`) → the only control for a setting that is on or off. Shows state text ("On"/"Off").
- `Segmented<T>({ value, onChange, options, label })` → `role="radiogroup"` of buttons with `aria-checked`, arrow keys move. For 2-5 mutually exclusive views or ranges. `Chips` stays for filters with counts.
- `Menu({ label, items, icon })` where `items: { label: string; onSelect: () => void; danger?: boolean; disabled?: boolean }[]`. Button with `aria-haspopup="menu"`, popover `role="menu"`, items `role="menuitem"`, Escape closes, focus returns, arrow keys move, click outside closes. Replaces `<details className="ipam-menu">` and future row menus.
- `StatusPill` (exists) → every status label. Text always Title case from one map in `ui/labels.ts`.

#### Sizes and look (tokens only, in `ui/ui.css`)
- One control height scale: `--ctl-h-sm: 2rem` (32 px), `--ctl-h-md: 2.5rem` (40 px). Select, TextInput, SearchInput, Segmented and Button share it, so a select next to a button lines up.
- One border: 1px `var(--line)`; hover `var(--line-strong)`; focus `outline: 2px solid var(--primary); outline-offset: 2px`; invalid `var(--bad)`; disabled `opacity: .6` plus `cursor: not-allowed`. Same radius `var(--r-ctl)`.
- Background `var(--surface)` for all fields in both themes. No grey-filled fields (they read as disabled).
- Phone: `--ctl-h-md` becomes 44 px under 760 px.

#### Migration order (one PR each; each PR only swaps markup in the listed files and deletes the page CSS it no longer needs)
1. `feat/ui-kit-controls`: add the components and CSS above. Use them on one page (Settings > General) as the reference. Before/after screenshots.
2. `refactor/ui-controls-devices`: DeviceFirmware, DeviceBackups, DeviceSettings, DeviceWiringCard, DevicePortsCard, DevicePickerPage.
3. `refactor/ui-controls-wifi`: WifiPassphraseCard, RoamingProfile, AutoChannel, WifiSection, SharedWifiSettings, WifiFleetSettings, FleetSettings.
4. `refactor/ui-controls-network`: NetworkPlan, NetworkPathTest, NetworkTopology.
5. `refactor/ui-controls-addresses`: Ipam, IpamPlan, IpamAuto, IpamReservations, DhcpCheck (includes the `Menu` swap for `ipam-menu`).
6. `refactor/ui-controls-firmware`: FirmwareRollouts, SoftwareSources, DesiredPackageSet, WifiPackageUpgrade.
7. `refactor/ui-controls-rest`: FloorPlan, RoomCalibration, Usage (range and view become `Segmented`), ChatDestinations, HomeAssistant*, GuestWifiQR, BackupSettingsCard, ChangeSettingPanel, modals.
8. `refactor/ui-controls-cleanup`: delete `select.secondary` rules (`theme.css:1402-1415`) and every page select/input override listed in the inventory.

#### Done when
- `grep -rn "<select" web/src/components | grep -v "ui/"` returns nothing.
- `grep -rn 'type="checkbox"' web/src/components | grep -v "ui/"` returns nothing.
- `grep -rnE "select\{|select,|select " web/src/styles.css web/src/settings.css` returns nothing (only `ui/ui.css` styles selects).
- `grep -rn "ipam-menu\|<details[^>]*menu" web/src` returns nothing.
- A screenshot sheet (one image) with the dropdown from Firmware, Wi-Fi, VLAN plan, Map and Settings side by side shows the same height, border, chevron and font.

#### Rule to keep it consistent later (added to docs/ui.md)
Before using a raw `select`, `input`, `checkbox`, `details` menu or a button group, use the kit control for that job. If the kit has no control for the job, add one to `components/ui` first, then use it. Pages never restyle kit controls.

### S16. Map page: easy to set up, professional to look at (supersedes S11.9; 8 PRs `refactor/map-split`, then `fix/map-*`, `feat/map-*`)

Nishant: "It should be easy to design, and look professional, modern and top quality with little effort from user."

Facts to know before building (checked in code, 7ee8c6a):
- One file does everything: `web/src/components/FloorPlan.tsx`, 47 KB, 374 dense lines (view, editor, drag logic, image crop, tracking settings, device list).
- Data: `FloorPlan = { rooms: {id,name,x,y,w,h}[]; placements: {device_id,x,y}[]; image? }` (`web/src/types.ts:30-34`). Positions are **metres**; the UI converts to feet (`FloorPlan.tsx:18`, `FT=0.3048`). Rooms must not overlap (server check `cmd/openmanage/floor_plan.go:45`). Saved with `PUT /api/floor-plan` (`floor_plan.go:129`).
- Tabs: Map, Edit rooms and access points, Room calibration (`FloorPlan.tsx:269`).
- Everything below is frontend only unless it says **BACKEND (STOP and ask Nishant)**.

#### What is wrong today
1. **Hard to draw.** Rooms are created by "Add room" (fixed 12 ft box) and sized in a table of numbers with decimals ("19.69"). No draw-by-drag, no templates, no undo, no keyboard. The Save button sits at the top, far from the work, and nothing warns about unsaved changes.
2. **Looks flat and noisy.** All rooms are the same purple. A purple range wash covers the whole plan and makes rooms look different shades. Room names are 10 px caps in a corner. Device dots are 4 px green specks. AP labels overlap dots. Sizes show as "19.69 × 13.12 ft".
3. **Settings mixed into the map.** Tracking on/off, poll interval and roam history sit in the map toolbar next to the legend, and the legend chips look like buttons.
4. **Long text.** A 4-line paragraph under the map explains placement.
5. **Side panel is a form.** Every device row has an always-open name input, a room select and a "Hide from map" button.
6. **Calibration is a separate form page** with truncated selects ("Device in your hand…").
7. **Phone:** the map is 340 px wide, toolbar wraps, editing is impossible, the device list is a long form.
8. **Feet only.** No metres.

#### Target experience
**First visit (no rooms):** a full-width `EmptyState` card: "Set up your map in 2 minutes" with one primary button "Set up map". It opens the **Setup wizard**:
- Step 1, "How do you want to start?" Three big option cards: "Pick a layout" (templates), "Upload a floor plan picture", "Start empty".
- Step 2 (layout): template cards with a small preview: Studio, 1 bedroom, 2 bedrooms, 3 bedrooms, Office floor. Each creates named, non-overlapping rooms with typical sizes (see table below). Then "Your home is about [ 80 ] m² / ft²" one number field scales all rooms together.
- Step 3, "Where are your access points?" A tray lists every access point and router. Auto-suggest: if a device name contains a room name ("Living room AP"), place it in the middle of that room and tick it. The user drags any others onto a room. "Skip" is allowed.
- Step 4, "Done": "Your map is ready. Devices appear as they connect." Buttons "View map" (primary) and "Fine-tune rooms".
- Every step has Back. Nothing is saved until "Finish"; then one `PUT /api/floor-plan`.

Templates (metres; frontend constant `floorplan/templates.ts`):
| Template | Rooms (w × h) |
|---|---|
| Studio | Living area 6×5, Kitchen 3×3, Bathroom 2.5×2 |
| 1 bedroom | Living room 5×4, Kitchen 3×3, Bedroom 4×3.5, Bathroom 2.5×2 |
| 2 bedrooms | Living room 5×4, Kitchen 3×3, Bedroom 1 4×3.5, Bedroom 2 3.5×3, Bathroom 2.5×2 |
| 3 bedrooms | 2 bedrooms + Bedroom 3 3.5×3, Bathroom 2 2.5×2 |
| Office floor | Open office 10×6, Meeting room 4×3, Kitchen 3×3 |
Lay rooms out in rows left to right with no gaps and no overlaps; check with the same overlap rule as the server.

**Map view (everyone):**
- Layout ≥1024 px: canvas left (flex 1), side panel right 340 px. Below 1024: panel below the canvas.
- Canvas: subtle dotted grid (token `--line`), rooms with soft per-room tints, AP markers, client clusters, scale bar, zoom (+ / − / Fit) buttons bottom-right, pan by drag, zoom by wheel or pinch.
- Toolbar above the canvas, one row: legend (static, not buttons), "Show coverage" `Toggle`, gear `Menu` "Tracking settings" (opens a popover with the tracking Toggle, interval `Segmented` 1/5/10 min, history `Select`). Admin also sees "Edit map" (secondary button).
- Side panel tabs (`Tabs`, in URL `?panel=`): "Devices" and "Roaming".
  - Devices: one compact row per device: icon by type, name, room, signal bars, "now / 5 min ago". Click a row: highlight the device on the map. Row `Menu`: Rename, Set usual room, Hide from map. No always-open inputs.
  - Roaming: the existing roaming history list.
- "How placement works" is a `Disclosure` under the canvas, closed by default.
- Error/info messages (AP unreachable, no usteer) are one `Callout` each at the top of the side panel.

**Edit mode (admin):** "Edit map" swaps the toolbar to the editor toolbar and shows an inspector panel in place of the side panel.
- Editor toolbar (left to right): Select (V), Draw room (R), Add access point (opens the tray), Picture (upload, crop, scale, remove), Undo (Ctrl+Z), Redo (Ctrl+Shift+Z), Units m/ft `Segmented`, then right side: "Done" (primary).
- Draw room: drag a rectangle on empty space. While dragging show live size ("4.2 × 3.5 m") next to the cursor. Snap edges to other rooms within 0.25 m and show a 1 px `--primary` guide line. If the new room would overlap, show it red and do not create it.
- Select a room: 8 resize handles, drag to move, arrow keys nudge 0.1 m (Shift: 1 m), Delete removes (with Undo, no confirm). Double-click the name to rename in place.
- Inspector (right): for a room: Name (`TextInput`), Width and Height (`TextInput` number, 1 decimal, in chosen unit), Area (read-only, "14.7 m²"), Delete room (danger, ghost). For an AP: name (read-only), room it is in, "Remove from map". Nothing selected: plan size, picture controls, "Start over with a template" (opens wizard; confirm because it replaces rooms).
- Saving: **autosave** 800 ms after the last change with `PUT /api/floor-plan`. Show status text in the toolbar: "Saving…", "All changes saved", or "Could not save · Retry". Undo works across autosaves (history kept in memory, max 50 steps). Remove the old top "Save" button.
- Leaving edit mode or the page while a save is pending: wait for it; if it failed, ask with `ConfirmDialog` ("Leave without saving?").

**Calibration:** remove the separate tab. In Map view, a room's context `Menu` (right-click or the room's "…" button on hover) has "Calibrate this room". It opens a dialog:
- Step 1 "Which phone are you holding?" `Select`, preselected to the tracked device whose signal changed most in the last 2 minutes.
- Step 2 "Stand somewhere in {room}. Press Capture. Then move and repeat." Big "Capture" button, 3 progress dots, each capture shows "Captured ✓".
- Done: "{room} is calibrated." Rooms show a small check badge when calibrated; the "Devices" tab header shows "2 of 3 rooms calibrated" with a link to start the next one.
- Reuse the existing calibration API calls from `RoomCalibration.tsx`.

**Phone (<760 px):** view only. Canvas full width with pinch zoom and pan. Devices panel becomes a bottom sheet with a handle ("5 devices ↑"). "Edit map" shows a `Callout`: "Editing works best on a larger screen." with a "Edit anyway" link.

#### Visual spec (tokens only; CSS in `floorplan/floorplan.css`)
- Room tints: cycle these existing token pairs by room index (pick the next unused one for a new room): `--primary-soft`/`--primary`, `--violet-soft`/`--violet`, `--teal-soft`/`--teal`, `--orange-soft`/`--orange`, `--pink-soft`/`--pink`, `--cyan-soft`/`--cyan`. Fill = the soft token; border 1.5 px of the strong token at 60% via `color-mix(in srgb, var(--violet) 60%, transparent)`. Replace the single `--fp-room-fill`/`--fp-room-stroke` use; keep `--fp-room-name` for the label colour. Corner radius 6 px (`rx="6"` in SVG, scaled).
- Room label: centred, name 13 px 600 `--text`, below it area 11 px `--muted` ("14.7 m²"). Hide the area if the room is smaller than 90 px wide on screen; hide the name if smaller than 50 px and show it on hover.
- Sizes and areas: 1 decimal, in the chosen unit. Units default from the browser locale (`en-US` → ft, others → m), saved in `localStorage` `om_units`.
- AP marker: 28 px circle `--surface` with 2 px `--violet` ring and lucide `Wifi` 14 px inside; online adds the same token glow as port LEDs (S14a); offline uses `--muted` ring and no glow. Label pill under it: 12 px, `--surface` background, 1 px `--line`, never overlapping another label (move labels down by 14 px steps until clear).
- Clients: 10 px dots coloured by status (connected `--ok`, seen in 24 h `--muted` ring). More than 3 in one spot: one cluster bubble with the count; hover/click lists them. Hover a dot: small card with name, AP, signal, last seen.
- Coverage: off by default. When on, draw each AP's estimated range as a soft radial gradient from `--violet` at 18% to transparent, clipped to the plan. Never tint rooms.
- Selected item: 2 px `--primary` outline plus handles. Hover: border to strong token.
- Motion: 150 ms ease for hover and selection; respect `prefers-reduced-motion`.

#### Component split (rule 2; each file under 200 lines)
Folder `web/src/components/floorplan/`:
- `MapPage.tsx` container: loads plan, clients, settings; owns mode (`view | edit | wizard`) as one union.
- `usePlan.ts`: load, autosave (debounced), undo/redo stack, status union `idle | saving | saved | error`.
- `usePanZoom.ts`: pan and zoom state, wheel and pinch handlers, fit-to-plan.
- `useDragEdit.ts`: pointer logic for draw, move, resize, snap guides (move from `FloorPlan.tsx:191-208`).
- `geometry.ts`: `snapToWall`, `placeDots`, `inRoom`, overlap check, unit conversion (move the existing exports; keep names so imports still work via a re-export in `FloorPlan.tsx` until callers move).
- `PlanCanvas.tsx` (SVG root), `RoomShape.tsx`, `ApMarker.tsx`, `ClientLayer.tsx` (dots and clusters), `CoverageLayer.tsx`, `ScaleBar.tsx`, `ZoomControls.tsx`.
- `MapToolbar.tsx`, `EditorToolbar.tsx`, `Inspector.tsx`, `DevicesPanel.tsx`, `RoamingPanel.tsx`, `TrackingSettings.tsx`.
- `SetupWizard.tsx`, `templates.ts`, `CalibrateDialog.tsx`, `PictureControls.tsx` (upload, crop, scale; move from `FloorPlan.tsx:209-221`).
- `FloorPlan.tsx` ends as a 5-line wrapper rendering `MapPage` (old imports keep working), then is deleted in the last PR.

#### PR order (one PR each; screenshots 1440/390 light+dark; element checklist in the body)
1. `refactor/map-split`: move code into the files above. **No visual or behaviour change.** Done when screenshots match and `FloorPlan.tsx` is a wrapper.
2. `fix/map-visuals`: room tints, labels, areas, units toggle and rounding, AP markers with glow, client dots and clusters, coverage off by default and never tinting rooms, legend static.
3. `fix/map-view-layout`: toolbar with Tracking settings menu, side panel tabs, compact device rows with row `Menu`, placement `Disclosure`, callouts.
4. `feat/map-pan-zoom`: zoom buttons, wheel, pinch, pan, Fit.
5. `feat/map-editor`: edit mode, draw-by-drag, handles, snapping guides, inspector, keyboard, undo/redo, autosave with status, leave guard. Remove the old Edit tab and rooms table.
6. `feat/map-setup-wizard`: empty state, wizard, templates, AP auto-suggest by name.
7. `feat/map-calibrate-dialog`: room menu entry, dialog, badges; remove the Calibration tab. Old URL `?tab=calibration` opens the map with the first uncalibrated room's dialog.
8. `fix/map-phone`: view-only phone layout, bottom sheet, edit callout.

#### Done when (whole S16)
- A new user goes from empty map to a named, placed map in under 2 minutes with only clicks (wizard), measured in the demo with a stopwatch; record it in PR 6.
- No numeric table is needed to draw rooms; Undo restores any edit.
- No "Save" button; status shows "All changes saved" after edits; a failed save shows Retry.
- Sizes show 1 decimal in m or ft; switching units changes every label at once.
- Rooms never overlap (red preview blocks it).
- axe clean on `/floor-plan` view, edit and wizard; keyboard can select, move, resize (arrow keys), rename and delete a room.
- `grep -rn "FloorPlan.tsx" web/src` shows only the wrapper import until PR 8 removes it; every new file under 200 lines.
- 390 px: no sideways page scroll; pinch zoom works in Playwright touch emulation.

#### Later (BACKEND, STOP and ask Nishant first)
- **Floors** (Ground / First): needs a `floor` field on rooms and placements and a migration. Demo data already has "Upstairs AP", so this is likely wanted.
- **L-shaped rooms**: needs polygon rooms in the API and the overlap check.
- **Per-room colour saved on the server**: today colour is derived from the room order, which is stable enough.

### S16a. Map motion: animated flair (adds to S16; build in PR `feat/map-motion` after S16 PR 4 pan-zoom)

Nishant: "add some animated flair in Map, e.g. clicking on a room name zooms into it smoothly." Motion must feel smooth and purposeful, never slow or noisy. No new dependency: use CSS transitions, the Web Animations API and `requestAnimationFrame`.

#### Global motion rules
- Durations: micro 150 ms (hover, press), standard 300 ms (fade, slide), camera 600 ms (zoom/pan).
- Easing tokens (add to `theme.css`, light and dark share them): `--ease-out: cubic-bezier(.2,.8,.2,1)`, `--ease-in-out: cubic-bezier(.65,0,.35,1)`, `--dur-micro: 150ms`, `--dur-std: 300ms`, `--dur-camera: 600ms`.
- Animate only `transform` and `opacity` (and the SVG `viewBox` via JS for the camera). Never animate width, height, top or left.
- `prefers-reduced-motion: reduce`: every animation below becomes instant (camera jumps, fades are 0 ms, pulses stop). Check it in every PR.
- A new user action cancels a running animation and starts from the current position (no queueing, no jump back).
- 60 fps target: no layout reads inside the animation loop.

#### 1. Zoom to room (the main ask)
- Trigger: click a room's name label, double-click inside a room, click a room in the side panel, or press Enter on a focused room. In edit mode, single click selects (no zoom); double-click still zooms.
- Camera: animate the SVG `viewBox` from current to the room's bounds plus 15% padding, keeping the aspect ratio, in `--dur-camera` with `--ease-in-out`. Implement in `usePanZoom.ts` as `flyTo(bounds)` using `requestAnimationFrame` and linear interpolation of x, y, width, height on the eased progress.
- Focus state while zoomed: other rooms fade to 35% opacity in `--dur-std`; the room's border goes to 2 px of its strong token; a breadcrumb chip appears top-left over the canvas: "← Whole home · Living room" (button returns, also Escape).
- Room detail card slides in from the side panel edge (translateX 16 px → 0, opacity 0 → 1, `--dur-std`, `--ease-out`): room name, area, access points in it, devices now in it (with dots), "Calibrate this room".
- URL: `?room=<id>` while zoomed, so Back zooms out (camera animates back) and links can open a room.
- "Fit" button and Escape: fly back to the whole plan with the same animation.

#### 2. Other tasteful touches (each small, all optional to disable with reduced motion)
- **Page load:** rooms fade and rise in (opacity 0 → 1, translateY 6 px → 0), staggered 40 ms per room, max 8 staggered (rest appear with the 8th). AP markers pop in after rooms (scale .6 → 1, 250 ms, `--ease-out`).
- **AP glow:** online AP rings breathe (the S14a LED pulse, 2.4 s) only when they carried traffic since the last poll.
- **Client movement:** when a poll moves a device to another room, its dot glides to the new spot in 800 ms `--ease-in-out` and leaves a short fading trail (a line from old to new, opacity .4 → 0 over 1.2 s). One-off roams also flash the receiving AP ring once.
- **New device:** a ripple ring expands from the dot once (scale 1 → 2.5, opacity .5 → 0, 700 ms).
- **Hover:** room tint deepens slightly (fill-opacity +8%) and border goes to strong token, `--dur-micro`. Hover a device row in the side panel: its dot grows to 14 px and its room highlights.
- **Clusters:** clicking a cluster bubble flies the camera to that spot and the bubble splits into its dots (each dot translates from the bubble centre to its place, 300 ms, `--ease-out`).
- **Coverage toggle:** coverage circles grow from the AP (scale 0 → 1, opacity 0 → 1, 500 ms) when turned on; reverse when off.
- **Edit mode:** entering edit mode slides the editor toolbar down (translateY -8 px → 0) and the inspector in from the right; snap guides fade in 100 ms; a newly drawn room settles with a tiny scale (1.02 → 1, 150 ms). Undo/redo animate the changed room to its old box in 200 ms.
- **Wizard:** steps slide horizontally (next: from right, back: from left), 300 ms; the template preview rooms build up with the same staggered fade as page load; the finish step plays one subtle confetti-free check animation (check icon stroke draws in 400 ms).
- **Calibration capture:** pressing Capture fills one progress dot with a ring burst (scale 1 → 1.6 fade, 400 ms); the room badge check draws in when the third sample is saved.

#### Not allowed
- Bouncing, spinning, shaking, parallax, or anything looping except the AP breathe and LED pulse.
- Animations longer than 800 ms (except the 1.2 s trail fade).
- Moving content the user is reading or typing into.

#### Where the code goes
- `floorplan/usePanZoom.ts`: `flyTo(bounds, opts)`, `fit()`, cancel on user pan/zoom.
- `floorplan/motion.ts`: easing functions (`easeInOut(t)`, `easeOut(t)`) matching the CSS tokens, a `prefersReducedMotion()` helper, and `animateValue(from, to, ms, ease, onFrame)` returning a cancel function.
- CSS transitions for hover, fades and slides in `floorplan/floorplan.css` using the motion tokens.
- `ClientLayer.tsx`: remember previous dot positions in a `useRef` map to animate moves and spawn trails.

#### Done when
- Clicking a room name zooms smoothly to it in about 0.6 s; Escape, the breadcrumb and Back zoom out the same way.
- With reduced motion on (Playwright `reducedMotion: "reduce"`), every transition is instant and the camera still lands on the room.
- Chrome performance panel during zoom: no long tasks over 50 ms, steady frames on the demo plan.
- Keyboard: Tab to a room, Enter zooms, Escape returns, focus stays on the room.
- A short screen recording (GIF or MP4) of zoom in/out, page load and a client move is attached to the PR.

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
