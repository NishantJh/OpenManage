# VLANs: design (pillar 8, Section 10)

Status: draft for Nishant's review, 2026-11-09. Nothing built yet.

## Goal

Split a home network into a few separate networks (Guest, IoT, Cameras) in a few clicks, without breaking what already works. The user picks a preset; OpenManage works out the rest, shows exactly what changes on each device and what to set by hand on switches, tests the path, then applies with rollback.

## Core idea: additive only

The existing LAN is never touched. It stays the untagged default network on every port, with the same subnet, DHCP, SSIDs and management addresses. A new VLAN is only *added*: tagged on cables between devices, and as a new SSID or (opt-in) a chosen port. If anything fails, removing what was added gives back the exact old network. This one rule gives:

- Management can never be locked out (it rides the untouched untagged LAN).
- Existing clients are never moved (they stay on the LAN).
- Unmanaged switches and old APs that ignore VLANs keep working.

## Scenarios

| Setup | What OpenManage does | User does |
|---|---|---|
| Router only (Wi-Fi on router) | New network + SSID on the router. No tagging needed at all. | Nothing |
| Router + wired APs, direct cables | Router: VLAN tagged on AP ports. AP: VLAN tagged on uplink, SSID mapped. | Nothing |
| Router + unmanaged switch + APs | Same. Most unmanaged switches pass tagged frames; the path test (V3) proves it per AP. | Replace switch if the test fails |
| Router + managed switch (incl. upstream switch 192.168.1.2) | Same, plus a per-switch port list: "port 1 (to router): VLAN 1 untagged, 20 tagged". | Set ports by hand; then run the path test |
| Non-OpenWrt managed switch | Never configured by OpenManage. Instructions use generic words: trunk = tagged, access = untagged + PVID. Short notes for common UIs (TP-Link Easy Smart, Netgear, UniFi). | Same as above |
| Wireless backhaul (802.11s mesh, WDS, repeater) | Tagging over plain Wi-Fi backhaul is unreliable, so no tagged VLAN there. Guest still works via an AP-local guest zone (own subnet, NAT, LAN blocked) (V10). Full VLANs over mesh only with batman-adv (V11, advanced). | Cable the AP, or accept guest-only |
| OpenWrt switch enrolled in OpenManage | Configured like an AP uplink (trunk and access ports via the same flow). | Nothing |
| AP not managed by OpenManage | Shown as unknown in the path. VLAN SSIDs only on managed APs. | Optional |
| Wired device on a VLAN (TV, camera) | Opt-in access port: port becomes VLAN-only untagged (V6). Refused on any port carrying management or an uplink. | Tick the opt-in |

## Device support

| Device type | v1 | Notes |
|---|---|---|
| DSA switch (e.g. AX23, mt7621) on 23.05, 24.10, 25.x | Yes | `bridge-vlan` sections on `br-lan`; VLAN 1 untagged + PVID on every existing port, new VLAN tagged on trunk ports. |
| Plain multi-NIC bridge (e.g. NanoPi R5S, x86) | Yes | Same `bridge-vlan` model on the Linux bridge. |
| swconfig (older devices with a built-in switch chip, e.g. Archer C7, many ath79 and mt7620 boards) | Planned (V8), after a lab device | Same features for the user; only the config underneath differs (`switch_vlan`, CPU port tagged). Until V8 these devices show "VLANs not yet supported"; everything else keeps working. |
| OpenWrt 22.03 or older | Refused | Upgrade via pillar 2 first. |
| DSA hardware that cannot filter VLANs | Refused | Detected when V3 test fails. |

Detection is read-only from the live `uci export network` and `ubus call network.device status`: `config switch` means swconfig; DSA ports have `dsa` uplink device; else plain bridge.

## Safety rules

1. Additive only: never change `lan`, its subnet, DHCP, the management address, existing SSIDs or passphrases.
2. Every device write uses the Section 3 workflow: preview diff, stale check, backup, `uci apply` with 60 s rollback, read-back over a fresh SSH connection, then confirm.
3. Extra read-back for network changes: before confirm on the router, OpenManage also checks every AP that was reachable before still answers over SSH. Any AP lost means no confirm, so the router rolls back by itself.
4. Order: router first (the VLAN must exist upstream), then each AP one at a time, stop at first failure. Undo goes the other way: APs, then router.
5. Refuse any change to a port that carries management or an uplink, except adding a tagged VLAN.
6. No client is moved without a per-change opt-in tickbox (access ports V6, moving an existing SSID V7).
7. RADIUS stays off. Dynamic VLANs per user are out of scope until pillar 10.
8. Typed operations only (`vlan.plan`, `vlan.path_test`, `vlan.apply_router`, `vlan.apply_ap`, `vlan.remove`). No raw UCI from the browser.
9. Switches are never configured by OpenManage.

## Presets

