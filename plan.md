# Plan

This is the single plan. It says what is built, what is open, what is planned, and what comes next. Detail lives in the design docs. Section numbers are stable references used in code comments.

## Principles

- One Go app and PostgreSQL. No other runtime service.
- Typed operations only. The browser sends named actions. No free-form shell.
- Changes start with the user. Nothing runs on a device on its own, except opt-in rules.
- Never break connectivity. Do not disconnect clients, change SSIDs or passwords, or rejoin networks without explicit opt-in.
- Writes follow preview, backup, apply, rollback, read-back, undo. Rollback is 60 s for normal writes and 5 min for Wi-Fi link changes.
- Switches are never configured.
- Consumers read only the store. Devices are touched only by explicit checks or by pre-write validation.

Not planned: multi-site, control of non-OpenWrt devices, switch configuration, stock-firmware flashing, a browser terminal, host networking.

Feature gates are constants in `cmd/openmanage/*_gate.go`. A gate that is open means the feature is on. A closed gate means it is built but off.

| Gate | State | Feature |
|---|---|---|
| `dfsUnlocked`, `apOnlyUnlocked`, `apSpeedUnlocked`, `sqmUnlocked`, `liveFlowsUnlocked`, `guestBotCreateUnlocked`, `wifiLinkUnlocked`, `meshJoinUnlocked`, `vlan2Unlocked`, `geoBlockUnlocked` | Open | DFS, AP-only, AP speed test, SQM offer, live connections, bot guest network, Link by Wi-Fi, mesh join, VLAN phase 2, country blocking |
| `routerSetupUnlocked` | Closed | Fresh router setup (OB3) |
| `swconfigUnlocked` | Closed | VLAN switch planner (V8) |

Gate opens follow a passed lab row (see [docs/dev/testing.md](docs/dev/testing.md)).

## Status

Words: **Built** = shipped and on. **Open** = built and on, but a lab or real-device proof is still owed. **Closed** = built, gate off. **Planned** = not built.

| Section | Name | Status |
|---|---|---|
| 1 | Device management | Built. Open: SSH key rotation (planned), device reset (planned) |
| 3 | Safe change workflow | Built |
| 4 | Encryption key rotation | Built. SSH key rotation planned |
| 5 | Firmware | Built. Open: build-server opt-in test, self-hosted ASU (planned) |
| 7 | RADIUS | Built, lab stage. Planned: MAC auth, AP push, dynamic VLAN |
| 10 | VLANs | Built V1-V7. Open V9, V10 (gate open). Closed V8. Planned: V6, V11, firewall editor |. Fixed 2026-12-09: DHCP-client AP keeps lease on br-lan.1 (MAC + client id pinned; retest in lab). Fixed: AP path test pins DHCP lease (MAC + client id); a DUID client is refused (IAID changes on move; lab 2026-12-10), retest, Undo of an older run says which newer run to undo first. Fixed 2026-12-10: a MAC reservation clears the DUID blocker (path test + plan; retest). Built: one-click Reserve this address for a DHCP AP (path-test/plan blocker + Addresses row), retest in lab. Open: preview wording when br-lan.1 has no bridge-vlan; plan page device_unreadable after refresh; (router listed by WAN address now plans via its stored LAN MAC) fixed (stored LAN MAC used)
| 11 | Addresses (IPAM) | Built I1-I5, I2b, I3b. Built: finding cards show which device is behind the address (holders). Open P9. Planned: new-device alerts, rogue DHCP, DHCP options, wake-on-LAN |
| 12 | Wi-Fi | Built R1-R6, R8-R12, QS1-QS4. Open: real-AP proof of R1-R9 and R1b, QS2 lab run, Wi-Fi package swap lab run. Planned: R7 Zigbee presence, usteer threshold changes |
| 13 | Bandwidth | Built B0 code, B1, B2, B3a, B3b, B3c map, country blocking (L18 passed, gate open). Open B0 on 24.10, B2a, B3a, B3b (gate open) |
| 14 | Central settings | Built S1 and device Settings tab (partial). Open W1, W3, W4, S4, F2-F4, T. Planned raw UCI writes |
| 15 | Guest Wi-Fi | Built E1-E5 (E4 lab passed with a real bot token) |
| 17 | Guided care | Built G1, G2, G5, G7, G8, S3a, S4a, S6a. Planned G3 trials, G4 autopilot, G6 wizard apply (S6b), G9, i18n |
| 18 | Unified network state | Built S0-S14, N1-N3. Planned N4, observation and file-change buckets |
| 19 | One-button setup and mesh | Built OB0-OB2, OB4-OB6, MJ1, MC1 (L11, L12 passed). Fixed 2026-12-10: no-cable Check signal button + stp folded into armed apply (retest); no-peer state + no-cable refusal names radios off (retest). Open: second-AP proof (OB2), live unplug test, LB5. Closed OB3 |
| 20 | AP-only mode | Built AO0-AO7, AE1-AE4 (lab UI retest passed). Open: L8 on a fresh unenrolled device |
| 21 | DFS channels | Built DFS1-DFS3, IN1-IN3, G4-lite (IN4 superseded); L2a and L2c passed. Open L2b. Planned G0-G3, G5, G6, O3 online check |
| 22 | Connections | Built C0-C9, C3p, N3. Open F-1 (refresh) |
| 23 | Map | Built M1-M6, WD1-WD6 (L17 passed) |
| 24 | Security and accounts | Built TOTP, read-only API tokens, first-run setup, key rotation |
| 25 | Windows app and release | Built W1, W2, W4-W6. Open W3 (owner PC check). Planned updater, signing, tray, winget |
| 26 | Faster routing | Built NO0-NO3. Planned NO4 (NSS/SFE) |
| 27 | AP speed test | Built (L16 passed). Open: cabled-pair link word retest |
| 28 | UI | Built one interface (no Simple/Expert switch), Ctrl+K, PWA. All tabs, Fine-tune and card conversion built; switch removed 2026-12-27 (Always open Fine-tune in Appearance). README and docs images retaken 2026-12-27. Open NB4 leftovers (UX11, UX12, UX15) |
| 29 | Dual WAN | D1, D3, D4 built. Open D5 (lab UI run). Planned D2 |

