# Addresses v2 (IPAM and DHCP): design

Status: design, 2026-11-14. No code yet. Extends [ipam.md](ipam.md) (I1-I5, Check my DHCP, pool suggestion, stale rule, Fix cards: all built). Plan: [plan.md](../plan.md) pillar 3.

## Goal

Give a home or prosumer user what a professional IPAM/DHCP tool gives, without making the page harder. The router (dnsmasq) still serves DHCP and DNS; OpenManage watches, explains and writes through the existing Section 3 workflow.

## UX rules (his rule 2026-11-14: "must not scare casual users")

1. **Plain first.** Every feature opens with one sentence: what it does, in everyday words ("Give this device the same address every time"). No acronym without a one-line hint (DHCP, OUI, PTR, ARP).
2. **One card at a time.** Recommended choice pre-filled, Fix / Skip / Later. No bulk apply.
3. **Warn before change, in outcome words.** Every write preview says what the user will notice ("Your TV may lose connection for a few seconds"), who is affected (names, not MACs), and that it can be undone. Disruptive changes use the existing unticked opt-in box; a red warning only when a device can lose its connection or address.
4. **Hidden until useful.** Advanced items (DHCP options, per-device DNS, IPv6, scans) sit behind "More options" and are hidden in Simple mode (G8). Simple mode never removes a feature.
5. **Read-only by default.** New checks only read. Every new writer is user-started, or an opt-in rule that is off by default, rate limited, audited, undoable (same pattern as I3b).

## What pro tools do, and where we stand

Sources: NetBox, phpIPAM, Infoblox/ManageEngine DDI, ISC Kea (OPNsense/pfSense), UniFi, Fing. Enterprise-only items (VRFs, ASNs, racks, IP request approval, DHCP failover, multi-tenant) are out of scope.

| Pro feature | Seen in | OpenManage today | v2 |
| --- | --- | --- | --- |
| Subnets, used/free bars, address list | all | Built (Overview, Addresses) | keep |
| Static reservations with preview/rollback | all | Built (I3) | other thread is polishing |
| Conflict detection | Infoblox, phpIPAM | Built (I2, Fix cards) | add live "is it free?" probe (A3) |
| Free-address finder | phpIPAM, NetBox | Built (hint) | probe before reserve (A3) |
| Pool sizing and exhaustion warning | Kea stats, Infoblox | Built (suggestion, attention card) | usage trend (A5) |
| New-device alert | UniFi, Fing | No (`ipam_mac_seen.first_seen` exists) | A1 |
| One name everywhere (DHCP name = DNS name) | DDI, OPNsense static mapping to DNS | Partial (reservation `name`, rDNS read) | A2 |
| Address history (who had this IP when) | Infoblox, NetBox journal | No | A4 |
| Utilization history | phpIPAM, Infoblox | No | A5 |
| Active scan for quiet devices | phpIPAM (fping), Fing | No (passive only) | B1 |
| Rogue DHCP server detection | UniFi DHCP guarding, ManageEngine | No | B2 |
| Per-device DHCP options / DNS | Kea, dnsmasq tags | No | B3 |
| Per-device lease time | Kea, dnsmasq | No | in B3 |
| Wake-on-LAN | UniFi, OPNsense | No | B4 |
| Device type from vendor / fingerprint | UniFi, Fing | Curated OUI table only | B5 |
| Export / import | NetBox, phpIPAM | No | C1 |
| "Only known devices get an address" | pfSense deny unknown | No | C2 |
| IPv6 view | all | Non-goal | C3 read-only |

Not duplicated: reservation fixes, Fix cards, MAC display and naming no-name reservations (thread "Review and fix address reservations"). DHCP pool/lease-time/option 6 settings stay in the settings editor (W2); A2 and B3 reuse its validation.

## Part 0: improve what we have (before new features)

Found by reading docs/ipam.md and the code, 2026-11-14. Not duplicated: reservation fixes, Fix cards, MAC display, naming no-name reservations (other thread).

