# OpenManage documentation

Start with the [README](../README.md). Then go as deep as you need.

## Get started
- [Install](install.md): Docker, Windows .exe, first login, upgrade.
- [Operations](operations.md): backup and recovery, HTTPS, monitoring, upgrades.

## Features
Each page says what it does, how to use it, and what it never does. Each links to a deeper design doc.

| Feature | Page | Deeper |
|---|---|---|
| Devices | [devices](features/devices.md) | [operations](operations.md) |
| Backups and settings | [backups-and-settings](features/backups-and-settings.md) | [settings design](dev/design/settings.md) |
| Firmware | [firmware](features/firmware.md) | [firmware design](dev/design/firmware.md) |
| Addresses | [addresses](features/addresses.md) | [addresses design](dev/design/addresses.md) |
| Wi-Fi and map | [wifi](features/wifi.md) | [wifi design](dev/design/wifi.md) |
| Guest Wi-Fi | [guest-wifi](features/guest-wifi.md) | [guest design](dev/design/guest-wifi.md) |
| VLANs | [vlans](features/vlans.md) | [vlans design](dev/design/vlans.md) |
| Usage | [usage](features/usage.md) | [bandwidth design](dev/design/bandwidth.md) |
| Security | [security](features/security.md) | [key rotation](dev/design/key-rotation.md) |
| RADIUS (optional) | [radius](radius.md) | |

Reference: [API routes](api.md).

## Built but switched off for now
These are finished in code and stay off until they pass a test on real hardware: AP-only mode and easy AP setup, DFS channels (India fix included), live connections view, bot-created guest networks, SQM, Wi-Fi link and mesh join, VLAN phase 2 (switch config), router setup from scratch. Design docs: [dev/design/](dev/design/).

## Contributors
[dev/README.md](dev/README.md), [AGENTS.md](../AGENTS.md), [plan.md](../plan.md).
