# OpenManage

<p align="center">
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-blue"></a>
  <a href="COMMERCIAL.md"><img alt="Commercial license" src="https://img.shields.io/badge/commercial%20license-%2450%20one--time-informational"></a>
  <a href="https://github.com/NishantJh/OpenManage/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/NishantJh/OpenManage?sort=semver"></a>
  <a href="https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml"><img alt="CI status" src="https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/NishantJh/OpenManage"></a>
  <a href="web/package.json"><img alt="Node 26" src="https://img.shields.io/badge/node-26-339933?logo=node.js&logoColor=white"></a>
  <a href="https://openwrt.org"><img alt="OpenWrt 25.12" src="https://img.shields.io/badge/OpenWrt-25.12-00B5E2?logo=openwrt&logoColor=white"></a>
  <a href="https://github.com/NishantJh/OpenManage/commits/main"><img alt="Last commit" src="https://img.shields.io/github/last-commit/NishantJh/OpenManage"></a>
  <a href="https://github.com/NishantJh/OpenManage/issues"><img alt="Open issues" src="https://img.shields.io/github/issues/NishantJh/OpenManage"></a>
  <a href="https://github.com/NishantJh/OpenManage/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/NishantJh/OpenManage?style=flat"></a>
  <a href="https://ko-fi.com/nishant19836"><img alt="Sponsor on Ko-fi" src="https://img.shields.io/badge/sponsor-Ko--fi-FF5E5B?logo=kofi&logoColor=white"></a>
</p>

![Home page](docs/images/home-light.webp)

OpenManage is a self-hosted control plane for OpenWrt routers and access points. It shows every device on one page, and it guides you through changes such as adding a device, setting up an access point, building a VLAN, upgrading firmware, and restoring a backup.

It is one Go program and one PostgreSQL database. Nothing is installed on your devices. OpenManage talks to them over SSH.

> OpenManage is young software. It has been tested on one home network and a lab. Back up your devices before you change anything.

## Key features

Each feature has its own page in [docs/features](docs/features/).

- **Devices:** health, maintenance actions, alerts, and an audit log. See [devices](docs/features/devices.md).
- **Settings:** change one device or many, with preview, backup, and rollback. See [backups and settings](docs/features/backups-and-settings.md).
- **Firmware:** staged upgrades that test one canary device first. See [firmware](docs/features/firmware.md).
- **Addresses:** find conflicts, make reservations, and tidy DHCP. See [addresses](docs/features/addresses.md).
- **Wi-Fi and map:** roaming checks, channel advice from your data, and a floor plan. See [Wi-Fi](docs/features/wifi.md) and [map](docs/features/map.md).
- **Connections:** what is connected to what. See [connections](docs/features/connections.md).
- **Guest Wi-Fi and VLANs:** shared guest networks, temporary keys, and VLAN plans. See [guest Wi-Fi](docs/features/guest-wifi.md) and [VLANs](docs/features/vlans.md).
- **Security:** typed operations, encrypted secrets, roles, and two-step sign-in. See [security](docs/features/security.md).
- **RADIUS (optional):** WPA2-Enterprise sign-in. Off by default. See [RADIUS](docs/features/radius.md).

## Safety model

- **Preview first.** Every change shows what will be different.
- **Backup next.** A backup is taken before a change is applied.
- **Automatic rollback.** If contact with a device is lost after a change, it rolls back. The window is 60 seconds for most changes and 5 minutes for Wi-Fi link changes.
- **Undo.** Most changes can be undone from the history, even after later changes.
- **No free-form commands.** The browser sends named actions. It never sends a shell command.

Details: [security](docs/features/security.md).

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