| # | Today | Problem for a casual user | Improve | Size |
| --- | --- | --- | --- | --- |
| P1 | Problems shown in three places: conflict list, "Check my DHCP" cards, pool suggestion (plus attention feed) | Which one do I press? Same issue can show twice | One "Check my addresses" queue: conflicts, DHCP check, pool advice in one card-at-a-time flow, ordered by harm. Overview shows one count + one button. Old endpoints stay | M |
| P2 | Live leases held in memory only (`app.ipamObs`) | Page empty or "no live data" after every app restart or update | Keep the last poll per DHCP host in Postgres (sealed like snapshots), mark it "as of HH:MM" until a fresh poll lands | S-M |
| P3 | Skip / Later in Check my DHCP not saved | Same card comes back every time | Save Skip (forever, per item) and Later (7 days) per user; "Show skipped" link | S |
| P4 | Manual pool change has no undo (plan open item) | Only fix is retyping old numbers | Undo button in Recent changes, same as reservations (stored old start/limit, stale check) | S |
| P5 | Automatic tab: three rules, each with its own words, settings and log | Hard to know what runs by itself | One "Let OpenManage tidy addresses" card: three plain tickboxes ("Protect fixed-address devices", "Reserve devices already in their range", "Remove reservations unused for N days"), each with what it does + what it never does, one shared log with undo. No behaviour change | S-M |
| P6 | Five tabs for everyone | Too much for a newbie | Simple mode shows Overview + Addresses only; Reservations, Address plan, Automatic under "More". Simple mode hides, never removes | S |
| P7 | Change preview lists reasons by address only | "192.168.1.57 may move" means nothing | For admins, add the device name and what they will notice ("Your printer may get a new address at next renewal; printing can stop until you re-add it"). Read-only roles keep address-only text | S |
| P8 | Fixed-address guess is passive and silent about doubt | A quiet device is missed or a sleeping phone looks fixed | Show "probably fixed" with a one-line why; pair with A3 probe before acting | S |
| P9 | Real-router check never done for I3, I3b, I5 Auto, stale rule | Writers are proven only on fake routers | Run on lab router first (tests/ax23-full-run-plan.md style), then main router with him at desk. Do before any new writer (A2, B3, C2) | M (test) |
| P10 | Duplicate identical host sections share one item (Codex P2 left) | Fix applies to one, other remains | Key items by UCI section id everywhere | S |

Order: P9 (safety first) → P2 → P1 → P3 → P5 → P6 → P7 → P4 → P8 → P10. Each is its own PR; P1, P5, P6, P7 follow UIDesignPrinciples.md.

## Slices (priority order; one PR each)

### A. High value, low risk

**A1. New device on my network** (S, read-only). Attention card when a MAC hash is first seen in `ipam_mac_seen`, with name, vendor guess, network, AP/port where known. Actions: "It's mine" (give it a name, optional reservation via I3 form), "I don't know it" (shows how to block it on Wi-Fi, no auto block). Per-user dismiss. Off for the first 7 days after tracking starts (everything is new). Optional chat notify through existing destinations (opt-in). Random private MACs: say so plainly ("this phone hides its real address; it may show as new again").
*Done when:* a test MAC appears once as a card, never again after "It's mine".

**A2. One name everywhere** (M, writes reservations). Today a device can have a Map label, a lease hostname and a reservation name that differ. Card per device: "Call it `living-room-tv` everywhere?" sets the reservation `name` (dnsmasq then answers `living-room-tv.<domain>`). Read-only check: does the name resolve to the right address through the user's DNS (existing rDNS resolver)? If AdGuard does not forward local names to the router, show a plain explainer card with the exact AdGuard setting, no AdGuard write (non-goal stays). Warning text: "Renaming does not change the address; apps that use the old name may need updating."
*Done when:* rename via I3, resolver check green on lab.

**A3. "Is it really free?" probe** (S, read-only device op). Before an add/edit reservation apply and in the free-address finder, run a typed read-only op on the DHCP host: `arping -D -c 2 -I <bridge> <ip>` when present (BusyBox may not include it; check first), else `ping -c 1 -W 1` plus a neighbour-table read. Answer in words: "Nobody answered at this address" or "Something answered at this address: pick another". Typed op, no shell input from the user.
*Done when:* lab test with a live and a free address.

