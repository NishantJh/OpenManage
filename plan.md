# OpenManage plan

The roadmap and the source of truth for what to build next. Keep it short and update it when a milestone changes. Work that does not map to an item here gets a plan entry first.

## Goal

One interface for a home or small network with several OpenWrt devices (a main router and access points). It must be worth more than opening LuCI on each device in turn:

- **See everything in one place:** health, clients, addresses, firmware and settings of every device.
- **Change many devices at once, safely:** one preview, one confirmation, per-device rollback and undo.
- **Make the network better, not only manageable:** OpenManage looks at real data (roaming, signal, address clashes, usage, best practices) and suggests improvements. You approve each change.

Principles:

- **Lightweight.** One Go app plus PostgreSQL in Docker Compose. No agent on devices, no Redis, no worker or other service without a measured need. Device-side packages (usteer, nlbwmon, lldpd, full wpad) are optional, per device, and installed only when the user asks.
- **User-started changes.** Nothing is flashed, installed or reconfigured on its own, except opt-in rules the user turns on (each limited, audited and undoable).
- **Never break connectivity without opt-in.** Existing SSIDs and passphrases never change, and clients are never forced to rejoin, without an explicit opt-in.
- **Typed operations only.** The browser never sends shell commands.
- **Built features stay.** No built feature is removed; its place in the UI may move to follow the user flow below (Nishant, 2026-11-04).

Production: Docker Compose inside a Proxmox LXC. WSL2 and the OpenWrt lab are test environments.

## Order of work

Pillars in priority order. Section numbers in brackets are stable references used by code comments and docs; they do not set the order.

| # | Pillar | Sections | Status | Next |
|---|---|---|---|---|
| 1 | Device management | 0-4, 6 | Done, except the items listed | Real-device check of what is built |
| 2 | Firmware updates | 5 | Single-device path and rollout built | First physical flash (Archer AX23), then 25.x test |
| 3 | IP addresses (IPAM) | 11 | I1-I3b built | I4 notes, then I5 address plan |
| 4 | Wi-Fi roaming and floor plan | 8, 12 | R1-R5 built | Real-AP check, then calibration and tuning |
| 5 | Guest Wi-Fi | 15 | E1, E2 built | E3, E4 bot commands |
| 6 | Bandwidth and flow tracking | 13 | Idea | Design doc |
| 7 | Central settings | 9, 14 | Per-device viewer and batch writes built | Opus review, then fleet profiles |
| 8 | VLANs | 10 | Idea | Design doc |
| 9 | RADIUS (optional add-on) | 7 | Built at lab stage, parked | Nothing until pillar 8 is done |

**Now (week of 2026-11-02):** debug and validate the built features before new work. Many items are merged but have never run on a real device; the pillars list them under "Open" or "Not yet validated".

## How the pillars fit together (user flow)

1. **Add devices** (pillar 1) in one step, see what needs attention, back them up.
2. **Keep them current** (pillar 2) with a backup and a typed confirmation per flash.
3. **Know every address** (pillar 3): clashes found and fixed before they cause drop-outs.
4. **Fix Wi-Fi quality** (pillar 4): uniform roaming settings, real placement, suggestions learned from data.
5. **Let guests in** (pillar 5) with a QR code.
6. **See who uses what** (pillar 6) per AP and per device.
7. **Manage settings once for all devices** (pillar 7), with best-practice checks.
8. **Separate networks** (pillar 8): guest and IoT VLANs across router, switches and APs.
9. **Per-person Wi-Fi sign-in** (pillar 9), only for those who want it.

Dependencies that shape the order:

