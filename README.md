# OpenManage

![Home page](docs/images/home-light.webp)

### Your OpenWrt network, managed in clicks. Not in a terminal.

**OpenManage is a free, self-hosted control plane for OpenWrt routers and access points.** Every hard job (add a device, roam between access points, build a VLAN, update firmware, restore a backup) is a **guided wizard** with a preview, a backup and an undo. No SSH knowledge. Nothing installed on your devices. One app plus PostgreSQL.

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)

> **Built with AI.** OpenManage was written with AI assistance under human supervision. It was tested on a real home network: one OpenWrt main router and four OpenWrt access points on different hardware. Safety and security were goals from the start, but it is still young software. **Back up your devices before you change anything.**

## Why people switch

- **New to OpenWrt?** Follow one guided card at a time, in plain words. **Simple** mode hides the jargon.
- **Already an expert?** **Expert** mode shows every detail, plus a command palette (Ctrl K) and shortcuts.
- **Safe by design.** Every change shows a preview first, takes a backup, rolls back by itself after 60 s if you lose contact, and has undo.
- **Light on resources.** One Go binary and one database. Runs on a small server, a Proxmox LXC or a NAS.

## Wizards that replace the terminal

| Job | Instead of | With OpenManage |
|---|---|---|
| **Add a device** | SSH, key setup, fingerprint check | Type the IP, confirm the fingerprint, sign in once. Your password is never stored. |
| **Set up an access point** | Many `uci` edits per device | Four steps. It copies country and Wi-Fi from your other access points. Passwords stay the same. |
| **Fix roaming** | Editing 802.11r/k/v on every access point | One preview, one click, rolled out one access point at a time. |
| **Build a VLAN** | Bridge, tag and firewall edits on router, switch and APs | Pick a purpose (guest, IoT), check the plan, test the tagged path, apply with undo. |
| **Update firmware** | Download, check, `sysupgrade` | Upgrade plan, checked image, backup first, confirm by typing the device name. |
| **Back up and restore** | `sysupgrade -b`, scp, hope | Encrypted backups, password-gated restore. |
| **Share guest Wi-Fi** | Printing the password | A QR code and temporary guest keys. |
| **Place devices on a map** | Guessing coverage | Floor-plan wizard, then see clients and Wi-Fi strength room by room. |

![Add a device wizard](docs/images/add-device-wizard-light.webp)

### Coming next (built, switched off until tested on hardware)

These wizards are finished in code. They stay off until they pass a test on real devices, so they do not touch your network early:

- **Easy mesh creation:** join a new access point to your network wired or over a Wi-Fi link (802.11s), in the add-device wizard.
- **One-button setup:** set up a fresh router or an AP-only network from scratch, with a speed test and optional SQM for the best latency.
- **VLAN phase 2:** switch configuration.
- **DFS channels**, including an India fix.

## See it

| Fix roaming in one click | Share and track guests |
|---|---|
| ![Roaming advisor](docs/images/wifi-roaming-light.webp) | ![Guest Wi-Fi](docs/images/guest-wifi-light.webp) |
| **Plan a VLAN** | **Update with confidence** |
| ![VLAN wizard](docs/images/vlan-wizard-light.webp) | ![Firmware](docs/images/firmware-light.webp) |
| **Set up an access point** | **Backups you can restore** |
| ![Easy AP](docs/images/easy-ap-wizard-light.webp) | ![Backups](docs/images/backups-light.webp) |

Phone-friendly, light and dark. Screenshots show demo data.

![Map](docs/images/map-light.webp)

## Everything else

Each feature links to its own page.

- **[Devices](docs/features/devices.md):** health, named maintenance actions, alerts (ntfy, Gotify), audit trail.
- **[Backups and settings](docs/features/backups-and-settings.md):** per-device and fleet settings with preview, backup and rollback.
- **[Firmware](docs/features/firmware.md):** staged rollouts with a canary device.
- **[Addresses](docs/features/addresses.md):** conflicts, reservations, DHCP cleanup.
- **[Wi-Fi](docs/features/wifi.md):** roaming check, channel suggestions from your own data, Home Assistant hints.
- **[Guest Wi-Fi](docs/features/guest-wifi.md)**, **[VLANs](docs/features/vlans.md)**, **[Usage](docs/features/usage.md)**.
- **[Security](docs/features/security.md):** typed operations only, encrypted secrets, roles, optional two-step login.
- **[RADIUS (optional)](docs/radius.md):** built-in server, off by default.

All docs: [docs/README.md](docs/README.md).

## Install

Full guide: [docs/install.md](docs/install.md). Short version below.

### Docker (recommended)

Run it on a machine that stays on: a small server, a Proxmox LXC, a NAS.

```sh
mkdir openmanage && cd openmanage
curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
# edit .env: set POSTGRES_PASSWORD to a long random value
docker compose pull
docker compose up -d
docker compose logs app     # shows the one-time setup code
```

Open `http://127.0.0.1:8080` (or the address you set in `OPENMANAGE_PORT`). Enter the setup code, choose an administrator name and password (12+ characters), and **save the recovery key** it shows once: without it stored device credentials cannot be recovered.

Update later with `docker compose pull && docker compose up -d`. Pin a version with `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:v1.2.3` in `.env`. Building from source: [development guide](docs/dev/development.md).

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

### Trademarks and third-party software

OpenManage is an independent project. It is not made, sponsored or endorsed by the OpenWrt project. "OpenWrt" is a registered trademark owned by Software Freedom Conservancy (SFC), used here only to say which devices OpenManage works with. OpenManage manages devices over SSH and the network. It does not include or copy OpenWrt, LuCI or their packages. Firmware and packages are downloaded by the user's own devices from official OpenWrt servers and stay under their own licenses (mostly GPL-2.0). The commercial license does not cover them.
