# Easy tasks for an outside agent (DeepSeek)

Part of the [plan](../../plan.md) · source: [code review 2026-11-15](../reviews/code-review-2026-11-15.md)

Written 2026-11-15 against `main` at `15ae382`. Every task is small, mechanical and bounded. Tasks T1-T5 only ADD test files. T6 and T7 are tiny source edits. Do ONE task per PR, in any order. Do not combine.

**Status 2026-11-19: T1-T7 all merged (#563 #567 #572 #574 #575 #578 #579). Nothing left to do; file kept as the record.**

## Global rules (break one = stop and report, do not guess)

1. **One task, one branch, one PR.** Branch name: prefix `ext/` then the function, e.g. `ext/test-guest-bot-helpers`, `ext/nrsyncd-unused-cache`. NEVER put "claude", "deepseek", "ai" or "agent" in a branch name.
2. **Before starting:** list open PRs (`gh pr list`) and recent merged ones. If any touches the same file or topic, stop. If the task is under `web/`, also stop when ANY open PR touches `web/` (a Prettier/ESLint PR, W1, rewrites every web file and will conflict).
3. **Branch from latest `main`.** Never commit to `main`. Never force-push. Never rewrite someone else's branch.
4. **Never delete code** unless the task lists it by name. Never rename, move or reformat code you were not told to touch. No drive-by fixes. If you spot a bug, write it in the PR body and leave it.
5. **Never touch:** `permissions.go`, `device_gate.go`, `staged_apply.go`, anything in firmware (`firmware_*.go`), VLAN (`vlan_*.go`, `network*`), restore/backup writers, migrations, `.github/`, `go.mod`, `go.sum`, `web/package.json`, lockfiles, `LICENSE`, `AGENTS.md`, `CODEQUALITY.md`, any shared helper (`helpers.go`, `locks.go`). Never change apply, rollback, or device-write logic. Never contact a real device. Never put real keys, IPs or passwords in tests; use fake values.
6. **Test tasks must not edit non-test files.** If a test fails because the code looks wrong, DO NOT fix the code. Assert what the code does today, and note the oddity in the PR body.
7. **Checks before pushing (all must pass, paste the tail of each in the PR body):**
   - `mkdir -p cmd/openmanage/web/dist && touch cmd/openmanage/web/dist/index.html` (empty file, not committed)
   - `gofmt -l cmd/openmanage` prints nothing
   - `go vet ./...`
   - `staticcheck ./...` (`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2`)
   - `go test ./cmd/openmanage` (tests that need PostgreSQL skip themselves without `OPENMANAGE_TEST_DATABASE_URL`; that is fine)
   - `deadcode ./...` prints nothing (`golang.org/x/tools/cmd/deadcode@v0.52.0`)
   - For `web/` tasks also: `cd web && npm ci && npx tsc -b && npm run build`, then from the repo root `scripts/ui-control-gate.sh` (must pass without `--update`).
   - Run only the failing test while fixing (`go test ./cmd/openmanage -run TestName`), then the full suite once.
8. **CI must be green on the exact final head** (`validate`, `static-analysis`, `go-vulnerability-scan`, `frontend-dependency-audit`; ignore only the CodeQL "not enabled" failure). On a red or cancelled check: read the job log, fix the cause. Never blind re-run. A cancelled check is usually a sibling job that really failed.
9. **Never merge, never mark ready.** Open every PR as a DRAFT with title prefix `[ext]` (e.g. `[ext] Tests: guest bot timing helpers`). Report the link and stop. Claude reviews each PR against this file (see "Review before merge"); only then is it marked ready and merged under the normal merge rule.
10. **plan.md:** a task's own text says whether to edit it. If yes, change ONE line only, at the end of the "Code cleanup" bullet. Otherwise do not touch it.
11. **PR body** starts with these two lines exactly:
    `<!-- claude-projects-attribution: {"github_login":"NishantJh"} -->`
    `_Requested by **Nishant** · [project thread](https://claude.ai/code/project/chan_018zqtLmZgdbNAMPn1BXabqE?thread=cmsg_018zqtLmZgdbNAMPn1BXabqEAhN9P2RLvgR65C1aMh6CaM)_`
    Then: task id, files changed, check output tails, anything odd found, "no behaviour change".
12. **Style for tests:** Go table-driven tests, package `main`, standard `testing` only, no new dependencies, file name `<topic>_test.go` (new file, do not append to existing test files). One `t.Run` per case. Read the function first; copy its real behaviour, do not invent.
13. **Report format (caveman, terse):** list per task: `Tn: PR link, checks green/red, notes`.

## Review before merge (Claude does this, not the external agent)

For each `[ext]` PR, check against this file before it leaves draft:
1. Branch starts `ext/`, title starts `[ext]`, PR was a draft, attribution lines present.
2. `git diff --stat`: only the files the task names. Test tasks (T1-T5): only new `*_test.go` files, zero non-test lines changed. T6: only `wifi_clients.go` and `main.go` plus one plan.md line. T7: one line in `Dashboard.tsx`.
3. Diff contains no deletions beyond what the task lists, no reformatting, no change in a forbidden file (rule 5).
4. Tests assert real current behaviour (not weakened, no skipped tests, no `t.Skip`, no commented-out cases); run them locally.
5. All CI checks green on the final head; check output tails in the PR body are real.
6. Mark ready and merge only if all of the above pass and no conflicts; otherwise comment what to fix.

## T1. Tests: guest bot timing helpers (DONE 2026-11-19, #563)

- Goal: cover two pure functions with 0% coverage.
- Read: `cmd/openmanage/guest_bot.go:233` (`nextGuestBotBackoff`), `:474` (`formatGuestLifetime`), and the constant `guestBotRetryMax`.
- Create: `cmd/openmanage/guest_bot_helpers_test.go`.
- Cases: backoff doubles (1s to 2s), caps exactly at `guestBotRetryMax`, a value already above the cap returns the cap; lifetime `time.Hour` gives `1h`, `90*time.Minute` gives `90m`, `24*time.Hour` gives `24h`, `45*time.Minute` gives `45m`.
- Do NOT touch: `guest_bot.go`.
- Done when: new test passes; `go test ./cmd/openmanage -run 'GuestBot|GuestLifetime'` green; coverage of both functions 100% (`go test ./cmd/openmanage -coverprofile=/tmp/c.out && go tool cover -func=/tmp/c.out | grep -E 'nextGuestBotBackoff|formatGuestLifetime'`).

## T2. Tests: settings grant list and template section check (DONE 2026-11-19, #567)

- Read: `cmd/openmanage/config_change_batch.go:818` (`batchGrantObjects`), `cmd/openmanage/device_template.go:889` (`templateSectionExists`), and the types `settingField` and `uciConfig`.
- Create: `cmd/openmanage/settings_helpers_test.go`.
- Cases: `batchGrantObjects` with no fields returns an empty list; one config gives `[[name read] [name write]]`; two fields in the same config give one pair; several configs come out sorted by name (`dhcp` before `wireless`). `templateSectionExists` true for an existing `wireless.<section>` key, false for a missing one, false for a nil map.
- Do NOT touch: `config_change_batch.go`, `device_template.go`.
- Done when: both functions 100% covered, suite green.

## T3. Tests: device error to HTTP status mapping (DONE 2026-11-19, #572)

- Read: `cmd/openmanage/config_snapshots.go:77` (`targetError`) and `cmd/openmanage/config_change_batch.go:438` (`settingsReadError`).
- Create: `cmd/openmanage/target_error_test.go`.
- Cases: one row per sentinel error (`errTargetNotFound`, `errTargetNotPrivate`, `errTargetNotEnrolled`, `errTargetKeyUnavailable`, `errTargetDecrypt`, `errTargetBadCredential`), asserting the exact status code and message the code returns today. Include a wrapped error (`fmt.Errorf("x: %w", errTargetNotFound)`) and an unknown error (see the default branch). For `settingsReadError`: sentinel errors give the same answer as `targetError`; an unknown error gives 502 and the "could not read current settings" message.
- Do NOT touch: either source file. Assert the messages exactly as they are; do not "improve" wording.
- Done when: both functions fully covered, suite green.

## T4. Tests: small pure helpers (DONE 2026-11-19, #574)

- Read and cover, one `t.Run` group each: `qualificationIDs` (`firmware_rollout_controller.go:250`, returns IDs sorted ascending, empty input gives empty non-nil slice), `d0name` (`auto_channel_run.go:403`, empty list gives "An access point", else first decision's `Radio.DeviceName`), `floorImage.geometry` (`floor_plan_image.go:72`, keeps X, Y, WidthM, Crop and drops every other field), `digestServerTime` (`digest.go:53`, fixed `time.Date(2026, 11, 2, 9, 5, 0, 0, time.UTC)` gives `Mon 2 Nov 09:05 UTC`).
- Create: `cmd/openmanage/small_helpers_test.go`.
- Do NOT touch: the four source files. This file is read-only context for firmware code; you only call the function.
- Done when: all four 100% covered, suite green.

## T5. Tests: client diagnosis roam filter (DONE 2026-11-19, #575)

- Read: `cmd/openmanage/client_diagnosis.go:303-345` (`diagEvent`, `diagRoams`).
- Create: `cmd/openmanage/client_diagnosis_roams_test.go`.
- Cases: empty events gives empty non-nil slice; events before `since` are dropped; non-roam kinds are ignored; a connect followed by a roam produces what the function produces today (read the loop, then assert real output with fixed `time.Date` values). Cover every branch you can see.
- Do NOT touch: `client_diagnosis.go`.
- Done when: `diagRoams` coverage is 100% or the uncovered branch is named in the PR body with a reason.

## T6. Remove the unused nrsyncd neighbour cache (review item A2b, first bullet) (DONE 2026-11-19, #579)

- Background: after the install routes were removed, `nrsyncdNeighbors` is filled on every client poll (one extra SSH read per access point per poll) but nothing reads it.
- Steps (only these):
  1. `cmd/openmanage/wifi_clients.go`: remove the `nrsyncdNeighbors` type and its `set` and `forget` methods (about `:373-396` and `:1016`), the line `nrsyncdData := a.readNrsyncdNeighbors(...)` and its comment (about `:514`), and the block `if nrsyncdData != nil { a.nrsyncdNeighbors.set(...) }` (about `:551`). Line numbers drift; match by name.
  2. `cmd/openmanage/main.go`: remove the field `nrsyncdNeighbors nrsyncdNeighbors` and its comment (about `:61`) and the `a.nrsyncdNeighbors.forget(id)` call (about `:1066`).
  3. Keep `readNrsyncdNeighbors`, `nrsyncdNeighborsOperation` and `nrsyncdStatusHandler` in `nrsyncd_status.go`: the status route still uses them.
- Do NOT touch: `nrsyncd_status.go`, `wifi_consistency.go`, the status route, anything outside the three removals above. Do not remove `session.Close()`.
- Done when: `grep -rn nrsyncdNeighbors cmd/` shows only `nrsyncdNeighborsOperation`; build, vet, staticcheck, `deadcode`, and the full test suite pass; the client poll still calls `session.run(wifiClientsOperation)` then `session.Close()` (unchanged order).
- plan.md: add `A2b (unused nrsyncd cache removed)` to the Done list of the Code cleanup bullet. One line.

## T7. Addresses page subtitle says "Read-only" but the page writes (review item W7, first part) (DONE 2026-11-19, #578)

- **Web task: rule 2 applies. Stop if any open PR touches `web/`.**
- File: `web/src/components/Dashboard.tsx` line `ipam:["Addresses", "...Read-only."]` (about `:54`, in the `headings` object).
- Change: replace the second string with `"Which IP addresses your network uses, and where each one comes from. Add, change or remove reservations here."` and nothing else. Leave the `roleText` line (`"Read-only"` for the viewer role, about `:113`) alone; it is correct.
- Do NOT touch: any other heading, any other line, any reformatting. The file has very long lines on purpose of history; do not reflow.
- Done when: `git diff` shows one changed line; `npx tsc -b`, `npm run build` and `scripts/ui-control-gate.sh` pass.

## NOT for this agent (another thread or needs design)

C3 (handler boilerplate), C4 (fleet run engines), B4 part 2 (web `can()`), W1 (Prettier/ESLint, must run alone), W2/W3 (Dashboard split, data hook), W5 (CSS dedupe, dynamic class names), W9 (Vitest, adds web dependencies; wait for W1), D5 planner split, nrsyncd install rebuild (A2 step 2), the 60 s digest retry logic, anything touching device writes, firmware, VLAN, staged apply, the device gate or permissions.
