# Handoff: faster Go tests (ext agent)

Written 2026-11-24 against `main` at `eed690c`. Measured locally (Postgres 16, `go test -count=1 ./...`, no race): **354 s**, all in the one package `cmd/openmanage` (439 files, 78k lines code, 45k lines tests). 26 tests take 191 s (54%); 1300 others take about 160 s. No `t.Parallel` anywhere. CI runs `go test -race -timeout 15m ./...` on every Go PR (`.github/workflows/pr-validation.yml:209`). Tests use a schema per test (`enrollment_failure_test.go:143-172`) so parallel DB tests are possible.

## Rules (break one = stop and report)
1. Branch `ext/<function>` from latest `main` (e.g. `ext/test-fake-clock`). No "claude", "glm", "ai", "agent" in names. One PR per phase step (phase 3: one PR per area).
2. Before starting: list open and recently merged PRs. Stop if one touches the same files. Merge queue is busy: open DRAFT only, title `[ext] ...`, never mark ready, never merge. Claude reviews and merges.
3. Do not change what tests assert, skip tests, or weaken them. Behaviour of shipped code must not change (phase 1 adds injectable clocks with real defaults).
4. Never touch `.github/` (phase 4 only: the Go test step), `go.mod`, `LICENSE`, `AGENTS.md`, migrations.
5. Local gates before opening: `gofmt -l`, `go vet ./...`, full `go test ./...` with local Postgres 16 (`OPENMANAGE_TEST_DATABASE_URL`, empty `cmd/openmanage/web/dist/index.html`), staticcheck + deadcode as CI. Paste the before/after wall time in the PR body (`go test -json` per-test Elapsed).
6. Docs in place, never appended: `docs/device-data.md` only if stored data changes (say "no change"). `plan.md`: one line only, in the Code cleanup bullet. PR body starts with the attribution lines the other handoffs use.
7. CI green on the exact final head; red = fix the cause, no blind re-run.

## Phase 1: fake clock in the slow tests (save ~170 s, about 3 min)
First find the real wait: run one test with `-v -run TestPoolChangeOverSSH` and a goroutine dump or `-cpuprofile`/trace; the 5 s multiples (5.0, 5.5, 10, 15 s) point to fixed waits in the apply/verify/undo path (see `dhcp_reservation_changes.go:608` `runReservationOnDevice`, `apply_health.go`, `config_changes.go:27` `changeStepTimeout`, the auto-run path in `ipam_auto_run.go`). Make each wait a package var or struct field (default real value), set small in tests. Slow tests (seconds, file:line):
- 25.7 `TestAutoRearmKeepsTheDailyCount` ipam_auto_db_test.go:842
- 15.7 `TestAutoUndoRestoresAndIsNotRetried` ipam_auto_db_test.go:546
- 15.0 `TestReservationApplyAddEditRemoveOverSSH` dhcp_reservation_run_test.go:239
- 15.0 `TestPoolChangeOverSSH` ipam_auto_test.go:198
- 10.7 `TestStaleRuleRemovesAfterGraceAndUndoRestores` ipam_stale_auto_test.go:145
- 10.7 `TestAutoUndoRestoresPool` ipam_auto_db_test.go:639
- 10.6 `TestStaleUndoNeedsClientImpactAck` ipam_stale_auto_test.go:204
- 10.5 `TestAutoAtMostOneChangePerPassAndDailyCap` ipam_auto_db_test.go:461
- 10.0 `TestReservationApplyRevalidatesLANSubnet` dhcp_reservation_run_test.go:359
- 6.2 `TestAutoRestartSafety` ipam_auto_db_test.go:505
- 5.7 `TestAutoReservationForFixedIPInPool` :239 · 5.6 `TestAutoRuleSettingsAndRoles` :698 · 5.6 `TestAutoPoolExclusionAtTheEdge` :396 · 5.6 `TestAutoWaitsForEveryDHCPHostsLeases` :787 · 5.6 `TestAutoLiveLeaseWaitsAndNotifies` :299 · 5.6 `TestAutoUndoRefusedWhenRouterDiffers` :664 · 5.5 `TestAutoUnrecordedRollbackIsNotRetried` :813 · 5.5 `TestAutoRollbackIsNotRetried` :439 (all ipam_auto_db_test.go)
- 5.0 `TestReservationVerifyFailureRollsBack` dhcp_reservation_run_test.go:305
- 2.9 `TestWifiSwapScript` wifi_package_upgrade_test.go:421
- 2.1 `TestFirstRunSetupRateLimit` first_run_setup_db_test.go:111 (300 ms real sleep at first_run_setup.go:149)
- 1.4-1.8 `TestResumeRefusedWhenFlashMayHaveBeenSent` :155, `TestResumeKeepsStartedCanaryAndGatesNextBatch` :186 (firmware_rollout_resume_test.go)
- 1.4 `TestLoginLimitsPerUserAndCSRFBinding` auth_hardening_test.go:61
Also 8 `time.Sleep` in non-test code (`firmware_upgrade.go:897`, `first_run_setup.go:149`, `main.go:810`, `vlan_path.go:728`, `guest_pass_keys.go:212` ...) and 13 in tests: replace with injected waits where a test depends on them.
**Done when:** each of the 26 under 1 s; full suite under about 190 s; shipped defaults unchanged (show diff of default values).

