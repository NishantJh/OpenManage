# VLANs

Additive VLAN design: discovery, plan, path test, router and AP apply, SSID mapping, access ports, presets and firewall rules, and switch setup. User page: ../../features/vlans.md. IoT preset table and Home Assistant pinholes: ../../features/iot-vlan-home-assistant.md.

## Rules

- Additive only. The LAN subnet, DHCP, address, SSIDs and untagged default role are never changed by a VLAN apply.
- No client is disconnected or moved without a per-change opt-in (V6 access ports, V7 move SSID).
- Existing SSIDs and passwords are never changed. New SSIDs take the sealed passphrase path (S4).
- RADIUS stays off. Dynamic per-user VLANs wait for pillar 10.
- DFS channels (5 GHz 52-144) are refused for VLAN SSIDs.
- No hardcoded IPs, SSIDs or subnets. Works on any network.
- OpenManage never configures switches. Switch instructions are generic.
- Every device write uses the Section 3 workflow: preview, stale check, backup, apply with rollback, fresh read-back, confirm.
- Router first, then APs one at a time. Stop at the first failure. Undo goes APs, then router.
- Refuse any change to a management or uplink port, except adding a tagged VLAN.
- The router admin page is never reachable from a new network. No preset unlocks it.
- Typed operations only. No raw UCI from the browser.
- Timers: router path test 120 s, AP 90 s. The ping window ends 30 s before the router timer.
- Refuse a preview for a VLAN ID already in use on the device. Preview TTL 10 minutes. One apply or test at a time.
- Before router confirm, every previously reachable AP must still answer over SSH. Otherwise the router rolls back.
- Code: `cmd/openmanage/vlanplan/`, `vlan_apply.go`, `vlan_ap_apply.go`, `vlan_ssid.go`, `vlan2.go`, `vlan_path.go`, `avahi_conf.go`.

## How it works

### Core idea: additive only

