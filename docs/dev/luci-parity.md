# LuCI parity checklist

Part of the plan · all docs · [full settings](settings-full.md) (L24) · [UI](ui.md)

The "done" test of [full settings](settings-full.md) section 1: walk every LuCI menu entry on OpenWrt 24.10 and 25.12 and show where OpenManage covers it, or why it does not. Rows below are menu entries, not UCI options; option-level detail stays in [settings-full](settings-full.md) section 7. One owner per fact still holds: a row names the screen that edits it, and editors link there.

## Contents

[1. Method and status words](#1-method-and-status-words) · [2. Status](#2-status) · [3. System](#3-system) · [4. Network](#4-network) · [5. Services](#5-services) · [6. VPN](#6-vpn) · [7. In-page tabs](#7-in-page-tabs) · [8. Not copied](#8-not-copied) · [9. Device walk](#9-device-walk)

## 1. Method and status words

Menu titles come from the LuCI menu definitions, not from memory: `luci-mod-status`, `luci-mod-system`, `luci-mod-network`, `luci-app-firewall` and `luci-proto-wireguard` under `root/usr/share/luci/menu.d/`, read on 2026-11-24 from branch `openwrt-24.10` (column **24.10**) and branch `openwrt-25.12` (column **25.12**). Where the branches differ the row says so. `master` is not used: it is ahead of the 25.12 branch and adds entries 25.12 does not ship (Password Policy, Plugins, a separate Switch/VLAN config page), so it would overstate coverage. An entry appears only when its package is installed, so Services and VPN rows are conditional.

Status words:

| Word | Meaning |
|---|---|
| **Built** | The screen exists and covers the entry today. |
| **Partial** | The screen exists but covers part of the entry; the slice finishes it. |
| **Not built** | No screen yet; the slice is named. |
| **No slice** | A gap this checklist found. No slice covers it; needs a decision before L24 can be called done. |
| **Not copied** | Deliberate; the reason is in section 8. |

Level is the lowest mode that shows the screen ([settings-full](settings-full.md) section 3): Simple, Advanced, Expert.

The status is the design and build state, not a device result. No row is device-verified yet; section 9 is the walk that ticks them.

## 2. Status

| LuCI entry | 24.10 | 25.12 | OpenManage screen | Level | Slice | Status |
|---|---|---|---|---|---|---|
| Overview | Yes | Yes | Device page Overview | Simple | – | Built |
| Routing (live routes) | Yes | Yes (also a JSON view) | Device page Status tab > Routes | Advanced | L22 | Not built (stored routes only, S12) |
| Firewall (counter view) | Yes | Yes | Status tab > Firewall counters | Advanced | L22 | Not built |
| System Log | Yes | Yes | Status tab > Logs, system | Advanced (Admin; a setting opens it to Operator) | L22 | Not built |
| Kernel Log | Yes | Yes | Status tab > Logs, kernel | Advanced (Admin) | L22 | Not built |
| Processes | Yes | Yes | Status tab > Processes (list only, no kill) | Advanced | L22 | Not built |
| Channel Analysis | Yes | Yes | Wi-Fi > Channels | Simple | – | Built |
| Realtime Graphs > Load | Yes | Yes | none | – | – | No slice (Usage shows traffic, not load) |
| Realtime Graphs > Bandwidth | Yes | Yes | Usage | Simple | – | Built (B0-B2); live view B3 held |
| Realtime Graphs > Wireless | Yes | Yes | Wi-Fi > Networks, client signal | Simple | – | Partial (current signals, no live graph) |
| Realtime Graphs > Connections | Yes | Yes | Usage, live view | Simple | B3 | Not built (B3 held) |
| WireGuard (status) | With package | With package | Settings > Services > WireGuard | Advanced | L21 | Not built |

## 3. System

| LuCI entry | 24.10 | 25.12 | OpenManage screen | Level | Slice | Status |
|---|---|---|---|---|---|---|
| System (hostname, time, logging, description) | Yes | Yes | Settings > Name and time | Simple | L10 | Partial (name, zone, clock; logging and description missing) |
| Administration > Router Password | Yes | Yes | Settings > Access > Device password | Advanced | L11 | Built 2026-12-08 (OpenManage makes the password, shown once; admin password + typed name; unit + demo, lab pending) |
| Administration > SSH Access | Yes | Yes | Settings > Access | Advanced | L11 | Built 2026-12-08 (password login, SSH network never internet-side, port read-only; unit + demo, lab pending) |
| Administration > SSH-Keys | Yes | Yes | Settings > Access > SSH keys | Advanced | L11 | Built 2026-12-08 (list by fingerprint, add, remove; OpenManage key protected; unit + demo, lab pending) |
| Administration > HTTP(S) Access | Yes | Yes | Settings > Access > Device web page, Trusted certificate | Advanced | L11 | Partial (listen addresses, rebinding filter built 2026-12-08; certificate and HTTPS-only already built) |
| Administration > Repo Public Keys | Yes | Yes | none | – | – | No slice |
| Software | Yes | Yes | Device page Software tab | Advanced | – | Built |
| Startup (services) | Yes | Yes | Settings > Services | Advanced | L19 | Partial (three fixed restarts today) |
| Scheduled Tasks | Yes | Yes | Settings > Services > Scheduled tasks | Expert | L20 | Not built |
| Mount Points | Yes | Yes | Settings > Storage | Advanced | L19 | Not built |
| LED Configuration | Yes | Yes | Settings > Lights (plus "Find this device", L23) | Advanced | L19 | Not built |
| Backup / Flash Firmware | Yes | Yes | Backups, Firmware | Simple | – | Built |
| Reboot | Yes | Yes | Device page | Simple | – | Built |

`master`, which is ahead of the 25.12 branch, adds Password Policy and Plugins under Administration; neither 24.10 nor 25.12 ships them, so they are out of scope here until a release carries them.

## 4. Network

| LuCI entry | 24.10 | 25.12 | OpenManage screen | Level | Slice | Status |
|---|---|---|---|---|---|---|
| Interfaces | Yes | Yes | Settings > Interfaces | Advanced; Internet and Local network cards in Simple | L12 | Partial (8 options, static address move) |
| Interfaces > Devices (bridges, MTU, MAC) | Yes | Yes | Settings > Interfaces > Ports and bridges | Advanced | L13 | Not built |
| swconfig Switch | Yes (swconfig only) | Yes (swconfig only) | Network > VLANs prints instructions; it never writes switch config | – | vlans | Not copied (see section 8) |
| Wireless (radio) | Yes | Yes | Settings > Wireless | Advanced; Simple uses Auto channel | L14 | Partial |
| Wireless (SSIDs) | Yes | Yes | Wi-Fi > Networks (owner), advanced detail in Settings > Wireless | Simple (name, password); Advanced (rest) | L14 | Partial (no add or delete) |
| Routing (static routes, rules) | Yes | Yes | Settings > Routes | Advanced (IPv4), Expert (IPv6 and rules) | L16 | Not built |
| DHCP and DNS | Yes | Split into DHCP and DNS | Settings > DHCP and DNS, Names; static leases in Addresses | Advanced; Local network card in Simple | L15 | Partial |
| Diagnostics | Yes | Yes | Device page Tools | Advanced | L23 | Not built (fixed triage checks only) |
| Firewall > General Settings (defaults, zones, forwardings) | Yes | Yes | Settings > Firewall | Advanced | L17 | Partial (6 options, unsafe P2-8) |
| Firewall > Port Forwards | Yes | Yes | Settings > Firewall; Simple "Open a port" card (router only) | Simple, Advanced | L18 | Not built |
| Firewall > Traffic Rules | Yes | Yes | Settings > Firewall > rules (generic list) | Advanced | L7, L18 | Partial (list only) |
| Firewall > NAT Rules | Yes | Yes | Settings > Firewall | Expert | L18 | Not built |
| Firewall > IP Sets | Yes | Yes | Settings > Firewall | Expert | L18 | Not built |
| Firewall > Custom Rules (`/etc/firewall.user`) | Yes | Yes | Settings > Services, typed file replace | Expert | L20 | Not built |
| SQM QoS | With package | With package | Home "faster routing" offer (OB4); Settings > Services > SQM | Simple (offer), Advanced (form) | L21 | Partial |

## 5. Services

LuCI shows a Services menu only for installed apps; there is no fixed list. These are the ones a home build commonly has, plus the ones OpenManage plans a screen for. Any other installed app (frp client or server, QoS, Dual Channel Wi-Fi, Statistics, and so on) is reached through Expert > All settings (L9); that single escape hatch is the coverage answer for every app with no dedicated screen, so those are not listed row by row.

| LuCI entry | OpenManage screen | Level | Slice | Status |
|---|---|---|---|---|
| Dynamic DNS | Settings > Services > Dynamic DNS | Advanced | L21 | Not built |
| UPnP IGD & PCP | Settings > Services > UPnP | Advanced | L21 | Not built |
| Adblock (and its subpages) | Expert > All settings (raw UCI) | Expert | L9 | Not built (no dedicated screen, decision 14) |
| HTTPS DNS Proxy | Expert > All settings (raw UCI) | Expert | L9 | Not built (no dedicated screen, decision 14) |
| MultiWAN Manager (status and setup pages) | Expert > All settings (raw UCI) | Expert | L9 | Not built (no dedicated screen) |
| Statistics (graphs and setup) | Expert > All settings (raw UCI) | Expert | L9 | Not built (no dedicated screen) |
| Usteer | Wi-Fi > Roaming > 802.11k and usteer steering | Advanced | wifi | Built |

## 6. VPN

| LuCI entry | OpenManage screen | Level | Slice | Status |
|---|---|---|---|---|
| WireGuard peers and handshakes | Settings > Services > WireGuard | Advanced; keys in Expert | L21 | Not built |
| OpenVPN | none | – | – | Not copied (decision 13: WireGuard only) |
| Tailscale | none | – | – | Not copied (decision 13: WireGuard only) |

The VPN menu itself exists only when one of those apps is installed. WireGuard interfaces are created under Network > Interfaces, which the Interfaces row covers. On 25.12 the Tailscale app puts its page under Services rather than VPN; either way it is not copied.

## 7. In-page tabs

Tabs that LuCI draws inside a menu page, so they carry no menu entry of their own:

- **Interfaces > Global options** (packet steering, ULA prefix): Settings > Interfaces, L13.
- **Interfaces > bridge VLAN filtering** (DSA): Network > VLANs (owner), built. Neither branch has a separate Switch/VLAN menu entry for it.
- **Routing > IPv4/IPv6 routes and rules**: Settings > Routes, L16; IPv6 and rules sit in Expert.
- **Firewall tabs**: each is its own row in section 4.
- **Wireless > radio and interface tabs**: L14 rows in section 4.
- **DHCP and DNS > General, Advanced, Hostnames, Static Leases, IP Sets**: rows in section 4; static leases belong to Addresses.

## 8. Not copied

Reasons from [settings-full](settings-full.md) section 3.3 and the decisions in section 8 there:

- **swconfig and DSA switch configuration.** OpenManage never writes switch settings. Network > VLANs owns bridge VLANs and prints a recipe for the rest; a wrong switch write cuts the network with no remote recovery.
- **OpenVPN and Tailscale.** Decision 13: WireGuard is the only VPN.
- **LuCI language, theme and its own packages.** Not users' jobs.
- **Hardware recovery and fleet flashing.** Out by earlier decision.
- **Killing processes, a free command box, a free file editor.** Never: typed operations only. Logs, processes and routes are read-only views (L22).

## 9. Device walk

This is the remaining L24 step and the reason no row is ticked yet. On the main router (**25.12**) and the AX23 AP (**24.10**, then its 25.12 image), open LuCI and walk sections 2 to 6 in order. For each row confirm the menu title still matches, open the OpenManage screen named in the row, and tick the row here with the date and device. A row that does not match is fixed in this file first, then in code or in its slice.

Until that walk is done, LuCI is not redundant and this checklist is a design map, not a result.
