# HTTP API

All routes are under `/api`. Every route except `GET /api/healthz` and `POST /api/auth/login` needs a signed-in session. Login sets an HttpOnly session cookie that expires after 12 hours, and state-changing requests need the CSRF token. Roles are admin, operator and read-only. Routes marked "Admin" are administrator-only; for the rest, each handler checks which roles it allows. Any other request with an expired or missing session returns `401`; the web UI then returns to the sign-in screen with a session-expired message instead of showing the raw error.

## Health and sessions

- `GET /api/healthz` — application and database health.
- `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me` — sign in, sign out, and read the signed-in user. Login attempts are rate-limited.
- `POST /api/auth/password` — changes the caller's own password (JSON `current_password`, `new_password`, 12–72 bytes). Other sessions of that user are signed out; wrong current passwords count towards the login rate limit.
- `GET /api/audit` — the latest 100 audit events. Admin.

## Users

- `GET /api/users`, `POST /api/users` — list users; create one from JSON `username`, `role` (`admin`, `operator`, `readonly`) and `password`. Admin.
- `PATCH /api/users/{id}` — changes `role` and/or `disabled`. Either change signs the user out. The last active administrator cannot be demoted or disabled. Users are disabled rather than deleted so the audit trail keeps its names. Admin.
- `POST /api/users/{id}/password` — sets a user's password and signs them out. Admin.

## Devices and inventory

- `GET /api/devices` - lists up to 500 inventory records. Each record includes `enrollable` (true when the address is a private IP literal that SSH enrollment accepts), `config_drift` (true while the device has configuration drift no administrator has acknowledged) and `wifi_absent` (true when an administrator acknowledged that the device has no Wi-Fi radios).
- `POST /api/devices` — adds a record with JSON fields `name`, `address`, `model`, `firmware`. The address is inventory metadata until enrollment is completed.
- `GET /api/devices/{id}`, `DELETE /api/devices/{id}` — read or delete one record. Create and delete are recorded in the audit trail.
- `PATCH /api/devices/{id}` - sets the device's role. This only changes how OpenManage names Wi-Fi clients; nothing is written to the device. Admin or operator.
- `PUT /api/devices/{id}/wifi-absent` - body `{"absent": true|false}`. Records that the device deliberately has no Wi-Fi radios, so the roaming check and Wi-Fi poll warnings skip it; `false` shows them again. Audited (`device.wifi_absent`). Admin.

## Enrollment and the Add device wizard

- `POST /api/devices/{id}/enroll` — verifies a pinned SSH host key and public-key login, then stores the management private key encrypted at rest. Request JSON: `username`, `private_key`, and `expected_fingerprint` (the `SHA256:...` fingerprint must be verified independently). Errors include a stable `code`: `encryption_key_missing`, `encryption_key_invalid`, `invalid_request`, `device_not_found`, `address_not_private`, `invalid_private_key`, `device_unreachable`, `host_key_mismatch`, `ssh_auth_failed`, `key_not_verified`, `server_error`. Enrollment accepts private IP literals on TCP/22 only (no DNS names, public or link-local addresses). Re-enrollment replaces the stored credential only after the new key authenticates; it does not change `authorized_keys` on the device.
- `POST /api/device-bootstrap/probe` — reads a device's SSH host-key fingerprint for the wizard.
- `POST /api/device-bootstrap` — takes `name`, `address`, `role`, `username`, `password` and `expected_fingerprint` (or `device_id` to set up an inventory device that has no key yet). It signs in once with the password, installs a generated key, verifies key login and stores the device. The password is never stored, logged or audited. This is the only path that installs a key on a device.
- `POST /api/devices/{id}/radius-secret` — generates or rotates an AP's RADIUS shared secret, shown once. `DELETE` on the same path removes it. Admin.

## Health and monitoring

- `POST /api/devices/{id}/health-check` — runs a fixed set of read-only diagnostics for an enrolled device.
- `GET /api/monitoring/settings` — reads the persistent monitoring settings.
- `PUT /api/monitoring/settings` — enables or disables monitoring and sets an interval from 60 to 3600 seconds. Optional `snapshots_enabled` and `snapshot_interval_seconds` (900 to 86400) turn on scheduled configuration snapshots, independently of health monitoring. `backups_enabled`, `backup_interval_seconds` (one to 30 days) and `backup_retention` control scheduled device backups. `client_tracking_enabled` and `client_poll_interval_seconds` (60 to 600) control Wi-Fi client tracking. `roam_history_days` (1 to 365, default 30) is how long roam (association) events are kept. Omitted fields keep their current values. Admin.
- `GET /api/monitoring/history?limit=50` — recent persisted monitoring outcomes (limit 1–100). Monitoring history is kept for 30 days.

## Configuration snapshots and drift

- `POST /api/devices/{id}/config-snapshots` — reads the device's `uci export` and stores it encrypted at rest. Returns `first`, `changed` (drift since the previous snapshot) and `change_count`. An unchanged configuration only refreshes `last_verified_at`. The last 100 snapshots per device are kept. Admin.
- `GET /api/devices/{id}/config-snapshots` — lists snapshot metadata, newest first. Admin.
- `GET /api/devices/{id}/config-snapshots/{snapshot}/changes` — lists UCI paths added, removed or changed since the previous snapshot. Values of secret-looking options (keys, passwords, secrets, tokens) are redacted, and the raw configuration is never returned. Admin.
- `POST /api/devices/{id}/config-snapshots/{snapshot}/acknowledge` - marks drift up to and including this snapshot as reviewed, so the device no longer reports `config_drift`. Admin. The UI shows the exact `PATH`/`BEFORE`/`AFTER` changes and offers **Accept changes** (this endpoint), **Restore a backup** (whole-configuration rollback) and **Edit settings**.

