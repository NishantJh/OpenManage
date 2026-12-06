# OpenManage

![Home page](docs/images/home-light.webp)

### A multi-device management tool for OpenWrt.

OpenManage is a free, self-hosted tool for people who run several OpenWrt routers and access points at home or in a small office. It gives you one page to see every device, and lets you change many of them in one go. It also has guided steps for the jobs that are usually painful: adding a device, moving a Wi-Fi network to a VLAN, upgrading firmware, or restoring a backup.

You run it on one machine that stays on, next to a PostgreSQL database. You do not install anything on your routers. OpenManage talks to them over SSH, the same way you would from a terminal, and it does the typing for you.

[![CI](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml/badge.svg)](https://github.com/NishantJh/OpenManage/actions/workflows/ci.yml)

> **A note on how this was built.** OpenManage was written with AI help, with a person checking the work. It has been tested on one real home network and a lab: OpenWrt routers and access points on a few kinds of hardware. Other hardware may behave differently. Safety was a goal from the first day, but this is still young software. **Back up your devices before you change anything.**

## Who it is for

- **If OpenWrt is new to you,** OpenManage walks you through one card at a time, in plain words. Simple mode hides most of the jargon.
- **If you already know your way around,** Expert mode shows every setting, and the command palette (press Ctrl+K) gets you anywhere quickly.
- **If you have just one router,** it still helps. The preview, backup and undo steps are useful on a single device too.

OpenManage is light. It is one Go program and one database, so it runs fine on a small server, a Proxmox container, or a NAS.

## What it does for you

Each of these jobs is normally a long session of SSH commands and config edits. In OpenManage, each one is a guided wizard.

| Job | Without OpenManage | With OpenManage |
|---|---|---|
| **Add a device** | Create SSH keys, copy them over, check the fingerprint by hand | Type the IP address, confirm the fingerprint, and sign in once. Your password is not stored. |
| **Set up an access point** | Run many `uci` edits on each device | Four steps. The wizard copies country and Wi-Fi settings from your other access points, and keeps your passwords the same. |
| **Fix roaming** | Edit 802.11r, k and v settings on every access point | Review one preview, click once, and the change rolls out one access point at a time. |
| **Build a VLAN** | Edit bridge, tag and firewall settings on the router, switch and APs | Pick a purpose such as guest or IoT, check the plan, test the tagged path, then apply it with undo. |
| **Update firmware** | Download the image, check it, run `sysupgrade` | See the upgrade plan, get a checked image, take a backup first, and confirm by typing the device name. |
| **Back up and restore** | Run `sysupgrade -b`, copy the file somewhere, hope | Encrypted backups. Restoring asks for your administrator password. |
| **Share guest Wi-Fi** | Write the password on a card | Show a QR code, or make a temporary guest key that expires. |
| **See coverage** | Guess where the signal is weak | Place your devices on a floor plan and see the Wi-Fi strength room by room. |

![Add a device wizard](docs/images/add-device-wizard-light.webp)

## How it keeps you safe

OpenManage is built around one rule: nothing changes on your network without you seeing it first.

- **Preview first.** Every change shows a diff of what will be different.
- **Backup next.** A backup is taken before the change is applied.
- **Automatic rollback.** If you lose contact with a device after a change, it rolls back by itself after 60 seconds.
- **Undo later.** You can undo most changes from the settings history, even after other changes have happened.
- **No free-form commands.** The browser sends named actions to the server. It never sends a shell command.

For the details, see the [security guide](docs/features/security.md).

## See it in action

| Fix roaming in one click | Share and track guests |
|---|---|
| ![Roaming advisor](docs/images/wifi-roaming-light.webp) | ![Guest Wi-Fi](docs/images/guest-wifi-light.webp) |
| **Plan a VLAN** | **Update with confidence** |
| ![VLAN wizard](docs/images/vlan-wizard-light.webp) | ![Firmware](docs/images/firmware-light.webp) |
| **Set up an access point** | **Backups you can restore** |
| ![Easy AP](docs/images/easy-ap-wizard-light.webp) | ![Backups](docs/images/backups-light.webp) |

The interface works on a phone, and it has a light and a dark theme. The screenshots use demo data.

![Map](docs/images/map-light.webp)

## Features

Each feature has its own page with what it does, how to use it, and what it never does.

- **[Devices](docs/features/devices.md):** health, named maintenance actions, alerts to your phone, and an audit trail.
- **[Backups and settings](docs/features/backups-and-settings.md):** change settings for one device or many, with preview, backup and rollback.
- **[Firmware](docs/features/firmware.md):** staged upgrades, with one canary device tested first.
- **[Addresses](docs/features/addresses.md):** find address conflicts, make reservations, and clean up DHCP.
- **[Wi-Fi and map](docs/features/wifi.md):** roaming checks, channel advice from your own data, and a floor plan.
- **[Guest Wi-Fi](docs/features/guest-wifi.md)**, **[VLANs](docs/features/vlans.md)** and **[Usage](docs/features/usage.md)**.
- **[Security](docs/features/security.md):** typed operations only, encrypted secrets, roles, and optional two-step login.
- **[RADIUS (optional)](docs/radius.md):** a built-in RADIUS server. It is off by default.
- **[Smart queue](docs/features/smart-queue.md)**, **[Mesh](docs/features/mesh.md)**, **[DFS channels](docs/features/dfs-channels.md)**, **[AP speed test](docs/features/ap-speed-test.md)** and **[Live connections](docs/features/live-connections.md)**.
- **[No OpenWrt router](docs/features/ap-only.md):** manage just your OpenWrt access points. Easy AP setup, ping sweep and lease import.

### Built, but switched off for now

Some features are finished in code but have not yet passed a test through the web interface on real hardware. They stay off so they cannot touch your network early: bot-created guest networks (chat command that creates a guest network), VLAN phase 2 (mDNS reflector and the access-point guest zone), VLAN switch configuration, and router setup from scratch. Guest Wi-Fi itself (QR codes, the shared guest network and temporary guest keys) is on. The [docs map](docs/README.md) lists them.

## Install

The full guide is [docs/install.md](docs/install.md). The short version is below.

### Docker (recommended)

Use this on a machine that stays on, such as a small server, a Proxmox container, or a NAS. You do not need to clone the repository or build anything.

```sh
mkdir openmanage && cd openmanage
curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
# Edit .env and set POSTGRES_PASSWORD to a long random value.
docker compose pull
docker compose up -d
docker compose logs app     # prints a one-time setup code
```

Open `http://127.0.0.1:8080` in your browser. If you changed `OPENMANAGE_PORT`, use that address instead. Enter the setup code, then choose an administrator name and a password of at least 12 characters.

At the end of setup you get a **recovery key**. It is shown only once. Save it somewhere safe. Without it, the device credentials OpenManage stores cannot be recovered.

To update later, run `docker compose pull && docker compose up -d`. To stay on one version, set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:v1.2.3` in `.env`.

If you are not on a trusted, isolated home network, put OpenManage behind HTTPS with a reverse proxy. See [operations](docs/operations.md#https-deployment-recommended-default).

### Windows (.exe)

Download the portable zip (it includes its own database) from the [Releases](https://github.com/NishantJh/OpenManage/releases) page, and follow [the Windows steps](docs/install.md#windows-portable-zip).

> **Important:** OpenManage only works while it is running. If you close it, log off, or the PC sleeps, data collection, monitoring, alerts, scheduled backups, automatic channel updates and automatic rules all stop. For a network you rely on, use Docker on a machine that is always on.

## Documentation

[docs/README.md](docs/README.md) is the map of everything. Start with [install](docs/install.md) and [operations](docs/operations.md), which covers backups, HTTPS, monitoring and upgrades. The [API reference](docs/api.md) is there if you want to script things. Contributors should read [docs/dev/README.md](docs/dev/README.md) and [AGENTS.md](AGENTS.md).

## OpenManage and OpenWISP

[OpenWISP](https://openwisp.org) is a mature suite that does much more. Pick it if you need templates, zero-touch provisioning, or VPN management. OpenManage is smaller on purpose: one Go binary, one database, nothing installed on your devices, and a curated set of settings. Check both projects' docs before you choose.

## License

OpenManage is dual licensed. Use it free under [AGPL-3.0](LICENSE), or buy a [commercial license](COMMERCIAL.md) (USD 50, one time). Using it unmodified on your own network needs no commercial license. To contribute, read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem, read [SECURITY.md](SECURITY.md).

### Trademarks and third-party software

OpenManage is an independent project. The OpenWrt project does not make, sponsor or endorse it. "OpenWrt" is a registered trademark of Software Freedom Conservancy (SFC). OpenManage uses the name only to say which devices it works with.

OpenManage talks to devices over SSH and the network. It does not include or copy OpenWrt, LuCI or their packages. Your devices download firmware and packages from the official OpenWrt servers, and those files keep their own licenses (mostly GPL-2.0). The commercial license does not cover them.
