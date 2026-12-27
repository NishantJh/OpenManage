# Agent and contributor rules

Read [plan.md](plan.md) before you plan work. It holds the status of every feature and the open items. Project docs: [docs/README.md](docs/README.md). Developer docs: [docs/dev/README.md](docs/dev/README.md).

## Branches and pull requests

- Never commit to `main`. Branch from the latest `main`.
- Name branches by what they do, for example `fix/wifi-roam-rollback` or `docs/release-guide`. Never use `claude` or `codex` in a name.
- One PR per area. One commit per task. Open PRs as drafts first.
- Update docs in the same PR as the change:
  - user page in [docs/features/](docs/features/)
  - design doc in [docs/dev/design/](docs/dev/design/)
  - [docs/dev/device-data.md](docs/dev/device-data.md) if the change adds a stored fact
  - the status line of the matching section in [plan.md](plan.md)
- Do not merge unrelated work. PR text: summary, rationale, security notes, test results, rollback or data-loss notes.

## CI

- Fix real failures. Do not re-run a failed job without a cause. A proven infrastructure flake is the only exception. Say so in the PR.
- A cancelled job is often a fail-fast from a sibling. Open the sibling.
- Merge only when every check on the final head SHA is green.
- Heavy PR jobs run only when the PR has the `ci-go` label. The runner has room for one labelled PR at a time. Re-run with the label list from the last push: push or re-label instead.
- Docs-only PRs skip the test suites. Workflow changes run actionlint only.
- Never run PR code or PR workflow definitions on the persistent runner. Never use `pull_request_target` to run PR code.
- Details: [docs/dev/development.md](docs/dev/development.md).

## Code invariants

- Typed operations only. No generic shell, no arbitrary remote command, no raw package-manager command.
- Never log, commit or put in audit details: passwords, session tokens, private keys, the encryption key, RADIUS secrets, CSRF tokens, backup contents, sensitive command output. Use generated test keys and fake credentials in fixtures.
- Secrets are encrypted at rest. Backups are encrypted in `device_backups`. Password re-check is only for factory reset, restore, own-password change and turning off two-step login. Do not add it to other actions; the session, role and typed device name are the guard.
- SSH enrollment needs an independently verified host-key fingerprint.
- Migrations are additive and restart-safe. Use the next free number under `cmd/openmanage/migrations/`. Never add a `DROP CONSTRAINT` and `ADD CONSTRAINT` pair for a status list. Explain whether a rollback loses data.
- Consumers read only the store. Do not fetch from devices in a page handler.
- Treat inventory addresses as untrusted. Bound network calls with timeouts and cancellation.
- Keep browser secrets out of local storage.

## Device safety

- Nothing changes on a device unless the user starts it, or an opt-in rule the user set is running.
- Preview, then backup, then apply, then read-back. Roll back on loss of contact: 60 s for normal writes, 5 min for Wi-Fi link changes.
- Never disconnect clients, change SSIDs or passwords, or rejoin networks without explicit opt-in.
- Switches are never configured.
- IP address changes for connected clients need per-change opt-in.
- Firmware: follow [docs/dev/design/firmware.md](docs/dev/design/firmware.md). One canary, at most two flashes at once, pause on any warning. Never claim automatic rollback on single-partition hardware.
- A failed automatic change is not retried.

## Lab runs

- Never set, change or delete the root password on a lab device. A test that needs one: ask Nishant.
- Never remove `om_lab_key` or rewrite `authorized_keys`. Remove test keys by key blob, never by comment.
- End every lab run by proving that `om_lab_key` login still works.

## Feature rules

- A feature is done when a user can find its UI path and the lab run passes end to end through the UI. Gates in `cmd/openmanage/*_gate.go` stay closed until that row passes.
- Findings must be general. Detect device state. Do not hardcode a lab device, address or name.
- No history in docs. Write what is true now and what future work needs.

## UI

- Changes under `web/` follow [docs/dev/ui.md](docs/dev/ui.md).
- Every UI PR attaches side-by-side images (mockup left, build right) at 1440 and 390, light and dark, Fine-tune closed and open where they differ. List every "Differs from mockup" item in the PR body.
- The PR may merge automatically only when that list is empty and the layout guard passes.

## Review

- For a change that needs an independent review, run a read-only reviewer on the exact PR diff. Resolve every blocker and should-fix finding before you call the PR ready.
- The review does not replace the lab and real-device checks in [plan.md](plan.md).

## Checks

- Frontend: `cd web && npm ci && npm run build`
- Backend: `go test ./...; go vet ./...; staticcheck ./...`. `deadcode ./...` must print nothing.
- Format: `gofmt -l cmd/openmanage/*.go` must print nothing.
- Container: `docker build -t openmanage:local .` (CI prepares the embedded frontend first).
- PostgreSQL tests run only when `OPENMANAGE_TEST_DATABASE_URL` is set.
- Full list and tools: [docs/dev/development.md](docs/dev/development.md) and [docs/dev/testing.md](docs/dev/testing.md).

## Style

- Plain, short sentences. Google developer docs style. Keep docs short.
- End every task with a short report: files changed, checks run with exact commands and results, CI run for the exact head SHA, and anything not verified.
