# Instructions for coding agents and contributors

Any change under web/ must follow [UIDesignPrinciples.md](UIDesignPrinciples.md) (14 principles, development rules, and the element checklist) for every element it adds or touches; list any exception with a reason in the PR body. Read plan.md before planning work. Read [CODEQUALITY.md](CODEQUALITY.md) before any change: it is the short quality standard (think first, simplicity, surgical changes, verified goals). This file is the repository-specific guide; where they overlap, this file wins. Long-form rules, CI details and check commands: [docs/agent-details.md](docs/agent-details.md). For any UI work, follow UIDesignPrinciples.md. 

## Workflow

- Never commit to main. Branch from latest main, make a focused change, run checks, open a PR.
- Before editing, inspect the relevant code, tests, migrations, Compose config and CI. Prefer the smallest change.
- Batch related edits before pushing: branch-push CI cancels superseded runs.
- NEVER merge a PR until every check on its final head SHA is finished and green: validate, static-analysis, go-vulnerability-scan, frontend-dependency-audit (ignore only CodeQL "not enabled"). Pending, queued, cancelled or red = not ready. GitHub cannot enforce this (private free-plan repo has no branch protection), so the agent must verify with the check-runs of the exact head SHA, then merge. A red check after a push means fix, not merge.
- After a merge, verify the merge commit and its own CI run, then audit major changes. Never claim a check passed unless its run for that commit passed. Check the run for the exact PR head before calling a PR ready.
- Keep user-facing updates minimal: report only when the owner must decide or act. No status chatter or echoing of CI/review notifications.
- Do not merge unrelated work. PR descriptions: summary, rationale, security considerations, test results, operational impact, rollback/data-loss notes.

## Project constraints

- Backend: Go HTTP server, PostgreSQL via pgx, SQL migrations embedded under cmd/openmanage/migrations/. Frontend: React + TypeScript under web/, built by CI into cmd/openmanage/web/dist/ and embedded.
- Deployment: compose.yaml, Dockerfile, .env.example. Production is Docker Compose in a Proxmox LXC; WSL2 is for tests. ghcr.io/nishantjh/openmanage is published nightly (only if main changed) and on `v*` tags, not per push; the server pulls it via OPENMANAGE_IMAGE and never builds.
- Stay lightweight: one app plus PostgreSQL. No Redis, worker or other runtime service without a specific requirement and documented trade-off.
- Migrations additive and restart-safe; explain old/new app interaction and whether rollback loses data.
- Sanitize API errors. Never log credentials, session tokens, private keys, encryption keys, RADIUS secrets, CSRF tokens, backup contents or sensitive command output.
- Backups are stored encrypted in PostgreSQL (device_backups). Any restore path re-checks the administrator's password.
- Desired package sets and firmware: UI edits are intent-only; no generic shell or package-manager command; package names validated, sources typed. Details: docs/agent-details.md.
- Staged firmware rollout follows plan.md Section 5 and docs/firmware-upgrades.md: physical-hardware qualification, canary first, explicit admin confirmation per device, at most two concurrent flashes, automatic pause on any warning or failure, never a second flash or retry after flash_sent_at. Reuse the single-device firmware job. Full invariants: docs/agent-details.md.
- SSH enrollment needs an independently verified host-key fingerprint and OPENMANAGE_ENCRYPTION_KEY. Never return stored private keys. No arbitrary remote-command execution.
- Never put secrets in Git, fixtures, test output, PR text or audit details. Use generated test keys and fake credentials.
- Treat inventory addresses as untrusted. Bound network operations with timeouts and cancellation, and document the targets a feature can reach.
- Keep browser-side secrets out of local storage; do not persist private-key material beyond enrollment.
- IPAM (plan.md Section 11) reservations are typed Section 3 writes, user-initiated by default. A change that can move a connected client needs explicit per-change opt-in. Only opt-in rules may act automatically: I3b (fixed-address conflict) and I5 Auto (only a tagged client's current address already inside its role range; never a move) and stale-reservation removal (user-set days unseen, 24 h grace). Details: docs/agent-details.md.

## CI and security

- The repo is private (PRs from the owner only), so PR jobs follow `CI_RUNNER`. If it turns public, move PR jobs back to GitHub-hosted. Every `workflow_dispatch` job targeting the runner gates `github.ref == 'refs/heads/main'`. Never use `pull_request_target` to execute PR code.
- Keep runner accounts unprivileged: no blanket passwordless sudo; the QEMU VM test uses only the fixed-purpose helper in docs/ci-runners.md. Never make `/dev/kvm` world-writable.
- Minimal workflow permissions; pin third-party actions to full SHAs when practical.
- Dependency lockfile generation stays isolated (`dependency-lockfiles.yml`, trusted main only, publish job installs nothing).
- A failed or cancelled check means find the cause in the run logs/annotations and fix it. Never just re-run. A "cancelled" check is usually fail-fast from a sibling job that really failed: open that job. Re-run only for a proven infra flake (runner offline, network), and say so in the PR. Install CI tools with a per-job `GOBIN="$RUNNER_TEMP/gobin"`, never the shared `~/go/bin`.
- Check post-merge CI for important changes. Workflow details: docs/agent-details.md and docs/ci-runners.md.

## Reviews

- Codex review is no longer the reviewer. When a change needs an independent review, run a read-only review subagent on the exact PR diff (the `general` subagent works). Ask for findings with severity, `file:line`, why it matters and a concrete fix; the reviewer must not edit files.
- Resolve every blocker and should-fix finding before calling the PR ready. Record the review result in the PR description or completion report. CI remains the automated gate (gofmt, vet, staticcheck, tests, build, smoke); the review is additional.
- The review covers correctness, safety and rollback, security and secret handling, migration behavior, and test gaps. It does not replace the lab and real-device checks in plan.md.

## Checks

Frontend `cd web && npm ci && npm run build`; backend `go test ./...`, `go vet ./...`, `staticcheck ./...`; `gofmt -l cmd/openmanage/*.go`; `docker build -t openmanage:local .`. PostgreSQL tests need OPENMANAGE_TEST_DATABASE_URL. Full list: docs/agent-details.md.

## Completion report

End every task with a short report: what changed (files), checks run with exact commands and results, CI run URL and result for the exact PR head, assumptions and tradeoffs, and anything skipped or not verified. Never claim a check passed without its run.

## Documentation discipline

- plan.md is the roadmap; update it when milestones change. Work follows its pillar order; section numbers ("Section 3 workflow", "plan.md Section 11") are stable references, not the order. Never remove a built feature without the owner's say-so; moving it in the UI is fine.
- Keep docs concise and close to the code. No large source excerpts; explain interfaces, invariants, commands and failure modes.
