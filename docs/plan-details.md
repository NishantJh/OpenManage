# Plan details

Detail and rationale moved out of plan.md to keep the always-loaded plan small. Headings match plan.md. Nothing here overrides plan.md.

## User flow

1. Add devices in one step, see what needs attention, back them up (pillar 1).
2. Keep them current with a backup and typed confirmation per flash (2).
3. Know every address; clashes fixed before drop-outs (3).
4. Fix Wi-Fi quality: uniform roaming, real placement, suggestions from data (4).
5. Let guests in with a QR code (5).
6. See who uses what, per AP and device (6).
7. Manage settings once for all devices, with best-practice checks (7).
8. Separate guest and IoT networks with VLANs (8).
9. Per-person Wi-Fi sign-in for those who want it (9).

## Dependencies that shape the order

- **Secret writes.** Changing a passphrase needs an encrypted change path (Section 9). Guest E4 and fleet Wi-Fi profiles depend on it, so Section 9 is built right before E4, ahead of the rest of pillar 7.
- **Non-UCI files.** E3's temporary guest keys live in a `wpa_psk_file`, which `uci apply` rollback does not cover. It needs a typed file operation with its own backup, read-back and restore, lab-tested before E3.
- **Guest isolation.** On an AP, a guest SSID is bridged to the LAN unless a VLAN carries it to its own firewall zone on the router. Client isolation only stops guests reaching each other, not the LAN. So E4 creates guest networks only where a separate guest zone exists: the router itself, or APs after pillar 8. Until then E4 is refused on APs (Nishant, 2026-11-04). An AP-local guest zone (own subnet, NAT, LAN blocked) is a possible later option; it costs double NAT and smooth guest roaming.
- **One Wi-Fi profile mechanism.** The roaming profile (R1) and fleet Wi-Fi profiles (pillar 7) must become one model. Pillar 7 absorbs R1.
- **Data needs opt-in polling.** Per-client bandwidth and roaming suggestions reuse the client-tracking poll and say so when it is off.

## UI layout (target)

The menu follows the pillars. Every built page stays; some move, each as its own small UI PR.

- **Home:** what needs attention, plus suggestions from every pillar.
- **Devices:** list, device page (Overview, Settings, Wi-Fi, Backups, Updates tabs), Checks.
- **Updates:** firmware and packages; Advanced keeps plans for many devices, package sets, inventory, rollouts.
- **Addresses:** IPAM, moved out of Devices.
- **Map:** floor plan at `/floor-plan`.
- **Wi-Fi:** roaming check, profile, advisor, channels. **Guest Wi-Fi:** guest QR, temporary keys and chat delivery. People and RADIUS in a collapsed Advanced block.
- **Usage:** new, pillar 6.
- **Settings:** fleet settings and best-practice checks, plus app settings (users, chat destinations, Home Assistant).
- **Activity:** audit log.

## 3. IPAM: I5 address plan

