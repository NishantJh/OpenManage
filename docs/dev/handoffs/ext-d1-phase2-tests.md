# Handoff: faster Go tests, phase 2 remainder (ext agent)

Written 2026-12-03 against `main` at `99b4f37b`. Spec: the Go test speed plan (phase 2 in this file). Phase 1 and the pure-test part of phase 2 are merged (#894, commit `55ef6fb2`). This is the rest of phase 2 only.

## Status on main (checked 2026-12-03)
- 820 `t.Parallel()` calls already in `cmd/openmanage/*_test.go`.
- 44 `*_db*_test.go` files still have no `t.Parallel()`.
- 51 test files use `t.Setenv`, so they must stay serial (Go forbids `t.Setenv` in parallel tests).
- 283 package-level `var` in non-test `cmd/openmanage/*.go`: audit which ones tests set.
- DB tests use a private schema per test (`newEnrollmentTestDB`, `enrollment_failure_test.go:143`), so they can run in parallel.

## Rules (break one = stop and report)
1. Branch `ext/test-parallel-db` from latest `main`. No "claude", "glm", "ai", "agent" in names. Draft PR, title `[ext] ...`, never mark ready, never merge. Claude reviews and merges.
2. Before starting: list open and recently merged PRs. Stop if one touches the same test files.
3. Do not change what tests assert, skip tests, or weaken them. Do not change shipped code behaviour.
4. Never touch `.github/`, `go.mod`, `LICENSE`, `AGENTS.md`, migrations.
5. Local gates before opening: `gofmt -l`, `go vet ./...`, full `go test ./cmd/openmanage/...` with local Postgres 16 (`OPENMANAGE_TEST_DATABASE_URL`, empty `cmd/openmanage/web/dist/index.html`), staticcheck and deadcode as CI. Paste before/after wall time in the PR body (`go test -json`).
6. Docs: no user-facing change. Say "docs: no change" in the PR body. `plan.md`: one line max, in the Code cleanup bullet.
7. CI green on the exact final head; red = fix the cause, no blind re-run.

## Steps
1. **Global audit.** List package-level mutable vars that tests set (`grep -n "^var " cmd/openmanage/*.go` plus test assignments). A test that sets one stays serial, or the var moves into the `app` or deps struct. List the result in the PR body.
2. **DB tests.** Add `t.Parallel()` to the 44 DB test files that do not use `t.Setenv` or a shared global. Keep each test's private schema.
3. **Stability.** Run `go test -race -count=3 -shuffle=on ./cmd/openmanage/...` locally. Must be green.
4. Do not add `-p` or `-parallel` flags to CI in this PR (that is phase 3/4 territory). Report if CI tuning looks needed.

## Done when
- `-race -shuffle=on -count=3` green locally.
- Wall time on the full package down at least 40% versus main (before/after seconds in the PR body).
- No test skipped, removed, or weakened.

## Do NOT
- Start phase 3 (package split) or phase 4 (CI changes). Report first.

## Report format
`Phase 2 remainder: PR link, before/after seconds, globals found, gate output.`
