# Shared settings and fleet preview: design (pillar 7)

Plan Section 14 (central settings). Status: approved 2026-11-05. S1 built 2026-11-05 (run table `shared_settings_runs`, entries reuse the roaming entry shape with an `items` list; one active apply at a time; undo only for the newest run still in effect). S2 built 2026-11-10: read-only drift from each device's latest snapshot, Adopt writes a device-scoped profile entry, Revert starts a preview limited to one device through the normal apply path. S3 built 2026-11-10: 802.11w, country code, channel width and roaming helpers keyed by SSID plus band, mapped to each device's own wifi-iface or radio sections, with a reconnect acknowledgement at apply. The dedicated R1 panel remains for package-aware previews and its run history. The fleet preview can also be limited to a chosen device set.

## Goal

Set a value once and have every device that should follow it show a preview, then apply safely. Replaces "open each device and type it again".

## Model

A **profile entry** is one curated setting key (from `settings_schema.go`) with a value and a scope: `all`, `role` (router or AP) or `device`. The narrowest scope wins. Table `shared_settings(key, scope_kind, scope_ref, value, updated_by, updated_at)`, `scope_ref` is NOT NULL: empty string for `all`, `router`/`ap` for role, device id for device. Unique on `(key, scope_kind, scope_ref)`, so a global key has exactly one row. Additive migration; dropping the table loses only the profile, never device state.

Only keys already in the curated schema are allowed. No raw UCI, no secrets, no Wi-Fi passphrases (those wait for Section 9 secret writes).

## Slices

| Slice | Content | Device test |
|---|---|---|
| S1 | Safe keys only: `system.timezone`, `system.zonename`, `system.ntp.enabled`, `system.ntp.server`, `dhcp.dnsmasq.domain`. Store profile, resolve per device, fleet preview, apply. | AX23 Saturday |
| S2 | Drift column, Adopt (device value becomes profile) and Revert (apply again). | none |
| S3 | Wi-Fi keys (country, channel width, 802.11w). Wi-Fi entries are keyed by stable network identity (SSID plus band), not by UCI section name; each device maps that to its own section at render time, as R1 does today. R1 roaming profile moves onto this path. Needs the disruption tickbox. | AX23 |
| S4 | Secret keys via Section 9. | lab plus AX23 |

S1 is the next build. Management and disruptive keys (SSH, LAN, DHCP pool, firewall) stay per-device until a later decision.

## Fleet preview (S1)

1. `POST /api/shared-settings/preview`: resolves every enrolled device, reads its live `uci export` over verified SSH (bounded concurrency, same budget as the roaming preview, membership from live config, never snapshots), and builds one ordinary settings-batch preview per device via the existing batch code.
Before building a batch, resolved keys whose value already matches the live device are dropped and reported as `unchanged` (the batch code rejects a request containing a no-op). A device with nothing left is `unchanged` as a whole. `dhcp.dnsmasq.domain` is offered only on devices detected as running dnsmasq DNS/DHCP (plan plan-details.md Section 7); others are `skipped` with a reason. Until that detection exists, S1 ships without this key.
2. Result per device: `ready` (with before/after), `unchanged`, `skipped` (key not present, device unsupported, with reason) or `unreadable`. Header: "3 devices change, 1 already matches".
3. Previews expire after 10 minutes like single-device batches.

## Apply

Reuse the roaming-run engine: one run row, one device at a time, existing batch apply (rpcd session, staged UCI, 60 s device-side rollback, read-back, confirm, audit). First failure or rollback stops the run; later devices are marked not changed. Interrupted runs are marked failed after the same timeout. A device changed after the preview fails its own stale check; nothing is overwritten.

Order: APs first, router last, so a router mistake never strands the APs that were already changed. S1 keys do not touch Wi-Fi, so no clients are disconnected and no tickbox is needed. SSIDs and passwords are never touched.

## Undo

Same as roaming undo: a separate `undo` run restores backed-up values and removes options that were absent. One active run at a time (partial unique index).

## API (S1)

`GET/PUT/DELETE /api/shared-settings` (admin; list, set, remove an entry), `POST /api/shared-settings/preview`, `POST /api/shared-settings/runs/{id}/apply`, `POST .../undo`, `GET /api/shared-settings/runs`. All admin, all audited, errors sanitised.

## UI

Configuration page, new "Fleet settings" panel: table of keys with value and scope, role override chips, "Preview" button, per-device result list, one Apply. Plain labels, `?` help, no new dependency.

## Decisions for Nishant

1. Start with S1 safe keys only? (recommended: yes)
2. Apply order APs then router? (recommended: yes)
3. Keep management keys per-device only for now? (recommended: yes)

## Test plan

Go unit tests for scope resolution and preview building; Postgres test for the run lifecycle; lab script step in `openwrt-lab-test.sh` (timezone and NTP on a lab device); AX23 on Saturday 2026-11-07: set timezone fleet-wide, confirm rollback arms and Keep works, clients stay connected.