## Per-device settings

- `GET /api/config-schema` — returns the LuCI-like settings menu and curated field metadata used by the device settings view. The `editable` flag is true only for administrators and fields allowed by the current controlled-change policy. Any signed-in role.
- `GET /api/devices/{id}/settings` — reads the live UCI export from an enrolled device over its pinned SSH connection and returns package/section/option data. Values of secret-looking options are omitted and marked `secret`; raw export text is never returned or stored by this endpoint. Each package includes a keyed HMAC `version` token for stale-view detection. `fields` lists the per-device Wi-Fi fields found on this device (radio channel and HT mode for each `wifi-device`; SSID, encryption and enabled state for each access-point `wifi-iface`, named or anonymous), each with a `group` naming its section; passphrases are never listed. Admin. The request contacts the selected device but makes no configuration changes.

## Shared settings and fleet previews

Admin only; every change is audited and uses the normal preview, per-device backup/rollback and undo. Design: [shared-settings-design.md](shared-settings-design.md) and [settings-design.md](settings-design.md).

- `GET /api/shared-settings` — the profile (`entries`: `key`, `scope_kind` (`all`, `role` or `device`), `scope_ref`, `value`) and the keys that may be shared (`keys`).
- `GET /api/shared-settings/wifi` — the Wi-Fi networks that can carry shared keys, plus the shared entries.
- `PUT /api/shared-settings` — set or replace one entry: `key`, `scope_kind`, `scope_ref`, `value`. 400 for an unknown key or invalid value; 200 with `{"ok":true}`. `DELETE` on the same path removes one entry (`key`, `scope_kind`, `scope_ref`); 200 with `{"ok":true}`.
- `POST /api/shared-settings/adopt` — `device_id`, `key`: copy the device's current value into a device-scoped entry. 200 with `{"ok":true}`.
- `GET /api/shared-settings/drift` — per-device drift against the profile from the latest snapshot (`devices`: `device_id`, `name`, `status`, `items`, `reason`).
- `POST /api/shared-settings/preview` — `device_id` for one device or `device_ids` for a chosen set; reads the live devices and creates one ordinary settings-batch preview per device. 202 with a run; poll the runs list. 400 when the profile is empty.
- `GET /api/shared-settings/runs` — recent preview, apply and undo runs, newest first, with per-device entries, warnings and `can_undo` / `undo_blocked_reason`.
- `POST /api/shared-settings/runs/{run}/apply` — body `{"acknowledge_disruption":true}` where needed; access points first, router last, one device at a time, stops at the first failure. 202; poll the runs list.
- `POST /api/shared-settings/runs/{run}/undo` — restores the saved option values (deleting options that were absent) in a new undo run; 409 when the run is not undoable or a newer run is active. 202; poll the runs list.

## Wi-Fi roaming check

