# OpenManage

> **Disclaimer:** OpenManage was built with AI assistance under human supervision. It has been tested on a real setup: an OpenWrt main router and four OpenWrt access points, each on different hardware. Safety and security hardening were included as major goals right from the start. Do take backups before you use it to make changes. 

**A lightweight, self-hosted control plane for OpenWrt devices.** Manage several routers and access points from one web interface: add devices, check their health, back up and edit their settings, see Wi-Fi clients on a floor plan, and plan firmware upgrades. It is a smaller, single-app alternative to heavier OpenWISP-style deployments: one Go binary, PostgreSQL, and a React interface. 

And it adds features that non expert users of openwrt may want: ways to improve wifi coverage including channel suggestions based on your data that it collects from your network and devices (auto channel updates also possible), help manage IP allocations and maintain a clean DHCP list, help create VLANs easily, create temporary guest wifi connections with shareable QR codes, apply common settings to APs and suggest best practices, and more. All of this from a modern graphical interface. Makes Openwrt a real choice for users coming from commercial solutions with nice GUI. 

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)

> **Early development.** Do not expose OpenManage to the public internet, and do not rely on it for routine device administration until the remaining [safety audit](docs/security-audit.md) items are done. See [Status](#status).

## What it does

- **Add devices in one step.** Enter a device's IP address, check the SSH host-key fingerprint yourself, and enter its root password once. OpenManage installs a generated SSH key and keeps the private key encrypted at rest. The password is not stored.
- **Health and monitoring.** A Home page shows what needs attention. Read-only health checks run on demand. Opt-in monitoring keeps 30 days of history.
- **Backups and restore.** Encrypted device backups (`sysupgrade -b`) with administrator-only download and restore. Restore asks for the administrator's password again. Configuration snapshots (`uci export`) show drift with secrets hidden.
- **Device settings.** A LuCI-like view of each device's settings, with secret-looking values hidden. Administrators can edit a curated set of fields as a batch, with a diff, a backup, a 60-second rollback and a read-back over a fresh connection.
- **Wi-Fi.** A roaming check compares Wi-Fi settings across access points without changing anything. Administrators and operators can show a QR code that joins an existing guest network (a network named `guest...`), built from the saved configuration. Each view is audited, and the password is never shown as text. Built-in RADIUS (lab stage, off by default) supports EAP-TTLS with PAP for per-person Wi-Fi sign-in.
- **Addresses (read-only IPAM).** Subnets, DHCP pools, reservations, leases and neighbour-table entries in one list, with masked MACs. It flags conflicts (one IP claimed by two devices, reservations inside the pool, fixed addresses inside the pool, duplicate names) and can suggest a free address outside the pool. It never changes anything.
- **Floor plan.** Place rooms and access points on a plan. With opt-in client tracking, connected and recently seen clients appear in the room of their access point, with roaming history.
- **Firmware and packages.** Firmware inventory per device, an upgrade plan for any release the build server offers, a prepared image with a hash check, a pinned pre-flash backup, and a flash you confirm by typing the device name. Third-party packages are registered from a file or release link, checked by hand and confirmed by SHA-256. Installs and removals are started by an administrator, never by a flash.
- **Users and audit.** Administrator, operator and read-only roles, and an audit trail of key actions.

Every device change is user-started. OpenManage does not flash, install or reconfigure anything on its own. It runs only typed, server-defined operations, never a shell command from the browser.

## Status

**Working today:** everything above. Single-device flashing has been tested on an OpenWrt x86-64 VM and once on a physical Archer AX23 (25.12.5 to 25.12.6). Known issue from that flash: LuCI was missing afterwards (stock-image packages not requested in the build); a fix is planned.

**Not yet available** (see [plan.md](plan.md) for the full roadmap, in priority order):

- **Firmware:** the LuCI-after-flash fix, a recorded hardware qualification (needs a recovery drill), and resume after pausing a staged rollout. Fleet flashing stays blocked until a single-device upgrade is recorded as qualified on real hardware.
- **Addresses:** notes per address, and an address plan that proposes reservations by device role.
- **Wi-Fi:** per-room calibration, Home Assistant placement hints, and roaming settings learned from collected data.
- **Guest Wi-Fi:** chat bot commands for a temporary guest QR or a new guest network.
- **Bandwidth and flow tracking** per access point and per device.
- **Central settings:** passphrase editing, one set of settings for many devices, best-practice checks, and a Software page.
- **VLANs** across the router, switches and access points.
- RADIUS: MAC authentication, and confirmed client coverage (iPhone test pending; Android and Windows untested).
- Alert delivery, SSH key rotation, and encryption-key rotation. Direct HTTP is still supported on a trusted LAN.

Work in review is listed under [open pull requests](https://github.com/NishantJh/OpenManage/pulls).

## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature, modular suite for managing OpenWrt networks. It covers far more than OpenManage does, so choose it if you need that wider scope. OpenManage is for people who want a smaller, single-app tool:

- **Lighter to run:** one Go binary and one PostgreSQL database. No Redis, worker, or other runtime service.
- **No agent on devices:** OpenManage connects over SSH with a pinned host-key fingerprint.
- **Narrower scope:** no templates, zero-touch provisioning, network topology, or VPN/PKI management. Configuration changes are limited to a curated set of settings so far.

Check each project's documentation for current requirements before you choose.

## Quick install

OpenManage is designed to run in Docker Compose inside a Proxmox LXC. The [home setup guide](docs/home-setup.md) covers that path from start to enrolled devices.

1. Clone the repository, enter its directory, and copy `.env.example` to `.env`.
2. Set `POSTGRES_PASSWORD` and `OPENMANAGE_ADMIN_PASSWORD` to unique random values. The administrator password must be at least 12 characters. The first administrator is created only when the users table is empty.
3. Set `OPENMANAGE_ENCRYPTION_KEY` to a base64-encoded 32-byte key (`openssl rand -base64 32`). Back it up with the database. Without it, stored device credentials cannot be recovered. See [Backup and recovery](docs/backup-recovery.md).
4. Set `OPENMANAGE_PORT`. The default, `127.0.0.1:8080`, is reachable only from the server itself. For LAN access, use the server's LAN address, such as `192.168.1.10:8080`.
5. **Choose your transport before logging in from another device.** Default: put OpenManage behind a trusted HTTPS reverse proxy and set `OPENMANAGE_COOKIE_SECURE=true` ([HTTPS guide](docs/https.md)). Direct HTTP works only on a trusted, isolated LAN, because logins and session cookies are not encrypted in transit. Do not use it on guest Wi-Fi, shared networks, or the internet.
6. Start the stack:

   ```sh
   docker compose up -d --build      # build from this checkout
   docker compose logs -f app
   ```

   To use the prebuilt image instead, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` in `.env`, then run `docker compose pull && docker compose up -d`.

The app runs its SQL migrations at startup. Its data is kept in the `openmanage_db` volume. Read [Backup and recovery](docs/backup-recovery.md) before upgrades and before you enroll devices.

## Documentation

The full, grouped index is [docs/README.md](docs/README.md). The most useful starting points:

- [Home setup](docs/home-setup.md): install on Proxmox and add devices.
- [Backup and recovery](docs/backup-recovery.md): protect the database and the encryption key.
- [HTTP API](docs/api.md): every route and its role rules.
- [Architecture](docs/architecture.md): how the app is put together.
- [Security audit](docs/security-audit.md): open and closed safety findings.
- [plan.md](plan.md): the roadmap and what is done.

## Design principles

- One Go process plus PostgreSQL. No Redis until a measured need justifies it. Compose limits the app to 192 MiB and PostgreSQL to 256 MiB.
- UI assets are embedded in the Go binary.
- Typed, server-defined device operations. The browser never sends arbitrary shell commands.
- Changes are reviewable, auditable and recoverable before they reach more than one device.
- Small, reversible pull requests, with additive database changes where possible.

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

Contributors follow [AGENTS.md](AGENTS.md) for workflow and safety rules, and [CODEQUALITY.md](CODEQUALITY.md) for code quality.

## Security

Keep OpenManage on a trusted LAN, prefer HTTPS, set `OPENMANAGE_COOKIE_SECURE=true` behind a TLS-terminating proxy, and never forward its port from the internet. Read the [safety audit](docs/security-audit.md) before you rely on it for routine administration.

## Support and contributions

OpenManage is free for personal, non-commercial use under the [license](LICENSE). Commercial use needs a paid license, see [COMMERCIAL.md](COMMERCIAL.md). It has taken a lot of my time, plus real costs for AI tools and the CI machine (a few hundred USD so far). If it is useful to you, donations toward further development are welcome but never expected: [Ko-fi](https://ko-fi.com/nishant19836) · [PayPal](https://paypal.me/nishantjha1659). Bug reports and testing on other hardware help just as much. Donations do not grant commercial rights.
