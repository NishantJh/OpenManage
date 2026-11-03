# Addresses (read-only IPAM, phase I1)

The Addresses page (Devices section, `GET /api/ipam`) lists subnets and IPv4 addresses and says which source knows each one. It only reads. Nothing is written to a device or to the database, no device is contacted by the request, and no audit event is recorded for a view. Roadmap and later phases: plan.md Section 11.

## Data sources

- **Snapshot (stored, may be stale):** the latest configuration snapshot of each device marked as DHCP host. Gives subnets (static `network` interfaces), the DHCP pool (`dhcp` section for that interface, start/limit counted from the network address and clamped to the last usable host; omitted when ignored) and static reservations (`dhcp` host sections). The page shows when each snapshot was captured.
- **Live (in memory):** the lease and neighbour tables the existing client poll (`wifi_clients` operation) already reads. `parseSideTables` is the single parser; `parsePreamble` wraps it. Leases are kept only for DHCP hosts, neighbour entries for every polled device. Each poll replaces that device's entry.
- **Inventory:** managed devices whose address is an IPv4 literal.

Live data exists only while client tracking is enabled in the monitoring settings. It is held in memory (`app.ipamObs`), so it is empty after an OpenManage restart until the next poll. The page says so when there is no live data.

## Rows

One row per IPv4 address: hostname (a reservation name beats a lease name, then the managed device name), partial MAC (first three octets; several hints when different MACs claim the address), sources (`lease`, `reservation`, `neighbour`, `managed_device`), devices that reported it, last live sighting (empty for reservation-only rows), containing subnet and whether it lies in a DHCP pool.

## Access and privacy

Admin, operator and read-only users can view. Full MACs never leave the server and there is no reveal action. Hostnames come from clients, so read-only users do not receive them. The endpoint needs `OPENMANAGE_ENCRYPTION_KEY` to decrypt snapshots. MACs, hostnames and snapshot text are not logged.

## Non-goals in this phase

No conflict detection, free-address hints, reservation edits, notes or automatic changes (I2 onward), no IPv6, no WAN addresses, no database table.
