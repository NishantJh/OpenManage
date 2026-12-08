# OpenManage plan

A lightweight, self-hosted control plane for OpenWrt devices. This file is the high-level picture: what is built, what is open, what is planned. Details live in the linked docs; the topic map is at the end.

## 1. Summary

One interface for a home or small network with several OpenWrt devices, built to beat opening LuCI on each one:

- **See everything in one place:** health, clients, addresses, firmware, settings.
- **Change many devices safely:** one preview, one confirmation, per-device rollback and undo.
- **Manage without LuCI:** interfaces, DHCP, DNS and Wi-Fi, for one device or a chosen set.
- **Improve the network:** suggestions from real data; the user approves each one.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No device agent, Redis or extra service without a measured need.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules that are limited, audited and undoable.
- **Never break connectivity without opt-in.** SSIDs and passphrases never change, and clients are never forced to rejoin, without consent.
- **Typed operations only.** The browser never sends shell commands.
- **Safe change workflow.** Every device write: preview with a diff, backup, apply with a 60 s automatic rollback, read-back over a fresh connection, confirm, audit.

Production runs as Docker Compose in a Proxmox LXC (image-only: `docker compose pull app && up -d`). WSL2 and an OpenWrt lab are test environments. Lab proof status per area is in [roadmap](docs/dev/roadmap.md).

## 2. Built

| Area | Built | Docs |
| --- | --- | --- |
| Device management | Enrollment with pinned SSH host key, health, alerts, roles, audit, encrypted backups, drift detection, HTTPS | [operations](docs/operations.md) |
| Firmware | Inventory, upgrade plans, pinned pre-flash backup, typed-name flash confirm, staged rollouts | [firmware](docs/dev/design/firmware.md) |
| Addresses (IPAM) | Subnets, conflicts, reservations, guided fixes, role-based plan, opt-in rules | [addresses](docs/dev/design/addresses.md) |
| Wi-Fi | Roaming, 802.11k and usteer, floor plan, calibration, channels, DFS advisor, WPA3/OWE | [wifi](docs/dev/design/wifi.md) |
| Guest Wi-Fi | QR codes, send to Telegram or Discord, temporary keys, opt-in bot | [guest-wifi](docs/dev/design/guest-wifi.md) |
| Bandwidth | Counters, per-client Wi-Fi bytes, Usage page, live connections | [bandwidth](docs/dev/design/bandwidth.md) |
| Central settings | Per-device and fleet settings, drift, shared keys, best-practice checks with undo | [settings](docs/dev/design/settings.md) |
| VLANs | Discovery, plan, tagged-path test, router and AP apply with undo | [vlans](docs/dev/design/vlans.md) |
| Connections | Stored links, topology map, active port probe | [connections](docs/dev/design/connections.md) |
| Interface | Light and dark UI, Simple and Expert modes, phone layouts, PWA shell | [ui](docs/dev/ui.md) |
| Guided care | Attention feed, optimize, coverage, client verdicts | [guided-care](docs/dev/guided-care.md) |
| Unified network state | One shared device-data store and update path | [device-data](docs/dev/device-data.md) |
| One-button setup | AP and router setup from the store, SQM offer | [one-button-setup](docs/dev/design/one-button-setup.md) |
| Mesh | Join or new group, cable or Wi-Fi, SAE-only, undo | [one-button-setup](docs/dev/design/one-button-setup.md) |
| Map | Rooms, doors, walls, readings, L-shaped rooms | [map-walls-doors](docs/dev/design/map-walls-doors.md) |
| Security | Secrets sealed, optional TOTP, read-only API tokens, key rotation | [key-rotation](docs/dev/design/key-rotation.md) |
| Windows app | Launcher, installer, service, in-app update check | [windows-app](docs/dev/design/windows-app.md) |

Lab status and open tests: section 4.

## 3. Open and planned

Status tags: **Dark** = code merged, gate closed. **Open** = gate open in code. **Planned** = not started. Gates live in `cmd/openmanage/*_gate.go`.

