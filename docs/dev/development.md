# Development

Part of the plan · all docs

Architecture, CI, static analysis and the test lab.

Contents:

- [Architecture and security boundaries](#architecture-and-security-boundaries)
- [CI runners](#ci-runners)
- [Repository hygiene](#repository-hygiene)
- [Static analysis (gosec + Semgrep)](#static-analysis-gosec--semgrep)
- [Isolated test lab (spare router)](#isolated-test-lab-spare-router)
- [Design notes: 1. Hardening detail (Section 0)](#design-notes-1-hardening-detail-section-0)
- [Design notes: 12. Unified network state (Section 18)](#design-notes-12-unified-network-state-section-18)


## Architecture and security boundaries

### Runtime shape

Browser -> same-origin HTTP(S), session cookie + CSRF header -> Go HTTP app -> policy/validation -> bounded device-operation engine -> OpenWrt device

The Go app serves the React/TypeScript build and JSON API. PostgreSQL stores device inventory, users/sessions, audit events, and encrypted device credentials. Compose is the initial deployment model, and the planned production host is Docker inside a Proxmox LXC. When `OPENMANAGE_RADIUS_LISTEN` is set, the same process also answers RADIUS on UDP for Wi-Fi sign-in. The app can be bound to a specific host LAN IP or all interfaces; prefer a specific LAN IP and firewall restrictions. Direct HTTP is supported only for a trusted, isolated LAN and does not encrypt passwords or session cookies in transit. Prefer HTTPS through a trusted reverse proxy and set OPENMANAGE_COOKIE_SECURE=true. Never port-forward the app to the public internet. Keep the single app + PostgreSQL deployment as the baseline; add a queue or Redis only when measured operational requirements justify it.

### Main code locations

- cmd/openmanage/main.go: HTTP routes, authentication/session middleware, inventory API, audit API, common helpers.
- cmd/openmanage/enrollment.go: SSH enrollment, host-key pinning, private-key encryption.
- cmd/openmanage/operations.go: typed device-operation engine (timeouts, output limits, audit policy) used by health checks and monitoring.
- cmd/openmanage/config_snapshots.go, config_changes.go, config_change_batch.go, uci.go: encrypted `uci export` snapshots, drift diff, and single-setting/batched curated UCI writes with timed rollback.
- cmd/openmanage/users.go: user management and password/session handling. monitoring.go, scheduled_snapshots.go and scheduled_backups.go: background work in the existing process.
- cmd/openmanage/radius.go, eap.go, radius_cert.go, radius_profile.go, network_users.go: built-in RADIUS listener, EAP-TTLS, certificate, Apple profile, and Wi-Fi users.
- cmd/openmanage/device_backups.go, device_restore.go, backup_archive.go: encrypted `sysupgrade -b` archives, download and restore.
- cmd/openmanage/firmware_*.go, package_*.go: firmware inventory, upgrade plan, preparation, flashing and verification; package sources, desired package sets, installs, removals and reinstalls; staged rollout campaigns and hardware qualification.
- cmd/openmanage/floor_plan*.go, wifi_clients.go, wifi_consistency.go: floor plan, Wi-Fi client tracking and roaming check.
- cmd/openmanage/roaming_profile.go, roaming_profile_runs.go: roaming profile planning (pure) and the preview, sequential apply and undo runs on top of the settings batch engine.
- cmd/openmanage/*_test.go: Go tests. Tests that need PostgreSQL run only when `OPENMANAGE_TEST_DATABASE_URL` is set.
- cmd/openmanage/migrations/: embedded SQL migrations, applied in order at startup. The directory is the source of truth for what each one changes.
- web/: React/TypeScript UI and frontend package manifest. `styles.css` holds the component styles and `theme.css` is a later-loaded visual layer (palette, shell, cards, tables, controls). The Wi-Fi page is split into Overview/Roaming/Channels/Guests/Advanced tabs; Firmware updates is a four-step single-device flow with rollouts and package sources on the next tab. No CDN or telemetry.
- compose.yaml and Dockerfile: runtime/deployment. compose.yaml pulls the published image; compose.build.yaml is the override that builds from source (`docker compose -f compose.yaml -f compose.build.yaml up -d --build`). Smoke and restore scripts use it.
- .github/workflows/ci.yml: trusted main-branch validation on the persistent Ubuntu self-hosted runner (see [CI runners](#ci-runners)). Pull-request validation runs on GitHub-hosted runners.

### Device-operation model

The system must use one reusable operation engine for read-only checks and future controlled writes. The engine is an execution and policy boundary, not a general-purpose shell proxy.

Each operation must be a server-defined type with a stable name, read/write classification, validated parameters, target compatibility checks, privilege requirements, timeout/output limits, cancellation behavior, and audit policy. The browser may request a named operation and provide schema-validated parameters; it must never supply an arbitrary shell command or script. Build commands from validated operation definitions on the server.

Start with read-only health and diagnostics. This first implementation must establish pinned-host-key verification, credential retrieval/decryption, bounded SSH sessions, concurrency control, cancellation, output sanitization, and audit lifecycle. Future operation types can reuse these safeguards while adding stricter preflight and confirmation requirements for writes.

#### Configuration operations

Configuration changes must use structured, validated inputs and UCI-aware operations where practical. The workflow must expose a preview/diff, validate compatibility, require deliberate operator confirmation, apply in a bounded session, verify both connectivity and intended state, and record the outcome. For changes that can break access, establish a timed rollback before applying and test it on supported device classes. A rollback mechanism must not be described as guaranteed unless it has been verified for that operation and device.

#### Firmware operations

Firmware upgrades are a distinct high-risk operation type with stricter checks than routine maintenance. Validate exact hardware/target compatibility, supported upgrade path, image provenance and integrity, storage, and configuration backup. Require explicit confirmation, staged canaries, concurrency limits, progress tracking, reboot/reconnect handling, and post-upgrade health verification. SSH cannot recover every failed flash; a device may require failsafe mode, physical reset, or serial access. Never imply that a universal rollback is available.

#### Audit and failure semantics

Audit security-sensitive operations with initiator, device, operation type, lifecycle status, and sanitized outcome. Keep state changes and their audit writes in one transaction whenever feasible. Never store private keys, credentials, secret-bearing arguments, or unbounded command output in audit records. Distinguish operation failure from verification failure and from an unreachable device after a potentially disruptive change.

### Security invariants

- API routes other than health and login require an authenticated session; state-changing requests require CSRF validation. Every route that changes data or exposes audit information must enforce its role policy server-side; UI visibility is not authorization.
- Direct HTTP leaves login credentials and session cookies observable to anyone able to capture traffic on the path. Use HTTPS for normal operation and restrict any temporary direct-HTTP mode to a trusted isolated LAN.
- Session tokens are random; only token hashes are stored in the database. Cookies are HttpOnly for the session, SameSite Strict, and Secure when OPENMANAGE_COOKIE_SECURE=true.
- Administrator bootstrap credentials come from environment configuration. Use a strong, unique password and do not commit a real .env.
- Enrollment is admin-only. It accepts private IP literals only, uses TCP/22, verifies an independently sourced SHA-256 host-key fingerprint, and proves that the supplied SSH key authenticates before storing it.
- Stored SSH private-key material is encrypted with AES-256-GCM using the 32-byte base64 key in OPENMANAGE_ENCRYPTION_KEY. The encryption key is separate from the database and must be backed up securely. A database backup without the matching key cannot recover credentials.
- The enrollment endpoint does not install or rotate device-side authorized keys and does not run arbitrary commands. The Add device wizard (`/api/device-bootstrap`) is the exception: it installs one generated key, using the root password once, and never stores that password.
- The RADIUS listener is off unless configured. It accepts requests only from the inventory address of an enrolled AP that carries a valid Message-Authenticator, and it never logs passwords or secrets.
- The operation engine must revalidate device targets and credentials, enforce host-key pinning and resource bounds, and authorize every operation server-side. A successful SSH connection alone does not authorize a requested action.
- Audit events must be durable for security-sensitive state changes. Keep the state mutation and audit write in one transaction whenever feasible.
- Do not expose the app to untrusted networks without HTTPS, access controls, and an explicit deployment review.

### Operational cautions

- SQL migrations run at application startup. Prefer additive changes and ensure repeated startup is safe.
- Before changing credential schema or encryption format, define a migration and recovery plan. Never silently replace the encryption key or discard existing ciphertext.
- Keep SSH operations time-bounded and cancellation-aware. Bound command output and concurrency, and ensure cancellations release sessions and connections.
- Resource budgets in Compose are intentional; any background polling or concurrency feature must have explicit limits.
- Poll cost on the device is part of "lightweight": measure CPU time, peak memory and bytes per status and client poll on the AX23 (lab run, roadmap 4.2) and record the numbers here. A new read added to a poll states its cost in the PR.
  Measured 2026-11-23 on the lab AX23 (lab item 2): base reads 5-7 ms CPU and 1.0 MB peak each; wifi_clients 109 ms; usage counters 218 ms; health_detail 1.5 s (about 10 init-script probes, the outlier); about 2.5 KB stdout per client or usage poll; SSH session overhead about 5.7 KB each way.

## CI runners

The dedicated Ubuntu VM is the persistent runner for trusted main-branch CI, scheduled security analysis, dependency generation, and opt-in OpenWrt lab tests. Its labels are `self-hosted, Linux, X64, openmanage-ci`. The Windows PC WSL2 runner is no longer targeted by repository workflows.

### Security rules

- The repository is private and PRs come only from the owner, so PR jobs may use self-hosted runners via `CI_RUNNER`. If it ever becomes public, set `CI_RUNNER` back to nothing or restore `ubuntu-latest` for `pull_request` jobs: a PR can edit its own workflow files.
- No GitHub Actions artifacts or caches for sharing (the free 0.5 GB storage fills). Failed layout-guard screenshots stay on the runner at `~/ci-out/layout-guard/<run>-<attempt>` (pruned after 7 days); agents re-run `scripts/ui-layout-guard.mjs --serve` locally. Docker build cache lives in GHCR (`:buildcache` tag). Only `dependency-metadata` (1 day, tiny, job-to-job) remains.
- Self-hosted workflows execute only trusted code from `main`. Any `workflow_dispatch` job targeting this runner must reject refs other than `refs/heads/main`.
- Do not use `pull_request_target` to check out or execute PR code.
- Keep runner service accounts unprivileged. Do not grant blanket passwordless sudo, membership in the `sudo` group, or passwordless access to general-purpose `ip`, `iptables`, `sysctl`, `chmod`, or shell commands.
- Keep the runner dedicated to trusted OpenManage workflows. Do not run untrusted projects or arbitrary workloads on the same account.
- The runner executes one job at a time. GitHub queues additional jobs until it is free. OpenWrt lab and QEMU VM tests also share a concurrency group so their host networking resources cannot overlap.

### Ubuntu runner prerequisites

Install the non-secret system dependencies once, interactively as an administrator:

```bash
sudo apt-get update
sudo apt-get install -y qemu-system-x86 qemu-utils iproute2 iptables eapoltest
```

The Docker Engine and Compose plugin must already be installed, and the `runner` account must be able to use Docker without sudo. The VM flash test downloads official OpenWrt x86-64 images and requires outbound internet access. Chromium system libraries are required because the main-branch smoke test runs its browser navigation check.

### Configure the runner as a persistent service

The current registration was created as ephemeral. Replace that registration with a normal persistent registration; do not use the `--ephemeral` flag.

1. Stop and uninstall the existing runner service if one was installed:

   ```bash
   sudo ./svc.sh stop
   sudo ./svc.sh uninstall
   ```

   If no service was installed, skip these two commands.

2. From the runner installation directory, remove the old registration as the runner account. Use a fresh removal token if GitHub requests one:

   ```bash
   ./config.sh remove
   ```

3. In GitHub, open **Settings → Actions → Runners → New self-hosted runner** and generate a fresh registration token. Configure the runner from its installation directory as the runner account:

   ```bash
   ./config.sh --url https://github.com/NishantJh/OpenManage --token YOUR_FRESH_TOKEN --labels openmanage-ci --unattended
   ```

   Do not add `--ephemeral`. The default runner name and labels `self-hosted`, `Linux`, and `X64` are retained; the command adds `openmanage-ci`.

4. Install and start the service so it survives logout and host restart:

   ```bash
   sudo ./svc.sh install runner
   sudo ./svc.sh start
   sudo ./svc.sh status
   ```

5. Confirm the runner appears as **Idle** under GitHub **Settings → Actions → Runners**. It should remain online after completing a job instead of deregistering.

Keep the runner software updated. Restrict repository access to this dedicated runner, and do not use it for untrusted repositories or workflows.

### Restricted privilege helper for the QEMU VM test

The VM flash test needs one TAP interface, a temporary IPv4 forwarding setting, and five narrowly scoped IPv4 filter rules plus one NAT rule. It must not receive general root access. The repository helper `scripts/openmanage-vm-net-helper.sh` implements only two fixed operations: `setup` and `cleanup`. It hard-codes the reserved interface `om-vmtap`, host address `10.254.77.1/24` (private range off the home LAN; the test VM uses `10.254.77.2`), disables IPv6 on the host TAP interface, allows host-initiated traffic and its replies, and drops new guest-initiated connections to both the runner host and routed networks. It accepts no caller-supplied command or network parameters. It saves and restores the prior `net.ipv4.ip_forward` value in `/run`.

**After updating the repository, re-install the helper as root** (commands below) before running the VM test; an older installed helper uses a different subnet or broader forwarding and the test will not work with it.

After the helper change is available on the trusted branch, install it from the repository checkout as an administrator:

```bash
sudo install -o root -g root -m 0755 \
  scripts/openmanage-vm-net-helper.sh \
  /usr/local/sbin/openmanage-vm-net
```

Create the exact-command sudoers rule. This grants the `runner` account permission to invoke only the helper's two fixed subcommands:

```bash
printf '%s\n' \
  'runner ALL=(root) NOPASSWD: /usr/local/sbin/openmanage-vm-net setup, /usr/local/sbin/openmanage-vm-net cleanup' \
  | sudo tee /etc/sudoers.d/openmanage-vm-net >/dev/null
sudo chown root:root /etc/sudoers.d/openmanage-vm-net
sudo chmod 0440 /etc/sudoers.d/openmanage-vm-net
sudo visudo -cf /etc/sudoers.d/openmanage-vm-net
```

Verify that the runner account is authorized without executing either network operation:

```bash
sudo -u runner sudo -n -l /usr/local/sbin/openmanage-vm-net setup
sudo -u runner sudo -n -l /usr/local/sbin/openmanage-vm-net cleanup
```

Both commands must list the corresponding command as permitted without asking for a password. Do not test by running `setup` manually; the workflow owns setup and cleanup as a pair. The script installs an EXIT cleanup trap, and the helper also removes partial setup if a setup command fails.

If the runner account is not literally named `runner`, change the fixed `RUNNER_USER` in the helper and the username in the sudoers rule to the actual service account before installing it. Keep the sudoers command paths and arguments exact.

The helper intentionally does not change `/dev/kvm` permissions. QEMU uses KVM only if the runner already has access; otherwise it falls back to TCG emulation. If KVM performance is needed, grant the runner account membership in the host's `kvm` group through normal host administration, then restart the runner service. Do not make `/dev/kvm` world-writable.

### Runner behavior and workflow placement

- `.github/workflows/ci.yml`, trusted main-branch security scans, dependency-lockfile generation, and the opt-in OpenWrt lab/VM tests target `openmanage-ci`.
- Runner switch: `ci.yml`, `security-checks.yml` (non-PR), and `dependency-lockfiles.yml` (generate job) use `runs-on: ${{ vars.CI_RUNNER || 'ubuntu-latest' }}`. With no repo variable they run GitHub-hosted. `publish-image.yml` ignores it and always runs GitHub-hosted (public image, security review S6). To use the VM, set the repository variable `CI_RUNNER` to `openmanage-ci` (Settings → Secrets and variables → Actions → Variables); delete it to go back. The OpenWrt lab/VM-flash workflows stay on `openmanage-ci` only.
- PR Validation and PR security checks also follow `CI_RUNNER`, so with `CI_RUNNER=openmanage-ci` every job spreads across all idle `openmanage-ci` runners (VM and WSL2) and GitHub-hosted minutes are not used. Only the OpenWrt lab/VM-flash jobs need the VM (shared lab concurrency group). Jobs must not bind fixed host ports: the smoke test picks a free port and the PR Postgres service uses a random mapped port, so two runners on one Docker host do not collide. Semgrep runs from its pinned Docker image, so runners need only Docker, not Python venv.
- The dependency-lockfile publish job remains GitHub-hosted. It is a narrowly scoped publication job that does not install dependencies or execute project build/test scripts.
- Image publishing (`publish-image.yml`) runs on the persistent runner, to save hosted minutes. Triggers: nightly cron (03:17 UTC, skipped when `main` already has a `sha-` image), `v*` tags (must be `vX.Y.Z[-suffix]` and on `main`), and manual dispatch. It does not run on pushes to `main`. The job rejects any other ref. Tags: nightly sets `sha-<commit>`, `latest`, `main`; a release sets `vX.Y.Z` and `sha-<commit>`, plus `latest`/`main` when it is the main tip and not a pre-release. Trade-off: the job's short-lived `GITHUB_TOKEN` with `packages: write` is present on the runner while the job runs; `docker/login-action` logs out in its post step. A running publish finishes; a newer run for the same ref replaces one still waiting.
- Docs-only pull requests (every changed file is under `docs/` or ends in `.md`) still run the PR Validation `validate` job on a GitHub-hosted runner, but skip the build, tests, Docker build and smoke test. The check still reports, so it never blocks a required-check rule. Security Checks run as before.
- The UI layout guard runs in the PR Validation `validate` job after the Playwright install: `node --test scripts/ui-layout-guard.test.mjs` proves every rule in `scripts/ui-layout-rules.mjs` fires on a broken fixture and stays quiet on a clean one, then `scripts/ui-layout-guard.mjs` walks every route against the baseline ratchet and `scripts/ui-mockup-map.json` (a new route must get a map entry). Locally: build `web` with `VITE_DEMO=1`, then with the `playwright` package resolvable (`NODE_PATH=<dir with playwright>`), run the same two commands.
- The OpenWrt lab runs a `openwrt/rootfs` container, by default `openwrt/rootfs:x86-64-25.12.6` (apk). The manual-dispatch input `openwrt_image` (or `OPENWRT_IMAGE` for the script) picks another tag, for example `x86-64-24.10.4` for opkg. The workflow checks the value against `^openwrt/rootfs:x86-64-[0-9A-Za-z._-]{1,40}$` and passes it only through an environment variable; scheduled runs use the default. The script accepts 24.10.x and 25.12.x only and detects the package manager in the container. The QEMU VM flash workflow still uses 24.10 images (its test package is an `.ipk`).
- The OpenWrt lab has two suites, chosen by the manual-dispatch input `suite` (or `OPENMANAGE_LAB_SUITE` for the script). The workflow checks the value against `^(essential|full)$` and passes it only through an environment variable.
  - `essential` (the default for manual runs and local runs) covers stack and router start, enrollment with its quick failure cases, password bootstrap, read-only health checks, config snapshot/drift/secret redaction, controlled single-setting changes (stale preview, pending-apply refusal, forced rollback), DHCP reservations, settings batches (apply and forced rollback), Wi-Fi client tracking and naming (connect, DHCP lease name, static host), read-only IPAM, user management, and the monitoring outcomes (online, error, offline). It skips the multi-minute waits and the browser/Playwright install.
  - `full` adds firmware inventory, upgrade plan, prepare and flash scenarios, scheduled snapshots, Wi-Fi client disconnect and history clearing, device backups and restore, built-in RADIUS and EAP-TTLS (needs `eapol_test`), the app-restart monitoring check, and the browser checks (`OPENMANAGE_LAB_BROWSER=1`).
  - Pick `essential` for routine confirmation of a change, and `full` before touching firmware, backup/restore or RADIUS code, or when a release needs the whole picture. The weekly scheduled run (Monday 04:17 UTC) always runs `full`, so the slow areas are still covered even when manual runs stay essential. The script prints which suite is running at the start.
- The OpenWrt lab and QEMU VM workflows share a concurrency group. Do not remove that lock while both tests manipulate host networking.

## Repository hygiene

`scripts/prune-branches.mjs` removes stale branches. A remote branch is deleted only when its latest merged pull request still points at the branch tip (nothing was pushed after the merge), or when it has no commits outside `main`. A local branch is deleted only when it is merged into `main` or matches such a remote branch. Open pull requests, their base branches, `main`, and branches checked out in any worktree are never touched.

It needs `git` with an `origin/main` ref and an authenticated `gh` (`gh auth status`). Dry-run is the default; it fetches `origin` and prunes remote-tracking refs but changes no branch:

```sh
node scripts/prune-branches.mjs
node scripts/prune-branches.mjs --apply
node scripts/prune-branches.mjs --apply --prune-runs=14
```

Before deleting, `--apply` writes local backup refs under `refs/backup/prune-<stamp>/` and deletes each remote branch with a lease, so a branch that moved after the check is skipped instead of removed. Restore one with `git push origin refs/backup/prune-<stamp>/<branch>:refs/heads/<branch>`. The refs exist only in the clone that ran the tool; push the namespace if you need it on the remote, and delete it when no longer needed.

`--prune-runs=N` deletes completed workflow runs older than N days (default 7). It works on its own, with or without branch deletions, and keeps runs whose branch has an open pull request. Deleting runs also deletes their logs and artifacts, so this cannot be undone. Without `--apply` it only prints how many runs would go.

Repository settings already delete branches on merge, so this covers work pushed outside that flow: agent branches, rebases, and direct pushes. It does not prune workflow files, because every file in `.github/workflows/` is part of the CI contract in AGENTS.md. The script reads at most 2000 pull requests; past that, older merged branches are kept rather than deleted.

## Outside agents (handoff briefs)

Handoff briefs for outside agents sit in `docs/handoffs/`. A brief is deleted once every item in it is merged or closed, and only the durable rules move here; the history stays in git.

- Branch `ext/<function>` from the latest `main`. Never put a tool name (`claude`, `glm`, `ai`) in a branch.
- Draft pull request titled `[ext] ...`, one task per pull request, one commit per task, and each commit builds and passes tests alone. An item that turns out to be done already is skipped and named in the pull request body, with the pull request or commit that closed it.
- Before starting, check open pull requests and those merged in the last few days. Stop if an open pull request touches the same files.
- Never self-merge. The owner or a reviewer merges after the checks on the exact head are green, as AGENTS.md requires.
- A UI brief's pull request body carries the side-by-side images and an empty "Differs from mockup" list. When a tool adds a hidden attribution comment naming the requesting account, it goes first in the body.

## Static analysis (gosec + Semgrep)

CI job `static-analysis` in `.github/workflows/security-checks.yml`. Fails on any finding. Local only: no Semgrep login, no telemetry, no SARIF upload. Semgrep rules (Go set) are fetched from a pinned `semgrep-rules` commit; bump `SEMGREP_RULES_SHA` / `SEMGREP_VERSION` / `GOSEC_VERSION` deliberately.

Run locally: `gosec -exclude=G104,G115,G118,G705,G706 ./...` and `semgrep scan --config <semgrep-rules>/go --metrics=off --error .`

### Excluded gosec classes (reviewed 2026-11-05)

| Rule | Why |
| --- | --- |
| G104 | Unchecked `Close()`/cleanup calls on teardown paths, and rollout-pause helpers that already record their own failure. |
| G115 | Integer conversions on bounded protocol values (EAP, IPv4 math, room ids). |
| G118 | Job goroutines (flash, restore, package ops) must outlive the HTTP request. |
| G705 / G706 | Writes are archives, images, SVG, plist; logs go to the operator only. |

### Per-site suppressions

Marked in code with `#nosec Gxxx` (gosec) or `// nosemgrep` (Semgrep) plus a reason: TLS 1.2 pin for EAP-TTLS, MD5 where the RADIUS RFC requires it or the id is non-security, CSRF cookie readable by design, size-capped tar scan, configured build-server fetch, encrypted HA credentials, non-HTML response writes.

Not scanned: Dockerfile and workflow rules (action/base-image digest pinning is tracked separately).

## Isolated test lab (spare router)

A spare OpenWrt router, a spare managed switch and the test AX23 sit behind
their own LAN, `192.168.2.0/24`. The lab's DHCP, VLANs and Wi-Fi never touch
the home LAN (`192.168.1.0/24`). Use this lab for VLAN Phase 4 and switch
tests before any run on home gear.

Status: planned. Spare router arrives in a few days. No device changes yet.

### Topology

```
Internet
   |
[Main router 192.168.1.1]  --- home LAN 192.168.1.0/24 (OpenManage host)
   |  static route: 192.168.2.0/24 via <spare WAN IP>
[Spare router]  WAN = port on home LAN (DHCP reservation)
   |  LAN = 192.168.2.1/24, own DHCP
   +-- [Spare switch] --- lab AP(s)
   +-- [AX23 test device] (cabled to a spare router LAN port)
```

Rules:
- Spare router WAN plugs into the home LAN. Spare switch and AX23 plug only
  into spare router LAN ports.
- Never cable the spare switch to the home switches (.2 or .230).
- Lab LAN must not use `192.168.1.x`. Lab DHCP serves `192.168.2.x` only.

### 1. Spare router base setup

1. Factory reset the spare router. Connect a PC to its LAN port.
2. LAN: IP `192.168.2.1/24`, DHCP on, pool `192.168.2.100-249`.
3. WAN: DHCP client. Plug WAN into a home LAN port.
4. On the home router, add a DHCP reservation for the spare router's WAN MAC
   so its WAN IP never changes. Note the IP as `<spare WAN IP>`.
5. Set a root password and keep it in the password manager, not in this repo.

### 2. Static route on the main router

Main router (`192.168.1.1`), LuCI: Network > Routes > Static IPv4 Routes:

| Field | Value |
|---|---|
| Interface | lan |
| Target | 192.168.2.0 |
| Netmask | 255.255.255.0 |
| Gateway | `<spare WAN IP>` |

Save and apply. Do not change any other main router setting.

### 3. Spare router: allow OpenManage in

Spare router, LuCI: Network > Firewall > Traffic Rules > Add. Source zone: wan,
source address: the OpenManage host address, destination port: `22 80`, action: accept.
Do not open WAN to anything else.

Note: OpenManage reaches the lab device at `192.168.2.x` through the main
router. Replies return through the spare router's default gateway. No NAT
rule is needed on the main router.

### 4. Lab Wi-Fi

Use new SSIDs only, so home clients never roam onto the lab:
- `OM-Lab-Main` (WPA2/WPA3 with its own passphrase)
- `OM-Lab-Guest` (guest test)

Do not reuse home SSIDs or passwords. Do not change home SSIDs.

### 5. Spare switch

- Follow vlan-switch-setup.md for every VLAN step.
- Trunk rule: native VLAN 1, tagged list 1,20. One port per step.
- Do not click Save until the step passes. Power-cycle is the recovery path.
- The PC port stays Access VLAN 1.
- Never use LAG/LAN bond menus.

### 6. AX23 in the lab

- AX23 moves off `192.168.1.3`. Find its new lab address from the spare
  router's DHCP lease list (`192.168.2.x`).
- In OpenManage: remove the old `192.168.1.3` entry or mark it as moved, then
  add the device at its new `192.168.2.x` address. Use the same device name.
- Check: the device shows online and health loads.

### 7. Verify before any test

From the home LAN PC, then from the OpenManage host (the OpenManage host):

```
ping 192.168.2.1          # spare router LAN
ping <AX23 lab IP>        # AX23 in lab
curl -sS http://<AX23 lab IP>/   # reachable
```

Also confirm the home LAN still works: `ping 192.168.1.1` and `ping 192.168.1.3`
(old AX23 address should now be dead or unused).

Pass: all pings reply, OpenManage health loads for the lab AX23, home devices
unchanged.

### 8. Test order

1. **Direct first.** AX23 cabled straight into a spare router LAN port. No
   spare switch, no VLAN. Run sections 6 and 7 and the lab Phase 1-2 checks.
   Pass required before step 2.
2. **VLAN through the switch.** Spare switch between spare router and AX23.
   Run VLAN Phase 4 steps 4.2-4.6 in `tests/ax23-full-run-plan.md` (project Library)
   (path test, router apply, AP apply, SSID, cleanup) using the switch per
   section 5.

### 9. Rollback

- Remove the static route on the main router. Lab becomes unreachable from
  OpenManage, home LAN unaffected.
- Unplug the spare router WAN. Lab keeps running internally.

### Safety rules

- Lab first for every VLAN step. Never run V4/V5a on the home router before
  the lab passes.
- Still never disconnect clients or change SSIDs/passwords on home gear without
  opt-in.
- Firmware flashes stay user-initiated.

## Design notes: 1. Hardening detail (Section 0)

Atomic audit with state changes, login rate limits, request-size and timeout caps, lockfiles, formatting checks, restore drill (re-run on the production LXC before go-live), loopback default bind.

## Design notes: 12. Unified network state (Section 18)

Why: pages used to answer the same question from different sources. The Usage radio tiles counted wired ports only and read 0, while the Map and the device page knew the real clients from `wifi_client_state`. Every such disagreement is a bug the user sees.

Shape:

- `GET /api/network-state` → `{generated_at, state_version, devices, clients, user_facts, usage}`. `usage` (N3, built) is the 24 hour answer of `GET /api/usage` (`loadUsageView`, shared by both): interfaces with series and their clients. The cached snapshot is shared, so the handler removes `usage` for roles without `get_usage` (readonly); a failed usage read gives `null` and does not fail the snapshot. Home, the device page, the topology card and the wiring card read it through `useSharedUsage()`; pages that need another window (Usage, Map, device ports: 1 h) still call `/api/usage?hours=`. `clients` is the same shape as `/api/wifi-clients` (signal, placement, room, connected and last seen), so a page can move over without translating fields.
- `generated_at` is when the snapshot was built, not when it was served. A page can say "as of" without guessing; a later slice can flag a snapshot that is older than a few poll intervals.
- The cache is one mutex-guarded struct on `app`, like the attention feed. It is built with a detached context so a browser that disconnects mid-build does not leave the cache empty for the next caller.
- Both loaders (`loadDevices`, `loadWifiClients`) are shared with the existing handlers, so the old endpoints and the snapshot cannot drift apart. N6 (built for the browser): Home, the device page, the Wi-Fi access point list, the VLAN plan and the path test read devices and clients from the snapshot, and no longer fetch `/api/devices` or `/api/wifi-clients`. The handlers stay: they are the documented API for tokens and integrations (api). The Map and the topology card still fetch clients themselves (the Map needs the read-ok flag and events; topology reads right after a live read).

Failure modes:

- Devices are required: without them the snapshot would silently look empty. A failure returns 500 and the page shows its normal error, never a half snapshot presented as complete.
- Clients are required too, for the same reason: an empty list would read as "no clients" rather than "could not read".
- A failed build is remembered for two seconds, so callers queued behind it fail fast instead of each starting a fresh attempt against a struggling database. The build itself is bounded at ten seconds, under the server write timeout.
- The 10 second TTL bounds the cost of many tabs. Writes drop the cache on the server (`invalidateNetworkState`, called by ingest and by the write handlers), so a read after a write is rebuilt. In the browser (N5, built) `NetworkStateProvider` mounts once above `Dashboard` in `App`, the dashboard device list (`useDevices`) follows the snapshot instead of fetching `/api/devices` itself, and `refresh()` is coalesced: a call made while a read runs makes it go once more afterwards, so it is never answered by a read that began before the write.

What this is not: a second service, a WebSocket, an event bus or a cache in the browser. It is one read-only endpoint over the tables the polls already maintain.

- The retry guard runs in PR Validation after the layout guard: `node scripts/ui-retry-guard.mjs --serve <demo-dist>` (needs `playwright`). Locally against a dev server: `OM_BASE=http://localhost:5173 node scripts/ui-retry-guard.mjs`.
