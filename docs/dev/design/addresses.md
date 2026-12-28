# Addresses (IPAM)

Address list, conflicts, reservations, automatic rules, notes, address plan and guided fixes, plus the open Addresses v2 slices. User page: ../../features/addresses.md. AP-only behaviour: [ap-only-mode.md](ap-only-mode.md).

## Rules

- Viewing writes nothing. No device contact and no audit event on a view.
- Every write goes through the Section 3 workflow: preview (stored 10 minutes), baseline snapshot, stale re-read, `uci apply` with 60 s device rollback, read-back over a fresh SSH session, confirm, follow-up snapshot.
- Sections are addressed by real UCI id, never `@host[n]`. New reservations are `om_` plus 10 hex digits.
- Client impact gate: a preview that could move or disconnect a live client needs an unticked acknowledgement. Without live data, fail safe and require it. Pure renames are exempt.
- Privacy: full MACs are admin-only in the API. Other roles get masked hints. Hostnames are not sent to read-only users. Names and MACs are sealed (AES-GCM, bound to the device). Audit and logs never carry a full MAC or hostname.
- Only the DHCP-host router is targeted. Only static LAN subnets are valid. Never WAN, never IPv6.
- Automatic writers are only the opt-in rules below. Each is off by default, per router, rate limited (5 per router per rolling 24 h, shared), notified, audited and undoable. A failed or rolled-back item is not retried until an admin re-enables it.
- Pool-edge rule: a pool start or limit change is allowed only at the first or last address. Never split a pool. Never below 16 addresses.
- No address is reserved for a device that does not exist. No placeholder entries.
- Code: `cmd/openmanage/ipam*.go`, `dhcp_*.go`, `lease_import.go`.

## How it works

### Data and conflicts (I1, I2, I2b)

Sources: the stored snapshot of each DHCP host (subnets, pool, reservations), live lease and neighbour tables from the client poll (kept in `device_records` across restarts), and managed devices. Live data exists only while client tracking is on. The overview says "last check from" when the newest poll is over 30 minutes old.

| kind | severity | meaning |
| --- | --- | --- |
| `ip_multiple_macs` | problem, or warning when reserved | Two or more MACs claim one address |
| `mac_multiple_reservations` | problem | One MAC in two host entries |
| `duplicate_hostname` | warning | Same name on two addresses |
| `one_device_two_links` | warning | One machine answers on both its links |
| `unrecorded_live_client` | note | Neighbour on a DHCP subnet, no reservation or lease |
| `outside_subnets` | note | Address outside every known subnet |
| `fixed_ip_in_pool` | note | Fixed-address guess inside a pool |

Free-address hint: outside DHCP pools only. Never applied or reserved. At most 65536 addresses scanned.

### Fixed-address detection (I2b)

