# Agent rule details

Long-form rules moved out of AGENTS.md to keep it small. AGENTS.md summarises; these details still apply.

## Desired package sets (firmware Steps 5a-5d)

Per-device, admin-edited through the Firmware page, immutable audited revisions. 5d exposes the current set, official additions, stock-default removals, confirmed custom-source tracking (pinned or latest), and the latest 50 revisions; restore creates a new revision. UI edits are intent-only and never contact devices or install/remove packages. 5a stores intent only. 5b snapshots the selected revision into each firmware plan, adds only target-feed-available official packages, removes only target-release stock defaults, and resolves custom sources to exact source ids/versions for post-flash reporting. 5c adds an administrator-started typed removal job: exact device and package-name confirmation, explicit apply-now acknowledgement, user-installed-only scope, protected-package denylist, fixed apk/opkg commands, audit and result verification. Plan creation and post-flash checks never install or remove packages. Keep package names validated, package-source references typed, and never expose a generic shell or package-manager command.

## Staged firmware rollout invariants

Follow plan.md Section 5 and docs/firmware-upgrades.md. Require recorded physical-hardware upgrade/recovery qualification, immutable campaign preview, one canary, warning-free immutable plans, fully successful and acknowledged canary verification before batches, explicit admin confirmation for every device, per-campaign flash concurrency of one or two (never above two), and automatic pause on any warning/failure/ambiguous state. Cancellation only before a device job starts; after flash_sent_at never claim cancellation or retry. Preview plans use the exact inventory manifest and desired-package-set revision captured by the draft, reject stale device/inventory/intent snapshots, persist a digest of each complete plan, and commit all plans plus the audit event atomically. Never substitute the current desired-set revision for the captured one. Reuse the existing single-device firmware job; never issue a second flash after flash_sent_at or retry automatically. A qualifying record must be physical hardware, include the required upgrade checks and a successful UI restore drill (restore from a backup, admin password plus typed device name), and match board/model/source/target exactly within 365 days; QEMU/container success is not qualification. Never bypass name confirmation, warning acknowledgement, backup pinning, image validation or post-reboot checks. One open firmware job per device. `done_with_warnings` is not success. Never claim automatic rollback on single-partition hardware.

## IPAM writes

Plan Section 11 reservations are typed Section 3 writes to `dhcp` host sections on the enrolled OpenWrt DHCP server for the subnets it serves, user-initiated by default. Any change that can move a connected client to a new address needs explicit per-change opt-in. Only opt-in rules may act automatically: the I3b conflict rule (opt-in per router, off by default, only adds a reservation for a fixed-IP device or moves a pool edge, never while a live lease holds the address or a client could be affected), I5 Auto mode (opt-in per router, off by default, only a tagged client's current address already inside its role range, so it can never move a device), and stale-reservation removal (opt-in per router, off by default, user-set days unseen, only with live tracking, a 24 h grace and nothing using the address). All use the same workflow, are rate-limited, notified, audited and undoable, and a failed or rolled-back automatic change is not retried.

## CI details

- ci.yml runs on trusted pushes to main on the persistent Ubuntu runner (`self-hosted, Linux, X64, openmanage-ci`): gofmt, `npm ci` frontend build, `go mod tidy -diff`, embedded assets, Go tests, Docker build, full smoke test with browser navigation.
- pr-validation.yml runs on PRs on GitHub-hosted runners only: gofmt, vet, staticcheck, `go test -race`, `docker compose config`, Docker build, smoke test, disposable PostgreSQL. Skips heavy steps for docs-only PRs but still reports `validate`. The repo is public, so PR authors can edit workflow definitions: an in-workflow condition is not a safe boundary for the persistent runner.
- security-checks: PR scans GitHub-hosted; trusted main/scheduled scans on the persistent runner. Dependency-lockfile generator and opt-in OpenWrt lab/VM workflows also use it. publish-image.yml publishes the GHCR image nightly (if main changed) and on `v*` tags on a GitHub-hosted runner only, with provenance and a keyless cosign signature. See docs/ci-runners.md.
- dependency-lockfiles.yml: only trusted `main` pushes trigger it; generator has `contents: read` and no persisted credentials; only the separate publish job has `contents: write`, must not install dependencies or run project scripts. Both jobs use the exact triggering `github.sha`; the artifact contains only `go.mod`, `go.sum`, `web/package-lock.json`.
- Never run PR workflow definitions or PR code on the persistent runner; every `workflow_dispatch` job targeting it gates `github.ref == 'refs/heads/main'`; never `pull_request_target` to execute PR code.
- Runner accounts stay unprivileged: no blanket passwordless sudo. The QEMU VM test may use only root-owned `scripts/openwrt-vm-net-helper.sh` at `/usr/local/sbin/openmanage-vm-net` with exact-command sudoers entries for `setup` and `cleanup` (docs/ci-runners.md). Never make `/dev/kvm` world-writable.
- Minimal workflow permissions; pin third-party actions to full SHAs when practical.

## Useful checks (run from repo root)

- Frontend: `cd web && npm ci && npm run build`
- Backend: `go test ./...; go vet ./...; staticcheck ./...` (`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2`)
- PostgreSQL tests run only when `OPENMANAGE_TEST_DATABASE_URL` is set (PR validation sets it).
- Format: `gofmt -w cmd/openmanage/*.go; gofmt -l cmd/openmanage/*.go`
- Container: `docker build -t openmanage:local .`
- Browser navigation: `scripts/ui-nav-test.mjs` (run by `scripts/smoke-test.sh`; needs Node and Chromium).
- Scripted click audit: `node scripts/ui-click-audit.mjs <base-url> [username] [password]` walks every page, internal link and tab, and fails when a URL changes but the content does not. Needs Playwright and Chromium.
- Restore drill: `scripts/restore-drill.sh`. Lab UI checks: `scripts/ui-add-ap-test.mjs`, `scripts/ui-backups-test.mjs`, run by `scripts/openwrt-lab-test.sh` against a disposable OpenWrt container with throwaway credentials.
- CI prepares embedded frontend assets before Go tests and Docker build; a standalone local Docker build failure is not an app defect until those assets are prepared.

## Migrations
- Each file under `cmd/openmanage/migrations/` runs once and is recorded in `schema_migrations`. Use the next free number (a test rejects new duplicates).
- Never write a `DROP CONSTRAINT` / `ADD CONSTRAINT` pair for a status or kind list: it fails on the day a later migration allows a new value. Add a new constraint under a new name instead.
- A binary refuses to start if the database lists a migration it does not have, so rollbacks to an older image need a database backup restore.