The user defines ranges by role (for example infrastructure .1-.20, servers .21-.50, IoT .100-.150, DHCP pool .200-.250) and tags devices with a role (OpenManage may suggest one from hostname and vendor). For each new or untagged device it proposes the next free address in its range as a reservation. Modes: **Ask** (default, user accepts each) and **Auto** (opt-in per router; reserve the client's current address when it is already inside its role range, notify, undo). Auto never moves a connected device: a proposal that would change its address always waits for the Ask review. It never re-addresses a connected device; moving an existing device needs the per-change opt-in.

I2 conflict types: one IP for two MACs, two reservations for one MAC, reservation inside the pool, unrecorded live client, duplicate names, address outside every subnet. I3b only adds a reservation for a fixed-IP device (default) or moves a pool edge, never while a live lease holds the address.

## 4. Roaming: R7 and R8 detail

- **R7:** OpenManage reads HA areas and devices (read-only API token, stored encrypted). HA Wi-Fi devices with a room (plugs, bulbs, TVs) are matched by MAC and become fixed calibration anchors, so calibration needs no walking around. Zigbee devices give room presence hints only. Each HA area is mapped to a floor-plan room once. Nothing is written to HA. Areas and device MACs are not in MQTT messages; expected from HA's WebSocket API (area and device registries), to be confirmed in design. Integrations that do not report a MAC cannot be anchors.
- **R8:** collect signal and roam data until enough exists (minimum days, roams and distinct devices, set in design), show "collecting data" until then, then recalculate roaming settings (802.11r/k/v, usteer thresholds, transmit power) and suggest them with evidence. "Apply to all APs" uses the R1 flow (one preview, one opt-in, backup, undo, per-AP rollback). After a change, compare roam quality before and after. Nothing applies by itself.
- **R1b:** typed per-AP upgrade to full wpad (opkg / 24.10 only; apk refused until redesigned).

## 5. Guest Wi-Fi: E0-E4

- E0: only the v2 guest design from the fork is kept; LED, watchdog, battery and adb extras and per-guest speed limits are dropped.
- E1: QR for an existing guest network (a UCI network named `guest...`), from the latest snapshot.
- E2: encrypted destinations, rate-limited, passphrase warning.
- E3: bot command `/guestqr <lifetime>` for allowlisted chat IDs. Adds a temporary key to the guest `wpa_psk_file` (WPA2-PSK), removes it at expiry (max 30 days). The existing passphrase never changes.
- E4: bot command that creates a guest network. Standing per-device opt-in (off by default; covers the brief radio reload), create-only, cap of 2 per device, expiry after 4 h unused or 24 h at most, Section 3 workflow, roles per chat ID (QR only, or QR and create; admin and operator), 5 commands per hour per chat ID, audit, and a kill switch that stops commands and removes created networks.
- Handoff: guest-qr-e1-handoff.md in the project files.

## 6. Bandwidth and flow tracking

- **Per AP and radio:** interface byte counters, no package.
- **Per Wi-Fi client per AP:** byte counts from the client-tracking poll; accurate regardless of router offloading.
- **Per device, wired too:** `nlbwmon` on the main router (opt-in install), totals per device and protocol.
- **Flows:** periodic reads of the connection table. NetFlow-style recording later.
- **Accuracy:** hardware (and maybe software) offloading hides traffic from connection counters. OpenManage detects offloading, compares per-device totals with the WAN counter, and shows the attributed share (for example "94%"). Traffic between two clients of one AP is seen by that AP only.
- **Storage:** 5-minute and hourly rollups in PostgreSQL, 30 days. **Privacy:** off by default; destinations admin-only; MACs hashed and masked.
- Phases: B0 design (check counters with offloading on 24.10 and 25.12), B1 per-AP and per-client, B2 per-device with nlbwmon, B3 flows.

## 7. Central settings: model

- **Shared settings with scopes:** defined once for all devices, a role (routers or APs), or one device; narrower scope wins. Candidates: Wi-Fi networks, country, timezone, NTP, roaming profile, admin access. DHCP and DNS are not assumed to be on the router: OpenManage finds which devices run them (dnsmasq, odhcpd, or external such as AdGuard Home) and offers those settings only there, per service, each with the subnets it serves.
- **Rendered per device:** intent mapped to each device's radios and sections, diffed against the latest snapshot, one fleet preview (for example "3 devices change, 1 already matches"), applied via the Section 3 workflow.
- **Drift is a choice:** "differs from profile" with Adopt (update profile) or Revert (apply again).
- **Per-device pages** for device-only settings (interfaces, ports, router firewall), grouped like LuCI (System, Network, Wireless, DHCP/DNS, Firewall, Software).
- **Raw UCI editor** (admin-only), validated by option type.
- **UI system (built 2026-11-08):** `web/src/theme.css` is a later-loaded visual layer (palette, shell, cards, tables, controls) so pages can be polished without rewriting markup. The Wi-Fi page is tabbed (Overview/Roaming/Channels/Guests/Advanced), People is its own section, Firmware updates is a four-step single-device flow, and drift review offers Accept / Restore a backup / Edit settings. Selects use a custom chevron; a light theme is deferred.
- **Adopted UI patterns** (ideas only; written fresh, no code taken from untangled, which is GPL):
  - **Rollback-confirm:** the Section 3 apply arms a rollback timer on the device (`uci apply` with rollback, 60 s). The browser shows only the countdown and a Keep button. If the browser, server or SSH link drops, the device reverts by itself. Keep sends `uci confirm` before the timer ends. The UI never runs the timer.
  - **Install-package cards:** an advanced screen for an optional feature (QoS, VPN) whose package is missing shows an "install package X" card, not an error. The install is a typed, user-started operation that updates the desired set.
  - **Plain layout:** plain-language labels, "Advanced" disclosures collapsed by default, and a `?` help beside each setting with a short explanation.
  - **Lightweight:** no CDN, external fonts or scripts, and no telemetry. Known gap: `web/src/styles.css` still imports Google Fonts; fix in a separate change.
  - **Screen per feature:** each settings page lives in its own module, with its logic kept apart from the UI. Current `web/src` keeps components in `components/`; the split is a later refactor, not part of this change.
- **Best-practice checks per role**, read-only from snapshots, can ship early. AP: DHCP off unless deliberate, gateway and DNS point to a working DNS server, WAN unused. Router: SSH and LuCI on LAN only, WAN input rejected, UPnP off unless wanted. Any device: NTP set. Any Wi-Fi: country code, WPA2/WPA3 with 802.11w, sensible widths, uniform roaming. Each finding has severity and reason and can be dismissed per device; fixes use the normal workflow.

## 8. VLANs

Full design: [vlan-design.md](vlan-design.md).

- V1 topology discovery (read-only): LLDP via opt-in `lldpd`, hints from leases, ARP and MAC vendor, manual marks for unmanaged switches. Shows router to switch port to AP.
- V2 VLAN plan: user defines a VLAN (for example IoT 20); OpenManage shows what each device needs, including per-port switch instructions ("port 3: VLAN 1 untagged, VLAN 20 tagged"). It does not configure switches.
- V3 tagged-path test: temporary unused test VLAN between router and each AP, with rollback.
- V4 apply wizard: router first (bridge VLAN, interface, DHCP, firewall zone), then each AP (tagged uplink, SSID mapped to VLAN), stop at first failure, undo devices already done.
- Rules: management stays on the untagged default VLAN; DSA and swconfig differ, unsupported devices refused; moving a client needs opt-in.
- IoT policy: main to IoT allowed; IoT to main only established traffic plus narrow pinholes to Home Assistant (MQTT 1883, ESPHome API, webhooks). mDNS needs a scoped reflector (avahi or umdns) offered with a warning about casting and printer discovery. Cast and print devices stay on main unless moved.
- Per-passphrase VLANs (`wpa_psk_file` with `vlanid`) need no RADIUS.

## 9. Mobile UI

- Same app, phone-first: bottom navigation, card rows instead of wide tables, 44 px touch targets, one-handed primary actions.
- Compact device page; the firmware flow reads as one step at a time on a phone.
- Installable PWA only if it never caches authenticated responses, secrets or stale device data. Native app not planned (would be a second codebase).
- No new backend, service or dependency. Test on a real phone on the LAN, over HTTPS where enabled.
- Only after VLANs (Pillar 8); RADIUS follows.

## 1. Hardening detail (Section 0)

Atomic audit with state changes, login rate limits, request-size and timeout caps, lockfiles, formatting checks, restore drill (re-run on the production LXC before go-live), loopback default bind.

## 12. Unified network state (Section 18)

Why: pages used to answer the same question from different sources. The Usage radio tiles counted wired ports only and read 0, while the Map and the device page knew the real clients from `wifi_client_state`. Every such disagreement is a bug the user sees.

Shape:

- `GET /api/network-state` → `{generated_at, devices, clients}`. `clients` is the same shape as `/api/wifi-clients` (signal, placement, room, connected and last seen), so a page can move over without translating fields.
- `generated_at` is when the snapshot was built, not when it was served. A page can say "as of" without guessing; a later slice can flag a snapshot that is older than a few poll intervals.
- The cache is one mutex-guarded struct on `app`, like the attention feed. It is built with a detached context so a browser that disconnects mid-build does not leave the cache empty for the next caller.
- Both loaders (`loadDevices`, `loadWifiClients`) are shared with the existing handlers, so the old endpoints and the snapshot cannot drift apart. N6 removes the duplicate handlers only after their last caller is gone.

Failure modes:

- Devices are required: without them the snapshot would silently look empty. A failure returns 500 and the page shows its normal error, never a half snapshot presented as complete.
- Clients are required too, for the same reason: an empty list would read as "no clients" rather than "could not read".
- A failed build is remembered for two seconds, so callers queued behind it fail fast instead of each starting a fresh attempt against a struggling database. The build itself is bounded at ten seconds, under the server write timeout.
- The 10 second TTL bounds the cost of many tabs. Until mutations invalidate the cache (N5), a page can still see a snapshot up to 10 seconds older than a write it just made; `refresh()` fetches immediately but does not bypass the server cache.

What this is not: a second service, a WebSocket, an event bus or a cache in the browser. It is one read-only endpoint over the tables the polls already maintain.

