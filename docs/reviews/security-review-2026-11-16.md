# Security re-review, 2026-11-16

Part of the [plan](../../plan.md) · [all docs](../../plan.md#docs-map) · follows the [2026-11-12 review](../reviews.md)

Read-only source review on main `4edae6e`. No code changed; nothing run against a device. Paths are under `cmd/openmanage/` unless they start with another folder.

Scope, three parts:

1. Do the 2026-11-12 fixes (S1-S14, C1, C4) still hold?
2. What did the work since then add? Mainly the device-data store (S0-S13), the permission table, new routes, the R1 outside-change fix.
3. What will the planned work need? Full settings (L), one-button setup (OB), UI v3, and the goal review's proposals.

Not reviewed: firmware, backup and restore internals (unchanged since the last review), RADIUS protocol code, IPAM logic, the frontend beyond new data it shows.

Contents: [1. Verdict](#1-verdict) · [2. Earlier fixes](#2-earlier-fixes-still-in-place) · [3. New findings in code](#3-new-findings-in-code) · [4. Planned work](#4-planned-work-design-rules-before-build) · [5. Still open from 2026-11-12](#5-still-open-from-2026-11-12) · [6. Order](#6-order) · [7. Decisions](#7-decisions)

## 1. Verdict

No critical finding. No injection, authentication bypass or new way for the browser to send a command.

- **Earlier fixes hold** (section 2).
- **One new High: settings now sit in the database as plain text.** The store keeps every non-secret-looking option of every package readable, and the test for "secret-looking" misses real secrets. This weakens the "encrypted at rest" rule the project had before the store. It is store review R8; this review raises its priority.
- **The plans change the threat model more than the code did.** Full settings and one-button setup add: root shell text from the browser (L20), device passwords and SSH keys (L11), raw writes (L9), logs (L22), and automatic first contact with unknown devices (OB path B). Each is fine with the rules in section 4, and risky without them. Write the rules into the slices before they are built.

Severity as before: **High** = fix before wider use. **Medium** = fix soon. **Low** = fix when nearby.

| ID | Severity | Area | One line |
|---|---|---|---|
| N1 | High | Store | Device settings stored as plain text; secret test misses SIM PIN, SNMP community, DDNS and URL passwords (R8) |
| N2 | Medium | Store | Change lines with old and new values are served to every role (R8.3) |
| N3 | Medium | Auth | No two-step login, and one stolen admin session reaches root on every device |
| N4 | Low | Store | `user_facts` in the shared snapshot shows every role who dismissed or edited what |
| N5 | Low | Auth | Wi-Fi package swap and reboot need no password re-check |
| N6 | Low | Store | Store failures are logged without cause; a device that cannot be stored looks healthy (R7, R20) |
| N7 | Low | Docs | Database backup guide does not say the dump now holds device settings in plain text |

## 2. Earlier fixes: still in place

Checked in code, not re-tested:

| Fix | Evidence |
|---|---|
| S1 device delete admin-only | `permissions.go` `delete_device: rolesAdmin`; busy claim `main.go:1036` |
| S2 password re-check | `verifyUserPassword` in flash, package install, remove, source confirm, user create, role change, reset, backup download, restore |
| S4 migrations once | `schema_migrations` table and `pg_advisory_lock`, `main.go:175-198` |
| S5 trusted proxy | `OPENMANAGE_TRUSTED_PROXY`, `login_rate_limit.go:150` |
| S6 image | publish job `runs-on: ubuntu-latest`; all three base images pinned by digest |
| S9 CSRF bound to session | `sessions.csrf_hash`, `main.go:702`, `:781` |
| S12 one row per address | `claimDeviceAddress`, `main.go:889` |
| S14 headers | CSP has no outside host; HSTS sent when cookies are Secure, `main.go:1240-1245` |
| C1 role checks | one table `permissions.go`; unknown action is refused (`canDo`); `route_roles_test.go` walks write routes as a read-only user |

New since then and sound:

- Refresh (`POST /api/network-state/refresh`, `/api/devices/{id}/refresh`), "Keep it", claim answers and tidy-up are Admin only.
- Floor-plan image: 5 MB cap, content sniffed, PNG and JPEG only (no SVG), `nosniff`.
- The R1 stamp command is a fixed string; its output is parsed strictly (digest and a path under `/etc/config/` only) and capped at 64 KB. Only digests leave the device.

## 3. New findings in code

### N1. Settings in plain text in `device_records` (High)

- **Fixed** with store review R8 (PR "Store secrets"): fix steps 1-4 done. Typed categories that pages read stay readable, as decided in step 3.

- Where: `devicestate_parse.go:77-81`, `uci.go:140` (`secretOption`), table `device_records.fields` (JSONB).
- Now: config snapshots are encrypted. The typed records built from them are not. Every option whose name does not match `key|pass|secret|psk|token|private|auth|cred` is stored readable: PPPoE user name, firewall rules, MAC lists, DNS names. The name test also misses real secrets: `pincode` (SIM PIN), SNMP `community`, DDNS `param_opt` and `param_enc`, any `url` with `user:pass@`. They land in `device_records` and in `device_changes.old_value/new_value/summary`.
- Why it matters: a database dump, a backup file or read-only SQL access now gives an attacker the network's layout and some credentials. Before the store, the same dump gave ciphertext.
- Fix (same as R8, in this order):
  1. Deny-list per package plus the name test: add `pincode`, `pin`, `community`, `param_opt`, `param_enc`; redact `user:pass@` inside any value.
  2. Allow-list the over-matched names (`auth_server`, `auth_port`, `keepalive`, `authoritative`) so readers can use them.
  3. For the catch-all `other / uci section` category store option names only, or encrypt `fields` with the existing key. Typed categories that pages read stay readable.
  4. One-time pass that rewrites existing rows.
- Done when: fixture test with `pincode`, `community` and a URL password finds no plain copy in records or change rows; a dump of a test database holds none of the planted values.

### N2. Change lines show values to every role (Medium)

- **Fixed** in the same PR: only Admin gets values, in the change list and on the outside-change card.

- Where: `devicestate_changes.go:33-36` (`get_device_changes: rolesAll`), `devicestate_ingest.go:313-316` (default summary prints old and new value).
- Now: a read-only user sees "…: username a → b" for any non-secret-looking option.
- Fix: values for Admin only; other roles get "Setting X changed on device Y".
- Done when: a read-only user's list contains no value (test).

### N3. One stolen admin session is root everywhere (Medium)

- Now: password login only. Sessions last 12 hours. The password re-check (S2) guards flash and packages. It will not guard the new root-level actions unless section 4 is followed.
- Fix: TOTP for Admin (goal review E1). Until then keep S2 coverage complete for every new root-level action.
- Done when: an Admin with TOTP on cannot log in with the password alone; recovery codes exist; turning TOTP off needs password and a code.

### N4. Who-did-what is visible to every role (Low)

- Where: `network_state.go:32-35`, `userfacts.go:57-62`; keys such as `attention:<user id>:<item>` (`attention.go:212`).
- Now: `/api/network-state` (all roles) carries up to 500 ledger rows with user names and, for dismissals, other users' ids.
- Fix: serve only kinds a page shows ("Set by …" lines); drop per-user dismissal rows from the shared snapshot; show names to Admin only.

### N5. Password re-check gaps (Low)

- Where: `wifi_package_upgrade_api.go:111` (swaps the Wi-Fi package, Admin), `maintenance_ops.go:171` (reboot and restarts, Operator).
- Now: no re-check. Both were listed as leftovers on 2026-11-13.
- Fix: re-check on the Wi-Fi package swap. Reboot: his call (decision 4); it drops every client of that device.

### N6. Silent store failures (Low)

- Same as store review R7 and R20. Security angle: an outside change that cannot be stored is an outside change nobody sees. The R1 fix now reports `store_failed` for the poll path; the other ingest callers still only log.
- Fix: R7 and R20 as written.

### N7. Backup guide (Low)

- `docs/operations.md` "Backup and recovery" did not say that a dump now holds device settings in readable form. **Done in this PR** (one paragraph). Remove it when N1 is fixed.

## 4. Planned work: design rules before build

Add each rule to the slice's "Done when". None needs a new mechanism; all reuse what exists.

| # | Plan item | Risk | Rule |
|---|---|---|---|
| P1 | L20 scheduled tasks, startup script, firewall include | Root shell text from the browser. With a stolen session: code on every device that survives a password change. | Password re-check (and TOTP when built) on every save. Typed device name. Text never in audit, logs or the store (digest only, as planned). A change to these files made outside OpenManage raises an attention card (goal review A3). |
| P2 | L11 SSH keys, device password | An added key is a lasting back door. | Password re-check on add. Every key that is not OpenManage's is listed on the device page with first-seen time; a new one raises a card. Device password: answer sent `no-store`, never logged, never in the run record. |
| P3 | L9 raw writes | Bypasses helpful checks; could open SSH or the device web page to the internet side. | Add to the hard-refusal or typed-name list (settings-full 5.2): any change that makes dropbear, uhttpd or rpcd reachable from a WAN zone; any firewall change that sets the WAN zone input to accept. Password re-check on apply. |
| P4 | L22 logs for the Operator role | Logs hold visited names (when query logging is on), MACs, sometimes passwords typed into the wrong field. Scrubbing is best effort. | Logs Admin only by default; a setting can open them to Operator. Never stored (as planned). Cap and scrub as planned. Decision 2. |
| P5 | L23 ping, traceroute, name lookup | Lets a lower role probe the network from the router. | Keep Operator, but rate-limit per user and audit the target. Argument check as planned (no spaces or shell characters), value on stdin. |
| P6 | OB0b path B: find a fresh device over IPv6 link-local, log in with the empty password | Any box on the LAN can pose as a fresh device. OpenManage would then send it the Wi-Fi password (OB1) or the internet login (OB3). | Never automatic: only while a setup flow is open and waiting; the user confirms the device by MAC and model before any login; pin its host key at that moment; send no secret until the first plain apply has been read back. Link-local dialling is one named exception to "private addresses only", limited to that flow.  **Path B dropped 2026-11-17 (no host networking); the confirm rule still applies to path A enrollment.** |
| P7 | Host networking (needed by P6) | The app then listens on the host's interfaces; Docker's network wall is gone. | Bind to one address (`OPENMANAGE_PORT` already takes one); database stays unpublished; say so in the install guide. |
| P8 | OB4 speed test with a user-edited host list | The server fetches from hosts an admin types. | HTTPS only; refuse private, loopback and link-local at dial time (the `publicAddress` hook in `package_sources.go`); byte and time caps; no redirects to other hosts. |
| P9 | OB3 device password "shown once" | Leaks through caches, logs or history. | Same as P2. The setup run record stores "password set", never the value. |
| P10 | API tokens (goal review E2) | Long-lived secrets. | Stored hashed, shown once, scoped, expiry required, read-only first; no token may call an endpoint that reveals a secret or needs a password re-check. |
| P11 | Install paths (Home Assistant add-on, Windows installer, first-run setup) | New places for the encryption key and the first admin. | First-run setup works only while the users table is empty and only from a private address; the generated key is shown once and stored in the data volume with owner-only rights. Each packaged path gets its own short review before release. |
| P12 | UI v3 workspace prefs (UX14) | New keys in `ui_prefs`. | Keep the allow-list; unknown keys refused (already the done-when). |

## 5. Still open from 2026-11-12

Unchanged; none is urgent alone.

- C2: one DB test per job table that writes every status the Go code uses.
- S11: restore for devices pinned by an RSA or ECDSA host key, or mark such backups "cannot be restored".
- S12: remove the installed key when bootstrap fails after install.
- S13: encryption-key rotation procedure. Needed before a paid or public release.
- C4: audit retention period (paging exists).
- Enrollment password re-check.

C3 (shared job runner) is largely done by the code cleanup (`device_gate.go`, `staged_apply.go`).

## 6. Order

1. N1 with N2 (store review step 8 moves up to right after R2). Before any public image and before L2 puts the settings page on the store.
2. N7: done with this review.
3. N3 TOTP, with S13 key rotation: before the first public release.
4. N4, N5, N6 when the files are touched.
5. P1-P12: written into the L and OB slices now (docs), enforced when each slice is built. P6 is the one that needs care.

## 7. Decisions (his answers, 2026-11-17)

All six defaults accepted.

1. **Store secrets fix (N1, N2)** moves up to right after R2.
2. **Device logs (L22):** Admin only by default; a setting opens them to Operator. Changes settings-full decision 9 for logs only.
3. **TOTP before the first public release, and optional:** off by default, each user turns it on for their own account; nobody is forced. An Admin without it sees a plain "Turn on two-step login" suggestion, never a block.
4. **No password re-check before a reboot** (Operator action, device name shown, low harm). Re-check stays for the Wi-Fi package swap.
5. **First contact (P6):** the automatic path is dropped (goal review decision 3: no host networking), so P7 no longer applies. The confirm rule stays for the prepare helper: enroll only inside an open setup flow, after the user confirms the device.
6. **Rules P1-P12** are copied into [settings-full](../settings-full.md) section 5.7 and [one-button-setup](../one-button-setup.md) section 2.
