# OpenManage

<p align="center">
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-blue"></a>
  <a href="COMMERCIAL.md"><img alt="Commercial license" src="https://img.shields.io/badge/commercial%20license-%2450%20one--time-informational"></a>
  <a href="https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml"><img alt="CI status" src="https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/NishantJh/OpenManage"></a>
  <a href="web/package.json"><img alt="Node 26" src="https://img.shields.io/badge/node-26-339933?logo=node.js&logoColor=white"></a>
  <a href="https://github.com/NishantJh/OpenManage/commits/main"><img alt="Last commit" src="https://img.shields.io/github/last-commit/NishantJh/OpenManage"></a>
  <a href="https://github.com/NishantJh/OpenManage/issues"><img alt="Open issues" src="https://img.shields.io/github/issues/NishantJh/OpenManage"></a>
  <a href="https://github.com/NishantJh/OpenManage/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/NishantJh/OpenManage?style=flat"></a>
  <a href="https://ko-fi.com/nishant19836"><img alt="Sponsor on Ko-fi" src="https://img.shields.io/badge/sponsor-Ko--fi-FF5E5B?logo=kofi&logoColor=white"></a>
</p>

![Home page](docs/images/home-light.webp)

OpenManage is a self-hosted control plane for OpenWrt routers and access points. It shows every device on one page, and it guides you through changes such as adding a device, setting up an access point, building a VLAN, upgrading firmware, and restoring a backup.

It is one Go program and one PostgreSQL database. Nothing is installed on your devices. OpenManage talks to them over SSH.

## Status

OpenManage is young software. It has been tested on one home network and a lab. Back up your devices before you change anything.

Most features are built and on. Some features are built but stay off until they pass a lab test on real hardware: fresh router setup, the VLAN switch planner, and Wake on LAN. See [plan.md](plan.md) for the full status and [docs/README.md](docs/README.md#built-but-switched-off) for the switched-off list.

## Key features

Each feature has its own page in [docs/features](docs/features/).

- **DNS speed test:** times popular public DNS servers, your router, your internet provider's servers and your own servers over plain DNS, HTTPS, TLS and QUIC. Run it from Health. See [health](docs/features/health.md#dns-speed-test).
- **Home:** network picture, connected devices, Internet health and speed, and what needs attention.
- **Devices:** health, maintenance actions, alerts, and an audit log. See [devices](docs/features/devices.md).
- **Wi-Fi & mesh:** roaming checks, channel advice, clients, and mesh. See [Wi-Fi](docs/features/wifi.md).
- **Map:** floor plan, network picture, live connections world map, and country blocking. See [map](docs/features/map.md) and [live connections](docs/features/live-connections.md).
- **Local network:** addresses, DHCP and DNS, VLAN plans, and path tests. See [addresses](docs/features/addresses.md), [local network](docs/features/local-network.md), and [VLANs](docs/features/vlans.md).
- **Internet:** dual WAN, smart queue (SQM), DDNS, and IPv6. See [Internet](docs/features/internet.md), [dual WAN](docs/features/dual-wan.md), and [smart queue](docs/features/smart-queue.md).
- **Guest Wi-Fi:** shared guest networks, QR codes, and temporary keys. See [guest Wi-Fi](docs/features/guest-wifi.md).
- **Updates:** staged firmware upgrades that test one canary device first. See [firmware](docs/features/firmware.md).
- **Backups and settings:** change one device or many, with preview, backup, and rollback. See [backups and settings](docs/features/backups-and-settings.md).
- **Health & logs:** scheduled checks, Internet health, activity, and diagnostics. See [health](docs/features/health.md).
- **Usage:** traffic per interface, device, and client. See [usage](docs/features/usage.md).
- **Security:** typed operations, encrypted secrets, roles, two-step sign-in, firewall, UPnP, VPN, and blocked clients. See [account security](docs/features/account-security.md) and [security](docs/features/security.md).
- **Appearance:** white, gray, navy, or black background, and five highlight colors. See [appearance](docs/features/appearance.md).
- **RADIUS (optional):** WPA2-Enterprise sign-in. Off by default. See [RADIUS](docs/features/radius.md).

## Screenshots

Current UI with demo data. Light and dark, phone-friendly.

![Home on white, gray, navy, and black backgrounds](docs/images/backgrounds.webp)

| Home (dark) | Devices |
|---|---|
| ![Home in dark mode](docs/images/home-dark.webp) | ![Devices](docs/images/devices-light.webp) |
| **Wi-Fi & mesh** | **Map** |
| ![Wi-Fi & mesh](docs/images/wifi-light.webp) | ![Map](docs/images/map-light.webp) |
| **Local network (VLAN)** | **Updates** |
| ![Local network VLAN](docs/images/local-network-light.webp) | ![Updates](docs/images/firmware-light.webp) |
| **Backups** | **Guest Wi-Fi** |
| ![Backups](docs/images/backups-light.webp) | ![Guest Wi-Fi](docs/images/guest-wifi-light.webp) |
| **Health & logs** | **Usage** |
| ![Health & logs](docs/images/health-light.webp) | ![Usage](docs/images/usage-light.webp) |
| **Live connections** | **Country blocking** |
| ![Live connections](docs/images/live-connections-light.webp) | ![Country blocking](docs/images/country-blocking-light.webp) |
| **Settings** | **Network picture** |
| ![Settings](docs/images/settings-light.webp) | ![Network picture](docs/images/connections-light.webp) |

## Safety model

- **Preview first.** Every change shows what will be different.
- **Backup next.** A backup is taken before a change is applied.
- **Automatic rollback.** If contact with a device is lost after a change, it rolls back. The window is 60 seconds for most changes and 5 minutes for Wi-Fi link changes.
- **Undo.** Most changes can be undone from the history, even after later changes.
- **No free-form commands.** The browser sends named actions. It never sends a shell command.

Details: [account security](docs/features/account-security.md).

## Quick install (Docker)

Use a machine that stays on, such as a small server, a Proxmox container, or a NAS. Full guide: [docs/install.md](docs/install.md).

```sh
mkdir openmanage && cd openmanage
curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
# Set POSTGRES_PASSWORD in .env to a long random value.
docker compose pull && docker compose up -d
docker compose logs app   # prints the one-time setup code
```

Open `http://127.0.0.1:8080`, enter the setup code, and create an administrator. Save the recovery key shown at the end of setup. Without it, stored device credentials cannot be recovered.

If you are not on a trusted, isolated network, put OpenManage behind HTTPS. See [operations](docs/operations.md#https-deployment-recommended-default).

## Documentation

- [docs/README.md](docs/README.md): the map of all docs.
- [docs/install.md](docs/install.md) and [docs/operations.md](docs/operations.md): install, backups, HTTPS, upgrades.
- [docs/api.md](docs/api.md): the API reference.
- [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md): contributor rules.

## License

OpenManage is dual licensed. Use it free under [AGPL-3.0](LICENSE), or buy a [commercial license](COMMERCIAL.md). Using it unmodified on your own network needs no commercial license.

## Trademarks

OpenManage is an independent project. The OpenWrt project does not make, sponsor or endorse it. "OpenWrt" is a registered trademark of Software Freedom Conservancy. OpenManage uses the name only to say which devices it works with. It does not include OpenWrt or LuCI. Firmware and packages come from the official OpenWrt servers and keep their own licenses.