- `GET/PUT/DELETE /api/shared-wifi` manages fleet-shared Wi-Fi networks (SSID, band, encryption, sealed passphrase, scope). The passphrase is never returned; the sealed copy belongs to the SSID+band, so a scoped entry either reuses it (blank passphrase) or must match it. `POST /api/shared-wifi/preview` starts a background read and returns `202` with a `previewing` run; the run becomes `previewed` with one per-device passphrase change for every device carrying the network, or `failed` with a sanitized reason. `POST /api/shared-wifi/runs/{run}/apply` applies them APs first with the disconnect acknowledgement. `GET /api/shared-wifi/drift` compares keyed passphrase fingerprints. Admin only; audits `shared_settings.wifi_network.*` carry no passphrase.
- `POST /api/devices/{id}/wifi-secret` previews a Wi-Fi passphrase change for one AP network. Body: `section`, optional `passphrase` (blank generates one). Reads the live configuration, seals the new and old values at rest, and returns the change plus a generated passphrase once when one was generated (`Cache-Control: no-store`). Admin only; audited without the passphrase.
- `POST /api/devices/{id}/wifi-secret/{change}/apply` starts the change after the stale check, baseline snapshot, staged UCI write, 60 second rollback, fresh-connection read-back and confirm. Body must include `acknowledge_disconnect: true`. Both sealed values are wiped when the change ends. Admin only.
- `GET /api/devices/{id}/wifi-secret` lists up to 50 passphrase changes without secrets. Admin only.
- `POST /api/devices/{id}/template/preview` reads a source device's live setup on demand and returns a plan of curated system, DHCP/DNS, interface (never addresses), radio and Wi-Fi differences for this target, plus skipped items and warnings. No secret enters the plan. Admin only.
- `POST /api/devices/{id}/template` applies the selected plan item keys: a pinned encrypted backup of the target first, then one ordinary settings batch, then each selected Wi-Fi passphrase through the sealed S4 path. Body must include `acknowledge_disruption: true`. Admin only; audit events carry counts, IDs and status only.
- `GET /api/devices/{id}/template/runs` lists the last 20 copy runs for a target with per-item results and the pinned backup ID. Admin only.
- `GET /api/devices/{id}/guest-wifi` lists the guest access points in the device's latest snapshot: networks whose UCI network name starts with `guest`. It never returns a passphrase. Admin or operator.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg` returns a join-Wi-Fi QR code as SVG, with `Cache-Control: no-store`. Each fetch is audited without the passphrase, and nothing is served if the audit write fails. Admin or operator. See [guest-wifi-qr.md](guest-wifi-qr.md).
- `POST /api/devices/{id}/guest-wifi/{section}/send` sends the guest QR as a PNG to a Telegram or Discord destination. Body: `destination_id`, `confirm_passphrase_leaves_network` (must be `true`), `include_passphrase_text` (optional, default false). Admin or operator; 10 sends per user per hour (429). Errors are fixed strings (502 for chat-service failures). Audited as `guest_wifi.qr_sent`, including failed attempts. See [guest-wifi-qr.md](guest-wifi-qr.md).
- Guest pass keys (E3c) are hidden unless `OPENMANAGE_GUEST_PASS_KEYS` is set (404 otherwise). `POST /api/devices/{id}/guest-pass-keys` with `section` and `lifetime` (`10m`..`6h`) adds a temporary key to the guest network's `wpa_psk_file` through the typed E3a operation and returns it once (`id`, `ssid`, `key`, `expires_at`; `Cache-Control: no-store`). The network must already use WPA2-PSK, PMF off and a key file. `GET /api/devices/{id}/guest-pass-keys` lists up to 50 keys without key material; `GET …/{key}` shows the key again while active; `DELETE …/{key}` removes it now. At most 10 live keys per device; a background job removes expired keys once a minute and retries unreachable devices. Admin or operator. Keys are sealed at rest and never logged; audits `guest_pass.create|remove|expire` carry no key. See [guest-wifi-e3-design.md](guest-wifi-e3-design.md).
- `GET /api/chat-destinations` lists destinations (id, kind, label, disabled, created_at; never credentials). Admin or operator.
- `POST /api/chat-destinations` adds one: `kind` `telegram` (`bot_token`, `chat_id`) or `discord` (`webhook_url`), plus `label`. Admin only.
- `PATCH /api/chat-destinations/{id}` changes `label`, `disabled`, `accept_commands` and/or `bot_key_text`, or replaces the credentials. `accept_commands` and `bot_key_text` are Telegram only; both default to false. Admin only.
- `DELETE /api/chat-destinations/{id}` removes one (204). Admin only.
- `POST /api/chat-destinations/telegram/find-chats` lists chats that recently messaged a Telegram bot, to help pick a chat ID. Body: `bot_token` or `destination_id`. Returns up to 20 `{chat_id, type, title}`. Admin only; 10 per user per hour (429); fixed error strings (404 no chats yet, 502 Telegram problems). Audited as `chat_destination.find_chats` (count only). See [guest-wifi-qr.md](guest-wifi-qr.md).
- `GET /api/bot-chats/{destination}` lists the allowlist for one Telegram destination: `{id, role, label, chat_id_masked, created_at}`. The chat ID is never returned in clear. Admin only.
- `POST /api/bot-chats/{destination}` adds one: `chat_id` (numeric), `role` (`qr_only` or `qr_and_create`) and `label`. At most 20 per destination. Admin only. Audited as `guest_bot.chat_add` without the chat ID.
- `DELETE /api/bot-chats/{destination}/{chat}` removes one allowlist entry by its row id (204). Admin only. Audited as `guest_bot.chat_remove`.
- `GET /api/guest-bot` returns the kill-switch status: `{killed, enabled_destinations, allowed_chats, running_pollers}`. Admin only.
- `PUT /api/guest-bot` sets the kill switch: body `{killed}`. Turning it on stops every bot poller and removes all live bot-created guest keys immediately (the response reports `expired_bot_keys`). Admin only; audited as `guest_bot.kill_switch`.
- Inbound bot (E3d): a Telegram destination with `accept_commands` on gets a long-polling goroutine. Only chat IDs on the destination's allowlist are answered, and only `/guestqr` commands: `/guestqr` returns the standing guest QR, `/guestqr <lifetime> [ssid]` creates a temporary key (10m..6h) when the chat has `qr_and_create` and the E3c flag is on. Five commands per hour per chat; over-limit commands get no reply. Replies go through the same Telegram sender as E2; the standing passphrase is never sent as text, and a temporary key is only sent as text when `bot_key_text` is on. Audited as `guest_bot.command` (chat ID, command, result, lifetime); never message text or key material. See [guest-wifi-e3-design.md](guest-wifi-e3-design.md#4-inbound-bot-e3d).
- `GET /api/ipam` is the read-only address list: subnets and DHCP pools from the DHCP hosts' snapshots, reservations, live leases and neighbours, conflicts, and fixed-IP flags. MACs are masked for everyone, and read-only users get no hostnames. Admin, operator or read-only. See [ipam.md](ipam.md).
- `PUT /api/ipam/notes/{ip}` sets the label and note of one IPv4 address (IPAM phase I4). JSON: `label` (up to 60 characters), `note` (up to 500, newlines allowed); both empty removes the entry. 400 for a non-IPv4 address, too-long text or control characters. Stored in OpenManage only, no device is contacted. Audited without the text. Both fields appear as `label` and `note` on `GET /api/ipam` rows. Admin.
- `GET /api/ipam/free?subnet=<cidr>&from=&to=` gives the first free address outside the DHCP pool. It is a hint only and nothing is reserved. Admin, operator or read-only.
- `GET /api/ipam/pool-suggestions` proposes one DHCP pool per router network from the saved snapshot and last client poll: `status` is `suggest` (with `start_offset`, `limit`, `suggested` and `impact`), `ok` (no change needed) or `none` (with `reason`), plus `current`, `conflicts`, `why`, `leases` and `fixed`. Read-only and nothing is changed. Apply it with the reservation preview using `op: "pool"`, `interface`, `pool_start` and `pool_limit`. Admin, operator or read-only. See [ipam.md](ipam.md).
- `GET /api/wifi/roaming-check` — compares the Wi-Fi setup across all enrolled devices from their latest stored configuration snapshots (no SSH, nothing changes). Networks are grouped by SSID; each group lists its radios and any issues: security mode or passphrase differing, 802.11r on for some radios only or with different mobility domains, 802.11k/v mixed, the network missing from a device or band, or turned off. Passphrases are compared by keyed digest and never returned. Client and mesh networks are skipped. Admin.
- `POST /api/wifi/roaming-check/refresh` — reads `uci export wireless` live from every enrolled device (at most three at a time, 20 second budget) and returns the same report with `live: true`, `checked_at`, `live_devices`, and `stale_devices` (`device_name`, `captured_at`, or null when there is no snapshot). It stores no snapshot or drift entry, so the saved-snapshot pages are unchanged. A device that cannot be read falls back to its latest snapshot and is listed in `stale_devices`. Admin.