- **Device management:** Built: "Find this device" (blink status light, Tools tab). Planned: SSH key rotation on devices, board facts, WireGuard as the only VPN.
- **Firmware:** Planned: self-hosted ASU mode. Not planned: fleet flashing, hardware recovery.
- **Addresses:** Built: free-address hint. Planned: new-device alerts, free-address probe, history, rogue-DHCP detection, per-device DHCP options, wake-on-LAN.
- **Wi-Fi:** Built: quality score QS1-QS4 (Home word, Expert drawer). Open: QS2 lab proof and D4 cut-off review. Roam, R4 and R5 apply-all not yet lab-run.
- **Map:** Built, no open items in plan.
- **Guest Wi-Fi:** Open: bot-created guest networks (`guestBotCreateUnlocked`).
- **Bandwidth** ([bandwidth](docs/dev/design/bandwidth.md)): Open: B0 24.10 accuracy run (no 24.10 device yet). Optional: B2d install nlbwmon from OpenManage, only if asked.
- **Central settings:** Planned: rest of the editor rework and review safety fixes.
- **Full device settings** ([settings-full](docs/dev/settings-full.md), [luci-parity](docs/dev/luci-parity.md)): Planned: remaining slices to LuCI parity (paused until after v1).
- **DFS** ([dfs-global](docs/dev/design/dfs-global.md)): Open: `dfsUnlocked`. Planned: global slices G1-G5.
- **Connections:** no open slice in plan; see design doc.
- **VLANs:** Dark: V8 swconfig planner (`swconfigUnlocked`, needs a lab device). Open: V10 AP guest zone (`vlan2Unlocked`). Planned: lab proof of V8 and mesh.
- **UI redesign** ([ui-redesign](docs/dev/ui-redesign.md)): remaining slices per design doc.
- **Launch** ([launch-checklist](docs/dev/launch-checklist.md)): in progress; remaining work in [ext-launch-neon-2](docs/dev/handoffs/ext-launch-neon-2.md) and [lab-launch](docs/dev/handoffs/lab-launch.md).
- **One-button setup:** Dark: OB3 router setup (`routerSetupUnlocked`). Open: OB6 Link by Wi-Fi (`wifiLinkUnlocked`), confirm before launch. Planned: lab runs for OB3, OB5, OB6.
- **Faster routing** ([offload](docs/dev/design/offload.md)): Built: NO0-NO3 detect, recommend, opt-in UI, staged apply with rollback (NO3 lab pending). Planned: NO4 NSS and SFE recipes per chip, lab on a real NSS device.
- **Mesh:** Planned: live multi-AP cable-unplug test.
- **Security:** Planned: device reset, Home Assistant add-on.
- **AP-only mode** ([ap-only-mode](docs/dev/design/ap-only-mode.md)): Open: `apOnlyUnlocked`. Deferred: prefer sweep from another managed AP.
- **Code cleanup:** Planned: Notifications and CSS leftovers per their handoffs.
- **Windows app:** Planned: W3 Sandbox test (owner). v2: opt-in updater sidecar, silent update. Later: signing, tray, winget.
- **RADIUS** ([radius](docs/radius.md)): parked at lab stage. Planned: MAC auth, AP settings push, dynamic VLAN per user, client tests.
- **Release** ([operations](docs/operations.md), [release](docs/release.md)): Planned until the owner says release-ready. Repo goes public; AGPL-3.0-or-later plus paid commercial license.
- **Deploy** ([operations](docs/operations.md)): Planned: production rollout of recent releases; signed-image verification.
- **Not planned:** multi-site, non-OpenWrt devices (a foreign router is only recognised), switch configuration, flashing stock firmware, a terminal in the browser, host networking for the app.

Gate status (from code, 2026-12-08):

- **Open:** `guestBotCreateUnlocked`, `dfsUnlocked`, `vlan2Unlocked`, `liveFlowsUnlocked`, `apOnlyUnlocked`, `apSpeedUnlocked`, `meshJoinUnlocked`, `wifiLinkUnlocked`, `sqmUnlocked`.
- **Closed:** `routerSetupUnlocked`, `swconfigUnlocked`.

