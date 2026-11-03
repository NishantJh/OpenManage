# Addresses (IPAM, phases I1, I2, I2b, I3)

The Addresses page (Devices section, `GET /api/ipam`) lists subnets and IPv4 addresses, says which source knows each one, flags conflicts and can suggest a free address. Viewing only reads: nothing is written to a device or to the database, no device is contacted by the request, and no audit event is recorded for a view. Administrators can also add, edit and remove DHCP reservations (see Reservations, phase I3). Roadmap and later phases: plan.md Section 11.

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

## Reservations (I3)

Administrators can add, edit and remove reservations from the Addresses page ("Reserve this address" on a lease or neighbour row, "Edit reservation" and "Remove reservation" on a reservation row, and an "Add reservation" form with the free-address hint). Nothing is automatic: every change is started by a person and goes through the Section 3 workflow. API: docs/api.md. Only the router marked as the DHCP host can be targeted.

**Workflow.** Preview reads the router (`ubus call uci get {"config":"dhcp","type":"host"}` for the real section ids and values, and a configuration export for its LAN subnets), validates, and stores a preview (valid 10 minutes). Apply takes a baseline snapshot, re-reads the host list, stages the change, runs `uci apply` with a 60-second rollback, reads the list back over a fresh SSH session, and only then confirms; any mismatch, or a failure to reconnect, rolls back. A follow-up snapshot is taken after a successful apply. Reservation applies share the one-applying-change-per-device lock with other configuration changes and wait for restores, firmware and package jobs.

**Section identity.** Sections are addressed by their real UCI id, never `@host[n]`. New reservations are named sections `om_` plus 10 random lower-case hex digits, created with `ubus call uci add` (`name` and `values` supplied). Edit uses `uci set` on that id with only `name`, `ip` and `mac` (MACs joined by spaces); remove uses `uci delete`. The rpcd session is granted the `dhcp` package only. Snapshots show anonymous sections positionally, so the UI names a reservation to edit or remove by its address (`target_ip`) and the server resolves the live id; if zero or several sections match it refuses. Anonymous ids (`cfg...`) can change if an earlier section is deleted elsewhere; the stale check then refuses.

**Stale previews.** The preview stores the target section's exact old values (an add stores a keyed digest of the whole host list). Apply re-reads the router's network interfaces and refuses ("the router's LAN settings changed since the preview") if the address is no longer inside a static LAN subnet or has become the network, broadcast or router address. It also re-reads and refuses, with nothing staged, if the section differs (or, for an add, the list differs) or a duplicate address or MAC has appeared.

**Validation (preview and apply).** Name optional, a plain hostname; 1-4 distinct valid MACs; the address must be an IPv4 literal inside one of the router's static LAN subnets and not the network, broadcast or router address; the address and every MAC must not belong to another host section (409). An address inside the DHCP pool is allowed with a warning. A rename that keeps the address and MACs is allowed. `from_ip` takes the MAC from the live lease and neighbour data of the router first and then of every other polled device (an address may be seen only by an access point) and is refused when no device or several distinct MACs are seen there, or when there is no live data yet; the UI then lets the admin type the MAC instead.

**Client-impact opt-in.** From the router's live data the preview lists a reason (addresses only) when: the reserved MAC of an edited or removed reservation is live (it may get another address at renewal); the new address is currently used by a MAC outside the reservation; or a reserved MAC is live at a different address. A pure rename has no impact. If there is any, the preview is refused with `client_impact_ack_required` until it is requested with `acknowledge_client_impact`, the UI shows the reasons and an unticked box, and apply refuses a stored preview that was not acknowledged. Without live data for the router (client tracking off, or no poll since OpenManage started) the effect cannot be known, so the preview fails safe: it reports a fixed reason and needs the opt-in, except for a pure rename. Nothing disconnects a client and no SSID or passphrase is touched.

**Storage and privacy.** Rows reuse `config_changes` (setting `dhcp.reservation`) with the typed operation in the `reservation_change` column (migration 032). Names and full MACs live only in one AES-GCM sealed blob bound to the device; the JSON beside it has section id, IPs, masked MAC hints and reasons. Responses show masked MAC hints only (admin only endpoints). Audit events `device.dhcp_reservation.preview` and `.applied`, `.rolled_back`, `.failed` (the last three in the same transaction as the status update) carry change id, operation, section id, address, masked MAC hints and the impact flags: never a hostname or full MAC. Names and MACs are not logged. Reservations are not turned into other automatic changes (I3b is separate).

**Migration 032 (compatibility and rollback).** It adds one nullable JSONB column, `config_changes.reservation_change`, with `IF NOT EXISTS`, so it is restart-safe and re-runnable. An older app version ignores the column: it lists these rows in the single-setting change history with blank values, refuses to apply them (the setting is unknown, and the row is not touched), and its settings-batch code never selects them because it filters on `batch_changes`. Rolling back the app needs no schema change; dropping the column would only lose reservation previews and history (names and MACs there are sealed), never anything on a device. A reservation already applied stays in the router's UCI, and `om_` sections appear in later snapshots like any other host entry.

**Not covered.** The lab test and the fake-router unit tests prove the sequencing; `ubus call uci add` with `name` and `values` and the list-versus-string `mac` handling are checked against rpcd semantics but not yet on a real device or the lab image.

## Non-goals in this phase

No notes or automatic changes (I3b, I4), no IPv6, no WAN addresses, no DHCP-server logic in OpenManage.
