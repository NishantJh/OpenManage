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

| Area | What works today | Docs |
|---|---|---|
| Device management | One-step enrollment with a pinned SSH host key, health and opt-in monitoring, named maintenance operations, alerts (ntfy/Gotify), roles, audit trail, encrypted backups with password-gated restore, config snapshots with drift detection, HTTPS by default. Security review fixes merged. | [operations](docs/operations.md), [development](docs/development.md), [api](docs/api.md), [reviews](docs/reviews.md) |
| Firmware | Inventory, upgrade plans with package diff, prepared and hash-checked images, pinned pre-flash backup, flash confirmed by typing the device name, package sets and sources, staged rollouts. Proven on a physical Archer AX23, including a restore from backup. | [firmware](docs/firmware.md) |
| Addresses (IPAM) | Subnets, address list, conflict detection, reservations, guided fixes per conflict, DHCP cleanup and pool suggestion, role-based address plan, opt-in automatic rules, naming of unnamed reservations with a device guess. | [addresses](docs/addresses.md) |
| Wi-Fi | Roaming check and one-click roaming profile, floor plan with client tracking and roaming history, room calibration, Home Assistant hints, learned roaming settings, auto channel by congestion, advisor with one "apply all suggestions" action, full Wi-Fi package upgrade, per-network "never add roaming" (IoT). | [wifi](docs/wifi.md) |
| Guest Wi-Fi | QR codes for an existing guest network, send to Telegram or Discord, temporary guest keys, opt-in Telegram bot. | [guest-wifi](docs/guest-wifi.md) |
| Bandwidth | Interface counters, per-client Wi-Fi bytes, per-device totals, Usage page. | [bandwidth](docs/bandwidth.md) |
| Central settings | Per-device Settings (interfaces, DHCP and DNS, Wireless, System, Firewall, read-only raw UCI), fleet settings with drift, shared Wi-Fi keys and passphrases, best-practice checks with undo, new device from a template. | [settings](docs/settings.md) |
| VLANs | Discovery, plan, tagged-path test, router and AP apply with undo, SSID mapping. Switches are never configured; OpenManage prints instructions. | [vlans](docs/vlans.md) |
| Interface | Redesigned light and dark UI, reviewed and polished page by page, phone-friendly layouts. | [ui](docs/ui.md) |
| Guided care | Attention feed on the Home page, simple mode. | [guided-care](docs/guided-care.md) |
| Unified network state | One shared snapshot of devices and clients; first page moved onto it. | [development](docs/development.md) |
| RADIUS (optional) | Built-in server at lab stage, parked. | [radius](docs/radius.md) |

## 3. Planned, not built