- **Secret writes.** Changing a passphrase needs an encrypted change path (Section 9). Guest E4 (create a guest network) and fleet Wi-Fi profiles in pillar 7 depend on it, so Section 9 is built ahead of the rest of pillar 7, right before E4.
- **Non-UCI files.** E3's temporary guest keys live in a `wpa_psk_file`, which `uci apply` rollback does not cover. It needs a typed file operation with its own backup, read-back and restore, built and lab-tested before E3.
- **Guest isolation.** On an access point, a guest SSID is bridged to the LAN unless a VLAN carries it to its own firewall zone on the router. Client isolation only stops guests reaching each other, not the LAN. So E4 creates guest networks only where a separate guest zone exists: on the router itself, or on APs after pillar 8. Until then E4 is refused on APs (decided by Nishant, 2026-11-04). An AP-local guest zone (own subnet, NAT, LAN blocked) is a possible later option; it costs double NAT and smooth guest roaming.
- **One Wi-Fi profile mechanism.** The roaming profile (R1) and fleet Wi-Fi profiles (pillar 7) must end up as one model, so Wi-Fi stays uniform across APs and radios. Pillar 7 absorbs R1 rather than adding a second path.
- **Data needs opt-in polling.** Per-client bandwidth and roaming suggestions reuse the client-tracking poll; both say so when it is off.

## UI layout (target)

The menu follows the pillars. Every built page stays; some move. Each move is its own small UI PR.

- **Home:** what needs attention, plus suggestions from every pillar (address clashes, roaming advice, best-practice findings, updates).
- **Devices:** the list and the device page (Overview, Settings, Wi-Fi, Backups, Updates tabs), and Checks.
- **Updates:** firmware and packages; Advanced keeps plans for many devices, package sets, inventory and rollouts.
- **Addresses:** IPAM, moved out of Devices into its own item.
- **Map:** the floor plan, unchanged at `/floor-plan`.
- **Wi-Fi:** roaming check, profile, advisor, guest QR. People and RADIUS sit in a collapsed Advanced block, as today.
- **Usage:** new, for pillar 6.
- **Settings:** fleet settings and best-practice checks (pillar 7), plus app settings (users, chat destinations, Home Assistant).
- **Activity:** the audit log.

## Shared change workflow (Section 3)

Every device write uses this workflow. It is referenced as "the Section 3 workflow".

- Preview with a diff; refuse if the device configuration changed since the preview, or if another apply (including one from LuCI) is pending.
- Pre-change backup or baseline snapshot.
- Apply through rpcd `uci apply` with a 60 s rollback armed; read the result back over a fresh SSH connection, then `uci confirm`. Otherwise it rolls back.
- Changes that can drop clients (wireless, network, firewall, management access) need an explicit opt-in tickbox. SSID and encryption fields stay locked until unlocked.
- Multi-device changes apply device by device, at most two at a time, and stop at the first failure; each device keeps its own rollback and undo.
- Every step is audited (who proposed, applied, verified, rolled back). Secrets are never logged.

## 1. Device management (Sections 0-4, 6)

Done:

- [x] Hardening (Section 0): atomic audit with state changes, login rate limits, request-size and timeout caps, lockfiles, formatting checks, restore drill (re-run on the production LXC before go-live), loopback default bind.
- [x] Enrollment (Section 1): add a device in one step with a pinned host key; the root password is used once and never stored; re-enroll; stable error codes.
- [x] Operations engine and health (Section 2): typed operations with timeouts, output limits and audit policy; model and firmware read from the device.
- [x] Configuration (Section 3): encrypted `uci export` snapshots, drift detection and review, scheduled snapshots, hostname write, batch writes for curated fields.
- [x] Backups: encrypted `sysupgrade -b` archives, retention 1-20 (default 5) plus a pinned pre-flash backup, admin-only download and restore with password re-entry.
- [x] Monitoring (Section 6): opt-in, 30-day history, OpenWrt lab in CI.
- [x] Users (Section 4): admin, operator and read-only roles.

Open:

- [ ] Close OM-SAF-02 in docs/security-audit.md: HTTPS as the documented default.
- [ ] Alert delivery: one outbound webhook (ntfy/Gotify-compatible), no new service.
- [ ] Device health detail: RAM, CPU, temperature, flash and `/tmp`, watched services (from the extras review).
- [ ] Named maintenance operations (for example restart one service), never arbitrary commands (Section 4).

Later: router-side SSH key rotation and revocation, and `OPENMANAGE_ENCRYPTION_KEY` rotation (Section 4). SSH key ciphertext moves to device-bound AAD in the same change.