Two links of one machine (`one_device_two_links`, warning): Linux answers ARP for any of its addresses on any interface in the subnet ([arp_ignore](https://docs.kernel.org/networking/ip-sysctl.html) default 0). When every MAC that does not own an address owns another one under the same name (lease or reservation), the finding replaces `ip_multiple_macs` and the duplicate-name warning. It has no write option. Without a shared name it stays a conflict.

Old neighbour entries: Linux does not collect `STALE` entries while the table is below `gc_thresh1` ([arp(7)](https://man7.org/linux/man-pages/man7/arp.7.html)). A `STALE` entry is ignored when no device confirms it, the address has no lease or reservation for that MAC, and the MAC holds another address. A stale private (randomised) MAC with no lease on an address reserved for another device is also ignored, because phones change that address. Any other stale MAC known nowhere else still counts, because it can be a hand-set address.

One board, two ports: the duplicate-name warning is not raised when the leased or reserved MACs behind the name are factory addresses that differ by exactly 1 (Raspberry Pi cable and Wi-Fi). Two single-port devices with neighbouring addresses and one name are also not warned.

A fixed-address guess is a neighbour entry with no lease, no reservation, and a MAC with no lease on any DHCP host. It is a heuristic. Quiet or recently expired clients can look fixed. The row says "Probably fixed" with the reason. Nothing happens from the guess alone.

### Reservations (I3)

- Validation: plain hostname (optional); 1 to 4 distinct valid MACs; IPv4 inside a static LAN subnet, not the network, broadcast or router address; not used by another host section (409). An address inside the pool is allowed with a warning. A duplicate name is refused unless "Use this name anyway" is ticked.
- Stale check: the preview stores the old section values. Apply re-reads the LAN and host list and refuses on any change.
- Undo: another preview and apply through the same gate. Refused when stale or superseded.
- Pool changes (`op: "pool"`): `start` and `limit` on the interface's single `dhcp` section. Refused on a `netmask` option, multiple sections, a pool under 16, an ignored pool, unreadable numbers, or a changed LAN.
- Storage: rows reuse `config_changes` with the typed operation in `reservation_change` (migration 032). Migrations 039, 045, 047, 060, 062 and 099 are additive.
- Audit events `device.dhcp_reservation.*` carry change id, operation, section id, address, masked hints and impact flags. Never a hostname or full MAC.
- Pool and reservation writes have not yet run on a real router (see P9).

### Automatic rules (I3b, I5 Auto, stale rule)

Admin-set per router under "Let OpenManage tidy addresses", with three tickboxes.

- Protect fixed addresses (I3b): a fixed-address device at a pool address is protected by a reservation (default) or by moving a pool edge (only if the address is first or last). The candidate must be seen on two separate polls at least 5 to 10 minutes apart. Never while a live lease holds the address, when more than one MAC claims it, when the router poll is older than 15 minutes, when another DHCP host is stale, or when the plan has client impact. It never changes an existing device's address or kicks a client.
- Reserve devices in range (I5 Auto): only when the proposal is the device's current address, already inside its role range. A proposal that moves a connected device waits in Ask mode.
- Remove unused reservations (stale rule): off by default. 7 to 730 days. Only when no device of the reservation is live, none seen for N days, tracking is at least N days old, and no poll uses the address. Removing never disconnects anyone.
- Undo on every automatic item runs as an I3 change. Refused when someone edited the section by hand.
- Restart safety: state is in PostgreSQL. Polls are in memory, so nothing acts until two fresh polls arrive. An item stuck in "applying" after a crash is marked failed after 10 minutes.

### Labels, notes and the address plan (I4, I5)

- Notes (I4): label up to 60 characters, note up to 500, keyed by address. Visible to every role that can see addresses, so no secrets. Ignored by conflicts and the free-address hint.
- Address plan (I5): admin defines role ranges per DHCP host (same subnet, outside the pool, no overlap, at most 12 roles). A live client is tagged with a role by keyed digest of its MAC (at most 500). Proposals: the current address if inside the range, else the first free one. Role suggestion comes from the hostname, then the curated prefix hints, then the full OUI maker name (no network call). Tags save only on click.
- Device guess and name suggestion: plain-word hints. Read-only users get neither.
- Row marks (`markIPAMRow`): `vendor`, `type` and `mac_vendors` come from the MAC prefix, then the name, like the Wi-Fi client list (`DeviceName.tsx`). Log and proposal rows find them by address and MAC hint (`marksFor`). Without `ipam_see_names`, only the prefix maker is sent.
- Guided fix (`ipam_fix.go`): for each multi-MAC, duplicate-reservation or duplicate-name conflict, the server plans options that can succeed. Each option is a normal reservation preview. Nothing is applied in bulk.
- Check my addresses (P1): `GET /api/ipam/queue` merges conflicts, DHCP cards and pool advice into one ordered list, worst first. Skip (forever) and Later (7 days) are saved per user for admins and operators in `ipam_queue_dismissals`.
- Who is that (`ipam_holders.go`, `IpamHolders.tsx`): every finding card (conflict, DHCP check) lists the devices at its address with name, maker guess, masked MAC, place and last seen. Wi-Fi place comes from `loadWifiClients` (AP, `InterfaceLabel`, signal), wired place from `loadClientAttachments` (C8). Store only, no poll. `Details` opens the client drawer, `Open` the device page (admin). Holders drop for roles without `ipam_see_names`; `device_id` drops without `ipam_see_macs`. New finding kinds get it by filling `Holders`. A holder takes its name from `mac_names` (per MAC: lease name or one-MAC reservation name), never from the row name. The Addresses table shows the same per-MAC names while two devices claim one address (`rowMACConflict`).
- Check my DHCP: `GET /api/devices/{id}/dhcp-check?stale_days=N`. Read-only cards.
- Pool suggestion: `GET /api/ipam/pool-suggestions`. One contiguous pool per network: size is leases plus headroom (the larger of 16 and the lease count), rounded to 10, minimum 16. Applied through the normal pool operation.

## Open work

Part 0 (improve what we have first):

| id | item | status and needs |
| --- | --- | --- |
| P1 | One "Check my addresses" queue | Built 2026-11-24 |
| P2 | Last poll stored and loaded at startup; "last check from" line | Built |
| P3 | Skip and Later saved per user | Built |
| P4 | Undo for manual pool changes | Built; lab proof pending |
| P5 | One "tidy addresses" card with three rules | Built |
| P6 | All Addresses tabs show for everyone (the old Simple "More" menu is gone) | Built |
| P7 | Admin preview names the device | Built |
| P8 | Fixed-address guess says "Probably fixed" | Built |
| P9 | Real-router run of I3, I3b, I5 Auto and the stale rule | Open. Lab router first, then main router with the owner present. Do before any new writer |
| P10 | Duplicate identical host sections kept separate | Built |

Addresses v2 (design, 2026-11-14; owner rule: "must not scare casual users"). Dnsmasq still serves DHCP. Order: P9, then A1, A3, A2, A5, A4, B2 spike, B3, B1, B4, B5, then C on request.

| id | item | needs |
| --- | --- | --- |
| A1 | New device on my network (read-only card) | Off for the first 7 days; random MACs get a warning |
| A2 | One name everywhere (writes reservation name) | Resolver check; warn that renaming does not change the address |
| A3 | "Is it really free?" probe | `arping -D` if present, else ping and neighbour read. Check BusyBox first |
| A4 | Address history, 90 days | Owner decision 2026-11-14 |
| A5 | Pool usage over time; "above 90% for 3 days" card | Build |
| B1 | Find quiet devices (user-started scan, max /24) | Build |
| B2 | Second DHCP server warning | Spike on the lab. BusyBox `udhcpc` cannot discover without taking a lease |
| B3 | Per-device settings (lease time, DNS, hide from local DNS) | Reuse settings-editor validation |
| B4 | Wake on LAN (typed `etherwake`) | Built behind default-closed `wolUnlocked` gate until lab UI pass. Package check first; extra package install asks admin |
| B5 | Full OUI list bundled offline | Built |
| C1 | Export and import (import is a review queue, no bulk apply) | Later, on request |
| C2 | Known devices only (dynamic DHCP off on IoT VLANs; never main LAN in Simple) | Later, on request |
| C3 | IPv6 read-only | Later, on request |

## Decisions

- Viewing writes nothing. Writes go through the Section 3 workflow.
- Automatic writers stay opt-in, per router, rate limited and undoable.
- No new writer ships before P9 (real-router proof).
- Advanced items sit behind "More options" or Fine-tune.
