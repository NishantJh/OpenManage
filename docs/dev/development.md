# Development

Part of the [docs](../README.md) · [developer index](README.md)

Architecture, checks, CI, the lab VM tests and the static-analysis rules for working on OpenManage.

Contents:

- [Architecture and security boundaries](#architecture-and-security-boundaries)
- [Checks to run](#checks-to-run)
- [CI](#ci)
- [Lab VM and OpenWrt tests](#lab-vm-and-openwrt-tests)
- [Static analysis (gosec + Semgrep)](#static-analysis-gosec--semgrep)
- [Repository hygiene](#repository-hygiene)
- [Web demo](#web-demo)
- [Open work](#open-work)

## Architecture and security boundaries

### Runtime shape

Browser -> same-origin HTTP(S), session cookie and CSRF header -> Go HTTP app -> validation and policy -> bounded device-operation engine -> OpenWrt device.

The Go app serves the React and TypeScript build and the JSON API under `/api`. PostgreSQL stores inventory, users and sessions, audit events, device credentials (encrypted), and the monitoring and device-data stores. When `OPENMANAGE_RADIUS_LISTEN` is set, the same process also answers RADIUS on UDP.

Deployment is one app container and one PostgreSQL container, with Docker Compose. The production host is Docker inside a Proxmox LXC. Add a queue or Redis only when measured requirements need it.

### Code map

- `cmd/openmanage/main.go`: HTTP routes, session and CSRF middleware, inventory and audit APIs.
- `cmd/openmanage/enrollment.go`: SSH enrollment, host-key pinning, private-key encryption.
- `cmd/openmanage/operations.go`: the typed device-operation engine (timeouts, output limits, audit policy). Health checks and monitoring use it.
- `cmd/openmanage/config_snapshots.go`, `config_changes.go`, `config_change_batch.go`, `uci.go`: encrypted `uci export` snapshots, drift diff, and curated UCI writes with timed rollback.
- `cmd/openmanage/monitoring.go`, `scheduled_snapshots.go`, `scheduled_backups.go`: background work inside the app process.
- `cmd/openmanage/radius*.go`, `eap.go`, `network_users.go`: built-in RADIUS listener, EAP-TTLS, certificate, Apple profile, Wi-Fi users.
- `cmd/openmanage/device_backups.go`, `device_restore.go`, `backup_archive.go`: encrypted `sysupgrade -b` archives, download and restore.
- `cmd/openmanage/firmware_*.go`, `package_*.go`: firmware inventory, upgrade plan, preparation, flash and verification; package sources, package sets, installs, removals, rollouts.
- `cmd/openmanage/floor_plan*.go`, `wifi_clients.go`, `wifi_consistency.go`: floor plan, client tracking, roaming check.
- `cmd/openmanage/*_gate.go`: compile-time feature gates. Read them before you assume a feature is on.
- `cmd/openmanage/*_test.go`: Go tests. Tests that need PostgreSQL run only when `OPENMANAGE_TEST_DATABASE_URL` is set.
- `cmd/openmanage/migrations/`: embedded SQL migrations, applied in order at startup.
- `web/`: React and TypeScript UI. `web/src/demo.ts` is the demo build.
- `compose.yaml` pulls the published image. `compose.build.yaml` builds from source (`docker compose -f compose.yaml -f compose.build.yaml up -d --build`). `Dockerfile` builds the image.

### Device-operation model

Every device operation is one reusable engine path. It is a policy boundary, not a shell proxy.

- Each operation is a server-defined type with a stable name, a read or write class, validated parameters, a target compatibility check, privilege requirements, timeout and output limits, cancellation behavior and an audit policy.
- The browser can request a named operation with schema-validated parameters. It never supplies a shell command or script. The server builds commands from operation definitions.
- Reads and writes both go through pinned host-key verification, bounded SSH sessions, concurrency control, cancellation, output sanitization and an audit lifecycle.

Configuration changes use structured, validated inputs. The workflow is: preview and diff, compatibility check, deliberate confirmation, apply in a bounded session, verify connectivity and intended state, record the outcome. Changes that can cut access arm a timed rollback first.

Firmware is a separate high-risk type. It needs exact hardware and target checks, image integrity, a backup, confirmation, staged rollout, reboot handling and post-upgrade verification. SSH cannot recover every failed flash. Do not promise a universal rollback.

Audit records hold the initiator, device, operation type, lifecycle status and sanitized outcome. They never hold private keys, credentials, secret arguments or unbounded output. Keep a state change and its audit write in one transaction where feasible. Separate operation failure, verification failure, and an unreachable device after a disruptive change.

### Security invariants

- Every API route except health, login, setup status and setup requires a signed-in session. State-changing requests require a valid CSRF token. Every route enforces its role policy on the server. UI visibility is not authorization.
- Login credentials and session cookies are exposed on plain HTTP. Use HTTPS in normal operation. Restrict any direct-HTTP use to a trusted, isolated LAN.
- Session tokens are random. Only their hashes are stored. Session cookies are HttpOnly and SameSite Strict, and Secure when `OPENMANAGE_COOKIE_SECURE=true`.
- Bootstrap administrator credentials come from the environment. Never commit `.env`.
- Enrollment is admin-only. It accepts private IP literals on TCP/22 only. It verifies an independently sourced SHA-256 host-key fingerprint and proves that the supplied key authenticates before storing it.
- Stored SSH private keys are sealed with AES-256-GCM under `OPENMANAGE_ENCRYPTION_KEY`. The key is separate from the database. A database backup without it cannot recover credentials. Key handling is in [operations](../operations.md#protect-the-encryption-key).
- The enrollment endpoint never changes device authorized keys and never runs arbitrary commands. The Add device wizard (`/api/device-bootstrap`) is the one path that installs a key. It uses the root password once and never stores it.
- The RADIUS listener is off unless configured. It accepts only enrolled APs' inventory addresses with a valid Message-Authenticator, and it never logs passwords or secrets.
- The operation engine revalidates targets and credentials, enforces host-key pinning and resource bounds, and authorizes each operation on the server. A successful SSH login does not authorize an action.
- Security-sensitive state changes write their audit event durably.
- Do not expose the app to untrusted networks without HTTPS, access control and a deployment review.

### Operational cautions

- SQL migrations run at startup. Prefer additive changes, and make repeated startup safe.
- Before you change the credential schema or the encryption format, define a migration and a recovery plan. Never replace the key silently or discard ciphertext.
- Periodic read pollers (monitor, internet health, clients, snapshots, net checks) use `openPooledDeviceSession` (`ssh_pool.go`): one pinned connection per device, a channel per command, keepalive every 30 s, closed after 10 min idle, re-login hourly. This keeps dropbear login lines out of the device's 64 KiB syslog. Writes, enrolment and key checks use `openDeviceSession` (fresh login). Never pool a write.
- SSH operations have time limits and respond to cancellation. Bound output and concurrency. Cancellation must release sessions.
- Compose resource budgets are intentional. Any background polling or concurrency feature needs explicit limits.
- Device poll cost counts as part of "lightweight". A new read added to a poll states its cost in the pull request (CPU time, peak memory, bytes per poll).

## Checks to run

Run these from the repository root before you open a pull request.

- Frontend: `cd web && npm ci && npm run build`. Windows release builds run on a case-insensitive filesystem: do not add two modules in one folder whose names differ only by case (for example `TimeChart.tsx` and `timeChart.ts`); Linux CI will not catch it.
- Backend: `go test ./...`, `go vet ./...`, `staticcheck ./...` (`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2`). `deadcode ./...` must print nothing (`go install golang.org/x/tools/cmd/deadcode@v0.52.0`).
- PostgreSQL tests run only when `OPENMANAGE_TEST_DATABASE_URL` is set. PR validation sets it.
- Format: `gofmt -l cmd/openmanage/*.go` must print nothing.
- GeoIP database: `go generate ./cmd/openmanage` rebuilds `cmd/openmanage/geoip_data.bin.gz` from DB-IP Lite and Natural Earth. The scheduled `update-geoip` workflow opens a PR when the monthly file changes. See [design/geo-block.md](design/geo-block.md#updating-the-database).
- API reference: `go test ./cmd/openmanage -run TestAPIDocListsEveryRoute` fails if a registered route is missing from [api.md](../api.md).
- Container: `docker build -t openmanage:local .`. CI prepares the embedded frontend assets before the Go tests and the Docker build. A local build fails without those assets, and that is not an app defect.
- UI: the layout guard (`scripts/ui-layout-guard.mjs <base-url>`) runs against a `VITE_DEMO=1` build. Known findings are in `scripts/ui-layout-baseline.txt`. New findings fail. The browser navigation test is `scripts/ui-nav-test.mjs`, run by `scripts/smoke-test.sh`. The click audit is `node scripts/ui-click-audit.mjs <base-url> [username] [password]`. All need Node and Chromium.
- Restore drill: `scripts/restore-drill.sh`. See [operations](../operations.md#recovery-drill).

## CI

Workflows are in `.github/workflows/`. Three runner kinds are in use:

- **GitHub-hosted** (`ubuntu-latest`): the default for every job.
- **The CI VM**: the dedicated Ubuntu VM registered with the labels `self-hosted, Linux, X64, openmanage-ci`. It runs the trusted main-branch jobs, the OpenWrt lab and the QEMU VM flash test. Only the jobs listed below use it.
- **Other self-hosted runners** with the `openmanage-ci` label, such as a WSL2 instance on a Windows PC, can take jobs whose `runs-on` is `vars.CI_RUNNER`. Workflows do not name a host.

### Which jobs use which runner

| Workflow | Trigger | Runner |
| --- | --- | --- |
| `ci.yml` | Push to `main` | `CI_RUNNER` (VM when set) |
| `pr-validation.yml` | Pull requests | `validate-scope`, `scripts-tests` and the `validate` result check: GitHub-hosted. `workflow-lint`, `validate-go` and `validate-web`: `CI_RUNNER` only when trust-gated (same-repo collaborator PR with `ci-go`), else `ubuntu-latest` |
| `security-checks.yml` | Pull requests, `main` and scheduled runs | `security-scope`: GitHub-hosted. Other jobs: `CI_RUNNER` on `main`/schedule/dispatch or trust-gated same-repo collaborator PR with `ci-go`, else `ubuntu-latest` |
| `dependency-lockfiles.yml` | Push to `main` | `CI_RUNNER` for generation. The publish job is GitHub-hosted |
| `publish-image.yml` | Nightly, `v*` tags, manual on `main` | GitHub-hosted |
| `openwrt-lab.yml`, `openwrt-vm-flash.yml` | Manual and weekly | VM only (`refs/heads/main` only) |
| `release-windows.yml` | Release | `windows-latest` |

Set the repository variable `CI_RUNNER` to `openmanage-ci` to move the `CI_RUNNER` jobs to the VM. Delete it to go back to GitHub-hosted runners. Every job on a self-hosted runner must reject refs other than `refs/heads/main` when it is dispatched by hand.

### Rules for self-hosted runners

- Pull-request jobs select `vars.CI_RUNNER` only when all of these hold: `head.repo.full_name == github.repository`, the PR has label `ci-go` (added by a maintainer), and `author_association` is `OWNER`, `MEMBER`, or `COLLABORATOR`. Fork PRs and unlabelled/untrusted PRs always run on `ubuntu-latest`. `scope` jobs always run on `ubuntu-latest` because they check out PR code before trust is evaluated.
- Caveat: a same-repo collaborator PR can still edit workflow files once `ci-go` is added, so only add `ci-go` after reviewing `.github/` changes. `scripts/workflow-policy.mjs` enforces in CI that PR workflows never use `pull_request_target`, never read non-`GITHUB_TOKEN` secrets, and never use self-hosted runners without the trust guard.
- Never run untrusted PR workflow definitions or PR code on the VM. Do not use `pull_request_target` to run PR code.
- Runner service accounts stay unprivileged. No blanket passwordless sudo, no `sudo` group, and no passwordless access to general `ip`, `iptables`, `sysctl`, `chmod` or shell commands.
- The runner is dedicated to trusted OpenManage workflows. Run nothing else under its account.
- A runner executes one job at a time. The OpenWrt lab and the VM test share a concurrency group, so host networking never overlaps. Do not remove that lock.
- Jobs must not bind fixed host ports. The smoke test picks a free port, and the PR PostgreSQL service uses a random mapped port.
- Keep the runner software up to date. Restrict repository access to the runner.

### Runner setup

The runner must be a persistent service. Do not register it with `--ephemeral`. Install it as a service so it survives logout and reboot, and confirm it shows as **Idle** under **Settings > Actions > Runners** after a job.

Install the system dependencies once:

```bash
sudo apt-get update
sudo apt-get install -y qemu-system-x86 qemu-utils iproute2 iptables eapoltest
```

Docker Engine and the Compose plugin must be installed, and the runner account must use Docker without sudo. The VM flash test downloads official OpenWrt x86-64 images. The browser checks need Chromium's system libraries.

### Windows PC runners: watchdog

If the distro cannot start (for example its drive is locked), the watchdog logs it every 15 minutes and retries without restarting anything.

Runners in WSL2 on a Windows PC go offline when Docker Desktop or the WSL distro stops. A Scheduled Task runs `scripts/ci/runner-watchdog/runner-watchdog.ps1` at logon and every 5 minutes. It checks in order: distro starts and systemd is PID 1, `docker info` answers in WSL, each runner service is active. It restarts only what is broken (Docker Desktop via `docker desktop restart`, with a 15 minute cooldown), restarts all runner services after a Docker restart, and logs to `%USERPROFILE%\runner-watchdog.log`.

Install once, PowerShell as admin, from the repo root:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\ci\runner-watchdog\install.ps1
```

Check: `Get-ScheduledTask OMRunnerWatchdog`, then `Get-Content $env:USERPROFILE\runner-watchdog.log -Tail 20`. Services and distro name are script parameters. `scripts/ci/runner-status.sh` shows runner state from GitHub (needs a repo-admin token; the cloud agent proxy blocks that API, so cloud threads can only see queued runs that never start).

### PR validation scope

- A `scope` job classifies each pull request with the `change-scope` action, on the runner `CI_RUNNER` selects. A docs-only pull request (only `docs/` and `*.md` changed) skips the build, tests, Docker build and smoke test, so it finishes in about a minute. The checks still report, so they never block a required-check rule.
- Web checks run only when files under `web/` changed. Go checks run only when Go or module files changed. Any other path, such as workflows, the Dockerfile, Compose files or scripts, runs everything. Main and scheduled runs always run everything.
- Heavy jobs run only for a pull request labelled `ci-go`. The CI queue has two runners, so one pull request runs at a time. Without the label, the scope and security-scope jobs fail with "Not queued". Docs-only pull requests and pull requests that change only `.github/` workflows are exempt. The merge-queue owner adds `ci-go` to one pull request at a time, and removes it when that pull request merges or is parked.
- A failed or cancelled check needs a cause from the run log. Re-run only for a proven infrastructure flake, and say so in the pull request.

### Other workflow rules

- `validate-go` (format, vet, staticcheck, dead code, tidy, `go test -race`) and `validate-web` (frontend gates, layout guard, Docker build, smoke test) run in parallel, one per runner, so wall time is the slower job. `validate` is the single required check and fails when either failed or was cancelled. Go build, Go module, npm and Playwright caches live on the runner disk under `~/.cache/openmanage-ci/` (set through `GITHUB_ENV`, not Actions cache), so runs stay warm.
- The layout guard runs in `validate-web` after the Playwright install. It runs the rules tests in `scripts/ui-layout-guard.test.mjs`, then walks each route against `scripts/ui-mockup-map.json`. A new route needs a map entry.
- The OpenWrt lab image defaults to `openwrt/rootfs:x86-64-25.12.6` (apk). Manual runs can pick another tag with `openwrt_image`, for example `x86-64-24.10.4` for opkg. The value must match `^openwrt/rootfs:x86-64-[0-9A-Za-z._-]{1,40}$`.
- Image publishing: nightly at 03:17 UTC when `main` has changed, `v*` tags on `main`, and manual dispatch. Nightly tags are `sha-<commit>`, `latest` and `main`. A release tag adds `vX.Y.Z`. The job's token has `packages: write` only while the job runs.
- No GitHub Actions artifacts or caches are used for sharing. Layout-guard screenshots from a failed run stay on the runner disk for seven days. The Docker build cache lives in GHCR under the `:buildcache` tag.

## Lab VM and OpenWrt tests

### The OpenWrt lab (`scripts/openwrt-lab-test.sh`)

The lab runs against a disposable `openwrt/rootfs` container. It tests the stack, enrollment, health, configuration snapshots, controlled changes, DHCP reservations, settings batches, Wi-Fi client tracking, IPAM, users, monitoring, firmware, backups, RADIUS and browser checks.

Suites, chosen with `OPENMANAGE_LAB_SUITE` (or the manual-dispatch `suite` input):

- `essential` is the default for manual and local runs. It covers stack start, enrollment with its failure cases, password bootstrap, read-only health, snapshots and drift with secret redaction, single-setting changes with forced rollback, DHCP reservations, settings batches, client tracking, read-only IPAM, user management, and the monitoring outcomes. It skips the long waits and the browser install.
- `full` adds firmware inventory, upgrade plan, prepare and flash, scheduled snapshots, client disconnect and history clearing, device backups and restore, built-in RADIUS with EAP-TTLS (needs `eapol_test`), the app-restart monitoring check, and the browser checks (`OPENMANAGE_LAB_BROWSER=1`).

Use `essential` to confirm a routine change. Use `full` before you touch firmware, backup or restore, or RADIUS code, and before a release. The weekly scheduled run (Monday 04:17 UTC) always runs `full`.

The lab has no radio. It verifies UCI batching and rpcd rollback, but not Wi-Fi client reconnection or physical AP behavior. Qualify real hardware separately.

### The QEMU VM flash test

The VM test needs one TAP interface, a temporary IPv4 forwarding setting and a few narrow firewall rules. It must not get general root. The helper `scripts/openmanage-vm-net-helper.sh` supports two fixed operations, `setup` and `cleanup`. It uses the reserved interface `om-vmtap` and the private range `10.254.77.0/24` (the VM uses `10.254.77.2`). It takes no caller-supplied parameters.

After the helper changes, install it again as root. An older installed copy uses a different subnet or broader rules, and the test will not work with it:

```bash
sudo install -o root -g root -m 0755 \
  scripts/openmanage-vm-net-helper.sh \
  /usr/local/sbin/openmanage-vm-net
```

Grant the runner account exactly those two commands:

```bash
printf '%s\n' \
  'runner ALL=(root) NOPASSWD: /usr/local/sbin/openmanage-vm-net setup, /usr/local/sbin/openmanage-vm-net cleanup' \
  | sudo tee /etc/sudoers.d/openmanage-vm-net >/dev/null
sudo chown root:root /etc/sudoers.d/openmanage-vm-net
sudo chmod 0440 /etc/sudoers.d/openmanage-vm-net
sudo visudo -cf /etc/sudoers.d/openmanage-vm-net
```

Check the grant without running the operations. Both lines must list the command without a password prompt:

```bash
sudo -u runner sudo -n -l /usr/local/sbin/openmanage-vm-net setup
sudo -u runner sudo -n -l /usr/local/sbin/openmanage-vm-net cleanup
```

The workflow owns setup and cleanup as a pair. Do not run `setup` by hand. The helper's EXIT trap and its own failure handling remove partial setup.

If the runner account is not named `runner`, change `RUNNER_USER` in the helper and the username in the sudoers line before you install it.

The helper does not change `/dev/kvm`. QEMU falls back to software emulation if the runner cannot use KVM. For KVM, add the runner account to the host `kvm` group. Never make `/dev/kvm` world-writable.

## Static analysis (gosec + Semgrep)

CI job `static-analysis` in `.github/workflows/security-checks.yml` fails on any finding. It runs locally with no Semgrep login, no telemetry and no SARIF upload. The Semgrep Go rules come from a pinned `semgrep-rules` commit. Bump `SEMGREP_RULES_SHA`, `SEMGREP_VERSION` and `GOSEC_VERSION` on purpose.

Run locally:

```sh
gosec -exclude=G104,G115,G118,G705,G706 ./...
semgrep scan --config <semgrep-rules>/go --metrics=off --error .
```

### Excluded gosec classes

| Rule | Why it is excluded |
| --- | --- |
| G104 | Unchecked `Close()` and cleanup calls on teardown paths, and rollout-pause helpers that record their own failure. |
| G115 | Integer conversions on bounded protocol values (EAP, IPv4 arithmetic, room IDs). |
| G118 | Job goroutines (flash, restore, package operations) must outlive the HTTP request. |
| G705, G706 | Writes are archives, images, SVG or plist files. Logs go to the operator only. |

### Per-site suppressions

Each suppression is in the code as `#nosec Gxxx` (gosec) or `// nosemgrep` (Semgrep), with a reason. The current ones cover:

- the TLS 1.2 pin for EAP-TTLS;
- MD5 where the RADIUS RFC requires it, or where the ID is not a security value;
- the CSRF cookie, readable by design;
- a size-capped tar scan;
- a configured build-server fetch;
- encrypted HA credentials;
- non-HTML response writes.

Dockerfile and workflow rules are not scanned. Digest pinning for actions and base images is tracked separately.

## Repository hygiene

`scripts/prune-branches.mjs` removes stale branches. Dry-run is the default. It needs `git` with an `origin/main` ref and an authenticated `gh`:

```sh
node scripts/prune-branches.mjs
node scripts/prune-branches.mjs --apply
node scripts/prune-branches.mjs --apply --prune-runs=14
```

A remote branch is deleted only when its latest merged pull request still points at the branch tip, or when it has no commits outside `main`. Open pull requests, their base branches, `main` and checked-out worktrees are never touched. `--apply` writes backup refs under `refs/backup/prune-<stamp>/` and deletes each branch with a lease. `--prune-runs=N` deletes completed workflow runs older than N days (default 7). Deleting runs also deletes their logs, so it cannot be undone.

## Web demo

A no-backend build of the UI with mock data. It is local only.

- Run: `cd web && VITE_DEMO=1 npm run dev`.
- `web/src/demo.ts` replaces `fetch` for `/api/*` with in-memory data. It loads only when built with `VITE_DEMO=1`.
- Any sign-in works. Changes live in memory and reset on reload. Nothing contacts a device.
- Unmocked endpoints return empty data. Add handlers to `route()` in `demo.ts` as pages need them.
- The demo rejects unknown request fields like the server. The schema is generated from the server's `decodeJSONBody` structs: `go test ./cmd/openmanage -run TestDemoSchema -update` rewrites `web/src/demoBodySchemas.generated.json`. A stale schema fails `TestDemoSchema`. `VITE_DEMO_STRICT=0` turns the check off for debugging.

## Open work

| id | item | needs |
| --- | --- | --- |
| D-1 | Isolated lab LAN (`192.168.2.0/24`, separate from the home LAN) for VLAN and switch tests | A spare router and switch. Not built |
| D-2 | Poll-cost measurements on a real AX23 | A lab run. Record the numbers in the pull request that adds a poll read |
| D-3 | Helper path mismatch: `AGENTS.md` names `scripts/openwrt-vm-net-helper.sh`, the workflow uses `scripts/openmanage-vm-net-helper.sh` | Confirm which name is current and fix the other |