## Wi-Fi roaming profile

All admin only. See [roaming-profile.md](roaming-profile.md).

- `GET /api/wifi/auto-channel` (any role) — settings, per-radio last verdict (`action` is `keep`, `waiting`, `cooldown`, `deferred`, `change` or `skip`), the last 30 changes, and `paused` (reason or empty). `PUT` (admin) — body `{enabled, allow_dfs, quiet_enabled, quiet_start, quiet_end, acknowledged_drop}`; turning it on needs `acknowledged_drop: true` (`400` code `drop_warning_required` otherwise) and records who acknowledged and when. `POST /api/wifi/auto-channel/preview` (admin) — dry run: scans every radio (briefly leaves its channel) and returns what would happen; `409` while the feature is off; writes nothing. `POST /api/wifi/auto-channel/changes/{id}/revert` (admin) — restores the previous channel through the normal rollback-confirm batch; `409` if the radio has since moved or the change was not an applied automatic one. See [auto-channel-design.md](auto-channel-design.md).
- `POST /api/wifi/roaming-profile/preview` — body `{"ssid"}`. Returns `202` with a run in the `previewing` state. In the background (bounded concurrency, 5 minute budget independent of the request) it reads the live configuration of every enrolled device over verified SSH; membership is decided from the live configuration, never from snapshots. The run becomes `previewed` (or `failed` with `detail`, or `nothing_to_do`). Each entry has `status` (`ready`, `unchanged`, `skipped` with `reason`, or `unreadable`), `variant` and exact `package` from the stored firmware inventory, optional `package_upgrade` `{from,to,unlocks}`, free flash and `/tmp`, and per-section option changes `{option,before,after}` (`before` null means absent), plus the chosen `mobility_domain` and warnings. One settings-batch preview per access point is stored in the same transaction as the finished run. Poll the runs list.
- `POST /api/wifi/roaming-profile/{run}/apply` — body `{"acknowledge_reconnect": true}` (required). Returns `202` and applies the access points one at a time in the background; `409` if the preview was used or expired, another run is in progress, or any access point was `unreadable` in the preview (preview again).
- `POST /api/wifi/roaming-profile/{run}/undo` — same body. Restores the backed-up option values (deleting options that were absent) in a new `undo` run. Returns `202` with the run in `preparing` while the access points are read; `409` if already undone, in progress, or a newer run for the SSID is active. If an access point cannot be reached the run ends `failed` before anything changes.
- `GET /api/wifi/roaming-profile/runs` — the latest 50 runs, newest first, with `undone`, `can_undo` and `undo_blocked_reason`. Poll it for progress.

Audit actions: `wifi.roaming_profile.preview`, `.apply`, `.undo` (start and finish events with run id, SSID, device ids and results; never passphrases).

## Controlled changes

