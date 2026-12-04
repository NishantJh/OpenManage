# Instructions for coding agents and contributors

Read [plan.md](plan.md) before planning work and the quality standard below before any change. Any change under `web/` must follow [docs/dev/ui.md](docs/dev/ui.md) (14 principles, development rules, element checklist); list any exception with a reason in the PR body. Every UI PR also attaches side-by-side images (mockup left, build right) at 1440 and 390, light and dark, including the stress demo, lists every "Differs from mockup" item in the PR body, and may auto-merge only when that list is empty and the layout guard is green (UI v3 audit section 3). User docs: [docs/README.md](docs/README.md); topic designs and dev docs: [docs/dev/](docs/dev/README.md). This file is the repository guide; where they overlap, this file wins.

## Design skills

- `.claude/skills/frontend-design` and `.claude/skills/ui-ux-pro-max` (project-only, load for UI/UX work only). Our mockups (docs/mockups/ui-v3/) and design rules (docs/dev/ui.md) win over skill style advice. `webapp-testing` (Playwright helper) is for UI checks; repo scripts/ui-*.mjs stay the CI source of truth. Motion skills from emilkowalski/skills (animate, choreograph, review-animations, etc.; MIT, `.claude/skills/emil-LICENSE`) apply to UI motion; respect reduced motion. Never use ui-ux-pro-max `--preview` (loads Google Fonts CDN).

- Doc skills (original, short, no scripts): `prd-spec-writer`, `readme-setup`, `writing-adr-diagrams`, `google-docs-style` (summary of the Google style guide, CC BY 4.0). Load only for docs/spec/README/ADR work. Project doc rules win: docs short, edited in place never appended, README -> docs/README.md -> docs/features/<feature>.md -> docs/dev/design/<topic>.md, plain words.

## Workflow

- Never commit to main. Branch from latest main, make a focused change, run checks, open a PR.
- Before editing, inspect the relevant code, tests, migrations, Compose config and CI. Prefer the smallest change.
- Batch related edits before pushing: branch-push CI cancels superseded runs.
- NEVER merge a PR until every check on its final head SHA is finished and green: validate, static-analysis, go-vulnerability-scan, frontend-dependency-audit (ignore only CodeQL "not enabled"). Pending, queued, cancelled or red = not ready. GitHub cannot enforce this (private free-plan repo has no branch protection), so the agent must verify with the check-runs of the exact head SHA, then merge. A red check after a push means fix, not merge.
- After a merge, verify the merge commit and its own CI run, then audit major changes. Never claim a check passed unless its run for that commit passed. Check the run for the exact PR head before calling a PR ready.
- Keep user-facing updates minimal: report only when the owner must decide or act. No status chatter or echoing of CI/review notifications.
- One PR per area (e.g. all audit fixes of one page group, or one feature), with one commit per task: every PR costs a full CI run and plan.md edits clash. Small docs/infra/tiny fixes batch into one PR too. External-agent handoffs follow this rule.
- Do not merge unrelated work. PR descriptions: summary, rationale, security considerations, test results, operational impact, rollback/data-loss notes.

## Project constraints

- Backend: Go HTTP server, PostgreSQL via pgx, SQL migrations embedded under cmd/openmanage/migrations/. Frontend: React + TypeScript under web/, built by CI into cmd/openmanage/web/dist/ and embedded.
- Deployment: compose.yaml (image-only; users `docker compose pull && up -d`), compose.build.yaml (dev build override), Dockerfile, .env.example. Production is Docker Compose in a Proxmox LXC; WSL2 is for tests. ghcr.io/nishantjh/openmanage is published nightly (only if main changed) and on `v*` tags, not per push; the server pulls it via OPENMANAGE_IMAGE and never builds.
- Stay lightweight: one app plus PostgreSQL. No Redis, worker or other runtime service without a specific requirement and documented trade-off.
- Migrations additive and restart-safe; explain old/new app interaction and whether rollback loses data.
- Sanitize API errors. Never log credentials, session tokens, private keys, encryption keys, RADIUS secrets, CSRF tokens, backup contents or sensitive command output.
- Backups are stored encrypted in PostgreSQL (device_backups). Any restore path re-checks the administrator's password.
- SSH enrollment needs an independently verified host-key fingerprint and OPENMANAGE_ENCRYPTION_KEY. Never return stored private keys. No arbitrary remote-command execution.
- Never put secrets in Git, fixtures, test output, PR text or audit details. Use generated test keys and fake credentials.
- Treat inventory addresses as untrusted. Bound network operations with timeouts and cancellation, and document the targets a feature can reach.
- Keep browser-side secrets out of local storage; do not persist private-key material beyond enrollment.

