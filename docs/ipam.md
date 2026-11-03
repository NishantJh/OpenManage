# Addresses (read-only IPAM, phases I1, I2, I2b)

The Addresses page (Devices section, `GET /api/ipam`) lists subnets and IPv4 addresses, says which source knows each one, flags conflicts and can suggest a free address. It only reads. Nothing is written to a device or to the database, no device is contacted by the request, and no audit event is recorded for a view. Roadmap and later phases: plan.md Section 11.

## Data sources

- **Snapshot (stored, may be stale):** the latest configuration snapshot of each device marked as DHCP host. Gives subnets (static `network` interfaces), the DHCP pool (`dhcp` section for that interface, start/limit counted from the network address and clamped to the last usable host; omitted when ignored) and static reservations (`dhcp` host sections). The page shows when each snapshot was captured.
- **Live (in memory):** the lease and neighbour tables the existing client poll (`wifi_clients` operation) already reads. `parseSideTables` is the single parser; `parsePreamble` wraps it. Leases are kept only for DHCP hosts, neighbour entries for every polled device. Each poll replaces that device's entry.
- **Inventory:** managed devices whose address is an IPv4 literal.

Live data exists only while client tracking is enabled in the monitoring settings. It is held in memory (`app.ipamObs`), so it is empty after an OpenManage restart until the next poll. The page says so when there is no live data.

## Rows

One row per IPv4 address: hostname (a reservation name beats a lease name, then the managed device name), partial MAC (first three octets; several hints when different MACs claim the address), sources (`lease`, `reservation`, `neighbour`, `managed_device`), devices that reported it, last live sighting (empty for reservation-only rows), containing subnet and whether it lies in a DHCP pool.

## Conflicts (I2)

`conflicts` in `GET /api/ipam` is computed from the same merged view, ordered problem, warning, note, then by address. Each item has `kind`, optional `ip` and `subnet`, `severity`, a fixed `message` and, where useful, masked `mac_hints`. Messages name only row addresses, never a hostname or MAC, so they are identical for every role.

| kind | severity | meaning |
| --- | --- | --- |
| `ip_multiple_macs` | problem | Two or more MACs claim one address (lease, neighbour, reservation). A reservation that lists several MACs counts as one owner. |
| `mac_multiple_reservations` | problem | One MAC appears in two or more host entries that reserve an address, on any DHCP host. |
| `reservation_in_pool` | warning | A reserved address lies inside a DHCP pool. dnsmasq honours it, but it is a common source of confusion. |
| `duplicate_hostname` | warning | The same displayed hostname (case-insensitive) is on two or more addresses. |
| `unrecorded_live_client` | note | Seen in a neighbour table on a DHCP-host subnet with no reservation and no lease. Managed devices and router addresses are skipped. |
| `outside_subnets` | note | An address is outside every known subnet (only when at least one subnet is known). |
| `fixed_ip_in_pool` | problem | See below. |

A correct reservation (MAC reserved once, address outside the pool, lease with the same MAC) produces no conflict.

## Fixed-address detection (I2b)

A row gets `fixed_ip: true` when the address is in a neighbour table on a subnet of a DHCP host that has been polled, has no lease and no reservation on that row, is not a managed device or router address, and the MAC has no lease on any DHCP host. Inside a DHCP pool this also raises `fixed_ip_in_pool` (the router may lease it to another device); outside the pool it is only flagged and no conflict is raised. Such a row does not also get `unrecorded_live_client`.

This is a heuristic. A client whose lease has expired but is still in the neighbour table can look fixed, and the neighbour table only lists devices that talked recently, so a quiet fixed device may not appear. Nothing is done automatically.

## Free-address hint (I2)

`GET /api/ipam/free?subnet=<cidr>&from=<ip>&to=<ip>` (admin, operator, read-only) returns `{"ip":"<first free>"}` or `{"ip":null,"reason":"..."}`. `subnet` must be a subnet in the current view; `from` and `to` are optional IPv4 addresses inside it (default: the whole usable range) and `from` must not be after `to`; otherwise 400. An address counts as used when it is the network or broadcast address, a router address, any row in the address list, or inside a DHCP pool. By default the search skips DHCP pools entirely: an address inside the pool may be leased to any client at any time, so it is not a safe fixed address. (Decided by Nishant, 2026-11-03: the hint stays outside the pool for now.) At most 65536 addresses are scanned. The hint is never applied anywhere and nothing is reserved.

## Access and privacy

Admin, operator and read-only users can view. Full MACs never leave the server and there is no reveal action. Hostnames come from clients, so read-only users do not receive them. The endpoint needs `OPENMANAGE_ENCRYPTION_KEY` to decrypt snapshots. MACs, hostnames and snapshot text are not logged.

## Non-goals in this phase

No reservation edits, notes or automatic changes (I3 onward), no IPv6, no WAN addresses, no database table.
