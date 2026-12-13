# Task hubs (Flux-inspired layout)

Plan for regrouping the sidebar by task instead of by object. Status: design only, owner picked option B on 2026-12-12. Build waits for the owner's go. Mockups: project files `designs/ui-v3/flux-ia/` (before = real demo build, after = wireframe). Plan section: [plan.md 28](../../../plan.md).

## Why

Flux (GPL, ideas only, no code or art copied) groups its sidebar by what the user wants to do: Internet, Local network, Security, Wi-Fi & Mesh, each a hub with plain tabs. OpenManage groups by object: internet, DNS, firewall, smart queue, VPN and dynamic DNS live in Devices > router > Settings under LuCI names. Mesh setup is spread over four places (Wi-Fi Networks card, device page Link by Wi-Fi, Add device step, Home card).

## Rules

- Nothing built is removed. Pages and cards move; old URLs redirect.
- Sidebar stays at 12 items or fewer (ui.md layout rule 1).
- A hub tab renders the same settings component, store read and basket as the device Settings page. No second write path. The device Settings page keeps every LuCI-style page for Expert.
- A hub that edits the router picks the device whose role is router. With more than one router, a device picker shows in the header. In AP-only mode (main router is not OpenWrt) the Internet hub shows a read-only notice and no fields.
- Simple: one guided card at a time, plain names. Expert: tables, technical names in small mono text, and a folded "Where to see this in LuCI" row on each hub tab.
- Every hub page has an eyebrow (hub name), a title and a one-line purpose.

## Sidebar after

| Group | Items |
| --- | --- |
| Overview | Home, Devices, Map, Usage |
| Network | Wi-Fi & mesh, Guest Wi-Fi, Internet, Local network, Security |
| System | Updates, Health & logs, Settings |

## What moves where

| Today | After |
| --- | --- |
| Wi-Fi tabs Networks, Clients, Roaming, Channels, Wi-Fi users | Wi-Fi & mesh: Networks, Mesh & extend (new), Clients, Roaming, Channels, Wi-Fi users |
| Mesh groups card, Link by Wi-Fi entry, mesh Home card target | Wi-Fi & mesh > Mesh & extend: "Extend Wi-Fi to a room" card, mode card (Main router, Cable access point, Wireless extender), access point list with role and link. Device page and Add device keep their entry points, which open this flow |
| Guest Wi-Fi | Unchanged (own item, owner decision 2026-11-16) |
| Device Settings > Interfaces (WAN part), SQM cards, Dynamic DNS, IPv6 options | Internet: Connection, Dual WAN, Speed & smart queue, Dynamic DNS, IPv6 (Expert) |
| Dual WAN page "Network > Internet backup" ([dual-wan](dual-wan.md)) | Internet > Dual WAN tab (same D1-D5 slices, new path) |
| Addresses (all tabs), Device Settings > DHCP and DNS, Connections > VLAN plan | Local network: Addresses tabs, DHCP and DNS, Segments (VLAN plan) |
| Port forwarding, Device Settings > Firewall, UPnP, WireGuard | Security: Port forwarding, Firewall, UPnP, VPN (WireGuard), Blocked clients |
| Connections picture (Topology, Infrastructure) | Map > Network picture tab |
| Checks, Activity, Connections > Path test, device Tools | Health & logs: Checks, Activity, Path test, Diagnostics |
| Care group | System group (label only) |

Kick a client off Wi-Fi (PR 1182) stays a row action on Wi-Fi & mesh > Clients and on the client drawer.

## Slices

| id | Slice | Depends on |
| --- | --- | --- |
| H0 | Shell: `nav.ts` groups and labels, redirects for moved routes, palette entries, `g` shortcuts, phone More sheet | go |
| H1 | Wi-Fi & mesh > Mesh & extend tab, mode card, extend card | H0 |
| H2 | Internet hub: router picker, Connection, Speed & smart queue, Dynamic DNS, IPv6; Dual WAN tab hosts D4 | H0 |
| H3 | Local network hub: Addresses, DHCP and DNS, Segments | H0 |
| H4 | Security hub: Port forwarding, Firewall, UPnP, VPN, Blocked clients | H0 |
| H5 | Health & logs hub, Map > Network picture tab | H0 |
| H6 | Hub header (eyebrow, purpose), Expert LuCI fold, docs/features pages | H1-H5 |

Each slice: real mockup | build (1440 + 390, light + dark, Simple + Expert), layout guards green, ui.md route map and docs/features updated in the same PR, lab UI run before its gate opens.

## Done when

- Every row in "What moves where" is reachable from the sidebar in Simple and Expert, old URLs redirect, and the palette finds each tab.
- A new user finds the internet connection, dual WAN, DNS and port forwarding without opening a device page.
- Lab UI run passes on the lab router and AX23.