The user picks a preset and an optional name. VLAN id and subnet are suggested (id 20/30/40, subnet `192.168.<id>.0/24`), checked for clashes against IPAM subnets, WAN and other VPN routes; editable.

| Preset | Internet | Reaches LAN | LAN reaches it | Extras |
|---|---|---|---|---|
| Guest | Yes | No | No | Client isolation on; router only gives DHCP and DNS. Network named `guest...` so pillar 5 QR, temporary keys and E4 work. |
| IoT | Yes | Only established replies + pinholes to Home Assistant (MQTT 1883, ESPHome 6053, HA 8123 webhooks) | Yes | Optional mDNS reflector (opt-in, warns about casting and printers). |
| Cameras | No (optional) | No | Yes (NVR, HA) | NTP and DNS from router only. |
| Custom | User choice | User choice | User choice | Advanced. |

Existing pillar 5 guest network: if a `guest*` network already exists on the router, the wizard offers "extend this guest network to APs" instead of creating a second one. Its SSID and passphrase stay unchanged.

New SSIDs need a passphrase write, so V5 Wi-Fi mapping depends on S4 secret writes (pillar 7). The same SSID and VLAN go on every chosen AP so clients roam within one subnet.

## User flow (wizard)

1. **Pick:** "What do you want to separate?" Guest / IoT / Cameras / Custom.
2. **Check:** OpenManage reads every device and draws the path router to switch to AP (V1). Shows per AP: ready, needs switch setup, needs cable, unsupported.
3. **Plan:** per device diff, per switch port list, blockers. Print or copy checklist (V2).
4. **Switches:** user sets switch ports and ticks "done" (skipped when none).
5. **Test:** tagged-path test to each AP (V3). Green means safe to apply.
6. **Apply:** router, then APs, with progress and per-device rollback (V4, V5).
7. **Done:** new SSID QR (pillar 5), IPAM shows the new subnet, Undo button.

## Steps

Each step is one small PR, tested in the lab first, then on the AX23 and main router.

- [ ] **V1 Discovery (read-only).** Per device: version, DSA/swconfig/bridge, ports and link state, existing VLANs and networks, wireless backhaul. Router `bridge fdb` shows which port each AP's MAC is behind (no package needed). Manual mark for switches in between (unmanaged / managed, model). Optional opt-in `lldpd` later.
- [ ] **V2 Plan (read-only).** Presets, id and subnet suggestion with IPAM clash check, per-device UCI diff, per-switch instructions, blockers list. Nothing written.
- [ ] **V3 Path test.** Uses the chosen VLAN id itself (so switch settings from V2 are what get tested), before it carries any network: temporary tagged device with link-local addresses on router and one AP, ping across, remove. Both sides use 60 s rollback, so a stuck test cleans itself up.
- [ ] **V4 Router apply.** Router-only scenario end to end: `bridge-vlan` (VLAN 1 untagged unchanged, new VLAN tagged on AP ports), interface, DHCP, firewall zone from preset, optional new SSID on the router. Undo removes it all.
- [ ] **V5 AP apply.** Tagged uplink, bridge interface (proto none), new SSID mapped to it. One AP at a time via the runs engine. Needs S4 for the passphrase. Unblocks guest E4 on APs.
- [ ] **V6 Access ports (opt-in).** Set a chosen free port to VLAN-only untagged. Refused on management and uplink ports.
- [ ] **V7 Move an existing SSID to a VLAN (opt-in).** SSID and passphrase unchanged; clients rejoin and get new addresses, so a tickbox is required.
- [ ] **V8 swconfig support**, after a swconfig lab device.
- [ ] **V9 IoT extras:** HA pinholes picker, opt-in mDNS reflector (umdns or avahi).
- [ ] **V10 AP-local guest zone** for APs on wireless backhaul (guest only; double NAT, no seamless roaming to wired APs' guest).
- [ ] **V11 batman-adv mesh** carrying VLANs (advanced, opt-in package install).
- [ ] **Later:** per-passphrase VLAN (`wpa_psk_file` with `vlanid`, no RADIUS); RADIUS dynamic VLAN (pillar 10).

## Lab and device tests

- Container lab: V1-V4 with two OpenWrt containers (router and AP) on a Docker bridge; plain-bridge path only.
- OpenWrt VM: rollback after a deliberately broken router apply.
- AX23 (DSA): V3 and V5 on the real device, through upstream switch 192.168.1.2.
- Main router (NanoPi R5S, 25.12): V4 only after the AX23 run passes, at Nishant's desk.

## Decisions (Nishant, 2026-11-09)

- Switches: both managed and unmanaged must be covered; his 192.168.1.2 is managed. Design is for all users, not only his network.
- First VLAN: Guest, then IoT.
- His APs are all wired; other setups (mesh, repeaters) still covered (V10, V11).
- swconfig: explained; planned as V8 so older devices get the same features later.
- V5 waits for S4 secret writes: OK for now.
