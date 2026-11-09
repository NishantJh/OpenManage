# OpenManage plan

Roadmap and source of truth for what to build next. Keep it short. Work not mapped here gets a plan entry first. Detail and rationale: [docs/plan-details.md](docs/plan-details.md) (headings match this file).

## Goal

One interface for a home or small network with several OpenWrt devices. It must beat opening LuCI on each device:

- **See everything in one place:** health, clients, addresses, firmware, settings.
- **Change many devices safely:** one preview, one confirmation, per-device rollback and undo.
- **Manage without LuCI:** interfaces, DHCP, DNS and Wireless are the LuCI pages used most (Nishant, 2026-11-09). Same flow for one device or a chosen set.
- **Improve the network:** suggest changes from real data; the user approves each one.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No device agent, Redis or extra service without a measured need. Device packages (usteer, nlbwmon, lldpd, full wpad) are optional, per device, installed only on request.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules (limited, audited, undoable).
- **Never break connectivity without opt-in.** SSIDs and passphrases never change, and clients are never forced to rejoin, without explicit opt-in.
- **Typed operations only.** The browser never sends shell commands.
- **Built features stay.** No built feature is removed; its UI place may move (Nishant, 2026-11-04).

Production: Docker Compose in a Proxmox LXC. WSL2 and the OpenWrt lab are test environments.

## Order of work

Section numbers are stable references used by code comments; they do not set the order.

| # | Pillar | Sections | Status | Next |
|---|---|---|---|---|
| 1 | Device management | 0-4, 6 | Done, except listed items | Real-device check |
| 2 | Firmware updates | 5 | Single-device path and rollout built | AX23 flash done 2026-11-05; next: LuCI-after-flash fix, recovery drill, rollout |
| 3 | IP addresses (IPAM) | 11 | I1-I5 built | Real-router check |
| 4 | Wi-Fi roaming and floor plan | 8, 12 | R1-R8 built; R9 built, unvalidated | R9 change/revert check, real-AP check, calibration |
| 5 | Guest Wi-Fi | 15 | E1-E3d built; E3c/E3d behind the documented opt-ins | Real Telegram bot test, then E4 |
| 6 | Bandwidth and flow tracking | 13 | B0 probe built; B1a-B1c built (interface counters, per-client Wi-Fi bytes, hourly rollups, `GET /api/usage[/clients]`, opt-in, Usage page) | Run B0 on devices; B2, B3 |
| 6b | UI redesign | all | Design done: [docs/ui-v2/design-system.md](docs/ui-v2/design-system.md); U0-U4 done 2026-11-09 (demo data, tokens, light/font/toggle, kit, shell); slices U5-U13 | Nishant assigns the next slice (handover in docs/ui-v2/HANDOVER.md) |
| 7 | Central settings | 9, 14 | Per-device viewer and batch writes built; C1 checks, C1b dismiss, C1c fixes, C1d undo, C1e undo everywhere, C1f mesh-off check, S1 fleet safe keys built | Opus review, S2 drift, S3 Wi-Fi + R1, S4 secrets; then whole-device settings, subset selection, new-device template |
| 8 | VLANs | 10 | Idea | Design doc |
| 9 | Mobile UI | 16 | Not started | Design; after VLANs |
| 10 | RADIUS (optional add-on) | 7 | Built at lab stage, parked | Nothing until pillar 8 |

**Now (week of 2026-11-02):** debug and validate built features on real devices before new work. The UI v2 pass is built (theme/shell, tabbed Wi-Fi, focused Firmware updates flow, drift review actions); light theme is the default with a dark toggle (6b).

User flow, dependencies between pillars and the target UI menu: see docs/plan-details.md. Key dependencies: Section 9 secret writes come before guest E4 and fleet Wi-Fi profiles; E3 needs a typed non-UCI file operation; E4 is refused on APs until VLANs exist (Nishant, 2026-11-04); R1 is absorbed into pillar 7 so there is one Wi-Fi profile path.

## Shared change workflow (Section 3)

Every device write uses this ("the Section 3 workflow"):

- Preview with a diff; refuse if the device config changed since the preview or another apply is pending.
- Pre-change backup or baseline snapshot.
- Apply via rpcd `uci apply` with a 60 s rollback armed; read back over a fresh SSH connection, then `uci confirm`; otherwise roll back.
- Changes that can drop clients (wireless, network, firewall, management access) need an explicit opt-in tickbox. SSID and encryption fields stay locked until unlocked.
- Multi-device changes go device by device, at most two at a time, stop at first failure; each device keeps its own rollback and undo.
- Every step audited. Secrets never logged.

