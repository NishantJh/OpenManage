# AP-only mode: OpenManage with a main router that is not OpenWrt

Design, 2026-11-17. Status: proposed, not built. Planning only; no feature code. Asked by Nishant 2026-11-17: what happens when the main router (ISP box, UniFi, Fritz, anything) is not OpenWrt, so it is not part of OpenManage. Related: [one-button setup](one-button-setup.md) (6.1 first contact), [addresses](addresses.md), [settings-full](settings-full.md), [connections](connections.md), [device data](device-data.md).

Contents: [1. Idea](#1-idea) · [2. Rules](#2-rules) · [3. Detecting the router](#3-detecting-the-router) · [4. Feature table](#4-feature-table) · [5. What the screens do](#5-what-the-screens-do) · [6. Fresh device on a clashing 192.168.1.1](#6-fresh-device-on-a-clashing-19216811) · [7. Adding an OpenWrt router later](#7-adding-an-openwrt-router-later) · [8. Slices](#8-slices) · [9. Decisions](#9-decisions)

## 1. Idea

Not a setting and not a second product. The mode is **derived**: no enabled managed device has role `router` means **AP-only**. Add an OpenWrt router and the router features switch on by themselves. Nothing is removed in either direction; data already in the store stays.

The foreign router is **recognised, never managed** (plan.md "Not planned: non-OpenWrt devices" stays true). It is shown as a plain node on Topology and Map, named by the user, with no login, no writes, no secrets.

Router features are greyed, not hidden, so a newbie sees what an OpenWrt router would add: card text "Needs your main router to run OpenWrt. Add an OpenWrt router to use this." with a "Why?" link (Simple) and the exact list of what is missing (Expert). Where a read-only or copy-paste form is useful, it replaces the grey card (section 4).

## 2. Rules

- Derived mode, one function `networkMode(store)` returning `router` or `ap_only` plus the reason. No stored flag the user can get out of step with. The user's claim about the router ("it is OpenWrt" or "it is not") is a user fact, checked by claim checks (S10): user wins, a disagreement raises one ask card.
- One capability table in code (`routerCapabilities`): each router feature names `requires: router`. Web greys from it; the **server also refuses** the write with `409 router_required` and a plain sentence. The grey card is never the only guard.
- Never contact the foreign router with a login, a guessed password or a write. Detection reads what managed devices already know, plus at most one read-only fingerprint made on a click (section 3). Results go into the store, like every other fact.
- Newbie first: no mode name is shown. The page says "Your main router is not managed by OpenManage", with one plain line of what that changes.
- Everything that needs the router's data offers a copy-paste form for the user to apply in the router's own page: reservations, DNS names. OpenManage never claims it applied them.
- Generic: no vendor logic. A vendor name (from the MAC prefix or the fingerprint) is only a label in words.
- Same safety as everywhere: AP writes go through the normal preview, backup, rollback path.

## 3. Detecting the router

Layers, cheapest first. Each result is ingested into the store (Probes and tests bucket) with its source and time.

| Layer | What | Contact | Result |
|---|---|---|---|
| 1. Managed devices | Is any managed device role `router`? | none | `router` mode, done |
| 2. Facts the APs already hold | Default gateway address of each AP, its MAC from the neighbour table, the DHCP server and DNS from the AP's own DHCP lease (when its LAN is a DHCP client), subnet and mask. | none, from stored records | The foreign router's address, MAC, subnet; whether the gateway matches a managed device |
| 3. First-run question | "What is your main router?" **It runs OpenWrt** / **Something else** (ISP box, UniFi, Fritz, ...) / **Not sure, check for me**. | none | User fact `router_kind`: `openwrt`, `other`, `unknown` |
| 4. "Check my router" (click only) | From the app host: TCP 80 and 443 `GET /` and `/cgi-bin/luci/` (OpenWrt web page title and `/luci-static/` path), TCP 22 banner (Dropbear), MAC prefix label. Read-only, one connection each, no login, private addresses only, hard timeout. | one short read per port | `openwrt` (web page seen), `probably_openwrt` (Dropbear only), `other` (+ label), `unknown` |

Outcomes:

- Gateway looks like OpenWrt but is not enrolled: Home card "Your router looks like it runs OpenWrt. Add it to unlock DHCP, DNS and more." (opens the add-device wizard, role router, address prefilled). Never added without a click.
- User says OpenWrt but nothing managed and the check says `other`: claim check asks once, user wins.
- Several gateways (more than one subnet) or none seen (no AP yet): ask, do not guess. The first device ever has no layer 2 data, so layer 3 asks.

## 4. Feature table

"Gate" = what the user sees with no OpenWrt router. Router feature rows name the doc and slice that owns the feature today.

| Feature | Owner doc | With no OpenWrt router |
|---|---|---|
| AP inventory, status, backups, firmware, settings of APs | device mgmt, firmware, settings-full | **Full.** Unchanged. |
| Wi-Fi networks, roaming, channels, auto channel, Wi-Fi link (OB6) | wifi, one-button | **Full.** AP-only is the normal case for these. |
| One-button AP setup (OB1, OB2) | one-button | **Full.** Builds a bridge AP: DHCP server off, LAN is the foreign router's subnet, address from section 6. |
| Fresh router setup (OB3), WAN, PPPoE, internet type (L12) | one-button, settings-full | **Greyed**, except as the "add an OpenWrt router" door (section 7). |
| DHCP server settings, DHCP options, static leases | addresses, settings-full L15 | **Greyed.** Replaced by the reservation copy list (below). |
| IPAM overview, conflicts, who has which address | addresses | **Read-only from scans.** Sources: AP neighbour tables, Wi-Fi association, managed device addresses. No lease table. Row label says "seen on the network", not "leased". |
| Reservations (add, edit, auto, stale removal, pool suggestion, Fix cards) | addresses | **Off.** "Reserved on my router" note per address (user fact; used for conflict checks only). A **copy list** (IP, MAC, name) the user types into the router page. |
| Address plan (roles, tags) | addresses I5 | **Works** for planning. No pool writes. |
| "Check my DHCP" cleanup | addresses | Replaced by **"Who hands out addresses"**: read-only check that exactly one DHCP server answers and that no managed AP serves DHCP. |
| Rogue DHCP detection | addresses B2 | **More useful here**; same read-only probe, built early. |
| DNS names, local DNS records, rebind | settings-full L15 | **Greyed.** No copy list in v1. |
| Firewall, open a port, NAT, UPnP | settings-full L16 | **Greyed.** "Do this in your router's page." |
| SQM, speed grade | one-button OB4, OB5 | **Greyed** (an AP cannot shape the internet link). Speed test from the app host may still run as an information card, no tuner. |
| Guest Wi-Fi | guest-wifi | **Limited:** guest SSID with client isolation on APs only; no guest zone, no separate address range. Card says so. Full guest zone needs a router that sends a tagged VLAN: see VLANs. |
| VLANs | vlans | **AP side only:** map an SSID to a VLAN, tagged-path test, instructions for the foreign router and switch ("VLAN trunk/tagging" words). Router apply greyed. |
| Bandwidth and Usage | bandwidth | **AP view:** per-AP and per-client Wi-Fi counters. No WAN totals, no per-connection view; those cards say "needs an OpenWrt router". |
| Health checks | device health | AP checks stay. Router checks (WAN, router DNS) become read-only checks **from an AP**: gateway answers, name lookup via the gateway works. |
| Topology and Map | connections | **Works.** Foreign router drawn as an unmanaged node (address, MAC, label, user name); wiring and placement by the user as for any device. |
| RADIUS, notifications, alert bots, users, API | radius, ... | **Full.** Run in the app and on APs. |
| New-device alerts, wake-on-LAN | addresses | **Works** from neighbour data and AP-side frames. |
| Backups of the router | device mgmt | **None.** Home line: "Your router is not backed up by OpenManage." |

## 5. What the screens do

- **Home:** one calm card, only until answered or dismissed: "Your main router is not managed by OpenManage. DHCP, DNS and firewall pages stay off. Access point features all work." Buttons: "Check my router", "Add an OpenWrt router". Never repeats after "OK".
- **Greyed pages and cards:** keep their place in menus (so layout does not jump when a router is added). Clicking opens a short explanation, not an error.
- **Addresses:** first line says where the data comes from. Reservations tab becomes "Reserved on my router", with the copy list and a tickbox per row ("I did this"); the tick is a note, never proof.
- **Settings > DHCP and DNS, Firewall, Internet:** one grey page each with the same card.
- **Expert:** the greyed list with the exact reason per item; "Why" link shows the capability row and the detection layer that decided.
- **API:** `network_mode` and `router_kind` fields in `/api/network-state`; refused writes use `409 router_required`.

## 6. Fresh device on a clashing 192.168.1.1

A fresh OpenWrt AP answers at `192.168.1.1`, runs a DHCP server and has no root password. Under a non-OpenWrt router two cases, one rule: **a fresh device never joins the live network before it has its own address.**

| Case | Why it is bad |
|---|---|
| Foreign router is also `192.168.1.1` (common for ISP boxes) | Address clash; the fresh device hands out second leases. |
| Foreign router uses another range (`192.168.0.1`, `10.0.0.1`) | No address clash, but the fresh device is still a second DHCP server on the same wire: clients may take its leases and lose the internet. |

Fix is the decided path A from [one-button setup 6.1](one-button-setup.md#61-first-contact-applies-to-aps-and-routers) (decisions #622 and #623): one-line SSH command or LuCI paste, PC cabled to the device only, user types only the device password. Changes for AP-only mode:

- **Address source.** No router, so no IPAM plan with a pool. The wizard needs three values: subnet and mask, gateway, a free address. Order: layer 2 facts from managed APs; else ask ("Your router's address, usually on its sticker. Example: 192.168.1.1"), mask defaults to /24 with a "check" line. The free address starts at the high end of the subnet and goes down, outside the router's pool if the user gave the pool; a read-only "is it free" probe from a managed AP when one exists (addresses A3), else from the app host when it shares the subnet, else "I could not check: pick one your router will never hand out".
- **Copy block for the router.** The wizard also shows "Reserve this address for the new device in your router (or put it outside the router's pool)" with the address and, once the device is first seen, its MAC. This is the only step OpenManage cannot do for the user.
- **Command content.** Same as OpenWrt-router case, but gateway and DNS are the foreign router's address; DHCP server off; LAN set to the chosen address; no `dhcp` client option (static is more predictable here).
- **PC warning (both cases).** "Turn off the PC's Wi-Fi while it is cabled to the new device." A PC that is on the home LAN and also cabled to `192.168.1.1` has two interfaces in one subnet; the command may hit the wrong one. In the clash case this is mandatory text, in the other case recommended.
- **Check before enrol** (as 6.1): device answers at the new address, its DHCP server is off, SSH on, **and** only one DHCP server answers on the segment.
- **Replace the foreign router later:** a new OpenWrt router can use `192.168.1.1` after the old box is unplugged, so there is no clash then; handled by OB3 replace.

## 7. Adding an OpenWrt router later

- Add device, role router: mode flips by itself; greyed cards unlock; no restart.
- **Replace** (old box unplugged): OB3 "Set up this router" prefill uses what the store knows: LAN subnet, gateway address (kept by the new router), the "Reserved on my router" list as reservation candidates, device names and labels. Candidates are shown as a tick list; nothing is applied without a click.
- **Keep both** (new OpenWrt router behind the old box = double router): detected through the gateway layers; a card explains the double NAT trade-off in plain words and suggests access point mode for the old box or a bridge. No automatic change.
- Notes from AP-only days (reserved-on-router ticks, router label, router name) are kept as user facts and shown "Set by ..." (S9).

## 8. Slices

Own thread each, Sonnet, one PR, plan.md updated in it. All depend on the store fixes already merged.

| Slice | What | Done when | Needs first |
|---|---|---|---|
| AO0 | `network_mode.go`: `networkMode(store)`, `routerCapabilities` table, `network_mode` and `router_kind` in `/api/network-state`, `409 router_required` guard on the router write routes. Pure code and tests. | Fixture tests: no router, router added, router disabled, router deleted; every router write route has a capability row (guard test like the permission table's); mode never stored. | S0-S13 (done) |
| AO1 | Greyed pages and cards in the web UI from the capability table; Home card; Expert reason list. | Demo build shows both modes; Vitest per card; keyboard and phone widths checked. | AO0, UX0, UX1 |
| AO2 | Detection: layer 2 gateway facts ingest, first-run question, claim check for `router_kind`, "Check my router" fingerprint op with word-list and private-address tests, "looks like OpenWrt" Home card. | Fixtures: OpenWrt page, Dropbear only, ISP box, silent gateway; no request ever has credentials; results stored. | AO0, first-run setup |
| AO3 | Addresses in AP-only mode: source wording, "Reserved on my router" list, copy list, "Who hands out addresses" check, rogue DHCP read-only probe. | Tests: no lease rows invented; conflict check uses the notes; probe is read-only; copy list exact. | AO0, AO1 |
| AO4 | Fresh-device command and checks for foreign subnets (section 6); fold into OB0b. Not separate if OB0b is not built yet. | Lab: fresh AX23 under a lab router in `192.168.1.0/24` and in another range; no clash, no lease from the new device, one DHCP server seen. | AO0, OB0 |
| AO5 | Foreign router node on Topology and Map; unmanaged node card. | Fixture: node from gateway facts; user rename and move; never has actions. | AO2, C-slices for the node type |
| AO6 | Replace and double-router flows (section 7). | Fixtures; replace prefill never applies without a tick. | OB3 |
| AO7 (later) | Optional lease import: user pastes or uploads the router's lease table to get device names. Read once, stored, labelled "imported on". | Parser tests for common formats; no secret fields stored. | AO3 |

Order: AO0, AO1, AO2, AO3, AO4 (inside OB0b), AO5, AO6, AO7. Place in the whole roadmap: AO0 and AO1 sit with first-run setup and UX shell (goal review section 6, phase 4) so the first AP-only user does not meet a router-only page; AO3 and AO4 land with OB0b.

Not built here: managing any non-OpenWrt device, reading or writing a foreign router (login, SNMP, TR-069, vendor APIs), automatic reservations, DHCP relay, automatic double-router fixes.

## 9. Decisions

Proposed defaults, for Nishant to confirm:

1. Mode is derived from managed devices, no user switch. **Default yes.**
2. Router pages greyed with the "add an OpenWrt router" card, not hidden. **Default yes.**
3. Fingerprint "Check my router" only on a click, read-only, no login. **Default yes.**
4. No reading of the foreign router's lease table in v1; optional paste or upload later (AO7). **Default yes.**
5. Guest Wi-Fi in AP-only mode is client isolation only, no zone. **Default yes.**
6. SQM, firewall, DNS names stay off until an OpenWrt router exists (no AP-side substitute). **Default yes.**