The LAN keeps its subnet, address, DHCP, SSIDs and untagged default role. One thing moves, once, when the first VLAN turns on filtering: `lan` goes from bare `br-lan` to `br-lan.1` (same address; a device that gets its address by DHCP keeps its lease because the old MAC is pinned with `macaddr` and the old client id (`01` + MAC) with `clientid`; the plan is refused if that MAC is unknown, or if the device sends a DUID client id and no DHCP server holds a MAC reservation for it (`Input.Reserved`, set by `markReservedDevices` from any plan device's `dhcp host` section with `ip` and `mac`; a reserved DUID client is pinned by `macaddr` only and passes) (`network.globals.dhcp_default_duid` set, no `clientid`): its IAID follows the network device, changes on the move to `br-lan.1`, and cannot be pinned, so the server would give another address. Give such a device a fixed address first: the blocker shows **Reserve this address**, see below). On OpenWrt 25.12 an address left on bare `br-lan` stops answering once filtering is on. A bridge that already has `bridge-vlan` sections is not touched. A new VLAN is only added: tagged on device-to-device links, and as a new SSID or a chosen port. Removing what was added gives back the old network exactly.
The path test pins the same MAC and client id on a moved DHCP-client interface (a DUID client is a blocker finding unless a MAC reservation exists, same reason; after **Reserve this address** the blocker clears), so the temporary `<bridge>.1` keeps the lease and the management ping still reaches the device. **Reserve this address** (`cmd/openmanage/reserve_address.go`, `POST /api/devices/{id}/reserve-address/preview`, web `ReserveAddress.tsx`): shown under the `dhcp_duid` path-test finding, the plan device with `reason_code` `dhcp_duid`, and in the Addresses row menu of an enrolled non-DHCP-host device (`managed_device_id`, admin only). The server reads only the store: the device's MAC (`device_facts`, else a stored neighbour row for its address, so client tracking can be off), its management address and a hostname from its name. It picks the DHCP host whose stored LAN subnet holds the address (one candidate: that one; several with no subnet match: the only router; otherwise refuses in plain words), then runs the normal reservation `add` preview on it. Apply is the usual reservation apply (60 s rollback, read-back, undo in the reservation history). It never changes the address, so no client moves. After Apply the user previews the test or plan again. The LAN-drop warning names the device and says the reservation keeps the lease when one exists; it does not claim a DUID client is refused after the blocker clears.

Undo of an older VLAN run while a newer applied run shares the router refuses with "undo that one first".

### Built steps

- V1 discovery, V2 plan, V3 path test, V4 router apply, V5 AP side: V5a AP apply, V5b new-SSID mapping.
- V6 access ports (opt-in). V7 move existing SSID (opt-in).
- V9 mDNS reflector and V10 AP-local guest zone, behind the `vlan2Unlocked` gate (open). A real wireless-backhaul AP and guest client are not yet tested.
- Horaco recipe card (untested on hardware). Simple seven-step wizard (`VlanWizard`).
- V8 swconfig is built and switched off (`swconfigUnlocked` is false). It shows "VLANs not yet supported".

### Scenarios and device support

| Setup | What OpenManage does | User does |
| --- | --- | --- |
| Router only (Wi-Fi on router) | New network and SSID on router; no tagging | Nothing |
| Router plus wired APs | Router and AP tagging, SSID mapping | Nothing |
| Unmanaged switch | Same; path test proves it per AP | Replace switch if the test fails |
| Managed switch | Same, plus per-switch port list | Set ports by hand, then run path test |
| Non-OpenWrt managed switch | Never configured. Generic instructions | Follow them |
| Wireless backhaul (mesh, WDS, repeater) | No tagged VLAN. AP-local guest zone (V10) only | Cable the AP, or accept guest-only |
| AP not managed (stock, UniFi, Omada) | Not configured. Instructions only | Follow them |
| Wired device on a VLAN (TV, camera) | Opt-in access port (V6). Refused on management or uplink ports | Tick opt-in |

- DSA switch (AX23 and similar) on 23.05, 24.10 and 25.x: supported.
- Plain multi-NIC bridge (NanoPi R5S, x86): supported.
- OpenWrt 22.03 or older: refused. Hardware that cannot filter VLANs is refused when the path test fails.
- Detection is read-only from `uci export network` and `network.device status`.

### Generated instructions for other devices

- Managed switch: turn on 802.1Q, add VLAN `<id>`, set it tagged on router and AP ports, keep VLAN 1 untagged there. Optional wired guest port: VLAN `<id>` untagged, VLAN 1 removed, PVID `<id>`. Never on the router, AP or computer port. Save, then run the path test.
- Unmanaged switch: nothing to set. The path test shows whether it works.
- Stock or other AP: add a Wi-Fi network with the SSID and VLAN ID, leave main Wi-Fi untagged. Never use the AP's own guest switch with this VLAN, because it bypasses router rules.
- ISP router in front: nothing to set.

### Presets and firewall rules

Presets: Guest, IoT, Cameras, Custom. VLAN IDs suggested as 20, 30, 40, with subnet `192.168.<id>.0/24`, checked against IPAM subnets, WAN, VPN and live routes. Editable.

### Firewall rules per preset

Meanings: Allowed (the device may start that connection), Blocked, Replies always pass, Locked (no preset or user can change it), Ask (a yes/no question that blocks nothing until answered).

Every new network gets: replies pass (locked); router admin, OpenManage web and SSH blocked (locked); DNS (53), DHCP (67-68) and NTP (123) to the router allowed; other router ports blocked and Ask; IPv6 off in v1; mDNS off.

| Direction | Guest | IoT | Cameras | Custom |
| --- | --- | --- | --- | --- |
| New network to internet | Allowed | Allowed | Blocked, Ask | User |
| Main LAN starts to new network | Blocked | Allowed | Allowed | User |
| New network starts to main LAN | Blocked | Blocked except pinholes | Blocked | User |
| Devices on new network reach each other | Blocked (Wi-Fi isolation) | Allowed | Allowed | User |
| Router DNS, DHCP, NTP | Standard | Standard | Only DNS, DHCP, NTP | Locked rows only |

- Cameras pinhole: none by default. The user picks the NVR address and ports (RTSP 554 suggested). Ask first.
- Custom starts with locked rows and router DNS, DHCP and NTP only.
- Client isolation is Wi-Fi only. Do not promise isolation on wired ports.
- An external DHCP server needs a relay. The plan warns and does not configure it.
- Existing `guest*` network: offer "extend to APs" instead of a second one. Its SSID and passphrase stay unchanged.
- V10 AP-local guest zone: internet allowed; router settings blocked; DNS, DHCP, NTP to router only; no path to main LAN; Wi-Fi isolation on; NAT out only. Never bridged to LAN.
- Wizard, preview and apply read the same rule rows: name, from, to, port and protocol, action, locked, asked, plain text.

### Switch setup (Horaco and similar)

The user sets switches by hand, one port per step. The lab recipe runs on Docker Linux bridges only. Real Horaco or SST-WTG4E2S hardware is untested. Path-test every port change before Save.

Rules for the user: keep management on VLAN 1 untagged everywhere; keep the PC on access VLAN 1; one port per step; never press Save until the path test passes; work from the far AP port toward the router, the PC port last. Never use LAG, trunk groups or port trunking. They cut PC access and force a reset.

Lessons from the 2026-11-10 live test, kept as rules: bridge filtering on bare `br-lan` cut management for about a minute (fixed by the `<bridge>.1` move in the same apply); equal rollback timers raced (router 120 s, AP 90 s).

## Open work

| id | item | needs |
| --- | --- | --- |
| V8 | swconfig support (built, switched off) | Lab device to prove CPU port and port numbering |
| V9 | HA pinhole picker (the plan accepts the address today) | UI build |
| V10 | Real wireless-backhaul AP and guest client test | Spare AP and a guest client |
| V11 | batman-adv mesh carrying VLANs (advanced, opt-in) | Design and test |
| - | Real Horaco / SST-WTG4E2S path-test run | Owner approval |
| - | Live AX23 run and main-router failure drill | Owner's bench |
| - | Per-passphrase VLAN (`wpa_psk_file` with `vlanid`, no RADIUS) | Design |
| - | RADIUS dynamic VLAN | Pillar 10 |
| - | Pick-and-choose firewall editor (spec, not built) | Build after V4 (done). Household admins see device picks, or admin only (default: admin only). Print use: later |

The editor spec: plain-word uses map to rule rows (browse and stream, smart home to Home Assistant, main LAN controls devices, devices talk to each other, NVR records cameras, cameras to cloud, find devices by name, printing, IPv6). Locked rows are never editable. No row may open the whole LAN or router admin. Every block is an Ask. Preview data equals apply data.

## Decisions

- Cover managed and unmanaged switches. The design is for all users.
- First VLANs: Guest, then IoT.
- Mesh and repeaters are covered by V10 and V11.
- Nothing is blocked without asking.
- Switch setup stays manual. OpenManage does not configure switches or VLAN-carrying Wi-Fi links.