## Phase 2: t.Parallel + shared-global check (save about 1.5-2 min)
1. List package-level mutable vars the tests set (`grep -n "^var " *.go` plus tests assigning them); tests that set one stay serial or get the var moved into the `app`/deps struct.
2. Add `t.Parallel()` to pure tests first (no DB, no globals), then DB tests that use a private schema. Run `go test -race -count=3 -shuffle=on` locally, must be stable.
3. Tune: `go test -p`/`-parallel` in CI to runner cores (2 runners).
**Done when:** `-race -shuffle=on -count=3` green, wall time down at least 40% on the remaining 1300 tests.

## Phase 3: split the package by area (one PR per area)
Goal: `cmd/openmanage` shrinks; each area gets its own package, own test binary, own test cache. Order (cleanest seams first, matches store buckets in `docs/device-data.md`): `addressplan`/`connections`-style pure logic already split, then (1) `ipam` (ipam_*.go, dhcp_reservation_*), (2) `vlan` (vlan_*.go), (3) `wifi` (wifi_*.go, roaming_*, auto_channel*), (4) `firmware` (firmware_*, package_*), (5) `guest` (guest_*), (6) `ha`/`chat`/alerts, (7) `settings` (config_change*, shared_settings, secret_change). Rules:
- One area per PR, move files with `git mv`, no behaviour change, no renames of exported behaviour. Tests move with their code.
- Shared helpers (device session, store access, fake SSH router in tests) go to small internal packages first (`internal/devsession`, `internal/testfake`), as their own PR before the areas that need them.
- No import cycles: areas depend on the store/session packages, never on `main`. `main.go` only wires.
- Update `.deadcode-allow` paths; keep `ui-nav-test` and the e2e smoke green.
**Done when (per area):** `go build ./... && go test ./...` green, package count +1, `main` package smaller by that area's lines. **Total est. save:** no-race PR runs drop to the changed areas only once phase 4 lands; full compile drops to incremental.

## Phase 4: CI tests only changed packages + dependents (after phase 3 only)
In `pr-validation.yml` (workflows PR, ask first): compute changed Go files, map to packages (`go list -json`), add reverse deps (`go list -deps` inverse or `go-test-changed` style script in `scripts/`), run `go test -race` on that set; full `./...` on `main` and nightly. Keep `GOCACHE` between runs on the self-hosted runners (check it is not wiped). Docs/web-only PRs unchanged (already skipped).
**Done when:** a one-area PR runs only that area plus dependents (log shows package list); a change to a shared package runs everything. **Est. save:** typical Go PR from about 6 min (no race) to 1-2 min.

## Report format
`Phase n: PR link, before/after seconds, notes`.
