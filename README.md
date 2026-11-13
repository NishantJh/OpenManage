# OpenManage

> **Disclaimer:** OpenManage was built with AI assistance under human supervision. It has been tested on a real setup: an OpenWrt main router and four OpenWrt access points, each on different hardware. Safety and security hardening were included as major goals right from the start. Do take backups before you use it to make changes. 

**A lightweight, self-hosted control plane for OpenWrt devices.** Manage several routers and access points from one web interface: add devices, check their health, back up and edit their settings, see Wi-Fi clients on a floor plan, and plan firmware upgrades. It is a smaller, single-app alternative to heavier OpenWISP-style deployments: one Go binary, PostgreSQL, and a React interface. 

And it adds features that non expert users of openwrt may want: ways to improve wifi coverage including channel suggestions based on your data that it collects from your network and devices (auto channel updates also possible), help manage IP allocations and maintain a clean DHCP list, help create VLANs easily, create temporary guest wifi connections with shareable QR codes, apply common settings to APs and suggest best practices, and more. All of this from a modern graphical interface. Makes Openwrt a real choice for users coming from commercial solutions with nice GUI. 

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)


## What it does

- **Add devices in one step.** Enter a device's IP address, check the SSH host-key fingerprint yourself, and enter its root password once. OpenManage installs a generated SSH key and keeps the private key encrypted at rest. The password is not stored.
- **Health and monitoring.** A Home page shows what needs attention. Read-only health checks (RAM, CPU, temperature, flash, /tmp, services) run on demand. Opt-in monitoring keeps 30 days of history. Named maintenance operations (restart DHCP/DNS, reload firewall, restart Wi-Fi, reboot) are audited. Opt-in alerting (ntfy/Gotify) notifies on offline/degraded and recovery. Devices without Wi-Fi can be acknowledged.
- **Backups and restore.** Encrypted device backups (`sysupgrade -b`) with administrator-only download and restore. Restore asks for the administrator's password again. Configuration snapshots (`uci export`) show drift with secrets hidden.
- **Device settings.** A per-device Settings page with Interfaces, DHCP and DNS, Wireless, System, Firewall and a read-only Raw UCI view, plus a read-only view of every value with secret-looking ones hidden. Curated fields are edited in batches with a diff, a backup, a 60-second rollback and a read-back over a fresh connection. Best-practice checks with per-device dismissals and one-click fixes (with undo) are included; undo is also available for settings batches and reservation changes. A guarded mesh-on-wired-AP check and fix is included. Fleet settings apply safe keys (time zone, NTP, DNS servers, domain, lease time) to many devices; shared Wi-Fi keys use the same preview/apply path.
- **Wi-Fi.** A roaming check compares Wi-Fi settings across access points without changing anything; administrators can apply a roaming profile (802.11r/k/v) with an opt-in reconnect and undo. Administrators and operators can show a QR code that joins an existing guest network (a network named `guest...`), built from the saved configuration; temporary guest keys can be created where enabled. An opt-in, fleet-coordinated auto-channel planner is available for 5/6 GHz. Per-room calibration, Home Assistant placement hints and a roaming advisor are built but not yet validated on real hardware. Built-in RADIUS (lab stage, off by default) supports EAP-TTLS with PAP for per-person Wi-Fi sign-in.
- **Addresses (IPAM).** Five tabs (Overview, Addresses, Reservations, Address plan, Automatic) list subnets, DHCP pools, reservations, leases and neighbour-table entries with masked MACs. It flags conflicts, suggests a free address and a DHCP pool, offers a guided "Check my DHCP" cleanup, and (for an enrolled OpenWrt DHCP server) adds, edits and removes reservations through the standard preview/backup/rollback workflow. Opt-in rules can reserve an address automatically or remove reservations for devices unseen for N days, with undo. Notes and role-based address ranges are supported. It never re-addresses a connected device without an explicit opt-in.
- **Floor plan.** Place rooms and access points on a plan. With opt-in client tracking, connected and recently seen clients appear in the room of their access point, with roaming history and room-time/Home Assistant counts. The page is split into Map, Edit rooms and access points, and Room calibration tabs so the map stays clean.
- **Bandwidth and usage.** Opt-in interface counters, per-client Wi-Fi byte counts and hourly rollups, with a Usage page (WAN chart, per-port table, top Wi-Fi devices, device IPs). Both tables sort by any column. Off by default; administrators can delete the collected data.
- **Firmware and packages.** Firmware inventory per device, an upgrade plan for any release the build server offers, a prepared image with a hash check, a pinned pre-flash backup, and a flash you confirm by typing the device name. Staged rollouts (draft, immutable plan preview, canary gating) are available. Third-party packages are registered from a file or release link, checked by hand and confirmed by SHA-256. Installs and removals are started by an administrator, never by a flash.
- **Users and audit.** Administrator, operator and read-only roles, and an audit trail of key actions.