## 1. Device management (Sections 0-4, 6)

Done: OM-SAF-02 closed, HTTPS documented default (docs/https.md; 2026-11-05); device Activity window (in-memory log of commands run on a device; fixed command text and outcome only, never input or output; 2026-11-05); browser tab icon (SVG, PNG, ICO, apple-touch, manifest in web/public; 2026-11-05); hardening, enrollment (pinned host key, root password never stored), typed operations and health, encrypted config snapshots with drift detection and batch writes, encrypted backups (retention 1-20, default 5, plus pinned pre-flash; restore needs password), opt-in monitoring, admin/operator/read-only roles; no-Wi-Fi acknowledgement per device (`wifi_absent`, audited; the roaming check and poll warnings skip accepted devices; 2026-11-08).

Open:

- [x] Alert delivery: ntfy or Gotify destination (admin-added, sealed like chat destinations); one message when a device goes offline/degraded and one on recovery; picked under Wi-Fi chat destinations; max 6 per device per hour; names device and status only (2026-11-05).
- [x] Device health detail (2026-11-05): health check now shows RAM, CPU load, temperature, flash, `/tmp`, fixed service list (read-only, warnings; older firmware just omits it).
- [x] Named maintenance operations (2026-11-05): fixed list on the device Overview, no parameters: restart DHCP/DNS, reload firewall, restart Wi-Fi (tickbox), reboot (admin, tickbox + type device name). Audited. Needs a real-device check.

Later: SSH key rotation and revocation; `OPENMANAGE_ENCRYPTION_KEY` rotation (SSH key ciphertext moves to device-bound AAD in the same change).

## 2. Firmware updates (Section 5)

Build and flash a per-device image keeping installed packages, like ASU. Design: [docs/firmware-upgrades.md](docs/firmware-upgrades.md). Always user-started.

Done: inventory; upgrade plan and package diff; single-device prepare and flash (confirm by typing the device name, post-reboot checks); third-party package sources and one-click reinstall; desired package sets with audited revisions and typed removal; staged rollout (drafts, immutable plan preview, hardware qualification, canary-gated controller, dashboard).

Open:

