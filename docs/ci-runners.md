# CI runners

The dedicated Ubuntu VM is the persistent runner for trusted main-branch CI, scheduled security analysis, dependency generation, and opt-in OpenWrt lab tests. Its labels are `self-hosted, Linux, X64, openmanage-ci`. The Windows PC WSL2 runner is no longer targeted by repository workflows.

## Security rules

- The repository is private and PRs come only from the owner, so PR jobs may use self-hosted runners via `CI_RUNNER`. If it ever becomes public, set `CI_RUNNER` back to nothing or restore `ubuntu-latest` for `pull_request` jobs: a PR can edit its own workflow files.
- Self-hosted workflows execute only trusted code from `main`. Any `workflow_dispatch` job targeting this runner must reject refs other than `refs/heads/main`.
- Do not use `pull_request_target` to check out or execute PR code.
- Keep runner service accounts unprivileged. Do not grant blanket passwordless sudo, membership in the `sudo` group, or passwordless access to general-purpose `ip`, `iptables`, `sysctl`, `chmod`, or shell commands.
- Keep the runner dedicated to trusted OpenManage workflows. Do not run untrusted projects or arbitrary workloads on the same account.
- The runner executes one job at a time. GitHub queues additional jobs until it is free. OpenWrt lab and QEMU VM tests also share a concurrency group so their host networking resources cannot overlap.

## Ubuntu runner prerequisites

Install the non-secret system dependencies once, interactively as an administrator:

```bash
sudo apt-get update
sudo apt-get install -y qemu-system-x86 qemu-utils iproute2 iptables eapoltest
```

The Docker Engine and Compose plugin must already be installed, and the `runner` account must be able to use Docker without sudo. The VM flash test downloads official OpenWrt x86-64 images and requires outbound internet access. Chromium system libraries are required because the main-branch smoke test runs its browser navigation check.

## Configure the runner as a persistent service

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

## Restricted privilege helper for the QEMU VM test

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

## Runner behavior and workflow placement

- `.github/workflows/ci.yml`, trusted main-branch security scans, dependency-lockfile generation, and the opt-in OpenWrt lab/VM tests target `openmanage-ci`.
- Runner switch: `ci.yml`, `security-checks.yml` (non-PR), and `dependency-lockfiles.yml` (generate job) use `runs-on: ${{ vars.CI_RUNNER || 'ubuntu-latest' }}`. With no repo variable they run GitHub-hosted. `publish-image.yml` ignores it and always runs GitHub-hosted (public image, security review S6). To use the VM, set the repository variable `CI_RUNNER` to `openmanage-ci` (Settings → Secrets and variables → Actions → Variables); delete it to go back. The OpenWrt lab/VM-flash workflows stay on `openmanage-ci` only.
- PR Validation and PR security checks also follow `CI_RUNNER`, so with `CI_RUNNER=openmanage-ci` every job spreads across all idle `openmanage-ci` runners (VM and WSL2) and GitHub-hosted minutes are not used. Only the OpenWrt lab/VM-flash jobs need the VM (shared lab concurrency group). Jobs must not bind fixed host ports: the smoke test picks a free port and the PR Postgres service uses a random mapped port, so two runners on one Docker host do not collide. Semgrep runs from its pinned Docker image, so runners need only Docker, not Python venv.
- The dependency-lockfile publish job remains GitHub-hosted. It is a narrowly scoped publication job that does not install dependencies or execute project build/test scripts.
- Image publishing (`publish-image.yml`) runs on the persistent runner, to save hosted minutes. Triggers: nightly cron (03:17 UTC, skipped when `main` already has a `sha-` image), `v*` tags (must be `vX.Y.Z[-suffix]` and on `main`), and manual dispatch. It does not run on pushes to `main`. The job rejects any other ref. Tags: nightly sets `sha-<commit>`, `latest`, `main`; a release sets `vX.Y.Z` and `sha-<commit>`, plus `latest`/`main` when it is the main tip and not a pre-release. Trade-off: the job's short-lived `GITHUB_TOKEN` with `packages: write` is present on the runner while the job runs; `docker/login-action` logs out in its post step. A running publish finishes; a newer run for the same ref replaces one still waiting.
- Docs-only pull requests (every changed file is under `docs/` or ends in `.md`) still run the PR Validation `validate` job on a GitHub-hosted runner, but skip the build, tests, Docker build and smoke test. The check still reports, so it never blocks a required-check rule. Security Checks run as before.
- The OpenWrt lab runs a `openwrt/rootfs` container, by default `openwrt/rootfs:x86-64-25.12.6` (apk). The manual-dispatch input `openwrt_image` (or `OPENWRT_IMAGE` for the script) picks another tag, for example `x86-64-24.10.4` for opkg. The workflow checks the value against `^openwrt/rootfs:x86-64-[0-9A-Za-z._-]{1,40}$` and passes it only through an environment variable; scheduled runs use the default. The script accepts 24.10.x and 25.12.x only and detects the package manager in the container. The QEMU VM flash workflow still uses 24.10 images (its test package is an `.ipk`).
- The OpenWrt lab has two suites, chosen by the manual-dispatch input `suite` (or `OPENMANAGE_LAB_SUITE` for the script). The workflow checks the value against `^(essential|full)$` and passes it only through an environment variable.
  - `essential` (the default for manual runs and local runs) covers stack and router start, enrollment with its quick failure cases, password bootstrap, read-only health checks, config snapshot/drift/secret redaction, controlled single-setting changes (stale preview, pending-apply refusal, forced rollback), DHCP reservations, settings batches (apply and forced rollback), Wi-Fi client tracking and naming (connect, DHCP lease name, static host), read-only IPAM, user management, and the monitoring outcomes (online, error, offline). It skips the multi-minute waits and the browser/Playwright install.
  - `full` adds firmware inventory, upgrade plan, prepare and flash scenarios, scheduled snapshots, Wi-Fi client disconnect and history clearing, device backups and restore, built-in RADIUS and EAP-TTLS (needs `eapol_test`), the app-restart monitoring check, and the browser checks (`OPENMANAGE_LAB_BROWSER=1`).
  - Pick `essential` for routine confirmation of a change, and `full` before touching firmware, backup/restore or RADIUS code, or when a release needs the whole picture. The weekly scheduled run (Monday 04:17 UTC) always runs `full`, so the slow areas are still covered even when manual runs stay essential. The script prints which suite is running at the start.
- The OpenWrt lab and QEMU VM workflows share a concurrency group. Do not remove that lock while both tests manipulate host networking.