Every device change is user-started, except the three opt-in IPAM rules (fixed-address conflict, a tagged client's current address, and stale-reservation removal), which are limited, audited and undoable. OpenManage does not flash, install or reconfigure anything else on its own. It runs only typed, server-defined operations, never a shell command from the browser.

## Current status
**Built and usable today:** everything above. Some of it is opt-in or behind a flag, and several pieces have only been checked on a VM or lab hardware. Single-device flashing has been tested on an OpenWrt x86-64 VM and once on a physical Archer AX23 (25.12.5 to 25.12.6). The LuCI-after-flash issue from that run is fixed: stock-image packages are now requested in the build. Alert delivery (ntfy/Gotify), best-practice checks with one-click fixes and undo, IPAM reservation, cleanup and pool writes, usage tracking, fleet settings for a small set of safe keys, read-only VLAN discovery and planning, and the UI v2 shell are all built.

**Not yet available or not yet validated** (see [plan.md](plan.md) for the full roadmap, in priority order):

- **Firmware:** a recorded hardware qualification (needs a recovery drill) and self-hosted ASU mode. Fleet flashing stays blocked until a single-device upgrade is recorded as qualified on real hardware.
- **Addresses:** I3/I3b/I5 Auto reservation writes, the guided "Check my DHCP" cleanup, the DHCP pool suggestion and the stale-reservation rule are built but not yet validated on a real router.
- **Wi-Fi:** per-room calibration, Home Assistant placement hints, learned roaming settings and the auto-channel planner are built but not yet validated on real APs. R1b for apk (25.x) is open.
- **Guest Wi-Fi:** temporary guest keys and Telegram bot commands are built (keys behind `OPENMANAGE_GUEST_PASS_KEYS`) but not yet tested against real Telegram or a real device; the E3c list/remove UI and bot creation of a guest network (E4) are not built.
- **Bandwidth and flow tracking:** B1 interface counters, per-client Wi-Fi bytes and hourly rollups are built; B0 still needs to run on real devices, and B2 and B3 are not.
- **Central settings:** S1-S4, W1-W4, F1 and F4 are built; remaining are F2-F3 (a shared Wi-Fi network with a sealed passphrase, secret drift), new-device templates (T), a Software page, and the Opus review/rework. Real-device checks for S4, W1 and the fleet keys are pending.
- **VLANs:** read-only V1 topology discovery and the V2 plan are built; the path test and the apply steps across the router, switches and access points are planned.
- **Mobile UI** (not started).
- **RADIUS:** MAC authentication, pushing AP RADIUS settings through the Section 3 workflow, dynamic VLAN per user, and confirmed client coverage (iPhone test pending; Android and Windows untested).
- **SSH key rotation and encryption-key rotation** are later. Direct HTTP is still supported on a trusted LAN.
- **UI redesign:** U0-U13 are built and the app uses the light/dark v2 shell; a real-device UI check remains. The commercial-license link needs a public `COMMERCIAL.md`.

Work in review is listed under [open pull requests](https://github.com/NishantJh/OpenManage/pulls).

## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature, modular suite for managing OpenWrt networks. It covers far more than OpenManage does, so choose it if you need that wider scope. OpenManage is for people who want a smaller, single-app tool:

- **Lighter to run:** one Go binary and one PostgreSQL database. No Redis, worker, or other runtime service.
- **No agent on devices:** OpenManage connects over SSH with a pinned host-key fingerprint.
- **Narrower scope:** no templates, zero-touch provisioning, network-topology writes or switch configuration (read-only VLAN discovery and planning are built), or VPN/PKI management. Configuration changes are limited to a curated set of settings so far.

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

   To use the prebuilt image instead, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` in `.env`, then run `docker compose pull && docker compose up -d`. To verify the image was built by this repository's workflow: `cosign verify ghcr.io/nishantjh/openmanage:latest --certificate-identity-regexp "^https://github.com/NishantJh/OpenManage/\.github/workflows/publish-image\.yml@" --certificate-oidc-issuer https://token.actions.githubusercontent.com`.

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
