# OpenManage plan

The one plan: summary, what is done, what is planned and not built, and the tests still to run. Section numbers (`Section 11`) are stable references used by code comments; they do not set the order. Detail and design per topic is in `docs/` (map at the end). Done history lives in merged PRs.

## 1. Summary

One interface for a home or small network with several OpenWrt devices. It must beat opening LuCI on each device:

- **See everything in one place:** health, clients, addresses, firmware, settings.
- **Change many devices safely:** one preview, one confirmation, per-device rollback and undo.
- **Manage without LuCI:** interfaces, DHCP, DNS and Wireless. Same flow for one device or a chosen set.
- **Improve the network:** suggest changes from real data; the user approves each one.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No device agent, Redis or extra service without a measured need. Device packages are optional, installed only on request.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules (limited, audited, undoable).
- **Never break connectivity without opt-in.** SSIDs and passphrases never change, and clients are never forced to rejoin, without explicit opt-in.
- **Typed operations only.** The browser never sends shell commands.
- **Built features stay.** No built feature is removed; its UI place may move.

Production: Docker Compose in a Proxmox LXC. WSL2 and the OpenWrt lab are test environments.

User flow: add devices and back them up (1); keep them current with a backup and typed confirmation per flash (2); know every address and fix clashes before drop-outs (3); fix Wi-Fi quality (4); let guests in by QR (5); see who uses what (6); manage settings once for all devices (7); separate guest and IoT with VLANs (8); optional per-person Wi-Fi sign-in (10).

Dependencies that shape the order:

- **Secret writes.** Changing a passphrase needs an encrypted change path (Section 9). Guest E4 and fleet Wi-Fi profiles depend on it.
- **Non-UCI files.** E3's temporary guest keys live in a `wpa_psk_file`, which `uci apply` rollback does not cover; it uses a typed file operation with its own backup, read-back and restore.
- **Guest isolation.** On an AP a guest SSID is bridged to the LAN unless a VLAN carries it to its own firewall zone on the router. E4 is therefore router only until VLANs exist.
- **One Wi-Fi profile mechanism.** The roaming profile (R1) is absorbed into pillar 7.
- **Data needs opt-in polling.** Per-client bandwidth and roaming suggestions reuse the client-tracking poll.

### Status by pillar

| # | Pillar | Sections | Status | Next |
|---|---|---|---|---|
| 1 | Device management | 0-4, 6 | Built | Real-device check; security follow-ups |
| 2 | Firmware updates | 5 | Built; AX23 flash and UI restore drill passed | Nothing planned (fleet flashing stays off) |
| 3 | IP addresses (IPAM) | 11 | I1-I5 built; fix cards, name guess built | Real-router check (P9); v2 Part 0 P1-P10, then A/B/C slices |
| 4 | Wi-Fi roaming and floor plan | 8, 12 | R1-R9 built | Real-AP checks; R1b apk swap on a lab device |
| 5 | Guest Wi-Fi | 15 | E1-E3d built | Real Telegram test, hostapd reload test, then E4 |
| 6 | Bandwidth and flow | 13 | B0-B2 built | Main-router checks; B0 on 24.10; B3 |
| 6b | UI redesign | all | U0-U13 and review slices built | Real-device UI check; leftover raw controls; public COMMERCIAL.md |
| 7 | Central settings | 9, 14 | Viewer, batch writes, C1, S1-S4, W1-W4, F1-F4, T built | Lab checks; editor rework and safety fixes; Software page |
| 8 | VLANs | 10 | V1-V5b + user-run servers built | AX23 core live test; V6-V11, firewall editor |
| 9 | Mobile UI | 16 | Not started | After VLANs |
| 10 | RADIUS (optional) | 7 | Built at lab stage, parked | Nothing until pillar 8 |
| 11 | Guided network care | 17 | G1 backend, Home card, advisor source, simple mode built | S8c, S8d, G2-G7 |
| 12 | Unified network state | 18 | N1, N2 built | N3-N6 |

Shared change workflow (Section 3), used by every device write:

- Preview with a diff; refuse if the device config changed since the preview or another apply is pending.
- Pre-change backup or baseline snapshot.
- Apply via rpcd `uci apply` with a 60 s rollback armed; read back over a fresh SSH connection, then `uci confirm`; otherwise roll back.
- Changes that can drop clients (wireless, network, firewall, management access) need an explicit opt-in tickbox. SSID and encryption fields stay locked until unlocked.
- Multi-device changes go device by device, at most two at a time, stop at first failure; each device keeps its own rollback and undo.
- Every step audited. Secrets never logged.