## Invariants

### Desired package sets (firmware Steps 5a-5d)

Per-device, admin-edited through the Firmware page, immutable audited revisions. 5d exposes the current set, official additions, stock-default removals, confirmed custom-source tracking (pinned or latest), and the latest 50 revisions; restore creates a new revision. UI edits are intent-only and never contact devices or install/remove packages. 5a stores intent only. 5b snapshots the selected revision into each firmware plan, adds only target-feed-available official packages, removes only target-release stock defaults, and resolves custom sources to exact source ids/versions for post-flash reporting. 5c adds an administrator-started typed removal job: exact device and package-name confirmation, explicit apply-now acknowledgement, user-installed-only scope, protected-package denylist, fixed apk/opkg commands, audit and result verification. Plan creation and post-flash checks never install or remove packages. Keep package names validated, package-source references typed, and never expose a generic shell or package-manager command.

### Staged firmware rollout invariants

Follow plan.md Section 5 and docs/dev/design/firmware.md. Require recorded physical-hardware upgrade/recovery qualification, immutable campaign preview, one canary, warning-free immutable plans, fully successful and acknowledged canary verification before batches, explicit admin confirmation for every device, per-campaign flash concurrency of one or two (never above two), and automatic pause on any warning/failure/ambiguous state. Cancellation only before a device job starts; after flash_sent_at never claim cancellation or retry. Preview plans use the exact inventory manifest and desired-package-set revision captured by the draft, reject stale device/inventory/intent snapshots, persist a digest of each complete plan, and commit all plans plus the audit event atomically. Never substitute the current desired-set revision for the captured one. Reuse the existing single-device firmware job; never issue a second flash after flash_sent_at or retry automatically. A qualifying record must be physical hardware, include the required upgrade checks and a successful UI restore drill (restore from a backup, admin password plus typed device name), and match board/model/source/target exactly within 365 days; QEMU/container success is not qualification. Never bypass name confirmation, warning acknowledgement, backup pinning, image validation or post-reboot checks. One open firmware job per device. `done_with_warnings` is not success. Never claim automatic rollback on single-partition hardware.

### IPAM writes

