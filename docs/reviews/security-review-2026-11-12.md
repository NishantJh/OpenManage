# Security and risk review, 2026-11-12

Read-only source review of the risky paths: auth and sessions, secrets, device apply, firmware, backups and restore, package installs, outbound integrations, migrations, image build. No code was changed and nothing was run against a device.

- Paths are under `cmd/openmanage/` unless they start with another folder. Line numbers are from commit `76b4cdd` and may drift (`main.go` has since gained 6 route lines).
- Not re-reviewed, already covered: settings editor ([settings-editor-review-2026-11-11.md](settings-editor-review-2026-11-11.md)), firmware plan and post-flash checks (firmware review 2026-11-05 and its remaining list). Skipped on purpose: Wi-Fi tuning (auto channel, advisor, roaming), which Pillar 11 rewrites.
- Not reviewed: IPAM, usage, map, Home Assistant sync logic, RADIUS/EAP protocol code beyond secret handling, the frontend beyond a search for risky sinks.

## Verdict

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

## High

### S1. Deleting a device deletes all its backups, and an operator may do it
- Where: `main.go:831-864` (`deleteDevice`, roles admin and operator); `migrations/015_device_backups.sql:11`, `016_device_restores.sql:9`, `022_firmware_upgrades.sql:8` (all `ON DELETE CASCADE`).
- Now: one `DELETE` request, no typed name, no password, no check for open jobs. The cascade removes every backup (also the pinned pre-flash one), the SSH credential, restores and firmware jobs. Deleting a single backup is admin-only and refuses pinned backups (`device_backups.go:398`, `:417`); deleting the whole device skips both rules.
- Why it matters: a mistaken click or a hijacked operator session destroys the only recovery copy. A device deleted in the middle of a flash leaves the device flashed with no job row, no pinned backup and nobody verifying it.
- Fix: make `deleteDevice` admin-only. Refuse while a firmware job, restore, config change or package job is open (reuse the shared check from S3). Require the typed device name. Either refuse while backups exist, or require an explicit `delete_backups: true` and say how many will be lost.
- Done when: tests show an operator gets 403; delete with an open firmware job gets 409; delete with backups and no opt-in gets 409; the audit event records how many backups were removed.

## Medium

