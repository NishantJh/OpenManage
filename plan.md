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

Production runs as Docker Compose in a Proxmox LXC; WSL2 and an OpenWrt lab are test environments. Lab proof 2026-11-21 covers base checks, safe apply, IPAM, alerts, mesh, guest PSK reload, firmware flash and restore ([lab-proof](docs/tests/lab-proof-2026-11-21.md)).

## 2. Done

| Area | What works today | Docs |
|---|---|---|
| Device management | One-step enrollment with a pinned SSH host key, health and opt-in monitoring, named maintenance operations, alerts (ntfy/Gotify), roles, audit trail, encrypted backups with password-gated restore, config snapshots with drift detection, HTTPS by default. Security review fixes merged. | [operations](docs/operations.md), [development](docs/development.md), [api](docs/api.md), [reviews](docs/reviews.md) |
| Firmware | Inventory, upgrade plans with package diff, prepared and hash-checked images, pinned pre-flash backup, flash confirmed by typing the device name, package sets and sources, staged rollouts. Proven on a physical Archer AX23, including a restore from backup. | [firmware](docs/firmware.md) |
| Addresses (IPAM) | Subnets, address list, conflict detection, reservations, guided fixes per conflict, DHCP cleanup and pool suggestion, role-based address plan, opt-in automatic rules, naming of unnamed reservations with a device guess. | [addresses](docs/addresses.md) |
| Wi-Fi | Roaming check and one-click roaming profile, automatic roaming fix button, 802.11k neighbour sharing (`nrsyncd`) and `usteer` steering with learned/auto-tune thresholds, floor plan with client tracking and roaming history, room calibration, Home Assistant hints, learned roaming settings, auto channel by congestion with radar events on the Channels card and DFS advisor suggestions, advisor with one "apply all suggestions" action, full Wi-Fi package upgrade, per-network "never add roaming" (IoT), WPA3 (`sae`, `sae-mixed`) and open-encrypted (`owe`) security choices gated by `wpad` build with client-compatibility warnings. | [wifi](docs/wifi.md) |
| Guest Wi-Fi | QR codes for an existing guest network, send to Telegram or Discord, temporary guest keys, opt-in Telegram bot. | [guest-wifi](docs/guest-wifi.md) |
| Bandwidth | Interface counters, per-client Wi-Fi bytes, per-device totals, Usage page. | [bandwidth](docs/bandwidth.md) |
| Central settings | Per-device Settings (interfaces, DHCP and DNS, Wireless, System, Firewall, read-only raw UCI), fleet settings with drift, shared Wi-Fi keys and passphrases, best-practice checks with undo, new device from a template. | [settings](docs/settings.md) |
| VLANs | Discovery, plan, tagged-path test, router and AP apply with undo, SSID mapping. Switches are never configured; OpenManage prints instructions. | [vlans](docs/vlans.md) |
| Interface | Redesigned light and dark UI, reviewed and polished page by page, phone-friendly layouts. | [ui](docs/ui.md) |
| Guided care | Attention feed on the Home page, simple mode. | [guided-care](docs/guided-care.md) |
| Unified network state | One shared snapshot of devices and clients; first page moved onto it. | [development](docs/development.md) |
| RADIUS (optional) | Built-in server at lab stage, parked. | [radius](docs/radius.md) |

## 3. Planned, not built

