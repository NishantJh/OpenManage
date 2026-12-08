# VLANs

Part of the plan · all docs

VLAN design, firewall rules per preset, the pick-and-choose editor spec, and switch setup. Built steps are summarised with a code pointer. Rules, presets, open items and lessons stay here.

Contents:

- [Status](#status)
- [Hard rules](#hard-rules)
- [Core idea: additive only](#core-idea-additive-only)
- [Scenarios and device support](#scenarios-and-device-support)
- [Safety rules](#safety-rules)
- [Presets and firewall rules](#presets-and-firewall-rules)
- [Firewall editor (spec, not built)](#firewall-editor-spec-not-built)
- [Switch setup (Horaco and similar)](#switch-setup-horaco-and-similar)
- [Open items](#open-items)
- [Decisions](#decisions)

## Status

Built: V1 discovery, V2 plan, V3 path test, V4 router apply, V5a AP apply, V5b new-SSID mapping, V6 access ports (opt-in), V7 move existing SSID (opt-in), V9 mDNS reflector and V10 AP-local guest zone (both dark behind `vlan2Unlocked`; opened 2026-12-06 after lab UI e2e; a real wireless-backhaul AP and guest client are not yet tested), Horaco recipe card (untested on hardware), Simple 7-step wizard (`VlanWizard`, `FlowShell`).

Open: V8 swconfig (built dark behind `swconfigUnlocked`, needs a lab device), V11 batman-adv, live AX23 and Horaco hardware verification, and the main-router failure drill.

Code: `cmd/openmanage/vlanplan/`, `vlan_apply.go`, `vlan_ap_apply.go`, `vlan_ssid.go`, `vlan2_gate.go`, `swconfig_gate.go`, `avahi_conf.go`.

## Hard rules

- No client disconnected without an opt-in tick.
- Existing SSIDs and passwords are never changed. New SSIDs need the sealed passphrase path (S4).
- RADIUS stays off. Dynamic VLANs per user are out of scope until pillar 10.
- DFS channels (5 GHz 52-144) refused.
- Works on any network: no hardcoded IPs, SSIDs or subnets.
- Plain words. One guided card at a time.
- Switches are never configured by OpenManage. Instructions are generic.

## Core idea: additive only

The LAN keeps its subnet, address, DHCP, SSIDs and untagged default role on every port. One thing moves, once, when the first VLAN turns on filtering: `lan`'s device goes from bare `br-lan` to `br-lan.1` (same address). On OpenWrt 25.12 an address left on bare `br-lan` stops answering once filtering is on. A bridge that already has `bridge-vlan` sections is not touched. A new VLAN is only added: tagged on device-to-device links, and as a new SSID or a chosen port. Removing what was added gives back the old network exactly.

Result: management is never locked out, existing clients are never moved, and unmanaged or VLAN-ignorant switches keep working.

## Scenarios and device support

| Setup | What OpenManage does | User does |
| --- | --- | --- |
| Router only (Wi-Fi on router) | New network and SSID on router; no tagging | Nothing |
| Router plus wired APs | Router and AP tagging, SSID mapping | Nothing |
| Unmanaged switch | Same; path test proves it per AP | Replace switch if the test fails |
| Managed switch | Same plus per-switch port list | Set ports by hand, then run path test |
| Non-OpenWrt managed switch | Never configured. Generic instructions | Follow them |
| Wireless backhaul (mesh, WDS, repeater) | No tagged VLAN. AP-local guest zone (V10) only | Cable the AP, or accept guest-only |
| OpenWrt switch enrolled | Configured like an AP uplink | Nothing |
| AP not managed (stock, UniFi, Omada) | Not configured. Instructions only | Follow them |
| Wired device on a VLAN (TV, camera) | Opt-in access port (V6). Refused on management or uplink ports | Tick opt-in |

Device support:
- DSA switch (AX23 and similar) on 23.05, 24.10, 25.x: supported.
- Plain multi-NIC bridge (NanoPi R5S, x86): supported.
- swconfig (older built-in switch chips): V8, dark. Only fixtures from OpenWrt docs so far. Shows "VLANs not yet supported" until the lab proves CPU port and port numbering.
- OpenWrt 22.03 or older: refused.
- Hardware that cannot filter VLANs: refused when the path test fails.
- Detection is read-only from `uci export network` and `network.device status`. Planned: read switch kind from stored board facts.

Instructions for other devices (generated, filled with real values):
- **Managed switch:** turn on 802.1Q, add VLAN `<id>`, set it **tagged** on router and AP ports, keep VLAN 1 **untagged** there. Optional wired guest port: VLAN `<id>` untagged, remove VLAN 1 from it, PVID `<id>`. Never on router, AP or the computer's port. Save. Run path test.
- **Unmanaged switch:** nothing to set. Path test tells you.
- **Stock or other AP:** add a Wi-Fi network with the SSID, set its VLAN ID, leave main Wi-Fi untagged. Never use the AP's own "guest network" switch with this VLAN (it bypasses router rules). No VLAN setting means it cannot carry the network.
- **ISP router in front:** nothing to set.

## Safety rules

1. Additive only. Never change `lan`'s subnet, DHCP, address, SSIDs or passphrases. Exception: moving bare-bridge interfaces to `<bridge>.1` when the first `bridge-vlan` lands (previews list it; path test needs the LAN-drop tick).
2. Every device write uses the Section 3 workflow (preview, stale check, backup, apply with 60 s rollback, fresh read-back, confirm).
3. Before router confirm, every previously reachable AP must still answer over SSH. Otherwise no confirm, so the router rolls back.
4. Order: router first, then APs one at a time; stop at first failure. Undo goes APs then router. An AP VLAN undo is refused while a Wi-Fi network still uses it.
5. Refuse any change to a management or uplink port, except adding a tagged VLAN.
6. No client moves without a per-change opt-in (V6 access ports, V7 move SSID).
7. Typed operations only. No raw UCI from the browser.
8. Firewall: nothing is blocked without asking. The router settings page is never reachable from a new network. No preset unlocks it.
9. Timers: router path test 120 s, AP 90 s; ping window ends 30 s before the router timer.
10. Refuse a preview for a VLAN ID that is already in use on the device.
11. Preview TTL 10 minutes. One apply or test at a time. Interrupted rows marked failed.

## Presets and firewall rules

Presets: Guest, IoT, Cameras, Custom. VLAN ID suggested as 20/30/40 and subnet `192.168.<id>.0/24`, checked against IPAM subnets, WAN, VPN and live routes. Editable.

Meanings: **Allowed** means the device may start that connection. **Blocked** means it may not. **Replies always pass.** **Locked** cannot be changed by any preset or user. **Ask** is a yes/no question, blocking nothing until answered.

Every new network gets:
- Replies pass (locked, allowed).
- Router admin pages, OpenManage web and SSH: blocked, locked.
- DNS (53), DHCP (67-68), NTP (123) to router: allowed.
- Own DNS or NTP servers, any port: optional list. Router stays default.
- Other router ports: blocked, Ask.
- IPv6: off in v1 (a new network with IPv6 but no rules would leak). Ask later.
- mDNS: off; V9 opt-in reflector.

| Direction | Guest | IoT | Cameras | Custom |
| --- | --- | --- | --- | --- |
| New network to internet | Allowed | Allowed | Blocked, Ask | User |
| Main LAN starts to new network | Blocked | Allowed | Allowed | User |
| New network starts to main LAN | Blocked | Blocked except pinholes | Blocked | User |
| Devices on new network reach each other | Blocked (Wi-Fi isolation) | Allowed | Allowed | User |
| Router DNS, DHCP, NTP | Standard | Standard | Only DNS, DHCP, NTP | Locked rows only |

IoT pinholes (only path to main LAN): Home Assistant address only, MQTT 1883, ESPHome 6053, HA 8123. Wizard asks for the address. Never the whole LAN.

Cameras pinhole: none by default. User picks NVR address and ports (RTSP 554 suggested). Ask first.

Wired ports: client isolation is Wi-Fi only. Do not promise isolation on wired ports.

Router or your own servers: the plan accepts `address` or `address:port`. A non-53 DNS port cannot be sent by DHCP option 6. An external DHCP server needs a relay (warned, not configured).

Custom starts with locked rows and router DNS, DHCP, NTP only. No default blocks anything the user did not pick.

Rule row shape (wizard, preview and apply read the same): name, from, to, port and protocol, action, locked, asked, plain text.

Existing `guest*` network: offer "extend to APs" instead of a second one. Its SSID and passphrase stay unchanged.

V10 AP-local guest zone: internet allowed; router settings blocked; DNS, DHCP, NTP to router only; no path to main LAN; Wi-Fi isolation on; NAT out only. Never bridged to LAN.

## Firewall editor (spec, not built)

Pick-and-choose firewall editor. Build after V4 (done). Plain-word uses map to rule rows:

| Use | Maps to | Default |
| --- | --- | --- |
| Browse and stream | new network to internet | Guest on, IoT on, Cameras off |
| Smart home to Home Assistant | IoT pinhole | IoT on (address asked) |
| Main LAN controls devices | main LAN to new network | Guest off, IoT on, Cameras on |
| Devices talk to each other | new network to itself | Guest off, IoT on, Cameras on |
| NVR records cameras | NVR pinhole | Cameras off, asked |
| Cameras to cloud | new network to internet | Cameras off, asked |
| Find devices by name | mDNS reflector | off everywhere |
| Printing to main LAN | printer address pinhole | off, asked |
| IPv6 | IPv6 on network | off, asked, later |

Screens: pick type; pick uses (unticked if not default); pick devices (household admin only; no move without V6/V7 opt-in); review ("These devices can... / These cannot..."); confirm via normal apply.

Safety: locked rows not editable in any view. No row may open the whole LAN or router admin. Every block is an Ask. Presets are starting points; changes are saved as the user's own rows. Preview data equals apply data.

Open: household admins see device picks, or admin only (default admin only). Print use in v1? (default later).

## Switch setup (Horaco and similar)

OpenManage never configures switches. The user sets them by hand, one port per step.

Lab status: the recipe is tested only on Docker Linux bridges (`scripts/vlan-switch-lab.sh`, OpenWrt 25.12.6 userland, strict 802.1Q model). **Real Horaco / SST-WTG4E2S hardware is untested.** Whether `Trunk` tags VLAN 1 and whether `1` is accepted in a trunk list is unverified on silicon. Never guess a switch menu. Path-test every port change before Save.

Lessons from the 2026-11-10 live test:
1. Bridge filtering on bare `br-lan` cut management, DHCP and DNS for about a minute. Fixed by moving the bridge address to `<bridge>.1` in the same apply. `local_pvid` and listing `br-lan` in ports do nothing on 25.12.6.
2. Equal rollback timers on router and AP raced. Fixed: router 120 s, AP 90 s.
3. LAG, "Trunk Group" or "Port Trunking" on the switch cut PC access and forced a reset. Never use bonding. If the switch offers Hybrid and Trunk, and Trunk tags VLAN 1, stop and test on a spare port.

Rules for the user:
1. Keep management on VLAN 1 untagged everywhere.
2. Keep the PC on access VLAN 1.
3. One port per step. Check router, switch and AP after each.
4. Never press Save until the path test passes. Power-cycle reverts unsaved changes.
5. Target: native/PVID 1, tagged `<id>` (trunk list `1,<id>`, or `<id>` only if the switch rejects 1 in the list).
6. Work from the far AP port toward the router. The PC's port last.

Path A (router, one switch, AP): add VLAN on switch; tag on AP port; tag on router port; path test in OpenManage; Save only after a pass. Path B adds a second switch the same way.

Mistakes the lab catches: one port left at access 1 (path test fails); tagged list drops VLAN 1 on a strict switch (everything behind drops); native set to `<id>` instead of 1 (far switch stops answering).

Wired devices on access ports are not isolated from each other.

## Open items

- V8 swconfig: needs a lab device to prove the CPU port and port numbering. Built dark, fixtures are synthetic.
- V11 batman-adv mesh carrying VLANs (advanced, opt-in).
- Real Horaco / SST-WTG4E2S run of the path test (gated on owner approval).
- Live AX23 and main router failure drill (main router only at the owner's bench).
- V9: HA pinholes picker (plan accepts the address today); avahi reflector tested in lab UI only.
- V10: real wireless-backhaul AP and guest client test.
- Later: per-passphrase VLAN (`wpa_psk_file` with `vlanid`, no RADIUS); RADIUS dynamic VLAN (pillar 10).
- Not planned here: switch setup by OpenManage, VLAN-carrying Wi-Fi links.

## Decisions

Owner, 2026-11-09:
- Cover both managed and unmanaged switches. Design is for all users, not only his network.
- First VLAN: Guest, then IoT.
- APs are wired in his setup; mesh and repeaters still covered (V10, V11).
- swconfig planned as V8.
- V5 waits for S4 secret writes (accepted).

Owner, 2026-11-10:
- Firewall per-preset table before V4. Plain words. Nothing blocked without asking.
- Pick-and-choose editor specified; build after V4.
