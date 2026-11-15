# OpenManage plan

A lightweight, self-hosted control plane for OpenWrt devices. This file is the high-level picture: what it is, what works today, what is planned, and what still needs testing on real hardware. Slice-by-slice detail and the full test checklists are in [docs/roadmap.md](docs/roadmap.md); each topic has its own design doc (map at the end).

## 1. Summary

One interface for a home or small network with several OpenWrt devices, built to beat opening LuCI on each one:

- **See everything in one place:** health, clients, addresses, firmware, settings.
- **Change many devices safely:** one preview, one confirmation, per-device rollback and undo.
- **Manage without LuCI:** interfaces, DHCP, DNS and Wi-Fi, for one device or a chosen set.
- **Improve the network:** suggestions from real data; the user approves each one.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No device agent, Redis or extra service without a measured need.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules that are limited, audited and undoable.
- **Never break connectivity without opt-in.** SSIDs and passphrases never change, and clients are never forced to rejoin, without explicit consent.
- **Typed operations only.** The browser never sends shell commands.
- **Safe change workflow.** Every device write: preview with a diff, backup, apply with a 60 s automatic rollback, read-back over a fresh connection, confirm, audit.

Production runs as Docker Compose in a Proxmox LXC; WSL2 and an OpenWrt lab are test environments.

## 2. Done

| Area | What works today |
|---|---|
| Device management | One-step enrollment with a pinned SSH host key, health and opt-in monitoring, named maintenance operations, alerts (ntfy/Gotify), roles, audit trail, encrypted backups with password-gated restore, config snapshots with drift detection, HTTPS by default. Security review fixes merged. |
| Firmware | Inventory, upgrade plans with package diff, prepared and hash-checked images, pinned pre-flash backup, flash confirmed by typing the device name, package sets and sources, staged rollouts. Proven on a physical Archer AX23, including a restore from backup. |
| Addresses (IPAM) | Subnets, address list, conflict detection, reservations, guided fixes per conflict, DHCP cleanup and pool suggestion, role-based address plan, opt-in automatic rules, naming of unnamed reservations with a device guess. |
| Wi-Fi | Roaming check and one-click roaming profile, floor plan with client tracking and roaming history, room calibration, Home Assistant hints, learned roaming settings, auto channel by congestion, advisor with one "apply all suggestions" action, full Wi-Fi package upgrade. |
| Guest Wi-Fi | QR codes for an existing guest network, send to Telegram or Discord, temporary guest keys, opt-in Telegram bot. |
| Bandwidth | Interface counters, per-client Wi-Fi bytes, per-device totals, Usage page. |
| Central settings | Per-device Settings (interfaces, DHCP and DNS, Wireless, System, Firewall, read-only raw UCI), fleet settings with drift, shared Wi-Fi keys and passphrases, best-practice checks with undo, new device from a template. |
| VLANs | Discovery, plan, tagged-path test, router and AP apply with undo, SSID mapping. Switches are never configured; OpenManage prints instructions. |
| Interface | Redesigned light and dark UI, reviewed and polished page by page, phone-friendly layouts. |
| Guided care | Attention feed on the Home page, simple mode. |
| Unified network state | One shared snapshot of devices and clients; first page moved onto it. |
| RADIUS (optional) | Built-in server at lab stage, parked. |

## 3. Planned, not built

- **Device management:** remaining security hardening, SSH key and encryption-key rotation.
- **Firmware:** self-hosted ASU mode. Fleet flashing stays off on purpose; hardware recovery is not part of OpenManage.
- **Addresses:** improvements to the built features, then new-device alerts, one name everywhere, free-address probe, history, rogue-DHCP detection, per-device DHCP options, wake-on-LAN.
- **Wi-Fi:** automatic roaming fix button, Zigbee presence hints.
- **Guest Wi-Fi:** bot-created guest networks (needs a guest zone, so router-only until VLANs).
- **Bandwidth:** live connection view.
- **Central settings:** rework of the settings editor, safety fixes from its review, raw UCI writes, Software page.
- **VLANs:** pick-and-choose firewall editor, access ports, moving an existing SSID, swconfig devices, mDNS reflector, AP-local guest zone, mesh.
- **Mobile UI:** phone-first navigation and optional installable app.
- **RADIUS:** MAC authentication, pushing AP settings, dynamic VLAN per user.
- **Guided care:** one-tap "make my Wi-Fi better" with trial and keep, coverage advice, guest wizard, client verdicts.
- **Unified network state:** move the remaining pages onto the shared snapshot.
- **Release:** public copy of the commercial licence page, public container image.

## 4. Tests remaining

Nothing is marked verified without device evidence. Checklists: [docs/roadmap.md](docs/roadmap.md#4-tests-remaining).

- **Deploy:** production rollout of recent releases; signed-image verification.
- **Device management:** health detail and maintenance operations on real devices.
- **Addresses:** reservation writers, automatic rules, guided fixes and naming on a real router (lab router first).
- **Wi-Fi:** real access points for roaming, channels, calibration, advisor and Home Assistant hints; apk Wi-Fi package swap on a lab device.
- **Guest Wi-Fi:** real Telegram bot; hostapd key reload on a real device; guest passphrase after a flash.
- **Bandwidth:** main-router accuracy checks and the 24.10 probe.
- **Central settings:** full checklist on the AX23 and main router (keys, passphrases, management address, DHCP/DNS guards, fleet Wi-Fi, templates).
- **VLANs:** end-to-end live test on the AX23 and main router, including the failure drill.
- **Interface:** desktop and phone check after deploy.
- **RADIUS:** iPhone, Android and Windows clients.

## 5. Delivery rules

Feature branch and small single-purpose PR for every change; CI green on the exact head before merge; plan updated when scope changes. Full rules: [AGENTS.md](AGENTS.md).

## Docs map

- [README.md](README.md) what it is and how to install. [AGENTS.md](AGENTS.md) rules for agents and contributors (includes the code quality standard). [LICENSE](LICENSE), [COMMERCIAL.md](COMMERCIAL.md).
- [docs/operations.md](docs/operations.md) home setup, backup and recovery, HTTPS, monitoring, demo. [docs/development.md](docs/development.md) architecture, CI runners, static analysis, test lab, unified-state rationale. [docs/api.md](docs/api.md) every HTTP route.
- Topic designs: [firmware](docs/firmware.md), [addresses](docs/addresses.md), [wifi](docs/wifi.md), [guest-wifi](docs/guest-wifi.md), [vlans](docs/vlans.md), [bandwidth](docs/bandwidth.md), [radius](docs/radius.md), [settings](docs/settings.md), [guided-care](docs/guided-care.md), [ui](docs/ui.md).
- [docs/roadmap.md](docs/roadmap.md) detailed roadmap and test checklists. [docs/reviews.md](docs/reviews.md) security audit, reviews and live-run results.
