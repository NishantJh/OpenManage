# Addresses (IPAM, phases I1, I2, I2b, I3, I3b, I4, I5)

The Addresses page (Devices section, `GET /api/ipam`) lists subnets and IPv4 addresses, says which source knows each one, flags conflicts and can suggest a free address. Viewing only reads: nothing is written to a device or to the database, no device is contacted by the request, and no audit event is recorded for a view. Administrators can also add, edit and remove DHCP reservations (see Reservations, phase I3). An administrator can also switch on an opt-in automatic conflict rule per router (see Automatic conflict rule, phase I3b). Roadmap and later phases: plan.md Section 11.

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
| `duplicate_hostname` | warning | The same displayed hostname (case-insensitive) is on two or more addresses. |
| `unrecorded_live_client` | note | Seen in a neighbour table on a DHCP-host subnet with no reservation and no lease. Managed devices and router addresses are skipped. |
| `outside_subnets` | note | An address is outside every known subnet (only when at least one subnet is known). |
| `fixed_ip_in_pool` | note | See below. |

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

**Storage and privacy.** Rows reuse `config_changes` (setting `dhcp.reservation`) with the typed operation in the `reservation_change` column (migration 032). Names and full MACs live only in one AES-GCM sealed blob bound to the device; the JSON beside it has section id, IPs, masked MAC hints and reasons. Responses show masked MAC hints only (admin only endpoints). Audit events `device.dhcp_reservation.preview` and `.applied`, `.rolled_back`, `.failed` (the last three in the same transaction as the status update) carry change id, operation, section id, address, masked MAC hints and the impact flags: never a hostname or full MAC. Names and MACs are not logged. Reservations are never turned into other automatic changes; the opt-in rule below is the only automatic writer.

**Migration 032 (compatibility and rollback).** It adds one nullable JSONB column, `config_changes.reservation_change`, with `IF NOT EXISTS`, so it is restart-safe and re-runnable. An older app version ignores the column: it lists these rows in the single-setting change history with blank values, refuses to apply them (the setting is unknown, and the row is not touched), and its settings-batch code never selects them because it filters on `batch_changes`. Rolling back the app needs no schema change; dropping the column would only lose reservation previews and history (names and MACs there are sealed), never anything on a device. A reservation already applied stays in the router's UCI, and `om_` sections appear in later snapshots like any other host entry.

**Not covered.** The lab test and the fake-router unit tests prove the sequencing; `ubus call uci add` with `name` and `values` and the list-versus-string `mac` handling are checked against rpcd semantics but not yet on a real device or the lab image.

## Automatic conflict rule (I3b)

Off by default and set per router (a device marked as DHCP host), by administrators only, in the "Automatic conflict rule" section of the Addresses page. Nothing else in OpenManage writes a reservation or a pool without a person pressing Apply. The rule reacts to one situation: a fixed-address device (the I2b heuristic: seen in a neighbour table, no lease, no reservation, its MAC holds no lease on any DHCP host and is not reserved on this router) at an address inside a DHCP pool of that router.