Plan Section 11 reservations are typed Section 3 writes to `dhcp` host sections on the enrolled OpenWrt DHCP server for the subnets it serves, user-initiated by default. Any change that can move a connected client to a new address needs explicit per-change opt-in. Only opt-in rules may act automatically: the I3b conflict rule (opt-in per router, off by default, only adds a reservation for a fixed-IP device or moves a pool edge, never while a live lease holds the address or a client could be affected), I5 Auto mode (opt-in per router, off by default, only a tagged client's current address already inside its role range, so it can never move a device), and stale-reservation removal (opt-in per router, off by default, user-set days unseen, only with live tracking, a 24 h grace and nothing using the address). All use the same workflow, are rate-limited, notified, audited and undoable, and a failed or rolled-back automatic change is not retried.

## CI and security

- ci.yml runs on trusted pushes to main on the persistent Ubuntu runner (`self-hosted, Linux, X64, openmanage-ci`): gofmt, `npm ci` frontend build, `go mod tidy -diff`, embedded assets, Go tests, Docker build, full smoke test with browser navigation.
- pr-validation.yml runs on PRs on the persistent runner (`CI_RUNNER`): gofmt, vet, staticcheck, `go test -race`, `docker compose config`, Docker build, smoke test, disposable PostgreSQL. Skips heavy steps for docs-only PRs, web checks (control gate, lint, tests, build, layout guard) when nothing under web/ changed, and Go checks (gofmt, vet, staticcheck, deadcode, tests) when no Go/module file changed; any other path (workflows, Dockerfile, compose, scripts) runs everything. A short `scope` job on the persistent runner (composite `.github/actions/change-scope`) decides this first, so docs-only PRs skip `validate` and the three security jobs at job level (skipped counts as passing) and finish in about a minute without queueing for the persistent runners; if `scope` fails, everything runs. Main and scheduled runs always run everything. If the repo is public, PR authors can edit workflow definitions: an in-workflow condition is not a safe boundary for the persistent runner.
- security-checks: PR scans GitHub-hosted; trusted main/scheduled scans on the persistent runner. Dependency-lockfile generator and opt-in OpenWrt lab/VM workflows also use it. publish-image.yml publishes the GHCR image nightly (if main changed) and on `v*` tags on a GitHub-hosted runner only, with provenance and a keyless cosign signature. See docs/dev/development.md.
- dependency-lockfiles.yml: only trusted `main` pushes trigger it; generator has `contents: read` and no persisted credentials; only the separate publish job has `contents: write`, must not install dependencies or run project scripts. Both jobs use the exact triggering `github.sha`; the artifact contains only `go.mod`, `go.sum`, `web/package-lock.json`.
- The repo is private (PRs from the owner only), so PR jobs follow `CI_RUNNER`. If it turns public, move PR jobs back to GitHub-hosted. Every `workflow_dispatch` job targeting the runner gates `github.ref == 'refs/heads/main'`. Never use `pull_request_target` to execute PR code.
- Never run PR workflow definitions or PR code on the persistent runner; every `workflow_dispatch` job targeting it gates `github.ref == 'refs/heads/main'`; never `pull_request_target` to execute PR code.
- Runner accounts stay unprivileged: no blanket passwordless sudo. The QEMU VM test may use only root-owned `scripts/openwrt-vm-net-helper.sh` at `/usr/local/sbin/openmanage-vm-net` with exact-command sudoers entries for `setup` and `cleanup` (docs/dev/development.md). Never make `/dev/kvm` world-writable.
- `frontend-dependency-audit` fails on any high advisory except IDs in `scripts/npm-audit-gate.mjs` (each with reason and removal condition; picomatch GHSA-fc5q-39xc-vjpf until patched).
- Minimal workflow permissions; pin third-party actions to full SHAs when practical.
- CI queue (2 runners only): PR heavy jobs run only for a PR labelled `ci-go`; without it `validate-scope` and `security-scope` fail with "Not queued" (docs-only and workflow-only `.github/` PRs exempt; workflow-only runs actionlint only, on the persistent runner) and heavy jobs are skipped. The merge-queue owner labels ONE PR at a time (head of queue), removes the label when it merges or is parked, then labels the next. Label before the final rebase push or add it after; every push to a labelled PR re-runs. Superseded heads are cancelled per PR. Do not add other labels to a labelled PR while checks run (cancel is guarded, but they re-queue a full run). Re-running a failed run uses the old label list: push or re-label instead.
- A failed or cancelled check means find the cause in the run logs/annotations and fix it. Never just re-run. A "cancelled" check is usually fail-fast from a sibling job that really failed: open that job. Re-run only for a proven infra flake (runner offline, network), and say so in the PR. Install CI tools with a per-job `GOBIN="$RUNNER_TEMP/gobin"`, never the shared `~/go/bin`.
- Check post-merge CI for important changes. Workflow details: this file and docs/dev/development.md.

## Reviews

- Codex review is no longer the reviewer. When a change needs an independent review, run a read-only review subagent on the exact PR diff (the `general` subagent works). Ask for findings with severity, `file:line`, why it matters and a concrete fix; the reviewer must not edit files.
- Resolve every blocker and should-fix finding before calling the PR ready. Record the review result in the PR description or completion report. CI remains the automated gate (gofmt, vet, staticcheck, tests, build, smoke); the review is additional.
- The review covers correctness, safety and rollback, security and secret handling, migration behavior, and test gaps. It does not replace the lab and real-device checks in plan.md.

## Checks (run from repo root)

- Frontend: `cd web && npm ci && npm run build`
- Backend: `go test ./...; go vet ./...; staticcheck ./...` (`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2`); `deadcode ./...` must print nothing (`go install golang.org/x/tools/cmd/deadcode@v0.52.0`)
- PostgreSQL tests run only when `OPENMANAGE_TEST_DATABASE_URL` is set (PR validation sets it).
- Format: `gofmt -w cmd/openmanage/*.go; gofmt -l cmd/openmanage/*.go`
- Container: `docker build -t openmanage:local .`
- Layout guard: `scripts/ui-layout-guard.mjs <base-url>` against a `VITE_DEMO=1` build (PR CI runs it; known findings in `scripts/ui-layout-baseline.txt`, new ones fail; demo `/?stress` and `/?expert`).
- Browser navigation: `scripts/ui-nav-test.mjs` (run by `scripts/smoke-test.sh`; needs Node and Chromium).
- Scripted click audit: `node scripts/ui-click-audit.mjs <base-url> [username] [password]` walks every page, internal link and tab, and fails when a URL changes but the content does not. Needs Playwright and Chromium.
- Restore drill: `scripts/restore-drill.sh`. Lab UI checks: `scripts/ui-add-ap-test.mjs`, `scripts/ui-backups-test.mjs`, run by `scripts/openwrt-lab-test.sh` against a disposable OpenWrt container with throwaway credentials.
- CI prepares embedded frontend assets before Go tests and Docker build; a standalone local Docker build failure is not an app defect until those assets are prepared.

## Migrations
- Each file under `cmd/openmanage/migrations/` runs once and is recorded in `schema_migrations`. Use the next free number (a test rejects new duplicates).
- Never write a `DROP CONSTRAINT` / `ADD CONSTRAINT` pair for a status or kind list: it fails on the day a later migration allows a new value. Add a new constraint under a new name instead.
- A binary refuses to start if the database lists a migration it does not have, so rollbacks to an older image need a database backup restore.

## Completion report

End every task with a short report: what changed (files), checks run with exact commands and results, CI run URL and result for the exact PR head, assumptions and tradeoffs, and anything skipped or not verified. Never claim a check passed without its run.

## Documentation discipline

- plan.md is the single plan (summary, done, planned, tests remaining); update it when milestones change. Keep detail in the topic docs, not in plan.md, and prefer extending a topic doc over adding a file. Work follows its pillar order; section numbers ("Section 3 workflow", "plan.md Section 11") are stable references, not the order. Never remove a built feature without the owner's say-so; moving it in the UI is fine.
- Every new feature or change (design or code) also updates, in the same PR, [docs/dev/ui-redesign.md](docs/dev/ui-redesign.md) (where it goes in the UI, section 1.4) and [docs/dev/device-data.md](docs/dev/device-data.md) (which store bucket each new fact uses, section 9.1), so they fit without breaking the plan (owner rule 2026-11-17).
- A user-visible feature change also updates its page in [docs/features/](docs/features/) (plain words, "instead of the terminal" first).
- Keep docs concise and close to the code. No large source excerpts; explain interfaces, invariants, commands and failure modes.

## Code quality standard

Tradeoff: These guidelines bias toward caution over speed. For trivial tasks, use judgment.

1. Think Before Coding
Don't assume. Don't hide confusion. Surface tradeoffs.

Before implementing:
State your assumptions explicitly. If uncertain, ask.
If multiple interpretations exist, present them - don't pick silently.
If a simpler approach exists, say so. Push back when warranted.
If something is unclear, stop. Name what's confusing. Ask.

2. Simplicity First
Minimum code that solves the problem. Nothing speculative.
No features beyond what was asked.
No abstractions for single-use code.
No "flexibility" or "configurability" that wasn't requested.
No error handling for impossible scenarios.
If you write 200 lines and it could be 50, rewrite it.
Ask yourself: "Would a senior engineer say this is overcomplicated?" If yes, simplify.

3. Surgical Changes
Touch only what you must. Clean up only your own mess.

When editing existing code:
Don't "improve" adjacent code, comments, or formatting.
Don't refactor things that aren't broken.
Match existing style, even if you'd do it differently.
If you notice unrelated dead code, mention it - don't delete it.
When your changes create orphans:

Remove imports/variables/functions that YOUR changes made unused.
Don't remove pre-existing dead code unless asked.
The test: Every changed line should trace directly to the user's request.

4. Goal-Driven Execution
Define success criteria. Loop until verified.

Transform tasks into verifiable goals:
"Add validation" → "Write tests for invalid inputs, then make them pass"
"Fix the bug" → "Write a test that reproduces it, then make it pass"
"Refactor X" → "Ensure tests pass before and after"

For multi-step tasks, state a brief plan:
1. [Step] → verify: [check]
2. [Step] → verify: [check]
3. [Step] → verify: [check]