- `GET /api/config-settings` — lists the settings OpenManage can change (currently `system.hostname`). Admin.
- `POST /api/devices/{id}/config-changes` — previews a change from JSON `setting` and `value`. Reads the current value and changes nothing. A preview is valid for 10 minutes. Admin.
- `POST /api/devices/{id}/config-changes/{change}/apply` — applies a preview through rpcd with `uci apply` rollback armed, verifies the new value over a fresh SSH connection, then confirms. The result's `status` is `applied`, `rolled_back` (verification failed; the old value is restored) or `failed` (nothing was applied, for example because the value changed since the preview or another apply is pending). Admin.
- `GET /api/devices/{id}/config-changes` — the last 50 changes for a device. Admin.
- `POST /api/devices/{id}/config-change-batches` — previews 1–12 curated non-secret settings across at most four UCI sections. The JSON body contains `base_versions` (the complete package-to-version map from the loaded settings response), `changes` (unique `{setting,value,unlock_existing?}` objects), and `acknowledge_disruption`. Existing SSIDs require `unlock_existing: true` for that field; this is recorded in audit metadata. List settings (NTP servers) take one entry per line, 1 to 8 entries, no blanks or duplicates, and are sent to the device as a list. Lists that can affect clients or management (DNS servers) stay read-only. The server rejects a stale page, unavailable setting, invalid value, secret/management field, or a disruptive change without explicit acknowledgement. Preview is metadata-only on the device and expires after 10 minutes.
- `POST /api/devices/{id}/config-change-batches/{change}/apply` — takes an encrypted baseline configuration snapshot, stages every UCI value in one rpcd session, applies once with the 60-second rollback armed, verifies all changed values over a fresh SSH connection, then confirms. A mismatch or reconnect/confirmation failure triggers rollback; an ambiguous outcome is not automatically retried. Admin.
- `GET /api/devices/{id}/config-change-batches` — latest 50 batch previews and outcomes, including only curated non-secret before/after values. Admin.
- `POST /api/devices/{id}/dhcp-reservations/preview` — previews adding, editing or removing one DHCP reservation (a UCI `dhcp` `host` section) on the router marked as the DHCP host (422 otherwise). JSON: `op` (`add`, `edit`, `remove`); for edit and remove one of `section` (the live section id) or `target_ip` (the reservation's current address); for add and edit `ip`, optional `name`, and either `macs` (1-4) or `from_ip` (the MAC of the one device currently seen at that address; edit without either keeps the current MACs); `acknowledge_client_impact`, `acknowledge_duplicate_name`. Reads the router, changes nothing, and answers 201 with a record: `old`/`new` (`name`, `ip`, `mac_hints`), `warnings` (for example the address is inside the DHCP pool), `client_impact` (fixed sentences naming addresses only), `status`, `expires_at`. Refusals: 409 for a duplicate address or MAC, an unknown reservation or no/ambiguous device at `from_ip`; 422 for an address outside the router's LAN subnets, or the network, broadcast or router address. When the change could move a connected device and `acknowledge_client_impact` is not true the answer is 409 with `code` `client_impact_ack_required` and the `client_impact` reasons; nothing is stored. A name another reservation already uses (case-insensitive) gets 409 with `code` `duplicate_name_ack_required` unless `acknowledge_duplicate_name` is true. Admin.
- `POST /api/dhcp-reservation-changes/{change}/apply` — applies a preview: baseline snapshot, re-read of the router (stale previews fail with nothing staged), stage in an rpcd session limited to the `dhcp` package, `uci apply` with 60-second rollback, read-back over a fresh SSH session, confirm; any mismatch rolls back. Answers 200 with the final record (`applied`, `rolled_back` or `failed` and a fixed `detail`); 409 if the preview was used or expired, a restore, firmware or package job runs, or another change is applying. Admin.
- `GET /api/devices/{id}/dhcp-reservation-changes` — the last 50 reservation changes with masked MAC hints. Admin.
- `GET /api/ipam/plan` — address plan (IPAM I5, Ask mode): `roles` (`device_id`, `device_name`, `name`, `start`, `end`, `clients`), and for admin and operator `tagged` (`ip`, masked `mac_hint`, `role`), `proposals` (`device_id`, `role`, `current_ip`, `ip`, `moves`, `reason`) and `suggestions` (`device_id`, `ip`, masked `mac_hint`, `role`; a hostname-based hint for an untagged client that names one of the router's roles). Read-only users get roles only. See [ipam.md](ipam.md).
- `PUT /api/devices/{id}/ipam-plan/roles/{name}` — body `start`, `end`. 400 on an invalid or pool-overlapping range, 409 on overlap with another role or more than 12 roles, 404 when the device is not a DHCP host. Audited. Admin. `DELETE` on the same path removes the role and its tags (204, 404 if unknown).
- `PUT /api/devices/{id}/ipam-plan/tags` — body `ip`, `role` (empty removes the tag). Resolves the live MAC at the address (409 when none or several), stores a digest only. 204. Audited. Admin.
- `GET /api/ipam/plan/auto` — address-plan Auto mode (IPAM I5) for every DHCP host (`rules`: `device_id`, `name`, `enabled`, `notify_destination_id`) and the latest 100 automatic changes (`changes`: `id`, `ip`, masked `mac_hint`, `role`, `status`, `detail`, `can_undo`), plus `daily_cap`. Admin or operator; 403 for read-only. See [ipam.md](ipam.md).
- `PUT /api/devices/{id}/ipam-plan/auto` — body `enabled`, `notify_destination_id` (null or empty for in-app only). Only on a DHCP host; 404 when unknown, 422 when the device is not the DHCP host, 409 when the chat destination is disabled, 503 without the encryption key. Auto mode only reserves a tagged client's current address when it is already inside its role range; it never moves a device. Audited (`ipam.plan.auto_set`). Admin.
- `DELETE /api/ipam/plan/auto-changes/{id}` — clears a failed or rolled-back automatic change so the rule may try that device again (409 when the change is applied or in flight). Audited (`ipam.plan.auto_forget`). Admin.
- `GET /api/ipam/auto` — the automatic conflict rule (IPAM phase I3b) of every DHCP host (`rules`: `device_id`, `name`, `enabled`, `action`, `notify_destination_id`) and the latest 100 automatic changes (`changes`: `id`, `ip`, masked `mac_hint`, `rule`, `status`, `detail`, `can_undo`, `can_rearm`), plus `daily_cap`. Admin or operator; 403 for read-only. See [ipam.md](ipam.md).
- `PUT /api/devices/{id}/ipam-auto-rule` — sets the rule for a DHCP host: `enabled` (off until saved), `action` (`reservation`, the default, or `pool_exclusion`) and optional `notify_destination_id` (a chat destination). 422 when the device is not the DHCP host, 503 without the encryption key. Audited. Admin.
- `POST /api/ipam/auto-changes/{id}/undo` — undoes an applied automatic change through the reservation workflow (removes the reservation it added, restores the pool, or re-adds a reservation the stale rule removed). Optional `acknowledge_client_impact`; 409 with `code` `client_impact_ack_required` and the reasons when needed, 409 if the change is not applied. Answers 200 with the item; a stale or failed undo leaves it `applied` with a `detail`. Admin.
- `POST /api/ipam/auto-changes/{id}/rearm` — forgets an undone, failed or rolled-back item so the rule may act on that address again (409 otherwise). Audited. Admin.
- `GET /api/ipam/stale-rules` — the opt-in stale-reservation rule of every DHCP host (`rules`: `device_id`, `name`, `enabled`, `days`, `notify_destination_id`), plus `daily_cap` and `grace_hours`. Off by default. Admin or operator; 403 for read-only. See [ipam.md](ipam.md).
- `PUT /api/devices/{id}/ipam-stale-rule` — body `enabled`, `days` (7 to 730) and optional `notify_destination_id`. 404 when unknown, 422 when the device is not the DHCP host, 409 when the chat destination is disabled, 503 without the encryption key. Audited (`ipam.stale_rule.update`). Admin.

Passphrases and other secret fields are not writable through batches because change history and audit storage are not yet encrypted for secret values. Management-access fields and raw UCI edits also remain locked. The batch columns are additive, so older app versions ignore them; downgrading does not delete preview rows, though an older UI will show batch entries without their item details and cannot apply them. Dropping the new columns during a manual schema rollback would delete batch details and previews.

The disposable OpenWrt container lab can verify UCI batching and rpcd rollback behavior, but it has no radio; it does not qualify real Wi-Fi client reconnection or physical AP behavior. Keep disruptive edits explicitly acknowledged and treat representative-device qualification as an operational prerequisite before broad rollout.

## Device backups and restore

Backups are `sysupgrade -b` archives, encrypted at rest and bound to the device. The last 5 are kept per device, and the backup taken before a firmware flash is pinned.

- `POST /api/devices/{id}/backups` — captures a backup.
- `GET /api/devices/{id}/backups`, `DELETE /api/devices/{id}/backups/{backup}` — list backups and delete one.
- `POST /api/devices/{id}/backups/{backup}/download` — returns the decrypted archive to an administrator who has just re-entered their password. It is a POST so the password is never in a URL. Admin.
- `POST /api/devices/{id}/backups/{backup}/restore` — restores an OpenManage-captured archive to the same device and board. It needs the administrator's password and the device name typed as confirmation. Lockout checks run first, and the device reboots in the background. Admin.
- `GET /api/devices/{id}/restores` — restore history.

## Firmware

- `POST /api/devices/{id}/firmware-inventory` — reads the device's release, packages, custom feeds (credentials stripped), sysupgrade keep list and free space. Nothing is written to the device.
- `GET /api/devices/{id}/firmware-inventory` — the newest stored inventory, or `null`. Any signed-in role.
- `GET /api/devices/{id}/firmware-plan?version=` — the upgrade plan for one release. Needs a stored inventory and the build server turned on. Admin or operator.
- `GET /api/firmware/releases` — every release the build server offers, newest first. Admin or operator.
- `GET /api/firmware/settings` — the build server setting. Any signed-in role. `PUT /api/firmware/settings` changes it (the public build server is the default; a self-hosted one is optional). Admin.
- `POST /api/devices/{id}/firmware-upgrades` — starts preparing an upgrade: it builds the image, checks its hash, takes and pins a backup, stages the image in `/tmp` on the device and runs `sysupgrade -T`. It returns at once and the job runs on. Nothing is flashed yet.
- `GET /api/devices/{id}/firmware-upgrades` — the newest upgrade jobs for a device. Admin or operator.
- `POST /api/devices/{id}/firmware-upgrades/{job}/cancel` — stops a job that is preparing or ready. Nothing has been flashed at either point.
- `POST /api/devices/{id}/firmware-upgrades/{job}/flash` — starts the flash of a ready job. It needs the exact device name as `confirm_name`, and `acknowledge_warnings` when the plan has warnings. It returns at once; the server never sends a second flash for the same job. Admin.
- `POST /api/devices/{id}/firmware-upgrades/{job}/acknowledge` — records that a person reviewed the outcome, which releases the pinned pre-flash backup. Admin or operator.
- `GET /api/devices/{id}/firmware-stock-diff` — compares the newest inventory with the official image for the device's release. Needs the build server turned on. Admin or operator.
- `POST /api/package-sources/{id}/check-update` — asks GitHub whether a confirmed, GitHub-release package source has a newer release and returns `up_to_date` or `newer` with the link. Downloads and registers nothing. Admin.

## Software sources and package operations

Package files are registered as sources, reviewed and confirmed before use. Installs, removals and reinstalls never happen as a side effect of a flash or of editing a package set. Each one is started by an administrator with a typed confirmation.

- `GET /api/package-sources` — registered sources. Operators see confirmed sources only. Admin or operator.
- `POST /api/package-sources` — registers a pending source from a multipart `file` or from a GitHub release link. Admin.
- `POST /api/package-sources/{id}/confirm` — confirms a pending source by repeating its SHA-256. Admin.
- `DELETE /api/package-sources/{id}` — deletes a source that no revision or install depends on. Admin.
- `GET /api/devices/{id}/package-set`, `PUT /api/devices/{id}/package-set` — read the device's desired package set and its latest revisions (any signed-in role), or save a new immutable revision (admin). Metadata only: no device is contacted.
- `POST /api/devices/{id}/package-set/revisions/{revision}/restore` — creates a new revision copied from an older one. Admin.
- `GET /api/devices/{id}/package-installs`, `POST /api/devices/{id}/package-installs` — recent installs, or install one confirmed source on the device. The request repeats the device name and acknowledges that install scripts run as root. Admin to start. Returns at once.
- `GET /api/devices/{id}/package-removals`, `POST /api/devices/{id}/package-removals` — recent removals, or remove one user-installed package. The request repeats the exact package name and device name and sets `apply_now`. Admin to start.
- `GET /api/devices/{id}/wifi-package` — read-only live preview for the full Wi-Fi package upgrade (R1b): installed wpad build, target, free flash and `/tmp`, and every check. Admin. See [wifi-package-upgrade.md](wifi-package-upgrade.md).
- `GET /api/devices/{id}/wifi-package-upgrades`, `POST /api/devices/{id}/wifi-package-upgrades` — recent upgrades, or start one. The request repeats the device name and sets `apply_now` and `acknowledge_wifi_restart`. Admin to start. `POST .../{upgrade_id}/cancel` works only before the swap starts.
- `GET /api/devices/{id}/package-reinstalls` — packages the device lacks that have a confirmed source fitting the device. Admin or operator.
- `GET /api/devices/{id}/package-reinstall-batches`, `POST /api/devices/{id}/package-reinstall-batches` — the last five batches, or start one for the listed sources (`source_ids`, `confirm_name`, `acknowledge_scripts`). The server recomputes the list and refuses (409) if it differs. Admin to start.

## Staged firmware rollout

Campaigns are metadata until an administrator starts them. Each device still needs its own flash confirmation. See [firmware-upgrades.md](firmware-upgrades.md#step-6--staged-firmware-rollout).

- `GET /api/firmware/hardware-qualifications` — qualification records. Any signed-in role.
- `POST /api/firmware/hardware-qualifications` — records physical-hardware evidence for one board, model and release pair. A record qualifies for 365 days. VM or container results are kept for reference and never qualify. Admin.
- `GET /api/firmware/rollouts`, `GET /api/firmware/rollouts/{rollout}` — campaigns and their members. Admin or operator.
- `GET /api/firmware/rollouts/{rollout}/qualification-status` — whether each hardware and release group has a current qualification. Any signed-in role.
- `POST /api/firmware/rollouts` — creates a metadata-only draft with one canary and ordered batches. Admin.
- `POST /api/firmware/rollouts/{rollout}/preview` — computes and stores each member's plan with a digest. Admin.
- `POST /api/firmware/rollouts/{rollout}/start` — starts a previewed campaign once the qualification gate and plan checks pass. Admin.
- `POST /api/firmware/rollouts/{rollout}/devices/{device}/prepare` — prepares one member's stored plan. Admin.
- `POST /api/firmware/rollouts/{rollout}/advance`, `.../pause`, `.../cancel` — move to the next batch once every device in the current one is done and acknowledged; pause; or cancel. Cancel is refused once a device job has started, and pausing does not cancel a flash already sent. Admin.

## Network and VLANs

VLAN discovery and planning are read-only (pillar 8, V1-V2). See [vlan-design.md](vlan-design.md).

- `GET /api/network/topology` reads every enrolled device live over its pinned SSH connection and returns the topology page model: `checked_at`, `devices` and `links`. Each device has `status` (`ready`, `unsupported` or `unreadable`), `reason`, `release`, `switch` (`dsa`, `swconfig`, `bridge` or `unknown`), `bridge`, `ports` (name, kind, present, up, speed and VLAN membership), `vlans`, `networks` and `warnings`. Each link says which device and port an access point was seen behind (`kind` is `wired`, `wifi` or `unknown`) with a masked MAC hint; routers have no link. `warnings` calls out a missing router role. Nothing is stored and no device is changed. Devices are read three at a time within a 20 second budget; a device that cannot be read is reported as `unreadable` with a fixed reason, never raw SSH output. Admin only, because the network export can contain WireGuard keys. `uci export network` also carries Wi-Fi keys on setups that use travelmate, so the raw export never leaves the server. No audit event is written; the read appears in the device activity list like other read-only operations.
- `POST /api/network/vlan-plan` builds a read-only plan for one new VLAN. Body: `preset` (`guest`, `iot`, `cameras` or `custom`), optional `name` (1-12 lowercase letters, digits or underscores), `vlan_id`, `subnet`, and optional `internet`, `lan_reach`, `lan_reaches` overrides. Returns `name`, `vlan_id`, `subnet`, `gateway`, `auto_id`, `auto_subnet`, `findings` (`severity` is `blocker`, `warning` or `note`), `devices` and `switches`. Each device entry has `status` (`ready`, `unchanged` or `blocked`), a readable `summary`, and `changes` in the same `{path,kind,old,new}` shape as configuration diffs, covering VLAN 1 completion, tagged trunks on device-to-device links, the interface, DHCP pool and firewall zone/forwardings/rules. The switch checklist names the router and AP ports and the generic managed/unmanaged steps. IDs and subnets clash-check against existing VLANs, static interface subnets and live IPv4 routes (WAN and VPN included). Blockers include a missing or unsupported router, unreadable devices, wireless backhaul, unknown uplinks, a name in use and a zone-name conflict. Admin only, because it reads the full UCI export; the raw export never leaves the server. Nothing is stored or written, no switch is configured, and SSIDs/passphrases are out of scope until V4/V5. An existing `guest` network is left untouched and named in a note.
- `POST /api/network/vlan-path-tests/preview` checks a temporary tagged path. Body: `vlan_id` and optional `ap_device_id` (the first wired AP when omitted). Reads every enrolled device live and returns a test object with `status` (`previewed` or `blocked`), the router/AP names and ports, `findings`, `expires_at` and the two temporary diffs (`router_changes`, `ap_changes`). Blockers cover a missing/unsupported router, no wired AP, a wireless backhaul, the VLAN id already in use on any device, incomplete VLAN 1 on either bridge and a leftover temporary section. Admin only; nothing is written.
- `POST /api/network/vlan-path-tests/{id}/run` starts a previewed test. Re-reads both devices, refuses if the 10 minute preview expired, a network package changed (digest mismatch), or another test is running, then applies the temporary `bridge-vlan`, interface and firewall-zone sections on the router and one AP with a 60 second `uci apply` rollback armed on each. The router pings `169.254.255.2` over the VLAN, then both devices are explicitly rolled back; a fresh read-back verifies the temporary sections are gone, and the 60 second timers cover a lost server or SSH connection. Returns `202` with the test in `running`; `cleanup` is `verified` or `timer`. Audited as `vlan.path_test` without configuration values.
- `GET /api/network/vlan-path-tests` lists the latest 20 tests with status (`previewed`, `running`, `passed`, `failed`, `blocked`), cleanup, detail, ports and per-device changes. A `running` row older than two minutes is marked `failed` as interrupted (the device rollback timers already cleaned up). Admin only.

## Wi-Fi users and RADIUS

Wi-Fi (network) users are separate from OpenManage logins. See [Built-in RADIUS](radius-design.md).

- `GET /api/network-users`, `POST /api/network-users` — list and create Wi-Fi users. Admin. `PATCH /api/network-users/{id}` and `POST /api/network-users/{id}/password` change one.
- `GET /api/radius` — listener and certificate status. Admin.
- `PUT /api/radius/settings` — saves the OpenManage LAN address APs send RADIUS requests to, so AP setup commands are filled in for every device. Admin.
- `GET /api/radius/ca.pem` — downloads the RADIUS CA. `GET /api/radius/apple-profile` — generates the Apple Wi-Fi setup profile. Both admin.

## Floor plan and Wi-Fi clients

- `GET /api/floor-plan`, `PUT /api/floor-plan` — read or save the floor-plan layout (rooms and AP placement). `PUT` is admin or operator.
- `GET /api/floor-plan/image`, `PUT /api/floor-plan/image`, `DELETE /api/floor-plan/image` — the background picture. `PUT` is admin or operator.
- `GET /api/wifi-clients` — connected and recently seen clients. Tracking is opt-in. Each client has `device_id` (the AP it is or was associated with), `estimated_device_id` (the AP whose room it is placed in: the AP that hears it best when usteer data exists, otherwise `device_id`), `placement_confidence` (`high`, `medium`, `low` or `associated-only`) and `signals` (`[{device_name, smoothed_dbm, connected}]`, strongest first; AP names only, no MAC). All roles see the same masked MAC hint. See [device-location-map.md](device-location-map.md).
- `GET /api/usage?hours=24` — per-interface bytes from device counters (1 to 720 hours): `{enabled, hours, interfaces:[{device_id, device_name, name, kind (wan|wifi|bridge|port), rx_bytes, tx_bytes, series:[{hour, rx_bytes, tx_bytes}]}]}`. Operator and admin. Collection is off until `usage_tracking_enabled` is set on `PUT /api/monitoring/settings`.
- `GET /api/usage/clients?hours=24` — top 100 Wi-Fi clients by bytes (1 to 720 hours, hidden clients left out): `{enabled, hours, clients:[{id, name, mac_hint, up_bytes, down_bytes}]}`; `up` = sent by the client. Needs client tracking and `usage_tracking_enabled`. Operator and admin.
- `DELETE /api/usage` — deletes all stored usage data (interface and client). Admin, audited.
- `GET /api/wifi-clients/status` — each AP's latest poll outcome, plus any AP that is never polled because it has no SSH key. Each entry also has `usteer` (the AP returned usteer data) and `usteer_clients`. Held in memory, so it is empty until the first poll.
- `PATCH /api/wifi-clients/{id}` — sets a label or hides a client. Admin or operator.
- `DELETE /api/wifi-clients` — deletes every tracked client, its last location and its history. Admin.
- `GET /api/wifi-client-events` — association history (connect, roam, disconnect with RSSI), newest first.
- `GET /api/wifi/room-stays?from=&to=&client=` — time spent per room and per device, entries, and (with `client`) one device's stay timeline, from the stored placement. Any signed-in role. Masked hints only. 30 days of history.
- `GET /api/home-assistant`, `PUT /api/home-assistant`, `POST /api/home-assistant/test` — opt-in Home Assistant MQTT room counts. Admin only. Credentials are write-only; the response only says whether they are set. See [home-assistant.md](home-assistant.md).
