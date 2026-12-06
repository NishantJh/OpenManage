# AP-only mode: OpenManage with a main router that is not OpenWrt

Design, 2026-11-17. Status: AO0, AO2, AO3, AO6 and AO7 built behind `apOnlyUnlocked` (`ap_only_gate.go`, OPENED 2026-12-06 after lab UI retest) on 2026-11-25, AO1 and AO5 UI built **dark** on 2026-11-26, and AO4/AE4 UI built **dark** on 2026-12-01 (active only when `network_mode === "ap_only"` and AE1 `setup_run_id`/`address_mode` are present; `?ap_only` previews AP-only mode in demo builds). While `apOnlyUnlocked` is false, `/api/network-state` stays in `router` mode and existing screens show zero AP-only UI. Asked by Nishant 2026-11-17: what happens when the main router (ISP box, UniFi, Fritz, anything) is not OpenWrt, so it is not part of OpenManage. Related: [one-button setup](one-button-setup.md) (6.1 first contact), [addresses](addresses.md), settings-full, [connections](connections.md), device data.

Contents: [1. Idea](#1-idea) · [2. Rules](#2-rules) · [3. Detecting the router](#3-detecting-the-router) · [4. Feature table](#4-feature-table) · [5. What the screens do](#5-what-the-screens-do) · [6. Fresh device on a clashing 192.168.1.1](#6-fresh-device-on-a-clashing-19216811) · [7. Adding an OpenWrt router later](#7-adding-an-openwrt-router-later) · [8. Slices](#8-slices) · [9. Decisions](#9-decisions) · [10. Review](#10-review-2026-11-17)

## 1. Idea

Not a setting and not a second product. The mode is **derived**: no managed device has role `router` means **AP-only**. An offline router keeps router mode (its writes fail as usual, they are not greyed). Add an OpenWrt router and the router features switch on by themselves. Nothing is removed in either direction; data already in the store stays.

The foreign router is **recognised, never managed** (plan.md "Not planned: non-OpenWrt devices" stays true). It is shown as a plain node on Topology and Map, named by the user, with no login, no writes, no secrets.

Router features are greyed, not hidden, so a newbie sees what an OpenWrt router would add: card text "Needs your main router to run OpenWrt. Add an OpenWrt router to use this." with a "Why?" link (Simple) and the exact list of what is missing (Expert). Where a read-only or copy-paste form is useful, it replaces the grey card (section 4).

## 2. Rules

- Derived mode, one function `networkMode(store)` returning `router` or `ap_only` plus the reason. Devices have no enabled flag: input is `role` only.
- **Two capabilities, not one mode.** `router` (WAN, firewall, SQM, port forwards) comes from role `router`; `dhcp` (leases, reservations, pools, auto rules) comes from the existing `dhcp_host` flag. An OpenWrt router whose DHCP is done by something else (Pi-hole, a NAS) is router mode with the `dhcp` rows greyed. `routerCapabilities` names which one each row needs.
- **Upgrade safety.** Role defaults to `access_point`, so an install whose router was never given a role would flip to AP-only on upgrade. Before greying, check stored records: a device with a WAN interface or a DHCP server on its LAN but no role `router` raises the role claim check (S10) and, until answered, the mode stays `router` (today's behaviour). No stored flag the user can get out of step with. The user's claim about the router ("it is OpenWrt" or "it is not") is a user fact, checked by claim checks (S10): user wins, a disagreement raises one ask card.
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
| 2. Facts the APs already hold | Default gateway address of each AP (stored `live route` records, S12), its MAC from the stored `arp` records, the DNS server the AP uses, subnet and mask. DHCP server address only when the AP's LAN is a DHCP client (adopted APs; APs set up here are static, section 6). | none, from stored records | The foreign router's address, MAC, subnet; whether the gateway matches a managed device |
| 3. First-run question | "What is your main router?" **It runs OpenWrt** / **Something else** (ISP box, UniFi, Fritz, ...) / **Not sure, check for me**. | none | User fact `router_kind`: `openwrt`, `other`, `unknown` |
| 4. "Check my router" (click only) | From the app host: TCP 80 and 443 `GET /` and `/cgi-bin/luci/` (OpenWrt web page title and `/luci-static/` path), TCP 22 banner, MAC prefix label. Read-only, one connection each, no login, no cookies, redirects not followed, body capped, private addresses only, hard timeout. | one short read per port | `openwrt` (LuCI page seen), `other` (+ label), `unknown` (silent, or Dropbear only: many non-OpenWrt boxes run Dropbear too) |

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
| IPAM overview, conflicts, who has which address | addresses | **Read-only from scans.** Sources: AP neighbour tables, Wi-Fi association, AP bridge forwarding table (MAC only), managed device addresses, rDNS via the DNS the APs use (many ISP boxes answer with device names). No lease table. Row label says "seen on the network", not "leased". Lease-based rules are **off** in this mode: `fixed_ip`, `fixed_ip_in_pool`, `unrecorded_live_client`, stale reservations (with no DHCP host every row would look fixed). Subnet comes from the APs' LAN, not a DHCP host snapshot. An AP only learns IPs it talks to, so wired clients may show MAC only; an "Find everything on my network" sweep (one AP pings the subnet, paced, then reads its neighbour table; on a click and on a schedule, decision 7) fills the gaps. |
| Reservations (add, edit, auto, stale removal, pool suggestion, Fix cards) | addresses | **Off.** "Reserved on my router" note per address (user fact; used for conflict checks only). A **copy list** (IP, MAC, name) the user types into the router page. |
| Address plan (roles, tags) | addresses I5 | **Works** for planning. No pool writes. |
| "Check my DHCP" cleanup | addresses | Replaced by **"Who hands out addresses"**: read-only check that exactly one DHCP server answers and that no managed AP serves DHCP. |
| Rogue DHCP detection | addresses B2 | **More useful here.** B2 is still a spike (BusyBox `udhcpc` has no discover-only mode), so it needs the B2 lab spike first. Also covers IPv6: any managed AP sending router advertisements is a finding. |
| DNS names, local DNS records, rebind | settings-full L15 | **Greyed.** No copy list in v1. |
| Firewall, open a port, NAT, UPnP | settings-full L16 | **Greyed.** "Do this in your router's page." |
| SQM, speed grade | one-button OB4, OB5 | **Greyed** (an AP cannot shape the internet link). Speed test from the app host may still run as an information card, no tuner. |
| Guest Wi-Fi | guest-wifi | **Shared guest network** (guest-wifi E5): guest SSID on the home network, no VLAN, Wi-Fi client isolation on, with the plain line "Guests share your home network and can reach your devices." Same option exists in router mode. QR and guest pass keys (E1-E3) work on it. A separate guest network needs a router that sends a tagged VLAN (VLANs) or a guest network routed by each AP (idea pool). |
| VLANs | vlans | **AP side only:** map an SSID to a VLAN, tagged-path test, instructions for the foreign router and switch ("VLAN trunk/tagging" words). Router apply greyed. |
| Bandwidth and Usage | bandwidth | **AP view:** per-AP and per-client Wi-Fi counters. No WAN totals, no per-connection view; those cards say "needs an OpenWrt router". |
| Health checks | device health | AP checks stay. Router checks (WAN, router DNS) become read-only checks **from an AP**: gateway answers, name lookup via the DNS server the AP uses works (not assumed to be the gateway). |
| Topology and Map | connections | **Works.** Foreign router drawn as an unmanaged node (address, MAC, label, user name); wiring and placement by the user as for any device. |
| RADIUS, notifications, alert bots, users, API | radius, ... | **Full.** Run in the app and on APs. |
| New-device alerts, wake-on-LAN | addresses | **Works** from Wi-Fi association, neighbour and forwarding data (wired-only devices may show by MAC only). Wake-on-LAN sends from an AP (`etherwake` package, existing package flow). |
| AP's own DHCP and IPv6 handout | settings-full L15 | **Refused on** in this mode: turning on the DHCP server or `ra`/`dhcpv6` on an AP's LAN makes it a second server. Settings editor limit (L3) with the plain reason. |
| Backups of the router | device mgmt | **None.** Home line: "Your router is not backed up by OpenManage." |

## 5. What the screens do

- **Home:** one calm card, only until answered or dismissed: "Your main router is not managed by OpenManage. DHCP, DNS and firewall pages stay off. Access point features all work." Buttons: "Check my router", "Add an OpenWrt router". Never repeats after "OK".
- **Greyed pages and cards:** keep their place in menus (so layout does not jump when a router is added). Clicking opens a short explanation, not an error.
- **Addresses:** first line says where the data comes from. Reservations tab becomes "Reserved on my router", with the copy list and a tickbox per row ("I did this"); the tick is a note, never proof.
- **Router settings:** in UI v3 these live on the router's own Device > Settings (ui-redesign 1.4), so with no router there is no page to grey. The foreign router shows as a card in Devices ("Main router, not managed") with the same grey card; command palette entries for router actions (open a port, DHCP, DNS) open it. Addresses > Reservations shows the copy list (above). A page Simple mode already hides stays hidden; Simple greys only what it shows.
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
- **Command content.** `follow` (AE1, default): DHCP server off **and IPv6 handout off** (`ra`, `dhcpv6`, `ndp` on `lan`, one-button 4.2 F9), the run's public setup key installed, hostname `OM-AP-xxxxxx`, LAN a DHCP client (`proto dhcp`, address/gateway/DNS deleted), then a background restart; no address, gateway or subnet question. `static`: same as the OpenWrt-router case, but gateway and DNS are the foreign router's (DNS = the server the APs use, else the gateway); LAN set to the chosen address, static. If the router cannot reserve and its pool fills the subnet, see decision 8.
- **PC step (computed).** A PC on the home network and cabled to a fresh `192.168.1.1` has two interfaces in one subnet; the command may hit the wrong one. When the home subnet overlaps `192.168.1.0/24`, the wizard says "Disconnect this PC from your home network (Wi-Fi off, or home cable out)": not only Wi-Fi, desktops are often wired. Other ranges: no step. Order on screen, because the wizard itself is on the home network: copy the command, disconnect, cable to the device, run, unplug, reconnect the PC, plug the device into the network, press Check.
- **"Is it free" probe.** From a managed AP only (addresses A3). The app runs in Docker without host networking (and as a Windows app later), so it cannot ARP the LAN; a ping from the app host misses sleeping phones and is not offered as a check.
- **Check before enrol** (as 6.1): device answers at the new address, SSH on, and its own config shows DHCP and IPv6 handout off (read over SSH). The "only one DHCP server answers" probe is added once B2 is built.
- **AE4 easy 4-step UI (built dark 2026-12-01):** while locked (`network_mode !== "ap_only"` or `setup_run_id`/`address_mode` absent), `PrepareDevice.tsx` and `AddApWizard.tsx` keep the classic UI unchanged. In AP-only mode (`AddApWizard` offers `"Prepare a brand-new access point"`), `follow` runs as four `FlowShell` steps: (1) `"Copy this line"` (asks overlap `"Is this PC on a 192.168.1.x network (Wi-Fi or cable)?"` whenever the hint is not `yes` (the server hint is only ever `yes` or `unknown`) plus UI-only spare-port check `"Does this PC have a spare network port?"`, hides UCI jargon outside `"Details"`, shows LuCI table under `"No terminal?"`, and exposes `ap_address_mode` follow/static in Expert), (2) `"Cable your PC to the new device and run it"` with computed list and expected terminal output, (3) `"Plug the new device into a LAN port of your router"` polling `/api/first-contact/find` every 5 s while scanning (`done: false`), showing 90 s tips plus undo line and 5 min pause, and (4) result card for one hit, multi-hit chooser, `need_subnet` network-range prompt (also shown after an empty scan, naming the range searched; "Type the device's address instead" is the second choice), non-blocking adopt `warning`, a `device_mac_exists` "Reconnect and keep backups" re-adopt (`keep_existing`, updates the old record, bumps `state_version`), a root-password offer for a fresh device (`POST /api/first-contact/root-password`, shown once), and Expert `"Keep this address"` copy block. LuCI steps carry drawn illustrations (`LuciStartupShots.tsx`).
- **Replace the foreign router later:** a new OpenWrt router can use `192.168.1.1` after the old box is unplugged, so there is no clash then; handled by OB3 replace.

## 7. Adding an OpenWrt router later

- Add device, role router: mode flips by itself; greyed cards unlock; no restart.
- **Replace** (old box unplugged): OB3 "Set up this router" prefill uses what the store knows: LAN subnet, gateway address (kept by the new router), the "Reserved on my router" list as reservation candidates, device names and labels. Candidates are shown as a tick list; nothing is applied without a click.
- **Keep both** (new OpenWrt router behind the old box = double router): detected through the gateway layers; a card explains the double NAT trade-off in plain words and suggests access point mode for the old box or a bridge. No automatic change.
- Notes from AP-only days (reserved-on-router ticks, router label, router name) are kept as user facts and shown "Set by ..." (S9).

As built (dark, 2026-11-25): `GET /api/router/prefill` (admin, dark behind `apOnlyUnlocked`) returns the replace candidates the store already knows: the LAN subnet and gateway seen on the access points, the address notes as reservation candidates, and the device names. Every row is `ticked:false` and carries its source; the prefill never applies a value, and OB3 (DeepSeek C) is the only apply path. When the access points see more than one gateway, the same answer carries a `double_router` card with the addresses, a plain double-NAT sentence and three suggestions (use the old box as an access point, bridge it, or keep both). Nothing is changed automatically. The "Reserved on my router" ticks are a later UI fact; the address notes stand in for them until then.

## 8. Slices

Own thread each, Sonnet, one PR, plan.md updated in it. All depend on the store fixes already merged.

| Slice | What | Done when | Needs first |
|---|---|---|---|
| AO0 | `network_mode.go`: `networkMode(store)`, `routerCapabilities` table, `network_mode` and `router_kind` in `/api/network-state`, `409 router_required` guard on the router write routes. Pure code and tests. | Fixture tests: no router, router added, router offline (stays router mode), router deleted, router with `dhcp_host` off, upgrade with an unroled router (claim check, mode stays router); every router write route has a capability row (guard test like the permission table's); mode never stored. | S0-S13 (done) |
| AO1 | Greyed pages and cards in the web UI from the capability table; Home card; Expert reason list. Placement per ui-redesign section 1.4. | Demo build shows both modes; Vitest per card; keyboard and phone widths checked. | AO0, UX0, UX1 |
| AO2 | Detection: layer 2 gateway facts ingest, first-run question, claim check for `router_kind`, "Check my router" fingerprint op with word-list and private-address tests, "looks like OpenWrt" Home card. | Fixtures: OpenWrt page, Dropbear only, ISP box, silent gateway; no request ever has credentials; results stored. | AO0, first-run setup |
| AO3 | Addresses in AP-only mode: source wording, lease rules off, subnet from APs, rDNS names, "Reserved on my router" list, copy list, subnet sweep op (click and schedule), "Who hands out addresses" check. | Tests: no lease rows invented; no `fixed_ip` flags; conflict check uses the notes; sweep bounded and read-only (word-list test); copy list exact. Rogue DHCP probe only after the B2 spike. | AO0, AO1 |
| AO4 | Fresh-device command and checks for foreign subnets (section 6); fold into OB0b. Not separate if OB0b is not built yet. Cut to 4 user steps (DHCP-client AP found by setup key, no manual reservation): handoff ext-ao-easy, slices AE1-AE4; replaces decision 8 (Nishant 2026-11-29: DHCP-client "follow" default, static optional). AE1-AE3 (follow command, find/adopt, background app-host address follow) built dark 2026-11-29; AE3's "prefer sweep from another managed AP" is deferred to a follow-up, AE4 UI built dark (`EasyApStep1`-`4.tsx`; awaits lab L8) and provides the Expert "Keep this address" copy block. | Lab: fresh AX23 under the lab router left unenrolled (stands in for a foreign router) in `192.168.1.0/24` and in another range; no clash, no IPv4 lease and no IPv6 RA from the new device. | AO0, OB0 |
| AO5 | Foreign router node on Topology and Map; unmanaged node card. | Fixture: node from gateway facts; user rename and move; never has actions. | AO2, C-slices for the node type |
| AO6 | Replace and double-router flows (section 7). | Fixtures; replace prefill never applies without a tick. | OB3 |
| AO7 (later) | Optional lease import: user pastes or uploads the router's lease table to get device names. Read once, stored, labelled "imported on". | Parser tests for common formats; no secret fields stored. | AO3 |

As built (dark, 2026-11-25): `POST /api/ipam/leases/import` (admin, dark behind `apOnlyUnlocked`) accepts `{format, text}` for `openwrt`, `dnsmasq` or `isc`, up to 4 MB and 5000 unique addresses. It replaces the previous import in one transaction, stores only the keyed MAC hash and the masked hint (never the full MAC), and labels the rows with the import time. `GET /api/ipam/leases/import` returns `{count, imported_at, source}`. The names appear in the Addresses view as the `imported` source when no reservation, lease or managed name is better; no lease, reservation or `fixed_ip` flag is invented. The lease file has no secrets, and nothing is written to a device. The ping sweep joins the imported names onto each hit, so the result reads `192.168.2.182 (iPhone, 66:70:ba:••:••:••)` (2026-12-06).

Order: AO0, AO1, AO2, AO3, AO4 (inside OB0b), AO5, AO6, AO7. Place in the whole roadmap: AO0 and AO1 sit with first-run setup and UX shell (goal review section 6, phase 4) so the first AP-only user does not meet a router-only page; AO3 and AO4 land with OB0b.

### As built (dark, 2026-11-25 / 2026-11-26)

- **AO0** (`network_mode.go`): `networkMode(store)` derives `router` or `ap_only` from device roles only, never stored. An unroled device with a WAN interface or a LAN DHCP server keeps router mode until the role question is answered (upgrade safety); an offline router keeps its role. `routerCapabilities` names each router-only write and what it needs (`router` or `dhcp`); `requireRouter` answers `409 router_required` with a plain sentence. The guard is on the VLAN router apply and path test, the guest VLAN wizard, DHCP reservation preview/apply and faster-routing apply. `/api/network-state` carries `network_mode` and `router_kind`. The first-run setup accepts an optional `router_kind` (`openwrt`, `other`, `unknown`) and stores it in `router_settings`; while the gate is false it is ignored.
- **AO1** (`web/src/networkMode.ts`, `RouterRequiredCard.tsx`, `HomeApOnlyCard.tsx`, `DeviceCards.tsx`, `DevicesTable.tsx`, `Ipam.tsx`, `GuestWifiPage.tsx`, `NetworkPlan.tsx`, `NetworkPathTest.tsx`, `FasterRoutingCard.tsx`, `Usage.tsx`, `AppShell.tsx`): when `network_mode === "ap_only"`, router-only pages and cards show the greyed `RouterRequiredCard` (`GuidedCard` muted variant, `"Why?"` in Simple, non-duplicated Expert reason list, `"Add an OpenWrt router"` CTA opening `AddApWizard` with `role="router"` for admins/operators), `Home` shows dismissible `HomeApOnlyCard` with admin-only `"Check my router"` (`POST /api/router/check`), `Devices` shows the non-interactive `"Main router, not managed"` entry (`DeviceArt` unmanaged, no LEDs), `Addresses` swaps reservations for `"Reserved on my router"` plus a read-only `CopyBlock` summary, and Command Palette adds AP-only shortcuts.
- **AO2** (`router_fingerprint.go`): `POST /api/router/check` (admin, click only, private IPv4 only) reads `GET /` and `GET /cgi-bin/luci/` and the TCP 22 banner, with no login, cookie, guessed password or write, no redirects and a 64 KiB body cap. LuCI means `openwrt`; another web page means `other`; Dropbear alone means `unknown` (many non-OpenWrt boxes run it); silence means `unknown`. The verdict is stored in `router_settings` and audited as `router.fingerprint` without credentials. `routerKindClaim` returns the one plain question when the user's answer and the fingerprint disagree; the user wins.
- **AO3** (`ipam.go`, `ipam_sweep.go`): the IPAM view carries `network_mode`; in AP-only mode it says addresses are seen on the network, not leased, and lease-based rules are off. Subnets come from the APs' own LAN interfaces, not a DHCP host snapshot; no lease or `fixed_ip` flag is invented. A DHCP-client AP has no static LAN address, so its managed /24 comes from its own address (`apDHCPSubnet`); the router-only "No device is marked as the DHCP host" note is hidden in this mode (2026-12-06). `POST /api/ipam/sweep` (admin, click only) pings one access point's own private /24, one address every 50 ms, then reads `/proc/net/arp`; it is read-only, bounded to 254 addresses, and refuses any other subnet. The schedule is a later UI step. The rogue-DHCP probe is not started.
- **AO5** (`HomeHero.tsx`, `NetworkPicture.tsx`, `topologyGraph.ts`, `NetworkTopology*.tsx`, `floorplan/geometry.ts`, `PlanCanvas.tsx`, `MapPage.tsx`): when `network_mode === "ap_only"` and no managed router exists, Topology and the Home network picture show the dashed muted `"Your router"` (`not managed`) node linking Internet to APs/switches with a read-only detail card and zero edit/manage actions, and the first-floor Map renders an unmanaged display-only router node and `"Unmanaged router"` legend chip without mutating saved `placements`.
- **AO4 / AE4 UI** (`PrepareDevice.tsx`, `EasyApStep1`–`4.tsx`, `firstContactHelpers.ts`, `AddApWizard.tsx`): dark behind both `network_mode === "ap_only"` and AE1's `setup_run_id`/`address_mode` fields; provides the 4-step `follow` wizard UI (with `need_subnet`/`type_address` fallbacks, async `done` polling, non-blocking adopt warning, Expert "Address mode" switch to `static`, and `"Keep this address"` copy block) plus `?ap_only` demo routes (`ao_find=two|none|need_subnet|slow`, `ao_adopt_warn`). The network-range prompt stays on step 3, the found and added screens use the hostname or model instead of the address twice, and the "cannot reach OpenManage" line only shows for a one-port PC (2026-12-06).
- While `apOnlyUnlocked` is false every install stays in router mode exactly as today: the new routes are not registered, the first-run field is ignored, `/api/network-state` returns `router`, and `VITE_DEMO=1` uses `?ap_only` to preview AP-only mode without altering default routes.

Not built here: managing any non-OpenWrt device, reading or writing a foreign router (login, SNMP, TR-069, vendor APIs), automatic reservations, DHCP relay, automatic double-router fixes.

## 9. Decisions

Proposed defaults, for Nishant to confirm:

1. Mode is derived from managed devices, no user switch. [Yes, 2026-11-17.]
2. Router pages greyed with the "add an OpenWrt router" card, not hidden. [Yes, 2026-11-17.]
3. Fingerprint "Check my router" only on a click, read-only, no login; shown only when no router is added (hidden in router mode). [Yes, 2026-11-17.]
4. No reading of the foreign router's lease table in v1; optional paste or upload later (AO7). AP-only mode only; router mode reads leases from the OpenWrt router as today. [Yes, 2026-11-17.]
5. Guest Wi-Fi in AP-only mode: shared guest network (no VLAN, guests can reach home devices, said plainly), also offered in router mode for users who do not want VLANs. [Decided 2026-11-17.]
6. SQM, firewall, DNS names stay off until an OpenWrt router exists (no AP-side substitute). [Yes, 2026-11-17.]
7. "Find everything on my network" sweep from one AP: on a click, and on a schedule (default every 6 h, user can change or turn off), paced (one address per 50 ms, a /24 in about 13 s). Nothing breaks with no router; the pacing only keeps the traffic gentle on battery devices. [Yes, 2026-11-17.]
8. [Replaced 2026-11-29.] AP address mode is a per-run setting: `follow` (recommended default) keeps the AP a DHCP client, so address, gateway and DNS come from the router and no reservation is needed; OpenManage keys the device by MAC and host key and re-finds it when the address moves (AE3). `static` keeps the 2026-11-17 behaviour (planned address, copy block, probe) for users who want it and as the fallback when discovery cannot reach the subnet. **Default follow.**
9. [Yes, 2026-11-17.] Upgrade safety: an install with no role `router` but a device that looks like one keeps router mode until the role question is answered. **Default yes.**

## 10. Review, 2026-11-17

Opus review of this plan against settings-full, one-button-setup, device-data, ui-redesign, addresses, guest-wifi and the code. All fixes are folded into the sections above.

| # | Sev | Finding | Fix |
|---|---|---|---|
| 1 | High | Fresh device advertises IPv6 (`odhcpd` RA/DHCPv6); section 6 turned off DHCPv4 only | `ra`, `dhcpv6`, `ndp` off in the command and in the check (6) |
| 2 | High | Guest "isolation only" still lets guests reach home devices and the router page; conflicts with guest-wifi E4 "router only" | His call: shared guest network in both modes, said plainly (E5, decision 5) |
| 3 | High | IPAM lease rules (`fixed_ip`, unrecorded client) would flag every row with no DHCP host | Rules off in this mode; subnet from APs (4, AO3) |
| 4 | High | Upgrade: role defaults to `access_point`, so an unroled router flips installs to AP-only | Records check + claim check, mode stays router until answered (2, decision 9) |
| 5 | Med | One mode mixes router and DHCP; `dhcp_host` already exists separately | Two capabilities `router` and `dhcp` (2) |
| 6 | Med | "Turn off Wi-Fi" breaks the wizard on the same PC and misses wired desktops | Computed step, full order on screen (6) |
| 7 | Med | "Is it free" probe from the app host: Docker cannot ARP the LAN | AP only (6) |
| 8 | Med | Rogue DHCP / one-server check assumed built; B2 is an unbuilt spike | Check reads device config; probe after B2 (4, 6, AO3) |
| 9 | Med | "Settings > DHCP/Firewall/Internet" grey pages do not exist in UI v3 (router settings are per device) | Foreign router card in Devices + palette (5) |
| 10 | Med | APs see few IPs; wired clients invisible; no names without leases | FDB, rDNS, optional sweep (4, decision 7) |
| 11 | Low | "router disabled" fixture: devices have no enabled flag; offline router behaviour unstated | Role only; offline keeps router mode (1, AO0) |
| 12 | Low | Dropbear alone = `probably_openwrt` gives false hits | Dropbear alone = `unknown` (3) |
| 13 | Low | Health "lookup via gateway" wrong when DNS is AdGuard or Pi-hole | Use the AP's DNS server (4) |
| 14 | Low | AP's own DHCP/RA could be switched on in settings | Refused in this mode (4) |
| 15 | Low | No fallback when the router cannot reserve | Static + warning (decision 8) |

## Lab findings 2026-12-06 (AX23, UI)

Sweep on a DHCP-client AP uses the address the AP is managed at (its /24), and the UI prefills it. A device whose `network.lan.proto` is `dhcp` is never judged a router, so stock `wan`/`wan6` sections do not block AP-only mode. The sweep pauses 1 s after every 20 pings (BusyBox `sleep` takes whole seconds). Lease import still untested.

**Sweep result table (2026-12-06).** `POST /api/ipam/sweep` (admin only) returns, per answering address, `mac` (full, like LuCI), `mac_hint`, `vendor` (OUI maker, empty for private addresses), `private` and `name` (what the Addresses view already knows), sorted by IP. The Addresses "Find devices" card shows a kit table (Address, MAC, Name, Maker); on a phone each row is a card. Images: `designs/ui-v3/sweep-table/`. The Addresses copy list and Address plan proposals also show the admin full MAC. The Addresses tab has a MAC column (admin full MAC, others masked), and conflict hints, the check queue and reservation history show the admin full MAC (`macs` next to `mac_hints`). The helpers log looks the full MAC up by address from the Addresses view, so it falls back to the masked hint when the address is gone; auto tables still store only digest and hint.
