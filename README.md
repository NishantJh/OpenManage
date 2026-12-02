# OpenManage

![Home page](docs/images/home-light-1440.webp)

**A lightweight, self-hosted control plane for OpenWrt devices.** Manage your OpenWrt router and access points from one modern web page. **Complicated, multi-step jobs (VLANs, roaming, firmware, backups, rollbacks) become guided clicks with previews and undo, not terminal commands.** No agent on the devices. One app plus PostgreSQL.

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)

> **Built with AI.** OpenManage was written with AI assistance under human supervision. It was tested on a real home network: one OpenWrt main router and four OpenWrt access points on different hardware. Safety and security were goals from the start, but it is still young software. **Back up your devices before you change anything.**

## Features

Each feature links to its own page with more detail.

- **[Devices](docs/features/devices.md):** add a device in one step with a pinned SSH key, see health, run named maintenance actions, get alerts (ntfy, Gotify), keep an audit trail.
- **[Backups and settings](docs/features/backups-and-settings.md):** encrypted backups, password-gated restore, per-device and fleet settings. Every change has a preview, a backup, a 60 s automatic rollback and undo.
- **[Firmware](docs/features/firmware.md):** upgrade plans, checked images, backup before flash, flash confirmed by typing the device name, staged rollouts.
- **[Addresses](docs/features/addresses.md):** see IP addresses, conflicts and reservations. Clean up DHCP. Get guided fixes.
- **[Wi-Fi](docs/features/wifi.md):** roaming check, floor-plan map with clients, channel suggestions from your own data (automatic channel updates optional), Home Assistant hints.
- **[Guest Wi-Fi](docs/features/guest-wifi.md):** share the guest network with a QR code, temporary guest keys.
- **[VLANs](docs/features/vlans.md):** discover, plan, test the tagged path, apply to router and APs with undo.
- **[Usage](docs/features/usage.md):** traffic per interface, device and client.
- **[Security](docs/features/security.md):** typed operations only, encrypted secrets, roles, optional two-step login.
- **[RADIUS (optional)](docs/radius.md):** built-in server, off by default.

All docs: [docs/README.md](docs/README.md). Features that are built but still switched off until tested on hardware are listed there.

## Screenshots

These are design mockups of the interface (sample data).

| Map | Wi-Fi |
|---|---|
| ![Map](docs/images/map-light-1440.webp) | ![Wi-Fi](docs/images/wifi-light-1440.webp) |
| **Device** | **Settings (dark)** |
| ![Device](docs/images/device-light-1440.webp) | ![Settings](docs/images/settings-dark-1440.webp) |

Phone-friendly, light and dark, **Simple** mode for newcomers and **Expert** mode for the details.

## Install

Full guide: [docs/install.md](docs/install.md). Short version below.

### Docker (recommended)

Run it on a machine that stays on: a small server, a Proxmox LXC, a NAS.

```sh
git clone https://github.com/NishantJh/OpenManage.git
cd OpenManage
cp .env.example .env        # set POSTGRES_PASSWORD to a long random value
docker compose up -d --build
docker compose logs app     # shows the one-time setup code
```

Open `http://127.0.0.1:8080` (or the address you set in `OPENMANAGE_PORT`). Enter the setup code, choose an administrator name and password (12+ characters), and **save the recovery key** it shows once: without it stored device credentials cannot be recovered.

To use the prebuilt image instead of building, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` in `.env`, then `docker compose pull && docker compose up -d`.

Use HTTPS (a reverse proxy) for anything beyond a trusted, isolated LAN: [docs/operations.md](docs/operations.md#https-deployment-recommended-default).

### Windows (.exe)

Download `openmanage.exe` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page and follow [docs/install.md](docs/install.md#windows-exe).

> **Caution:** OpenManage only works while it is running. If you close it or the PC sleeps, **data collection, monitoring, alerts, scheduled backups, automatic channel updates and automatic rules all stop.** For a network you rely on, use Docker on an always-on machine.

## Docs

[docs/README.md](docs/README.md) is the map: [install](docs/install.md), [operations](docs/operations.md) (backup, HTTPS, upgrades), [features](docs/features/), [API](docs/api.md). Contributors: [docs/dev/README.md](docs/dev/README.md) and [AGENTS.md](AGENTS.md).

## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature suite that covers far more. Choose it if you need templates, zero-touch provisioning or VPN management. OpenManage is smaller: one Go binary, one database, nothing installed on devices, a curated set of settings. Check each project's docs before you choose.

## License

Dual license: [AGPL-3.0](LICENSE), or a paid [commercial license](COMMERCIAL.md). Contributions: [CONTRIBUTING.md](CONTRIBUTING.md).