- **Device management** ([reviews](docs/reviews.md)): remaining security hardening, SSH key and encryption-key rotation.
- **Firmware** ([firmware](docs/firmware.md)): self-hosted ASU mode. Fleet flashing stays off on purpose; hardware recovery is not part of OpenManage.
- **Addresses** ([addresses](docs/addresses.md)): improvements to the built features, then new-device alerts, one name everywhere, free-address probe, history, rogue-DHCP detection, per-device DHCP options, wake-on-LAN.
- **Wi-Fi** ([wifi](docs/wifi.md)): automatic roaming fix button, Zigbee presence hints.
- **Guest Wi-Fi** ([guest-wifi](docs/guest-wifi.md)): shared guest network with no VLAN (E5, both modes, said plainly that guests share the home network); bot-created guest networks.
- **Bandwidth** ([bandwidth](docs/bandwidth.md)): live connection view.
- **Central settings** ([settings](docs/settings.md), [reviews](docs/reviews.md)): rework of the settings editor, safety fixes from its review, raw UCI writes, Software page.
- **Full device settings** ([settings-full](docs/settings-full.md)): make LuCI redundant, so no one logs into a device: every setting, status page and tool, safe first. Slices L0-L24; L0a-L0c done (stuck changes, validators, zones by name).
- **Connections** ([connections](docs/connections.md)): one store for what is plugged into what, auto-discovered first, then ask cards and fix-in-place on topology; fixes wrong topology. Slices C0-C9. C0 done: APs no longer shown behind sibling APs; wiring wins. Planned C3p: active port probe (device sends one frame, others' FDB say which port saw it; docs/connections.md section 8).
- **VLANs** ([vlans](docs/vlans.md)): pick-and-choose firewall editor, access ports, moving an existing SSID, swconfig devices, mDNS reflector, AP-local guest zone, mesh.
- **UI redesign v3** ([ui-redesign](docs/ui-redesign.md)): design review and build plan for a polished UI for newbies and experts (Simple/Expert depth, command palette, device pictures, motion). Slices UX0-UX15; UX0-UX2 built (tokens, motion, kit parts, new shell). Decisions answered 2026-11-16; build on hold until Nishant says go.
- **Mobile UI** ([ui](docs/ui.md#mobile)): phone-first navigation and optional installable app.
- **RADIUS** ([radius](docs/radius.md)): MAC authentication, pushing AP settings, dynamic VLAN per user.
- **Guided care** ([guided-care](docs/guided-care.md)): one-tap "make my Wi-Fi better" with trial and keep, coverage advice, guest wizard, client verdicts.
- **Unified network state** ([device-data](docs/device-data.md), [development](docs/development.md)): one device-data store and one update path (backups, polls, Refresh, applies, outside changes); slices S0-S13; S0 done (backup, Refresh and roaming reads store the config), S1 done (ingest core, typed records, change list, state_version), S2 done (device facts and address observations stored as records; restart keeps IPAM addresses), S3 done (status poll stamps /etc/config, exports and stores outside changes, attention card lists them; on for every device), S4 done (settings editor, topology, VLAN plan/path, Wi-Fi password, mesh and nrsyncd probes, package installs and removes now store what they read), S5 done (one reader `devicestate.go`: Wi-Fi, roaming, IPAM, guest, best practice, shared settings read the stored config through a parse cache; no private snapshot queries), S6 done (`POST /api/devices/{id}/refresh`, `POST /api/network-state/refresh`, `GET /api/network-state/version`; data-card Refresh buttons read devices then re-read the store), S7 done (one provider in `Dashboard`, 30 s version poll, "Updated … from …" line on Devices, Addresses, Wi-Fi clients and networks; Home, Map, Usage and the device page still fetch their own data), S8 done ("What changed" list on the device page and Activity; outside changes marked New until "Keep it", also on the attention card), S9 done (`setUserFact` writer: every user edit records who and when in `user_facts`, moves `state_version`; `/api/network-state` carries `user_facts`; guard test; "Set by …" line on Addresses notes and Wi-Fi client labels), S10 done (claim checks: what you said about role, DHCP, Wi-Fi radios and wiring is compared with stored device records; one plain question on Home, your answer decides), S11 done (tidy-up cards on Home for roaming exclusions, client labels unseen 90 days, Map placements of deleted devices; nothing removed without a click), S12 done (topology page opens from the store with no SSH, offline devices stay drawn with last seen, Refresh reads live and stores; VLAN reads store ports, forwarding table, ARP and routes), S13 done (coverage guard test: every device read ends in the store; health detail, services and channel scans stored; IPAM auto reads store leases). Reviewed 2026-11-16: [store review](docs/reviews/store-review-2026-11-16.md), findings R1-R30; R1 fixed (outside-change check no longer needs `stat`; a check that cannot run shows a warning); R2 and R28 fixed (typed records rebuilt for every device; partial exports refused); R8 fixed (no secret readable in the store; setting values in change lines for Admin only); R7 fixed (odd text can no longer fail a read); R6 fixed (one store write per device at a time; an older read never replaces a newer one); R3 fixed (device status and Wi-Fi client changes reach open pages); R4 fixed (every full settings read is stored; guard test per read); R5 fixed (a read during a running change is not stored as an outside change); R16 fixed (ARP churn no longer moves the version); R30 part (Dashboard and software sources use the version, not timers); R20 fixed (any read that cannot be stored shows the config-check warning).
- **Code cleanup** ([code review 2026-11-15](docs/reviews/code-review-2026-11-15.md)): fix slices A (bugs), B (safety consistency), C (backend cleanup), W (web). Done: A1, A3, A4, A5, A6, A2 step 1 (nrsyncd install routes removed), B1 (one device busy check in `device_gate.go`), B2 (one `staged_apply.go` for all six apply-with-rollback copies; run-finish commits now logged), B6 (device delete takes the busy claim and clears every in-memory store), B5 (scheduler skips busy devices; client and usage polls run in their own lane), B4 (one permission table `permissions.go`; handlers call `require(w, r, action)`; login and `me` return `actions`; web `can()` in `permissions.ts`, Dashboard converted, other screens move over when touched), C1 (dead code removed, `deadcode` runs in CI), C2 (`helpers.go`, `locks.go`, one `validSSID`), C3 (`handler_helpers.go`: `currentUser`, `pathDeviceID`, `queryAll`, `decodeJSONBody` with `allowEmpty`; triage and device health converted, the rest move over when touched), C4 step 1 (`fleet_run.go`: reap, undo annotation, finish, list, entry helpers shared by roaming profile and shared settings; steps 2 and 3 not done: shared Wi-Fi, template, optimize, and the preview/claim/undo-start functions), C5 (api.md covers every route, test guards it; doc drift fixed), B3 (`handleLong` declares long routes; no handler sets a write deadline; auto channel preview still holds one request up to 4 min, make it a background run later). W1 done (Prettier `format:check`, oxlint `lint` with rules-of-hooks, `noUnusedLocals`/`noUnusedParameters`; all in PR validation; oxlint because typescript-eslint does not support TypeScript 7). W2 done (`Dashboard.tsx` split into `web/src/dashboard/`: `AppShell`, `PageRouter` and one hook per job; nothing over 12 `useState`; `NetworkStateProvider` stays in WifiPage). W3 done (`web/src/useApi.ts`: `startPoll` is the only timer, pauses while the tab is hidden; `useApi` hook added; the 53 manual `apiFetch` calls move to `useApi`/`apiJSON` when touched). W4 done (bell count = attention feed count, one `useAttention` in Dashboard shared with Home). W7 done (`plainError.ts`: in simple mode failed answers with SSH/rpcd/UCI text show plain sentences; Addresses subtitle already fixed). W9 done (Vitest: `npm test` runs in PR validation; first tests cover `ipamFix`, `floorplan/geometry`, `outcomes`, `guidance`, `timezone`, `ui/format`, `ui/time`); timezone POSIX rules with "/" (M10.5.0/3) no longer rejected as city names. W8 done (`demo.ts` data typed with `types.ts`; a changed API field now fails `tsc`; 12 drifts fixed). W6 done (page keys `home`, `wifi`, `checks`, `appSettings`; paths `/wifi`, `/checks`; old `/configuration` and `/monitoring` redirect; `/settings` and `/preferences` stay per D9). W5 mostly done (54 unused classes and 196 overridden declarations removed; 65 selectors still in both CSS files because of grouped, media and order-sensitive rules; merge by hand when touched). A2b done (unused nrsyncd cache removed). Blank Roaming tab fixed (#571: advisor null arrays, error boundaries). Next: rebuild the nrsyncd install as a package source with a button. D5 split in progress, no behaviour change: `cmd/openmanage/autochannel` (auto channel planner) done; next address plan, VLAN plan, advisor, Wi-Fi optimize planning. Also decided: build screens for package removal and the advisor radio plan (W10; built #547: Software tab removal card, Roaming tab radio plan preview); retire the old hostname-only change path with the settings rework (D2); simple mode keeps one Wi-Fi entry plus Auto channel and moves the rest under Advanced (D4).
- **One-button setup** ([one-button-setup](docs/one-button-setup.md)): "Set up this access point" (best settings from rules and a few questions; later APs copy the network from the store and change only channels, address, name), "Set up this router" (fresh device, WAN type, LAN from IPAM), plain-language SQM offer with an app-side speed test and a later tuner module, and a separate "Link by Wi-Fi" (802.11s) button once all APs exist. Reuses the add-AP wizard, Slice T, the batch engine, roaming and auto channel; reads and writes through the device-data store. Slices OB0-OB6; none built. Design reviewed 2026-11-16 against the store, full settings and UI v3 (18 findings folded in, doc section 11).
- **Security re-review** ([security review 2026-11-16](docs/reviews/security-review-2026-11-16.md)): earlier fixes hold; one new High (device settings stored readable, store review R8), rules P1-P12 now in the full settings and one-button setup docs. Decided 2026-11-17: store secrets fix right after R2; two-step login optional, before the first public release.
- **Goal review** ([goal review 2026-11-16](docs/reviews/goal-review-2026-11-16.md)): gaps against "replace LuCI" and "newbies and experts". Decided 2026-11-17: its section 6 is the one build order; no new device-writing work until the AX23 full run passes; first-run web setup, two-step login (TOTP), read-only API tokens, device reset, Home Assistant add-on then Windows installer are planned.
- **AP-only mode** ([ap-only-mode](docs/ap-only-mode.md)): main router not OpenWrt. Mode derived from managed devices; router pages greyed with "add an OpenWrt router", IPAM read-only from scans, reservation copy list, router fingerprint on a click, fresh-device first contact under a foreign router. Slices AO0-AO7; none built. Reviewed 2026-11-17 (doc section 10).
- **Ideas from openUF** ([openuf-ideas](docs/ideas/openuf-ideas.md)): review file of 13 ideas (Locate, board profiles, Wi-Fi schedules, tuning switches, IoT preset, DFS events, client block, port evidence, installer shape); ideas only, nothing scheduled until reviewed.
- **Not planned:** multi-site, non-OpenWrt devices (a foreign router is only recognised), switch configuration, flashing stock firmware, a terminal in the browser, host networking for the app.
- **Release** ([operations](docs/operations.md)): public copy of the commercial licence page, public container image.

## 4. Tests remaining

Nothing is marked verified without device evidence. Checklists: [docs/roadmap.md](docs/roadmap.md#4-tests-remaining).

- **Deploy** ([operations](docs/operations.md)): production rollout of recent releases; signed-image verification.
- **Device management** ([operations](docs/operations.md)): health detail and maintenance operations on real devices.
- **Addresses** ([addresses](docs/addresses.md)): reservation writers, automatic rules, guided fixes and naming on a real router (lab router first).
- **Wi-Fi** ([wifi](docs/wifi.md), [firmware](docs/firmware.md)): real access points for roaming, channels, calibration, advisor and Home Assistant hints; apk Wi-Fi package swap on a lab device.
- **Guest Wi-Fi** ([guest-wifi](docs/guest-wifi.md)): real Telegram bot; hostapd key reload on a real device; guest passphrase after a flash.
- **Bandwidth** ([bandwidth](docs/bandwidth.md)): main-router accuracy checks and the 24.10 probe.
- **Central settings** ([settings](docs/settings.md)): full checklist on the AX23 and main router (keys, passphrases, management address, DHCP/DNS guards, fleet Wi-Fi, templates).
- **VLANs** ([vlans](docs/vlans.md)): end-to-end live test on the AX23 and main router, including the failure drill.
- **Interface** ([ui](docs/ui.md)): desktop and phone check after deploy.
- **RADIUS** ([radius](docs/radius.md)): iPhone, Android and Windows clients.

## 5. Delivery rules

Feature branch and small single-purpose PR for every change; CI green on the exact head before merge; plan updated when scope changes. Full rules: [AGENTS.md](AGENTS.md).

## Docs map

Documentation flows from the general to the specific. Start at the top and go down only as far as you need.

1. **Overview:** [README.md](README.md) (what it is, install) and this plan (what is done, planned, tested).
2. **Run and build it:** [operations](docs/operations.md) (install, backup, HTTPS, monitoring), [development](docs/development.md) (architecture, CI, test lab), [api](docs/api.md) (every route), [AGENTS.md](AGENTS.md) (rules for contributors and agents), [UI](docs/ui.md), [UI redesign v3](docs/ui-redesign.md).
3. **One topic per doc** (each opens with a contents list, then goes from design to detail): [firmware](docs/firmware.md), [addresses](docs/addresses.md), [wifi](docs/wifi.md), [guest-wifi](docs/guest-wifi.md), [vlans](docs/vlans.md), [bandwidth](docs/bandwidth.md), [radius](docs/radius.md), [settings](docs/settings.md), [settings-full](docs/settings-full.md), [guided-care](docs/guided-care.md), [one-button-setup](docs/one-button-setup.md).
4. **Working detail:** [roadmap](docs/roadmap.md) (slice lists and test checklists), [reviews](docs/reviews.md) (audits, reviews, live-run results).
5. **Legal:** [LICENSE](LICENSE), [COMMERCIAL.md](COMMERCIAL.md).