- [x] First physical flash on the Archer AX23 (2026-11-05, Nishant at desk): 25.12.5 → 25.12.6, flash checks OK (went down, came back on pinned key, new release, health, packages, settings). BUT LuCI was missing afterwards (stock-image extras not in the build request); theme install then fails (needs luci-base). Fix needed. Not yet recorded as hardware qualification: needs a recovery drill and evidence (docs/firmware-upgrades.md §6c).
- [x] Built-image check: build manifest vs device inventory before staging; blocks on lost package manager, dropbear, uhttpd, LuCI, wpad, Wi-Fi drivers; other losses need acknowledgement (2026-11-05).
- [x] Test on a real OpenWrt 25.x (apk) device: done by the AX23 flash above.
- [x] Rollout gaps: resume after pause, per-device recovery guidance, failure-path tests (2026-11-05). Real-hardware recovery drill still open (Saturday).
- [x] VM flash test workflow (#149 merged 2026-11-05): supervised run passed (24.10.3 → 24.10.4). VM on 10.254.77.0/24, off the real LAN; helper reinstalled on the runner VM.

Later: self-hosted ASU mode.

Rollout safety invariants: see [docs/agent-details.md](docs/agent-details.md). Core: reuse the single-device flash job, one open job per device, at most two concurrent flashes, no retry after `flash_sent_at`, any warning or failure pauses, fleet flashing needs a current physical-hardware qualification, every flash is an explicit admin action.

## 3. IP addresses (IPAM) (Section 11)

Small address manager. DHCP and DNS stay where they are. Reads leases, static hosts, DNS and ARP; writes reservations as `dhcp` host sections on the OpenWrt device serving DHCP (each subnet attributed to its server; others read-only). Details: [docs/ipam.md](docs/ipam.md).

Done: I1 subnets, pools, address list; in-pool addresses no longer flagged (reservation_in_pool dropped, fixed_ip_in_pool now a note); I2 and I2b conflicts and fixed-IP detection; I3 reservation add/edit/remove via Section 3 workflow; I3b opt-in automatic conflict rule per router (off by default, rate-limited, notified, audited, undoable); I4 label and note per address (admin edit, audited, no device writes).

Open:

- [x] I5 Ask mode: ranges by role, devices tagged with a role, next free address proposed as a reservation (review through the I3 form). Never re-addresses a connected device without the per-change opt-in.
- [x] I5 Auto mode (2026-11-08): opt-in per router; reserves a tagged client's current address only when it is already inside its role range, so a connected device is never moved; shared daily cap, notify, audit, undo; a failed change is not retried. Not yet validated on a real router. Role suggestion built (2026-11-08) from the lease hostname plus a small curated OUI table for common home vendors (no network call; the full IEEE registry is not bundled). Tagging stays a manual, audited click.

Not yet validated: I3, I3b and I5 Auto on a real router.

Rules: writes are user-started or opt-in rules; reservations only to an enrolled OpenWrt DHCP server for its subnets; MAC reveal admin-only and audited. Non-goals: IPv6 planning, WAN addresses, OpenManage as DHCP server, writes to external DNS.

## 4. Wi-Fi roaming and floor plan (Sections 8, 12)

Better roaming, and a floor plan showing where clients are. Wi-Fi stays uniform across APs and radios. Docs: [device-location-map](docs/device-location-map.md), [roaming-profile](docs/roaming-profile.md), [auto-channel](docs/auto-channel-design.md), [wifi-package-upgrade](docs/wifi-package-upgrade.md), [home-assistant](docs/home-assistant.md).

Done: floor plan, opt-in client tracking, roaming history, roaming check; R1 roaming profile (802.11r/k/v, one preview, reconnect opt-in, undo); R1b full wpad upgrade (opkg only); R2/R3 usteer signal and confidence; R4 room time and HA room counts over MQTT; R5 advisor, with roam quality per device type (type guessed from device name).

Open:

- [ ] Validate on real APs (hostapd `get_clients`, usteer, real roam, R1/R1b, R4 with real HA). Configurable roam-history retention built (`roam_history_days`, 1-365, default 30; migration 051; Floor plan tracking panel).
- [x] R6: per-room calibration (fingerprints, k-nearest rooms) and manual room pin for the not-connected dot; built, not yet checked on real APs (2026-11-05).
- [x] R7: Home Assistant placement hints: opt-in, read-only HA WebSocket API, sealed token; HA devices with an area and a matching Wi-Fi MAC become anchor fingerprints (2026-11-05, [docs](docs/home-assistant.md)). Built, not checked against real HA or APs. Zigbee presence hints not built.
- [ ] R9: optional hourly auto channel by congestion for 5/6 GHz, off by default, fleet-coordinated, hysteresis, DFS-safe. Design: [docs/auto-channel-design.md](docs/auto-channel-design.md). Built: planner, `iw` parsers, hourly scheduler, API, revert, and the Auto channel panel on Configuration (confirm box with the drop warning). AX23 25.12.6/apk (2026-11-08): real `iw` and survey parsing works; AP1, AP2 and the AX23 correctly chose to stay (AX23 channel 48, congestion 19.1 vs best other 14.8, not enough gain); AP3 was waiting to confirm channel 157. Still open: observe one applied change with the 60 s rollback and clients rejoining, then a revert.
- [x] R8: learned roaming settings: waits for enough data, suggests the R1 profile with evidence, before/after comparison. Advice only, no migration. Built; not yet checked on real APs. usteer thresholds and TX power not suggested yet. Details: [docs/roaming-learned.md](docs/roaming-learned.md).
- [ ] R1b for apk (25.x).

Rules: usteer and wpad installs are explicit per-device operations; no AP-side signal kicks; MACs keyed-hashed and masked; client data off by default, kept 30 days (map dots 24 h).

## 5. Guest Wi-Fi (Section 15)

Guests join by QR code. Ideas only from the read-only fork NishantJh/openwrt-luci-extras: never change the fork, copy no code. Docs: [docs/guest-wifi-qr.md](docs/guest-wifi-qr.md).

Done: E0 review; E1 QR for an existing guest network (admin/operator, audited, passphrase never shown as text); E2 send QR to Telegram or Discord on explicit action.

Open:

- [ ] E3: `/guestqr <lifetime>` for allowlisted chat IDs; temporary key in guest `wpa_psk_file`, max 6 h. Design: [docs/guest-wifi-e3-design.md](docs/guest-wifi-e3-design.md) (steps E3a file op, E3b opt-in, E3c create/expire, E3d bot). E3a built (`psk_file.go`, fake-device tests; no UI/API yet). E3b built as preview only (`guest_pass.go`, `GET /api/devices/{id}/guest-pass`, panel under the QR panel): shows the psk2 / PMF off / key file switch from the latest snapshot, writes nothing. E3c built behind `OPENMANAGE_GUEST_PASS_KEYS` (2026-11-08): create/list/show/remove temporary keys, sealed at rest, expiry job, through `psk_file.update`; API only (no panel yet). AX23 lab gate passed 2026-11-08: hostapd runs as `network` under ujail, the file must be `0644` in `/etc/hostapd` (`0755`), only a full `wifi down; wifi up` re-reads it, and an empty file is fine. Still off until the code path is reviewed; the guest network must already be on psk2 + PMF off + a key file. E3d built 2026-11-09: opt-in Telegram long polling per destination, sealed chat allowlist with `qr_only`/`qr_and_create`, 5 commands/hour/chat, `/guestqr` and `/guestqr <lifetime> [ssid]`, per-command audit, and a kill switch that stops pollers and removes bot-created keys. UI: Chat destinations (Accept commands, Allowed chats, key-as-text, kill switch). Temporary keys still depend on the E3c flag. Not checked against real Telegram or a real AX23 from the bot path. Next: real bot test, E3c UI list/remove, then E4.
- [ ] E4: bot command that creates a guest network. Needs Section 9 secret writes and a real guest zone (router only until VLANs). Per-device opt-in, create-only, cap 2 per device, expiry, Section 3 workflow, rate limits, audit, kill switch. Full spec in docs/plan-details.md.

Rules: bot tokens and chat IDs are secrets; chat connections outbound only.

## 6. Bandwidth and flow tracking (Section 13)

Design draft: [docs/bandwidth-design.md](docs/bandwidth-design.md) (PR #215; decisions recorded: B1 and B2 both needed, 30-day hourly retention, view-only). Per AP/radio from interface counters; per Wi-Fi client from the client poll; per device via opt-in `nlbwmon`; flows from the connection table. Show offload accuracy against the WAN counter. 30-day rollups in PostgreSQL, off by default, destinations admin-only. Phases B0-B3 in docs/plan-details.md. B0: `scripts/bandwidth-b0-probe.sh` built and stub-tested; main router (25.12.6) measured offload off/on: read WAN from the physical port, not pppoe-wan; nlbwmon sees offloaded traffic. Still to do: AX23, 24.10. B1a built (2026-11-09): setting `usage_tracking_enabled` (off), typed read-only op `interface_counters` every 5 min per device, hourly rows in `usage_hourly` (30 days, migration 056), `GET /api/usage?hours=` (operator+), `DELETE /api/usage` (admin, audited). No UI yet and no 5-minute raw table (hourly only). B1b built (2026-11-09, migration 057): the client poll's hostapd `bytes` counters give per-client up/down hourly rows (`usage_client_hourly`, 30 days, keyed by the client hash, cascade with the client), `GET /api/usage/clients`; needs client tracking plus the usage setting; a client that leaves an AP loses its baseline so reconnects never double count (a reconnect between two polls that has already moved more than the old baseline is undercounted; hostapd reports no association id to tell); not yet checked on a real AP (`bytes` missing in hostapd = client skipped). B1c built (2026-11-09): Usage tab under Devices (`/usage`): admin on/off toggle and delete-data, 24 h/7 d/30 d range, stacked hourly WAN chart, per-port table, top Wi-Fi devices; operator+ only; web-only. Moves to the sidebar in the UI redesign. Next: B2 and B3.

## 6b. UI redesign

Nishant, 2026-11-09: wants the look of two Dribbble dashboards (Salesforce CRM invoice, HR management). Design done 2026-11-09: [docs/ui-v2/design-system.md](docs/ui-v2/design-system.md) with HTML mocks (light default + dark toggle, Plus Jakarta Sans, blue actions + one colour per section, token-only colours). Rev 2 builds on his #272/#273, adds a flow audit (scattered settings, picker pages, Wi-Fi rework, raw activity codes), a Settings page at `/preferences`, section colours, and homes for future features. Build: Sonnet slices U0 demo fix (done 2026-11-09), U1 tokenize (done 2026-11-09), U2 light + font and theme toggle (done 2026-11-09), U3 UI kit (done 2026-11-09), U4 shell (done 2026-11-09), U5 Settings page, U6 Home, U7 Devices, U8 Device page, U9 Firmware updates, U10 Wi-Fi rework, U11 Activity/People, U12 Map/editor/modals/login, U13 cleanup + phone. Design merged; implementation ON HOLD until Nishant assigns a slice. Handover: [docs/ui-v2/HANDOVER.md](docs/ui-v2/HANDOVER.md).

## 7. Central settings (Sections 9, 14)

Manage settings once for all devices. The current per-device editor is "buggy and not useful" (Nishant, 2026-11-03): Opus review first, then rework; ask Nishant what he uses it for before redesigning. Model (scoped shared settings, fleet preview, Adopt/Revert drift, per-device pages, raw UCI editor, best-practice checks) in docs/plan-details.md.

Done: read-only settings view with secrets redacted; batch writes for curated non-secret fields. UI v2 (2026-11-08): `theme.css` visual system and shell, Wi-Fi split into Overview/Roaming/Channels/Guests/Advanced, People separated, Firmware updates focused flow, drift review with Accept / Restore a backup / Edit settings, custom selects, no tab scrollbars. Light theme: see 6b.

Open:

- [ ] Opus review of the current editor, then the rework.
- [ ] Section 9, secret writes: SSID and passphrase changes via an encrypted change path (encrypted at rest, shown once, never logged), lab-tested with rollback.
- [x] Checks page shows "offline since" (time + duration) for an offline AP/router, from `devices.last_seen_at` (only updated on a successful check, so no new tracking).
- [x] C1 best-practice checks, read-only, from latest snapshots (`GET /api/settings/best-practice`, card on Configuration). Rules: NTP off; AP DHCP on; router WAN input open, SSH on all interfaces, UPnP; Wi-Fi open/outdated security, no 802.11w, no country, 40 MHz on 2.4 GHz. No device test needed.
- [x] C1b per-device dismiss (`POST/DELETE /api/settings/best-practice/dismissals`, table `best_practice_dismissals`, admin-only, audited; dismissed findings stay listed and can be restored).
- [x] C1c one-click fixes (`POST /api/settings/best-practice/fix` previews a normal settings batch from a fresh device read; apply uses the existing batch apply, so rollback-confirm, baseline snapshot and audit are unchanged). Fix button for: NTP off, AP DHCP on, no 802.11w, 40 MHz on 2.4 GHz. Wi-Fi fixes need the disruption tickbox. No fix (needs a human decision): open or outdated Wi-Fi, WAN input, SSH, UPnP, missing country code. Lab step added to `openwrt-lab-test.sh` (not run in cloud: no Docker). AX23 check on Saturday 2026-11-07: fix 40 MHz to 20 MHz on a real radio and confirm clients rejoin.
- [x] C1d Undo for applied fixes (`POST /api/settings/best-practice/undo` previews a batch restoring the pre-fix values; apply = existing batch apply; refused if the value changed since; migration 043 `fix_code`/`undo_of`; audited). "Fixes you applied" list with Undo button on the checks page, 30-day window. Rollback-visibility sweep: Undo already shown for roaming, fleet settings, auto channel, IPAM auto; settings editor and manual IPAM reservations done in the next item.
- [x] C1e Undo everywhere: settings-editor history rows get Undo (`POST /api/devices/{id}/config-change-batches/{change}/undo`, same engine as C1d, refused if changed since); manual IPAM reservation add/edit get Undo (`POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo`: add removed, edit restored; removals are not undoable, unread host options would be lost; normal preview, client-impact tickbox, 60 s rollback; pool and auto-rule changes excluded). 30-day window. Migration 044 `editor_batch` (only editor-made batches get history Undo; later changes to the same setting or section supersede). Guest Wi-Fi has no writes yet; E3c/E3d must ship with Undo. AX23 check Saturday: undo a timezone edit and a reservation add.
- [x] C1f mesh on wired AP: note `mesh_on_ap:<section>` for APs with an enabled 802.11s mesh or WDS interface. Fix (mesh `disabled=1`, WDS `wds=0`; SSIDs/keys untouched, disruption tickbox) refuses unless a live read-only probe shows the default route is wired, the gateway MAC sits on a wired bridge port, and no mesh/WDS peer is connected. Unclear = left on (peer count must be readable; port lookup tries `bridge fdb` then `brctl`). The same proof is rechecked at apply and also guards the generic batch preview. Only `disabled` is writable on a mesh link. AX23 check Saturday 2026-11-07: wired AP with mesh on (fix works); AP on a wireless link or with a mesh peer (fix refused).
- [ ] Shared settings and fleet preview; R1 moves into this model. Design: [docs/shared-settings-design.md](docs/shared-settings-design.md) (slices S1 safe keys, S2 drift, S3 Wi-Fi + R1, S4 secrets). S1 built 2026-11-05: `shared_settings.go`, `shared_settings_runs.go`, migration 042, "Fleet settings" panel on Configuration. Keys: timezone, zone name, NTP enabled/servers (domain waits for DNS-service detection). Reuses the roaming run engine; APs first, router last; no tickbox (no Wi-Fi touched). Lab step not run (no Docker in cloud). AX23 check Saturday 2026-11-07: fleet timezone apply, rollback arms, Keep works, clients stay connected, undo restores. Next: S2 drift Adopt/Revert.
- [ ] Whole-device settings page: Interfaces, DHCP, DNS and Wireless (the LuCI pages Nishant uses most, 2026-11-09). Same Section 3 workflow; management-risk fields need a typed confirm and a reachability check. Wireless rides on S3.
- [ ] Fleet settings for a chosen set: pick devices with checkboxes, not only all devices; scopes all / role / single device (design in docs/shared-settings-design.md).
- [ ] New device from template: copy Wi-Fi, interfaces, DHCP and DNS from a source AP to a new OpenWrt device. Skips host keys and passwords; preview, then Section 3 rollback. After S3.
- [ ] Per-device pages, then raw UCI editor.
- [ ] Software page: search, install, remove packages as typed operations; installs update the desired set; core packages protected.
- [ ] Adopted UI patterns (details in docs/plan-details.md, section 7): device-side rollback timer with a UI countdown only, install-package cards instead of errors, plain labels with Advanced disclosures and `?` help, no CDN or telemetry, screen-per-feature layout.

## 8. VLANs (Section 10)

Idea stage: design doc first; scheduled late for complexity. Phases: V1 topology discovery (read-only), V2 VLAN plan with per-switch port instructions (OpenManage never configures switches), V3 tagged-path test, V4 apply wizard (router first, then APs, stop at first failure). Management stays on the untagged default VLAN. Unsupported devices refused; moving a client needs opt-in. IoT policy and details in docs/plan-details.md.

## 9. Mobile UI (Section 16)

After VLANs. The same app, designed phone-first rather than a native app: bottom navigation, card rows instead of wide tables, touch targets of at least 44 px, one-handed primary actions, compact device pages, and a firmware flow that stays readable on a phone. An installable PWA is optional and must never cache authenticated responses or secrets. No second service, backend change or new dependency. Test on a real phone on the LAN over the supported transport (HTTPS).

## 10. RADIUS (Section 7, optional add-on)

Built into the Go app, off unless `OPENMANAGE_RADIUS_LISTEN` is set. Design: [docs/radius-design.md](docs/radius-design.md). Parked until pillar 8 is done.

- [x] PAP listener, encrypted per-AP secrets, EAP-TTLS/PAP, Apple profile.
- [ ] iPhone test; Android and Windows untested.
- [ ] MAC authentication.
- [ ] Push AP RADIUS settings via the Section 3 workflow.
- [ ] Dynamic VLAN per user (after pillar 8).

## Deferred

- PostgreSQL 18 optional, not scheduled (Dependabot #206 stays open).
- FreeRADIUS container lab (draft #21) superseded.

## Delivery rules

1. Feature branch and PR for every logical change; never commit to main.
2. Small, single-purpose, reversible PRs. Migrations additive where possible, with rollback and data-loss notes.
3. CI validates frontend build, `go test ./...`, Docker build, security checks (govulncheck, npm audit, gosec + Semgrep CE; see docs/static-analysis.md). Report the actual run URL and result.
4. All CI jobs (PRs too) follow `CI_RUNNER` (private repo) and spread across VM + WSL2 runners; only OpenWrt lab/VM-flash need the VM.
5. Before handover, run every step that can be simulated in the lab.
6. Update this file when scope, order or status changes.
