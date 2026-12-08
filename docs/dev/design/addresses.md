# Addresses (IPAM)

Part of the plan · all docs

IPAM design and rules. Built features are summarised with a code pointer. Rules, data facts and open slices stay here.

Contents:

- [Rules that hold](#rules-that-hold)
- [Data and conflicts](#data-and-conflicts)
- [Reservations and undo](#reservations-and-undo)
- [Automatic rules](#automatic-rules)
- [Notes, address plan and guided fixes](#notes-address-plan-and-guided-fixes)
- [Addresses v2 (open slices)](#addresses-v2-open-slices)

## Rules that hold

- **Viewing writes nothing.** No device contact and no audit event on a view.
- **Every write** goes through the Section 3 workflow: preview (stored 10 min), baseline snapshot, stale re-read, `uci apply` with 60 s device rollback, read-back over a fresh SSH session, confirm, follow-up snapshot.
- **Sections by real UCI id,** never `@host[n]`. New reservations are `om_` plus 10 hex digits. The rpcd session has `dhcp` only.
- **Client impact gate.** A preview that could move or disconnect a live client needs the unticked acknowledgement. Without live data, fail safe and require it (except pure renames).
- **Privacy.** Full MACs are admin-only in the API. Conflicts, audit, logs and other roles get masked hints. Hostnames are not sent to read-only users. Names and MACs are sealed (AES-GCM, bound to device). Audit never carries a full MAC or hostname.
- **Only the DHCP-host router is targeted.** Only static LAN subnets are valid targets. Never WAN, never IPv6.
- **Automatic writers are only the opt-in rules below.** Each is off by default, per router, rate limited (5 per router per rolling 24 h, shared), notified, audited and undoable. A failed or rolled-back item is never retried until an admin re-enables it.
- **Pool-edge rule:** a pool start/limit change is allowed only at the first or last address of a pool. Never split a pool. Never below 16 addresses.
- **No address reserved for a device that does not exist.** No blocking placeholder entries.
- **Lab first.** Real-router proof of the writers is still open (see Open items).

## Data and conflicts

Sources: stored snapshot of each DHCP host (subnets, pool, reservations), live lease and neighbour tables from the client poll (kept for restarts in `device_records`), managed devices. Live data exists only while client tracking is on. Overview says "last check from …" when the newest poll is over 30 minutes old.

Conflict kinds (`conflicts` in `GET /api/ipam`, messages name only addresses):

| kind | severity | meaning |
| --- | --- | --- |
| `ip_multiple_macs` | problem, or warning when the address is reserved | Two or more MACs claim one address |
| `mac_multiple_reservations` | problem | One MAC in two host entries |
| `duplicate_hostname` | warning | Same name on two addresses |
| `unrecorded_live_client` | note | Neighbour on a DHCP subnet, no reservation or lease |
| `outside_subnets` | note | Address outside every known subnet |
| `fixed_ip_in_pool` | note | Fixed-address guess inside a pool |

Fixed-address guess (`fixed_ip`): neighbour entry, no lease, no reservation, MAC has no lease on any DHCP host. Heuristic only. Quiet or recently expired clients can look fixed. Nothing happens from the guess alone. UI says "Probably fixed".

AP-only mode (main router not OpenWrt): lease rules are off, subnets come from AP LAN interfaces, page says so. Lease import and the one-off AP ping sweep are dark behind `apOnlyUnlocked`. Sweep is read-only and bounded to one /24.

Free-address hint: outside DHCP pools only. Never applied or reserved. Max 65536 addresses scanned.

## Reservations and undo

- **Validation:** plain hostname (optional); 1-4 distinct valid MACs; IPv4 inside a static LAN subnet, not network, broadcast or router address; not used by another host section (409). Address in the pool: allowed with warning. Duplicate name refused unless "Use this name anyway" is ticked.
- **Stale check:** preview stores the old section values. Apply re-reads LAN and host list and refuses on any change.
- **Undo:** recent changes offer Undo. Undo is another preview and apply, through the same gate. Refused when stale or superseded.
- **Pool changes** (`op: "pool"`): `start` and `limit` on the interface's single `dhcp` section. Refused on `netmask` option, multiple sections, pool under 16, ignored pool, unreadable numbers, or a LAN that changed. Undo writes the stored old numbers back.
- **Migrations:** 032 (reservation column, JSONB, nullable), 039 (auto rules and changes), 047 (notes), 045 (plan tags), 060 (`ipam_mac_seen`, hashed MACs), 062 (stale rule), 099 (queue dismissals). All additive and re-runnable. Old apps ignore them. Rolling back needs no schema change.
- Not yet run on a real device: pool `uci set`, `ubus call uci add` with `name` and `values`, and the automatic paths.

## Automatic rules

Admin-set per router. Plain-words card: "Let OpenManage tidy addresses" with three tickboxes.

- **Protect fixed addresses (I3b).** A fixed-address device at a pool address is protected by one of two actions, chosen per router. Default: add a reservation (no name). Alternative: move a pool edge (only if the address is the first or last in the pool). Candidate must be seen on two separate polls (at least 5 to 10 minutes). Never while any live lease holds the address, when more than one MAC claims it, when the router's poll is older than 15 minutes, when any other DHCP host is stale, or when the plan has client impact. Never changes an existing device's address, kicks a client, or touches SSIDs.
- **Reserve devices in range (I5 Auto).** Only when the proposal is the device's current address already inside its role range. A proposal that moves a connected device waits in Ask mode.
- **Remove unused reservations (stale rule).** Off by default. Days 7 to 730. Only when no device of the reservation is live, none seen for N days, tracking itself is at least N days old and recorded in the last hour, nothing uses the address in any poll, all polls fresh, unseen across two polls plus 24 h, and an incomplete poll (cap hit) stops it. Fresh re-read just before write. Removing never disconnects anyone.
- **Undo** on every automatic item runs as an I3 change. Refused when someone changed the section by hand.
- **Restart safety.** State is in PostgreSQL. Polls are in memory, so nothing acts until two fresh polls arrive. An item stuck in "applying" after a crash is marked failed after 10 min and not retried. If the router confirmed, the item still says failed with a "check the device" note.
- **Status line** (`last_check`, no address or MAC): tells the admin why nothing happened (no saved settings, stale poll, other DHCP host stale, list too long, none found, waiting for second check).

## Notes, address plan and guided fixes

- **Notes (I4):** label up to 60 chars, note up to 500, keyed by address not device. Shown to every role that can see addresses, so no secrets. Ignored by conflicts and the free-address hint. Note-only addresses show as "Note only".
- **Address plan (I5):** admin defines role ranges per DHCP host (same subnet, outside pool, no overlap, at most 12 roles). Tags a live client with a role (keyed digest of MAC, at most 500). Proposals: current address if inside range, else first free in range. Role suggestion from hostname, then a curated vendor table (about 130 prefixes, no network call). Suggestions are buttons; tags save only on click.
- **Device guess and name suggestion:** plain-word guess from the vendor table and a hostname-safe suggested name for unnamed reservations. Hints only. Read-only users get neither.
- **Guided fix** (`cmd/openmanage/ipam_fix.go`): for each multi-MAC, duplicate-reservation or duplicate-name conflict, the server plans the options that can succeed. Each option is a normal reservation preview. Nothing applied in bulk. Logic tested by walking option → preview → result.
- **Check my addresses queue** (`GET /api/ipam/queue`): one ordered card-at-a-time list (problem conflicts, warnings, DHCP cards, pool advice). Skip (forever) and Later (7 days) saved per user for admins and operators. Read-only users advance without saving.
- **Check my DHCP** (`GET /api/devices/{id}/dhcp-check?stale_days=N`): read-only cards for twice-reserved IPs or MACs, address outside networks, no name, duplicate name, role out of range, reservation in pool, not seen for N days.
- **Pool suggestion** (`GET /api/ipam/pool-suggestions`): one contiguous pool per network. Size = leases + headroom (larger of 16 and lease count), rounded to 10, min 16. Read-only; apply through the normal pool op.

## Addresses v2 (open slices)

Design, 2026-11-14. Not built unless stated. Goal: pro-IPAM value without making the page harder for casual users. Dnsmasq still serves DHCP. OpenManage watches, explains and writes through Section 3.

UX rules (owner, 2026-11-14: "must not scare casual users"):
1. Plain first: one sentence per feature, acronyms explained once.
2. One card at a time, recommended choice pre-filled, Fix / Skip / Later. No bulk apply.
3. Warn in outcome words before any write, name the people affected (not MACs), say it can be undone.
4. Advanced items behind "More options", hidden in Simple mode.
5. New checks read only. Every new writer is user-started or an off-by-default opt-in rule.

Open slices, in order:

- **Pre-work P9 (safety first):** real-router run of I3, I3b, I5 Auto and stale rule on the lab router, then the main router with the owner at his desk. Do before any new writer.
- **A1 New device on my network** (read-only): card when a hashed MAC first appears; "It's mine" or "I don't know it". Off for the first 7 days. Opt-in chat notify. Random MACs get a plain warning.
- **A3 "Is it really free?" probe** (read-only typed op before reserve): `arping -D` if present, else ping plus neighbour read. Check BusyBox first.
- **A2 One name everywhere** (writes reservation name): read-only resolver check; explainer if the resolver does not forward local names. Warn that renaming does not change the address.
- **A5 Pool usage over time:** hourly peak per pool; "above 90% for 3 days" card.
- **A4 Address history:** per address, who had it when; 90 days (owner decision 2026-11-14).
- **B2 Second DHCP server warning:** spike first on the lab. BusyBox `udhcpc` cannot discover without taking a lease. Must leave no lease and not disturb the bridge.
- **B3 Per-device settings** (lease time, per-device DNS, hide from local DNS): reuse settings-editor validation.
- **B1 Find quiet devices** (user-started scan, max /24, rate limited).
- **B4 Wake on LAN** (typed `etherwake`, package check first).
- **B5 Full OUI list** bundled offline.
- **C1 Export and import** (import is a review queue, no bulk apply). **C2 Known devices only** (dynamicdhcp off on IoT VLANs; never main LAN in Simple). **C3 IPv6 read-only.**

Order: P9, then A1, A3, A2, A5, A4, B2 spike, B3, B1, B4, B5, then C on request.