Retired numbers: 2, 6, 16. Code does not cite them. Section 8 is in section 12, and section 9 is in section 14.

## 1. Device management

Scope: alerts, roles, audit log, backups, HTTPS, find-this-device, board facts. User page: [features/devices.md](docs/features/devices.md).

- Status: Built. Device Health card shows hottest temperature (scheduled check stores it; warn 10 °C under the sensor limit, else 80 °C; also on Home and Devices lists; lab hardware read pending). Alerts to ntfy and Gotify, roles, audit, encrypted backups, optional device HTTPS certificate, find this device (blink), board facts (S14). Audit 2026-12-09 fixes (also: build-server upstream host check, masked chat IDs in audit, token /me, graceful shutdown wait; web: Wi-Fi add submit, 4xx no-poll, dialog stack, route splitting; web minors: useDialog on custom modals, remove-device error retention, useUIPrefs save ordering, NetworkPlan/SetupPreview unmount timer guards, ApiTokens revoke lock, parallel DevicePage loads; backend minors: hashed guest_pass_keys.chat_id, locate claimDirectOp, VLAN AP finish status guard, dedicated monitor advisory-lock conn, session rotation on password change, HA/MQTT link-local dial block, placeholder DB password refusal, rows.Err sweep; CI: trust-gated self-hosted runner policy, PR validate split into parallel go + web jobs (perf/ci-split-validate), SHA-pinned actions, Node 26 alignment): one live device-write lock for direct handlers, crash recovery for VLAN/guest runs, key rotation covers every sealed column. Lab minors 2026-12-10: add-device duplicate text once, Escape dismisses the leave prompt, link-local alert wording. Find this device is in More actions in Simple mode. Audit M7: pollers share one pooled SSH login per device (no per-poll dropbear log lines). Broken-device round: a stuck command ends at its time limit and no longer stops monitoring; a check that uses its whole time limit is still recorded (degraded), and background reads are stored after slow reads; faults: `scripts/virtual-lab-faults.sh`.
- Password prompts (2026-12-26): signed-in admin re-enters their password only for factory reset, restore, own-password change and turning off two-step login. All other prompts removed (server + UI); typed device names stay. Virtual-lab UI run open.
- Device password (2026-12-23): making a password works on OpenWrt 25.12 (it failed before), and a damaged `/etc/shadow` is detected and repaired. Virtual-device run passed; lab hardware run open.
- CI runner watchdog (2026-12-12): PC Scheduled Task restarts Docker Desktop/WSL/runner services; built, untested on the PC. See docs/dev/development.md.
- Open: none.
- Planned: SSH key rotation (1c), device reset (1d).
- Design: [device-data.md](docs/dev/device-data.md).

## 3. Safe change workflow

Scope: preview diff, backup, apply, rollback, read-back, confirm, undo, audit. User page: [features/backups-and-settings.md](docs/features/backups-and-settings.md).
- Snapshots keep their own per-device limit (5-500, default 100, Settings > Schedules). Backups keep a separate 1-20 limit per source (scheduled, manual, before a change). Backups carry a restore-point label (`device_backups.reason`, "Before firmware X") shown in the list and the restore dialog; config diff vs now still open.

- Status: Built. Rollback is 60 s for normal writes.
- Next: none.
- Design: [design/settings.md](docs/dev/design/settings.md).

## 4. Encryption key rotation