**Actions** (choose one per router; the default is the reservation, as decided by Nishant on 2026-11-03).
- *Reservation:* add a `dhcp` host section for that MAC and IP (a normal I3 `add`, no name). The pool is unchanged and dnsmasq never leases the address to anyone else. Undo removes that section.
- *Pool exclusion:* move one end of the pool past the address by writing `start` and `limit` of the pool's `dhcp` section (a typed `uci set` of those two options in the same dhcp-only rpcd session as a reservation). dnsmasq's pool is one contiguous range, so this works only when the address is the first or last address of the pool. In the middle it is refused (the item waits, with a fixed explanation) because excluding it would split the pool around live leases. A pool that would drop under 16 addresses, an ignored pool, a start offset of 0, an unreadable `start` or `limit`, a `netmask` option on the `dhcp` section (it moves dnsmasq's range off the interface subnet the offsets are computed from), more than one `dhcp` section for the interface, and a LAN that changed since the plan are refused too. Two edge exclusions on one pool are undone in reverse order: undoing the older one first is refused as stale. Trade-off: it makes the pool one address smaller until undone and only helps at the edges, which is why the reservation is the default. A blocking placeholder host entry with an invented MAC was rejected: it pollutes the reservation list and reserves an address for a device that does not exist. Undo writes the old effective start and limit back (explicit numbers, even if the options were unset before; behaviour is identical, and the read-back compares effective values).

**Never.** Nothing is done while any live lease holds the address (checked on the cached polls and again on a fresh lease-table read over SSH just before planning), when more than one MAC claims it, when the router has no snapshot or its last poll is older than 15 minutes, when any other device marked as DHCP host has no poll from the last 15 minutes (its leases are unknown), when the plan reports any client impact (including "live data unknown"), or when the I3 planner refuses (duplicate address or MAC, address outside the LAN). In those cases the item waits and the user is told once. The rule never changes a device's address, kicks a client, or touches SSIDs or passphrases, and it does not retry an address it already handled. Once the router has been contacted the item keeps the outcome even if the change record could not be finished, so a failed or rolled back attempt is never repeated.

**Workflow.** Each change is a normal I3 change (preview, baseline snapshot, re-read and stale check, `uci apply` with a 60-second rollback, read-back over a fresh SSH session, confirm, follow-up snapshot), run by `execReservationPlan` with no user. It shares the per-device applying lock with every other change. Pool changes use `Op: "pool"` of the same plan type; that op exists only for the rule and its undo, and the preview endpoint rejects it.

**Limits.** A candidate must be seen on two separate polls before anything happens. At most one automatic change per router per evaluation (an evaluation runs after each DHCP-host poll), at most 5 attempts per router in a rolling 24 hours (further candidates wait and notify), and an item that was undone, failed or rolled back is remembered and never retried until an administrator presses "Re-enable for this address". Waiting items disappear by themselves when the clash is gone. Re-enabling keeps the item and the attempt history (`ipam_auto_attempts`), so it cannot reset the daily count. A lease list that reached the 256-line cap of the poll command is treated as incomplete and the item waits; the reservation action also re-reads the live pool and does nothing if the address is no longer in it, and a pool change re-checks that its section is still the only usable pool for the interface.

**Notification and log.** Every outcome that needs attention (an applied change, a failed or rolled-back one, a clash waiting for the user) creates a row in the in-app list under the rule (visible to administrators and operators) and, if the router's rule names a chat destination (Telegram or Discord, the same destinations used for the guest Wi-Fi QR), sends one plain-text message with the address, the rule and the outcome: no MAC, hostname or credential. OpenManage has no other alerting channel. Sending is best effort, rate limited and never changes the outcome. Audit events: `ipam.auto_rule.update`, `ipam.auto.waiting`, `.applied`, `.rolled_back`, `.failed`, `.undone`, `.undo_failed`, `.rearmed`, plus the I3 `device.dhcp_reservation.*` events with `automatic: true`. They carry the address, masked MAC hint, rule, change ids and the item id (the undo handle), never a full MAC or hostname. The item keeps the device as a keyed digest and a masked hint; the full MAC exists only in memory and in the sealed I3 record.

**Undo (administrators).** Undo on an applied item runs the reverse as another I3 change: remove the host section it added (refused with `client_impact_ack_required` unless the usual tickbox is ticked, because the device may be live at that address), or restore the pool numbers. It is refused as stale, leaving the item applied, if someone edited that section or pool by hand since.

**Restart safety.** State lives in PostgreSQL, so sightings, waiting items, the daily count and "do not retry" survive a restart. The live polls are in memory, so after a restart nothing happens until fresh polls arrive (and two are needed). An item left "applying" by a crash is marked failed after 10 minutes and not retried; an interrupted undo returns to applied. If the crash came after the router confirmed, the reservation exists, the device stops being a candidate, and the item still says failed with a note to check.

**Migration 039 (compatibility and rollback).** Additive and re-runnable (`CREATE TABLE IF NOT EXISTS`): `ipam_auto_rules` (one row per router, written only when an administrator saves; no row means off) and `ipam_auto_changes`. No existing table changes. An older app version ignores both tables, so it never acts automatically; its change history lists the rule's I3 rows, where an op of `pool` is unknown to it (blank values, and it cannot apply them). Rolling back the app needs no schema change and simply stops the rule. Dropping the two tables loses only the rule settings, the notification list and the undo handles; reservations and pool numbers already written stay on the router and appear as ordinary entries in the next snapshot.

**Not covered.** The fake-router tests prove the sequencing, the safety checks and the undo. The pool `uci set` and the automatic path have not been run against a real device or the lab. The fixed-address heuristic can misjudge a quiet or recently expired client; that is why two sightings, a fresh lease read and the no-impact rule gate every write.

## Labels and notes (I4)

Administrators can attach a label (up to 60 characters) and a note (up to 500, newlines allowed) to any IPv4 address from the Addresses page ("Add note" / "Edit note" on a row, or "Add note to an address" for an address not in the list). `PUT /api/ipam/notes/{ip}` saves them; clearing both removes the entry. Text is stored in `ipam_notes` (migration 047) and shown to every role that can view addresses, so keep secrets out of notes. Note-only rows are ignored by conflict checks and the free-address hint. An address with only a note, and no lease, reservation, neighbour or managed device, appears as a row with source "Note only", which lets the user mark deviceless or spare addresses. Notes are keyed by address, not by device: if the device at an address changes, the note stays. The filter box also searches labels and notes. Nothing is read from or written to a device, and notes do not feed conflict detection or the free-address hint.

Audit events `ipam.note.update` and `ipam.note.delete` carry the address and whether a label and a note are set, never the text.

**Migration 047 (compatibility and rollback).** One additive, re-runnable table (`CREATE TABLE IF NOT EXISTS ipam_notes`). An older app ignores it and shows no notes. Rolling back needs no schema change; dropping the table loses only the notes.

## Address plan, Ask mode (I5)

An administrator names address ranges per DHCP host ("servers" .21-.50) and tags live clients with a role (Role column of the address list). For each tagged client without a reservation, OpenManage proposes an address; **Review reservation** opens the normal I3 form, which previews, asks for the client-impact tickbox when the device would move, applies with rollback and audits. Nothing is written to a device by the plan, and Auto mode is not built yet (later phase).

- **Ranges.** Same subnet, host addresses only, outside the DHCP pool (a pool address may be leased to anyone), not the router address, no overlap with another role of that router; at most 12 roles per router.
- **Proposals.** A client already inside its range is proposed at its current address (no move). Otherwise the first free address in the range (the free-address search), never the same address twice; "Moves device" is shown and the I3 opt-in applies. A full range gives a reason instead of an address. A device is never re-addressed without that opt-in.
- **Tags.** The client is the device live at the chosen address. Its MAC is resolved server-side and stored only as a keyed digest (migration 045, `ipam_plan_tags`); responses and audit events carry a masked MAC hint. At most 500 tags per router. Tags only match while the client is live.
- **API** (docs/api.md): `GET /api/ipam/plan` (roles for all roles; tags and proposals for admin and operator), `PUT`/`DELETE /api/devices/{id}/ipam-plan/roles/{name}`, `PUT /api/devices/{id}/ipam-plan/tags` (empty role removes). Writes are admin only and audited (`ipam.plan.role_set`, `.role_removed`, `.tag_set`, `.tag_removed`).
- **Not built:** role suggestion from hostname or vendor, Auto mode.

## Non-goals in this phase

No automatic change outside the opt-in rule above or the plan's review step, no IPv6, no WAN addresses, no DHCP-server logic in OpenManage.
