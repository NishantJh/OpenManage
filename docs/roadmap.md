# Roadmap detail and test checklists

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Working detail behind [plan.md](../plan.md): per-pillar done and planned lists with slice IDs and order, and the full test checklists. Section numbers are stable references used by code comments.

Contents:

- [2. Done](#2-done)
- [3. Planned, not built](#3-planned-not-built)
- [4. Tests remaining](#4-tests-remaining)
- [5. Docs upkeep](#5-docs-upkeep)


### 2. Done

Per pillar. Long built-feature descriptions live in the topic docs (linked).

- **1. Device management (0-4, 6).** Hardening, enrollment (pinned host key), typed operations and health, encrypted config snapshots with drift detection, encrypted backups, opt-in monitoring, roles, alert webhooks (ntfy/Gotify), device health detail, named maintenance operations, Activity window, HTTPS default. Security review fixes S1-S14, C1, C4 merged 2026-11-13 (#445-#452, #455; S11 and S12 partly): [docs/reviews.md](reviews.md).
- **2. Firmware (5).** Inventory, upgrade plan and package diff, single-device prepare and flash, built-image check, package sources, desired package sets, staged rollout with resume and recovery guidance; stock-image extras (LuCI and its theme) requested so they survive a flash. Downgrades: single-device only, warn + tick; rollouts refuse. Hardware: AX23 25.12.5 to 25.12.6 (2026-11-05), 25.x apk test, VM flash (#149), UI restore drill passed on the AX23 2026-11-10. Design: [docs/firmware.md](firmware.md).
- **3. IPAM (11).** I1 subnets and address list, I2/I2b conflicts, I3 reservations via the Section 3 workflow, I3b opt-in conflict rule, I4 labels, I5 Ask/Auto modes and role suggestion, "Check my DHCP" cleanup, DHCP pool suggestion, opt-in stale-reservation removal with undo, server-planned guided "Fix…" cards per conflict (#516), full MAC for admins in the reservation form, "Add name" with a device guess and name suggestion for unnamed reservations (#517), five tabs (#353). Detail: [docs/addresses.md](addresses.md).
- **4. Wi-Fi and floor plan (8, 12).** Floor plan, opt-in client tracking, roaming history, roaming check, R1 profile, R1b wpad upgrade (opkg, apk), R2/R3 signal, R4 room time and HA counts, R5 advisor with "Apply all suggestions" (one preview, APs before router, stop at first failure), R6 room calibration, R7 HA placement hints, R8 learned roaming, R9 auto channel; Map split into three tabs (#352). R1b apk (25.12+) swap: #469 merged, #470 draft. Docs: [docs/wifi.md](wifi.md), [docs/firmware.md](firmware.md).
- **5. Guest Wi-Fi (15).** E1 QR for an existing guest network, E2 send to Telegram/Discord, E3a file op, E3b preview, E3c temporary keys behind `OPENMANAGE_GUEST_PASS_KEYS` (AX23 lab gate passed 2026-11-08; list/remove UI #411), E3d opt-in Telegram bot, E5 shared guest network (built 2026-11-23). [docs/guest-wifi.md](guest-wifi.md).
- **6. Bandwidth (13).** B0 probe on the main router (WAN read from physical port; nlbwmon sees offloaded traffic), B1a-B1c counters, per-client bytes and Usage page, B2a WAN total, B2b nlbwmon per-device totals (`GET /api/usage/devices`), B2c "Top devices (Internet)". [docs/bandwidth.md](bandwidth.md).
- **6b. UI redesign.** U0-U13 (light default, dark toggle, kit, shell, all pages, phone and focus pass), UI control gate in PR validation (`scripts/ui-control-gate.sh`), UI review slices S1-S16a all merged. [docs/ui.md](ui.md).
- **7. Central settings (9, 14).** Read-only view, batch writes, C1 checks with fixes and undo, S1 fleet safe keys, S2 drift Adopt/Revert, S3 shared Wi-Fi keys, S4 passphrase writes, W1-W4 device Settings tab (interfaces, DHCP/DNS, Wireless, System, Firewall, Raw UCI view), F1-F4 fleet dnsmasq and Wi-Fi, T new device from template. [docs/settings.md](settings.md).
- **8. VLANs (10).** V1 discovery, V2 plan, V3 path test, V4 router apply, V5a AP apply, V5b SSID mapping, user-run DNS/NTP/DHCP servers, per-preset firewall rows; `lan` moves to `br-lan.1` with the first VLAN (fix for the device's own address dying, cause found 2026-11-11). OpenManage never configures switches. [docs/vlans.md](vlans.md).
- **10. RADIUS.** PAP listener, encrypted per-AP secrets, EAP-TTLS/PAP, Apple profile. [docs/radius.md](radius.md).
- **11. Guided care (17).** G1 attention backend, Home card, advisor source, S8a UI preference API, S8b simple mode. [docs/guided-care.md](guided-care.md).
- **12. Unified network state (18).** `GET /api/network-state` snapshot (devices + canonical Wi-Fi clients, 10 s cache, all roles) and `NetworkStateProvider`; Wi-Fi clients card is the first consumer (N1, N2, #533). Rules: one canonical store per entity, freshness in the shared loader, read-only and secret-free, polling not sockets. Rationale: [docs/development.md](development.md).

### 3. Planned, not built

**1. Device management**
- Security follow-ups: C2, C3, S11, S12, audit retention (90 days) and password re-check on enroll and reboot are built. Left: S13 key rotation tool (procedure written in [key-rotation](key-rotation.md); before first paid release).
- Later: SSH key rotation and revocation; `OPENMANAGE_ENCRYPTION_KEY` rotation.

**2. Firmware.** Later: self-hosted ASU mode. Hardware qualification record (firmware.md §6c) deliberately not recorded; fleet flashing stays off. Hardware recovery by hand (failsafe, TFTP) is not part of OpenManage.

**3. IPAM (v2, held)**
- Part 0 (P1–P10: queue, unified automatic card, Skip/Later, Simple-mode More, real `cfg*` IDs), then A1–A4, B2–B4, C1–C3 (full design in held-item table below & [docs/addresses.md](addresses.md)).
- Rules: writes need user action or opt-in auto rules; reservations only to enrolled OpenWrt DHCP host; MAC hashes keyed, raw MACs admin-only; never move clients without opt-in; never change SSIDs/passwords. Non-goals: IPv6 planning, WAN edits, OpenManage as DHCP server, external DNS writes.

**4. Wi-Fi and floor plan**
- R1b apk: swap and rollback proven on lab AX23 2026-11-21.
- "Fix automatically" button for roaming (#341).
- Not built: Zigbee presence hints (R7); usteer threshold changes.
- **Wi-Fi quality score** (slices QS1-QS4 in [guided-care](guided-care.md)): one word for the whole Wi-Fi on Home (good, fair, poor) with the main reason. Coverage and stability from the S3a score; speed (link rate) and retries from `iw station dump` in the client poll (QS2). QS1 built 2026-11-25; QS2 built 2026-11-29; QS3-QS4 planned.
- R10 on-times per Wi-Fi network and "Pause now" (crontab block on the device; needs L14, L20); R11 smart-home network preset and tuning advice (needs L14, L5); R12 radar events and DFS channel state, read-only (store first; editor DFS refusal unchanged). From the [openUF review](ideas/openuf-ideas.md); design in [docs/wifi.md](wifi.md).
- Rules: wpad installs are explicit per-device operations; usteer installs happen only after the opt-in switch, on every Wi-Fi device and new APs, with a fail/partial card; usteer steering only by opt-in per network (suggest on a card; Auto-tune off by default, small logged steps) (observe by default, hard kick a separate opt-in); no AP-side signal kicks by default; MACs keyed-hashed and masked; client data off by default, kept 30 days.

**5. Guest Wi-Fi**
- E4: bot command creates a guest network (built dark behind `guestBotCreateUnlocked`). Needs Section 9 secret writes; a separate guest zone is router only until VLANs, a shared one (E5) works anywhere. Per-device opt-in, create-only, cap 2 per device, expiry (4 h unused, 24 h max), kill switch. Spec: [docs/guest-wifi.md](guest-wifi.md).
- On-times and "Pause guest Wi-Fi now" come from Wi-Fi R10 (any network).
- E3c create stays API/bot only; list and remove UI is hidden while the flag is off.
- Guest passphrase lost on flash (firmware review item 10) blocks E3c/E3d use after a flash: [docs/reviews.md](reviews.md).
- Rules: bot tokens and chat IDs are secrets; chat connections outbound only.

**6. Bandwidth (B3 held)**
- B3a live connections (Admin only, read-only `conntrack`, 10 s memory cache, **zero storage**); B3b UI `_Live_` tab + `"Show now"`. Plan: held-item table below & [docs/bandwidth.md](bandwidth.md).

**6a. Faster routing (offload).** NSS/ECM, SFE, MediaTek PPE/WED and software flow offload as a per-device opt-in with a hardware-based recommendation, wired and Wi-Fi separately; slices NO0-NO4, on hold until lab tests: [docs/offload.md](offload.md).

**6b. UI**
- Public copy of `COMMERCIAL.md` for the sidebar link (currently the private repository).
- Leftover raw controls in Dashboard, Usage, Users, NetworkPlan, GuestWifiQR.
- Planned UI changes, review before build: see [ui section 11](ui.md#11-planned-changes-review-before-build-2026-11-15).

**7. Central settings**
- Rework the settings editor after the 2026-11-11 review (Nishant: "buggy and not useful"; first ask what he uses it for). Review fixes: 3 safety items first (confirm before reload, unvalidated free-text fields, stuck passphrase row), then fleet-run and passphrase fixes; safety fix plan has 4 PRs (A-D), not built; editor refuses DFS for now: [docs/reviews.md](reviews.md).
- Raw UCI writes (read-only view is built).
- Software page: search, install, remove packages as typed operations; core packages protected.
- Full settings extras from the [openUF review](ideas/openuf-ideas.md), each inside its L slice ([docs/settings-full.md](settings-full.md) section 7): remote syslog (L10), plain tuning fields with capability gating and a stranded-clients preview (L14), "Block this device" (L18), status light (L19), "Find this device" (L23).
- Fleet previews that touch more than four Wi-Fi UCI sections need one device batch split into several changes (batch engine caps a change at four sections).

**8. VLANs**
- Pick-and-choose firewall editor (spec in [docs/vlans.md](vlans.md)): uses checklist, Ask before any block, locked rows, advanced rule view.
- V6 access ports (opt-in); V7 move an existing SSID to a VLAN (opt-in); V8 swconfig support (built dark behind `swconfigUnlocked`, needs a swconfig lab device); V9 IoT extras (opt-in mDNS reflector, built dark behind `vlan2Unlocked`); V10 AP-local guest zone for wireless-backhaul APs (built dark, same gate); V11 batman-adv mesh carrying VLANs (advanced, opt-in). Mesh security (SAE only, wpad-mesh check) is OB6a in [one-button-setup](one-button-setup.md) 8.4.
- Later: per-passphrase VLAN (`wpa_psk_file` with `vlanid`); RADIUS dynamic VLAN; dnsmasq DNS split policy.
- Never suggest switch changes without a tested recipe.

**9. Mobile UI (16).** After VLANs. Same app, phone-first: bottom navigation, card rows, touch targets of at least 44 px. Optional installable PWA must never cache authenticated responses or secrets.

**10. RADIUS.** MAC authentication; push AP RADIUS settings via the Section 3 workflow; dynamic VLAN per user (after pillar 8). Parked until pillar 8.

**11. Guided care.** S1a advisor source and S1b Home card are built; S8c, S8d, G2 optimize and G5 coverage merged 2026-11-14 (#509, #510, #513, #519, #512); next G3 trials, G6 guest wizard, G7 client verdict (with a good/fair/poor quality word per client). Decisions D1-D7 open: [docs/guided-care.md](guided-care.md).

**12. Unified network state.** S14 board facts (**built**: `/etc/board.json` and LEDs as typed facts, capabilities derived, readers still to move over; [docs/device-data.md](device-data.md) 9.3). N3 usage (**built**: 24 h interfaces with their clients join the snapshot; Usage page and 1 h readers stay on `/api/usage`); N4 wiring and rooms; N5 shell (**built**: provider mounts once above the dashboard, dashboard device list reads it, `refresh()` coalesced, server cache invalidated on writes); N6 retire fetch paths with no remaining caller (**built** for the browser: Home, device page, AP list, VLAN plan and path test use the snapshot; handlers stay for the API; Map and topology keep their own client fetch).

**13. Connections (C1–C9, C3p — held).** One `network_links` store + pure resolver replacing ad-hoc topology/FDB guesses; C0 done ([docs/connections.md](connections.md)).

**14. AP-only mode (AO0-AO7 - held).** Derived mode when main router not OpenWrt; capability gate, greyed UI, foreign-router checks, AP-only Addresses ([docs/ap-only-mode.md](ap-only-mode.md)). AO0, AO2, AO3, AO6 and AO7 built dark behind `apOnlyUnlocked`; AO1, AO4 and AO5 remain.

#### Held-item design plans (build held until lab proves basics)

Hard rules for all 4 items: never disconnect clients without opt-in; never alter existing SSIDs/passwords; RADIUS stays off; editor refuses DFS channels (5 GHz 52–144); WireGuard only VPN; works on any network; plain words, one guided card at a time; no GPL code, no CDN. Consumers read **only** the store (`device-data.md`); only explicit user checks or pre-write validation touch devices.

| Held item | Goal (plain) | UCI / data touched | Store bucket (consumers read store only) | Editor guards (refuse · preview · apply · read back · rollback · undo) | Simple vs Expert | Lab test plan | Done when | Lab gate must pass first (`§4`) |
|---|---|---|---|---|---|---|---|---|
| **Connections (C1–C9 + C3p)** | Draw one true cable/Wi-Fi map (router -> switch -> AP -> client) with plain certainty words. | **Zero UCI writes.** Reads `/sys/class/net/*`, `br-lan/address`, `bridge fdb`/`brctl`, `ip neigh`, `ip route`, `iw dev <if> link` BSSID, `swconfig ... get arl_table` (C3p), 1-frame `arping`/ping probe on main LAN bridge (C3p). DB: `network_links`, `network_link_evidence` (7d). | Reads/writes `Facts` (`device_facts` C9), `Observations` (FDB/ARL/ports/routes/ARP), `Links` (`network_links` + `evidence`), `Probes` (`probes / probe run` C3p). Derived confidence in C2 (`network_mode` style). | **Refuse:** overwriting user-confirmed wiring silently (sets `conflict` + ask card); VLAN apply when uplink `"Not sure"`; C3p without `command -v` tool, `>1/5 min` rate, busy device, or outside main LAN bridge. No pkg install (`lldp` Later). Read-only -> no UCI rollback needed. | **Simple:** 4 plain words (`You set this`, `Seen`, `Best guess`, `Not sure`), 1 ask card at a time with 7d `"I don't know"` snooze. **Expert:** `Connections > Picture` raw evidence panel, manual C3p button, conflict table. | Compare `/api/network/links` vs physical router-switch-AX23 wiring after C3/C3p; verify `arping`/`bridge fdb` on 23.05, 24.10, 25.12; confirm C3p rate-limit + non-mutation. | Links table matches physical lab wiring; conflicting evidence raises 1 ask card cleanly. | **Lab #430 (`4.1`) + VLAN V1 (`4.9` step 2)** prove real multi-AP/switch observation; `23.05–25.12` tool check before C3p. |
| **AP-only mode (`AO0–AO7`)** | Manage OpenWrt APs cleanly behind a non-OpenWrt router (no broken router screens). | **Foreign router never written or logged into.** Click-only HTTP `/` & `/cgi-bin/luci/` + TCP 22 banner. APs: gateway/ARP/DNS/FDB + paced subnet sweep (`50 ms/IP`, 6h default). **AO4 (OB0b):** sets AP static IP, disables `dhcp.lan`, `ra`, `dhcpv6`, `ndp`. | Reads/writes `Probes` (fingerprint/sweep/rogue check), `User layer` (`router_kind`, foreign router name, `"Reserved on my router"` ticks), `Addresses` (`imported lease` AO7). **`network_mode` is derived only (never stored).** | **Refuse (`409 router_required`):** every router-only write (`routerCapabilities` guard); AP DHCP/`ra`/`dhcpv6` on; connecting fresh AP before DHCP/RA off & static IP set. Upgrade safety: unroled WAN/DHCP box keeps `router` mode + ask card; offline router keeps `router` mode. AO4 runs preview -> 60 s rollback -> fresh read-back -> Undo. | **Simple:** hides mode label; shows calm Home card (`Check`/`Add OpenWrt router`), keeps greyed router items visible with `"Why?"`, keeps Simple-hidden pages hidden. **Expert:** shows exact capability missing reasons, sweep interval, lease paste/upload (AO7). | **AO4:** prep fresh AX23 under unenrolled lab router in two subnets -> zero DHCPv4/RA leak, zero IP clash. **AO0–AO3:** test capability `409` gate + HTTP/22 fingerprint on demand. | `409 router_required` tests green; fresh AX23 joins foreign router subnet cleanly with zero DHCP/RA conflict. | **AO4:** lab AX23 prep proof under non-OpenWrt/unenrolled router. **AO3 rogue check:** B2 lab spike. **AO6:** **OB3 + AX23 full run (`4.8`)**. |
| **Bandwidth B3 (live connections)** | Show who talks where right now on the router (`Usage > Live`), without filling disk. | **Zero UCI writes, zero DB migration.** Read-only `connection_table` op (`8 s`, `256 KiB`) on `is_wan` router: `awk` over `/proc/net/nf_conntrack` + `nf_conntrack_acct` (`10 s` memory cache; top `400` flows). | **Stores nothing** (`Traffic` bucket keeps `usage_*` hourly counters only; reads `Client` / `Addresses` IPs in store to label local devices). Audits `usage.flows.view` to `Changes`. | **Admin only** (403 for Operator/readonly, hidden in UI); **zero automatic polling** (click `"Show now"` only); strict private/link-local src IP & protocol filter; max `50` devices / `10` destinations; **no reverse DNS** on view; clean `accounting:false` note; read-only (no apply/rollback). | **Simple:** completely hidden (`Overview` charts only). **Expert:** `Usage > _Live_` tab + Home `"Live"` pill, `"Show now"` refresh button, expandable top-10 external ports, bytes-not-speed note. | Verify `/proc/net/nf_conntrack` fields on 24.10 VM & 25.12 main router; test RBAC 403 for Operator/RO; confirm zero DB rows inserted & byte totals align. | Admin live table matches active WAN download on router with 0 stored rows & 403 on non-admin. | **`4.6` B0 on 24.10** + **B2a/B2b main-router checks** (`nf_conntrack` format & accuracy proven first). |
| **IPAM v2 (`Part 0`, `A1–A4`, `B2–B4`)** | Alert unknown devices, keep one name everywhere, check free IPs, keep 90 d history, spot rogue DHCP, set per-client DNS/lease, wake LAN PCs. | **UCI `dhcp`:** `A2` (`host.name`), `B3` (`host.leasetime`, tag + `dhcp_option` `[3,6,15,42]`, `dns='0'`). **Typed ops:** `A3` (`arping -D`/`ping`), `B2` (1 DHCP discover, 0 leases), `B4` (`etherwake`). **DB:** `A4` 90 d history (keyed MAC hash), `P3` Skip/Later, `ipam_mac_seen`. | Writes/reads `Observations` (`leases`, `neighbours`, `addresses`, `A4` history), `Probes` (`A3`, `B2`), `Outside` (`rDNS`, `OUI`), `User layer` (`A1` dismiss, `P3`), `Changes` (`audit_events` — zero raw MACs). | **Section 3 workflow** (`A2`, `B3`): live pre-check, A3 free-IP probe before apply, backup, 60 s rollback, fresh SSH read-back, inverse Undo (P10 real `cfg*` IDs), per-device lock. **Privacy:** MAC hashes keyed; full MAC admin-only. **Refuse:** bad B3 option codes; silent auto-block (`A1` alert only, off first 7 d); AdGuard writes (`A2`); router move without pool check; B2 lease retention. | **Simple:** P1 one-card queue (`Skipped` under `"More"`), plain A1/B2 Home cards (`It's mine` / how-to), B4 `"Wake"` in row menu; P6 hides Reservations/Plan/Automatic under `"More"`. **Expert:** all tabs, A4 history drawer, B3 `"More options"` per-device DNS/lease/no-DNS. | Lab spike **B2** (confirm zero lease left after discover); test A3 occupied-IP catch, A2 `name.<domain>` resolve, B3 tag + `dhcp_option 6` + rollback/undo, B4 `etherwake`, A1 random-MAC/7d-quiet gate. | P1–P10 + A1–A4, B2–B4 pass VM/lab router tests with zero raw MAC leaks in logs/audit. | **`4.3` P9 main-router check (`114`)** + **AX23 full run (`4.8`)** before new writers (`A2`, `B3`, `C2`); **B2** blocked until DHCP discover spike passes. |

**Idea pool (do not add yet).** Dual WAN, guest network page, traffic monitor, extend Wi-Fi, USB storage, VPN, port forwarding, SQM cake on WAN, per-device speed cap (nft policer; flow offloading skips it, so it is unreliable on most routers), per-client time limits (firewall rule with weekdays and times). PostgreSQL 18 optional, not scheduled (Dependabot #206); production stays on 17.

### 4. Tests remaining

Rule: do not mark an item verified without device evidence (device model, OpenWrt release, exact steps, observed output or screenshot, recorded in the PR or a note). Each result carries one label with its date and device: **Proven on device**, **Lab only** (VM or container), or **Not run**. Run every simulatable step in the lab first. Ask before any device or backup write.

#### 4.1 Environment and deploy

- [ ] Deploy to production: VLAN (#417), security fixes, #482 calibration, UI slices.
- [ ] Run **Publish image** by hand once and `cosign verify` (S6). Make the GHCR image public.
- [x] C2 status-list DB test.
- [ ] Test lab (#430): spare OpenWrt router WAN into the main LAN, lab LAN 192.168.2.0/24, spare switch + AX23 behind it ([docs/development.md](development.md)). Then run the AX23 full-run plan (project Library: `tests/ax23-full-run-plan.md`).
- [ ] AX23 leftovers (from project notes): health detail lacks /tmp and services; remove SSID OM-Guest-Test; release pinned backup d7ee746f; delete the temporary admin user.

#### 4.2 Device management

- [x] Real-device check: health detail and named maintenance operations ([lab item 2](tests/lab-item2-2026-11-23.md)). `reload_firewall` retest: proven on lab router (offered and works; hidden after stop; back after start).
- [x] Poll cost on the AX23 (measured 2026-11-23): CPU time, peak memory and bytes per status poll and client poll; record in [docs/development.md](development.md#operational-cautions).

#### 4.3 IPAM (P9, do before any new writer A2, B3, C2)

- [x] Lab router: I3, I3b (reservation and pool exclusion), I5 Auto, stale rule with undo, Fix cards (each kind), Add name and device guess, Check my DHCP cleanup, pool suggestion apply and manual pool undo proven 2026-11-23 ([lab item 3](tests/lab-item3-2026-11-23.md)). Open: Check my DHCP card fix on LuCI-made entries retest, UI pool Undo button in a browser, identical-duplicate wording.
- [ ] Same checks on the main router with Nishant at the desk.

#### 4.4 Wi-Fi

- [ ] Real-AP validation of R1-R9: hostapd `get_clients`, usteer, a real roam, R4 with real Home Assistant. Partly done 2026-11-24 ([lab item 5](tests/lab-item5-2026-11-24.md)): usteer setup, roaming check, WPA3/OWE gate, R10, R11, auto channel preview proven on the AX23 (2 bugs fixed); roam, R4, nrsyncd, R5 apply all not run (no clients, one AP).
- [ ] R9: observe one applied change with the 60 s rollback and clients rejoining, then a revert (2026-11-08 AX23 run: planner correct, nothing applied).
- [ ] R5 "Apply all suggestions" on real APs.
- [x] R1b apk swap: swap and rollback proven on the lab AX23 2026-11-21 ([lab proof](tests/lab-proof-2026-11-21.md)). Open: preview warning when feed drift upgrades other packages.

#### 4.5 Guest Wi-Fi

- [x] hostapd `reload_wpa_psk` lab-proven 2026-11-21 ([guest-wifi.md](guest-wifi.md)). `/etc/hostapd/guest.psk` works under ujail and survives a flash; E3c create needs `hostapd-utils` installed (it is in the 25.12.6 feed; create checks and says so), else it rolls back (lab 2026-11-24, [lab item 7](tests/lab-item7-2026-11-24.md)). Open: the UI/preview should say so.
- [ ] Real Telegram bot test (needs Nishant's bot token and chat ID).
- [x] Guest passphrase and temp keys survive a flash (review item 10), lab-proven 2026-11-24.

#### 4.6 Bandwidth

- [ ] B0 on the 24.10 lab image (design exit criterion).
- [x] B1b bridge forwarding table on a real AP (lab 2026-11-24, [lab item 6](tests/lab-item6-2026-11-24.md)).
- [x] B1b hostapd `bytes` on a real AP (lab 2026-11-24, [lab item 6](tests/lab-item6-2026-11-24.md)).
- [ ] B2a on the main router: hour total matches eth0 within 2%.
- [x] B2b on the main router: wired PC and phone named, a 1 GB download raises down, matched 90-100%. (nlbwmon rx = download proven on the lab router 2026-11-24.) Main router 1 GB run 2026-11-24: 100% match, matched 98%.

#### 4.7 UI

- [ ] Real-device UI check (desktop and phone) after deploy; axe not yet run.

#### 4.8 Central settings

Lab run 2026-11-23: [lab-item4](tests/lab-item4-2026-11-23.md). Still open: W1 (editor refuses the 25.12 `/24` address form), W3/W4 country and width, T template copy.

Start with `OPENMANAGE_LAB_SUITE=essential ./scripts/openwrt-lab-test.sh` (or `full`; 43/43 passed on the W1 branch, but it does not cover re-addressing, fleet Wi-Fi or template copy), then this checklist on the AX23 and the main router. Live run 2026-11-10 ([results](reviews.md)) passed S1, W2 DHCP guards, W3 guest isolate/hidden and S4 refusal on a key-file network; still open: S4 and F2-F4 on an ordinary-passphrase SSID, W1 address move, template copy retry, mesh fix, reservations and DHCP auto-removal.

- [x] **Setup.** Snapshot and back up both devices; record `uci export`, `ubus call system board` and free LAN IPs. Enroll the AX23; keep a phone/AP client ready; admin browser session.
- [x] **S1 safe keys.** Apply timezone, zone name and NTP fleet-wide. Expect AP-first/router-last order, one batch per device, live NTP sync, drift in sync afterwards. Revert with a device-scoped entry and re-check drift.
- [x] **C1c-C1f.** Apply a best-practice fix on the AX23 and undo it; old values return with a fresh snapshot. Dismiss a check and confirm it stays dismissed.
- [x] **S4 passphrase.** Change one AP network's passphrase; reconnect the phone. Force a failed read-back and confirm the 60 s rollback restores it. A second apply must return 409. Grep the DB dump and app log for the test passphrase: no hits.
- [ ] **W1 management address.** Move the AX23 LAN address to a free IP on the same subnet. Expect the typed-name gate at preview and apply, the device answering at the new IP, `devices.address` updated, `device.address_change` audited, no Undo in history. Public, occupied, network/broadcast or local-server address must be refused. Force an unreachable target: rollback restores the old IP, inventory unchanged. Restart the server after a successful confirm: reconciliation keeps the new address.
- [x] **W2 DHCP/DNS guards.** On the AX23 (AP, not DHCP host): `dhcp.lan.start`/`limit` preview refused; `ignore=0` and removing `ignore` refused; `ignore=1`, `leasetime` and DNS fields apply. On the router: a pool crossing the subnet or including the router address refused; a valid pool applies and a client gets a lease. Change dnsmasq domain/upstream DNS and verify clients resolve.
- [ ] **W3/W4.** Change SSID, hidden/isolate, country and channel width on the AX23; a client reconnects; every Settings sub-page reads live values. Raw UCI and secrets stay read-only.
- [x] **F1 fleet keys.** Apply dnsmasq domain, upstream DNS and lease time fleet-wide; router applies them; clients get the new lease time. Undo from history restores the old values.
- [x] **F2/F3/F4 fleet Wi-Fi.** Save an SSID+band profile with a test passphrase. Preview lists APs before the router; apply with the disconnect tickbox; clients reconnect; drift in sync. Change one AP's passphrase on the device, expect drift, "Preview correction" restores it. A scoped entry with a blank passphrase reuses the sealed one; a different passphrase is refused. Profiles, runs, drift and audit contain no passphrase; the scope view explains which entry wins.
- [ ] **T template.** Reset or add a spare AP, enroll it, copy the working AP's setup. Expect a pinned backup, DHCP forced off on the target, the source passphrase working, values matching. Untick items: only ticked change. A source with two networks on one band is skipped with a reason. Plan/history/audit contain no passphrase; restoring the pinned backup (password required) returns the AP to its pre-copy state.
- [ ] **Cross-cutting.** During every apply: one change per device (other writes get 409), a device reachable at a known address after every failure, no passphrase, private key or secret in responses, audit details, history, logs or the DB dump.
- [ ] Software page and raw UCI writes, once built.

#### 4.9 VLANs: AX23 core live test (our side ready)

Order on the AX23 AP and the main router; stop at the first unexpected result and undo from the page. Record date, OpenWrt versions and each result.

- [ ] 1. **Preconditions.** AX23 on 25.12.6, main router (NanoPi R5S) enrolled, upstream switch 192.168.1.2 reachable by hand, roles set, `OPENMANAGE_ENCRYPTION_KEY` configured, AX23 wired to the router. Both devices use their real country (the lab AX23 was left on PA with 2.4 GHz on channel 13, which showed a blank SSID on an India iPhone). Phone on the main SSID, SSH console open on the router.
- [ ] 2. **Discovery (V1).** Network -> Topology: AX23 ports and link state, DSA switch, VLAN 1 untagged/PVID, the router port the AX23 is behind, no wireless-backhaul warning. Nothing written.
- [ ] 3. **Plan Guest (V2).** Suggested id 20 and `192.168.20.0/24`. Router and AX23 diffs only add VLAN/interface/DHCP/firewall rows; the one existing change is `network.lan.device` moving from `br-lan` to `br-lan.1` (same address), once, when VLAN filtering lands. Add DNS servers as `address` / `address:port`: each gets a pinhole, no whole-LAN rule. Read the switch checklist.
- [ ] 4. **Switch check.** On 192.168.1.2 set VLAN 20 tagged on the router and AX23 ports, VLAN 1 untagged on both; save. Do not remove VLAN 1 or change the management port. The switch is an SST-WTG4E2S: use Hybrid (VLAN 1 untagged/PVID, VLAN 20 tagged), never a Trunk mode that tags VLAN 1 (it cut off the management PC). Retry with Hybrid or a direct router-to-AX23 cable.
- [ ] 5. **Path test (V3).** Preview then run: `passed`, cleanup `verified`, `uci show network | grep omvtest` empty on both. A failure leaves no temporary sections. (2026-11-10: failed twice with "no traffic over VLAN 20" through the switch and AP3; lab reproduction passes except through an access-only port; timers fixed to router 120 s, AP 90 s.)
- [ ] 6. **Router apply (V4).** `br-lan.20`, guest interface/address, DHCP pool, firewall zone/forwardings, DNS/NTP rules; LAN clients, management and main SSID stay up. Undo, verify old config, apply again.
- [ ] 7. **AP apply (V5a).** VLAN 20 tag on the uplink, `br-lan.20`, address-less `guest` interface. Undo once, apply again.
- [ ] 8. **SSID (V5b).** SSID `Guest Test`, blank passphrase generates one. A phone gets `192.168.20.x`, reaches the internet, cannot reach `192.168.1.1`, OpenManage or other LAN hosts. Remove the SSID; the phone returns to the main SSID.
- [ ] 9. **Failure drill.** Set the AX23 switch port back to VLAN 1 only and run the path test: `failed` with cleanup, no stuck temporary VLAN. Restore the switch ports.
- [ ] 10. **Cleanup.** Undo AP, SSID and router in that order; no VLAN 20 sections remain, phone on the main SSID, no sealed passphrase left in `vlan_ssid_runs`.
- [ ] Switch sequence recipe (#416) needs Nishant's merge OK before any switch advice.

#### 4.10 Other

- [ ] RADIUS: iPhone test; Android and Windows untested ([docs/radius.md](radius.md)).
- [ ] Firmware: nothing open; flashing stays user-started with the device name typed.

### 5. Docs upkeep

From the [docs structure audit, 2026-11-21](reviews/docs-structure-audit-2026-11-21.md). Not a product slice and not a release blocker; do it between features. Status 2026-11-23: items marked [x] applied; the rest open.

- [x] Fix broken links (12 found by a local check, all fixed); `reviews/ui-mockup-diff-2026-11-21.md` in the review index: open.
- [x] Add `device-data`, `connections` and `ap-only-mode` to the docs map; process folders: open. Ownership rules added to the docs map: a feature doc owns design and as-built, `api.md` owns payloads, `ui.md` owns the current pages, `ui-redesign.md` owns slice history, `plan.md` summarizes and this file holds detail.
- [x] Label `reviews/error-strings.md` as a hand audit, not generated: labeled 2026-11-24 (no generator exists).
- [x] Link `ideas/forum-ideas.md` from the docs map; mockup note: open.
- [x] Move the durable outside-agent rules into `development.md`, then delete the finished briefs once their items are merged or closed: done 2026-11-24 for `glm-tasks` (round 3 and round 4 briefs were already gone).