- **Device management** ([reviews](docs/reviews.md), [settings-full](docs/settings-full.md)): remaining security hardening, SSH key and encryption-key rotation ([procedure](docs/key-rotation.md), tool not built), "Find this device" (blinks its light), status light on/off, board facts (switch kind, ports, lights), watchcat auto-restart, optional device HTTPS certificate, WireGuard as the only VPN, opt-in IGMP snooping.
- **Firmware** ([firmware](docs/firmware.md)): self-hosted ASU mode. Fleet flashing stays off on purpose; hardware recovery is not part of OpenManage.
- **Addresses** ([addresses](docs/addresses.md)): improvements to the built features, then new-device alerts, one name everywhere, free-address probe, history, rogue-DHCP detection, per-device DHCP options, wake-on-LAN.
- **Wi-Fi** ([wifi](docs/wifi.md)): R10 (on-times per network & Pause now), R11 (smart-home preset & tuning advice), R7 (Zigbee hints), R12 (DFS radar advisor), WPA3/OWE, and 802.11k/`usteer` are built (real-device AP lab checks remain).
- **Guest Wi-Fi** ([guest-wifi](docs/guest-wifi.md)): shared guest network with no VLAN (E5, both modes, said plainly that guests share the home network); bot-created guest networks.
- **Bandwidth** ([bandwidth](docs/bandwidth.md)): live connection view.
- **Central settings** ([settings](docs/settings.md), [reviews](docs/reviews.md)): rework of the settings editor, safety fixes from its review, raw UCI writes, Software page.
- **Full device settings** ([settings-full](docs/settings-full.md)): make LuCI redundant, so no one logs into a device: every setting, status page and tool, safe first. Slices L0-L24; L0a-L0e, L1, L2 built (L0d/L0e lab-proven 2026-11-21) (stuck changes, validators, zones by name, catalog package, settings read from store).
- **Connections** ([connections](docs/connections.md)): one store for what is plugged into what, auto-discovered first, then ask cards and fix-in-place on topology; fixes wrong topology. Slices C0-C9. C0 done: APs no longer shown behind sibling APs; wiring wins. Planned C3p: active port probe (device sends one frame, others' FDB say which port saw it; docs/connections.md section 8).
- **VLANs** ([vlans](docs/vlans.md)): pick-and-choose firewall editor, access ports, moving an existing SSID, swconfig devices, mDNS reflector, AP-local guest zone, mesh.
- **UI redesign v3** ([ui-redesign](docs/ui-redesign.md)): polished UI for newbies and experts (Simple/Expert, command palette, device pictures, motion). Slices UX0-UX15; UX0-UX3, UX6 (device page) and UX7 (Wi-Fi page) built (tokens, motion, kit, new shell, palette), plus Home, setup and shell polish. Build state and audit gaps: [ui-v3-audit](docs/reviews/ui-v3-audit-2026-11-17.md). Map wall materials (UX10b), the reach estimator (UX10c) and the reach drawing (UX10d) are built 2026-11-19; audit leftovers J1-J3 done 2026-11-19; Map follow-ups K1-K4 (floors, soft heat, Good/Weak names, Walls tab) done 2026-11-21; first-run welcome, empty-state pictures and page coach marks (W1-W3) done 2026-11-21; Wi-Fi mockup match (round 6 W1-W3: Suggestions card, network cards, More checks) done 2026-11-21; UX12 round 5 page polish (Updates device cards, Software/Extra packages kit, Guest Wi-Fi, Activity unified feed, Integrations how-tos, P13-P16) done 2026-11-21; Map fixes M1-M6 (popover clip, bulk walls, clear reach bands, shared walls, doors, L-rooms) handed off in [ext-map-fixes-round8](docs/handoffs/ext-map-fixes-round8.md); Home mockup round 6 A1-A6 (needs-you card, sidebar badges, band split and sparkline, action tiles, row and activity polish, coach mark placement) built 2026-11-21; Round 5 PR C D2-D3 (2026-11-21): UX15 dead CSS removed with `scripts/ui-dead-css.mjs` and an axe pass has no serious or critical finding on the layout-guard routes. Home guided-card device art and the "Next:" line (UX4) and the FlowShell parts CopyBlock, SubSteps and CheckButton (UX8, `/kit`) are built 2026-11-21. UI PRs need mockup side-by-sides. The layout guard also enforces the plan itself (one primary per card, no raw controls, no triple-nested cards, no repeated sentences, one tab row, 44 px phone targets, page h1) with rule self-tests in CI and a route-to-mockup map (`scripts/ui-mockup-map.json`).
- **Mobile UI** ([ui](docs/ui.md#mobile)): phone-first navigation and optional installable app.
- **RADIUS** ([radius](docs/radius.md)): MAC authentication, pushing AP settings, dynamic VLAN per user.
- **Guided care** ([guided-care](docs/guided-care.md)): one-tap "make my Wi-Fi better" with trial and keep, coverage advice, guest wizard, client verdicts.
- **Unified network state** ([device-data](docs/device-data.md), [development](docs/development.md)): one device-data store and one update path (backups, polls, Refresh, applies, outside changes). Slices S0-S13 are all built; store review R1-R30 all fixed ([store review](docs/reviews/store-review-2026-11-16.md)). Slice status: device-data.md.
- **Code cleanup** ([code review 2026-11-15](docs/reviews/code-review-2026-11-15.md), done list at its top): slices A, B, C, W mostly done. Done docs trimmed 2026-11-19 (handoffs, UI review slice bodies, built guided-care slices; text in git). Remaining: C4 steps 2-3 (shared Wi-Fi, template, optimize, and the preview/claim/undo-start functions still not on `fleet_run.go`); auto channel preview still holds one request up to 4 min (make it a background run); nrsyncd install as a package source with a button; D5 split continues (address plan, VLAN plan, advisor, Wi-Fi optimize planning); W5 65 duplicate CSS selectors.
- **One-button setup** ([one-button-setup](docs/one-button-setup.md)): "Set up this access point" (best settings from rules and a few questions; later APs copy the network from the store and change only channels, address, name), "Set up this router" (fresh device, WAN type, LAN from IPAM), plain-language SQM offer with an app-side speed test and a later tuner module, and a separate "Link by Wi-Fi" (802.11s) button once all APs exist. Reuses the add-AP wizard, Slice T, the batch engine, roaming and auto channel; reads and writes through the device-data store. Slices OB0-OB6; OB0 built (plan builder and read-only preview `POST /api/devices/{id}/setup-plan`), OB0b built (prepare a new device: generated commands and result check, no device write; lab run 2026-11-21 passed, see [lab-proof](docs/tests/lab-proof-2026-11-21.md); apply proven), OB1 lab-proven 2026-11-21, OB2 built, second-AP lab proof pending (questions, plan list and staged apply on the device page, shown-once Wi-Fi password, next AP copies the network), the rest not. Design reviewed 2026-11-16 against the store, full settings and UI v3 (18 findings folded in, doc section 11).
- **Faster routing and mesh security** ([offload](docs/offload.md), [one-button-setup](docs/one-button-setup.md) 8.4): opt-in NSS/SFE/PPE/flow offload with a hardware-based recommendation (NO0-NO4); SAE-only mesh with `wpad-mesh-*` check (OB6a package check built 2026-11-21: store-only check + setup-plan/apply block + `MeshWpadCard` in `/kit`; rest on hold until lab).
- **Security re-review** ([security review 2026-11-16](docs/reviews/security-review-2026-11-16.md)): earlier fixes hold; one new High (device settings stored readable, store review R8), rules P1-P12 now in the full settings and one-button setup docs. Decided 2026-11-17: store secrets fix right after R2; two-step login optional, before the first public release.
- **Goal review** ([goal review 2026-11-16](docs/reviews/goal-review-2026-11-16.md)): gaps against "replace LuCI" and "newbies and experts". Decided 2026-11-17: its section 6 is the one build order; no new device-writing work until the AX23 full run passes; UX8 guided flow shell built (add device, add AP, enroll, restore, firmware update); first-run web setup (N1a, built: setup code from the server log, administrator and recovery key made in the browser), two-step login (TOTP), read-only API tokens, device reset, Home Assistant add-on then Windows installer are planned.
- **AP-only mode** ([ap-only-mode](docs/ap-only-mode.md)): main router not OpenWrt. Mode derived from managed devices; router pages greyed with "add an OpenWrt router", IPAM read-only from scans, reservation copy list, router fingerprint on a click, fresh-device first contact under a foreign router. Slices AO0-AO7; none built. Reviewed 2026-11-17 (doc section 10).
- **openUF review** ([openuf-ideas](docs/ideas/openuf-ideas.md)): 13 ideas checked 2026-11-17; kept ones are in the topic docs and lines above; 8 decisions answered (defaults).
- **Not planned:** multi-site, non-OpenWrt devices (a foreign router is only recognised), switch configuration, flashing stock firmware, a terminal in the browser, host networking for the app.
- **Release** ([operations](docs/operations.md)): public copy of the commercial licence page, public container image.

## 4. Tests remaining

Nothing is marked verified without device evidence; each result is labelled Proven on device, Lab only or Not run, with date and device. Checklists: [docs/roadmap.md](docs/roadmap.md#4-tests-remaining).

- **Deploy** ([operations](docs/operations.md)): production rollout of recent releases; signed-image verification.
- **Device management** ([operations](docs/operations.md)): health detail and maintenance operations on real devices; poll cost measured on the AX23. Lab 2026-11-21: passed items in [lab-proof](docs/tests/lab-proof-2026-11-21.md); `reload_firewall` fix (hidden when firewall not loaded) merged; retest on lab AX23 pending.
- **Addresses** ([addresses](docs/addresses.md)): reservation writers, automatic rules, guided fixes and naming on a real router (lab router first). A1 hand-made reservation preview/apply/undo pending.
- **Wi-Fi** ([wifi](docs/wifi.md), [firmware](docs/firmware.md)): real access points for roaming, channels, calibration, advisor and Home Assistant hints.
- **Guest Wi-Fi** ([guest-wifi](docs/guest-wifi.md)): real Telegram bot; hostapd key reload on a real device; guest passphrase after a flash.
- **Bandwidth** ([bandwidth](docs/bandwidth.md)): main-router accuracy checks and the 24.10 probe.
- **Central settings** ([settings](docs/settings.md)): full checklist on the AX23 and main router (keys, passphrases, management address, DHCP/DNS guards, fleet Wi-Fi, templates).
- **VLANs** ([vlans](docs/vlans.md)): end-to-end live test on the AX23 and main router, including the failure drill.
- **Interface** ([ui](docs/ui.md)): desktop and phone check after deploy.
- **RADIUS** ([radius](docs/radius.md)): iPhone, Android and Windows clients.

## 5. Delivery rules

Feature branch and small single-purpose PR for every change; CI green on the exact head before merge; plan updated when scope changes. Full rules: [AGENTS.md](AGENTS.md). PR validation skips web checks when web/ is untouched, Go checks when no Go files changed, and all heavy steps for docs-only PRs; batch small PRs. PR heavy CI runs only for the PR labelled `ci-go` (merge-queue head).

## Docs map

Documentation flows from the general to the specific. Start at the top and go down only as far as you need.

1. **Overview:** [README.md](README.md) (what it is, install) and this plan (what is done, planned, tested).
2. **Run and build it:** [operations](docs/operations.md) (install, backup, HTTPS, monitoring), [development](docs/development.md) (architecture, CI, test lab), [api](docs/api.md) (every route), [AGENTS.md](AGENTS.md) (rules for contributors and agents), [UI](docs/ui.md), [UI redesign v3](docs/ui-redesign.md).
3. **One topic per doc** (each opens with a contents list, then goes from design to detail): [firmware](docs/firmware.md), [addresses](docs/addresses.md), [wifi](docs/wifi.md), [guest-wifi](docs/guest-wifi.md), [vlans](docs/vlans.md), [bandwidth](docs/bandwidth.md), [radius](docs/radius.md), [settings](docs/settings.md), [settings-full](docs/settings-full.md), [guided-care](docs/guided-care.md), [one-button-setup](docs/one-button-setup.md), [offload](docs/offload.md), [connections](docs/connections.md), [device-data](docs/device-data.md), [ap-only-mode](docs/ap-only-mode.md), [key-rotation](docs/key-rotation.md).
3a. **Ownership:** a feature doc owns design and as-built; `api.md` owns payloads; `ui.md` owns current pages; `ui-redesign.md` owns slice history; this file summarizes; `roadmap.md` holds detail.
4. **Working detail:** [roadmap](docs/roadmap.md) (slice lists and test checklists), [reviews](docs/reviews.md) (audits, reviews, live-run results), [ideas](docs/ideas/forum-ideas.md).
5. **Legal:** [LICENSE](LICENSE), [COMMERCIAL.md](COMMERCIAL.md).

## Stable section IDs

Old plan.md section numbers stay valid for existing references, including code comments ("plan.md Section 11"). New writing links the topic doc directly.

| ID | Topic | Where it lives now |
|---|---|---|
| 1 | Device management (alerts, health, enrollment) | [operations](docs/operations.md), [roadmap](docs/roadmap.md) pillar 1 |
| 3 | Safe change workflow (preview, diff, backup, 60 s rollback, read-back, confirm, audit) | Principles in section 1 above, [settings](docs/settings.md) |
| 4 | Key rotation | [roadmap](docs/roadmap.md) planned pillar 1 (SSH and encryption-key rotation) |
| 5 | Firmware | [firmware](docs/firmware.md) |
| 7 | RADIUS | [radius](docs/radius.md) |
| 8, 12 | Wi-Fi and floor plan | [wifi](docs/wifi.md) |
| 9, 14 | Central settings (secret writes included) | [settings](docs/settings.md) |
| 10 | VLANs | [vlans](docs/vlans.md) |
| 11 | Addresses (IPAM) | [addresses](docs/addresses.md) |
| 13 | Bandwidth | [bandwidth](docs/bandwidth.md) |
| 15 | Guest Wi-Fi | [guest-wifi](docs/guest-wifi.md) |
| 17 | Guided care | [guided-care](docs/guided-care.md) |
| 18 | Unified network state | [device-data](docs/device-data.md) |
| 2, 6, 16 | Retired (no live reference) | none |
