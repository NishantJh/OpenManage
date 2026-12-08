# Roadmap detail and test checklists

Part of the plan · all docs

Working detail behind [plan.md](../../plan.md): built features (short), planned work per pillar, and open test checklists. Built-feature detail lives in the topic docs. Section numbers are stable references used by code comments.

Contents:

- [2. Done](#2-done)
- [3. Planned, not built](#3-planned-not-built)
- [4. Tests remaining](#4-tests-remaining)
- [5. Docs upkeep](#5-docs-upkeep)

### 2. Done

Built. Detail is in the linked doc.

- **1. Device management.** Enrollment, typed operations and health, encrypted snapshots and backups, roles, alert webhooks, Activity, HTTPS default. [development.md](development.md).
- **2. Firmware.** Inventory, upgrade plan, prepare and flash, package sources, staged rollout. [design/firmware.md](design/firmware.md).
- **3. IPAM.** Subnets, conflicts, reservations, labels, five tabs. [design/addresses.md](design/addresses.md).
- **4. Wi-Fi and floor plan.** Floor plan, roaming, signal, room advisor, channel tools. [design/wifi.md](design/wifi.md).
- **5. Guest Wi-Fi.** QR, bot send, temporary keys, shared guest network. [design/guest-wifi.md](design/guest-wifi.md).
- **6. Bandwidth.** Per-client bytes, Usage page, WAN totals. [design/bandwidth.md](design/bandwidth.md).
- **6b. UI redesign.** Kit, shell, all pages, phone pass, UI control gate. [ui.md](ui.md).
- **7. Central settings.** Batch writes, checks, drift, fleet keys and Wi-Fi, device Settings tab. [design/settings.md](design/settings.md).
- **8. VLANs.** Discovery, plan, path test, router and AP apply, SSID mapping. [design/vlans.md](design/vlans.md).
- **10. RADIUS.** [radius.md](../radius.md).
- **11. Guided care.** Attention backend, Home card, advisor. [guided-care.md](guided-care.md).
- **12. Unified network state.** `GET /api/network-state` and `NetworkStateProvider`. Rationale: [development.md](development.md).

### 3. Planned, not built

**1. Device management.** S13 key rotation tool (before first paid release). Later: SSH key rotation; `OPENMANAGE_ENCRYPTION_KEY` rotation.

**2. Firmware.** Later: self-hosted ASU mode. Fleet flashing stays off. Hardware recovery by hand is not part of OpenManage.

**3. IPAM v2 (held).** Part 0 (queue, unified card, Skip/Later, real `cfg*` IDs), then A1–A4, B2–B4, C1–C3. Design: [design/addresses.md](design/addresses.md).

**4. Wi-Fi and floor plan.**
- "Fix automatically" for roaming.
- Not built: Zigbee presence hints (R7); usteer threshold changes.
- Wi-Fi quality score (QS3–QS4) in [guided-care.md](guided-care.md).
- R10 on-times and "Pause now" (needs L14, L20); R11 smart-home preset (needs L14, L5); R12 radar and DFS state, read-only. Design: [design/wifi.md](design/wifi.md).

**5. Guest Wi-Fi.** E4 bot creates a guest network (built dark behind `guestBotCreateUnlocked`; needs Section 9 secret writes). On-times and pause come from Wi-Fi R10. [design/guest-wifi.md](design/guest-wifi.md).

**6. Bandwidth (B3 held).** B3a live connections (Admin only, read-only `conntrack`, zero storage); B3b UI `Live` tab. [design/bandwidth.md](design/bandwidth.md).

**6a. Faster routing (held).** Per-device offload opt-in, slices NO0–NO4: [design/offload.md](design/offload.md).

**6b. UI.** Public copy of `COMMERCIAL.md` for the sidebar link. Leftover raw controls in Dashboard, Usage, Users, NetworkPlan, GuestWifiQR. Planned UI changes: [ui.md section 11](ui.md#11-planned-changes-review-before-build-2026-11-15).

**7. Central settings.**
- Settings editor rework after the 2026-11-11 review. Safety fix plan has 4 PRs (A–D), not built. Editor refuses DFS for now.
- Raw UCI writes. Software page (search, install, remove as typed operations).
- Settings extras, each in its L slice ([settings-full.md](settings-full.md) section 7).
- Fleet previews over four Wi-Fi UCI sections need a batch split (engine caps a change at four sections).

**8. VLANs.**
- Pick-and-choose firewall editor (uses checklist, Ask before any block, advanced rule view).
- V6 access ports; V7 move an SSID to a VLAN (opt-in); V8 swconfig (dark, `swconfigUnlocked`); V9 IoT extras (dark, `vlan2Unlocked`); V10 AP-local guest zone (dark, same gate); V11 batman-adv mesh carrying VLANs. Mesh security: [one-button-setup 8.4](design/one-button-setup.md).
- Later: per-passphrase VLAN; RADIUS dynamic VLAN; dnsmasq DNS split policy.
- Never suggest switch changes without a tested recipe.

**9. Mobile UI (16).** After VLANs. Phone-first bottom nav, card rows, 44 px touch targets. Optional PWA must never cache authenticated responses or secrets.

**10. RADIUS.** MAC authentication; push AP RADIUS settings via the Section 3 workflow; dynamic VLAN per user (after pillar 8).

**11. Guided care.** Next: G3 trials, G6 guest wizard, G7 client verdict. Open decisions D1–D7: [guided-care.md](guided-care.md).

**12. Unified network state.** S14 board facts, N4 wiring and rooms, retire remaining fetch paths for Map and topology.

**13. Connections (C1–C9, C3p, held).** One `network_links` store and pure resolver. Design: [design/connections.md](design/connections.md).

**14. AP-only mode (AO1, AO4, AO5 open, held).** Design: [design/ap-only-mode.md](design/ap-only-mode.md).

**Idea pool (not added).** Dual WAN, guest page, traffic monitor, extend Wi-Fi, USB storage, VPN, port forwarding, SQM on WAN, per-device speed cap (unreliable with flow offload), per-client time limits. PostgreSQL 18 not scheduled; production stays on 17.

**Held-item rules.** Never disconnect clients without opt-in; never alter SSIDs or passwords; RADIUS stays off; editor refuses DFS channels; WireGuard only VPN; works on any network; plain words, one guided card at a time; no GPL code, no CDN. Consumers read only the store ([device-data.md](device-data.md)); only explicit user checks or pre-write validation touch devices.

### 4. Tests remaining

Open items only. Rule: do not mark verified without device evidence (model, OpenWrt release, steps, output). Label results **Proven on device**, **Lab only**, or **Not run**, with date and device. Run every simulatable step in the lab first. Ask before any device or backup write.

#### 4.1 Environment and deploy

- [ ] Deploy to production: VLAN (#417), security fixes, #482 calibration, UI slices.
- [ ] Run **Publish image** by hand once and `cosign verify` (S6). Make the GHCR image public.
- [ ] Test lab (#430) setup: [development.md](development.md). Then AX23 full-run plan (project Library: `tests/ax23-full-run-plan.md`).
- [ ] AX23 leftovers: health detail lacks /tmp and services; remove SSID OM-Guest-Test; release pinned backup d7ee746f; delete the temporary admin user.

#### 4.3 IPAM (P9, before any new writer A2, B3, C2)

- [ ] Check my DHCP fix on LuCI-made entries; UI pool Undo button in a browser; identical-duplicate wording.
- [ ] Same checks on the main router with Nishant at the desk.

#### 4.4 Wi-Fi

- [ ] Real-AP validation of R1–R9: a real roam, R4 with real Home Assistant, nrsyncd, R5 "Apply all suggestions" on real APs.
- [ ] R9: one applied change with 60 s rollback and clients rejoining, then a revert.
- [ ] R1b apk: preview warning when feed drift upgrades other packages.

#### 4.5 Guest Wi-Fi

- [ ] Real Telegram bot test (needs bot token and chat ID).
- [ ] UI/preview says when `hostapd-utils` is missing for E3c create.

#### 4.6 Bandwidth

- [ ] B0 on the 24.10 lab image (design exit criterion).
- [ ] B2a on the main router: hour total matches eth0 within 2%.

#### 4.7 UI

- [ ] Real-device UI check (desktop and phone) after deploy; axe not yet run.

#### 4.8 Central settings

Start with `OPENMANAGE_LAB_SUITE=essential ./scripts/openwrt-lab-test.sh` (or `full`), then this list on the AX23 and main router.

- [ ] **W1 management address.** Move AX23 LAN address to a free IP on the same subnet. Expect typed-name gate, device answering at new IP, `devices.address` updated, `device.address_change` audited. Refuse public, occupied, network/broadcast or local-server addresses. Forced unreachable target: rollback restores old IP. Server restart keeps new address.
- [ ] **W3/W4.** Change SSID, hidden/isolate, country and channel width on the AX23; client reconnects; Settings sub-pages read live values. Raw UCI and secrets stay read-only.
- [ ] **S4 and F2–F4 on an ordinary-passphrase SSID.** Passphrase writes, drift, "Preview correction", scoped entries; passphrase absent from profiles, runs, drift, audit.
- [ ] **T template.** Copy a working AP's setup to a spare AP: pinned backup, DHCP off on target, passphrase works, untick items only ticked change, two-network band skipped with reason. Pinned backup restore (password required) returns pre-copy state.
- [ ] **Cross-cutting.** One change per device during apply (others 409); device reachable after every failure; no passphrase, private key or secret in responses, audit, history, logs or DB dump.
- [ ] Software page and raw UCI writes, once built.

#### 4.9 VLANs: AX23 core live test

Order on the AX23 AP and main router; stop at first unexpected result and undo from the page. Record date, OpenWrt versions and each result.

- [ ] 1. **Preconditions.** AX23 on 25.12.6, main router (NanoPi R5S) enrolled, upstream switch reachable, roles set, encryption key configured, AX23 wired to router. Both devices in their real country. Phone on main SSID, SSH console open on router.
- [ ] 2. **Discovery (V1).** Topology shows AX23 ports, DSA switch, VLAN 1 untagged/PVID, router port, no wireless-backhaul warning. Nothing written.
- [ ] 3. **Plan Guest (V2).** Suggested id 20, `192.168.20.0/24`. Diffs only add rows, except `network.lan.device` moving to `br-lan.1` (same address). DNS servers get pinholes, no whole-LAN rule. Read the switch checklist.
- [ ] 4. **Switch check.** VLAN 20 tagged on router and AX23 ports, VLAN 1 untagged on both. SST-WTG4E2S: use Hybrid, never a Trunk mode that tags VLAN 1. Do not change the management port.
- [ ] 5. **Path test (V3).** Preview then run: `passed`, cleanup `verified`, `uci show network | grep omvtest` empty on both. A failure leaves no temporary sections.
- [ ] 6. **Router apply (V4).** `br-lan.20`, guest interface, DHCP pool, firewall, DNS/NTP rules; LAN, management and main SSID stay up. Undo, verify, apply again.
- [ ] 7. **AP apply (V5a).** VLAN 20 tag on uplink, `br-lan.20`, address-less `guest`. Undo once, apply again.
- [ ] 8. **SSID (V5b).** SSID `Guest Test`, blank passphrase generates one. Phone gets `192.168.20.x`, internet yes, `192.168.1.1` and LAN hosts no. Remove SSID.
- [ ] 9. **Failure drill.** AX23 switch port to VLAN 1 only; path test `failed` with cleanup, no stuck VLAN. Restore ports.
- [ ] 10. **Cleanup.** Undo AP, SSID, router in that order; no VLAN 20 sections; no sealed passphrase in `vlan_ssid_runs`.
- [ ] Switch sequence recipe (#416) needs Nishant's merge OK before any switch advice.

#### 4.10 Other

- [ ] RADIUS: Android and Windows untested ([radius.md](../radius.md)).

### 5. Docs upkeep

Between features, not a release blocker.

- [ ] `reviews/ui-mockup-diff-2026-11-21.md` in the review index.