### S2. No password re-check on the most destructive actions
- Where: `firmware_flash.go:378` (flash), `package_install.go:132`, `package_remove.go:130`, `package_sources.go:344` (confirm a package that runs as root), `users.go:78` (create user), `users.go:233` (reset another user's password), `enrollment.go:135`, `maintenance_ops.go` (reboot).
- Now: restore and backup download call `verifyUserPassword` (`users.go:330`). Flash asks only for the device name. With a hijacked admin session an attacker can flash, install a root package, or create a second admin and keep access after the password is changed.
- Fix: call `verifyUserPassword` in flash, package install/remove/confirm, create user, reset password and role change. Keep it out of low-risk writes so the UI stays simple. UI: one password field on the existing confirm card.
- Done when: each listed endpoint returns 403 without the right password, and wrong tries count toward the login limit (test per endpoint).

### S3. "Device busy" checks are copied and do not agree
- Where: flash `firmware_flash.go:553-557` (checks restore, config change, package jobs only); firmware prepare `firmware_upgrade.go:789-794` (adds Wi-Fi key change, still no VLAN); restore `device_restore.go:313-344` (no VLAN runs, no path test); config change `config_changes.go:347-381`. The complete list exists once, in `vlanDeviceBusy` (`vlan_ssid.go:327-350`).
- Now: a flash can start while a Wi-Fi passphrase change or a VLAN apply sits in its 60-second rollback window. A restore can start during a VLAN apply. `sysupgrade` keeps the half-applied configuration, and the rollback timer dies with the reboot.
- Fix: one function, for example `deviceBusy(ctx, tx, deviceID, except)`, built from `vlanDeviceBusy`, called after `lockDeviceSQL` by every claim: flash, prepare, restore, config change and batch, Wi-Fi key, template, DHCP reservation, package install/remove/reinstall, Wi-Fi package upgrade, VLAN paths, and device delete (S1). Delete the inline copies.
- Done when: a table-driven DB test starts each job type while each other type is open and expects 409 for every pair; `grep` finds the busy SQL in one file only.

### S4. Migrations re-run on every start
- Where: `main.go:151-167` (`applyMigrations`: every file, every boot, no `schema_migrations` table, no advisory lock).
- Now: correctness depends on every statement being re-runnable forever. Three files already are not plain "create if missing":
  - `migrations/048_alert_webhook.sql:5-7` drops and re-adds `chat_destinations_kind_check` each boot. The day a later migration allows a fifth kind and a row uses it, 048 fails on the next start and the app will not boot.
  - `migrations/062_ipam_stale_removal.sql:18-20`: same trap for `ipam_auto_changes_rule_check`.
  - `migrations/067_vlan_apply_one_live.sql:4-8` drops and rebuilds two unique indexes each boot.
  Each of these takes an exclusive table lock and re-validates the table at every start. Two app instances starting together can deadlock. An older image started against a newer schema runs without any warning, so a rollback is unguarded.
- Fix: add `schema_migrations(name, applied_at)`; take `pg_advisory_lock` around the run; apply each file once in a transaction; on first run with existing tables, record all current files as applied without running them. Refuse to start if the table lists a file the binary does not have. Until then: new migrations must never use `DROP CONSTRAINT`/`ADD CONSTRAINT` pairs; add this rule to `docs/agent-details.md`.
- Done when: a second start runs zero migration SQL (test); a DB test with a row of a new kind still boots; starting an older binary on a newer schema fails with a clear message.
- Needs the DB-migration review rule (extra review before merge).

### S5. Login limiter keys on the socket address
- Where: `main.go:620`, `users.go:331`, `login_rate_limit.go:26-28` (10 failures per IP, 5-minute block).
- Now: `docs/https.md` makes a reverse proxy the default. Then every user has the proxy's IP. Ten wrong passwords from anyone on the LAN lock out all logins, password changes, backup downloads and restores for five minutes, and can be repeated forever. There is no per-username limit either.
- Fix: add `OPENMANAGE_TRUSTED_PROXY` (an IP or CIDR). Only when the socket peer matches it, take the client address from the last `X-Forwarded-For` hop. Add a second limiter keyed by username. Never trust the header otherwise.
- Done when: tests cover peer trusted (header used), peer untrusted (header ignored), and a per-username block that does not lock other users.

### S6. Public image: built on the home runner, unsigned
- Where: `.github/workflows/publish-image.yml:24` (`runs-on: ${{ vars.CI_RUNNER || 'ubuntu-latest' }}`), `Dockerfile` (base images by tag, not digest).
- Now: fine while private. Once the GHCR image is public, strangers run a binary that manages their routers as root, built on a WSL or VM runner that also runs PR jobs and lab tests. Nothing lets them verify where it came from.
- Fix, before making the image public: run the publish job on a GitHub-hosted runner only; pin the three base images by digest (Dependabot keeps them fresh); enable build provenance and sign with cosign (keyless); document the verify command in the README.
- Checked and fine: the final image has only the binary and CA certificates; `.dockerignore` excludes `.env` and `.git`; Vite source maps are off; `-trimpath -s -w` is set. Note that Go function names, SQL migrations and API routes are still readable from the binary. That is normal, but "binary only" does not hide the design.
- Done when: the publish job cannot select the self-hosted runner; `cosign verify` passes on a published tag.

## Low

### S7. Firmware build server over plain HTTP
- Where: `firmware_plan.go:57-72` (`validBuildServerURL` allows `http://` to a private IP), `firmware_upgrade.go:581-586` (hash compared with the value the same server sent).
- Now: with an HTTP build server, anyone able to intercept LAN traffic can supply both a malicious image and its matching hash. The device then flashes it. With the default HTTPS server the trust is TLS plus the upstream build service, which is as good as ASU allows.
- Fix: keep HTTP allowed (self-hosted ASU), but show a plain warning in firmware settings and in the flash confirm card when the URL is `http://`. Record `"insecure_build_server": true` in the flash audit event.
- Done when: the warning shows for an HTTP URL and the audit detail carries the flag (test).

### S8. Secrets over plain HTTP to integrations
- Where: `alert_webhook.go:30-40` (`validPushURL`: http or https, any host), `ha_api.go:76-92` (`http` becomes `ws://`, token sent in clear), `guest_wifi_send.go:60-70`.
- Now: a guest Wi-Fi key or QR sent to an `http://` ntfy or Gotify URL, and the Home Assistant long-lived token over `ws://`, cross the LAN unencrypted. The push URL also accepts loopback, link-local and Docker-internal hosts, so an admin (only) can make the server send requests there; the response is not returned.
- Fix: refuse loopback, link-local and unspecified addresses for push URLs at dial time (the `publicAddress` dial hook in `package_sources.go:69` shows the pattern; private LAN ranges must stay allowed here). Refuse to send a Wi-Fi key to an `http://` destination; alerts without secrets may still use it. Show "not encrypted" next to an `http://` Home Assistant address.
- Done when: tests cover a refused loopback push URL and a refused key send over HTTP.

### S9. CSRF token not bound to the session; username timing
- Where: `main.go:576-584` (cookie compared with header only), `main.go:627-633` (bcrypt runs only when the user exists).
- Now: any matching cookie and header pair passes. `SameSite=Strict` makes this hard to reach, but on a plain-HTTP install someone who can write a cookie (another app on a sibling hostname, or an on-path attacker) defeats it. Login for an unknown name returns about one bcrypt faster than for a real one.
- Fix: store a hash of the CSRF token in the `sessions` row and compare against it (additive column). For unknown users compare against a fixed dummy bcrypt hash.
- Done when: a request with a matching but foreign cookie and header gets 403 (test); the unknown-user path calls bcrypt (test with a counter or timing bound).

### S10. Flash proceeds when its state write matched nothing
- Where: `firmware_flash.go:675` (`UPDATE ... WHERE id=$1 AND status='flashing'`; only `err` is checked, not rows affected).
- Now: if the row is no longer `flashing` (a restart recovery or a second instance moved it), the flash command is still sent and `flash_sent_at` is never stored. The "never a second flash after flash_sent_at" rule then has nothing to rely on.
- Fix: check `RowsAffected() == 1`; otherwise stop as "not flashed".
- Done when: a test that changes the status before this step sees no flash command sent.

### S11. Restore preflight edge cases
- Where: `device_restore.go:136` (hardware compared only when both values are non-empty), `backup_archive.go:30` and `device_restore.go:149` (only the dropbear Ed25519 host key is recognised).
- Now: if the hardware address cannot be read, only the board name protects against restoring onto a sibling device of the same model. A device pinned by an RSA or ECDSA host key can never be restored ("does not carry the SSH host key"), which only shows up when the restore is needed.
- Fix: treat an unreadable live hardware address as a refusal that needs the same second confirmation as a release mismatch. At backup time, mark a backup whose archive lacks the pinned host key as "cannot be restored" in the list, so it is known in advance; or parse the RSA and ECDSA dropbear key files too.
- Done when: tests cover an empty live hardware address and an RSA-pinned device.

### S12. Enrollment races and leftovers
- Where: `bootstrap.go:224-234` (count, then insert; `devices.address` has no unique index, `migrations/001_initial.sql:4`), `bootstrap.go:266-281` (key installed, then verify or save can fail).
- Now: two bootstrap or create requests for one address make two device rows that both manage the same device, so per-device locks no longer serialise writes to it. A failed verify or save leaves an `openmanage` key in `authorized_keys` that no row owns; the message tells the admin to remove it by hand.
- Fix: partial unique index on `devices(address)` (check production for existing duplicates first). On failure after install, remove the exact key line over the same password session before closing it.
- Done when: a concurrent-insert DB test yields one row and one 409; a forced save failure leaves no key line (fake device test).

### S13. Key handling
- Where: `enrollment.go:74` (`sshKeyAAD` is one constant, though the comment at `:84-86` says the AAD names whose secret it is), `enrollment.go:41` (one key for SSH keys, backups, snapshots, RADIUS, chat tokens), `device_backups.go:97` (`backupKeyVersion = 1`, no rotation code).
- Now: someone with database write access can copy device A's SSH key ciphertext onto device B's row and it decrypts. Other secrets bind the row id. There is no way to rotate `OPENMANAGE_ENCRYPTION_KEY` short of re-enrolling everything.
- Fix: new AAD `openmanage:ssh-private-key:v2:<device_id>` for new writes, with a fallback read of v1 that re-seals on success. Write a short rotation procedure (new key env, re-seal all tables in one transaction) before the first paid release.
- Done when: a ciphertext moved to another device row fails to open (test); v1 rows still load.

### S14. Response headers
- Where: `main.go:981`.
- Now: the CSP allows `fonts.googleapis.com` and `fonts.gstatic.com`, although fonts are bundled and the project rule is "no CDN". No `Strict-Transport-Security` is sent even when `OPENMANAGE_COOKIE_SECURE=true`.
- Fix: drop both hosts from the CSP. Send HSTS when the secure-cookie setting is on.
- Done when: a header test covers both settings; the UI still loads its fonts in the demo build.

## Smells

### C1. Authorization is opt-in per handler
- Where: `main.go:218-451` (about 230 routes), checks inside each handler (`requireAnyRole`, `requireOperationRoles`, or a hand-written `user.Role != "admin"` in `enrollment.go:141`, `bootstrap.go:127`, `:152`).
- Checked: every write route does reach a role check today (a script matched all routes to their handlers; the six that looked unguarded delegate to a helper that checks). Nothing enforces this for the next route.
- Fix: register routes through a small helper that takes the allowed roles, for example `route(mux, "POST /api/...", roles, handler)`, so a route without roles does not compile. Or, cheaper: a test that walks the route table and fails for any POST/PUT/PATCH/DELETE answered with anything but 403 for a `readonly` user.
- Also: `firmware_flash.go:401` re-checks admin for rollout devices, which `flashOperations` already guarantees. Remove it or note why it stays.

### C2. Migration hygiene
- Duplicate numbers: `031_*`, `063_*`, `066_*`, `068_*` each exist twice. Order is by full file name, so it works, but two branches adding the same number will merge silently. Add a CI check for unique prefixes.
- Status and kind lists are written twice: SQL `CHECK (status IN (...))` and Go string literals in about 25 tables. A new status added in Go only fails at run time, on the device-write path. Add a DB test per job table that writes every status constant the Go code uses.

### C3. Structure
- One `main` package with 133 non-test files and a 31-field `app` struct. The claim, busy-check, save-with-fresh-context and audit sequence is hand-copied in each job file (S3 is one result). Before Pillar 11 adds more apply paths, extract one job runner: claim, busy check, run, record, audit.
- `apiDeadline` (`main.go:1025-1056`) picks timeouts by matching URL strings and counting slashes. Set the timeout where the route is registered instead.
- The server-wide `ReadTimeout` of 15 s (`main.go:497`) also covers the 32 MiB package upload (`package_sources.go:201`), which fails on a slow link. Extend the read deadline for that route as the backup route does for writes.

### C4. Audit log
- Where: `main.go:866-873`.
- Now: `LIMIT 100`, no paging, no filter, no retention or export. After a bad day the relevant events are already out of reach in the UI.
- Fix: add `before_id` paging and a filter by device and action. Decide a retention period.

## What is sound

- Device commands are fixed, server-owned strings. Values travel on stdin as JSON or are checked against strict patterns first (`operations.go`, `psk_file.go:44-48`, `package_remove.go:49`, `auto_channel_scan.go:31`). No request text reaches a shell.
- SSH: host key pinned by fingerprint for every connection; a login that did not use the key is refused (`ssh_pinned.go`); only private IP literals are dialled.
- Sessions: random 256-bit tokens stored hashed, `HttpOnly` and `SameSite=Strict`, revoked on password change, role change and disable. bcrypt for users and RADIUS users. The last admin cannot be removed.
- Secrets at rest: AES-256-GCM with per-purpose and mostly per-row AAD. Wi-Fi passphrases are sealed and wiped on every terminal state. Bot tokens never reach logs or error text.
- Backups: archive parsed in memory with size, entry, symlink and duplicate-path limits; never extracted on the server; restore re-checks the password, board, lockout key and host key; upload is hash-checked on the device.
- Packages: downloads only from GitHub release URLs with a dial-time address check; SHA-256 confirmed by the admin; `apk --allow-untrusted` only with `--no-network`.
- Request limits, JSON strictness (unknown fields and trailing data refused), per-request deadlines, sanitised errors.
- Container: non-root, read-only, all capabilities dropped, database not published.

## Suggested order

1. S1 (small, closes the only High).
2. S3 shared busy check, then S10. Both are device-write paths: lab check and extra review.
3. S2 password re-check (touches the confirm cards; keep the web change small).
4. S4 migration table (own PR, DB-migration review).
5. S5, S9, S14 as one auth-hardening PR.
6. S6 before the image goes public.
7. The rest when nearby. C3 before Pillar 11 adds apply paths.

## Fix status (2026-11-13)

Fixed in PRs #445 (S1), #446 (S3, S10), #447 (S2), #448 (S5, S9, S14), #449 (S4, C2 number check), #450 (S6), #451 (S8, S13), #452 (S11 part, S12 part), #455 (S7, C1, C4).
Not done: C2 status-list DB test, C3 structure, S11 RSA/ECDSA host keys and backup flag, S12 key cleanup after a failed bootstrap, S13 rotation procedure, audit retention, password re-check on enroll and reboot (S2 list).
Deviations: S4 re-runs every file once on an existing database before recording; S12 uses an advisory lock, not a unique index (production may hold duplicates).
New setting: `OPENMANAGE_TRUSTED_PROXY` ([docs/https.md](../https.md)).
