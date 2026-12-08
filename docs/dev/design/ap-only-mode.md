# AP-only mode: OpenManage with a main router that is not OpenWrt

Scope: OpenManage manages access points behind a main router that OpenManage does not manage. User page: [AP-only](../../features/ap-only.md). Related: [one-button setup](one-button-setup.md) (first contact), [addresses](addresses.md), [connections](connections.md).

Status: live. Gate `apOnlyUnlocked` is open (`ap_only_gate.go`). AO0, AO2, AO3, AO6, AO7 are built. AO1, AO5, and the AE1-AE4 UI are built and live. AO4 is folded into OB0b.

## Rules

- The mode is derived, never stored. No managed device has role `router` means AP-only (`networkMode(store)`). An offline router keeps router mode. Adding an OpenWrt router switches features on by itself. Nothing is removed.
- Two capabilities, not one mode: `router` (WAN, firewall, SQM, port forwards) from role `router`; `dhcp` (leases, reservations, pools) from the `dhcp_host` flag. One capability table: `routerCapabilities`.
- Upgrade safety: an unroled device with a WAN interface or a LAN DHCP server keeps router mode until the role question is answered.
- The web greys router features from the table. The server also refuses router writes with `409 router_required` and a plain sentence. Greying is never the only guard.
- Never contact the foreign router with a login, a guessed password, or a write. Detection reads what managed devices already know, plus at most one read-only fingerprint on click.
- The foreign router is shown as a plain named node on Topology and Map. Never managed. No actions.
- Refused in this mode: turning on an AP's own DHCP server or IPv6 handout (`ra`, `dhcpv6`, `ndp`).
- Anything that needs the router's data offers a copy block for the user to apply in the router's own page. OpenManage never claims it applied them.
- Plain words only: "Your main router is not managed by OpenManage." No mode name shown.

## 3 Detecting the router (`router_fingerprint.go`)

Layers, cheapest first. Each result is stored with source and time.

1. Managed devices with role `router`. Done.
2. Facts the APs hold (routes, ARP, DNS, subnet): the foreign router's address and MAC. No contact.
3. First-run question: "What is your main router?" OpenWrt, Something else, Not sure. Stored as `router_kind`.
4. "Check my router" (admin, click only, private IPv4 only): one short read each of `GET /` and `/cgi-bin/luci/` and the TCP 22 banner. No login, cookie, redirect, or write; body capped at 64 KiB. LuCI means `openwrt`. Another web page means `other`. Dropbear alone or silence means `unknown`. Audited as `router.fingerprint` without credentials.

If the user says OpenWrt and the check says other, one plain question is asked and the user wins. Several gateways or none: ask; do not guess.

## 4 Feature table (summary)

With no OpenWrt router, AP inventory, status, backups, firmware, Wi-Fi, roaming, channels, Wi-Fi link, one-button AP setup, RADIUS, alerts, users, and API all work. Greyed: fresh router setup, WAN, PPPoE, DHCP server and reservations, DNS names, firewall, ports, NAT, UPnP, SQM, and router backups. Usage shows AP and client Wi-Fi counters only. Guest Wi-Fi uses the shared network (see [guest-wifi](guest-wifi.md) section 5).

IPAM in this mode says "seen on the network", not "leased". Lease rules are off. Subnets come from the APs' own LAN interfaces.

## 5 Screens

- Home shows one dismissible card until answered, with an admin-only "Check my router" action.
- Router-only pages keep their place in the menu and show a greyed card with an "Add an OpenWrt router" action. Nothing errors on click.
- Devices lists the foreign router as "Main router, not managed" with no actions.
- Addresses replaces reservations with "Reserved on my router" and a copy block.

## 6 Fresh device on a clashing address (`PrepareDevice.tsx`)

A fresh OpenWrt AP answers at `192.168.1.1`, runs DHCP, and has no root password. A fresh device never joins the live network before it has its own address. The clash is either the same address as the foreign router, or a second DHCP server on the wire.

Fix: one-button section 6.1, path A. One SSH line or a LuCI paste; the PC is cabled to the device only; the user types only the device password.