Scope: rotate the encryption key and re-seal stored secrets. Protect the key. Procedure in [operations](docs/operations.md#protect-the-encryption-key).

- Status: Built (`rotate_key.go`). SSH key rotation is planned (see §1). Startup opens one sealed row and logs the key source (`OPENMANAGE_ENCRYPTION_KEY` or the key file); a wrong key or an unreadable key file logs and marks health degraded, and an unreadable key file shows a warning on Home. Dry run and real run report the same columns. The rotation tool reads the old key from an environment variable, not the key file.

## 5. Firmware

Scope: upgrade plans, checked images, desired package sets (5a-5d), staged rollout with one canary. User page: [features/firmware.md](docs/features/firmware.md).

- Status: Built. Package sets 5a-5d, plans, flash, rollout. Fixed: old version and "Update ready" stayed after an upgrade (lab run pending). A busy build server is waited out (retry, queue position, resume after restart). Qualification needs physical hardware within 365 days. Build-server text points to the device Firmware tab. Expert build-server address field on the device Firmware tab. Flash minors 2026-12-10: RAM shortfall names free and needed memory, ABI-version renames (`libgcc1` to `libgcc`) are not losses, the package diff compares installed names, and the plan points to the release list. Extra packages tab is visible in Simple mode (fix/package-install-entry). Install by name from the device feed on Extra packages and Software; the upgrade guard now reads apk 3 numbered plans (lab run pending). Test findings fixed 2026-12-23: snapshot builds are a plan blocker (never "Latest"), dashed ABI library names are kept, no Wi-Fi offer without a radio, never-checked devices are not called working. x86/sdcard images are picked by boot type and file system (lab flash pending); the build server can be turned off once on. Radio-less devices are detected from sysfs and config. Extra packages row actions answer in place; Install is a dialog; Needs reinstalling shows again (fix/package-row-actions).
- Lab AX23: single-device update 25.12.6 to 25.12.7 through the UI passed (2026-12-23); settings and packages kept.
- Open: build-server opt-in and staged plan run on real hardware (suite F). Physical qualification record.
- Planned: self-hosted ASU mode (2a).
- Design: [design/firmware.md](docs/dev/design/firmware.md).

## 7. RADIUS

Scope: built-in RADIUS server for WPA2-Enterprise. User page: [features/radius.md](docs/features/radius.md). Setup: [radius.md](docs/radius.md).

- Status: Built, lab stage. Off until an administrator turns it on in the Wi-Fi users tab (or `OPENMANAGE_RADIUS_LISTEN` is set). EAP-TTLS only. Wi-Fi users tab holds the RADIUS section.
- Open: Android and Windows client tests.
- Planned: MAC auth, AP push, dynamic VLAN.
- Design: none yet. Setup notes are in [radius.md](docs/radius.md).

## 10. VLANs

Scope: VLAN plans, purposes, tagged path tests, mDNS reflector, AP guest zone. User page: [features/vlans.md](docs/features/vlans.md).

- Status: Built V1-V7. V9 (mDNS reflector) and V10 (AP guest zone) are on under the open `vlan2` gate. V8 switch planner is closed. Path-test LAN-drop copy is state-aware and names the device.
- Open: lab rows for V9 and V10 on a Wi-Fi AP. Path test on real hardware.
- Planned: firewall editor, V6, V11, per-passphrase VLAN, dnsmasq split.
- Design: [design/vlans.md](docs/dev/design/vlans.md).

## 11. Addresses (IPAM)

Scope: address inventory, reservations, conflicts, stale cleanup. User page: [features/addresses.md](docs/features/addresses.md).

- Status: Built I1-I5, I2b, I3b, device type icon and maker logo beside names in the address lists, B4 Wake on LAN (behind default-closed `wolUnlocked` gate until lab UI pass), B5 full IEEE OUI list bundled offline. One device on cable and Wi-Fi, old neighbour entries (moved devices, earlier private MACs on reserved addresses), and one name on a board's two ports, are not reported as conflicts. Automatic rules I3b, I5 and stale removal are opt-in per router, off by default. Part 0 and P1-P10 are in the design doc. Check my addresses says it is not fully checked while no DHCP host is marked.
- Open: P9 real-device test.
- Planned: IPAM v2 (Part 0, A1-A4, B2-B4, C1-C3), new-device alerts, rogue DHCP, DHCP options, wake-on-LAN.
- Design: [design/addresses.md](docs/dev/design/addresses.md).

## 12. Wi-Fi

Scope: roaming, usteer, channel calibration, advisor, schedules, Wi-Fi quality. User page: [features/wifi.md](docs/features/wifi.md).

- Status: Built R1-R6, R8-R12, QS1-QS4 (QS2 lab row open). Room calibration Capture reads every AP live and says which heard the phone (real-phone walk open). Auto-package swap PS0-PS5 is built. Clarified nrsyncd Extra packages guidance and direct route. Wi-Fi users tab holds RADIUS. Steering apply says why it is off, and is off when every AP already has the saved setup. Save buttons for stored values are off until something changes. Each roaming finding opens its own fix in its card (lab real-AP row open). No usteer threshold advice while clients both bounce and cling. Channel congestion card reads stored scans. "Never add roaming" holds for every roaming finding, count and writer (real-AP usteer `ssid_list` check open). Ping-pong warnings and bounce flags ignore mobile devices (phones, tablets, laptops) and only check static devices.
- Audit W5/W6 (PR 1241): smart-home preset runs through the staged apply, one AP at a time, never downgrades an existing network, 5/6 GHz stop is opt-in; all feed installs share one space and no-partial-upgrade guard. Lab pending.
- Open: real-AP tests R1-R9, R1b, R9 rollback. Auto-package swap lab run (waits on L12). Quality QS2. Auto fixes: guest keys reload only, auto channel change window (lab proof pending).
- Planned: R7 Zigbee presence hints, usteer threshold changes (4c).
- usteer setup: state shows "Not checked" until the device answers; a timeout names its step; nrsyncd installs without the feed. Apply runs APs in parallel; a nrsyncd that cannot start says why instead of hanging. Real-AP proof open.
- 5 GHz steering: OpenManage asks clients on 2.4 with good signal every 30 s, records each answer and reason (client drawer > Roams). usteer no longer disconnects without hard kick; 2.4 GHz power advice. Leftover client entries on a previous AP no longer count as moves (real-AP proof open). Real-AP walk test open (failed on v0.12.5).
- Fixed 2026-12-10: "Apply suggested value" sent extra fields, server rejected ("invalid tuning request"); UI now sends only setting, new_value, reason; demo mirrors strict check.
- Built: device detail drawer on Wi-Fi Clients (Signal, Roams, Data tabs; Sites opt-in tab built, lab run open). Client and access point names are links. Site names (AdGuard Home, Pi-hole 6+): owner labels instead of bare addresses and hosting names, CNAME-aware router log, name-source notice, optional AdGuard Home query log, 5-minute recording; lab run and real AdGuard check open. Disconnect (kick) a connected client from Wi-Fi Clients and device page. Lab run pending (needs the AX23 temp password); ban not tested.
- Built: band and channel next to each Wi-Fi client, from the client poll. Real-AP check open.
- Design: [design/wifi.md](docs/dev/design/wifi.md).

## 13. Bandwidth and usage

Scope: usage tracking, live connections, destination map, country blocking. User pages: [features/usage.md](docs/features/usage.md), [features/live-connections.md](docs/features/live-connections.md).

- Status: Built usage tracking (B0 code). Non-WAN port down/up swapped to client view. Live connections show destination names (DNS log, PTR fallback). B3a and B3b live connections built (L5 passed) under **Map > Live connections**. B3c destination map built with the embedded DB-IP Lite IPv4 database; the monthly `update-geoip` workflow opens a PR when the DB-IP file changes. Country blocking built and gate open after L18 passed (2026-12-20) in the same **Map > Live connections** tab: OpenManage keeps the country list, the router gets runtime nftables rules, preview warns about CDN breakage. Large-set spike: US 156,442 CIDRs, 4.5 s apply, about 17 MB router memory. Open: B0 on OpenWrt 24.10, B2a.
- Design: [design/bandwidth.md](docs/dev/design/bandwidth.md), [design/geo-block.md](docs/dev/design/geo-block.md).
- Internet health history (feat/internet-health): built on Usage; minute pings, outage durations, 7 days. Design: [design/internet-health.md](docs/dev/design/internet-health.md). Internet health v2 (verdict, graded tiles, good-for, strip, events, `TimeChart`) done. Minors fixed (placement, short history, no-router hint, CGNAT wording, degraded cause). Open: dual WAN "Line" picker; move the card into the Internet hub (H2) when it merges.

## 14. Central settings

Scope: settings catalog, editor, device Settings tab, fleet settings and drift. User page: [features/backups-and-settings.md](docs/features/backups-and-settings.md).

- Status: Built S1 and the device Settings tab (partial). L19 Storage, Lights and Status > Services (start, stop, restart, boot on or off) built 2026-12-08/09 (lab UI run 2026-12-08: edit and delete of anonymous sections, Lights edit and Find this device fixed in fix/section-refs; Storage Add mount point on a device with no fstab now creates the file; lab retest pending). Services fix (fix/service-status): instance-less services (firewall, sqm) show Active with Restart; Activity names service + action. L12 IPv6 + Simple Internet/Local cards, L17 zones, server-enforced reconnect tick built 2026-12-08 (lab UI run found 2 Blockers, fixed in fix/zone-guards: zone guards resolve anonymous cfg IDs, list read-back compares by entries; lab retest pending). Status, Scheduled tasks and Startup read the device on open (feat/status-auto-read; virtual lab). Status tab fix (fix/status-connections-empty): Connections says why an access point reads near zero; Counters lists fw4 rule counters (was always empty).
- Write audit W2/W3/W7 fixed (fix/device-lock-reset-guard): one writer per device, factory reset needs backup + at-device tick, critical services guarded. Lab UI retest pending.
- Status light (L19): built 2026-12-12; gate `ledStatusUnlocked` open 2026-12-14 (lab UI run passed on router + AP). [Design](docs/dev/design/led-status.md), [user page](docs/features/status-light.md).
- Auto-admin fixes (audit 2026-12-15 M2, M5, M6): watchcat real 3-restart cap + several hosts + WAN restart first; alerts need 2 bad checks and skip planned work; router flash needs WAN, ping and DNS. Lab retest pending.
- L20 scheduled tasks + startup script (rc.local) built 2026-12-09 (Settings > Scheduled tasks, Settings > Startup; lab UI run pending); `firewall.user` still skipped, see [settings design 5.11](docs/dev/design/settings.md). UPnP page built 2026-12-09 (lab pending). 12-09 fix: stock named section found by type, real 409 reason shown, UPnP/DDNS install card, service state re-read after settle, WireGuard check route, global options on Interfaces.
- Dynamic DNS page built 2026-12-09 (lab pending); password uses the existing sealed Device secrets path.
- Zone forwarding, NAT and IP sets built 2026-12-09 (L18; lab pending).
- L13 global options (ULA prefix, steering flows) built 2026-12-09 (lab pending).
- WireGuard interface, peers and guards built 2026-12-09 (L21; lab pending). Key generation (sealed), peer status and the wg check built the same day. wireguard-tools install built (typed device name). Open: lab test. 12-09 lab fixes: peer key accepts = and +, key card for a fresh tunnel, install brings the tunnel up, firewall Start no longer waits on the SSH pipe, rule edit keeps an unset zone, Port forwarding asks which device is the router, 390 px stack gap guard (lab retest pending). Minors done: Off/On in review values, DDNS enable label, WG hint, unreachable device text. Follow-up (fix/wg-minors): WG add-network fields hidden, reconnect note in Review changes, install cards only on router-like devices, peer public key kept after apply. Dropped: rule-edit history verb (source not found); Simple keeps the Expert hint.
- Open: W1, W3, W4, S4, F2-F4, T (template). Fleet settings and drift run on two devices. Find chat ID returns 200 with an empty list when no chats.
- DNS speed test and DNS leak check in Health > Diagnostics, with live progress and the cause of a port 53 takeover (built; virtual lab; real network retest pending). [Design](docs/dev/design/dns-tools.md).
- Planned: raw UCI writes, editor rework (safety PRs A-D), batch split.
- Design: [design/settings.md](docs/dev/design/settings.md). LuCI parity table is in that file.

## 15. Guest Wi-Fi

Scope: QR codes, shared guest network, temporary guest keys, bot-created guest network. User page: [features/guest-wifi.md](docs/features/guest-wifi.md).

- Status: Built E1-E3, E5 (QR, shared network, temporary keys, guest VLAN). Bot-created network E4 is built and its gate `guestBotCreate` is open. Shared guest form ticks no device by itself, a device is done only when broadcasting, any network or radio that is on but silent raises an alert with a Repair button, and a radio nobody is on is restarted by itself (at most twice), Remove refreshes after create, and the QR card counts devices, not radios. Access points also listen for each other on idle radios (quiet hours, health check) and warn when a neighbour that used to hear one no longer does; real-hardware run open.
- E4 lab row passed with a real bot token. Open: suite E items for QR download and temporary keys.
- Design: [design/guest-wifi.md](docs/dev/design/guest-wifi.md).

## 17. Guided care

Scope: attention cards, optimize cards, verdicts. Design: [design/guided-care.md](docs/dev/design/guided-care.md).

- Status: Built G1 attention, G2 optimize, G5 coverage, G7 diagnosis and runbooks, G8 Simple mode, S3a home score, S4a weekly digest, S6a guest readiness.
- Planned: G3 trials (needs a week of S3a data), G4 autopilot, G6 wizard apply (S6b), G9, i18n. Decisions D1-D7 in the design doc.

## 18. Unified network state

Scope: one state store that consumers read. Rules: [device-data.md](docs/dev/device-data.md).

- Status: Built S0-S14 (S13 = store coverage guard test), N1-N3. A device that refuses the sign-in is Degraded, not Online; Wi-Fi pages show Degraded as itself.
- Planned: N4 (retire fetch paths), `device_observations` and `device_file_changes` buckets.

## 19. One-button setup and mesh

Scope: four-step AP setup, router setup, SQM offer, Link by Wi-Fi, mesh join, no-cable mesh. User pages: [features/mesh.md](docs/features/mesh.md), [features/smart-queue.md](docs/features/smart-queue.md). Design: [design/one-button-setup.md](docs/dev/design/one-button-setup.md).

- Status: Built OB0-OB2, MC1 (SAE-only mesh). Closed: OB3 fresh router setup (fresh check no longer needs 192.168.1.1, 25.12 CIDR list parsed, Check again reads live, failed step named, device page card shows without a stored key; cabled hardware run pending). Open gates: OB4 and OB5 (SQM, `sqmUnlocked`), OB6 (Link by Wi-Fi, 5 min rollback), MJ1-MJ3 (mesh join). A router with Wi-Fi radios can be a mesh node, also in the Add device wizard partner list (`node_ids` from the server).
- Settings-write audit 2026-12-15 (fix/apply-internet-check): W1 internet check around network/firewall/SQM applies and W4 restore safety backup + post-restore health built; W8 router LAN move refuses while static devices point at the old address (built); lab/virtual lab run pending. Auto-health minors (fix/health-judge-backup-overdue): gateway read via PPPoE peer, modem silence is info when internet works, loss and slow follow stored samples, overdue scheduled backup warning. People: Disable asks first (fix/people-disable-confirm).
- SQM night tune (feat/sqm-night-tune): Find best settings (pause SQM, measure, try 95/90/85%, suggest, apply) and night tune (Auto only, opt-in, restores on any failure); tests with SQM on marked shaped and ignored. Lab UI run pending.
- SQM night tune minors 2026-12-12: the offer card shows **Open the tuner** when smart queue is on, a shaped speed test is stored in history and marked "capped by smart queue" (not "already smooth"), the settings history wraps at phone width and groups a night run under one **Smart queue test** row, the tuner says so when only shaped tests exist, and the WAN interface falls back to the DSA port name.
- SQM fix (fix/sqm-check-now): speed test 4 parallel streams (low rates on fast lines), tuner current rate from live config, no cut on cumulative drops, Check now reads device live; Usteer Refresh reads devices. L11 (SQM) and L12 (Link by Wi-Fi, LM1-LM4 fixed) passed. Open: live multi-AP unplug test for SAE mesh, LB5 (refresh reads installed packages), second-AP proof for OB2.
- Wi-Fi link signal check scans radios with devices connected again (fix/wifi-link-check).
- SQM speed test (fix/sqm-speedtest, 2026-12-14): timed steady-state test (6 down / 4 up streams, ramp dropped); virtual lab `scripts/speedtest-lab.sh` proves ~191 of 200 Mbit/s. Hosts ordered by ping, 1 GB files, skipped hosts recorded (his auto tests all hit far OVH with a 1.25 MB file: 43-70 Mbit/s). Rate-lowering guards stay as in #1216. Prod must run this build; a test taken with SQM on still reads the cap.
- SQM quiet hours (feat/sqm-quiet-hours, 2026-12-15, stacked on fix/sqm-speedtest): night tune starts in the learned quietest 3 h from WAN usage history (default, falls back to fixed hour until ~3 days of data); Expert busy-limit field per device. Lab UI pass pending.
- SQM admin checks (feat/sqm-admin-checks, 2026-12-16): night run uses the median of 3 baseline tests, checks device CPU load and shaping ceiling before changing anything, and rechecks after applying (reverts on slower line, more lag or CPU overload); Expert plan speed (migration 129) and far-host rule stop auto-lowering on untrusted tests. Lab UI pass pending.
- SQM speed test on the device (feat/sqm-router-speedtest, 2026-12-17): tests run on the router (uclient-fetch, WAN counters), not the app host; Cloudflare capped at 25 MB; app-host fallback only without uclient-fetch. Tuner Check now takes a live on-device test. Lab run (virtual OpenWrt + lab router) pending; Home card (1256) can reuse `sqmSpeedTest`.
- Live WAN detect (fix/live-wan-detect, 2026-12-17): on-device speed test and tuner path check read the WAN device live from the device (PPPoE, DHCP, VLAN) and store it (`network / wan live`); stored config is a fallback, so a fresh enrol works without a config read. Lab fresh-enrol UI run passed 2026-12-18 (router: Test speed + tuner Check now, no WAN-not-found).
- Speed test upload (fix/speedtest-upload, 2026-12-30): a download-only fall-back server no longer loses the upload figure (measured against Cloudflare), and the device test records why a server was skipped. Lab router run pending.
- Router upload test (fix/router-upload-test, 2026-12-17): uclient-fetch HTTPS POST >64 KB fails on OpenWrt 25.12; script now tries curl, uclient HTTPS, uclient plain HTTP, openssl s_client, verified by WAN tx_bytes. Lab UI run pending.
- SQM upload fix 2026-12-20: a failed upload probe is reported as not measured instead of a near-zero speed; curl skips Expect, upload streams retry, and the test uses 6 upload streams with 8 MB per request for curl/openssl and 4 MB for uclient-fetch.
- SQM offer minors 2026-12-12: **Check again** runs the live check, a stale queue interface shows **Fix** with the old and new interface, the result screen shows the measured Mbit/s down and up, and the speed-test text names the app-host path.
- Note: Link by Wi-Fi uses a 5 min rollback window, not 60 s. A new link run clears the old undo message; mesh undo restores the bridge STP. The Undo button shows its own "Undoing Wi-Fi link…" label, and the old success text clears as soon as the undo starts.

## 20. AP-only mode

Scope: manage OpenWrt access points without a router. User page: [features/ap-only.md](docs/features/ap-only.md). Design: [design/ap-only-mode.md](docs/dev/design/ap-only-mode.md).

- Status: Built AO0-AO7 and AE1-AE4, gate `apOnly` open.
- Lab UI retest on the AX23 and router passed. Open: L8 with a fresh unenrolled device. Sweep-prefer deferred.

## 21. DFS channels

Scope: DFS channel allow, country rules. User page: [features/dfs-channels.md](docs/features/dfs-channels.md). Design: [design/dfs.md](docs/dev/design/dfs.md).

- Status: Built DFS1-DFS3, IN1-IN3, G4-lite regulatory fix (replaces IN4). Gate `dfs` open.
- L2a (DE) and L2c (IN with G4-lite) passed. Open: L2b revert-timer proof. Planned: G0-G3, G5, G6, weekly online check (O3). Owner tasks O1-O3 (see Next).

## 22. Connections

Scope: what is connected to what, ask cards, probe, path test. User page: [features/live-connections.md](docs/features/live-connections.md). Design: [design/connections.md](docs/dev/design/connections.md).

- Status: Built C0-C9, C3p, and N3 (Check connections).
- Open: none (suite F-1 live read on connection add passed lab UI re-run 2026-12-13).
- Infrastructure view (built, lab run open): Topology card tab with Board and Tree drawings, filters, port icons everywhere, WAN speed, tunnels, saved link-change log (migration 117), channel label. Design: design/connections.md section 9. Drag-to-correct built (admins drag a device or switch onto a port or switch, or use Move; saves "You set this" with Undo). Topology and Infrastructure views stay synced via store-only reloads on toggle and switch/link edits. Network map detail: A1-A4 built (hop facts, link labels, link detail drawer, cheap speed-change history). **+N more** on the Topology graph opens the hidden clients; Tree cards no longer overlap. Next: containers, provider name, lab UI run. Device page Ports card shows link state, idle no-link ports and saved switch (lab UI run passed 2026-12-13).

## 23. Map

Scope: rooms, walls, doors, floors, reach estimate, AP readings. User page: [features/map.md](docs/features/map.md). Design: [design/map.md](docs/dev/design/map.md). Touch tap readout, Place on map notice and empty-poll warning built 2026-12-14 (lab UI pass 2026-12-14, router).

- Status: Built M1-M6, WD1-WD6. Added 2D open-door/open-wall diffraction grid (bounded), AP `room_id` ownership in Inspector, and AP-room reach grading. Reach summary shows real band distances; Done stays put while saving. Reach fix (fix/signal-estimate): fit/nudge/links use the AP's RF origin, per-AP nearest portals, grid never dropped on big plans. Reach v2 (ext/reach-model-v2): oblique wall penalty, knife-edge diffraction loss, multi-hop dominant-path vertex graph, fit `n` capped at 2.8. Wall reflections (2 bounces, ITU-R P.2040) and room colour mask fix (feat/reach-reflections).
- L17 AP-to-AP readings passed.

## 24. Security and accounts

Scope: sign-in, two-step login, read-only API tokens (rate limit, last-used address, use audit), roles, audit, first-run setup. MCP server for agents: later, read-only first. User page: [features/security.md](docs/features/security.md).

- Status: Built.
- Open: suite C minor items (see [testing](docs/dev/testing.md)).

## 25. Windows app and release

Scope: portable zip, installer, service mode. Design: [design/windows-app.md](docs/dev/design/windows-app.md). Release steps: [release.md](docs/dev/release.md).

- Status: Built W1, W2, W4-W6. W7-W10 status not verified in this pass.
- Open: W3 (Windows exe on the owner PC).
- Planned: updater sidecar, silent update, code signing, tray, winget.

## 26. Faster routing

Scope: flow offload on MediaTek PPE. Design: [design/offload.md](docs/dev/design/offload.md).

- Status: Built NO0-NO3.
- Planned: NO4 (NSS and SFE).

## 27. AP speed test

Scope: AP-to-AP throughput test. User page: [features/ap-speed-test.md](docs/features/ap-speed-test.md). Design: [design/ap-speed-test.md](docs/dev/design/ap-speed-test.md).

- Status: Built, gate `apSpeed` open.
- L16 passed. Open: retest of the link word for a cabled pair.
- Diagnostics: path test, port check, packet size and this speed test are in Health & logs (virtual lab passed; real devices not tested). Design: [design/diagnostics.md](docs/dev/design/diagnostics.md).

## 28. UI

Scope: Simple and Expert modes, command palette, PWA, layout rules. Rules: [dev/ui.md](docs/dev/ui.md). Mockups: [docs/mockups](docs/mockups/).

- Status: Built. One interface with Fine-tune, Ctrl+K, PWA (NB6). Demo backend rejects unknown request fields from a schema generated from the server structs.
- Open: NB4 leftovers (UX11, UX12, UX15). Lab row L9 (PWA on a real phone).
- Task hubs (option B picked 2026-12-12): [design/task-hubs.md](docs/dev/design/task-hubs.md), H0-H6 built; lab UI run open.
- Open findings from suite runs are listed in [testing](docs/dev/testing.md).
- UI test pass 2026-12-25: statuses say "Not checked" without a reading; one needs-you count; phone tables as cards; reservations list; one message box, table and date style; one 9-step font scale with a CI gate; click targets of 24 px or more, heading levels in order; one title scale, table padding and button height; phone top bar 44 px; dialogs fit and return focus.
- UI polish 2026-12-16: client type icons and maker labels, plain setup disclosures, backup row menu on phones, toast success messages, kit spacing tokens.
- Long actions (built 2026-12-27): progress per device with step, time and usual time for Apply to APs, mesh link, guest network, AP speed test, SQM tuner, backup and package installs. Also firmware, package swap, restore and Wi-Fi runs (2026-12-28; real devices not tested). Next: app update, reach readings, geo block, SQM speed test.
- Page polish 2026-12-16: task hub headers no longer repeat the page and tab name; Mesh & extend KPI tiles use a grid; Settings schedules use a balanced 2x2 grid; Simple subtitles match visible tabs; read-source wording is plain.
- UI followups 2026-12-17: Home redesign (network picture hero, compact Internet health bars, connected devices with type icons and maker badges, speed card in the side column); status light rows aligned; Internet health moved to Health & logs > Checks; Segments renamed VLAN and Path test moved to Local network; Time and NTP card redesigned; maker badges on client lists.
- Internet tab redesign 2026-12-20: Connection status summary + details; Dual WAN active line/health + line order; Speed & smart queue status hero + three steps + Find best settings; Dynamic DNS install beside entries; IPv6 prefix cards + settings table.
- Client brand logos 2026-12-20: full IEEE OUI database bundled offline (MA-L, MA-M, MA-S); brand logos replace letter badges for common makers; maker and badge shown on Wi-Fi clients, Home, device pages, Usage, Map, topology, IPAM holders and ping sweep.
- Mesh wpad check compares package + upstream release, not the `-rN` revision (snapshot r7 vs stable r9 now match); a different release says "update firmware first", no dead-end button.
- wpad swap no longer dead-ends when the installed build left the feed: rollback uses the feed's build of the same package (apk exact fetch now fails its file check so the fallback runs).
- Simple mode: Link by Wi-Fi card (auto wpad swap) now shown under the VLAN wizard.
- Minor findings from the 2026-12-09 lab runs: plain review text, one Activity row per change, Expert-only hints, WireGuard peer cards, mesh members done; Services S3/S5/S6, release picker grouping, VLAN and rollout leftovers open.
- Waits (feat/wait-spinners): every wait shows a spinner and ends in a result, error or timeout; guard `web/src/waits.test.ts`. Virtual lab only.
- Appearance (Settings > Appearance): background White, Gray, Navy, Black; highlight color Standard, Blue, Teal, Purple, Pink. Gray keeps buttons lighter than cards, with darker edges.

## 29. Dual WAN

Scope: second internet connection, failover (default) and load balance, via `mwan3`. Design: [design/dual-wan.md](docs/dev/design/dual-wan.md).

- Status: D1, D2 live status (`ubus call mwan3 status`), D3, D4 built; minor fixes and generic guards added. Open D5 (lab UI run). Gate `dualWanUnlocked` closed until the lab UI run passes.
- Home speed card (feat/home-speed-card): last test + live **Test speed** on Home; built, lab UI run open.

## Next

Ordered. Do the first open item first.

1. Lab rows still open, in order: L4 repeat, L2b, L8 (fresh device), L6 on a Wi-Fi-linked AP, L10, L15, L1 (steps 4, 9), L9. Each row must pass before its gate opens. See [testing](docs/dev/testing.md).
2. Open findings: LB5 (refresh does not read installed packages), suite D-1 (add the router as DHCP server), D-2 (SQM fields), E-1 to E-3, E-5.
3. Owner tasks: production deploy and verification. Make GHCR public and check cosign. Review license terms and the commercial license copy. Windows exe check (W3). DFS O1-O3. Switch OK for L1. Spare device for L8.
4. Public-repo readiness scan, then make the repo public.

## Idea pool

Zigbee presence from Home Assistant. Schedules for guest keys. Wake-on-LAN from the Addresses page. Wi-Fi 6 downgrade warnings. Per-device DHCP options.
- Wi-Fi schedule cron waits on a pending rpcd rollback snapshot (fix/wifi-schedule-guard, audit n7); schedule switch restarts the radio, noted in the user page (m9). Lab pending.
- Restore dialog warns when the backup's LAN address differs (fix/restore-lan-preview, audit n3; GET .../restore-preview reads only the archived lan ipaddr/proto). UI e2e + mockup compare pending.
- Auto channel scans lightly used radios again (Check now and hourly); real-AP proof open.
- Auto channel skips DFS channels with repeated recent radar (fix/auto-channel-history, audit m6 part). m6 2.4 GHz plan and m7 peak-hour weighting not built.
- Sidebar Devices badge counts devices with attention items, not items (fix/sidebar-devices-badge, 12-15 finding 3).
- Wi-Fi software swap callout shows connected devices per access point (fix/wifi-swap-clients, audit m8 part; `meshWpadNode.clients` from `wifi_client_state`). A scheduled "tonight" run is not built (needs a scheduler for device jobs).
