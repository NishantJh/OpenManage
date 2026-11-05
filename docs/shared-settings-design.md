# Shared settings and fleet preview: design (pillar 7)

Plan Section 14 (central settings). Design only; no code in this change. Status: draft for Nishant's review.

## Goal

Set a value once and have every device that should follow it show a preview, then apply safely. Replaces "open each device and type it again".

## Model

A **profile entry** is one curated setting key (from `settings_schema.go`) with a value and a scope: `all`, `role` (router or AP) or `device`. The narrowest scope wins. Table `shared_settings(key, scope_kind, scope_ref, value, updated_by, updated_at)`, unique on `(key, scope_kind, scope_ref)`. Additive migration; dropping the table loses only the profile, never device state.

Only keys already in the curated schema are allowed. No raw UCI, no secrets, no Wi-Fi passphrases (those wait for Section 9 secret writes).

## Slices

| Slice | Content | Device test |
|---|---|---|
| S1 | Safe keys only: `system.timezone`, `system.zonename`, `system.ntp.enabled`, `system.ntp.server`, `dhcp.dnsmasq.domain`. Store profile, resolve per device, fleet preview, apply. | AX23 Saturday |
| S2 | Drift column, Adopt (device value becomes profile) and Revert (apply again). | none |
| S3 | Wi-Fi keys (country, channel width, 802.11w). R1 roaming profile moves onto this path. Needs the disruption tickbox. | AX23 |
| S4 | Secret keys via Section 9. | lab plus AX23 |

S1 is the next build. Management and disruptive keys (SSH, LAN, DHCP pool, firewall) stay per-device until a later decision.

## Fleet preview (S1)

1. `POST /api/shared-settings/preview`: resolves every enrolled device, reads its live `uci export` over verified SSH (bounded concurrency, same budget as the roaming preview, membership from live config, never snapshots), and builds one ordinary settings-batch preview per device via the existing batch code.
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
