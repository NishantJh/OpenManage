# OpenManage documentation

Start with the [README](../README.md).

## For users

| Page | What it covers |
|---|---|
| [Install](install.md) | Docker, Windows, first sign-in, upgrades |
| [Operations](operations.md) | Backups, recovery, HTTPS, monitoring |
| [Devices](features/devices.md) | Device list, health, maintenance, factory reset |
| [Backups and settings](features/backups-and-settings.md) | Settings changes, preview, backup, rollback |
| [Port forwarding](features/port-forwarding.md) | Open a port to a device |
| [Internet backup](features/dual-wan.md) | Second internet connection, failover or shared |
| [Addresses](features/addresses.md) | Conflicts, reservations, DHCP cleanup |
| [Firmware](features/firmware.md) | Upgrade plans, staged rollouts |
| [Wi-Fi](features/wifi.md) | Roaming, channels, Wi-Fi quality |
| [Map](features/map.md) | Floor plan, network picture, live connections map, country blocking |
| [Connections](features/connections.md) | What is connected to what, path test |
| [Mesh](features/mesh.md) | Link by Wi-Fi, no-cable mesh |
| [Smart queue](features/smart-queue.md) | Queue settings |
| [DFS channels](features/dfs-channels.md) | DFS channel use by country |
| [AP speed test](features/ap-speed-test.md) | Access point to access point throughput |
| [Appearance](features/appearance.md) | Backgrounds and highlight colors |
| [Status light](features/status-light.md) | Show the network state on a device light |
| [Guest Wi-Fi](features/guest-wifi.md) | QR codes, shared guest network, temporary keys |
| [VLANs](features/vlans.md) | VLAN plans and path tests |
| [IoT VLAN and Home Assistant](features/iot-vlan-home-assistant.md) | IoT network preset |
| [Usage](features/usage.md) | Usage tracking |
| [Live connections](features/live-connections.md) | Live traffic per device, destination map, country blocking |
| [Notifications](features/notifications.md) | Alert destinations and weekly digest |
| [Account security](features/account-security.md) | Sign-in, two-step login, tokens, roles, audit |
| [Security (network)](features/security.md) | Port forwarding, firewall, UPnP, VPN, blocked clients |
| [Access points without a router](features/ap-only.md) | AP-only mode |
| [RADIUS](features/radius.md) | WPA2-Enterprise sign-in |

## For administrators

- [Install](install.md): Docker Compose and the Windows zip.
- [Operations](operations.md): backups, encryption key, HTTPS, monitoring, upgrades.
- [RADIUS setup](radius.md): server setup and access point steps.
- [API](api.md): routes for scripts.

## Built, but switched off

These are finished in code and stay off until they pass a lab test through the web interface:

- Fresh router setup (`routerSetupUnlocked`).
- VLAN switch planner (`swconfigUnlocked`).
- Wake on LAN (`wolUnlocked`).

## For developers

Start with [dev/README.md](dev/README.md). Project rules are in [AGENTS.md](../AGENTS.md). The plan is in [plan.md](../plan.md). Maintainers: the [release guide](dev/release.md).
