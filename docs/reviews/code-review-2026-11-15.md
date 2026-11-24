# Full code review, 2026-11-15

Part of the [plan](../../plan.md) · [all reviews](../reviews.md)

Read-only review of `main` at `f39e0fd`. No code was changed by the review. Decisions D1-D5 were answered on 2026-11-15 and are folded into the slices below. Purpose: find what many agents left mixed up, judge how well each feature is built, and hand out fix work as small single-purpose PRs.

## Status (as of 2026-11-19)

Moved here from plan.md. Done: A1, A3, A4, A5, A6, A2 step 1 (nrsyncd install routes removed), B1 (one device busy check in `device_gate.go`), B2 (one `staged_apply.go` for all six apply-with-rollback copies; run-finish commits now logged), B6 (device delete takes the busy claim and clears every in-memory store), B5 (scheduler skips busy devices; client and usage polls run in their own lane), B4 (one permission table `permissions.go`; handlers call `require(w, r, action)`; login and `me` return `actions`; web `can()` in `permissions.ts`, Dashboard converted, other screens move over when touched), C1 (dead code removed, `deadcode` runs in CI), C2 (`helpers.go`, `locks.go`, one `validSSID`), C3 (`handler_helpers.go`: `currentUser`, `pathDeviceID`, `queryAll`, `decodeJSONBody` with `allowEmpty`; triage and device health converted, the rest move over when touched), C4 steps 1-3 (`fleet_run.go`: reap, undo annotation, finish, list, entry, fail, claim and undo-source helpers shared by roaming profile, shared settings, shared Wi-Fi, template and optimize; each feature keeps its own order rules and preview planning), C5 (api.md covers every route, test guards it; doc drift fixed), B3 (`handleLong` declares long routes; no handler sets a write deadline; auto channel preview still holds one request up to 4 min, make it a background run later). W1 done (Prettier `format:check`, oxlint `lint` with rules-of-hooks, `noUnusedLocals`/`noUnusedParameters`; all in PR validation; oxlint because typescript-eslint does not support TypeScript 7). W2 done (`Dashboard.tsx` split into `web/src/dashboard/`: `AppShell`, `PageRouter` and one hook per job; nothing over 12 `useState`; `NetworkStateProvider` stays in WifiPage). W3 done (`web/src/useApi.ts`: `startPoll` is the only timer, pauses while the tab is hidden; `useApi` hook added; the 53 manual `apiFetch` calls move to `useApi`/`apiJSON` when touched). W4 done (bell count = attention feed count, one `useAttention` in Dashboard shared with Home). W7 done (`plainError.ts`: in simple mode failed answers with SSH/rpcd/UCI text show plain sentences; Addresses subtitle already fixed). W9 done (Vitest: `npm test` runs in PR validation; first tests cover `ipamFix`, `floorplan/geometry`, `outcomes`, `guidance`, `timezone`, `ui/format`, `ui/time`); timezone POSIX rules with "/" (M10.5.0/3) no longer rejected as city names. W8 done (`demo.ts` data typed with `types.ts`; a changed API field now fails `tsc`; 12 drifts fixed). W6 done (page keys `home`, `wifi`, `checks`, `appSettings`; paths `/wifi`, `/checks`; old `/configuration` and `/monitoring` redirect; `/settings` and `/preferences` stay per D9). Structure reviews 2026-11-18: open items in [structure-open-items](structure-open-items-2026-11-18.md); quick wins FS3/FS6/FS8/FS9 done (#694-#697). W5 mostly done (54 unused classes and 196 overridden declarations removed; 65 selectors still in both CSS files because of grouped, media and order-sensitive rules; merge by hand when touched). A2b done (unused nrsyncd cache removed). T1-T7 ext handoff done (#563-#579); its Go ext-agent rules template: `git show b89f95a:docs/handoffs/deepseek-easy-tasks.md`. Blank Roaming tab fixed (#571: advisor null arrays, error boundaries). Next: rebuild the nrsyncd install as a package source with a button. D5 split done, no behaviour change: `cmd/openmanage/autochannel` (auto channel planner), `cmd/openmanage/addressplan` (address plan and free-address hint), `cmd/openmanage/vlanplan` (VLAN plan), `cmd/openmanage/advisor` (roaming advisor rules) and `cmd/openmanage/optimize` (Wi-Fi optimize planning); `ucicfg` holds the shared config, diff, redaction and wireless helpers. Also decided: build screens for package removal and the advisor radio plan (W10; built #547: Software tab removal card, Roaming tab radio plan preview); retire the old hostname-only change path with the settings rework (D2); simple mode keeps one Wi-Fi entry plus Auto channel and moves the rest under Advanced (D4).

Contents:

- [Status](#status-as-of-2026-11-19)
- [1. Verdict](#1-verdict)
- [2. How it was checked](#2-how-it-was-checked)
- [3. Feature scorecard](#3-feature-scorecard)
- [4. Fix slices](#4-fix-slices) (A = bugs now, B = safety consistency, C = backend cleanup, W = web; W10 builds two missing screens)
- [5. Owner decisions](#5-owner-decisions)
- [6. Not problems](#6-not-problems)

## 1. Verdict

The small parts are better than expected. The operation engine (`operations.go`), login, CSRF, the automatic address rules and the tests (960 Go tests, all pass) are careful and fail closed. `go vet` and `staticcheck` are clean. Very little code is copy-pasted line for line.

The mix-up is at the large scale. The same job was built several times by different agents, each a little different:

1. **Six copies of the "apply with 60 s rollback" sequence**, and each feature checks "is this device busy?" with its own list. Some lists miss cases (B1, B2).
2. **Six "change many devices" run engines** for Wi-Fi and settings, each with its own table, preview, apply and undo (C3).
3. **Interrupted runs are cleaned up in four different ways.** VLAN runs are only cleaned when someone opens the VLAN list (A5).
4. **The web code has no formatter, no linter and no unit tests.** Lines run to 3,000 characters. `Dashboard.tsx` holds about 40 pieces of state for the whole app (W1, W2).
5. **Features merged in the last two days are the weakest.** One of them broke the Wi-Fi page (A1) and one runs unpinned code from the internet as root on a device (A2).

Top items to fix first: A1, A2, A3, A4, A5, then B1.

## 2. How it was checked

- Tools: `go build`, `go vet`, `staticcheck`, `deadcode`, `dupl`, `gocyclo`, `go test ./... -cover` (38.2% without a database), `tsc --noUnusedLocals`.
- Scripts: every route checked for a role check, for a caller in `web/src`, and for an entry in `docs/api.md`; CSS selectors compared across files.
- Reading: `main.go`, `operations.go`, the change engines, the busy checks, background loops, recovery code, the newest features (nrsyncd, runbooks, optimize, digest, guest keys), and the web shell, API client, nav and kit.
- Not done: no device was contacted, no database tests were run, and not every one of the 180 Go files was read line by line. Line numbers are for `f39e0fd`.

Size: 60,000 lines of Go in one package (180 files, 255 routes, 84 migrations), 31,000 lines of Go tests, 162 web files (946 KB of TypeScript, 180 KB of CSS).

## 3. Feature scorecard

"Build" is code quality. "Proven" is real-device evidence from [roadmap](../roadmap.md#4-tests-remaining).

| Feature | Build | Proven | Main gaps |
|---|---|---|---|
| Device management, login, audit | Good | Partly | Three ways to check a role (B4). Device delete leaves in-memory data behind (B6). |
| Backups, restore, snapshots | Good | Yes (AX23) | Scheduled snapshot can run in the middle of a change and report false drift (B5). |
| Firmware | Good, careful | Yes (AX23) | Five job runners with separate recovery code (planned as C3 in the security review). Package removal has no screen (decision D3). |
| Addresses (IPAM) | Good logic | No | Page subtitle says "Read-only" but the page writes (W7). Lease data is memory only, empty after a restart (known). |
| Wi-Fi | Mixed | No | Wi-Fi page broken on load (A1). nrsyncd half built (A2). Too many ways to change the same radio setting: Auto channel, Advisor apply, Roaming profile, Learned roaming, Shared Wi-Fi, Device settings, Template copy. A newcomer cannot tell which to use (D4). |
| Guest Wi-Fi | Fair | No | Expired keys can stay live (A3). |
| Usage | Good, small | No | None found. |
| Central settings | Weak | Partly | Owner already calls the editor "buggy and not useful". Old single-setting path and new batch editor both exist (D2). Safety fixes A-D from the 2026-11-12 plan are still open. |
| VLANs | Fair | No | Own copies of the apply sequence (B2). Stuck runs block restores and firmware until the VLAN list is opened (A5). |
| Guided care (Home, runbooks, optimize, score, digest) | Fair, very new | No | Bell count and Home card can disagree (W4). Digest is lost if delivery fails (A6). |
| Interface | Good kit, poor code shape | Partly | W1 to W9. |
| RADIUS | Parked | iPhone only | Not reviewed in depth. |

## 4. Fix slices

Each slice is one PR. "Done when" is the acceptance test. Run the checks in [AGENTS.md](../../AGENTS.md).

### A. Bugs to fix now

**A1. Wi-Fi page: the saved roaming check is gone (regression from #523).**
- Where: `cmd/openmanage/main.go:331-334`. #523 replaced the line `handle("GET /api/wifi/roaming-check", a.roamingCheck)` with the nrsyncd routes. The handler still exists (`wifi_consistency.go:320`) but nothing calls it.
- Effect: `GET /api/wifi/roaming-check` answers 404. Three callers fail: `web/src/components/WifiPage.tsx:52` (Networks tab on load), `WifiPassphraseCard.tsx:17` (network list), `RoamingProfile.tsx:63` (network picker).
- Fix: put the route back. Add a Go test that walks `web/src` for `/api/...` paths and fails when one has no registered route.
- Done when: the Wi-Fi page loads its networks without pressing "Check again", and the new test fails if the route line is removed.

**A2. nrsyncd install runs unpinned internet code as root, with no audit (from #523, #537). Decided D1: remove now, rebuild through package sources.**
- Where: `cmd/openmanage/nrsyncd_install.go:14-20`. The install command downloads `Fail-Safe/nrsyncd` branch `main` with `wget` and runs its `install.sh --deps-auto-yes`. No pinned commit, no hash. This breaks the project rules for package sources (confirmed, hash-checked) and "no package-manager command".
- Also: `installNrsyncdHandler` and `uninstallNrsyncdHandler` (`:75-130`) write no audit event, take no device lock and no busy check, and a 120 s install is cut at the 25 s API limit (`apiRequestTimeout`, `main.go:1234`).
- Step 1 (now, one PR): delete the install and uninstall routes, their handlers and the two write operations. Keep the read-only status route and operation. Keep the advice where the user already sees it (`wifi_advisor.go:663`, `wifi_consistency.go:280`) as a plain suggestion with no button: "Install neighbour report sync (nrsyncd) on these access points. OpenManage cannot install it yet." Remove the matching lines from `docs/api.md` and `docs/wifi.md`.
- Step 2 (later, own slice, after B1): rebuild the install as a package source (confirmed source, pinned version, SHA-256 checked) using the existing typed install job, so it gets the device gate, audit and background run for free. Then the suggestion gets an Install button.
- Done when (step 1): no command in the code fetches a moving branch; the suggestion still shows in the advisor and the roaming check; `POST` and `DELETE /api/devices/{id}/nrsyncd` answer 404.

**A2b. nrsyncd leftovers.**
- `wifi_clients.go:373-396, 514-549`: `nrsyncdNeighbors` is filled on every client poll (one extra SSH command per access point per poll) but nothing reads it. Remove the cache and the poll read, or use it.
- `wifi_consistency.go:350` and `nrsyncd_install.go:32`: two operations with the same command. Keep one.
- `wifi_consistency.go:475`: the status read opens a second SSH connection per device. Read it on the connection already open.
- Done when: `deadcode` shows nothing for nrsyncd and a live roaming check opens one connection per device.

**A3. Guest keys: expiry can stall.**
- Where: `cmd/openmanage/guest_pass_keys.go:664-676`.
- Problem 1: the query takes the first 40 due keys ordered by device. If one unreachable device has 40 or more due keys, they fill the window on every pass and keys on reachable devices are never removed.
- Problem 2: a key that cannot be decrypted is skipped silently on every pass, so it stays on the device with no log line.
- Fix: select due devices first, then keys per device (or skip devices that just failed, using the existing `retryTracker`). Log undecryptable keys once and surface them in the attention feed.
- Done when: a test with one offline device holding 50 due keys still expires a key on a second device in the same pass.

**A4. Operators are shown admin-only cards.**
- Where: `web/src/components/WifiPage.tsx:94-99`. "Roaming profile" and "Learned roaming" show for `canWrite` (admin or operator). Every roaming profile route is admin only (`roaming_profile_runs.go`, four `requireAnyRole(w, r, "admin")`), and the card's first call (`/api/wifi/roaming-check`) is admin only too.
- Fix: show the card to admins only. Then check every `canWrite` and `role` test in `web/src` (about 200) against the server rule for the route it calls. B4 removes the cause.
- Done when: signed in as an operator, no card on any page answers 403.

**A5. Interrupted runs: one clean-up, at start-up.**
- Where: VLAN runs are swept only inside list handlers: `vlan_apply.go:736-741`, `vlan_ap_apply.go:389-392`, `vlan_ssid.go:576-580`, `vlan_path.go:673-675`. `deviceBusy` (`vlan_ssid.go:334`) counts those rows, so after a crash a stuck `applying` row blocks restores, firmware and device delete until someone opens the VLAN list. `recoverChangeRunsAtStartup` (`shared_wifi.go:561`) covers only shared Wi-Fi, template and passphrase rows. Config changes are swept lazily in each claim; restores after 15 minutes.
- Also: a GET handler should not write.
- Also: 16 places ignore the commit error when saving a result, for example `vlan_apply.go:725-729`. If the audit insert fails, PostgreSQL aborts the transaction, the commit fails quietly and the run stays `applying`.
- Fix: one `recoverInterruptedRuns` in its own file, called at start-up, covering every run table. Remove the sweeps from the list handlers. In the `finish*` functions, check the commit error and retry the status update without the audit row.
- Done when: a test inserts an `applying` row in each run table, calls the recovery function, and every row is `failed` with a clear detail; no GET handler contains `UPDATE`.

**A6. Weekly digest is lost when delivery fails.**
- Where: `cmd/openmanage/digest.go:109-122`. `digest_last_sent_at` is set before sending. If the send fails, nothing is retried until next week.
- Fix: on failure, set `digest_last_sent_at` back, with a retry limit of three per day.
- Also: `digest.go:128` and `wifi_optimize_apply.go:653` check `to_regclass('wifi_optimize_runs')` for "an older database". Migrations always run first, so this cannot happen. Remove.
- Done when: a test with a failing sender shows a second attempt on a later tick.

### B. Safety consistency

**B1. One "is this device busy?" gate.** (Done: `device_gate.go`.)
- Today there are five mechanisms: the database lock `lockDeviceSQL`, status rows with unique indexes, the in-memory `deviceJobGuard` (`device_backups.go:65`), per-feature `keyedMutex` fields (`main.go:86-96`) and `autoRunTracker`.
- The check itself exists in four forms: `deviceBusy` (`vlan_ssid.go:334`, called "the one list" but used by only 7 callers), `packageStepBusySQL` (`package_reinstall_batch.go:202`), an inline `CASE` (`package_remove.go:181-187`), and hand-written chains (`config_changes.go:373-398`, `config_change_batch.go:609-630`, `dhcp_reservation_changes.go:515-533`, `device_template.go:513-517`, `shared_wifi.go:657-663`, `wifi_secret.go:295-303`).
- Gaps found: reservation apply, template copy and shared Wi-Fi do not check for a running VLAN change or passphrase change. Package install, removal, reinstall and Wi-Fi package upgrade take no `lockDeviceSQL`, so two different jobs can both pass their check at the same moment. `deviceBusy` does not list package jobs separately from installs. Guest key writes and nrsyncd have no check at all.
- Fix: move `deviceBusy` to a new `device_gate.go`, make it cover every run table, and add `claimDevice(ctx, tx, deviceID, skip...)` that takes the lock then runs the check. Replace every chain above with it. No behaviour change except the closed gaps.
- Done when: `grep "device_restores WHERE device_id=\$1 AND status='running'"` matches one file; a table-driven test starts each job type while each other type is running and gets 409.

**B2. One staged-apply helper.**
- The sequence "open rpcd session, grant, stage, apply with rollback, reconnect, read back, confirm, else roll back" is written six times: `config_changes.go:428-477`, `config_change_batch.go:744-840`, `dhcp_reservation_changes.go:645-685`, `vlan_apply.go:367-445`, `vlan_path.go:899-970`, `wifi_secret.go:453-550`. `wifi_secret.go:16-20` says it "copies the batch engine step for step".
- They already differ: the passphrase path confirms on the first connection (`wifi_secret.go:548`), the batch path confirms on the new one (`config_change_batch.go:836`), the VLAN path tries both.
- Fix: one function in a new `staged_apply.go` taking the grant list, a stage callback and a verify callback, returning outcome and detail. Two PRs: (1) helper plus `config_changes`, batch and reservations; (2) passphrase and VLAN.
- Done when: `opUCIApply` is used in one file outside the VLAN path test, and the existing engine tests pass unchanged.

**B3. Long requests declared where the route is registered.**
- Where: `main.go:1257-1308`. `apiDeadline` finds long routes by counting slashes in the path, and each long handler must also call `SetWriteDeadline` itself (`auto_channel_run.go:680`, `config_change_batch.go:496`, `device_backups.go:168`, `package_sources.go:256`, `wifi_optimize_apply.go:122`). Forget either half and the request is cut at 25 or 30 s (this is what bites A2).
- Fix: `handleLong(pattern, timeout, h)` in `registerRoutes` that sets both. Delete the `is...` path matchers.
- Note: auto channel preview holds one request open for up to 4 minutes. A reverse proxy with a 60 s default will cut it. Make it a background run with polling, like optimize.
- Done when: no handler calls `SetWriteDeadline` and `apiDeadline` has no path logic.

**B4. One permission table.**
- Roles are checked three ways: `requireAnyRole` (196 handlers), `requireOperationRoles` (31), and inline `user.Role != "admin"` (16, for example `enrollment.go:162`). The web repeats the rules by hand in about 200 places, and they drift (A4).
- Fix: `permissions.go` with a map from action name to roles. Handlers call `require(w, r, "wifi.roaming.apply")`. `GET /api/auth/me` returns the action list for the user; the web uses `can("...")`.
- Split: PR 1 backend table with no rule change (a test prints route to roles before and after and compares); PR 2 web `can()`.
- Done when: the string `"admin"` appears in handler files only inside `permissions.go`.

**B5. Scheduled work respects the gate and has its own lanes.**
- Where: `monitoring.go:270-321`. One loop runs health checks, snapshots, backups, auto channel, digest, usage and client polls one after another. A slow backup (up to 45 s per device) delays client tracking, which the map and roaming history depend on.
- Scheduled snapshots, backups and polls do not ask whether a change, restore or flash is running on the device. A snapshot taken inside the 60 s rollback window can store a state that is then rolled back and later shows as drift.
- Fix: skip devices where the B1 gate says busy. Give client and usage polls their own ticker.
- Done when: a test with a device marked `applying` shows the scheduler skipping it.

**B6. Device delete tidies up.**
- Where: `main.go:986-1056`. It decodes the body with a plain decoder instead of `decodeJSONBody`, takes no `lockDeviceSQL`, and leaves the device in the in-memory stores (`ipamObs`, `leaseNames`, `clientIPs`, `portClients`, `wifiLabels`, `usageOffload`, `usageNlbw`, poll trackers). Its old leases keep showing in the address list and conflict checks until a restart.
- Fix: use the B1 claim; add a `forget(deviceID)` to each store and call them after the commit.
- Done when: a test deletes a device and `ipamObs.others("")` no longer returns it.

### C. Backend cleanup

**C1. Remove dead code.** `deadcode` reports 12 functions not reachable from `main`: `device_restore.go:102`, `dhcp_reservations.go:80`, `enrollment.go:80` (`decryptSecret`), `ipam_auto_run.go:277` (`leaseTablesTruncated`), `ipam_fix.go:67`, `main.go:1202` (`securityHeaders`), `package_reinstall.go:45`, `shared_settings.go:484` (`planSharedDevice`), `wifi_consistency.go:320` (fixed by A1), `wifi_package_upgrade.go:104` (`ceilKB`), `wifi_signal_hourly.go:51, 67`. Some are used only by tests: move those into the test file or delete the test with them. Add `deadcode` to CI. Done when: `deadcode ./...` prints nothing.

**C2. Put shared helpers in one place.** Helpers live in whichever feature needed them first: `deviceBusy` in `vlan_ssid.go`, `pathInt64` in `roaming_profile_runs.go:860`, `truncate` in `auto_channel_run.go:351` (cuts bytes, can split a character), `clip` in `ha_api.go:182`, `plural` in `shared_settings_runs.go:92` next to `attentionPlural` in `attention_sources.go:552`, `keyedMutex` in `guest_pass_keys.go:48`, `recoverChangeRunsAtStartup` in `shared_wifi.go`. Three SSID validators disagree on control characters and UTF-8: `radius_profile.go:20`, `roaming_profile_runs.go:75`, `vlan_ssid.go:88`. `ipam_stale_auto.go:106` has a hand-written sort; use `sort.Strings`. Fix: `helpers.go` (text, path, plural), `locks.go`, one `validSSID`. Move only, no logic change except the single validator. Done when: one SSID validator, one truncate, one plural.

**C3. Handler boilerplate.** `r.Context().Value(userContextKey).(authUser)` appears 153 times, the device ID check 116 times with 12 wordings, a hand-written row loop 130 times, and there are four body decoders (`decodeJSONBody`, `decodeTriageBody` in `triage.go:277`, plain decoders in `main.go:997`). Add `currentUser(r)`, `pathDeviceID(w, r)`, `queryAll[T]` and an `allowEmpty` option on `decodeJSONBody`. Convert one feature folder per PR, only when that feature is touched for another reason. Low priority.

**C4. Merge the fleet run engines.** `roaming_profile_runs.go` and `shared_settings_runs.go` have the same 13 functions under different names (new, fail, preview, build, complete, apply, claim, run, finish, undo, start, prepare, complete). `shared_wifi.go`, `device_template.go`, `wifi_optimize_apply.go` and `auto_channel_run.go` are four more variants. The plan already says the roaming profile should move into the central settings model. Fix in steps: (1) one generic run skeleton with per-feature hooks, used by roaming and shared settings; (2) shared Wi-Fi and template; (3) optimize. Keep the tables. Do this after B1 and B2. Done when: step 1 leaves one copy of those 13 functions and the existing tests pass unchanged.

**C5. Route and docs drift.**
- `docs/api.md` misses 39 registered routes (best practice, advisor, guest keys, calibration, Home Assistant API, undo routes, maintenance, nrsyncd and more).
- `docs/roadmap.md` section 3 item 11 lists S8c, S8d, optimize and coverage as "next"; they merged on 2026-11-14 (#509, #510, #513, #519, #512).
- `AGENTS.md` says in one bullet that the repository is public and in another that it is private.
- `docs/development.md` points to `ci-runners.md`, which no longer exists.
- Migration numbers 031, 063, 066 and 068 are each used twice (already guarded for new files).
- Fix: update the docs; add a test that fails when a registered route is missing from `docs/api.md`.

### W. Web

**W1. Formatter, linter, unused code (do this first; nothing else in `web/` should be open).**
- `web/package.json` has no lint, format or test script. 176 lines are longer than 400 characters; the longest is 3,181 (`Dashboard.tsx`). Two styles are mixed: dense one-line code (`Dashboard.tsx`, `EnrollModal.tsx`, `DeviceBackups.tsx`, `api.ts`) and normal formatted code (`networkState.tsx`, `ui/kit.tsx`, `WifiPage.tsx`). Diffs and reviews of the dense files are close to impossible, which is how mistakes get through.
- PR 1: add Prettier, format everything, nothing else. PR 2: add ESLint with `react-hooks` and turn on `noUnusedLocals` and `noUnusedParameters`; fix the 28 errors (`Dashboard.tsx:4, 24, 41, 110`; six unused props in `DeviceTable.tsx:12`; unused `RefreshCw` imports in seven files; `PortGrid.tsx:8, 40`; `Usage.tsx:127`; and others). Add both to PR validation.
- Done when: `npm run lint` and `npm run format:check` pass in CI.

**W2. Split `Dashboard.tsx`.** It holds about 40 `useState` values: device list, add, enroll, health, remove, monitoring, audit, theme, account menu, search, and the page switch. Split into `AppShell` (top bar, sidebar, theme), `useDevices` (load, add, remove, enroll, health), and `PageRouter`. Mount `NetworkStateProvider` once here (roadmap N5) so the device list has one source. Done when: no file in `web/src` has more than about 12 `useState` calls and behaviour is the same in the click audit.

**W3. One data hook.** 30 components run their own `setInterval`, each with hand-written loading and error state; 53 calls still use `apiFetch` with manual `r.ok` handling next to 241 `apiJSON` calls. Add `useApi(path, {pollMs})` (loading, error, data, reload; pauses when the tab is hidden) and move components over page by page. Done when: `setInterval` appears only inside the hook.

**W4. One "needs you" number.** The bell badge is counted in the browser from device status and drift (`Dashboard.tsx:111`), while the Home card shows the server attention feed. They can disagree. Use the attention feed count for the bell. Done when: bell count equals the number of cards on Home.

**W5. CSS layers.** `styles.css` (85 KB) and `theme.css` (49 KB, "a later-loaded visual layer") define 124 of the same selectors, so the final look depends on load order. About 100 classes have no user in `web/src` (for example `home-*`, `stat*`, `device-head`, `firmware-flow`, `fp-edit*`). Fix: for each shared selector merge into one rule, delete unused classes (check dynamic names such as `tone-*`, `status-*` and `ui-btn-*` before deleting). One PR per CSS file. Done when: no selector is defined in both files and screenshots are unchanged.

**W6. Page keys match what the user sees.** Done 2026-11-15. `nav.ts`: the Wi-Fi page is key `configuration` at `/configuration`; Home is `overview`; app Settings is key `settings` at `/preferences` while device settings is `deviceSettings` at `/settings`; Checks is `monitoring`. Rename keys and paths to the visible names and keep redirects from the old paths. Low priority.

**W7. Stale words.** `Dashboard.tsx:54`: Addresses subtitle ends "Read-only", but the page adds, changes and removes reservations. Check every subtitle in `headings` against what the page can do. Server errors shown as-is are technical for a newcomer, for example "could not open a verified SSH session to the device" (24 places) and "could not open an rpcd session on the device". Map error codes to plain sentences in one web file ("OpenManage could not reach this device. Check it is on and try again."). Done when: no server message with "SSH", "rpcd" or "UCI" reaches a simple-mode screen.

**W8. Demo data cannot drift.** `demo.ts` (302 lines) hand-copies API answers. Type each answer with the types in `types.ts` so a changed field fails the build.

**W9. First web unit tests.** Done: Vitest (`npm test`, runs in PR validation); first tests cover the seven pure files. Add Vitest and test the pure files first: `ipamFix.ts`, `floorplan/geometry.ts`, `outcomes.ts`, `guidance.ts`, `timezone.ts`, `ui/format.ts`, `ui/time.ts`.

**W10. Screens for package removal and the advisor radio plan (decision D3).** Two built routes have no screen: `/api/devices/{id}/package-removals` (firmware step 5c) and `GET /api/wifi/advisor/radio-plan`. Two PRs. (1) Done: placement, layout and copy are in [ui.md section 10](../ui.md#10-w10-screens-package-removal-and-radio-plan-placement-decided-2026-11-15). Was: an Opus design step decides where each belongs in the web (page, tab, wording in simple mode) and writes it into `docs/ui.md` or the topic doc; no code. (2) A Sonnet PR builds both screens with the kit, typed-name confirmation for removal as the API requires, and plain wording. Done when: both routes have a caller in `web/src`, the route/caller test from A1 passes, and the click audit reaches both screens.

## 5. Owner decisions

Answered by Nishant on 2026-11-15.

- **D1. nrsyncd: rebuild through package sources.** Remove the install routes now, keep the suggestion where it shows today, rebuild the install later as a package source. See A2.
- **D2. Old single-setting change path: okay.** Move hostname into the batch editor and retire `config_changes.go`, `ChangeSettingPanel.tsx` and `ConfigModal.tsx` as part of the settings rework (plan.md, central settings).
- **D3. Routes with no screen: build the screens.** One PR to build them in the web; an Opus design step decides where they go. See W10.
- **D4. Fewer ways to change Wi-Fi: okay.** Simple mode gets one entry ("Make my Wi-Fi better", already planned under guided care) plus Auto channel. Roaming profile, Learned roaming, Advisor apply, Shared Wi-Fi and Template copy move under Advanced. Plan this together with the guided-care "make my Wi-Fi better" slice.
- **D5. Package layout: okay, put the split in the plan.** Keep one Go package while the fixes land. Right after slices A, B and C are merged, do the split: pure planners (address plan, VLAN plan, advisor, Wi-Fi optimize planning) move into sub-packages with no behaviour change. Tracked in plan.md under Code cleanup.

## 6. Not problems

- Ignored database errors in `firmware_rollout_controller.go:641-707` are last-resort pauses after another failure; they are deliberate.
- `GET` routes without a role check (`/api/devices`, `/api/wifi-clients`, `/api/floor-plan`, `/api/wifi/advisor`, monitoring history) are meant for every signed-in role, as the docs say.
- Long requests already extend their write deadline; B3 is about making that hard to forget.
- The UI control gate (`scripts/ui-control-gate.sh`) works and should stay.