## 2. Firmware updates (Section 5)

Build and flash an image per device that keeps its installed packages, like ASU. Design: [docs/firmware-upgrades.md](docs/firmware-upgrades.md). Always user-started, never automatic.

Done:

- [x] Inventory: release, board, package manager (apk and opkg), hand-installed packages, removed defaults, feeds, keep list, free space.
- [x] Upgrade plan for any release the build server offers (public ASU, opt-in), and a package diff.
- [x] Single device: prepare (build, hash check, pinned backup, staged image, `sysupgrade -T`), flash confirmed by typing the device name, post-reboot checks, acknowledgement, restart recovery.
- [x] Third-party packages (mainly themes): package source registry (release file or upload, admin review, SHA-256 confirm), install, and one-click reinstall after a flash. Never automatic.
- [x] Desired package sets per device with audited revisions; typed package removal with access-critical packages protected.
- [x] Staged rollout: drafts, immutable plan preview, physical-hardware qualification records, canary-gated controller (start, prepare, advance, pause, cancel), rollout dashboard.

Open:

- [ ] First physical flash on the spare TP-Link Archer AX23, at Nishant's desk and with his go-ahead. Record it as the first hardware qualification.
- [ ] Test on a real OpenWrt 25.x (apk) device.
- [ ] Rollout gaps: resume after a pause, operator recovery guidance, and integration tests for partial failure, concurrent confirmations, app restart, duplicate requests, stale plans and audit failures.
- [ ] VM flash test workflow (draft #149): needs one supervised run.

Later: self-hosted ASU mode (a build-server URL setting plus one setup script for a separate Debian/Ubuntu machine).

Safety invariants (rollout):

- Reuse the single-device firmware job; never a second flashing path, and never bypass name confirmation, warning acknowledgement, backup pinning, image validation or post-reboot checks.
- Snapshot membership and plan inputs at creation; revalidate identity, inventory digest, desired-set revision, release path and plan before preparing or flashing.
- One open firmware job per device; at most two concurrent flashes per campaign.
- No automatic retry after `flash_sent_at`; never a second flash to resolve an ambiguous result.
- Progress only on a fully successful, acknowledged canary or batch; `done_with_warnings` is not success. Any warning, failure, timeout or lost device pauses the campaign.
- Fleet flashing needs a current physical-hardware qualification (board, model, source and target release, recovery drill, 365-day validity). VM or container success does not count.
- Every device flash is its own explicit administrator action. Never claim automatic rollback on single-partition hardware.

## 3. IP addresses (IPAM) (Section 11)

A small address manager for a homelab. DHCP and DNS stay where they are; OpenManage does not replace them. It reads leases, static hosts, DNS and the ARP table, and writes reservations as `dhcp` host sections on the OpenWrt device that serves DHCP. That is usually the main router, but a network can have several DHCP servers (one per subnet or VLAN, or a non-OpenWrt server) and DNS on another host such as AdGuard Home or Pi-hole. Each subnet is attributed to the server that serves it; servers OpenManage cannot write to are shown read-only. Details: [docs/ipam.md](docs/ipam.md).

Done:

- [x] I1: subnets, DHCP pools and one address list with its source (lease, reservation, neighbour table); masked MACs.
- [x] I2: conflicts (one IP for two MACs, two reservations for one MAC, reservation inside the pool, unrecorded live client, duplicate names, address outside every subnet) and a free-address hint outside the pool.
- [x] I2b: fixed-IP devices found from the neighbour table; a fixed address inside the pool is flagged as a clash risk.
- [x] I3: add, edit and remove reservations from the Addresses page through the Section 3 workflow.
- [x] I3b: opt-in automatic conflict rule per router, off by default: only adds a reservation for a fixed-IP device (default) or moves a pool edge; never while a live lease holds the address; rate-limited, notified, audited, undoable.

Open:

- [ ] I4: notes and labels per address, audited, no device writes. Covers addresses with no device (printer, VM).
- [ ] I5: address plan. The user defines ranges by role (for example infrastructure .1-.20, servers .21-.50, IoT .100-.150, DHCP pool .200-.250) and tags devices with a role (OpenManage may suggest one from hostname and vendor). For each new or untagged device it proposes the next free address in its range as a reservation. Two modes: **Ask** (default, the user accepts each one) and **Auto** (reserve new devices in their range, notify, undo). It never re-addresses a connected device; moving an existing device needs the per-change opt-in.

Not yet validated: I3 and I3b against a real router or a full lab run.

Rules: writes are user-started or come from an opt-in rule; reservation writes go only to an enrolled OpenWrt DHCP server, for the subnets it serves; MAC reveal is admin-only and audited. Non-goals: IPv6 planning, WAN addresses, OpenManage as a DHCP server, writes to external DNS.

## 4. Wi-Fi roaming and floor plan (Sections 8, 12)

Better roaming between APs, and a floor plan that shows where each client is. Wi-Fi must stay uniform across APs and radios. Docs: [docs/device-location-map.md](docs/device-location-map.md), [docs/roaming-profile.md](docs/roaming-profile.md), [docs/wifi-package-upgrade.md](docs/wifi-package-upgrade.md), [docs/home-assistant.md](docs/home-assistant.md).

Done:

- [x] Floor plan with rooms and APs; opt-in client tracking; clients in the room of their AP; roaming history (Section 8).
- [x] Roaming check: read-only comparison of Wi-Fi settings across APs and radios.
- [x] R1: roaming profile for all APs (802.11r with one mobility domain, 802.11k, 802.11v), one combined preview, one reconnect opt-in, backup and one-click undo.
- [x] R1b: typed per-AP upgrade to the full wpad package (opkg / 24.10 only; apk is refused until redesigned).
- [x] R2 and R3: signal from every AP via usteer, smoothed, with hysteresis and a confidence level per dot.
- [x] R4: time in each room, and optional room counts sent to Home Assistant over MQTT.
- [x] R5: roaming advisor with read-only suggestions (sticky clients, weak rooms, overlap, ping-pong, channels) and their evidence.

Open:

- [ ] Validate on real APs: hostapd `get_clients`, usteer data, a real two-AP roam, R1 and R1b on hardware, R4 against a real Home Assistant and broker. Make roam-history retention configurable.
- [ ] R6, per-room calibration: record each AP's signal in each room, then place dots by best match instead of strongest signal. A manual room pin per client is part of this.
- [ ] R7, Home Assistant placement hints (opt-in add-on). OpenManage reads HA's areas and devices (read-only API token, stored encrypted). HA Wi-Fi devices with a room (plugs, bulbs, TVs) are matched by MAC and become fixed calibration anchors, so calibration needs no walking around. Zigbee devices give room presence hints only. Each HA area is mapped to a floor-plan room once. Nothing is written to HA. Areas and device MACs are not in MQTT messages; they are expected from HA's WebSocket API (area and device registries), to be confirmed in the design. Some HA integrations do not report a MAC; those devices cannot be anchors.
- [ ] R8, learned roaming settings. OpenManage collects signal and roam data until enough exists (minimum days, roams and distinct devices, set in the design), shows "collecting data" until then, then recalculates the roaming settings (802.11r/k/v, usteer thresholds, transmit power) and suggests them with evidence. "Apply to all APs" uses the R1 flow (one preview, one opt-in, backup, undo, per-AP rollback). After a change it compares roam quality before and after. Advice only; nothing applies by itself.
- [ ] R5 gaps: roam quality per device type (no device type stored yet).
- [ ] R1b for apk (25.x).

Rules: usteer and wpad installs are explicit per-device operations; AP-side minimum-signal kicks are not offered; MACs are keyed-hashed and masked; client data is off by default and kept 30 days (map dots 24 h).

## 5. Guest Wi-Fi (Section 15)

Guests join with a QR code; family can ask a chat bot for one. Works on any OpenWrt device with per-device opt-in. Ideas only from Nishant's read-only fork NishantJh/openwrt-luci-extras: never change the fork, and copy no code. Docs: [docs/guest-wifi-qr.md](docs/guest-wifi-qr.md). Handoff: guest-qr-e1-handoff.md in the project files.

Done:

- [x] E0: review. Only the v2 guest design is kept; LED, watchdog, battery and adb extras and per-guest speed limits are dropped.
- [x] E1: QR for an existing guest network (a UCI network named `guest...`), for admins and operators, from the latest snapshot, audited, passphrase never shown as text.
- [x] E2: send the QR to Telegram or Discord on an explicit action with a passphrase warning; encrypted destinations; rate-limited; audited.

Open:

- [ ] E3: bot command `/guestqr <lifetime>` for allowlisted chat IDs. It adds a temporary key to the guest `wpa_psk_file` (WPA2-PSK) and removes it at expiry (maximum 6 h). The existing guest passphrase never changes.
- [ ] E4: bot command that creates a guest network. Needs the Section 9 secret-write path and a real guest zone (see "Guest isolation" above). Standing per-device opt-in (off by default; it also covers the brief radio reload), create-only, cap of 2 per device, expiry after 4 h unused or 24 h at most, Section 3 workflow, roles per chat ID (QR only, or QR and create; admin and operator), 5 commands per hour per chat ID, audit, and a kill switch that stops commands and removes created networks.

Rules: bot tokens and chat IDs are secrets; chat connections are outbound only; no inbound port.

## 6. Bandwidth and flow tracking (Section 13)

Traffic per AP, per radio and per device, and who talks to what. Idea stage: design doc first.

- **Per AP and radio:** interface byte counters already on the device, no package.
- **Per Wi-Fi client on each AP:** byte counts from the client-tracking poll; accurate regardless of router offloading.
- **Per device, wired too:** `nlbwmon` on the main router (opt-in install), totals per device and protocol.
- **Flows:** periodic reads of the router's connection table for current connections per device. NetFlow-style recording is a later option.
- **Accuracy:** hardware flow offloading hides traffic from connection counters, and software offloading may too. OpenManage detects offloading, compares per-device totals with the WAN counter, and shows how much traffic is attributed (for example "94%"). Traffic between two clients of one AP is seen by that AP only.
- **Storage:** 5-minute and hourly rollups in PostgreSQL, 30 days.
- **Privacy:** off by default; destinations are admin-only; MACs hashed and masked.

Phases: B0 design (check counter behaviour with offloading on 24.10 and 25.12), B1 per-AP and per-client usage, B2 per-device usage with nlbwmon, B3 flows.

## 7. Central settings (Sections 9, 14)

Manage settings once for all devices, without LuCI on any device. The current per-device editor is "buggy and not useful" (Nishant, 2026-11-03): an Opus review comes first, then the rework below. Ask Nishant what he uses it for before redesigning.

Model:

- **Shared settings with scopes:** a setting is defined once for all devices, a role (routers or APs), or one device. The narrower scope wins. Candidates: Wi-Fi networks, country, timezone, NTP, roaming profile, admin access. DHCP and DNS are not assumed to live on the router: OpenManage finds which devices run them (dnsmasq, odhcpd, or an external server such as AdGuard Home) and offers DHCP/DNS settings only on those, per service. Several DHCP/DNS services on one network are supported; each is shown with the subnets it serves.
- **Rendered per device:** OpenManage maps the intent to each device's own radios and sections, diffs it against the latest snapshot, and shows one fleet preview (for example "3 devices change, 1 already matches"). It applies through the Section 3 workflow.
- **Drift becomes a choice:** a change made outside OpenManage shows as "differs from profile", with Adopt (update the profile) or Revert (apply it again).
- **Per-device pages** stay for device-only settings (interfaces, ports, router firewall rules), grouped like LuCI (System, Network, Wireless, DHCP/DNS, Firewall, Software).
- **Raw UCI editor** (admin-only) for everything else, validated by option type.
- **Best-practice checks per role**, read-only from snapshots, can ship before the rest. For an AP: DHCP off unless it deliberately serves a subnet, gateway and DNS point to a working DNS server (the router or the network's own DNS host), WAN unused. For a router: SSH and LuCI on LAN only, WAN input rejected, UPnP off unless wanted. For any device: NTP set; for any Wi-Fi: country code, WPA2/WPA3 with 802.11w, sensible widths, uniform roaming. Each finding has a severity and a reason and can be dismissed per device. Fixes go through the normal workflow.

Done:

- [x] Read-only settings view per device, secrets redacted.
- [x] Batch writes for curated non-secret fields; Wi-Fi fields follow the live sections; NTP list editing.

Open:

- [ ] Opus review of the current editor, then the rework.
- [ ] Section 9, secret writes: SSID and passphrase changes through an encrypted change path (encrypted at rest, shown once, never logged), lab-tested with rollback.
- [ ] Best-practice checks (read-only), then fixes.
- [ ] Shared settings and fleet preview; R1 moves into this model.
- [ ] Per-device pages, then the raw UCI editor.
- [ ] Software page: search, install, remove and refresh packages (apk and opkg) as typed operations. Installs update the desired package set so they survive a flash. Core packages are blocked or need a typed confirmation; free-space and kernel-match checks first.

## 8. VLANs (Section 10)

Guest and IoT networks separated across the router, managed switches and APs. Idea stage: design doc first. Scheduled late because it is complex to build and test.

Phases:

- V1, topology discovery (read-only): LLDP neighbours via an opt-in `lldpd` install, hints from leases, ARP and MAC vendor ("probably a switch"), and manual marks for unmanaged switches. Shows router to switch port to AP.
- V2, VLAN plan: the user defines a VLAN (for example IoT 20); OpenManage shows exactly what each device needs, including per-port instructions for managed switches ("port 3: VLAN 1 untagged, VLAN 20 tagged"). OpenManage does not configure switches.
- V3, tagged-path test: a temporary unused test VLAN between router and each AP, with rollback, to prove tagged traffic passes before anything real changes.
- V4, apply wizard: router first (bridge VLAN, interface, DHCP, firewall zone), then each AP (tagged uplink, SSID mapped to the VLAN), stop at the first failure, undo for devices already done.

Risks and rules:

- Management stays on the untagged default VLAN and is never changed by this workflow, so OpenManage keeps its SSH path.
- DSA and swconfig devices are configured differently; unsupported devices are refused.
- Moving a client to a new VLAN drops it and needs the opt-in.
- IoT policy: main to IoT allowed; IoT to main only for established traffic plus narrow pinholes to Home Assistant (MQTT 1883, ESPHome API, webhooks). mDNS needs a scoped reflector (avahi or umdns), offered with a warning about casting and printer discovery. Cast and print devices stay on the main network unless moved.
- Per-passphrase VLANs (`wpa_psk_file` with `vlanid`) need no RADIUS.

## 9. RADIUS (Section 7, optional add-on)

Per-person Wi-Fi sign-in (WPA-Enterprise), built into the Go app and off unless `OPENMANAGE_RADIUS_LISTEN` is set. Design: [docs/radius-design.md](docs/radius-design.md). Parked: no work until pillar 8 is done.

- [x] PAP listener, per-AP secrets encrypted, rate limits, audit; EAP-TTLS/PAP with a server certificate, tested with `eapol_test`; Apple profile.
- [ ] iPhone test; Android and Windows untested.
- [ ] MAC authentication.
- [ ] Push AP RADIUS settings through the Section 3 workflow.
- [ ] Dynamic VLAN per user (after pillar 8).

## Deferred

- PostgreSQL 18 is optional and not scheduled (Dependabot #206 stays open until decided).
- Old FreeRADIUS container lab (draft #21) is superseded by the built-in server.

## Delivery rules

1. Work on a feature branch and open a PR for every logical change; never commit to main.
2. Keep PRs small, single-purpose and reversible. Migrations are additive where possible, with rollback and data-loss notes.
3. CI validates the frontend build, `go test ./...`, the Docker image build and security checks. Report the actual run URL and result.
4. The self-hosted runner runs trusted main-branch code only; never PR code.
5. Before handing a feature over, run every step that can be simulated in the lab.
6. Update this file when scope, order or status changes.
