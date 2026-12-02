# OpenManage

> **Disclaimer:** OpenManage was built with AI assistance under human supervision. It has been tested on a real setup: an OpenWrt main router and four OpenWrt access points, each on different hardware. Safety and security hardening were included as major goals right from the start. Do take backups before you use it to make changes. 

**A lightweight, self-hosted control plane for OpenWrt devices.** Manage several routers and access points from one web interface: add devices, check their health, back up and edit their settings, see Wi-Fi clients on a floor plan, and plan firmware upgrades. It is a smaller, single-app alternative to heavier OpenWISP-style deployments: one Go binary, PostgreSQL, and a React interface. 

And it adds features that non expert users of openwrt may want: ways to improve wifi coverage including channel suggestions based on your data that it collects from your network and devices (auto channel updates also possible), help manage IP allocations and maintain a clean DHCP list, help create VLANs easily, create temporary guest wifi connections with shareable QR codes, apply common settings to APs and suggest best practices, and more. All of this from a modern graphical interface. Makes Openwrt a real choice for users coming from commercial solutions with nice GUI. 

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)

## What it does

- **Devices:** add in one step (pinned SSH host key), health and opt-in monitoring, named maintenance operations, alerts (ntfy/Gotify), roles and audit trail.
- **Backups and settings:** encrypted device backups with password-gated restore; config snapshots with drift; per-device Settings (interfaces, DHCP/DNS, Wireless, System, Firewall) and fleet settings, always with preview, backup, 60 s rollback and undo.
- **Firmware:** upgrade plans, prepared and hash-checked images, pinned pre-flash backup, flash confirmed by typing the device name, staged rollouts, package sets.
- **Addresses (IPAM):** subnets, conflicts, reservations, DHCP cleanup and pool suggestion, guided fixes, opt-in automatic rules.
- **Wi-Fi:** roaming check and profile, floor plan with client tracking, calibration, auto channel, Home Assistant hints, guest QR codes and temporary guest keys.
- **VLANs:** read-only discovery and plan, tagged-path test, router and AP apply with undo. Switches are never configured.
- **Usage:** interface counters, per-client and per-device bandwidth.

Every device change is user-started, except opt-in rules (limited, audited, undoable). It runs only typed, server-defined operations, never a shell command from the browser. What is built, planned and still to test: [plan.md](plan.md).


## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature, modular suite for managing OpenWrt networks. It covers far more than OpenManage does, so choose it if you need that wider scope. OpenManage is for people who want a smaller, single-app tool:

- **Lighter to run:** one Go binary and one PostgreSQL database. No Redis, worker, or other runtime service.
- **No agent on devices:** OpenManage connects over SSH with a pinned host-key fingerprint.
- **Narrower scope:** no templates, zero-touch provisioning, network-topology writes or switch configuration (read-only VLAN discovery and planning are built), or VPN/PKI management. Configuration changes are limited to a curated set of settings so far.

Check each project's documentation for current requirements before you choose.

## Quick install

OpenManage is designed to run in Docker Compose inside a Proxmox LXC. The [home setup guide](docs/operations.md#home-setup-on-proxmox-install-add-devices-get-ready-for-wi-fi-sign-in) covers that path from start to enrolled devices.

1. Clone the repository, enter its directory, and copy `.env.example` to `.env`.
2. Set `POSTGRES_PASSWORD` to a unique random value.
3. First start: open the web page. It asks for a one-time setup code printed in the server log (`docker compose logs app`), an administrator name and a password of at least 12 characters, then shows a recovery key once. Save it: it is the encryption key that protects stored device credentials, and without it they cannot be recovered. To skip the screen, set `OPENMANAGE_ADMIN_USERNAME`, `OPENMANAGE_ADMIN_PASSWORD` and your own `OPENMANAGE_ENCRYPTION_KEY` (`openssl rand -base64 32`) in `.env`. See [Backup and recovery](docs/operations.md#backup-and-recovery).
4. Set `OPENMANAGE_PORT`. The default, `127.0.0.1:8080`, is reachable only from the server itself. For LAN access, use the server's LAN address, such as `192.168.1.10:8080`.
5. **Choose your transport before logging in from another device.** Default: put OpenManage behind a trusted HTTPS reverse proxy and set `OPENMANAGE_COOKIE_SECURE=true` ([HTTPS guide](docs/operations.md#https-deployment-recommended-default)). Direct HTTP works only on a trusted, isolated LAN, because logins and session cookies are not encrypted in transit. Do not use it on guest Wi-Fi, shared networks, or the internet.
6. Start the stack:

   ```sh
   docker compose up -d --build      # build from this checkout
   docker compose logs -f app
   ```

   To use the prebuilt image instead, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` in `.env`, then run `docker compose pull && docker compose up -d`. To verify the image was built by this repository's workflow: `cosign verify ghcr.io/nishantjh/openmanage:latest --certificate-identity-regexp "^https://github.com/NishantJh/OpenManage/\.github/workflows/publish-image\.yml@" --certificate-oidc-issuer https://token.actions.githubusercontent.com`.

The app runs its SQL migrations at startup. Its data is kept in the `openmanage_db` volume. Read [Backup and recovery](docs/operations.md#backup-and-recovery) before upgrades and before you enroll devices.

## Documentation

- [plan.md](plan.md): summary, done, planned, tests remaining, and the docs map.
- [docs/operations.md](docs/operations.md): install, backup and recovery, HTTPS, monitoring.
- [docs/development.md](docs/development.md): architecture, CI, test lab. [docs/api.md](docs/api.md): every route.
- [docs/reviews.md](docs/reviews.md): security audit and reviews. Topic designs are listed in plan.md.
- [AGENTS.md](AGENTS.md): rules for contributors and coding agents.


## Development

- Frontend: `cd web && npm ci && npm run build`. Use `npm run dev` for the Vite dev server.
- Embedded assets: the Go build needs the built frontend. Copy it first, as CI does: `mkdir -p cmd/openmanage/web/dist && cp -a web/dist/. cmd/openmanage/web/dist/`. The Docker build does this itself.
- Backend checks, from the repository root:

  ```sh
  gofmt -l cmd/openmanage/*.go      # must print nothing
  go vet ./...
  go test ./...
  staticcheck ./...                 # go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
  ```

  Tests that need PostgreSQL run only when `OPENMANAGE_TEST_DATABASE_URL` is set.
- Disposable stack smoke test: `bash scripts/smoke-test.sh`. Restore drill: `scripts/restore-drill.sh`. Real-OpenWrt lab (needs Docker): `bash scripts/openwrt-lab-test.sh`.

Contributors follow [AGENTS.md](AGENTS.md) for workflow, safety rules and the code quality standard.

## Security

Keep OpenManage on a trusted LAN, prefer HTTPS, set `OPENMANAGE_COOKIE_SECURE=true` behind a TLS-terminating proxy, and never forward its port from the internet. Read the [safety audit](docs/reviews.md#openmanage-safety-audit) before you rely on it for routine administration.

## Support and contributions

OpenManage is open source under [AGPL-3.0-or-later](LICENSE) and free to use. A [paid commercial license](COMMERCIAL.md) is available for businesses that do not want the AGPL terms. It has taken a lot of my time, plus real costs for AI tools and the CI machine (a few hundred USD so far). If it is useful to you, donations toward further development are welcome: [Ko-fi](https://ko-fi.com/nishant19836) · [PayPal](https://paypal.me/nishantjha1659). Bug reports and testing on other hardware help just as much. Donations do not grant commercial license rights.
