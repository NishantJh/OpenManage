# OpenManage

**A lightweight, self-hosted control plane for OpenWrt devices.** Manage several routers and access points from one modern web interface: add devices, watch their health, back up and edit their settings, see Wi-Fi clients on a floor plan, and plan firmware upgrades. It is a smaller, single-app alternative to heavier OpenWISP-style deployments: one Go binary, PostgreSQL, and a React interface.

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)
[![CodeQL](https://github.com/NishantJh/OpenManage/actions/workflows/codeql.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/codeql.yml)
[![Support on Ko-fi](https://img.shields.io/badge/Ko--fi-support-ff5e5b?logo=kofi&logoColor=white)](https://ko-fi.com/nishant19836)
[![Donate with PayPal](https://img.shields.io/badge/PayPal-donate-003087?logo=paypal&logoColor=white)](https://paypal.me/nishantjha1659)

> **Early development.** Do not expose OpenManage to the public internet, and do not rely on it for routine device administration until the remaining [safety audit](docs/security-audit.md) items are done. See [Status](#status).

## What it does

- **Add devices in one step.** Enter a device's IP address, a host-key fingerprint you verified, and its root password. The password is used once and never stored. OpenManage installs a generated SSH key, checks that it works, and keeps the private key encrypted at rest.
- **Home and health.** A Home page shows what needs attention. Read-only health checks run on demand, and opt-in monitoring keeps 30 days of history.
- **Backups.** Encrypted device backups (`sysupgrade -b`) with download and admin-only restore. Restore asks for the administrator's password again and checks that OpenManage can still sign in afterwards. Configuration snapshots (`uci export`) show drift with secrets redacted.
- **Device settings.** A LuCI-like view of each device's settings, with secret-looking values hidden. Administrators can edit a curated set of fields as a batch, with a diff, a backup, a 60-second rollback and a read-back over a fresh connection.
- **Wi-Fi and people.** A roaming check compares Wi-Fi settings across access points and radios (security, passphrase, 802.11r/k/v, missing bands) without changing anything.
- **Map.** Place rooms and access points on your floor plan. With opt-in client tracking, connected and recently seen clients appear as dots in the room of their access point, with roaming history. Client names come from your router's DHCP leases and DNS.
- **Updates.** Firmware inventory per device, an upgrade plan for any release the build server offers, a prepared image with a hash check, a pinned pre-flash backup, and a flash you confirm by typing the device name. Installed third-party packages (such as themes) can be reinstalled afterwards, on request.
- **Users and audit.** Administrator, operator and read-only roles, and an audit trail of key actions.
- **Built-in RADIUS (lab stage, off by default).** EAP-TTLS with inner PAP, and plain PAP, for Wi-Fi sign-in.

Every device change is user-started. OpenManage never flashes, installs or reconfigures on its own, and it only runs typed, server-defined operations, never a shell command from the browser.

## Status

**Working today:** everything above. Flashing has been tested on a QEMU OpenWrt VM, not yet on real hardware.

**Not yet available:**

- Staged firmware rollouts across several devices (in progress; they stay blocked until a single-device upgrade is qualified on real hardware).
- Editing Wi-Fi passphrases and other secret values, and settings outside the curated list.
- A Software page for installing and removing packages.
- Alert delivery, SSH key rotation, and encryption-key rotation.
- Confirmed RADIUS client coverage (iPhone test pending, Android and Windows untested) and MAC authentication.
- HTTPS as the documented default. Direct HTTP is still supported on a trusted LAN.

The detailed roadmap is in [plan.md](plan.md). Work in review is listed under [open pull requests](https://github.com/NishantJh/OpenManage/pulls).

## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature, modular open-source suite for managing OpenWrt networks. It covers far more than OpenManage does today, so choose it if you need that wider scope. OpenManage is for people who want a smaller, single-app tool:

- **Lighter to run:** one Go binary and one PostgreSQL database. No Redis, worker, or other runtime service by default.
- **No agent on devices:** OpenManage connects over SSH with a pinned host-key fingerprint.
- **Narrower scope:** no templates, zero-touch provisioning, network topology, or VPN/PKI management. Configuration changes are limited to a curated set of settings so far.

Check each project's documentation for current requirements before you choose.

## Install

OpenManage is designed to run in Docker Compose inside a Proxmox LXC. [Home setup](docs/home-setup.md) walks through that path from start to enrolled devices.

1. Clone the repository and enter its directory.
2. Copy `.env.example` to `.env`.
3. Set `POSTGRES_PASSWORD` and `OPENMANAGE_ADMIN_PASSWORD` to unique random values. The administrator password must be at least 12 characters. The initial administrator is created only when the users table is empty, so later changes to these variables do not reset an existing account.
4. Set `OPENMANAGE_ENCRYPTION_KEY` to a base64-encoded 32-byte random key, and back it up together with the database. Losing it makes stored device credentials unrecoverable. See [Backup and recovery](docs/backup-recovery.md).
5. Set `OPENMANAGE_PORT`. The default, `127.0.0.1:8080`, is reachable only from the server itself or a reverse proxy on it. For LAN access, bind to the server's LAN address, such as `192.168.1.10:8080`.
6. **Choose your transport before logging in from another device.** Preferred: put OpenManage behind a trusted HTTPS reverse proxy such as Caddy, and set `OPENMANAGE_COOKIE_SECURE=true`. Direct HTTP (`http://<server-lan-ip>:8080`) works on a trusted, isolated LAN, but logins and session cookies are not encrypted in transit. Do not use it on guest Wi-Fi, untrusted VLANs, shared networks, or across the internet.
7. Start the stack. To build from this checkout:

   ```sh
   docker compose up -d --build
   docker compose logs -f app
   ```

   To use the prebuilt image instead, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` in `.env`, then run `docker compose pull && docker compose up -d`. CI publishes that image on every push to `main`.

The app runs its SQL migrations at startup. Its data is kept in the `openmanage_db` volume. Read [Backup and recovery](docs/backup-recovery.md) before upgrades or before you enroll devices.

## Documentation

| Document | What it covers |
| --- | --- |
| [Home setup](docs/home-setup.md) | Installing on a Proxmox LXC and enrolling devices |
| [Backup and recovery](docs/backup-recovery.md) | Database and encryption-key backup, and the restore drill |
| [API reference](docs/api.md) | Every HTTP route, role rules and error codes |
| [Wi-Fi floor plan and clients](docs/device-location-map.md) | Floor plan, client tracking and roaming history |
| [Built-in RADIUS](docs/radius-design.md) | Design and threat model for Wi-Fi sign-in |
| [Wi-Fi sign-in setup](docs/radius-client-setup.md) | AP configuration and the device test checklist |
| [Firmware upgrades](docs/firmware-upgrades.md) | Firmware design, the upgrade plan and the device backups |
| [Security audit](docs/security-audit.md) | Open and closed safety findings |
| [Architecture](docs/architecture.md) | How the app is put together |
| [plan.md](plan.md) | The roadmap and what is done |

## Documentation

| Document | What it covers |
| --- | --- |
| [Home setup](docs/home-setup.md) | Installing on a Proxmox LXC and enrolling devices |
| [Backup and recovery](docs/backup-recovery.md) | Database and encryption-key backup, and the restore drill |
| [API reference](docs/api.md) | Every HTTP route, role rules and error codes |
| [Wi-Fi floor plan and clients](docs/device-location-map.md) | Floor plan, client tracking and roaming history |
| [Firmware upgrades](docs/firmware-upgrades.md) | Upgrade design, flashing, and device backups |
| [Built-in RADIUS](docs/radius-design.md) | Design and threat model for Wi-Fi sign-in |
| [Wi-Fi sign-in setup](docs/radius-client-setup.md) | AP configuration and the device test checklist |
| [Security audit](docs/security-audit.md) | Open and closed safety findings |
| [Architecture](docs/architecture.md) | How the app is put together |
| [plan.md](plan.md) | The roadmap and what is done |

## Design principles

- One Go process plus PostgreSQL. No Redis until a measured need justifies it. Compose limits the app to 192 MiB and PostgreSQL to 256 MiB.
- UI assets are embedded in the Go binary.
- Typed, server-defined device operations. The browser never sends arbitrary shell commands.
- Changes are reviewable, auditable and recoverable before they roll out to more than one device.
- Small, reversible pull requests, with additive database changes where possible.

## Development

Frontend: `cd web`, then `npm ci` and `npm run dev`.

Go: `go test ./...` and `go run ./cmd/openmanage`. Build the frontend into `cmd/openmanage/web/dist` first; the Docker build does this automatically.

Real-OpenWrt lab: `bash scripts/openwrt-lab-test.sh` needs Docker. It runs enrollment, health checks and monitoring against a disposable OpenWrt container. CI runs it weekly and on demand from the "OpenWrt lab" workflow.

Contributors follow [AGENTS.md](AGENTS.md) for workflow and safety rules, and [CODEQUALITY.md](CODEQUALITY.md) for code quality.

## Security

Keep OpenManage on a trusted LAN, prefer HTTPS, set `OPENMANAGE_COOKIE_SECURE=true` behind a TLS-terminating proxy, and never forward its port from the internet. Read the [safety audit](docs/security-audit.md) before you rely on it for routine administration.

## Support

OpenManage is free and open source. If it saves you time, you can support it on [Ko-fi](https://ko-fi.com/nishant19836) or [PayPal](https://paypal.me/nishantjha1659).