## 2. Done

Per pillar. Long built-feature descriptions live in the topic docs (linked).

- **1. Device management (0-4, 6).** Hardening, enrollment (pinned host key), typed operations and health, encrypted config snapshots with drift detection, encrypted backups, opt-in monitoring, roles, alert webhooks (ntfy/Gotify), device health detail, named maintenance operations, Activity window, HTTPS default. Security review fixes S1-S14, C1, C4 merged 2026-11-13 (#445-#452, #455; S11 and S12 partly): [docs/reviews.md](docs/reviews.md).
- **2. Firmware (5).** Inventory, upgrade plan and package diff, single-device prepare and flash, built-image check, package sources, desired package sets, staged rollout with resume and recovery guidance; stock-image extras (LuCI and its theme) requested so they survive a flash. Downgrades: single-device only, warn + tick; rollouts refuse. Hardware: AX23 25.12.5 to 25.12.6 (2026-11-05), 25.x apk test, VM flash (#149), UI restore drill passed on the AX23 2026-11-10. Design: [docs/firmware.md](docs/firmware.md).
- **3. IPAM (11).** I1 subnets and address list, I2/I2b conflicts, I3 reservations via the Section 3 workflow, I3b opt-in conflict rule, I4 labels, I5 Ask/Auto modes and role suggestion, "Check my DHCP" cleanup, DHCP pool suggestion, opt-in stale-reservation removal with undo, server-planned guided "Fix…" cards per conflict (#516), full MAC for admins in the reservation form, "Add name" with a device guess and name suggestion for unnamed reservations (#517), five tabs (#353). Detail: [docs/addresses.md](docs/addresses.md).
- **4. Wi-Fi and floor plan (8, 12).** Floor plan, opt-in client tracking, roaming history, roaming check, R1 profile, R1b wpad upgrade (opkg), R2/R3 signal, R4 room time and HA counts, R5 advisor with "Apply all suggestions" (one preview, APs before router, stop at first failure), R6 room calibration, R7 HA placement hints, R8 learned roaming, R9 auto channel; Map split into three tabs (#352). R1b apk (25.12+) swap: #469 merged, #470 draft. Docs: [docs/wifi.md](docs/wifi.md), [docs/firmware.md](docs/firmware.md).
- **5. Guest Wi-Fi (15).** E1 QR for an existing guest network, E2 send to Telegram/Discord, E3a file op, E3b preview, E3c temporary keys behind `OPENMANAGE_GUEST_PASS_KEYS` (AX23 lab gate passed 2026-11-08; list/remove UI #411), E3d opt-in Telegram bot. [docs/guest-wifi.md](docs/guest-wifi.md).
- **6. Bandwidth (13).** B0 probe on the main router (WAN read from physical port; nlbwmon sees offloaded traffic), B1a-B1c counters, per-client bytes and Usage page, B2a WAN total, B2b nlbwmon per-device totals (`GET /api/usage/devices`), B2c "Top devices (Internet)". [docs/bandwidth.md](docs/bandwidth.md).
- **6b. UI redesign.** U0-U13 (light default, dark toggle, kit, shell, all pages, phone and focus pass), UI control gate in PR validation (`scripts/ui-control-gate.sh`), UI review slices S1-S16a all merged. [docs/ui.md](docs/ui.md).
- **7. Central settings (9, 14).** Read-only view, batch writes, C1 checks with fixes and undo, S1 fleet safe keys, S2 drift Adopt/Revert, S3 shared Wi-Fi keys, S4 passphrase writes, W1-W4 device Settings tab (interfaces, DHCP/DNS, Wireless, System, Firewall, Raw UCI view), F1-F4 fleet dnsmasq and Wi-Fi, T new device from template. [docs/settings.md](docs/settings.md).
- **8. VLANs (10).** V1 discovery, V2 plan, V3 path test, V4 router apply, V5a AP apply, V5b SSID mapping, user-run DNS/NTP/DHCP servers, per-preset firewall rows; `lan` moves to `br-lan.1` with the first VLAN (fix for the device's own address dying, cause found 2026-11-11). OpenManage never configures switches. [docs/vlans.md](docs/vlans.md).
- **10. RADIUS.** PAP listener, encrypted per-AP secrets, EAP-TTLS/PAP, Apple profile. [docs/radius.md](docs/radius.md).
- **11. Guided care (17).** G1 attention backend, Home card, advisor source, S8a UI preference API, S8b simple mode. [docs/guided-care.md](docs/guided-care.md).
- **12. Unified network state (18).** `GET /api/network-state` snapshot (devices + canonical Wi-Fi clients, 10 s cache, all roles) and `NetworkStateProvider`; Wi-Fi clients card is the first consumer (N1, N2, #533). Rules: one canonical store per entity, freshness in the shared loader, read-only and secret-free, polling not sockets. Rationale: [docs/development.md](docs/development.md).

## 3. Planned, not built

**1. Device management**
- Security follow-ups: C2 status-list DB test; C3 job-runner refactor before Pillar 11 apply paths; S11 RSA/ECDSA host keys and "cannot be restored" flag; S12 remove key after failed bootstrap; S13 key rotation doc (before first paid release); audit retention choice; password re-check on enroll and reboot.
- Later: SSH key rotation and revocation; `OPENMANAGE_ENCRYPTION_KEY` rotation.

**2. Firmware.** Later: self-hosted ASU mode. Hardware qualification record (docs/firmware.md §6c) deliberately not recorded; fleet flashing stays off. Hardware recovery by hand (failsafe, TFTP) is not part of OpenManage.

**3. IPAM**
- Manual undo of a manually applied DHCP pool change (until then the previous `start`/`limit` is re-applied by hand).
- v2 Part 0 improvements P1-P10 (order P9, P2, P1, P3, P5, P6, P7, P4, P8, P10), then slices A1-A5, B1-B5, C1-C3 (new-device alert, one name everywhere, free probe, history, scan, rogue DHCP, per-device options, wake): [docs/addresses.md](docs/addresses.md).
- Larger MAC-maker table for device guesses (v2).
- Rules: writes are user-started or opt-in rules; reservations only to an enrolled OpenWrt DHCP server for its subnets; MAC reveal admin-only and audited. Non-goals: IPv6 planning, WAN addresses, OpenManage as DHCP server, writes to external DNS.

**4. Wi-Fi and floor plan**
- R1b apk: swap needs a lab device with a basic wpad build (#470 draft; probe notes in docs/firmware.md).
- "Fix automatically" button for roaming (#341).
- Not built: Zigbee presence hints (R7); usteer threshold changes.
- Rules: usteer and wpad installs are explicit per-device operations; no AP-side signal kicks; MACs keyed-hashed and masked; client data off by default, kept 30 days.

**5. Guest Wi-Fi**
- E4: bot command creates a guest network. Needs Section 9 secret writes and a guest zone (router only until VLANs). Per-device opt-in, create-only, cap 2 per device, expiry (4 h unused, 24 h max), kill switch. Spec: [docs/guest-wifi.md](docs/guest-wifi.md).
- E3c create stays API/bot only; list and remove UI is hidden while the flag is off.
- Guest passphrase lost on flash (firmware review item 10) blocks E3c/E3d use after a flash: [docs/reviews.md](docs/reviews.md).
- Rules: bot tokens and chat IDs are secrets; chat connections outbound only.

**6. Bandwidth**
- B3a live connections (admin, view-only, nothing stored); B3b UI card. Plan: [docs/bandwidth.md](docs/bandwidth.md).

**6b. UI**
- Public copy of `COMMERCIAL.md` for the sidebar link (currently the private repository).
- Leftover raw controls in Dashboard, Usage, Users, NetworkPlan, GuestWifiQR.
- Later: move People into Settings as a tab (with the phone UI work).

**7. Central settings**
- Rework the settings editor after the 2026-11-11 review (Nishant: "buggy and not useful"; first ask what he uses it for). Review fixes: 3 safety items first (confirm before reload, unvalidated free-text fields, stuck passphrase row), then fleet-run and passphrase fixes; safety fix plan has 4 PRs (A-D), not built; editor refuses DFS for now: [docs/reviews.md](docs/reviews.md).
- Raw UCI writes (read-only view is built).
- Software page: search, install, remove packages as typed operations; core packages protected.
- Fleet previews that touch more than four Wi-Fi UCI sections need one device batch split into several changes (batch engine caps a change at four sections).

**8. VLANs**
- Pick-and-choose firewall editor (spec in [docs/vlans.md](docs/vlans.md)): uses checklist, Ask before any block, locked rows, advanced rule view.
- V6 access ports (opt-in); V7 move an existing SSID to a VLAN (opt-in); V8 swconfig support (needs a swconfig lab device); V9 IoT extras (opt-in mDNS reflector); V10 AP-local guest zone for wireless-backhaul APs; V11 batman-adv mesh carrying VLANs (advanced, opt-in).
- Later: per-passphrase VLAN (`wpa_psk_file` with `vlanid`); RADIUS dynamic VLAN; dnsmasq DNS split policy.
- Never suggest switch changes without a tested recipe.

**9. Mobile UI (16).** After VLANs. Same app, phone-first: bottom navigation, card rows, touch targets of at least 44 px. Optional installable PWA must never cache authenticated responses or secrets.

**10. RADIUS.** MAC authentication; push AP RADIUS settings via the Section 3 workflow; dynamic VLAN per user (after pillar 8). Parked until pillar 8.

**11. Guided care.** S1a advisor source and S1b Home card are built; next S8c first-run default, S8d outcome wording, G2 optimize, G3 trials, G5 coverage, G6 guest wizard, G7 client verdict. Decisions D1-D7 open: [docs/guided-care.md](docs/guided-care.md).

**12. Unified network state.** N3 usage (interfaces with their clients join the snapshot); N4 wiring and rooms; N5 shell (provider mounts once, dashboard device list reads it, mutations call `refresh()` and invalidate the cache); N6 retire fetch paths with no remaining caller.

**Idea pool (do not add yet).** Dual WAN, guest network page, traffic monitor, extend Wi-Fi, USB storage, VPN, port forwarding, SQM cake on WAN, per-device speed cap (nft policer). PostgreSQL 18 optional, not scheduled (Dependabot #206); production stays on 17.

## 4. Tests remaining

Rule: do not mark an item verified without device evidence (device model, OpenWrt release, exact steps, observed output or screenshot, recorded in the PR or a note). Run every simulatable step in the lab first. Ask before any device or backup write.

### 4.1 Environment and deploy

- [ ] Deploy to production: VLAN (#417), security fixes, #482 calibration, UI slices.
- [ ] Run **Publish image** by hand once and `cosign verify` (S6). Make the GHCR image public.
- [ ] C2 status-list DB test.
- [ ] Test lab (#430): spare OpenWrt router WAN into the main LAN, lab LAN 192.168.2.0/24, spare switch + AX23 behind it ([docs/development.md](docs/development.md)). Then run the AX23 full-run plan (project Library: `tests/ax23-full-run-plan.md`).
- [ ] AX23 leftovers (from project notes): health detail lacks /tmp and services; remove SSID OM-Guest-Test; release pinned backup d7ee746f; delete the temporary admin user.

### 4.2 Device management

- [ ] Real-device check: health detail and named maintenance operations.

### 4.3 IPAM (P9, do before any new writer A2, B3, C2)

- [ ] Real-router check of I3, I3b, I5 Auto and the stale-reservation rule: lab router first, then the main router with Nishant at the desk. Writers are only proven on fake routers.
- [ ] Guided "Fix…" cards (#516): each conflict kind goes option -> preview -> result on a real router (several MACs on one address, reserved address used by another device, duplicate entries, one name on two addresses).
- [ ] "Add name" and device guess (#517): rename of a no-name reservation previews and applies on a real router.
- [ ] "Check my DHCP" cleanup and DHCP pool suggestion.

### 4.4 Wi-Fi

- [ ] Real-AP validation of R1-R9: hostapd `get_clients`, usteer, a real roam, R4 with real Home Assistant.
- [ ] R9: observe one applied change with the 60 s rollback and clients rejoining, then a revert (2026-11-08 AX23 run: planner correct, nothing applied).
- [ ] R5 "Apply all suggestions" on real APs.
- [ ] R1b apk swap (#470): needs a lab router with a basic (non-full) wpad on apk (25.12+); unknowns: `--pkgname-spec` output names, apk's world rewrite for `!name`, `apk fetch` verification. Run swap, failure and rollback cases on hardware.

### 4.5 Guest Wi-Fi

- [ ] hostapd `reload_wpa_psk` test on a real device (E3c/E3d gate).
- [ ] Real Telegram bot test (needs Nishant's bot token and chat ID).
- [ ] Verify the guest passphrase survives a flash (review item 10).

### 4.6 Bandwidth

- [ ] B0 on the 24.10 lab image (design exit criterion).
- [ ] B1b real-AP check (hostapd `bytes`); bridge forwarding table on a real AP.
- [ ] B2a on the main router: hour total matches eth0 within 2%.
- [ ] B2b on the main router: wired PC and phone named, a 1 GB download raises down, matched 90-100%, nlbwmon rx = download.

### 4.7 UI

- [ ] Real-device UI check (desktop and phone) after deploy; axe not yet run.

### 4.8 Central settings

Start with `OPENMANAGE_LAB_SUITE=essential ./scripts/openwrt-lab-test.sh` (or `full`; 43/43 passed on the W1 branch, but it does not cover re-addressing, fleet Wi-Fi or template copy), then this checklist on the AX23 and the main router. Live run 2026-11-10 ([results](docs/reviews.md)) passed S1, W2 DHCP guards, W3 guest isolate/hidden and S4 refusal on a key-file network; still open: S4 and F2-F4 on an ordinary-passphrase SSID, W1 address move, template copy retry, mesh fix, reservations and DHCP auto-removal.

- [ ] **Setup.** Snapshot and back up both devices; record `uci export`, `ubus call system board` and free LAN IPs. Enroll the AX23; keep a phone/AP client ready; admin browser session.
- [ ] **S1 safe keys.** Apply timezone, zone name and NTP fleet-wide. Expect AP-first/router-last order, one batch per device, live NTP sync, drift in sync afterwards. Revert with a device-scoped entry and re-check drift.
- [ ] **C1c-C1f.** Apply a best-practice fix on the AX23 and undo it; old values return with a fresh snapshot. Dismiss a check and confirm it stays dismissed.
- [ ] **S4 passphrase.** Change one AP network's passphrase; reconnect the phone. Force a failed read-back and confirm the 60 s rollback restores it. A second apply must return 409. Grep the DB dump and app log for the test passphrase: no hits.
- [ ] **W1 management address.** Move the AX23 LAN address to a free IP on the same subnet. Expect the typed-name gate at preview and apply, the device answering at the new IP, `devices.address` updated, `device.address_change` audited, no Undo in history. Public, occupied, network/broadcast or local-server address must be refused. Force an unreachable target: rollback restores the old IP, inventory unchanged. Restart the server after a successful confirm: reconciliation keeps the new address.
- [ ] **W2 DHCP/DNS guards.** On the AX23 (AP, not DHCP host): `dhcp.lan.start`/`limit` preview refused; `ignore=0` and removing `ignore` refused; `ignore=1`, `leasetime` and DNS fields apply. On the router: a pool crossing the subnet or including the router address refused; a valid pool applies and a client gets a lease. Change dnsmasq domain/upstream DNS and verify clients resolve.
- [ ] **W3/W4.** Change SSID, hidden/isolate, country and channel width on the AX23; a client reconnects; every Settings sub-page reads live values. Raw UCI and secrets stay read-only.
- [ ] **F1 fleet keys.** Apply dnsmasq domain, upstream DNS and lease time fleet-wide; router applies them; clients get the new lease time. Undo from history restores the old values.
- [ ] **F2/F3/F4 fleet Wi-Fi.** Save an SSID+band profile with a test passphrase. Preview lists APs before the router; apply with the disconnect tickbox; clients reconnect; drift in sync. Change one AP's passphrase on the device, expect drift, "Preview correction" restores it. A scoped entry with a blank passphrase reuses the sealed one; a different passphrase is refused. Profiles, runs, drift and audit contain no passphrase; the scope view explains which entry wins.
- [ ] **T template.** Reset or add a spare AP, enroll it, copy the working AP's setup. Expect a pinned backup, DHCP forced off on the target, the source passphrase working, values matching. Untick items: only ticked change. A source with two networks on one band is skipped with a reason. Plan/history/audit contain no passphrase; restoring the pinned backup (password required) returns the AP to its pre-copy state.
- [ ] **Cross-cutting.** During every apply: one change per device (other writes get 409), a device reachable at a known address after every failure, no passphrase, private key or secret in responses, audit details, history, logs or the DB dump.
- [ ] Software page and raw UCI writes, once built.

### 4.9 VLANs: AX23 core live test (our side ready)

Order on the AX23 AP and the main router; stop at the first unexpected result and undo from the page. Record date, OpenWrt versions and each result.

- [ ] 1. **Preconditions.** AX23 on 25.12.6, main router (NanoPi R5S) enrolled, upstream switch 192.168.1.2 reachable by hand, roles set, `OPENMANAGE_ENCRYPTION_KEY` configured, AX23 wired to the router. Phone on the main SSID, SSH console open on the router.
- [ ] 2. **Discovery (V1).** Network -> Topology: AX23 ports and link state, DSA switch, VLAN 1 untagged/PVID, the router port the AX23 is behind, no wireless-backhaul warning. Nothing written.
- [ ] 3. **Plan Guest (V2).** Suggested id 20 and `192.168.20.0/24`. Router and AX23 diffs only add VLAN/interface/DHCP/firewall rows, no change to `lan`. Add DNS servers as `address` / `address:port`: each gets a pinhole, no whole-LAN rule. Read the switch checklist.
- [ ] 4. **Switch check.** On 192.168.1.2 set VLAN 20 tagged on the router and AX23 ports, VLAN 1 untagged on both; save. Do not remove VLAN 1 or change the management port. The switch is an SST-WTG4E2S: use Hybrid (VLAN 1 untagged/PVID, VLAN 20 tagged), never a Trunk mode that tags VLAN 1 (it cut off the management PC). Retry with Hybrid or a direct router-to-AX23 cable.
- [ ] 5. **Path test (V3).** Preview then run: `passed`, cleanup `verified`, `uci show network | grep omvtest` empty on both. A failure leaves no temporary sections. (2026-11-10: failed twice with "no traffic over VLAN 20" through the switch and AP3; lab reproduction passes except through an access-only port; timers fixed to router 120 s, AP 90 s.)
- [ ] 6. **Router apply (V4).** `br-lan.20`, guest interface/address, DHCP pool, firewall zone/forwardings, DNS/NTP rules; LAN clients, management and main SSID stay up. Undo, verify old config, apply again.
- [ ] 7. **AP apply (V5a).** VLAN 20 tag on the uplink, `br-lan.20`, address-less `guest` interface. Undo once, apply again.
- [ ] 8. **SSID (V5b).** SSID `Guest Test`, blank passphrase generates one. A phone gets `192.168.20.x`, reaches the internet, cannot reach `192.168.1.1`, OpenManage or other LAN hosts. Remove the SSID; the phone returns to the main SSID.
- [ ] 9. **Failure drill.** Set the AX23 switch port back to VLAN 1 only and run the path test: `failed` with cleanup, no stuck temporary VLAN. Restore the switch ports.
- [ ] 10. **Cleanup.** Undo AP, SSID and router in that order; no VLAN 20 sections remain, phone on the main SSID, no sealed passphrase left in `vlan_ssid_runs`.
- [ ] Switch sequence recipe (#416) needs Nishant's merge OK before any switch advice.

### 4.10 Other

- [ ] RADIUS: iPhone test; Android and Windows untested ([docs/radius.md](docs/radius.md)).
- [ ] Firmware: nothing open; flashing stays user-started with the device name typed.

## 5. Delivery rules

Short list; the full rules, CI checks and completion report are in [AGENTS.md](AGENTS.md).

1. Feature branch and PR for every logical change; never commit to main. Branch names by function.
2. Small, single-purpose, reversible PRs. Migrations additive, with rollback and data-loss notes.
3. CI must be green on the exact head before merge; fix failed or cancelled checks at the cause, never just re-run. Report the actual run URL.
4. Before handover, run every step that can be simulated in the lab.
5. Update this file when scope, order or status changes.

## Docs map

- [README.md](README.md) what it is and how to install. [AGENTS.md](AGENTS.md) rules for agents and contributors (includes the code quality standard). [LICENSE](LICENSE), [COMMERCIAL.md](COMMERCIAL.md).
- [docs/operations.md](docs/operations.md) home setup, backup and recovery, HTTPS, monitoring, demo. [docs/development.md](docs/development.md) architecture, CI runners, static analysis, test lab, unified-state rationale. [docs/api.md](docs/api.md) every HTTP route.
- Topic designs: [firmware](docs/firmware.md), [addresses](docs/addresses.md), [wifi](docs/wifi.md), [guest-wifi](docs/guest-wifi.md), [vlans](docs/vlans.md), [bandwidth](docs/bandwidth.md), [radius](docs/radius.md), [settings](docs/settings.md), [guided-care](docs/guided-care.md), [ui](docs/ui.md).
- [docs/reviews.md](docs/reviews.md) security audit, reviews and live-run results.