- Default mode `follow` (AE1): the command turns DHCP and IPv6 handout off, installs a per-run setup key, sets hostname `OM-AP-xxxxxx`, and makes LAN a DHCP client. No address question. After plug-in, AE2 finds the device by its setup key, keyed by MAC and host key. `static` stays as an option.
- The PC step is computed: if the home subnet overlaps `192.168.1.0/24`, the wizard says to disconnect the PC from it while cabled.
- The "is it free" probe runs from a managed AP only. The app host cannot ARP the LAN from a container.
- Check before enrolling: device answers at the address, SSH on, DHCP and IPv6 handout off.
- Copy block for the router: reserve the address (static mode only) or keep it outside the pool.
- AE4 (4-step UI) shows only in AP-only mode.

## 7 Adding an OpenWrt router later (`router_prefill.go`)

- Adding a device with role `router` flips the mode by itself. Greyed cards unlock. No restart.
- Replace (old box unplugged): setup prefill from the store (LAN subnet, gateway, reservation notes, names) as a tick list. Nothing is applied without a click.
- Keep both (double router): a card explains double NAT and suggests access point or bridge mode for the old box. No automatic change.
- `GET /api/router/prefill` (admin) returns replace candidates, each `ticked:false` with its source.

## 8 Slices

Ids are defined here. AO0-AO3 are the core ids cited in `ap_only_gate.go`.

| id | Meaning | State |
| --- | --- | --- |
| AO0 | `network_mode.go`: `networkMode(store)`, `routerCapabilities`, `network_mode` and `router_kind` in `/api/network-state`, `409 router_required` guard | Built |
| AO1 | Greyed pages and cards in the web UI, Home card, Expert reason list | Built |
| AO2 | Detection: gateway facts, first-run question, `router_kind` claim check, "Check my router" fingerprint | Built |
| AO3 | AP-only Addresses: "seen" wording, lease rules off, subnets from APs, copy list, paced subnet sweep | Built |
| AO4 | Fresh-device command for foreign subnets; folded into OB0b and the AE slices | Folded |
| AO5 | Foreign router node on Topology and Map; unmanaged node card | Built |
| AO6 | Replace and double-router flows (section 7) | Built |
| AO7 | Lease import: paste or upload the router's lease table (`openwrt`, `dnsmasq`, `isc`); stored, labelled "imported" | Built |
| AE1-AE3 | Follow command, find and adopt, background address follow | Built |
| AE4 | Easy 4-step UI for follow mode | Built |

Sweep: `POST /api/ipam/sweep` (admin, click only) pings one AP's own private /24, one address every 50 ms, pausing 1 s after every 20 pings, max 254 addresses. It reads the ARP table after. It refuses any other subnet. The DHCP-client AP's managed /24 comes from its own address.

Import: `POST /api/ipam/leases/import` accepts up to 4 MB and 5000 unique addresses. It stores a keyed MAC hash and a masked hint, never the full MAC. Nothing is written to a device.

## Open work

| id | Item | Needs |
| --- | --- | --- |
| AE1-AE4 | Lab proof of follow-mode find and adopt on a fresh AP under a foreign router | Lab |
| AO7 | Lab test of lease import with real router formats | Lab |
| B2 | Rogue DHCP probe | B2 spike first |
| AO3 | Scheduled sweep (default every 6 h; user can change or turn off) | UI step |
| AE3 | "Prefer sweep from another managed AP" | Follow-up |
| Not planned | Managing non-OpenWrt devices; foreign router login, SNMP, TR-069, vendor APIs; DHCP relay; automatic double-router fixes | None |

## Decisions

1. Mode is derived from managed devices. No switch.
2. Router pages are greyed with an "add an OpenWrt router" card, not hidden.
3. The fingerprint check runs only on click, read-only, no login, hidden in router mode.
4. No reading of the foreign router's lease table in v1. An optional paste or upload is allowed (AO7).
5. Guest Wi-Fi in AP-only mode is the shared guest network, said plainly.
6. SQM, firewall, and DNS names stay off without an OpenWrt router.
7. A "find everything on my network" sweep runs from one AP, on click and on a schedule, paced.
8. AP address mode: `follow` by default, `static` optional.
9. An unroled router-like device keeps router mode until the user answers.