## 4. Tests remaining

Nothing is marked verified without device evidence. Each result is labelled Proven on device, Lab only or Not run, with date and device. Checklists: [roadmap](docs/dev/roadmap.md#4-tests-remaining).

- **UI end-to-end** ([ui-e2e-plan](docs/tests/ui-e2e-plan.md)): suites A-F done 2026-12-06 (reports in docs/tests/). Open: F router rows, mesh, speed test, fleet write, rollout and VLAN rows, for a lab session.
- **Lab retests pending:** no-cable mesh (MC1), V10 undo, AP setup undo retest, L16 AP speed test, Wi-Fi 60 s rollback expiry, SQM and AP setup fixes from 2026-12-02 to 12-06, `vlan2Unlocked` on a Wi-Fi-linked AP, bot token rejection.
- **Device management:** lab checks pending for device HTTPS (L11), watchcat (L19), IGMP snooping (L13), secrets UI (L5), section ops (L3).
- **Addresses:** IPAM P9 lab check; reservation writers and automatic rules on a real router.
- **Central settings:** full checklist on AX23 and main router (keys, passphrases, management address, DHCP/DNS guards, fleet Wi-Fi, templates).
- **VLANs:** switch steps 4 and 9; AX23 and phone steps.
- **Bandwidth:** B0 24.10 accuracy run pending (no 24.10 device); live connections (`liveFlowsUnlocked`) lab check.
- **Deploy:** production rollout of recent releases.
- **Interface:** desktop and phone check after deploy.
- **RADIUS:** iPhone, Android and Windows clients.

## 5. Delivery rules

Feature branch and small single-purpose PR for every change; CI green on the exact head before merge; plan updated when scope changes. Full rules: [AGENTS.md](AGENTS.md). PR validation skips web checks when web/ is untouched, Go checks when no Go files changed, and all heavy steps for docs-only PRs. Heavy CI runs only for the PR labelled `ci-go`.

## Docs map

User docs: [README](README.md) -> [docs/README.md](docs/README.md) -> [docs/features/](docs/features/) (one page per feature, each links its design doc). Install: [docs/install.md](docs/install.md), [operations](docs/operations.md), [api](docs/api.md), [radius](docs/radius.md).

Developer docs: [docs/dev/](docs/dev/README.md): [development](docs/dev/development.md), [design/](docs/dev/design/) (one design and as-built doc per topic), `ui.md` (current pages), `ui-redesign.md` (slice history), `device-data.md` (store).

Legal: [LICENSE](LICENSE) (AGPL-3.0), [COMMERCIAL.md](COMMERCIAL.md), [CONTRIBUTING.md](CONTRIBUTING.md).

## Stable section IDs

Old plan.md section numbers stay valid for code comments ("plan.md Section 11"). New writing links the topic doc directly.

| ID | Topic | Where it lives now |
| --- | --- | --- |
| 1 | Device management | [operations](docs/operations.md), [roadmap](docs/dev/roadmap.md) |
| 3 | Safe change workflow | Section 1 above, [settings](docs/dev/design/settings.md) |
| 4 | Key rotation | [key-rotation](docs/dev/design/key-rotation.md) |
| 5 | Firmware | [firmware](docs/dev/design/firmware.md) |
| 7 | RADIUS | [radius](docs/radius.md) |
| 8, 12 | Wi-Fi and floor plan | [wifi](docs/dev/design/wifi.md) |
| 9, 14 | Central settings | [settings](docs/dev/design/settings.md) |
| 10 | VLANs | [vlans](docs/dev/design/vlans.md) |
| 11 | Addresses (IPAM) | [addresses](docs/dev/design/addresses.md) |
| 13 | Bandwidth | [bandwidth](docs/dev/design/bandwidth.md) |
| 15 | Guest Wi-Fi | [guest-wifi](docs/dev/design/guest-wifi.md) |
| 17 | Guided care | [guided-care](docs/dev/guided-care.md) |
| 18 | Unified network state | [device-data](docs/dev/device-data.md) |
| 2, 6, 16 | Retired | none |