**A4. Address history** (M, new table). Per address and per device: "who had this address, when" from poll changes (store IP, MAC hash, name at the time, first/last seen; retention 90 days, setting). Shown in the Addresses row expand and on the client page. Answers "what was 192.168.1.57 yesterday?" Privacy: MAC as keyed hash, same as `ipam_mac_seen`.
*Done when:* history survives restart, pruned at retention.

**A5. Pool usage over time** (S). Hourly peak lease count per pool (tiny table), sparkline on the Overview subnet card, and the existing "pool nearly full" card gains "it has been above 90% for 3 days; make the pool bigger?" leading to the pool suggestion.

### B. Prosumer, behind "More options"

**B1. Find quiet devices** (M, user-started scan). Button "Look for devices that are not talking": a typed op on the router pings/arpings each free address of one subnet (max /24, rate limited, 1 per 10 min), then reads the neighbour table. Finds fixed-address devices the passive I2b heuristic misses. Plain warning: "Takes about a minute; some devices may log a ping." Never scheduled by default.

**B2. Second DHCP server warning** (M, research first). A stray router or ISP box handing out addresses breaks a home network. Typed op on one AP or the router sends one DHCP discover on the LAN bridge and lists every server that offers. BusyBox `udhcpc` has no discover-only mode (`-s /bin/true` still completes the lease and takes an address), so the spike must pick a method that stops at the offer, or uses a throwaway client id and releases at once. More than the known DHCP host = problem card "Another device is handing out addresses: <IP, vendor>. Unplug it or turn its DHCP off." Spike first on the lab: confirm no lease is left behind and the bridge is not disturbed. Never blocks anything.

**B3. Per-device settings** (M, writes host section options). In the reservation form under "More options": lease time (`leasetime`, e.g. `infinite`), different DNS server for this device (dnsmasq tag + `dhcp_option 6`, e.g. bypass AdGuard for a work laptop), hide from local DNS (`dns '0'`). Each option has a one-line "what this does" and the preview shows the effective result. Validation shared with W2 (only options 3, 6, 15, 42 at first).

**B4. Wake this device** (S). "Wake up" button on a reserved/known wired device: typed op `etherwake -i <bridge> <mac>` on the router (package check first; offer install via existing package flow). Plain note: "Works only if the device has Wake-on-LAN turned on."

**B5. Better device type guess** (S-M). Bundle the full IEEE OUI list (offline file, refreshed per release; no network call, no CDN) plus DHCP vendor class (option 60) if dnsmasq exposes it. Used by role suggestions, A1 cards and icons. No fingerprint database download.

### C. Later / only when he asks

**C1. Export and import** (S/M). Export CSV/JSON of reservations, notes, roles (all roles see masked MACs; admin export full MACs, audited). Import becomes a review queue: one card per row through the I3 form. No bulk apply.

**C2. Known devices only** (M, risky, per network). For IoT or camera VLANs: dnsmasq `dynamicdhcp '0'` so only reserved devices get an address. Red warning, list of live devices that would lose their address, opt-in box, 60 s rollback. Never offered on the main LAN in Simple mode.

**C3. IPv6, read-only** (M). Show odhcpd leases and IPv6 neighbours next to IPv4 rows. No IPv6 writes.

## Order

Part 0 first (P9, P2, P1 at least), then A1 → A3 → A2 → A5 → A4 → B2 spike → B3 → B1 → B4 → B5 → C (on request). A1 and A3 first: small, read-only, visible win. A2 needs the other thread's naming work merged first.

## Safety and testing (all slices)

- New device ops are typed (no free-form shell), read-only unless the slice says otherwise, and use the one-change-per-device lock when they write.
- Writes go through Section 3: preview, backup, `uci apply` 60 s rollback, read-back, undo, audit.
- Unit tests with fake router; lab run for every device op (docs/lab-setup.md); real router only after lab, with him at his desk.
- UI follows UIDesignPrinciples.md and the ui-build-standard skill; screenshots 1440/390, light and dark.

## Decisions (him, 2026-11-14)

1. A1 chat notify for new devices: opt-in.
2. A4 history retention: 90 days.
3. B2: spike on the lab router before building.
