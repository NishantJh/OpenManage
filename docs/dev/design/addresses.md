# Addresses (IPAM)

Part of the plan · all docs

IPAM design (built) and the v2 design.

Contents:

- [Addresses (IPAM, phases I1, I2, I2b, I3, I3b, I4, I5)](#addresses-ipam-phases-i1-i2-i2b-i3-i3b-i4-i5)
- [Addresses v2 (IPAM and DHCP): design](#addresses-v2-ipam-and-dhcp-design)
- [Design notes: 3. IPAM: I5 address plan](#design-notes-3-ipam-i5-address-plan)
- [What is built](#what-is-built)


## Addresses (IPAM, phases I1, I2, I2b, I3, I3b, I4, I5)

The Addresses page (Devices section, `/addresses`) is split into five tabs: Overview, Addresses, Reservations, Address plan and Automatic. It lists subnets and IPv4 addresses (`GET /api/ipam`), says which source knows each one, flags conflicts, and can suggest a free address and a DHCP pool. It also offers one "Check my addresses" queue (conflicts, guided DHCP cleanup and pool advice, worst first, one card at a time). Viewing only reads: nothing is written to a device or to the database, no device is contacted by the request, and no audit event is recorded for a view. Administrators can add, edit and remove DHCP reservations (see Reservations, phase I3) and set the pool through the same preview/apply path. Three opt-in rules can act per router: the automatic conflict rule (see Automatic conflict rule, phase I3b), I5 Auto (only a tagged client's current address already inside its role range) and stale-reservation removal after a user-set number of unseen days, with a 24 h grace and undo. Roadmap and later phases: plan.md Section 11.

### Data sources

- **Snapshot (stored, may be stale):** the latest configuration snapshot of each device marked as DHCP host. Gives subnets (static `network` interfaces), the DHCP pool (`dhcp` section for that interface, start/limit counted from the network address and clamped to the last usable host; omitted when ignored) and static reservations (`dhcp` host sections). The page shows when each snapshot was captured.
- **Live (in memory):** the lease and neighbour tables the existing client poll (`wifi_clients` operation) already reads. `parseSideTables` is the single parser; `parsePreamble` wraps it. Leases are kept only for DHCP hosts, neighbour entries for every polled device. Each poll replaces that device's entry.
- **Inventory:** managed devices whose address is an IPv4 literal.

Live data exists only while client tracking is enabled in the monitoring settings. The last poll is kept in the store (`device_records`, M5) and loaded at startup into `app.ipamObs`, so the page is filled after a restart; when the newest poll is older than 30 minutes the Overview says "Showing the last check from <time>" until a fresh poll lands (`live_as_of`, `live_stale`). The page says so when there is no live data at all.

### Rows

One row per IPv4 address: hostname (a reservation name beats a lease name, then the managed device name), partial MAC (first three octets; several hints when different MACs claim the address), sources (`lease`, `reservation`, `neighbour`, `managed_device`), devices that reported it, last live sighting (empty for reservation-only rows), containing subnet and whether it lies in a DHCP pool.

### Conflicts (I2)

`conflicts` in `GET /api/ipam` is computed from the same merged view, ordered problem, warning, note, then by address. Each item has `kind`, optional `ip` and `subnet`, `severity`, a fixed `message` and, where useful, masked `mac_hints`. Messages name only row addresses, never a hostname or MAC, so they are identical for every role.

| kind | severity | meaning |
| --- | --- | --- |
| `ip_multiple_macs` | problem, or warning when reserved | Two or more MACs claim one address (lease, neighbour, reservation). A reservation that lists several MACs counts as one owner, also when all of them are live. When the address is already reserved and another device is seen on it the severity is warning: the router gives the address to the reserved device only, so the other one moves when it renews. |
| `mac_multiple_reservations` | problem | One MAC appears in two or more host entries that reserve an address, on any DHCP host. |
| `duplicate_hostname` | warning | The same displayed hostname (case-insensitive) is on two or more addresses. |
| `unrecorded_live_client` | note | Seen in a neighbour table on a DHCP-host subnet with no reservation and no lease. Managed devices and router addresses are skipped. |
| `outside_subnets` | note | An address is outside every known subnet (only when at least one subnet is known). |
| `fixed_ip_in_pool` | note | See below. |

A correct reservation (MAC reserved once, address outside the pool, lease with the same MAC) produces no conflict.

### Fixed-address detection (I2b)

A row gets `fixed_ip: true` when the address is in a neighbour table on a subnet of a DHCP host that has been polled, has no lease and no reservation on that row, is not a managed device or router address, and the MAC has no lease on any DHCP host. Inside a DHCP pool this also raises `fixed_ip_in_pool` (the router may lease it to another device); outside the pool it is only flagged and no conflict is raised. Such a row does not also get `unrecorded_live_client`.

This is a heuristic. A client whose lease has expired but is still in the neighbour table can look fixed, and the neighbour table only lists devices that talked recently, so a quiet fixed device may not appear. Nothing is done automatically.

### AP-only mode (AO3, dark)

When no managed device has the router role, the view carries `network_mode: "ap_only"` and says plainly: "Your main router is not managed by OpenManage. Addresses are seen on the network, not leased; reservation rules are off." Subnets come from the access points' own LAN interfaces, not a DHCP host snapshot. No lease is invented and no row gets `fixed_ip`; the lease-based rules (`fixed_ip`, `fixed_ip_in_pool`, `unrecorded_live_client`, stale reservations) are off. The click-only `POST /api/ipam/sweep` (admin, dark behind `apOnlyUnlocked`) pings one access point's own private /24, one address every 50 ms, then reads `/proc/net/arp`; it is read-only, bounded to 254 addresses, refuses any other subnet, and returns masked MAC hints. The schedule and the rogue-DHCP probe are not started.

### Lease import (AO7, dark)

`POST /api/ipam/leases/import` (admin, dark behind `apOnlyUnlocked`) accepts `{format, text}` for `openwrt`, `dnsmasq` or `isc`, up to 4 MB and 5000 unique addresses. It replaces the previous import in one transaction, stores only the keyed MAC hash and the masked hint (never the full MAC), and labels the rows with the import time. `GET /api/ipam/leases/import` returns `{count, imported_at, source}`. The names appear in the view as the `imported` source when no reservation, lease or managed name is better; no lease, reservation or `fixed_ip` flag is invented.

### Free-address hint (I2)

`GET /api/ipam/free?subnet=<cidr>&from=<ip>&to=<ip>` (admin, operator, read-only) returns `{"ip":"<first free>"}` or `{"ip":null,"reason":"..."}`. `subnet` must be a subnet in the current view; `from` and `to` are optional IPv4 addresses inside it (default: the whole usable range) and `from` must not be after `to`; otherwise 400. An address counts as used when it is the network or broadcast address, a router address, any row in the address list, or inside a DHCP pool. By default the search skips DHCP pools entirely: an address inside the pool may be leased to any client at any time, so it is not a safe fixed address. (Decided by Nishant, 2026-11-03: the hint stays outside the pool for now.) At most 65536 addresses are scanned. The hint is never applied anywhere and nothing is reserved.

### Access and privacy

Admin, operator and read-only users can view. Full MACs go to administrators only (`macs` on each address row), so the reservation form can show which device is being reserved and named (owner decision 2026-11-14); operators and read-only users get masked hints, and conflicts, stored records, audit events and logs stay masked for everyone. Hostnames come from clients, so read-only users do not receive them. The endpoint needs `OPENMANAGE_ENCRYPTION_KEY` to decrypt snapshots. MACs, hostnames and snapshot text are not logged.

### Reservations (I3)

Administrators can add, edit and remove reservations from the Addresses page ("Reserve this address" on a lease or neighbour row, "Edit reservation" and "Remove reservation" on a reservation row, and an "Add reservation" form with the free-address hint). Manual changes are started by a person and go through the Section 3 workflow; the opt-in rules below are the only automatic writers. API: docs/api.md. Only the router marked as the DHCP host can be targeted.

**Workflow.** Preview reads the router (`ubus call uci get {"config":"dhcp","type":"host"}` for the real section ids and values, and a configuration export for its LAN subnets), validates, and stores a preview (valid 10 minutes). Apply takes a baseline snapshot, re-reads the host list, stages the change, runs `uci apply` with a 60-second rollback, reads the list back over a fresh SSH session, and only then confirms; any mismatch, or a failure to reconnect, rolls back. A follow-up snapshot is taken after a successful apply. Reservation applies share the one-applying-change-per-device lock with other configuration changes and wait for restores, firmware and package jobs.

**Undo.** Recent reservation changes offers Undo. One click stores the undo preview and scrolls its diff into view; one clearly labelled Confirm undo then applies it through the same workflow and client-impact gate. Undo never skips the preview and never bypasses the 60-second device-side rollback. The undo endpoint accepts an empty body; an unsupported body (for example `admin_password`) returns a clear 400 instead of "invalid request". A change that is already undone, superseded or too old is refused.

**Section identity.** Sections are addressed by their real UCI id, never `@host[n]`. New reservations are named sections `om_` plus 10 random lower-case hex digits, created with `ubus call uci add` (`name` and `values` supplied). Edit uses `uci set` on that id with only `name`, `ip` and `mac` (MACs joined by spaces); remove uses `uci delete`. The rpcd session is granted the `dhcp` package only. Snapshots show anonymous sections positionally, so the UI names a reservation to edit or remove by its address (`target_ip`) and the server resolves the live id; if zero or several sections match it refuses. Anonymous ids (`cfg...`) can change if an earlier section is deleted elsewhere; the stale check then refuses.

**Stale previews.** The preview stores the target section's exact old values (an add stores a keyed digest of the whole host list). Apply re-reads the router's network interfaces and refuses ("the router's LAN settings changed since the preview") if the address is no longer inside a static LAN subnet or has become the network, broadcast or router address. It also re-reads and refuses, with nothing staged, if the section differs (or, for an add, the list differs) or a duplicate address or MAC has appeared.

**Validation (preview and apply).** Name optional, a plain hostname; 1-4 distinct valid MACs; the address must be an IPv4 literal inside one of the router's static LAN subnets and not the network, broadcast or router address; the address and every MAC must not belong to another host section (409). An address inside the DHCP pool is allowed with a warning. A rename that keeps the address and MACs is allowed. `from_ip` takes the MAC from the live lease and neighbour data of the router first and then of every other polled device (an address may be seen only by an access point) and is refused when no device or several distinct MACs are seen there, or when there is no live data yet; the UI then lets the admin type the MAC instead.

**Names.** A name that another reservation already uses (case-insensitive) is refused at preview with `duplicate_name_ack_required`; the form shows a "Use this name anyway" tickbox. Keeping a reservation's own name, and undo, are not affected. I5 Auto adds name the reservation after the device's lease hostname when it is a plain hostname no other reservation uses; otherwise it adds no name. The Automatic reservations table has a "Name…" button on applied rows that opens the edit form. The I3b rule still adds no name (its device has no lease).

**Client-impact opt-in.** From the router's live data the preview lists a reason (addresses only) when: the reserved MAC of an edited or removed reservation is live (it may get another address at renewal); the new address is currently used by a MAC outside the reservation; or a reserved MAC is live at a different address. A pure rename has no impact. If there is any, the preview is refused with `client_impact_ack_required` until it is requested with `acknowledge_client_impact`, the UI shows the reasons and an unticked box, and apply refuses a stored preview that was not acknowledged. Without live data for the router (client tracking off, or no poll since OpenManage started) the effect cannot be known, so the preview fails safe: it reports a fixed reason and needs the opt-in, except for a pure rename. Nothing disconnects a client and no SSID or passphrase is touched.

**Storage and privacy.** Rows reuse `config_changes` (setting `dhcp.reservation`) with the typed operation in the `reservation_change` column (migration 032). Names and full MACs live only in one AES-GCM sealed blob bound to the device; the JSON beside it has section id, IPs, masked MAC hints and the client-impact reasons. An administrator's stored reasons may name a device (P7); every other role gets address-only text, and a reason or audit line never contains a MAC. Responses show masked MAC hints for MACs; administrators also get the full `macs` (reservation history is write-gated, so admin only). Audit events `device.dhcp_reservation.preview` and `.applied`, `.rolled_back`, `.failed` (the last three in the same transaction as the status update) carry change id, operation, section id, address, masked MAC hints and the impact flags (whether impact was present and acknowledged, not the reason text): never a hostname or full MAC. Names and MACs are not logged. Reservations are never turned into other automatic changes; the opt-in rules below are the only automatic writers.

**Migration 032 (compatibility and rollback).** It adds one nullable JSONB column, `config_changes.reservation_change`, with `IF NOT EXISTS`, so it is restart-safe and re-runnable. An older app version ignores the column: it lists these rows in the single-setting change history with blank values, refuses to apply them (the setting is unknown, and the row is not touched), and its settings-batch code never selects them because it filters on `batch_changes`. Rolling back the app needs no schema change; dropping the column would only lose reservation previews and history (names and MACs there are sealed), never anything on a device. A reservation already applied stays in the router's UCI, and `om_` sections appear in later snapshots like any other host entry.

**Not covered.** The lab test and the fake-router unit tests prove the sequencing; `ubus call uci add` with `name` and `values` and the list-versus-string `mac` handling are checked against rpcd semantics but not yet on a real device or the lab image.

### Automatic conflict rule (I3b)

Off by default and set per router (a device marked as DHCP host), by administrators only, in the "Automatic conflict rule" section of the Addresses page. Apart from I5 Auto and the stale-reservation rule below, nothing else in OpenManage writes a reservation or a pool without a person pressing Apply. The rule reacts to one situation: a fixed-address device (the I2b heuristic: seen in a neighbour table, no lease, no reservation, its MAC holds no lease on any DHCP host and is not reserved on this router) at an address inside a DHCP pool of that router. **Why nothing happened (2026-12-03, lab L15):** a candidate is only acted on after the same finding on two separate client polls (default poll every 5 minutes, so at least 5 and up to 10 minutes after turning the rule on), and every silent exit is now explained. `evaluateAutoRule` stores a one-line plain-words status per router in memory (`ipam_auto_status.go`, `autoNotes`: no saved settings, no recent poll, other DHCP host not polled recently, client or lease list too long, none found, "found N, needs 2 separate checks, one about every M minutes", all handled or waiting). `GET /api/ipam/auto` returns it as `last_check` and `last_check_at` on each enabled rule (no address or MAC in it); the rule card shows it under the title. Lost on restart until the next poll. **Rule vs page (lab L15 rerun):** the page lists a fixed device by address (neighbour entry, no lease, no reservation at that IP) from polls up to 30 minutes old; the rule also needs the MAC to have no reservation at any address on the router and a poll under 15 minutes old. A device with a reservation for another address, used by hand at a pool address, is skipped (a second reservation would double-book the MAC); the page now words that conflict differently (set the device to DHCP or reserve this address) and the rule card says how many devices were skipped for that reason or because only an older poll shows them (`findAutoCandidates`, counts only). `TestAutoRuleBusyRouterWithManyFixedDevices` pins the lab shape (40-address pool, 65 reservations, 11 fixed devices: one reservation after the second poll).

**Actions** (choose one per router; the default is the reservation, as decided by Nishant on 2026-11-03).
- *Reservation:* add a `dhcp` host section for that MAC and IP (a normal I3 `add`, no name). The pool is unchanged and dnsmasq never leases the address to anyone else. Undo removes that section.
- *Pool exclusion:* move one end of the pool past the address by writing `start` and `limit` of the pool's `dhcp` section (a typed `uci set` of those two options in the same dhcp-only rpcd session as a reservation). dnsmasq's pool is one contiguous range, so this works only when the address is the first or last address of the pool. In the middle it is refused (the item waits, with a fixed explanation) because excluding it would split the pool around live leases. A pool that would drop under 16 addresses, an ignored pool, a start offset of 0, an unreadable `start` or `limit`, a `netmask` option on the `dhcp` section (it moves dnsmasq's range off the interface subnet the offsets are computed from), more than one `dhcp` section for the interface, and a LAN that changed since the plan are refused too. Two edge exclusions on one pool are undone in reverse order: undoing the older one first is refused as stale. Trade-off: it makes the pool one address smaller until undone and only helps at the edges, which is why the reservation is the default. A blocking placeholder host entry with an invented MAC was rejected: it pollutes the reservation list and reserves an address for a device that does not exist. Undo writes the old effective start and limit back (explicit numbers, even if the options were unset before; behaviour is identical, and the read-back compares effective values).

**Never.** Nothing is done while any live lease holds the address (checked on the cached polls and again on a fresh lease-table read over SSH just before planning), when more than one MAC claims it, when the router has no snapshot or its last poll is older than 15 minutes, when any other device marked as DHCP host has no poll from the last 15 minutes (its leases are unknown), when the plan reports any client impact (including "live data unknown"), or when the I3 planner refuses (duplicate address or MAC, address outside the LAN). In those cases the item waits and the user is told once. The rule never changes a device's address, kicks a client, or touches SSIDs or passphrases, and it does not retry an address it already handled. Once the router has been contacted the item keeps the outcome even if the change record could not be finished, so a failed or rolled back attempt is never repeated.

**Workflow.** Each change is a normal I3 change (preview, baseline snapshot, re-read and stale check, `uci apply` with a 60-second rollback, read-back over a fresh SSH session, confirm, follow-up snapshot), run by `execReservationPlan` with no user. It shares the per-device applying lock with every other change. Pool changes use `Op: "pool"` of the same plan type; that op exists only for the rule and its undo, and the preview endpoint rejects it.

**Limits.** A candidate must be seen on two separate polls before anything happens. At most one automatic change per router per evaluation (an evaluation runs after each DHCP-host poll), at most 5 attempts per router in a rolling 24 hours (further candidates wait and notify), and an item that was undone, failed or rolled back is remembered and never retried until an administrator presses "Re-enable for this address". Waiting items disappear by themselves when the clash is gone. Re-enabling keeps the item and the attempt history (`ipam_auto_attempts`), so it cannot reset the daily count. A lease list that reached the 256-line cap of the poll command is treated as incomplete and the item waits; the reservation action also re-reads the live pool and does nothing if the address is no longer in it, and a pool change re-checks that its section is still the only usable pool for the interface.

**Notification and log.** Every outcome that needs attention (an applied change, a failed or rolled-back one, a clash waiting for the user) creates a row in the in-app list under the rule (visible to administrators and operators) and, if the router's rule names a chat destination (Telegram or Discord, the same destinations used for the guest Wi-Fi QR), sends one plain-text message with the address, the rule and the outcome: no MAC, hostname or credential. OpenManage has no other alerting channel. Sending is best effort, rate limited and never changes the outcome. Audit events: `ipam.auto_rule.update`, `ipam.auto.waiting`, `.applied`, `.rolled_back`, `.failed`, `.undone`, `.undo_failed`, `.rearmed`, plus the I3 `device.dhcp_reservation.*` events with `automatic: true`. They carry the address, masked MAC hint, rule, change ids and the item id (the undo handle), never a full MAC or hostname. The item keeps the device as a keyed digest and a masked hint; the full MAC exists only in memory and in the sealed I3 record.

**Undo (administrators).** Undo on an applied item runs the reverse as another I3 change: remove the host section it added (refused with `client_impact_ack_required` unless the usual tickbox is ticked, because the device may be live at that address), restore the pool numbers, or re-add the reservation a stale-removal item removed (an I3 add, checked against the live list; the client-impact tickbox applies when the old address could move a device). It is refused as stale, leaving the item applied, if someone edited that section or pool by hand since.

**Restart safety.** State lives in PostgreSQL, so sightings, waiting items, the daily count and "do not retry" survive a restart. The live polls are in memory, so after a restart nothing happens until fresh polls arrive (and two are needed). An item left "applying" by a crash is marked failed after 10 minutes and not retried; an interrupted undo returns to applied. If the crash came after the router confirmed, the reservation exists, the device stops being a candidate, and the item still says failed with a note to check.

**Migration 039 (compatibility and rollback).** Additive and re-runnable (`CREATE TABLE IF NOT EXISTS`): `ipam_auto_rules` (one row per router, written only when an administrator saves; no row means off) and `ipam_auto_changes`. No existing table changes. An older app version ignores both tables, so it never acts automatically; its change history lists the rule's I3 rows, where an op of `pool` is unknown to it (blank values, and it cannot apply them). Rolling back the app needs no schema change and simply stops the rule. Dropping the two tables loses only the rule settings, the notification list and the undo handles; reservations and pool numbers already written stay on the router and appear as ordinary entries in the next snapshot.

**Not covered.** The fake-router tests prove the sequencing, the safety checks and the undo. The pool `uci set` and the automatic path have not been run against a real device or the lab. The fixed-address heuristic can misjudge a quiet or recently expired client; that is why two sightings, a fresh lease read and the no-impact rule gate every write.

### Labels and notes (I4)

Administrators can attach a label (up to 60 characters) and a note (up to 500, newlines allowed) to any IPv4 address from the Addresses page ("Add note" / "Edit note" on a row, or "Add note to an address" for an address not in the list). `PUT /api/ipam/notes/{ip}` saves them; clearing both removes the entry. Text is stored in `ipam_notes` (migration 047) and shown to every role that can view addresses, so keep secrets out of notes. Note-only rows are ignored by conflict checks and the free-address hint. An address with only a note, and no lease, reservation, neighbour or managed device, appears as a row with source "Note only", which lets the user mark deviceless or spare addresses. Notes are keyed by address, not by device: if the device at an address changes, the note stays. The filter box also searches labels and notes. Nothing is read from or written to a device, and notes do not feed conflict detection or the free-address hint.

Audit events `ipam.note.update` and `ipam.note.delete` carry the address and whether a label and a note are set, never the text.

**Migration 047 (compatibility and rollback).** One additive, re-runnable table (`CREATE TABLE IF NOT EXISTS ipam_notes`). An older app ignores it and shows no notes. Rolling back needs no schema change; dropping the table loses only the notes.

### Address plan (I5)

An administrator names address ranges per DHCP host ("servers" .21-.50) and tags live clients with a role (Role column of the address list). For each tagged client without a reservation, OpenManage proposes an address; **Review reservation** opens the normal I3 form, which previews, asks for the client-impact tickbox when the device would move, applies with rollback and audits. Ask mode is the default and writes nothing to a device.

**Auto mode** is a per-router opt-in, off by default. When on, it may create the reservation without a click, but only when the proposal is the client's **current** address and that address is already inside its role range. A proposal that would move a connected device is never taken automatically; it stays in the Ask list. The change goes through the same I3 workflow (preview, backup, `uci apply` with the 60 second rollback, read-back, confirm), is rate-limited (one per router per check, five per rolling day shared with the I3b rule), notified through an optional chat destination, audited, and can be undone from the reservation history. A failed or rolled-back automatic change is not retried; an administrator can clear it from the same panel to let Auto try that device again. Turning Auto off stops new changes; it does not remove reservations already made.

- **Ranges.** Same subnet, host addresses only, outside the DHCP pool (a pool address may be leased to anyone), not the router address, no overlap with another role of that router; at most 12 roles per router.
- **Proposals.** A client already inside its range is proposed at its current address (no move). Otherwise the first free address in the range (the free-address search), never the same address twice; "Moves device" is shown and the I3 opt-in applies. A full range gives a reason instead of an address. A device is never re-addressed without that opt-in.
- **Role suggestions.** For an untagged live client, OpenManage may suggest one of the router's roles from its lease hostname (for example `iPhone-13` → `phones`, `nas-01` → `servers`). When the hostname gives no hint, a small curated OUI table is tried (common home vendors only: Apple, Espressif, Raspberry Pi, TP-Link, Ubiquiti, Sonos, Roku, Google, Amazon, Samsung, Xiaomi, printers and cameras; not the full IEEE registry, no network call). It appears only as a button in the address list; the tag is saved only when the administrator clicks it, with the normal audit event.
- **Tags.** The client is the device live at the chosen address. Its MAC is resolved server-side and stored only as a keyed digest (migration 045, `ipam_plan_tags`); responses and audit events carry a masked MAC hint. At most 500 tags per router. Tags only match while the client is live.
- **API** (docs/api.md): `GET /api/ipam/plan` (roles for all roles; tags and proposals for admin and operator), `PUT`/`DELETE /api/devices/{id}/ipam-plan/roles/{name}`, `PUT /api/devices/{id}/ipam-plan/tags` (empty role removes), `GET /api/ipam/plan/auto` and `PUT /api/devices/{id}/ipam-plan/auto`. Writes are admin only and audited (`ipam.plan.role_set`, `.role_removed`, `.tag_set`, `.tag_removed`, `.auto_set`).
- **Not built:** the full IEEE OUI registry (only a curated common-vendor table is bundled).

### Automatic removal of stale reservations (opt-in)

Per DHCP host, off by default, set by an administrator on the Addresses page (`PUT /api/devices/{id}/ipam-stale-rule`, `GET /api/ipam/stale-rules`; days 7 to 730; table `ipam_stale_rules`, migration 062). It is the automatic twin of the "not seen N days" card. A reservation is removed only when: no device of it is live, none has been seen for N days (same `ipam_mac_seen` data), tracking itself is at least N days old and recorded something in the last hour, nothing uses its address in any poll, the router's poll and the other DHCP hosts' polls are fresh, and it has stayed unseen across two separate polls and a further 24 hours (so an OpenManage outage cannot cause a removal). An incomplete poll (a lease or neighbour table at the output cap) also stops the rule, since a missing device would look unseen. Just before the write a fresh lease and neighbour read must still show the device and address unused, the reservation on the router must still match, and the I3 client-impact check must be empty. One removal per router per pass and the shared five-per-day cap. The change is a normal I3 remove (baseline snapshot, `uci apply` with 60 s rollback, read-back, confirm), logged in `ipam_auto_changes` with rule `stale_removal`, audited as `ipam.auto.*` and notified through the optional chat destination. Removing a reservation never disconnects anyone; the device just gets a pool address when it returns.

**Undo (administrators)** adds the reservation back with its old name, address and MACs (an I3 add, checked against the live list, with the client-impact opt-in when the old address could move a device). A failed, rolled-back or undone item is not retried until an administrator re-enables it. Rollback of the migration: delete rows with `rule='stale_removal'` before restoring the old CHECK; older apps ignore `ipam_stale_rules`.

### Names for reservations without one

Each address row carries `device_guess`: plain words for what the device probably is, from the maker of its MAC in the small vendor table (`ipam_plan_vendor.go`, about 130 prefixes; a random private MAC reads "a phone, tablet or laptop using a private Wi-Fi address"). A row with no name also gets `name_suggestion`, a hostname-safe name such as `hp-brother-printer` that no other row uses. Both are hints: most MACs are not in the table and get neither. Read-only users get neither, like hostnames. On the Addresses tab a reservation without a name shows "Add name", which opens the normal edit form on the name with the suggestion filled in; the form shows the guess under the name. Renaming moves no client, so no tickbox is needed.

### Guided conflict fix

For administrators each `ip_multiple_macs`, `mac_multiple_reservations` and `duplicate_hostname` conflict carries `fix` (`cmd/openmanage/ipam_fix.go`): a `cause`, `options` and the `recommended` option key (empty means "leave it"). The planner is pure and reads the merged view only. Each option is an ordinary reservation preview request (`device_id`, `op`, `section` or `target_ip`, `ip`, `name`, `from_ip`, `from_ip_prefixes`, `add_macs`) plus what to show (`action`, masked `mac_hints`, `other_ip`, `live`, `lease`), so the Section 3 workflow (preview, client-impact tickbox, apply, rollback) is unchanged and nothing is applied in bulk. The web client only words the cause and the choices.

Invariants, covered by `ipam_fix_test.go` (a pretend router: option -> request -> `planReservation` -> host list -> view again):

- An option is offered only when its preview can succeed as things stand. A test walks thousands of small networks and previews every offered option.
- The planner knows existing reservations. A reserved address with another device on it (`reserved_other`) recommends leaving it, and offers only to hand the address to the device using it now. A device reserved elsewhere is `moving`: nothing to do.
- Unreserved address with several live MACs: private-only is nothing to do; one real MAC plus private ones reserves it for the real one; one maker reserves it for both; different makers lets the user pick, the lease holder first. A MAC whose three-byte prefix is shared with another claimant is not offered alone, because `from_ip_prefixes` could not single it out.
- Two entries for one address, or one MAC in two entries: remove one entry. The option names the target by section id; when the snapshot shows a hand-made LuCI entry without a usable section id, it names the target address plus the entry's MAC (and name when two entries share a MAC), so `target_mac`/`target_name` can pick one of several entries on the same address. An entry that also lists another MAC is never offered for removal, and two identical entries resolve as one change. Undo restores both.
- Same name on two addresses: `name_moving` (the reserved device still holds its old lease) is nothing to do; `name_other_mac` (the reserved name shows up with a new MAC) recommends `merge`, an edit with `add_macs` that keeps the old MAC and adds the new one, so the device moves back on renew; otherwise any one address can be given its own name (`rename`; the user types it).

### Check my addresses (one queue, P1)

`GET /api/ipam/queue` (every role) merges the three lists below into one ordered list the Overview shows as one "Check my addresses" card with a count and a "Start checking" button. Order, worst first: conflicts of severity problem, conflicts of severity warning, the DHCP check cards of each DHCP host (in their own order), then pool advice. Left out: notes (nothing to fix), pools that already fit, pools with no proposal, and a DHCP card about an address that already has a conflict item (one problem shows once; the conflict item carries the guided fix). Read-only users get conflicts and pool advice only; DHCP cards and the conflict fix are administrator only, as on the old endpoints. The server builds it from the store (`ipam_queue.go`); no device is contacted and nothing is written. The old endpoints stay. The stale-device window is the default 60 days (the old "not seen for N days" box is gone from the Overview). Skip and Later are saved per user for admins and operators (P3, 2026-11-24): Skip hides one item until "Show again"; Later hides it for seven days, then it returns. Read-only users can still Skip or Later to move through the queue for that visit, but nothing is saved for them. Choices live in `ipam_queue_dismissals` (migration 099), record a `dismissal` user fact, and change nothing on a device. The response carries the caller's hidden items in `skipped`. Two identical host sections get separate item ids from their whole fix set, and a conflict id carries its address set (and a keyed MAC digest for a duplicate-MAC pair), so a Skip hides only the card the person saw.

### Check my DHCP (guided cleanup)

`GET /api/devices/{id}/dhcp-check?stale_days=N` (administrators; N is 0 = off, or 7 to 730, default 60) reviews one DHCP host's saved reservations and returns cards, one per problem, with plain-word text and recommended fixes. Read-only. The page shows one card at a time; a fix is a normal reservation preview (by UCI `section`, MACs kept), then Apply with the 60 second rollback, client-impact and duplicate-name opt-ins. Skip and Later change nothing; there is no apply-all. Cards carry the section and IP. A fix for a hand-made (LuCI) entry, whose section id is only a position (`@host[n]`) and is refused by the preview, carries `target_ip`, `target_mac` and `target_name` instead (the endpoint is administrators only).

Checks, in order: same IP reserved twice; same device reserved twice; address outside every network of the device; no name (suggests the lease hostname when it is a plain unused name); same name twice (suggests `name-<last octet>`); device tagged with a role but outside the role range (suggests a free address in the range); reservation inside the DHCP pool (suggests a free address outside it); device not seen for N days (suggests removal). Suggested addresses never repeat within one check.

Not-seen data: table `ipam_mac_seen` (migration 060) keeps a keyed hash of each MAC and its last-seen time, updated by the client poll from every device's lease and neighbour tables. No MAC is stored. A device with no record counts as stale only when tracking began at least N days ago; a device live right now is never stale. Rollback: drop the table; only the stale suggestion is lost.

### DHCP pool suggestion

`GET /api/ipam/pool-suggestions` (every role, read-only) proposes one contiguous pool per router network from the saved snapshot and last client poll. Kept out of the pool: reservations, managed devices, notes, fixed-address guesses, the router and address-plan role ranges. Size = live leases (those without a reservation) + headroom (the larger of 16 and the lease count), rounded up to 10, never under 16. The block starts at offset 100 or above when the network is large enough (smaller networks: a third of the way in), preferring starts on a multiple of 10, so the low addresses stay free for fixed devices. Status `ok` (current pool already clear of fixed addresses, holds every lease and has 16 spare) shows "looks fine"; `none` gives a reason. Conflicts (fixed addresses or role ranges inside the current pool) are listed in plain words; "Why?" shows the numbers.

Applying uses the normal reservation workflow: `POST /api/devices/{id}/dhcp-reservations/preview` with `op: "pool"`, `interface`, `pool_start`, `pool_limit` (offsets from the network address), then the usual apply (60 second rollback, read-back, backup). The live router is re-read at preview: unusual pools (ignored, `netmask` option, several sections), a pool under 16, one off the network or covering the router address are refused. The router address is checked again at apply, so a LAN re-addressed within the same subnet cannot end up inside the pool. A live lease outside the new pool, or no live data, needs the client-impact tickbox. A fixed address inside the new pool is only a warning. Undo: a manually applied pool change appears in "Recent reservation changes" with an Undo button (`POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo`, same 24 h window and rules as a reservation undo). It writes the stored old `start` and `limit` back through the same preview, client-impact tickbox, 60 second rollback and read-back. It is refused when the live pool is no longer the one that change wrote (hand edit or a later pool change). Pool changes made by the automatic rule keep their own Undo.

### Non-goals in this phase

No automatic change outside the opt-in rules above (I3b fixed-address conflicts, I5 Auto for a current address already inside its range, and stale-reservation removal) or the plan's review step, no IPv6, no WAN addresses, no DHCP-server logic in OpenManage.

## Addresses v2 (IPAM and DHCP): design

Status: design, 2026-11-14. No code yet. Extends [ipam.md](#addresses-ipam-phases-i1-i2-i2b-i3-i3b-i4-i5) (I1-I5, Check my DHCP, pool suggestion, stale rule, Fix cards: all built). Plan: plan.md pillar 3.

### Goal

Give a home or prosumer user what a professional IPAM/DHCP tool gives, without making the page harder. The router (dnsmasq) still serves DHCP and DNS; OpenManage watches, explains and writes through the existing Section 3 workflow.

### UX rules (his rule 2026-11-14: "must not scare casual users")

1. **Plain first.** Every feature opens with one sentence: what it does, in everyday words ("Give this device the same address every time"). No acronym without a one-line hint (DHCP, OUI, PTR, ARP).
2. **One card at a time.** Recommended choice pre-filled, Fix / Skip / Later. No bulk apply.
3. **Warn before change, in outcome words.** Every write preview says what the user will notice ("Your TV may lose connection for a few seconds"), who is affected (names, not MACs), and that it can be undone. Disruptive changes use the existing unticked opt-in box; a red warning only when a device can lose its connection or address.
4. **Hidden until useful.** Advanced items (DHCP options, per-device DNS, IPv6, scans) sit behind "More options" and are hidden in Simple mode (G8). Simple mode never removes a feature.
5. **Read-only by default.** New checks only read. Every new writer is user-started, or an opt-in rule that is off by default, rate limited, audited, undoable (same pattern as I3b).

### What pro tools do, and where we stand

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

### Part 0: improve what we have (before new features)

Found by reading docs/dev/design/addresses.md and the code, 2026-11-14. Not duplicated: reservation fixes, Fix cards, MAC display, naming no-name reservations (other thread).

| # | Today | Problem for a casual user | Improve | Size |
| --- | --- | --- | --- | --- |
| P1 | Problems shown in three places: conflict list, "Check my DHCP" cards, pool suggestion (plus attention feed) | Which one do I press? Same issue can show twice | **Built (2026-11-24):** One "Check my addresses" queue: conflicts, DHCP check, pool advice in one card-at-a-time flow, ordered by harm. Overview shows one count + one button. Old endpoints stay | M |
| P2 | **Built** 2026-11-24: last poll stored (M5) and loaded at startup; Overview shows "last check from HH:MM" while stale | | | |
| P3 | Skip / Later in Check my DHCP not saved | Same card comes back every time | **Built (2026-11-24):** Skip (forever) and Later (7 days) are stored per user in `ipam_queue_dismissals` for admins and operators; "Show skipped" lists them with Show again. Read-only users advance for the visit without saving. Restart keeps saved choices. | S |
| P4 | Manual pool change has no undo (**built**, lab proof pending) | Only fix is retyping old numbers | Undo button in Recent changes, same as reservations (stored old start/limit, stale check) | S |
| P5 | Automatic tab: three rules, each with its own words, settings and log | Hard to know what runs by itself | **Built (2026-11-24):** One "Let OpenManage tidy addresses" card with three plain tickboxes per router (protect fixed addresses, reserve devices in range, remove unused reservations after N days), what each does and never does, and one shared log with Undo. The old detailed rule settings stay under "More options". No behaviour change. | S-M |
| P6 | Five tabs for everyone | Too much for a newbie | **Built (2026-11-24):** Simple mode shows Overview and Addresses in the tab row; Reservations, Address plan and Automatic sit under "More". Deep links still work and nothing is removed. | S |
| P7 | Change preview lists reasons by address only | "192.168.1.57 may move" means nothing | **Built (2026-11-24):** For admins the reservation preview names the device and says what may stop working; other roles keep the address-only sentence. Reasons still never include a MAC. | S |
| P8 | Fixed-address guess is passive and silent about doubt | A quiet device is missed or a sleeping phone looks fixed | **Built (2026-11-24):** The row says "Probably fixed" with a one-line why (no lease or reservation, a sleeping phone can look the same). No action is taken from the guess. | S |
| P9 | Real-router check never done for I3, I3b, I5 Auto, stale rule | Writers are proven only on fake routers | Run on lab router first (tests/ax23-full-run-plan.md style), then main router with him at desk. Do before any new writer (A2, B3, C2) | M (test) |
| P10 | Duplicate identical host sections share one item (Codex P2 left) | Fix applies to one, other remains | **Built (2026-11-24):** DHCP check cards are keyed by their whole sorted fix set (the UCI section id, or target address for an anonymous entry), so two identical sections and cards with overlapping fixes stay separate, and a Skip applies to the one the person saw. | S |

Order: P9 (safety first) → P2 → P1 → P3 → P5 → P6 → P7 → P4 → P8 → P10. Built 2026-11-24: P1, P2, P3, P4, P5, P6, P7, P8 and P10 (P3-P8 and P10 together in one PR). P9 remains a lab check.

### Slices (priority order; one PR each)

#### A. High value, low risk

**A1. New device on my network** (S, read-only). Attention card when a MAC hash is first seen in `ipam_mac_seen`, with name, vendor guess, network, AP/port where known. Actions: "It's mine" (give it a name, optional reservation via I3 form), "I don't know it" (shows how to block it on Wi-Fi, no auto block). Per-user dismiss. Off for the first 7 days after tracking starts (everything is new). Optional chat notify through existing destinations (opt-in). Random private MACs: say so plainly ("this phone hides its real address; it may show as new again").
*Done when:* a test MAC appears once as a card, never again after "It's mine".

**A2. One name everywhere** (M, writes reservations). Today a device can have a Map label, a lease hostname and a reservation name that differ. Card per device: "Call it `living-room-tv` everywhere?" sets the reservation `name` (dnsmasq then answers `living-room-tv.<domain>`). Read-only check: does the name resolve to the right address through the user's DNS (existing rDNS resolver)? If AdGuard does not forward local names to the router, show a plain explainer card with the exact AdGuard setting, no AdGuard write (non-goal stays). Warning text: "Renaming does not change the address; apps that use the old name may need updating."
*Done when:* rename via I3, resolver check green on lab.

**A3. "Is it really free?" probe** (S, read-only device op). Before an add/edit reservation apply and in the free-address finder, run a typed read-only op on the DHCP host: `arping -D -c 2 -I <bridge> <ip>` when present (BusyBox may not include it; check first), else `ping -c 1 -W 1` plus a neighbour-table read. Answer in words: "Nobody answered at this address" or "Something answered at this address: pick another". Typed op, no shell input from the user.
*Done when:* lab test with a live and a free address.

**A4. Address history** (M, new table). Per address and per device: "who had this address, when" from poll changes (store IP, MAC hash, name at the time, first/last seen; retention 90 days, setting). Shown in the Addresses row expand and on the client page. Answers "what was 192.168.1.57 yesterday?" Privacy: MAC as keyed hash, same as `ipam_mac_seen`.
*Done when:* history survives restart, pruned at retention.

**A5. Pool usage over time** (S). Hourly peak lease count per pool (tiny table), sparkline on the Overview subnet card, and the existing "pool nearly full" card gains "it has been above 90% for 3 days; make the pool bigger?" leading to the pool suggestion.

#### B. Prosumer, behind "More options"

**B1. Find quiet devices** (M, user-started scan). Button "Look for devices that are not talking": a typed op on the router pings/arpings each free address of one subnet (max /24, rate limited, 1 per 10 min), then reads the neighbour table. Finds fixed-address devices the passive I2b heuristic misses. Plain warning: "Takes about a minute; some devices may log a ping." Never scheduled by default.

**B2. Second DHCP server warning** (M, research first). A stray router or ISP box handing out addresses breaks a home network. Typed op on one AP or the router sends one DHCP discover on the LAN bridge and lists every server that offers. BusyBox `udhcpc` has no discover-only mode (`-s /bin/true` still completes the lease and takes an address), so the spike must pick a method that stops at the offer, or uses a throwaway client id and releases at once. More than the known DHCP host = problem card "Another device is handing out addresses: <IP, vendor>. Unplug it or turn its DHCP off." Spike first on the lab: confirm no lease is left behind and the bridge is not disturbed. Never blocks anything.

**B3. Per-device settings** (M, writes host section options). In the reservation form under "More options": lease time (`leasetime`, e.g. `infinite`), different DNS server for this device (dnsmasq tag + `dhcp_option 6`, e.g. bypass AdGuard for a work laptop), hide from local DNS (`dns '0'`). Each option has a one-line "what this does" and the preview shows the effective result. Validation shared with W2 (only options 3, 6, 15, 42 at first).

**B4. Wake this device** (S). "Wake up" button on a reserved/known wired device: typed op `etherwake -i <bridge> <mac>` on the router (package check first; offer install via existing package flow). Plain note: "Works only if the device has Wake-on-LAN turned on."

**B5. Better device type guess** (S-M). Bundle the full IEEE OUI list (offline file, refreshed per release; no network call, no CDN) plus DHCP vendor class (option 60) if dnsmasq exposes it. Used by role suggestions, A1 cards and icons. No fingerprint database download.

#### C. Later / only when he asks

**C1. Export and import** (S/M). Export CSV/JSON of reservations, notes, roles (all roles see masked MACs; admin export full MACs, audited). Import becomes a review queue: one card per row through the I3 form. No bulk apply.

**C2. Known devices only** (M, risky, per network). For IoT or camera VLANs: dnsmasq `dynamicdhcp '0'` so only reserved devices get an address. Red warning, list of live devices that would lose their address, opt-in box, 60 s rollback. Never offered on the main LAN in Simple mode.

**C3. IPv6, read-only** (M). Show odhcpd leases and IPv6 neighbours next to IPv4 rows. No IPv6 writes.

### Order

Part 0 first (P9, P2, P1 at least), then A1 → A3 → A2 → A5 → A4 → B2 spike → B3 → B1 → B4 → B5 → C (on request). A1 and A3 first: small, read-only, visible win. A2 needs the other thread's naming work merged first.

### Safety and testing (all slices)

- New device ops are typed (no free-form shell), read-only unless the slice says otherwise, and use the one-change-per-device lock when they write.
- Writes go through Section 3: preview, backup, `uci apply` 60 s rollback, read-back, undo, audit.
- Unit tests with fake router; lab run for every device op (docs/dev/development.md); real router only after lab, with him at his desk.
- UI follows docs/dev/ui.md and the ui-build-standard skill; screenshots 1440/390, light and dark.

### Decisions (him, 2026-11-14)

1. A1 chat notify for new devices: opt-in.
2. A4 history retention: 90 days.
3. B2: spike on the lab router before building.

## Design notes: 3. IPAM: I5 address plan

The user defines ranges by role (for example infrastructure .1-.20, servers .21-.50, IoT .100-.150, DHCP pool .200-.250) and tags devices with a role (OpenManage may suggest one from hostname and vendor). For each new or untagged device it proposes the next free address in its range as a reservation. Modes: **Ask** (default, user accepts each) and **Auto** (opt-in per router; reserve the client's current address when it is already inside its role range, notify, undo). Auto never moves a connected device: a proposal that would change its address always waits for the Ask review. It never re-addresses a connected device; moving an existing device needs the per-change opt-in.

I2 conflict types: one IP for two MACs, two reservations for one MAC, reservation inside the pool, unrecorded live client, duplicate names, address outside every subnet. I3b only adds a reservation for a fixed-IP device (default) or moves a pool edge, never while a live lease holds the address.

## What is built

I1 subnets and address list; I2/I2b conflicts; I3 reservations via Section 3 workflow; I3b opt-in conflict rule; I4 labels and notes; I5 Ask and Auto modes, role suggestion by hostname and vendor table; "Check my DHCP" guided cleanup; DHCP pool suggestion from current allocations; opt-in stale-reservation auto-remove with undo; guided "Fix…" card per address conflict (plain cause, recommended choice pre-filled, then the normal reservation preview). The fix is planned on the server from the merged view and knows existing reservations, so it only offers changes whose preview can succeed (logic tests walk option -> preview -> result); covers several MACs on one address, a reserved address used by another device, two entries for one address or MAC, and one name on two addresses (add the new MAC to the reservation, or give one address its own name). The reservation form shows the full MAC to administrators. A reservation without a name shows "Add name" with a device guess and a suggested name from the MAC's maker. Conflicts list ignores polls older than 30 min; notes collapsed; recent reservation changes show the reserved device and the router. Addresses page split into five tabs: Overview, Addresses, Reservations, Address plan, Automatic (`/addresses?tab=`, #353). Overview has one "Check my addresses" queue (P1, `GET /api/ipam/queue`).
