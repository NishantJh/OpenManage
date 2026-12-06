# OpenManage documentation

Start with the [README](../README.md) for a quick tour. Then read as much as you need.

## Get started

- [Install](install.md): Docker Compose, the Windows `.exe`, first sign-in, and upgrades.
- [Operations](operations.md): backups and recovery, HTTPS, monitoring, and upgrades in more depth.

## Features

Each feature page says what the feature does, how to use it, and what it never does. Most link to a deeper design document for the people who want to know why it works the way it does.

| Feature | User guide | Design notes |
|---|---|---|
| Devices | [devices](features/devices.md) | [operations](operations.md) |
| Backups and settings | [backups-and-settings](features/backups-and-settings.md) | [settings design](dev/design/settings.md) |
| Smart queue (SQM) | [smart-queue](features/smart-queue.md) | [one-button setup](dev/design/one-button-setup.md) |
| Firmware | [firmware](features/firmware.md) | [firmware design](dev/design/firmware.md) |
| Addresses | [addresses](features/addresses.md) | [addresses design](dev/design/addresses.md) |
| Wi-Fi and map | [wifi](features/wifi.md) | [wifi design](dev/design/wifi.md) |
| Mesh | [mesh](features/mesh.md) | [one-button setup](dev/design/one-button-setup.md) |
| DFS channels | [dfs-channels](features/dfs-channels.md) | [wifi design](dev/design/wifi.md) |
| AP speed test | [ap-speed-test](features/ap-speed-test.md) | [AP speed test design](dev/design/ap-speed-test.md) |
| Guest Wi-Fi | [guest-wifi](features/guest-wifi.md) | [guest design](dev/design/guest-wifi.md) |
| VLANs | [vlans](features/vlans.md) | [vlans design](dev/design/vlans.md) |
| IoT VLAN and Home Assistant | [iot-vlan-home-assistant](features/iot-vlan-home-assistant.md) | [vlans design](dev/design/vlans.md) |
| Usage | [usage](features/usage.md) | [bandwidth design](dev/design/bandwidth.md) |
| Live connections | [live-connections](features/live-connections.md) | [bandwidth design](dev/design/bandwidth.md) |
| Security | [security](features/security.md) | [key rotation](dev/design/key-rotation.md) |
| No OpenWrt router | [ap-only](features/ap-only.md) | [AP-only design](dev/design/ap-only-mode.md) |
| RADIUS (optional) | [radius](radius.md) | |

For developers, the [API reference](api.md) lists every route.

## Built, but switched off for now

These features are finished in code. They stay off until they pass a test on real hardware through the web interface: bot-created guest networks (`guestBotCreateUnlocked`), VLAN phase 2 (mDNS reflector and AP guest zone, `vlan2Unlocked`), VLAN switch configuration (`swconfigUnlocked`), and router setup from scratch (`routerSetupUnlocked`). Guest Wi-Fi itself (QR codes, shared guest network, temporary guest keys) is on. Design notes are in [dev/design/](dev/design/).

## Contributors

Start with [dev/README.md](dev/README.md). The project rules are in [AGENTS.md](../AGENTS.md), and the plan is in [plan.md](../plan.md).

Maintainers: [release guide](release.md) covers the tag, the Windows check, and checksums.
