# OpenManage plan

Roadmap and source of truth for what to build next. Keep it short. Done history lives in merged PRs. Detail and rationale: [docs/plan-details.md](docs/plan-details.md) (headings match this file).

## Goal

One interface for a home or small network with several OpenWrt devices. It must beat opening LuCI on each device:

- **See everything in one place:** health, clients, addresses, firmware, settings.
- **Change many devices safely:** one preview, one confirmation, per-device rollback and undo.
- **Manage without LuCI:** interfaces, DHCP, DNS and Wireless (the LuCI pages used most, Nishant 2026-11-09). Same flow for one device or a chosen set.
- **Improve the network:** suggest changes from real data; the user approves each one.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No device agent, Redis or extra service without a measured need. Device packages are optional, installed only on request.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules (limited, audited, undoable).
- **Never break connectivity without opt-in.** SSIDs and passphrases never change, and clients are never forced to rejoin, without explicit opt-in.
- **Typed operations only.** The browser never sends shell commands.
- **Built features stay.** No built feature is removed; its UI place may move.

Production: Docker Compose in a Proxmox LXC. WSL2 and the OpenWrt lab are test environments.

## Order of work

Section numbers are stable references used by code comments; they do not set the order.

| # | Pillar | Sections | Status | Next |
|---|---|---|---|---|
| 1 | Device management | 0-4, 6 | Built | Real-device check |
| 2 | Firmware updates | 5 | Built; first AX23 flash done | UI restore drill |
| 3 | IP addresses (IPAM) | 11 | I1-I5 built; v2 design done | Real-router check; v2 Part 0 fixes (P9, P2, P1), then A1, A3 |
| 4 | Wi-Fi roaming and floor plan | 8, 12 | R1-R9 built | Real-AP checks |
| 5 | Guest Wi-Fi | 15 | E1-E3d built | Real Telegram bot test, then E4 |
| 6 | Bandwidth and flow tracking | 13 | B0 on main router and AX23; B1a-B1c built | B0 on 24.10 lab; B2, B3 |
| 6b | UI redesign | all | Design done; U0-U13 built | Real-device UI check; UI review fixes S1-S13 |
| 7 | Central settings | 9, 14 | Viewer, batch writes, C1 checks, S1, S2, S3, S4 built; W1-W4 built; F1-F4 built; T new device from template built | Lab checks, W1 management verify, review fixes |
| 8 | VLANs | 10 | Design done (#306); V1-V5b + user-run service servers built; core chain ready for AX23 | Lab core test (docs/lab-setup.md), then real device; then V6/V7/editor |
| 9 | Mobile UI | 16 | Not started | After VLANs |
| 10 | RADIUS (optional add-on) | 7 | Built at lab stage, parked | Nothing until pillar 8 |
| 11 | Guided network care | 17 | G1 attention backend + Home card + advisor source built; S8a UI preference API + S8b simple mode built | S8c first-run default, S8d outcome wording, G2 optimize, G3 trials, G5 coverage, G6 guest wizard, G7 client verdict |
| 12 | Unified network state (cross-cutting) | 18 | N1 snapshot + N2 first consumer built | N3 usage, N4 wiring/rooms, N5 shell device list, N6 retire duplicates |

Key dependencies: Section 9 secret writes come before guest E4 and fleet Wi-Fi profiles; E3 needs a typed non-UCI file operation; E4 is refused on APs until VLANs exist (router only until then); R1 is absorbed into pillar 7 so there is one Wi-Fi profile path.

## Shared change workflow (Section 3)

Every device write uses this:

- Preview with a diff; refuse if the device config changed since the preview or another apply is pending.
- Pre-change backup or baseline snapshot.
- Apply via rpcd `uci apply` with a 60 s rollback armed; read back over a fresh SSH connection, then `uci confirm`; otherwise roll back.
- Changes that can drop clients (wireless, network, firewall, management access) need an explicit opt-in tickbox. SSID and encryption fields stay locked until unlocked.
- Multi-device changes go device by device, at most two at a time, stop at first failure; each device keeps its own rollback and undo.
- Every step audited. Secrets never logged.

## 1. Device management (Sections 0-4, 6)

Built: hardening, enrollment (pinned host key), typed operations and health, encrypted config snapshots with drift detection, encrypted backups, opt-in monitoring, roles, alert webhooks (ntfy/Gotify), device health detail, named maintenance operations, Activity window, HTTPS default.

Open:

- [ ] Real-device check: health detail and named maintenance operations.
- [ ] **Security review fixes (2026-11-12).** Findings in [docs/reviews/security-review-2026-11-12.md](docs/reviews/security-review-2026-11-12.md). Built and merged 2026-11-13 (#445-#452, #455): S1-S14, C1, C4 (S11 and S12 partly). Open: deploy to prod; run **Publish image** by hand once and `cosign verify` (S6); set `OPENMANAGE_TRUSTED_PROXY` behind a proxy; C2 status-list DB test; C3 job-runner refactor before Pillar 11 apply paths; S11 RSA/ECDSA host keys + "cannot be restored" flag; S12 remove key after failed bootstrap; S13 key rotation doc (before first paid release); audit retention choice; password re-check on enroll/reboot.

Later: SSH key rotation and revocation; `OPENMANAGE_ENCRYPTION_KEY` rotation.

## 2. Firmware updates (Section 5)

Per-device image keeping installed packages. Design: [docs/firmware-upgrades.md](docs/firmware-upgrades.md). Always user-started. Downgrades: single-device only, warn + tick (2026-11-10); rollouts refuse.

Built: inventory, upgrade plan and package diff, single-device prepare and flash, built-image check, package sources, desired package sets, staged rollout with resume and recovery guidance. Stock-image extras, including LuCI and its theme packages, are requested in the build so they survive the flash.

Done on hardware: AX23 flash 25.12.5 to 25.12.6 (2026-11-05); 25.x apk test; VM flash test (#149).

Open:

- [x] UI restore drill on real hardware: passed on the AX23 2026-11-10 (restore from the backup in the UI with admin password plus typed device name).
- [ ] Record hardware qualification (docs/firmware-upgrades.md §6c): not recorded on purpose; fleet flashing stays off. Hardware recovery by hand (failsafe, TFTP) is not part of OpenManage.

Later: self-hosted ASU mode.

Rollout safety invariants: [docs/agent-details.md](docs/agent-details.md).

## 3. IP addresses (IPAM) (Section 11)

Small address manager. DHCP and DNS stay where they are. Writes reservations as `dhcp` host sections on the OpenWrt device serving DHCP. Details: [docs/ipam.md](docs/ipam.md).

Built: I1 subnets and address list; I2/I2b conflicts; I3 reservations via Section 3 workflow; I3b opt-in conflict rule; I4 labels and notes; I5 Ask and Auto modes, role suggestion by hostname and vendor table; "Check my DHCP" guided cleanup; DHCP pool suggestion from current allocations; opt-in stale-reservation auto-remove with undo; guided "Fix…" card per address conflict (plain cause, recommended choice pre-filled, then the normal reservation preview). The fix is planned on the server from the merged view and knows existing reservations, so it only offers changes whose preview can succeed (logic tests walk option -> preview -> result); covers several MACs on one address, a reserved address used by another device, two entries for one address or MAC, and one name on two addresses (add the new MAC to the reservation, or give one address its own name). The reservation form shows the full MAC to administrators. A reservation without a name shows "Add name" with a device guess and a suggested name from the MAC's maker. Conflicts list ignores polls older than 30 min; notes collapsed; recent reservation changes show the reserved device and the router. Addresses page split into five tabs: Overview, Addresses, Reservations, Address plan, Automatic (`/addresses?tab=`, #353).

Open:

- [ ] Manual undo of a manually applied DHCP pool change (automatic I3b changes already undo through their rule); until then the previous `start`/`limit` is re-applied by hand.
- [ ] Real-router check: I3, I3b, I5 Auto and the stale-reservation rule.
- [ ] v2 Part 0 improvements P1-P10, then slices A1-A5, B1-B5, C1-C3 (new-device alert, one name everywhere, free probe, history, scan, rogue DHCP, per-device options, wake): [docs/ipam-v2-design.md](docs/ipam-v2-design.md).

Rules: writes are user-started or opt-in rules; reservations only to an enrolled OpenWrt DHCP server for its subnets; MAC reveal admin-only and audited. Non-goals: IPv6 planning, WAN addresses, OpenManage as DHCP server, writes to external DNS.

## 4. Wi-Fi roaming and floor plan (Sections 8, 12)

Better roaming, and a floor plan showing where clients are. Wi-Fi stays uniform across APs and radios. Docs: [device-location-map](docs/device-location-map.md), [roaming-profile](docs/roaming-profile.md), [auto-channel](docs/auto-channel-design.md), [wifi-package-upgrade](docs/wifi-package-upgrade.md), [home-assistant](docs/home-assistant.md), [roaming-learned](docs/roaming-learned.md).

Built: floor plan, opt-in client tracking, roaming history, roaming check, R1 profile, R1b wpad upgrade, R2/R3 signal, R4 room time and HA counts, R5 advisor, R6 room calibration (fix: placements refresh at once after Calibrate/Reset; matching needs two trained rooms), R7 HA placement hints, R8 learned roaming (#260), R9 auto channel by congestion (#231). The Map page is split into Map, Edit rooms and access points, and Room calibration tabs, with the roaming history in a bounded scroll area (#352).

Open:

- [ ] Real-AP validation of R1-R9 (hostapd `get_clients`, usteer, real roam, R4 with real HA).
- [ ] R9: observe one applied change with the 60 s rollback and clients rejoining, then a revert. (2026-11-08 AX23 run: planner correct; nothing applied yet.)
- [ ] R1b for apk (25.x): apk devices with a full wpad now report "nothing to do"; the swap itself still needs a lab device with a basic build (probe notes in docs/wifi-package-upgrade.md).
- [x] R5 advisor: one "Apply all suggestions" action. Preview combines the roaming profile for every SSID, a 3 dB transmit-power reduction on the APs the advisor flags (never below 6 dBm) and a free width-aware channel for a clash (DFS and weather channels avoided). One confirmation, then sequential apply, APs before router, stopping at the first failure; each device keeps its own backup and undo. Built 2026-11-10; demo and unit tests pass, real-AP validation is the item above.

Not built: Zigbee presence hints (R7); usteer threshold changes.

Rules: usteer and wpad installs are explicit per-device operations; no AP-side signal kicks; MACs keyed-hashed and masked; client data off by default, kept 30 days.

## 5. Guest Wi-Fi (Section 15)

Guests join by QR code. Ideas only from the read-only fork NishantJh/openwrt-luci-extras: never change the fork, copy no code. Docs: [docs/guest-wifi-qr.md](docs/guest-wifi-qr.md), [docs/guest-wifi-e3-design.md](docs/guest-wifi-e3-design.md).

Built: E1 QR for an existing guest network across every device that carries it (one code per network, 2026-11-10); E2 send QR to Telegram or Discord; E3a file op; E3b preview; E3c temporary keys behind `OPENMANAGE_GUEST_PASS_KEYS` (AX23 lab gate passed 2026-11-08); E3d opt-in Telegram bot (2026-11-09).

Open:

- [ ] E3: real Telegram bot test; E3c list and remove UI built (#411, Guest Wi-Fi page, hidden while the flag is off); create stays API/bot only.
- [ ] E4: bot command creates a guest network. Needs Section 9 secret writes and a guest zone (router only until VLANs). Per-device opt-in, create-only, cap 2 per device, expiry, kill switch. Spec in docs/plan-details.md.

Rules: bot tokens and chat IDs are secrets; chat connections outbound only.

## 6. Bandwidth and flow tracking (Section 13)

Design: [docs/bandwidth-design.md](docs/bandwidth-design.md); B2/B3 build plan: [docs/bandwidth-b2-b3.md](docs/bandwidth-b2-b3.md). Per AP/radio from interface counters; per Wi-Fi client from the client poll; per device via opt-in `nlbwmon`; flows from the connection table. 30-day hourly rollups, off by default, view-only.

Done: B0 probe on the main router (25.12.6): WAN must be read from the physical port, not pppoe-wan (finding only; code change is B2a); nlbwmon sees offloaded traffic. B1a interface counters, B1b per-client bytes, B1c Usage page; DSA CPU port (eth0) hidden, devices behind each wired port listed (bridge forwarding table, in memory; not run on a real AP yet). IPs shown next to devices on the Usage page (latest router leases/neighbours, in memory). Both Usage tables sort by any column, including down, up and total (#351).

Open:

- [ ] B0 on the 24.10 lab image (design exit criterion; still pending).
- [ ] B1b real-AP check (hostapd `bytes`).
- [x] B2a WAN total from the physical port (built; check on main router: hour total matches eth0 within 2%, still open).
- [x] B2b nlbwmon per-device totals incl. wired (backend: `GET /api/usage/devices`, migration 074; check on main router: wired PC and phone named, 1 GB download raises down, matched 90-100%, nlbwmon rx = download, still open).
- [x] B2c Usage page section "Top devices (Internet)" + matched % line + nlbwmon-missing note (UI; demo mode shows it).
- [ ] B3a live connections (admin, view-only, nothing stored); B3b UI card.

## 6b. UI redesign

Design: [docs/ui-v2/design-system.md](docs/ui-v2/design-system.md). Light default with dark toggle.

Done: U0 demo data, U1 tokens, U2 light theme and font, U3 UI kit, U4 shell, U5 Settings, U6 Home, U7 Devices, U8 Device page, U9 Firmware updates, U10 Wi-Fi rework, U11 Activity and People, U12 login and guest-network polish, U13 cleanup, phone and focus pass. UI control gate in PR Validation (`scripts/ui-control-gate.sh`): raw controls outside `components/ui` can only go down; after a cleanup run it with `--update` and commit the baseline.

Open:

- [ ] Commercial-license link in the sidebar needs a public copy of `COMMERCIAL.md`; it currently points at the private repository.
- [ ] UI review fixes (2026-11-13): 13 slices S1-S13 in [docs/reviews/ui-review-2026-11-13.md](docs/reviews/ui-review-2026-11-13.md). S2 contrast/keyboard ✓; S4 one date format ✓; S5 Wi-Fi page ✓; S15 control kit ✓ (two documented exceptions); S12 Addresses ✓, Wi-Fi ✓, Firmware ✓, Settings ✓, Map ✓ (S12 areas done; leftover raw controls in Dashboard, Usage, Users, NetworkPlan, GuestWifiQR); S6 ✓ (Device page), S7 ✓ (Device settings, backups), S8 ✓ (Firmware pages), S9 ✓ (Network pages), S10 ✓ (labels and plain words), S11 ✓ (address status, checks, activity, guest Wi-Fi, people, usage, map), S13 ✓ (shortcuts), S14 PR1 ✓ (ports split), PR2 ✓ (port cards), S1 ✓, S3 ✓; S12 (rest), S14 ✓ (ports redesign), S16 PR1 ✓ (map split), PR2 ✓ (map visuals), PR3 ✓ (map view layout), PR4 ✓ (pan and zoom), PR5 ✓ (map editor), PR6 ✓ (setup wizard), PR7 ✓ (calibrate dialog), PR8 ✓ (phone layout), S16a ✓ (map motion).

## 7. Central settings (Sections 9, 14)

Manage settings once for all devices. Build design for the remaining items: [docs/settings-design.md](docs/settings-design.md). Model in [docs/plan-details.md](docs/plan-details.md); shared-settings design in [docs/shared-settings-design.md](docs/shared-settings-design.md).

Built: read-only settings view (secrets redacted); batch writes for curated fields; C1 best-practice checks, C1b dismiss, C1c fixes, C1d and C1e undo, C1f mesh-on-AP guard; S1 fleet safe keys (timezone, zone, NTP); S2 drift with Adopt (device value becomes a device-scoped profile entry) and Revert (per-device preview using the normal apply path); S3 shared Wi-Fi keys (802.11w, country code, channel width, roaming helpers) keyed by SSID plus band, mapped to each device's own radio sections, with the reconnect tickbox. The dedicated R1 panel remains for package-aware previews and its history. Fleet preview can be limited to a chosen device set. S4 Wi-Fi passphrase writes: sealed preview/old values, generated-once passphrase, stale check, baseline snapshot, 60 s rollback, fresh read-back, confirm, wipe on every terminal state. W1: editable fields for every live network interface, with management-interface address changes behind the typed device name, a private/unicast/conflict probe, a verified reconnect at the new address before confirm, a pending move row and startup reconciliation (`devices.address` is updated only after the verified confirm). W2: dnsmasq and DHCP-pool fields from the live configuration, with DNS-service detection and DHCP-option validation; APs cannot allocate DHCP pools or enable their DHCP server, and pool ranges must stay inside the interface subnet. W3: per-network Wireless fields (SSID, encryption, hidden, isolation, network, WMM, DTIM, inactivity, roaming helpers) and per-radio country/channel width/transmit power from the live configuration. W4: one device Settings tab with Interfaces, DHCP and DNS, Wireless, System, Firewall and Raw UCI sub-pages. F1: fleet keys for the dnsmasq domain, upstream DNS servers and DHCP lease time, mapped to the live anonymous dnsmasq section. F2/F3: fleet-shared Wi-Fi SSID and sealed passphrase per SSID+band, preview/apply APs first with the disconnect tickbox, and keyed-hash passphrase drift with Revert. F4: Fleet settings shows which scope wins on each device and why. T: new device from template, built on demand from two live reads, with curated system, DHCP/DNS, interface (addresses excluded), radio and Wi-Fi values, a pinned pre-apply backup, one settings batch, and Wi-Fi passphrases through the sealed S4 path. A failed run always records a reason and a reason per item; the pre-apply backup of a failed or partial run stays pinned until an admin releases it from Copy history.

Open:

- [ ] Real-device checks for C1c-C1f and S1 (planned Sat 2026-11-07, not recorded as done).
- [ ] Rework the editor after the 2026-11-11 review (Nishant: "buggy and not useful"; first ask what he uses it for).
- [ ] **Review fixes (2026-11-11).** Findings in [docs/reviews/settings-editor-review-2026-11-11.md](docs/reviews/settings-editor-review-2026-11-11.md): 3 safety items first (confirm before reload, unvalidated free-text fields, stuck passphrase row), then fleet-run and passphrase fixes. Fix plan for the 3 safety items (4 PRs, not built): [docs/reviews/settings-editor-safety-fix-plan-2026-11-12.md](docs/reviews/settings-editor-safety-fix-plan-2026-11-12.md).
- [ ] **AX23/live-device verification (next agent).** The disposable lab essential suite passed on the W1 branch (43/43: enrollment, health, snapshots/drift, controlled change and rollback, DHCP reservations, settings batches, best-practice fix, roaming profile, bootstrap, monitoring). It does not cover re-addressing, fleet Wi-Fi or template copy. Start with `OPENMANAGE_LAB_SUITE=essential ./scripts/openwrt-lab-test.sh` (or `full`), then run this checklist on the AX23 and the main router. Record the device model, OpenWrt release, exact UI/command steps and the observed output or screenshot in the PR or a linked note; do not mark an item verified without device evidence.
  - **Setup.** Snapshot and back up both devices; record `uci export`, `ubus call system board` and the free IPs on the LAN. Enroll the AX23; keep a phone/AP client ready for passphrase tests; use an admin browser session.
  - **S1 safe keys.** Apply timezone, zone name and NTP fleet-wide. Expect AP-first/router-last order, one batch per device, live NTP sync, and drift in sync afterwards. Revert with a device-scoped entry and re-check drift.
  - **C1c-C1f.** On the AX23, apply a best-practice fix and undo it; confirm the old values are back with a fresh snapshot. Dismiss a check and confirm it stays dismissed.
  - **S4 passphrase.** Change one AP network's passphrase; reconnect the phone. Force a failed read-back and confirm the 60 s rollback restores the old passphrase. A second apply must return 409. Grep the DB dump and app log for the test passphrase and expect no hits.
  - **W1 management address.** Move the AX23 LAN address to a free IP on the same subnet. Expect the typed-name gate at preview and apply, the device answering at the new IP, `devices.address` updated, and `device.address_change` audited; history must not offer Undo. Try a public, occupied, network/broadcast or local-server address and expect a refusal. Force an unreachable target and expect the rollback timer to restore the old IP with the inventory unchanged. Restart the server after a successful confirm and confirm the startup reconciliation keeps the new address.
  - **W2 DHCP/DNS guards.** On the AX23 (access point, not the DHCP host), preview `dhcp.lan.start`/`limit` and expect a refusal; `ignore=0` and removing `ignore` must be refused; `ignore=1`, `leasetime` and DNS fields must apply. On the router, preview a pool that crosses the subnet or includes the router address and expect a refusal; apply a valid pool and verify a client lease. Change the dnsmasq domain/upstream DNS and verify clients resolve.
  - **W3/W4.** Change SSID, hidden/isolate, country and channel width on the AX23; verify a client reconnects and every Settings sub-page reads live values. Raw UCI and secrets stay read-only.
  - **F1 fleet keys.** Apply the dnsmasq domain, upstream DNS and lease time fleet-wide; verify the router applies them and clients get the new lease time. Undo from history and verify the old values return.
  - **F2/F3/F4 fleet Wi-Fi.** Save an SSID+band profile with a test passphrase. Preview must list APs before the router; apply with the disconnect tickbox; clients must reconnect and drift show in sync. Change one AP's passphrase on the device, expect drift, and use "Preview correction" to restore it. Save a scoped entry with a blank passphrase and confirm it reuses the sealed passphrase; a different passphrase must be refused. Confirm profiles, runs, drift and audit contain no passphrase, and that the scope view explains which entry wins.
  - **T template.** Reset or add a spare AP, enroll it, and copy the working AP's setup. Expect a pinned backup, DHCP forced off on the target, the source passphrase working, and system/DHCP/radio/Wi-Fi values matching. Untick items and confirm only the ticked ones change. A source with two networks on one band must be skipped with a reason. Confirm the plan/history/audit contain no passphrase, then restore the pinned backup (password required) and verify the AP returns to its pre-copy state.
  - **Cross-cutting.** During every apply expect one change per device (other writes get 409), a device reachable at a known address after every failure, and no passphrase, private key or secret in responses, audit details, history, logs or the DB dump.
- **Live run 2026-11-10** ([results](docs/ax23-live-run-2026-11-10.md)). Passed: S1, W2 DHCP guards, W3 guest isolate/hidden, S4 refusal on a key-file network. Still open: S4 and F2-F4 on an ordinary-passphrase SSID, W1 address move, template copy retry, mesh fix, reservations and DHCP auto-removal.
- [ ] Raw UCI writes (the read-only UCI view and per-device sub-pages are built in W4).
- [ ] Software page: search, install, remove packages as typed operations; core packages protected.
- [ ] Fleet previews that touch more than four Wi-Fi UCI sections (for example country plus roaming across 2.4/5/6 GHz and several SSIDs) need one device batch split into several changes; the batch engine still caps a change at four sections.

## 8. VLANs (Section 10)

Design done: [docs/vlan-design.md](docs/vlan-design.md) (#306). Additive only: new VLANs are added; the one change to `lan` is its device moving from `br-lan` to `br-lan.1` with the first VLAN on a bridge (same address; fixes the device's own address dying once filtering is on, cause found 2026-11-11). OpenManage never configures switches; it prints instructions for them. Guest first, then IoT. Firewall rules per preset (plain-words table, rules every new network gets, IoT pinholes, Cameras pinhole, Custom) are in the same doc under "Firewall rules per preset". Pick-and-choose firewall editor (users, network types, uses; ask before any block): [docs/vlan-firewall-editor.md](docs/vlan-firewall-editor.md), spec only.

Built: V1 discovery (Network page, `GET /api/network/topology`): live ports and link state, DSA/swconfig/bridge detection, existing VLANs and networks, a VLAN 1 management check, and which port each AP is behind (wired or wireless backhaul). Read-only, admin only, nothing stored. V2 plan (VLAN plan tab, `POST /api/network/vlan-plan`): presets (Guest, IoT, Cameras, Custom), VLAN id and subnet suggestion with IPAM and live-route clash checks, per-device UCI diff (VLAN 1 repair, tagged trunks, interface, DHCP pool, firewall zone and rules), blockers, and a generic per-AP switch checklist. Read-only; no switch is configured. A manual managed-switch inventory (name, address, port count and notes) is available on the Network page, and access points are grouped under a switch by their Wiring uplink name. V3 path test (Path test tab, `POST /api/network/vlan-path-tests/preview` and `.../{id}/run`): a temporary VLAN interface on the router and one wired AP, link-local ping across, then an explicit rollback (router 120 s, AP 90 s; the ping window stops 30 s before the router timer) and a fresh management check on both devices after the ping. A fresh device with no VLAN 1 gets it added untagged/PVID by the test itself, inside the same rolled-back apply, so V3 runs before V4. Previewed before it runs, one test at a time, never carries a real network, admin only. V4 router apply (`POST /api/network/vlan-applies/preview`, `.../{id}/apply`, `.../{id}/undo`): stores the router part of a plan, applies it with a baseline snapshot, 60 second rollback, fresh read-back and confirmation, and keeps the exact inverse for undo. Per-preset firewall rows are wired in (router locked to DNS/DHCP/NTP, IPv6 off, IoT Home Assistant and cameras NVR pinholes only when an address is given). Access points are not touched by V4. V5 AP apply (`POST /api/network/vlan-ap-applies/preview`, `.../{id}/apply`, `.../{id}/undo`): one AP at a time, using the same apply engine and 60 second rollback; tags the VLAN on the AP's trunk/uplink and adds the address-less interface. V5b Wi-Fi mapping (`POST /api/network/vlan-ssid-applies/preview`, `.../{id}/apply`, `.../{id}/undo`): adds a new SSID per radio to that interface, seals the passphrase at rest, shows a generated one once, and requires a client-reconnect acknowledgement. Moving an existing SSID stays with V7. User-run services: the plan accepts optional DNS, NTP and DHCP server lists (`address` or `address:port`), so split resolvers on one machine and non-53 ports are reachable; the router stays the default, a non-53 DNS port needs client configuration or a later dnsmasq forward, and an external DHCP server outside the subnet shows a relay warning.

Open:

- [x] V3 path test: tagged test device, router 120 s / AP 90 s rollback (#360, updated).
- [x] Firewall rules per preset: written in docs/vlan-design.md and wired into V4 (locked router rows, IPv4-only, Home Assistant and NVR pinholes, Custom asks).
- [x] V4 router apply: `bridge-vlan`, interface, DHCP, firewall (per-preset rules incl. IPv4-only and pinholes). The optional router SSID stays with V5.
- [ ] Pick-and-choose firewall editor: build after V4 (spec in docs/vlan-firewall-editor.md): uses checklist, Ask before any block, locked rows, advanced rule view; no whole-LAN or router-admin access.
- [x] V5a AP apply: tagged uplink and address-less interface, one AP at a time via the same apply/undo engine (#364).
- [x] V5b SSID mapping: a new SSID per AP radio mapped to the VLAN interface, passphrase sealed at rest and shown once when generated; one AP at a time, with client-reconnect acknowledgement. Existing-SSID moves stay with V7.
- [x] User-run DNS/NTP/DHCP servers: optional lists of `address` or `address:port`, including several resolvers on one machine and non-53 ports; router stays the default; external DHCP outside the subnet warns about a relay.
- [ ] V6 access ports (opt-in).
- [ ] V7 move an existing SSID to a VLAN (opt-in).
- [ ] V8 swconfig support (after a swconfig lab device).
- [ ] V9 IoT extras: opt-in mDNS reflector (Home Assistant pinholes are built in V4).
- [ ] V10 AP-local guest zone for wireless-backhaul APs.
- [ ] V11 batman-adv mesh carrying VLANs (advanced, opt-in).
- [ ] **Fix first: VLAN apply cuts the device's own address.** `bridge-vlan` with `lan` left on bare `br-lan` kills the address once filtering is on (cause of the 2026-11-10 path-test failures, reproduced 2026-11-11). Move `lan` to `br-lan.1` with the first VLAN in V3/V4/V5a. Cause, switch step order and lab: [docs/vlan-switch-setup.md](docs/vlan-switch-setup.md), `scripts/vlan-switch-lab.sh`.

### AX23 core live test (ready from our side)

Run in this order on the AX23 AP and the main router; record the date, OpenWrt versions and each result here. Stop on the first unexpected result and undo from the page before continuing.

1. **Preconditions.** AX23 on 25.12.6, main router (NanoPi R5S) enrolled, upstream managed switch 192.168.1.2 reachable by hand, device roles set (router / access point), `OPENMANAGE_ENCRYPTION_KEY` configured, and the AX23 wired to the router. Keep a phone on the existing main SSID and an SSH console open on the router.
2. **Discovery (V1).** Network → Topology: confirm the AX23 ports and link state, DSA switch, VLAN 1 untagged/PVID on every port, the router port the AX23 is behind, and no wireless-backhaul warning. Confirm nothing was written.
3. **Plan Guest (V2).** VLAN plan → Guest, suggested id 20 and `192.168.20.0/24`. Confirm the router and AX23 diffs contain only the new VLAN/interface/DHCP/firewall rows and no change to `lan`. Add your DNS servers as `address` / `address:port` and confirm each gets a pinhole; no whole-LAN rule. Read the switch checklist.
4. **Switch check.** On 192.168.1.2, set VLAN 20 tagged on the router port and the AX23 port, VLAN 1 untagged on both. Save the switch config. Do not remove VLAN 1 or change the management port.
5. **Path test (V3).** Runs before V4. Fresh devices need no VLAN 1 beforehand: the test adds it temporarily and rolls it back. VLAN 20 → preview → run. Expect `passed` and cleanup `verified`; `uci show network | grep omvtest` on both devices must return nothing. A failure must leave no temporary sections.
6. **Router apply (V4).** Apply the router side. Verify `br-lan.20`, the guest interface/address, the DHCP pool, the guest firewall zone/forwardings and the DNS/NTP rules. Existing LAN clients, management and main SSID must stay up. Undo from history, verify the old config is back, then apply again for the next step.
7. **AP apply (V5a).** Apply the AX23 side. Verify the VLAN 20 tag on the uplink, `br-lan.20` and the address-less `guest` interface. Undo once, verify it is gone, and apply again.
8. **SSID (V5b).** Wi-Fi for this AP → SSID `Guest Test`, leave the passphrase blank to generate one and save it. Apply, join from a phone: it must get a `192.168.20.x` address, reach the internet, and fail to open `192.168.1.1`, OpenManage, or other LAN hosts. Confirm the generated passphrase works. Remove the SSID from the page and confirm the phone reconnects to the main SSID.
9. **Failure drill.** On the switch, change the AX23 port back to VLAN 1 only and run the path test again: expect `failed` with cleanup, not a stuck temporary VLAN. Restore the switch ports.
10. **Cleanup.** Undo AP, SSID and router changes in that order; confirm the router and AX23 have no VLAN 20 sections, the phone is back on the main SSID, and no sealed passphrase remains in `vlan_ssid_runs`.

**Live run 2026-11-10 ([results](docs/ax23-live-run-2026-11-10.md)).** Steps 1-3 passed. Step 5 (path test) failed twice with "no traffic over VLAN 20" through switch 192.168.1.2 and AP3. A lab reproduction with the exact V3 payloads now passes through a VLAN-transparent bridge and a correctly tagged managed bridge, and fails exactly the same way through an access-only port; equal 60 s rollback timers were also shown to produce a false failure when the AP apply is slow (fixed: router 120 s, AP 90 s, management check). The remaining live cause is the switch or AP3 dropping tagged VLAN 20. The switch is an SST-WTG4E2S (Access/Trunk/Hybrid): use Hybrid with VLAN 1 untagged/PVID and VLAN 20 tagged, not a Trunk mode that tags VLAN 1. A Trunk setting on switch ports 1 and 3 cut off the management PC; do not repeat it. Retry with the switch in Hybrid mode, or a direct router-to-AX23 cable on a router port in `lan`. Steps 4 and 6-10 not run; V4/V5 are untested on hardware.

Not part of this run: V6 access ports, V7 existing-SSID move, the advanced firewall editor, V8 swconfig, V9 mDNS, V10 AP-local guest and V11 mesh. The extra DNS split policy (dnsmasq `server=/domain/ip#port`) is also later.

Later: per-passphrase VLAN (`wpa_psk_file` with `vlanid`); RADIUS dynamic VLAN (pillar 10).

## 9. Mobile UI (Section 16)

After VLANs. Same app, phone-first: bottom navigation, card rows, touch targets of at least 44 px. Optional installable PWA must never cache authenticated responses or secrets. Test on a real phone over HTTPS.

## 10. RADIUS (Section 7, optional add-on)

Built into the Go app, off unless `OPENMANAGE_RADIUS_LISTEN` is set. Design: [docs/radius-design.md](docs/radius-design.md). Parked until pillar 8.

- [x] PAP listener, encrypted per-AP secrets, EAP-TTLS/PAP, Apple profile.
- [ ] iPhone test; Android and Windows untested.
- [ ] MAC authentication.
- [ ] Push AP RADIUS settings via the Section 3 workflow.
- [ ] Dynamic VLAN per user (after pillar 8).

## 11. Guided network care (Section 17)

Make the app own the expertise for non-experts: one attention feed, one "Make my Wi-Fi better" action with trial-and-keep, per-room coverage advice, a guest-network wizard, client verdicts, symptom runbooks and a simple mode. Every automatic action is opt-in, bounded, audited and reversible; never SSID/passphrase/VLAN/firewall/management/firmware. Design, data model and PR order: [docs/updateplan.md](docs/updateplan.md). Build steps for coding agents (slices, decisions D1-D7 open): [docs/updateplan-build.md](docs/updateplan-build.md). G1 backend built (#437); next S1a advisor source, S1b Home card.

## 12. Unified network state (Section 18)

One canonical, regularly refreshed snapshot that every page reads, instead of each page fetching and re-deriving its own version of devices, clients, usage, wiring and rooms. Wrong counts and contradictory advice come from pages disagreeing about the same fact; one snapshot removes that class of bug.

Design: `GET /api/network-state` returns `{generated_at, devices, clients}` to every signed-in role (admin, operator, readonly). It is composed read-only from the canonical tables — `devices`, and `wifi_client_state` + `wifi_clients` (the store the scheduled client poll already refreshes) — and cached in memory for 10 seconds so several pages mounting at once do not stampede PostgreSQL. The cache holds only the newest snapshot; a restart simply rebuilds it. Nothing in the snapshot writes, mutates or carries secrets.

Frontend: `NetworkStateProvider` + `useNetworkState()` poll the snapshot every 30 seconds and refresh on window focus. Pages read the snapshot; they do not call per-entity endpoints for a fact the snapshot already answers.

Slices, each additive and shippable on its own:

- [x] N1 backend snapshot (devices + canonical Wi-Fi clients), role-gated, 10 s cache; `loadDevices` and `loadWifiClients` extracted so the snapshot and the old endpoints share one loader.
- [x] N2 frontend provider and the first consumer: the Wi-Fi clients card reads the snapshot instead of its own `/api/wifi-clients` fetch.
- [ ] N3 usage: interfaces with their connected clients join the snapshot; Usage stops deriving its own view.
- [ ] N4 wiring and rooms: ports, uplinks and room presence read the snapshot.
- [ ] N5 shell: the provider mounts once in the authenticated shell, the dashboard device list reads `devices` from it, and mutations call `refresh()` and invalidate the cache.
- [ ] N6 retire fetch paths with no remaining caller and keep the demo data in step.

Rules:

- One canonical store per entity; the snapshot composes, it never becomes a second source.
- Freshness is explicit: each freshness rule (for example `connected` within two client poll intervals) lives in the shared loader, not in a page.
- Read-only and role-gated; no secrets, private keys, passphrases or backup contents in the snapshot.
- Polling, not a socket: one extra request per 30 seconds behind a 10 second cache is cheaper than a second runtime service (see Goal → Lightweight).
- A page may keep its own endpoint for a distinct question (history, a preview, a drill-down); it must not re-derive a fact the snapshot already answers.

## Deferred

- PostgreSQL 18 optional, not scheduled (Dependabot #206).

## Delivery rules

1. Feature branch and PR for every logical change; never commit to main.
2. Small, single-purpose, reversible PRs. Migrations additive where possible, with rollback and data-loss notes.
3. CI validates frontend build, `go test ./...`, Docker build, security checks (see docs/static-analysis.md). Report the actual run URL and result. Failed or cancelled check: fix the cause, never just re-run (2026-11-14: shared `~/go/bin` on runners broke govulncheck install and fail-fast showed it as cancelled; tools now install to per-job GOBIN).
4. Before handover, run every step that can be simulated in the lab.
5. Update this file when scope, order or status changes.
