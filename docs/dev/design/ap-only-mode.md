# AP-only mode: OpenManage with a main router that is not OpenWrt

Design, 2026-11-17. Status: built behind `apOnlyUnlocked` (`ap_only_gate.go`, opened 2026-12-06 after the lab UI retest). Related: [one-button-setup](one-button-setup.md) (first contact), [addresses](addresses.md), [connections](connections.md), [settings](settings.md).

Contents: [Rules](#rules-that-hold) · [Router detection](#router-detection) · [Feature table](#feature-table) · [Fresh device on a clashing address](#fresh-device-on-a-clashing-address) · [Adding an OpenWrt router later](#adding-an-openwrt-router-later) · [Open](#open) · [Decisions](#decisions) · [Review findings](#review-findings)

## Rules that hold

- The mode is derived, never stored: no managed device has role `router` means AP-only. One function `networkMode(store)`. An offline router keeps router mode; its writes fail as usual. Adding an OpenWrt router switches features on by themselves. Nothing is removed.
- Two capabilities, not one mode: `router` (WAN, firewall, SQM, port forwards) from role `router`; `dhcp` (leases, reservations, pools, auto rules) from the existing `dhcp_host` flag. An OpenWrt router whose DHCP is done elsewhere is router mode with `dhcp` rows greyed.
- Upgrade safety: an unroled device with a WAN interface or a LAN DHCP server keeps router mode until the role question is answered. Role defaults to access point, so this check prevents an upgrade flipping installs to AP-only.
- One capability table (`routerCapabilities`). The web greys from it. The server also refuses router writes with `409 router_required` and a plain sentence. The grey card is never the only guard.
- Never contact the foreign router with a login, a guessed password, or a write. Detection reads what managed devices already know, plus at most one read-only fingerprint on click.
- The foreign router is recognised, never managed. Shown as a plain named node on Topology and Map. No actions.
- Vendor names are labels in words only. No vendor logic.
- Everything that needs the router's data offers a copy-paste form for the user to apply in the router's own page. OpenManage never claims it applied them.
- Newbie words: "Your main router is not managed by OpenManage." No mode name shown.
- Refused in this mode: turning on an AP's own DHCP server or IPv6 handout (`ra`, `dhcpv6`, `ndp`).

## Router detection

Layers, cheapest first. Each result goes into the store with source and time.

1. Managed devices: any role `router`. Done.
2. Facts the APs hold (stored routes, ARP, DNS, subnet). Gives the foreign router's address and MAC, and whether the gateway matches a managed device. No contact.
3. First-run question: "What is your main router?" OpenWrt, Something else, Not sure. Stored as `router_kind`.
4. "Check my router" (admin, click only, private IPv4 only): one short read each of `GET /` and `/cgi-bin/luci/` on ports 80 and 443 and the TCP 22 banner. No login, no cookie, no redirect, body capped. LuCI means `openwrt`. Another web page means `other`. Dropbear alone or silence means `unknown`. Audited without credentials (`router.fingerprint`). Code: `router_fingerprint.go`.

If the user says OpenWrt but the check says other, one plain question is asked and the user wins. Several gateways or none: ask, do not guess.

## Feature table

"Gate" is what the user sees with no OpenWrt router.

| Feature | With no OpenWrt router |
| --- | --- |
| AP inventory, status, backups, firmware, AP settings | Full |
| Wi-Fi networks, roaming, channels, Wi-Fi link | Full |
| One-button AP setup | Full. Bridge AP: DHCP off, LAN in the foreign router's subnet |
| Fresh router setup, WAN, PPPoE | Greyed, except as the "add an OpenWrt router" door |
| DHCP server, options, static leases | Greyed. Replaced by a copy list |
| IPAM overview and conflicts | Read-only from scans and AP neighbour tables. Row says "seen on the network", not "leased". Lease rules off. Subnet from AP LAN. Optional subnet sweep (admin click; paced, bounded to 254 addresses, one address every 50 ms; pauses 1 s after every 20 pings) |
| Reservations, auto rules, pool suggestion, Fix cards | Off. "Reserved on my router" note per address (used for conflict checks). Copy list for the user to type into the router |
| Address plan (roles, tags) | Works for planning. No pool writes |
| "Check my DHCP" | Replaced by "Who hands out addresses" (read-only check) |
| Rogue DHCP detection | Needs the B2 lab spike first |
| DNS names, local records | Greyed. Do it in the router page |
| Firewall, ports, NAT, UPnP | Greyed |
| SQM and speed grade | Greyed. Speed test from the app host may run as an information card |
| Guest Wi-Fi | Shared guest network (no VLAN, client isolation, plain warning that guests share the home network). QR and pass keys work on it |
| VLANs | AP side only. Router apply greyed |
| Bandwidth and Usage | AP view only: per-AP and per-client Wi-Fi counters. Router cards say "needs an OpenWrt router" |
| Health checks | AP checks stay. Router checks become reads from an AP: gateway answers, name lookup via the AP's own DNS server (not assumed to be the gateway) |
| Topology and Map | Works. Foreign router as an unmanaged node |
| RADIUS, alerts, users, API | Full |
| New-device alerts, wake-on-LAN | Works. Wake-on-LAN sent from an AP |
| Router backups | None. Home line: "Your router is not backed up by OpenManage." |

Screens: Home shows one calm dismissible card until answered: "Your main router is not managed by OpenManage. DHCP, DNS and firewall pages stay off. Access point features all work." Greyed pages keep their place in menus and explain on click (no error). Foreign router appears in Devices as "Main router, not managed" with no actions. Expert shows the reason and the detection layer.

## Fresh device on a clashing address

A fresh OpenWrt access point answers at `192.168.1.1`, runs DHCP and has no root password. Rule: a fresh device never joins the live network before it has its own address.

Two cases: the foreign router is also `192.168.1.1` (address clash), or it uses another range (the fresh device is still a second DHCP server on the wire).

Fix (one-button-setup 6.1, path A): one SSH line or a LuCI paste, PC cabled to the device only, user types only the device password.

Changes for AP-only:
- Address source: stored facts from managed APs first. Else ask, "Your router's address, usually on its sticker." Mask defaults to /24 with a check line.
- Default mode `follow` (decided 2026-11-29, replacing the older static default): the command turns DHCP and IPv6 handout off, installs the run's setup key, sets hostname `OM-AP-xxxxxx`, makes LAN a DHCP client, restarts in background. No address question. Found by setup key after plug-in. Keyed by MAC and host key. `static` stays as an option and fallback.
- The PC step is computed: if the home subnet overlaps `192.168.1.0/24`, the wizard says to disconnect the PC from the home network (Wi-Fi off, or home cable out). Desktops are often wired too.
- The "is it free" probe runs from a managed AP only. The app host cannot ARP the LAN in Docker.
- Check before enrolling: device answers at the address, SSH on, DHCP and IPv6 handout off.
- Copy block for the router: reserve the address (static mode only) or keep it outside the pool.
- Easy four-step UI (AE4) shown only in AP-only mode; classic UI unchanged otherwise.
- Lab: fresh AX23 under the lab router, unenrolled, in `192.168.1.0/24` and another range. No clash, no IPv4 lease and no IPv6 RA from the new device.

## Adding an OpenWrt router later

- Add a device with role router: mode flips by itself. Greyed cards unlock. No restart.
- Replace (old box unplugged): setup prefill from the store (LAN subnet, gateway, reservation notes, names) as a tick list. Nothing applied without a click.
- Keep both (double router): a card explains double NAT in plain words and suggests access point mode or bridge for the old box. No automatic change.
- Notes from AP-only days stay as user facts.
- `GET /api/router/prefill` (admin) returns replace candidates, each `ticked:false` with its source.

## Open

- Real-router and lab proof for the follow-mode find and adopt path (lease import still untested, 2026-12-06).
- Rogue DHCP probe: after the B2 spike.
- Scheduled sweep (default every 6 h, user can change or turn off): UI step not built.
- Non-OpenWrt device management, foreign router login, SNMP, vendor APIs: not planned.
- DHCP relay and automatic double-router fixes: not planned.

## Decisions

1. Mode derived from managed devices, no switch. Yes.
2. Router pages greyed with the "add an OpenWrt router" card, not hidden. Yes.
3. Fingerprint check only on click, read-only, no login, hidden in router mode. Yes.
4. No reading of the foreign router's lease table in v1. Optional paste or upload later. Yes.
5. Guest Wi-Fi in AP-only mode: shared guest network, plainly said, also offered in router mode. Decided.
6. SQM, firewall and DNS names stay off without an OpenWrt router. Yes.
7. "Find everything on my network" sweep from one AP, on click and on a schedule, paced. Yes.
8. AP address mode: `follow` default, `static` optional. Replaced 2026-11-29.
9. Upgrade safety: unroled router-like device keeps router mode until answered. Yes.

## Review findings

Opus review, 2026-11-17. All folded into the design above:

- Fresh device advertised IPv6. Fixed: RA and DHCPv6 off too.
- Guest "isolation only" let guests reach home devices. Owner chose the shared guest network, said plainly.
- Lease rules would flag every row without a DHCP host. Off in this mode.
- Upgrade could flip installs to AP-only. Records check and claim check added.
- One mode mixed router and DHCP. Split into two capabilities.
- Grey "settings" pages do not exist in UI v3. Foreign router card used instead.
- Dropbear alone is `unknown`, not an OpenWrt hit.
- Health lookup must use the AP's DNS, not the gateway.
- No fallback when the router cannot reserve. Static with a warning.
