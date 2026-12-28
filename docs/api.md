# HTTP API

Part of the [docs](README.md). Developer conventions are in [development](dev/development.md).

Every route is under `/api`. Each route is listed once, with its role and its main behavior.

## Access rules

- Every route except `GET /api/healthz`, `POST /api/auth/login`, `GET /api/setup/status` and `POST /api/setup` needs a signed-in session.
- Login sets an HttpOnly session cookie that expires after 12 hours. State-changing requests need the CSRF token.
- Roles are **admin**, **operator** and **read-only**. A route marked "Admin" is administrator-only. Other routes state which roles they allow.
- An expired or missing session returns `401`. The web UI then shows a session-expired message.
- Read-only API tokens (`Authorization: Bearer omt_...`) may only read an allowlist of paths. They never see secrets, backups, users, RADIUS or audit data. Each token is limited to 120 requests a minute (`429` with `Retry-After`). The list returns `last_used_ip`. The first use after an idle hour is audited as `api_token.use`.
- Passwords and secrets are never returned by a read route. Where a route returns one once, the response has `Cache-Control: no-store`.

## Health and sessions

- `GET /api/healthz`: application and database health.
- `GET /api/long-jobs?kind=&target=`: progress of a long action (devices, steps, results, time) and the usual time from earlier runs.
- `GET /api/update` (Admin): checks GitHub for a newer release. Cached 10 minutes; `?refresh=1` forces a check. Returns `{current, latest, update_available, kind, release_url, portable_url, can_prepare, command, checked_at}`. `kind` is `docker`, `windows-installer`, `windows-portable` or `other`. Only `vX.Y.Z` releases are offered. Nothing is installed automatically.
- `POST /api/update/prepare` (Admin, Windows installer only): downloads the setup file and keeps it only if its SHA-256 matches `SHA256SUMS.txt`. Audited as `update.prepare`.
- `GET /api/update/installer` (Admin): serves the verified setup file to the browser. An administrator runs it with a UAC prompt. See [Windows app](dev/design/windows-app.md).
- `GET /api/setup/status`: `{needs_setup}`. True only on a fresh install that has printed a setup code.
- `POST /api/setup`: first-run setup, without a session. Body `{code, username, password}`. Creates the first administrator once, rate-limited. Returns `{recovery_key}` once when it created the encryption key; empty when `OPENMANAGE_ENCRYPTION_KEY` was set. Refused with `409` once any user exists.
- `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me`: sign in, sign out, read the current user. Login and `me` also return `actions`, the action names the role may perform. The UI uses them to show controls; the server still checks every request. Login is rate-limited.
- `POST /api/auth/password`: changes your own password. Body `current_password`, `new_password` (12 to 72 bytes). Other sessions of the user are signed out.
- `GET /api/auth/totp`: two-step login status `{enabled, recovery_left}`.
- `POST /api/auth/totp/setup` (`password`): creates a pending secret and returns `{secret, uri, qr_svg}`.
- `POST /api/auth/totp/enable` (`code`): turns two-step login on and returns 10 one-time `recovery_codes` once.
- `POST /api/auth/totp/disable` (`password`, `code`): turns two-step login off.
- `GET /api/api-tokens`, `POST /api/api-tokens`, `DELETE /api/api-tokens/{id}`: list, create and revoke read-only API tokens. Admin. Create takes `name`, `days` (1 to 365) and `code` when two-step login is on. The token is returned once.
- `GET /api/audit`: the latest 100 audit events. Admin.

## Users and preferences

- `GET /api/users`, `POST /api/users`: list users, or create one from `username`, `role` (`admin`, `operator`, `readonly`) and `password`. Admin.
- `PATCH /api/users/{id}`: changes `role` or `disabled`. Either change signs the user out. The last active administrator cannot be demoted or disabled. Users are disabled, never deleted, so the audit trail keeps names. Admin.
- `POST /api/users/{id}/password`: sets a user's password and signs them out. Admin.
- `GET /api/preferences/ui`: the caller's `{fine_tune_open, pins, home_order, home_hidden, table_cols}`; an old `simple_mode` value is kept and ignored. Any signed-in role, own row only.
- `PUT /api/preferences/ui`: body `{fine_tune_open: true|false}` (or any other known key). Merges the key into the caller's preferences. Unknown fields and bodies over 1 KB are refused with `400`. Not audited.

## Devices and inventory

- `GET /api/devices`: up to 500 inventory records. Each includes `enrollable` (private IP literal that SSH enrollment accepts), `config_drift` (unacknowledged drift) and `wifi_absent` (no Wi-Fi radios, acknowledged by an administrator).
- `POST /api/devices`: adds a record from `name`, `address`, `model`, `firmware`. The address is metadata until enrollment is complete. Audited.
- `GET /api/devices/{id}`, `DELETE /api/devices/{id}`: read or delete one record. Create and delete are audited.
- `PATCH /api/devices/{id}`: sets the device's role. This only changes how OpenManage names Wi-Fi clients. Nothing is written to the device. Admin or operator.
- `PUT /api/devices/{id}/wifi-absent`: body `{"absent": true|false}`. Marks a device with no Wi-Fi radios. The roaming check, Wi-Fi warnings and the setup plan then skip it. Audited as `device.wifi_absent`. Admin.
- `GET /api/devices/{id}/wiring`: `{port_count, uplink_kind (auto|router|switch), uplink_name, uplink_port}`. Any signed-in role. The uplink is optional metadata. OpenManage never configures a switch.
- `PUT /api/devices/{id}/wiring`: saves the same fields. `port_count` is 0 to 96 (0 means auto). A switch name must match a switch in the inventory, or no link is saved. Audited as `device.wiring`. Admin.
- `PATCH /api/devices/{id}/wiring/ports`: sets one port note `{port, label}`. An empty label removes it. Display only; never sent to a device. Audited without the note text. Admin.
- `GET /api/devices/{id}/capabilities`: the bands, switch kind and `locate_led` that the stored board facts support. No device contact.
- `POST /api/devices/{id}/tools`: typed diagnostics, body `{"tool":"ping"|"traceroute"|"host","target":"..."}`. Operator or Admin. The target must be an address or host name. Audited before the command runs. Each user gets 10 runs a minute (`429` with `Retry-After`). Output is scrubbed, capped and never stored.
- `POST /api/devices/{id}/path-test`: one round of a path test, body `{"target":"..."}`. Operator or Admin. Two probes per hop and two pings to the address. 30 rounds a minute per user. Audited; output is never stored.
- `POST /api/devices/{id}/port-check`: TCP connect from the device, body `{"target":"...","port":443}`. Returns `state` (`open`, `closed`, `no_answer`, `blocked`) and `millis`. Operator or Admin. Shares the 10 a minute limit. Audited.
- `POST /api/devices/{id}/mtu-test`: largest unfragmented IPv4 packet to an address, body `{"target":"..."}`. Streams one JSON object per line: `size` lines (`size`, `got`), then `done` with `result`, or `error`. The result has `status` (`ok`, `no_answer`, `no_address`), `mtu` and `silent`. Operator or Admin. Shares the 10 a minute limit. Audited.
- `GET /api/dns-tools`: popular (dated list) and saved DNS servers, and the router address. Operator or Admin.
- `PUT /api/dns-tools/servers` (`{"servers":[{"name","address"}]}`): replaces the saved list, at most 10. Addresses: IP or host name, `https://`, `tls://`, `quic://`. Audited.
- `POST /api/dns-tools/speed`: times each server from the OpenManage server, cached and uncached names, and reports port 53 interception. Refreshes the popular list from the repository at most monthly. Shares the diagnostics rate limit. Streams one JSON object per line, ending with `done` ([design](dev/design/dns-tools.md)).
- `POST /api/dns-tools/check` (`{"network":"<IP>"}`): looks for DNS interception, redirection and rewritten names. Shares the diagnostics rate limit. Streams one JSON object per line, ending with `done` ([design](dev/design/dns-tools.md)).
- `POST /api/devices/{id}/locate`: blinks the device's LED for 30 seconds. Body `{"stop": true}` ends it early. Operator or Admin. Refused while the device is busy.
- `GET /api/devices/{id}/led-status`: the status light settings and the device's LED groups (`enabled`, `group`, `judge`, `mapping`, shown state). Reads stored facts and the saved config. Present only while the status light gate is open.
- `PUT /api/devices/{id}/led-status`: saves `{enabled, group, judge, mapping}` (`mapping` null = the preset). Admin. The next poll applies the look.
- `POST /api/devices/{id}/led-status/try`: shows one state now, body `{"state": "..."}`. Operator or Admin. The next poll puts the real state back.
- `POST /api/devices/{id}/config-snapshots` and the other snapshot routes are listed under [Configuration snapshots and drift](#configuration-snapshots-and-drift).

## Network state, claims and tidy-up

The network state is one short-lived snapshot that pages share. It is read-only and secret-free.

- `GET /api/network-state`: any signed-in role. Returns `{generated_at, state_version, read_at, read_source, devices, clients, links, user_facts}`. `devices` matches `GET /api/devices`. `clients` matches `GET /api/wifi-clients`. `links` matches `GET /api/network/links`. `user_facts` lists the newest 500 user edits as `{kind, key, updated_at, updated_by}`, never values. The snapshot is cached in memory for 10 seconds. It adds `network_mode` (`router` or `ap_only`, derived from device roles) and `router_kind` (`openwrt`, `other` or `unknown`).
- `GET /api/network-state/version`: returns `{state_version}`. Pages poll it to learn that stored state changed.
- `POST /api/network-state/refresh`: Admin. Reads configuration and system facts from every enrolled device, three at a time with a 25-second budget. A device that cannot be read keeps its last stored state and reports `ok:false`.
- `POST /api/router/check` (Admin): body `{address}`, a private IPv4 address. Reads the LuCI root, the LuCI CGI path and the TCP 22 banner, without logging in. Returns `{kind, label, address, checked_at, luci, dropbear}`. Stored in `router_settings`, audited as `router.fingerprint`.
- `GET /api/router/prefill` (Admin): the replace candidates for the router's settings. Every row is unticked. Nothing is applied here.
- `POST /api/ipam/sweep` (Admin): body `{device_id, subnet}`. Pings one private /24 from the device and reads its ARP table. Read-only, at most 254 addresses. Returns masked MACs. Audited as `ipam.sweep`.
- `POST /api/ipam/leases/import` and `GET /api/ipam/leases/import` (Admin): import DHCP leases in `openwrt`, `dnsmasq` or `isc` format. The POST takes `{format, text}` (up to 4 MB and 5000 addresses). It replaces the previous import and stores only keyed MAC hashes. The GET returns `{count, imported_at, source}`.
- `GET /api/device-changes?device_id=&limit=`: configuration changes, newest first. Limit 1 to 100, default 30. Only an Admin sees old and new values. A secret is never shown. `outside` marks a change made outside OpenManage. `reviewed` becomes true after **Keep it**.
- `GET /api/claim-checks` (Admin): `{count, next}`. `next` is the next question about a device's role, DHCP, Wi-Fi or wiring. Contacts no device.
- `POST /api/claim-checks/answer` (Admin): body `{device_id, kind, signature, choice}`, where `choice` is `mine` or `devices`. Returns `204`, or `409` if the question changed. Audited as `device.claim_check`.
- `GET /api/tidy-up` (Admin): `{count, next}`. `next` is one leftover card (`roaming_skip`, `client_label` or `placement`). Reads the store only.
- `POST /api/tidy-up/answer` (Admin): body `{kind, key, choice}`, where `choice` is `keep` or `remove`. Returns `204`, or `409` if the card changed. Audited as `device.tidy_up`.
- `POST /api/devices/{id}/changes/keep` (Admin): marks every unreviewed outside change on the device as seen. Audited as `device.config_drift.acknowledge`. Writes nothing to the device.
- `POST /api/devices/{id}/refresh` (Admin): reads one device live. `404` for an unknown device.

## Enrollment and the Add device wizard

- `POST /api/devices/{id}/enroll`: checks the pinned SSH host key and public-key login, then stores the management private key encrypted. Body: `username`, `private_key`, `expected_fingerprint` (`SHA256:...`, verified independently). Errors carry a stable `code`: `encryption_key_missing`, `encryption_key_invalid`, `invalid_request`, `device_not_found`, `address_not_private`, `invalid_private_key`, `device_unreachable`, `host_key_mismatch`, `ssh_auth_failed`, `key_not_verified`, `server_error`. Only private IP literals on TCP/22 are accepted. It does not change the device's `authorized_keys`.
- `POST /api/devices/{id}/host-key` (Admin): reads the SSH identity the device shows now, with no login. Returns `{pinned, observed, changed}`. Changes nothing.
- `POST /api/devices/{id}/host-key/accept` (Admin): body `{fingerprint}`. Saves a changed host key after the saved login key is proven against it. `409` `host_key_moved` if the device shows a different key; `login_key_rejected` if the saved key fails. Audited as `device.host_key_accepted`. A health check that meets a changed key returns `409` `host_key_changed`.
- `POST /api/device-bootstrap/probe`: reads a device's SSH host-key fingerprint for the wizard.
- `POST /api/device-bootstrap`: body `name`, `address`, `role`, `username`, `password` (the device's) and `expected_fingerprint`, or `device_id` for an inventory device with no key yet. Signs in once with the password, installs a generated key, verifies key login and stores the device. The password is never stored, logged or audited. If verification or save fails, the new key is removed with the same password. This is the only path that installs a key on a device.
- `POST /api/devices/{id}/radius-secret`: creates or rotates an AP's RADIUS shared secret, shown once. `DELETE` on the same path removes it. Admin.
- `POST /api/first-contact/plan`: prepares a new device. Body `role` (`ap` or `router`), and optionally `subnet`, `address`, `gateway`, `prefix`. For an access point it picks the first free address outside the DHCP pool. Returns the address, one SSH line, the lines to paste in the device's web page, a click path per OpenWrt version and an undo line. It only builds text. With `address_mode` (`follow` by default, or `static`) it stores a setup run with a one-time setup key, with the private half sealed, and returns `address_mode`, `setup_run_id`, `expires_at` and `pc_needs_disconnect`. Admin.
- `POST /api/first-contact/check`: one TCP connect to port 22 at a private IPv4 address, with no login. Returns `ok` and the steps with a plain reason for any failure. Admin.
- `POST /api/first-contact/find` (Admin): body `{setup_run_id, subnet?}`. Starts one background scan per run: TCP 22 only, 20 hosts a second, 90 seconds, skipping managed addresses. Each poll returns `{found:[{address, mac, hostname, model, host_key_fingerprint}], scanned, done, subnet}`. `fallback` is `need_subnet` or `type_address`. Writes nothing.
- `POST /api/first-contact/adopt` (Admin): body `{setup_run_id, mac, keep_existing?}`. Refuses a duplicate address (`409 device_exists`) or MAC (`409 device_mac_exists`). Pins the host key, installs the normal management key over the setup session (rolled back if verification fails), stores the device, removes the setup key with a read-back check and deletes the run. With `keep_existing` a known MAC is re-adopted into its old record, audited as `device.re_adopted`. Audited as `first_contact.adopt` with no key text.
- `POST /api/first-contact/root-password` (Admin): body `{device_id, set?}`. Reports whether the root password is set. With `set` and an empty password it generates one, shows it once and never stores it. Audited without the value.
- `POST /api/devices/{id}/setup-plan` (one-button setup preview): takes answers only (country, SSID, name, address, channels, WAN type and login name, and so on, but no password). Returns the plan built from stored configuration: typed items with reasons, what is kept, blockers and notes. For an access point it also returns the profile the other APs agree on. Reads the store only. Admin.
- `POST /api/devices/{id}/setup-apply` (one-button setup apply): takes the same answers plus `skip`, an optional `passphrase` (empty means generated), `wan_password` (sealed, never stored), `confirm_name` and `acknowledge_disruption`. Rebuilds the plan from the live device, applies it in stages, and returns `202` with the run. A generated Wi-Fi password and a fresh router's device password are returned once. Router applies are refused while router setup is switched off in this build. One run per device. Admin.
- `GET /api/devices/{id}/setup-runs`: the last five setup runs with their stages. Admin.
- `POST /api/devices/{id}/router-setup-probe`: not registered while router setup is switched off in this build. When on, it reads stored configuration and makes one bounded TCP connect to port 22, returning the WAN type, LAN values, IPAM suggestion, backup status and blockers. Admin.
- `GET /api/devices/{id}/sqm`: the SQM offer from stored data only: package presence, CPU facts, latest speed test and `tc` counters, plan, and the "Not now" fact. Admin.
- `GET /api/devices/{id}/ap-speed`, `POST /api/devices/{id}/ap-speed/install` (`{confirm_name}`) and `POST /api/devices/{id}/ap-speed/run` (`{peer_id, acknowledge_slowdown}`): run `iperf3` between two enrolled devices. The install step asks for the device name first. `409` `needs_install` lists devices without `iperf3`. Admin. See [AP speed test](dev/design/ap-speed-test.md).
- `POST /api/devices/{id}/sqm/check`: one live read of the device (SQM probe: CPU, service state, `tc -s qdisc`, plus the full config), stored, then the state is returned with `current_down_kbps` and `current_up_kbps`. Admin.
- `POST /api/devices/{id}/sqm/speedtest`: body `{"metered": bool}`. Measures download, upload, idle and loaded latency from the app host. HTTPS only. Private and link-local addresses are refused. Admin.
- `POST /api/devices/{id}/sqm/preview`: the plan from stored state. Admin.
- `POST /api/devices/{id}/sqm/apply`: body `{"acknowledge_disconnect": true}`. Installs `sqm-scripts` and `kmod-sched-cake` when missing, then applies the plan through the settings batch with preview, backup, 60-second rollback and read-back. Admin.
- `POST /api/devices/{id}/sqm/not-now`: records "Not now" as a user fact. Admin.
- `GET /api/devices/{id}/sqm/tuner`: tuner settings, stored speed history and one bounded suggestion. Admin.
- `PUT /api/devices/{id}/sqm/tuner`: body `{"mode": "ask"|"auto", "scheduled_tests": bool, "acknowledge_disconnect": bool}`. Ask is the default. Auto needs the acknowledgement and is audited. Admin.
- `POST /api/devices/{id}/sqm/tuner/run`: reads the device live, then runs the tuner once. Ask returns the suggestion. Auto applies it through the settings batch unless the device is busy. Admin.
- `POST /api/devices/{id}/sqm/tuner/apply`: body `{"download_kbps", "upload_kbps", "acknowledge_disconnect": true}`. The rate is clamped to 50 to 95 percent of the suggestion. Admin.
- `GET /api/devices/{id}/sqm/night`: night tune settings, running flag, last 10 runs and the current suggestion. Admin.
- `PUT /api/devices/{id}/sqm/night`: body `{"night_tune": bool, "night_hour": 0-23, "night_tz": "Area/City", "acknowledge_disconnect": bool}`. Night tune needs tuner Auto and the acknowledgement. Admin.
- `POST /api/devices/{id}/sqm/night/run`: body `{"acknowledge_disconnect": true}`. Find best settings: pauses SQM, measures, tries rates, puts the old values back, stores a suggestion. Returns 202; poll GET. Admin.
- `POST /api/devices/{id}/sqm/night/apply`: body `{"run_id", "acknowledge_disconnect": true}`. Sets the suggested rates if the rates did not change since the run. Admin.
- `GET /api/network/mesh`: stored mesh readiness from device packages (`wpad-mesh-*`), radios, bridge STP flags and signal readings, with `link_health` (`ok`, `weak`, `down`, `unknown`). Read-only. Any signed-in role.
- `POST /api/network/mesh/precheck`: body `{"device_ids": [...]}`. One read-only `iw scan` per access point. Ingests neighbour APs and returns the mesh view. Admin.
- `POST /api/network/mesh/preview`: the plan for a mesh apply (band, channel, mesh ID, nodes, blockers, warnings, 300-second rollback window). No key is generated and nothing is written. Admin.
- `POST /api/network/mesh/apply`: the SAE-only staged apply with a 5-minute rollback per node, peer and frame verification, and a generated passphrase returned once. Requires matching `wpad-mesh-*` builds, WPA3 SAE, `mesh_fwding=1`, bridge STP and a non-DFS channel. Admin.
- `POST /api/network/mesh/undo`: body `{"device_ids": [...], "cable_connected": true, "acknowledge_disconnect": true}` (1 to 3 nodes). Restores each node to its state before the newest mesh apply, newest first, stopping at the first failure. `409` when no saved state exists. Admin.
- `GET /api/network/mesh-groups`: stored mesh groups, plus groups derived from applied roaming runs and `wifi_backhaul` links. Any signed-in role.
- `POST /api/network/mesh-groups/plan`: body `{device_id, mode:"join"|"new", group_id?, partner_device_id?, backhaul:"wired"|"wifi", name?}`. Returns the ordered hand-off steps (`ap_setup`, `roaming_profile`, `link_by_wifi`), blockers and warnings. No write. Admin.
- `POST /api/network/mesh-groups/commit`: body is the plan answer plus `{ack:true}`. Writes only `mesh_groups`, `mesh_group_members` and one audit event. The new member stays `pending` until its steps run. Admin.
- `DELETE /api/network/mesh-groups/{group}/members/{device}`: removes a member from a stored group. Admin.
- `DELETE /api/network/mesh-groups/{group}`: deletes a stored group and its member rows. Changes nothing on any device. Derived groups return `405`. Admin.
- `POST /api/devices/{id}/template/preview`: reads a source device's live setup and returns a plan of curated system, DHCP/DNS, interface (never addresses), radio and Wi-Fi differences for this target. No secret enters the plan. Admin.
- `POST /api/devices/{id}/template`: applies the selected plan item keys. It takes a pinned encrypted backup of the target first, then one settings batch, then each Wi-Fi passphrase through the sealed path. Body must include `acknowledge_disruption: true`. Admin.
- `GET /api/devices/{id}/template/runs`: the last 20 copy runs with per-item results and the pinned backup ID. Admin.
- `POST /api/devices/{id}/template/runs/{run}/release-backup`: acknowledges a failed or partly copied run and unpins its backup. Admin, once per run.

## Health and monitoring

- `POST /api/devices/{id}/health-check`: runs a fixed set of read-only diagnostics on an enrolled device.
- `POST /api/devices/{id}/network-check`: runs the fixed read-only network checks (WAN, gateway and internet ping, DNS, NTP clock, restarts) on an enrolled device, stores the result and returns plain findings plus the numbers.
- `GET /api/devices/{id}/network-check`: the last stored network check (from the 15 minute background lane or a manual run); never contacts the device.
- `GET /api/monitoring/settings`: the persisted monitoring settings.
- `PUT /api/monitoring/settings`: sets `enabled` and `interval_seconds` (60 to 3600). Optional fields, each keeping its value when omitted:
  - `snapshots_enabled` and `snapshot_interval_seconds` (900 to 86400): scheduled configuration snapshots.
  - `backups_enabled`, `backup_interval_seconds` (one to 30 days), `backup_retention` (scheduled), `backup_retention_manual` and `backup_retention_change` (each 1 to 20): device backups, one limit per source. `snapshot_retention` (5 to 500): configuration snapshots.
  - `client_tracking_enabled` and `client_poll_interval_seconds` (60 to 600): Wi-Fi client tracking.
  - `roam_history_days` (1 to 365, default 30): how long roam events are kept.
  - `digest_enabled`, `digest_weekday` (1 = Monday to 7 = Sunday) and `digest_hour` (0 to 23, server clock): the weekly digest. `GET` also returns `server_time`.
  - `usage_tracking_enabled`.

  Admin.
- The weekly digest is one plain-text message to the configured `alert_destination_id`, sent at most once every six days. It lists up to five attention items and the automatic Wi-Fi changes from the last week. It never contacts a device and holds no credentials. The slot is claimed in the database, so two instances cannot both send it.
- `GET /api/monitoring/history?limit=50`: recent monitoring outcomes, limit 1 to 100. Kept for 30 days.

## Attention feed

A read-only list of items that need attention. It is computed from stored data. No device is contacted and nothing changes.

- `GET /api/attention`: the ranked feed. Items are sorted by severity (`problem`, `warning`, `note`) and then age. Each has `key`, `source`, `title`, `detail`, `devices`, `evidence`, `action` (`navigate` or `preview`), `since` and `dismissible`. Only notes can be dismissed. Item text never includes a MAC, passphrase, key or raw UCI value. `dismissed` lists the caller's hidden items with `dismissed_until`. `unavailable` names any optional source that could not run. `firmware_check` is `on`, `off` (update checks are turned off) or `failed`; only `on` means that a device without a firmware item is up to date. Setup notes have `source: "setup"`.
- `POST /api/attention/{key}/dismiss`: body `{"days": 1..30}`. Hides one note for the caller. `404` if the item is gone, `400` for a warning or problem. Admin or operator. Audited as `attention.dismiss`.
- `DELETE /api/attention/{key}`: removes the caller's dismissal. Audited as `attention.restore`.
- `GET /api/connections/asks`: the next connection question and the count waiting, `{ask, total}`. `ask` has `key`, `kind` (`device_where`, `switch_where`, `shared_switch`, `switch_port` or `moved`), `title`, `detail`, `subject`, `recommended`, `options` and `since`. Derived from stored links only. Any signed-in role.
- `POST /api/connections/asks/{key}/answer`: body `{"option": "<option id>"}`, plus `{"port": "<1..ports>"}` for a port answer. Writes one confirmed link and audits `connections.ask.answer`. `dont_know` (and `keep` on a moved card) stores a seven-day dismissal, audited as `connections.ask.snooze`. Admin only.

## Runbooks

Three guided checks that combine stored data with fixed, read-only device commands. A run lives in memory for ten minutes and keeps no raw output. Admin only.

- `GET /api/triage/runbooks`: the runbooks (`id`, `title`, `description`, `needs_device`) and the devices that can be chosen.
- `POST /api/triage/runbooks/{id}/run`: body `{}`, or `{"device_id": "<uuid>"}` for `device_missing`. Returns `202` with the run. `internet_down` runs three commands with a 10-second limit each: `ubus call network.interface dump`, `ping -c 3 -W 2 1.1.1.1` and `nslookup one.one.one.one`. `wifi_drops` reads the last day of Wi-Fi history. `device_missing` opens a TCP connection to port 22 on the saved address. One run per device at a time (`409`). Audited as `triage.run` with the runbook ID and verdict code only.
- `GET /api/triage/runs/{id}`: the run's steps (`pending`, `running`, `ok`, `failed`), each with a plain detail, and the final `verdict`. `404` when the run is unknown or older than ten minutes.

## Configuration snapshots and drift

- `POST /api/devices/{id}/config-snapshots`: reads the device's `uci export` and stores it encrypted. Returns `first`, `changed` and `change_count`. An unchanged configuration only updates `last_verified_at`. The last 100 snapshots are kept. Admin.
- `GET /api/devices/{id}/config-snapshots`: snapshot metadata, newest first. Admin.
- `GET /api/devices/{id}/config-snapshots/{snapshot}/changes`: UCI paths added, removed or changed since the previous snapshot. Secret-looking values are redacted. The raw configuration is never returned. Admin.
- `POST /api/devices/{id}/config-snapshots/{snapshot}/acknowledge`: marks drift up to this snapshot as reviewed, so `config_drift` clears. Admin.

## Per-device settings

- `GET /api/config-schema`: the settings menu (`pages`), the flat field metadata, and the catalog `sections` used by the device settings view. `editable` is true only for administrators and for fields the controlled-change policy allows. Any signed-in role.
- `GET /api/devices/{id}/settings`: reads the live UCI export over the pinned SSH connection. Returns package, section and option data. Secret-looking options are omitted and marked `secret`. Each package has a keyed `version` token for stale-view detection. `fields` lists the Wi-Fi fields on this device. Passphrases are never listed. Admin. No configuration changes are made.
- `GET /api/devices/{id}/mwan3-status`: stored per-line Dual WAN (`mwan3`) interface status from `device_records` without SSH. Any signed-in role.
- `POST /api/devices/{id}/mwan3-status/check`: runs one bounded read-only `mwan3` status check over SSH, stores the per-line status, and returns it. Admin/operator.
- `GET /api/devices/{id}/watchcat`: stored watchcat status without SSH. Admin.
- `POST /api/devices/{id}/watchcat/preview`: reads the live configuration, enforces the bounded watchcat rules (at least 10 minutes, AP-only local router target, a three-restart-per-24-hour breaker), and returns the exact staged diff. Admin.
- `POST /api/devices/{id}/watchcat/apply`: applies a previewed watchcat configuration through the 60-second rollback workflow. Audited as `device.watchcat`. Admin.
- `POST /api/devices/{id}/watchcat/undo`: removes the managed watchcat section through the same workflow. Audited as `device.watchcat`. Admin.
- `GET /api/devices/{id}/igmp-snooping`: stored bridge IGMP snooping and querier state, detected mDNS and IPTV clients, and known issues, without SSH. Admin.
- `POST /api/devices/{id}/igmp-snooping/preview`: reads the live bridge configuration and returns the exact staged UCI operations and guards. Admin.
- `POST /api/devices/{id}/igmp-snooping/apply`: applies `igmp_snooping` and `multicast_querier` through the 60-second rollback workflow. Audited as `device.igmp_snooping`. Admin.
- `POST /api/devices/{id}/igmp-snooping/undo`: disables IGMP snooping and restores the prior querier settings. Audited as `device.igmp_snooping`. Admin.
- `POST /api/devices/{id}/access/refresh`: one SSH read of the SSH keys and the root password state, stored (`system / ssh key`, `system / device access`) and returned from the store. Admin.
- `GET /api/devices/{id}/access`: from the store only (no SSH): the device's SSH keys (type, comment, SHA256 fingerprint, `openmanage` flag for the key OpenManage uses; never the key text) and whether root has a password; `known` is false until the first refresh. Admin.
- `POST /api/devices/{id}/ssh-keys`: adds one plain public key (no options, safe comment). Refuses duplicates; reads back the fingerprint. Audited as `device.ssh_key_add` (fingerprint only). Admin.
- `POST /api/devices/{id}/ssh-keys/remove`: removes one key by fingerprint. No password re-check (it only takes access away). OpenManage's own key is refused, and so is the only key on a device that does not hold OpenManage's key. Audited as `device.ssh_key_remove`. Admin.
- `POST /api/devices/{id}/device-password`: generates a new root password, sets it through the fixed `passwd` operation and returns it once (`Cache-Control: no-store`). Needs the typed device name. Never stored, logged or audited (`device.password_change` has no value). SSH key login is unaffected. Admin.
- `GET /api/devices/{id}/https-cert`: stored `uhttpd` certificate metadata (subject, issuer, expiry, source), ACME readiness and the `redirect_https` state. No SSH and no key. Admin.
- `POST /api/devices/{id}/https-cert/preview`: checks a pasted or uploaded PEM certificate and key (match, expiry, SAN or CN against the device). Returns a summary. The key is not logged or stored. Admin.
- `POST /api/devices/{id}/https-cert/apply`: requires the typed device name. Takes a pinned backup, writes `/etc/uhttpd.crt` and `/etc/uhttpd.key` (mode `0600`) with a 60-second restore timer, reloads `uhttpd` and probes port 443. Audited as `device.https_cert`. Admin.
- `POST /api/devices/{id}/https-cert/acme`: requires the typed name and the `acme` package. Configures ACME with `webroot` or `dns` validation and a 60-second rollback. Audited as `device.https_acme`. Admin.
- `POST /api/devices/{id}/https-cert/redirect`: toggles `uhttpd.main.redirect_https` with a 60-second rollback. Enabling is refused if the live TLS probe fails. Admin.
- `GET /api/devices/{id}/offload`: stored offload facts, SQM and firewall config, and the derived recommendation (`wired`, `wifi`, `reason`, `tradeoffs`, `unsupported_reason`). No SSH. Any signed-in role.
- `POST /api/devices/{id}/offload`: body `{"wired": bool, "wifi": bool, "mode"?: "auto"|"software"|"hardware", "acknowledge_disconnect"?: bool}`. Refused with `409` on an SQM conflict, unsupported hardware, or AP wired offload. Wi-Fi offload needs `acknowledge_disconnect: true` (`400` otherwise). Applies `flow_offloading` with a 60-second rollback, then verifies. Records the opt-in. Admin.
- `GET /api/devices/{id}/secrets`: up to 50 secret changes, with digests only. Admin.
- `POST /api/devices/{id}/secrets`: previews a change to an allow-listed secret option (`wireless` key, SAE password, `r0kh`, `r1kh`; PPPoE and WireGuard keys; DDNS password; `uhttpd` key; SNMP community). RADIUS secrets are refused. New and old values are sealed, and only an HMAC digest is stored. Returns `change` and `acknowledge_disconnect_required`. Admin.
- `POST /api/devices/{id}/secrets/{change}/apply`: applies a previewed secret change through the baseline snapshot, staged write, 60-second rollback and read-back. Requires `confirm_name`. Requires `acknowledge_disconnect: true` for wireless and network keys. Both sealed values are wiped at the end. Admin.
- `POST /api/devices/{id}/wireguard/key` (`section`: wg0 to wg3): makes an X25519 key pair on the server, previews the private half through the sealed secret path (same `change` and apply route as above) and returns the `public_key`. The private key is never returned. Admin.
- `POST /api/devices/{id}/wireguard/install` (`{confirm_name}`): installs `wireguard-tools` from the device's own feed, then re-reads the tunnel status. The device name must be typed. Audited. Admin.
- `POST /api/devices/{id}/settings-packages/install` (`{page: upnp|ddns, confirm_name}`): installs the one fixed package set a Settings page needs (miniupnpd for the fw4 or iptables firewall, or ddns-scripts) from the device's own feed. The device name must be typed. Audited. Admin.
- `POST /api/devices/{id}/feed-packages/install` (`{packages, confirm_name}`): installs up to 10 packages by name from the device's own feed. Refused if it would upgrade, replace or remove an installed package. The device name must be typed. Audited. Admin.
- `GET /api/devices/{id}/wifi-secret`: up to 50 passphrase changes, without secrets. Admin.
- `POST /api/devices/{id}/wifi-secret`: previews a Wi-Fi passphrase change for one network. Body `section`, and optionally `passphrase` (blank generates one). Returns the change and, when generated, the passphrase once. Admin.
- `POST /api/devices/{id}/wifi-secret/{change}/apply`: applies the change after the stale check, baseline snapshot, staged write, 60-second rollback and read-back. Body must include `acknowledge_disconnect: true`. Admin.
- `POST /api/devices/{id}/wifi/{section}/reveal`: returns one network's current key (`ssid`, `security`, `key`, `captured_at`) from the stored configuration, with `Cache-Control: no-store`. It is a POST because it writes the audit row. Admin only. Audited as `wifi.key_reveal` with the SSID and section, never the key. `404` for an unknown network, `422` for an open network or one with no stored key.

## Shared settings and fleet previews

Admin only. Every change is audited and uses the normal preview, per-device backup and rollback, and undo. Design: [settings](dev/design/settings.md).

- `GET /api/shared-settings`: the profile entries (`key`, `scope_kind` as `all`, `role` or `device`, `scope_ref`, `value`) and the keys that can be shared.
- `GET /api/shared-settings/wifi`: the Wi-Fi networks that can carry shared keys, plus the shared entries.
- `PUT /api/shared-settings`: sets one entry (`key`, `scope_kind`, `scope_ref`, `value`). `400` for an unknown key or invalid value. `DELETE` on the same path removes one entry.
- `POST /api/shared-settings/adopt`: copies a device's current value into a device-scoped entry (`device_id`, `key`).
- `GET /api/shared-settings/drift`: per-device drift against the profile, from the latest snapshot.
- `POST /api/shared-settings/preview`: `device_id` or `device_ids`. Creates one settings-batch preview per device. `202` with a run. `400` when the profile is empty.
- `GET /api/shared-settings/runs`: recent preview, apply and undo runs, with per-device entries and `can_undo`.
- `POST /api/shared-settings/runs/{run}/apply`: body `{"acknowledge_disruption":true}` where needed. Access points first, then the router, one device at a time. Stops at the first failure. `202`.
- `POST /api/shared-settings/runs/{run}/undo`: restores the saved values in a new undo run. `409` when the run cannot be undone. `202`.

## Shared Wi-Fi and Wi-Fi passphrases

- `GET /api/shared-wifi`, `PUT /api/shared-wifi`, `DELETE /api/shared-wifi`: fleet-shared networks (SSID, band, encryption, sealed passphrase, scope). The passphrase is never returned. A scoped entry reuses the sealed passphrase or must match it. Admin.
- `POST /api/shared-wifi/preview`: starts a background read and returns `202` with a `previewing` run. The run becomes `previewed` with one passphrase change for each device that carries the network, or `failed` with a short reason.
- `POST /api/shared-wifi/runs/{run}/apply`: applies those changes, access points first, with the disconnect acknowledgement.
- `GET /api/shared-wifi/runs`: the last shared-Wi-Fi runs. Admin.
- `GET /api/shared-wifi/drift`: compares keyed passphrase fingerprints. Admin.

## Wi-Fi roaming check

- `GET /api/wifi/roaming-check`: compares the Wi-Fi setup across all enrolled devices from their latest stored snapshots. No SSH. Networks are grouped by SSID. Each group lists its radios and issues: differing security or passphrase (compared by keyed digest, never returned), 802.11r on some radios only or with different mobility domains, mixed 802.11k or v, a network missing from a device or band, or a network turned off. Client and mesh networks are skipped. Admin.
- `POST /api/wifi/roaming-check/refresh`: reads `uci export wireless` live from every enrolled device, three at a time, with a 20-second budget. Returns the same report with `live: true`, `checked_at`, `live_devices` and `stale_devices`. Stores no snapshot. A device that cannot be read falls back to its latest snapshot. Admin.
- `GET /api/wifi/roaming-excluded`: the SSIDs excluded from roaming (`{"ssids": [...]}`). Operator and admin.
- `PUT /api/wifi/roaming-excluded`: body `{"ssid", "excluded"}`. Excluded networks get no roaming advice, no attention items and no roaming changes. Nothing on any device changes. Admin.

## Wi-Fi roaming profile and auto channel

- `GET /api/wifi/auto-channel`: auto-channel settings, the latest verdict per radio (`keep`, `waiting`, `cooldown`, `deferred`, `change` or `skip`), the last 30 changes and `paused`. Any role.
- `GET /api/wifi/channel-congestion`: each Wi-Fi device's stored channel scan, split by band, with one bar per channel (`channel`, `busy`, `measured`, `neighbours`, `current`). Bars use measured busy time where stored and an estimate from stored neighbour signals otherwise. Reads the store only. Any role.
- `PUT /api/wifi/auto-channel`: body `{enabled, allow_dfs, quiet_enabled, quiet_start, quiet_end, acknowledged_drop}`. Turning it on needs `acknowledged_drop: true` (`400` `drop_warning_required` otherwise). Admin.
- `POST /api/wifi/auto-channel/preview`: starts a background dry run and returns `202` with `{id, status, created_at}`. `409` while the feature is off, in quiet hours, during another Wi-Fi change, or while another check runs. Writes nothing. Admin.
- `GET /api/wifi/auto-channel/preview/{id}`: the run's status (`running`, `done`, `failed`) and its result. A run is kept for a week. Admin.
- `POST /api/wifi/auto-channel/changes/{id}/revert`: restores the previous channel through the normal rollback batch. `409` if the radio has moved or the change was not an automatic one. Admin.
- `GET /api/devices/{id}/wifi/dfs-rules`: reads the device's radar rules over SSH and reports `state` (`ready`, `fix_available`, `applied`, `reset`, `blocked`, `no_info`, `no_country`, `unknown`), the country and region, a reason, the reviewed note when one exists, and a prefilled issue link when none exists. Writes nothing. Admin.
- `POST /api/devices/{id}/wifi/dfs-rules`: body `{action, confirm_name}`. `apply` sets the reviewed radar region in the device's `regulatory.db`, with a device-side revert timer and read-back. `undo` restores the original. `409` when the state does not allow the action. `502` with `done: false` when the device did not take it and the original is restored. Admin.
- `POST /api/wifi/roaming-profile/preview`: body `{"ssid"}`. Returns `202` with a `previewing` run. In the background it reads every enrolled device over verified SSH, with bounded concurrency and a five-minute budget. Membership comes from the live configuration only. Each entry has `status` (`ready`, `unchanged`, `skipped` with `reason`, or `unreadable`), the exact package, optional `package_upgrade`, free flash and `/tmp`, and option changes `{option, before, after}`. One settings-batch preview per access point is stored with the run. Poll the runs list.
- `POST /api/wifi/roaming-profile/{run}/apply`: body `{"acknowledge_reconnect": true}`. Returns `202` and applies access points one at a time. `409` if the preview expired or was used, another run is active, or any access point was `unreadable`.
- `POST /api/wifi/roaming-profile/{run}/undo`: same body. Restores the backed-up values in a new undo run. Returns `202`. `409` if already undone or a newer run is active. If an access point cannot be reached, the run fails before anything changes.
- `GET /api/wifi/roaming-profile/runs`: the latest 50 runs with `undone`, `can_undo` and `undo_blocked_reason`.

Audit actions: `wifi.roaming_profile.preview`, `.apply` and `.undo`. They carry the run ID, SSID, device IDs and results, never passphrases.

## Wi-Fi score, optimizer and coverage

- `GET /api/wifi/score?days=14`: whole-home Wi-Fi score, one row per UTC day (`day`, `client_hours`, `bad_hours_pct`, `ping_pong_per_100`, `drops_per_100`, `score`, `enough`). `days` is 1 to 90. The quality parts are `coverage` and `stability` (0 to 100), `speed` and `retries` (from `iw station dump`), `quality` (the weighted mean of the parts with data), `partial`, and `weakest` and `cause`. `score = bad_hours_pct + 0.5*ping_pong_per_100 + 0.5*drops_per_100`. Aggregate numbers only. Names no client. Admin or operator.
- `POST /api/wifi/optimize/preview`: starts a "Make my Wi-Fi better" preview and returns `202` with a run in `previewing`. The run reads the access points once, prepares roaming profiles for every SSID and the radio plan, and reads the Wi-Fi package from the live device. It becomes `previewed` or `failed`. Items are roaming first, then channel and power per access point. Every item has `risk: "disconnect"`, `selected: false`, a `notice`, a `status` and `changes` (`setting`, `label`, `old_value`, `new_value`, no secrets). The preview expires 10 minutes after it is ready. Nothing is written. Admin.
- `GET /api/wifi/optimize`: the 20 newest optimize runs. Admin.
- `GET /api/wifi/optimize/{id}`: one run. An expired preview reads as `expired`. A run interrupted by a restart reads as `failed`. Admin.
- `POST /api/wifi/optimize/{id}/apply`: body `{"items":[id...], "acknowledge_disconnect":true}`. Checks each selected radio against the live configuration before writing. A mismatch returns `409` with nothing written. Applies in order, one access point at a time, with a 90-second settle after each. The first failure stops the run. Radio items use the settings batch, and roaming items use the roaming run. Admin.
- `POST /api/wifi/optimize/{id}/undo`: body `{"acknowledge_disconnect":true}`. Returns `202` and undoes applied items in reverse order. `409` when another Wi-Fi change is running. Admin.
- `GET /api/wifi/coverage`: per-room coverage estimate from stored calibration fingerprints. Each room has `verdict` (`good`, `fair`, `weak`, `none`, `unknown` or `uncalibrated`), `best` AP, `aps` with median dBm, `samples`, `last_sample` and `stale`. `hints` are `calibrate` or `move_closer`. No device is contacted. Any role.
- `GET`, `POST` and `DELETE /api/wifi/calibration`: room fingerprints. Lists per floor plan room, stores the signals heard from a device now, or resets one room with `?room_id=`.

## Wi-Fi advisor, roaming tools and schedules

- `GET /api/wifi/advisor`: Wi-Fi advisor findings. `GET /api/wifi/advisor/radio-plan`: the exact radio changes the advisor would make. Admin, read-only, no device contact.
- `GET /api/wifi/roaming-learned`: SSIDs and access points learned from snapshots. Admin or operator.
- `GET /api/wifi/usteer`, `PUT /api/wifi/usteer`, `POST /api/wifi/usteer/setup`, `POST /api/wifi/usteer/tune/apply`, `POST /api/wifi/usteer/tune/{id}/undo`: 802.11k neighbour sharing (`nrsyncd`) and `usteer` steering, per-AP setup, bounded tuning and undo.
- `GET /api/wifi/schedules`: per-network on-times. `PUT /api/wifi/schedules/{ssid}` and `DELETE /api/wifi/schedules/{ssid}` save and remove them. They are written as a tagged root crontab block on each AP carrying the SSID. `POST /api/wifi/schedules/{ssid}/apply` applies now. `POST /api/wifi/schedules/{ssid}/pause` and `POST /api/wifi/schedules/{ssid}/resume` take the network off or back on. Writes are admin only.
- `POST /api/wifi/smart-home/preview`: previews the 2.4 GHz smart-home preset (WPA2, optional PMF, 802.11r and v off, DTIM 3, excluded from roaming). Body `{mode?, ssid, network?}`. `POST /api/wifi/smart-home/apply` takes the same body plus `acknowledge_reconnect: true`, which is required, and optional `disable_other_bands` (stop the 5/6 GHz copy of an existing network; off by default). Access points are changed one at a time and the run stops at the first that does not confirm. The generated password is returned once. Admin.
- `GET /api/home-assistant/api`, `PUT /api/home-assistant/api`, `POST /api/home-assistant/api/sync`, `PUT /api/home-assistant/api/anchors/{id}`, `PUT /api/home-assistant/api/areas/{id}`: Home Assistant settings (including the read-only `zigbee_hints`), a test sync, excluding an anchor device from calibration, and mapping an area to a room.

## Controlled changes

- `POST /api/devices/{id}/config-change-batches`: previews 1 to 64 curated, non-secret settings or section operations (`add_section`, `delete_section`, `edit_section`, `reorder`) across at most 16 UCI sections. Each item is `{setting, value, unlock_existing?, remove?}` or `{op, config, section?, section_type?, values?, order?}`. The body carries `base_versions` (the package-to-version map from the settings response), `acknowledge_disruption`, `confirm_name` (required for an address change) and `acknowledge_router_move` (required for the router or DHCP host).
  - Address changes must stay on the management interface, use a private unicast address that is unused, and stay out of active DHCP pools.
  - DHCP pool changes are refused on an access point that is not the DHCP host.
  - Routes and firewall rules are checked for paths that would carry management traffic off the device.
  - A change that cuts the management path is refused with a plain reason (management interface or bridge removed or emptied, last SSH listener deleted or off, SSH no longer listening on the management network, firewall zone no longer accepting SSH, Wi-Fi uplink off). The check (`managementImpact`) also rejects an address used by another device, a stored lease or a reservation, and several addresses on the management interface.
  - A batch that only touches the management path returns `impact` (plain reasons) and `clients_reconnect`; each item carries `management_path`, and apply needs `confirm_name`.
  - `network/interface` and `network/device` sections can be added, edited and deleted (a bridge's `ports` is written as a list). The guard refuses what a Wi-Fi network, DHCP server, zone, route, SSH listener or another network still uses.
  - Secret fields, raw UCI edits and management-access fields are not writable through batches.
  - Preview is metadata-only and expires after 10 minutes. A DFS channel change adds a note about the radar wait.

  Admin.
- `POST /api/devices/{id}/config-change-batches/{change}/apply`: takes an encrypted baseline snapshot, stages every value in one session, applies once with the 60-second rollback armed, and verifies over a fresh SSH connection before confirming. A management address move is verified at the new address with the pinned host key, and only then is `devices.address` updated. A DFS batch returns `202` and is polled. Other batches return `200`. Address-change batches require `confirm_name`. Admin.
- `POST /api/devices/{id}/config-change-batches/{change}/undo`: previews an undo of a settings batch. Refused when the change was superseded. Admin.
- `GET /api/devices/{id}/config-change-batches`: the latest 50 batch previews and outcomes, with curated before and after values only. Admin.
- `POST /api/devices/{id}/reserve-address/preview`: one-click reservation for an enrolled device that gets its address by DHCP. `{id}` is that device (for example an access point). The server resolves the DHCP host that serves its address, its MAC from the store (works with client tracking off) and its name, then previews an `add` on the DHCP host like the call below. Optional body `acknowledge_client_impact`, `acknowledge_duplicate_name`. Same answers as below, plus `422` when the MAC is not known yet, no DHCP host is marked, or the server cannot be told apart. Apply with `POST /api/dhcp-reservation-changes/{change}/apply`. Admin.
- `POST /api/devices/{id}/dhcp-reservations/preview`: previews adding, editing or removing one DHCP reservation on the DHCP host. Body `op` (`add`, `edit`, `remove`), then `section` or `target_ip` for edit and remove, and `ip`, optional `name`, and `macs` (1 to 4) or `from_ip`. `from_ip_prefixes` and `add_macs` are used by the guided conflict fix. Acknowledgement flags are `acknowledge_client_impact` and `acknowledge_duplicate_name`. Reads the router and changes nothing. Returns `201` with `old`, `new`, `warnings`, `client_impact`, `status` and `expires_at`. Refusals: `409` for a duplicate address or MAC, and `422` for an address outside the LAN subnets or a network, broadcast or router address. Without the client-impact acknowledgement, the answer is `409` with `code` `client_impact_ack_required`. Admin.
- `POST /api/dhcp-reservation-changes/{change}/apply`: applies a preview with a baseline snapshot, a re-read of the router, a staged `dhcp` change, `uci apply` with a 60-second rollback, and a read-back over a fresh session. Returns `applied`, `rolled_back` or `failed`. `409` if the preview expired or another change is running. Admin.
- `POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo`: previews an undo of a reservation change. Refused when superseded. Admin.
- `GET /api/devices/{id}/dhcp-reservation-changes`: the last 50 reservation changes with masked MAC hints. Admin.
- `GET /api/devices/{id}/dhcp-check`: DHCP check, with optional `?stale_days=N`. Admin.

## Addresses (IPAM)

- `GET /api/ipam`: the read-only address list. It covers subnets and DHCP pools, reservations, live leases and neighbours, conflicts and fixed-IP flags. MACs are masked. Each row has `device_guess`, and `name_suggestion` when unnamed. Administrators also get the full `macs` field per address, used by the reservation form, and a guided `fix` per conflict. A wired place from the connections store appears as `attachment`. Read-only users get no hostnames. Admin, operator or read-only.
- `PUT /api/ipam/notes/{ip}`: sets the `label` (up to 60 characters) and `note` (up to 500) for an IPv4 address. Both empty removes the entry. Stored in OpenManage only. Audited without the text. Admin.
- `GET /api/ipam/free?subnet=<cidr>&from=&to=`: the first free address outside the DHCP pool. A hint only. Nothing is reserved.
- `GET /api/ipam/queue`: the "Check my addresses" list, ordered by harm. Each item has `source` (`conflict`, `dhcp` or `pool`), `rank`, `severity` (`problem`, `warning` or `advice`), `title`, `message`, `device_id`, and the matching `conflict`, `card` or `pool` object. Built from the store only. A `conflict` and a DHCP `card` carry `holders`: the devices behind the address (name, maker guess, masked MAC, Wi-Fi access point, network, band and signal, or the stored wired port, last seen, `client_id` for the detail drawer). Hidden from roles that cannot see names. DHCP cards and conflict fixes are admin only. Also returns hidden items as `skipped`.
- `POST /api/ipam/queue/dismiss`: body `{"id":"<item id>","mode":"skip"|"later"}`. Hides one item for the caller. `skip` lasts until restored; `later` lasts seven days. Writes a `dismissal` user fact. Read-only users' choices last only for the current visit.
- `POST /api/ipam/queue/restore`: body `{"id":"<item id>"}`. Makes the item visible again. A no-op if nothing is hidden.
- `GET /api/ipam/pool-suggestions`: one DHCP pool suggestion per router network, from the saved snapshot and last client poll. `status` is `suggest`, `ok` or `none`. Read-only. Apply it through the reservation preview with `op: "pool"`, `interface`, `pool_start` and `pool_limit`.
- `GET /api/ipam/plan`: the address plan. Returns `roles` for everyone. Administrators and operators also get `tagged`, `proposals` and `suggestions`.
- `PUT /api/devices/{id}/ipam-plan/roles/{name}`: body `start`, `end`. `400` for an invalid or overlapping range, `409` for an overlap or more than 12 roles, `404` when the device is not a DHCP host. `DELETE` on the same path removes the role and its tags. Admin.
- `PUT /api/devices/{id}/ipam-plan/tags`: body `ip`, `role` (empty removes the tag). Stores a digest of the MAC. Admin.
- `GET /api/ipam/plan/auto`: automatic address-plan rules for each DHCP host, the latest 100 automatic changes and `daily_cap`. Admin or operator. `403` for read-only.
- `PUT /api/devices/{id}/ipam-plan/auto`: body `enabled`, `notify_destination_id`. Only on a DHCP host. Auto mode reserves a tagged client's current address when it is already inside its role range. It never moves a device. Audited as `ipam.plan.auto_set`. Admin.
- `DELETE /api/ipam/plan/auto-changes/{id}`: clears a failed or rolled-back change so the rule can try again. `409` if the change is applied or in flight. Audited as `ipam.plan.auto_forget`.
- `GET /api/ipam/auto`: the automatic conflict rules for each DHCP host, the latest 100 changes and `daily_cap`. Admin or operator.
- `PUT /api/devices/{id}/ipam-auto-rule`: body `enabled`, `action` (`reservation`, the default, or `pool_exclusion`), `notify_destination_id`. Admin.
- `POST /api/ipam/auto-changes/{id}/undo`: undoes an applied automatic change through the reservation workflow. Optional `acknowledge_client_impact`. Admin.
- `POST /api/ipam/auto-changes/{id}/rearm`: forgets an undone, failed or rolled-back item so the rule can act on it again. Audited. Admin.
- `GET /api/ipam/stale-rules`: the opt-in stale-reservation rule for each DHCP host, with `daily_cap` and `grace_hours`. Off by default. Admin or operator.
- `PUT /api/devices/{id}/ipam-stale-rule`: body `enabled`, `days` (7 to 730), `notify_destination_id`. Audited as `ipam.stale_rule.update`. Admin.

## Device backups and restore

Backups are `sysupgrade -b` archives. They are encrypted and bound to the device. The last five are kept per device. The backup taken before a firmware flash is pinned.

- `POST /api/devices/{id}/backups`: captures a backup.
- `GET /api/devices/{id}/backups`: lists backups.
- `DELETE /api/devices/{id}/backups/{backup}`: deletes one backup.
- `POST /api/devices/{id}/backups/{backup}/download`: returns the decrypted archive. No password re-check; the session and role are enough. The call is audited. Admin.
- `GET /api/devices/{id}/backups/{backup}/restore-preview`: read-only; returns the archived LAN address and proto, the managed address and `address_differs`, so the restore dialog can warn first. Same roles as restore.
- `POST /api/devices/{id}/backups/{backup}/restore`: restores an archive to the same device and board. Requires the signed-in user's `password` and the typed device name. The device reboots in the background. Admin.
- `GET /api/devices/{id}/restores`: restore history.

## Firmware

- `POST /api/devices/{id}/firmware-inventory`: reads the release, packages, custom feeds (credentials stripped), keep list and free space. Writes nothing to the device.
- `GET /api/devices/{id}/firmware-inventory`: the newest stored inventory, or `null`. Any role.
- `GET /api/devices/{id}/firmware-plan?version=`: the upgrade plan for one release. Needs a stored inventory and the build server enabled. Admin or operator.
- `GET /api/firmware/releases`: releases from the build server, newest first. Admin or operator.
- `GET /api/firmware/settings`: the build server setting. Any role. `PUT /api/firmware/settings` changes it. Admin.
- `POST /api/devices/{id}/firmware-upgrades`: starts preparing an upgrade. It builds the image, checks its hash, takes and pins a backup, stages the image in `/tmp` and runs `sysupgrade -T`. Returns at once. Nothing is flashed yet.
- `GET /api/devices/{id}/firmware-upgrades`: the newest upgrade jobs for a device. Admin or operator.
- `POST /api/devices/{id}/firmware-upgrades/{job}/cancel`: stops a job that is preparing or ready.
- `POST /api/devices/{id}/firmware-upgrades/{job}/flash`: starts the flash of a ready job. Requires `confirm_name` (the device name) and `acknowledge_warnings` when the plan has warnings. Returns at once. The server never sends a second flash for the same job. Admin.
- `POST /api/devices/{id}/firmware-upgrades/{job}/acknowledge`: records that a person reviewed the outcome, which releases the pinned backup. Admin or operator.
- `GET /api/devices/{id}/firmware-stock-diff`: compares the newest inventory with the official image for the release. Needs the build server enabled. Admin or operator.
- `POST /api/package-sources/{id}/check-update`: checks whether a confirmed GitHub-release package source has a newer release. Returns `up_to_date` or `newer` with a link. Registers nothing. Admin.

### Staged firmware rollout

Campaigns are metadata until an administrator starts them. Each device still needs its own flash confirmation. Design: [firmware](dev/design/firmware.md).

- `GET /api/firmware/hardware-qualifications`: qualification records. Any role.
- `POST /api/firmware/hardware-qualifications`: records physical-hardware evidence for one board, model and release. A record qualifies for 365 days. VM and container results never qualify. Admin.
- `GET /api/firmware/rollouts`, `GET /api/firmware/rollouts/{rollout}`: campaigns and their members. Admin or operator.
- `GET /api/firmware/rollouts/{rollout}/qualification-status`: whether each hardware and release group has a current qualification. Any role.
- `POST /api/firmware/rollouts`: creates a draft with one canary and ordered batches. Admin.
- `POST /api/firmware/rollouts/{rollout}/preview`: computes and stores each member's plan with a digest. Admin.
- `POST /api/firmware/rollouts/{rollout}/start`: starts a previewed campaign once the qualification and plan checks pass. Admin.
- `POST /api/firmware/rollouts/{rollout}/devices/{device}/prepare`: prepares one member's plan. Admin.
- `POST /api/firmware/rollouts/{rollout}/advance`: moves to the next batch once every device in the current one is done and acknowledged. Admin.
- `POST /api/firmware/rollouts/{rollout}/pause`, `POST /api/firmware/rollouts/{rollout}/resume`, `POST /api/firmware/rollouts/{rollout}/cancel`: pause, resume or cancel. Cancel is refused once a device job has started. Pausing does not cancel a flash already sent. Admin.

## Software sources and package operations

Package files are registered as sources. An administrator reviews and confirms each one before use. Installs, removals and reinstalls never run as a side effect of a flash or an edit to a package set. Each one is started by an administrator with a typed confirmation.

- `GET /api/package-sources`: registered sources. Operators see confirmed sources only. Admin or operator.
- `POST /api/package-sources`: registers a pending source from a multipart `file` or a GitHub release link. Admin.
- `POST /api/package-sources/{id}/confirm`: confirms a pending source by repeating its SHA-256. Admin.
- `DELETE /api/package-sources/{id}`: deletes a source that no revision or install depends on. Admin.
- `GET /api/devices/{id}/package-set`, `PUT /api/devices/{id}/package-set`: reads the desired package set and its revisions (any role), or saves a new immutable revision (admin). No device contact.
- `POST /api/devices/{id}/package-set/revisions/{revision}/restore`: creates a new revision copied from an older one. Admin.
- `GET /api/devices/{id}/package-installs`, `POST /api/devices/{id}/package-installs`: recent installs, or installs one confirmed source. The request repeats the device name and acknowledges that install scripts run as root. Admin.
- `GET /api/devices/{id}/package-removals`, `POST /api/devices/{id}/package-removals`: recent removals, or removes one user-installed package. Repeats the exact package name and device name and sets `apply_now`. Admin.
- `GET /api/devices/{id}/wifi-package`: a live, read-only preview of a full Wi-Fi package upgrade: the installed build, target, free space, checks and `also_upgraded` (the packages the new dependency set adds or upgrades). Admin. Design: [firmware](dev/design/firmware.md).
- `GET /api/devices/{id}/wifi-package-upgrades`, `POST /api/devices/{id}/wifi-package-upgrades`: recent upgrades, or starts one. Repeats the device name and sets `apply_now`, `acknowledge_wifi_restart` and `acknowledge_extra_packages`. The last is required when the job's fresh check finds dependency drift. Admin.
- `POST /api/devices/{id}/wifi-package-upgrades/{upgrade_id}/cancel`: stops an upgrade that has not started its swap.
- `GET /api/devices/{id}/package-reinstalls`: packages the device lacks that have a confirmed fitting source. Admin or operator.
- `GET /api/devices/{id}/package-reinstall-batches`, `POST /api/devices/{id}/package-reinstall-batches`: the last five batches, or starts one for the listed `source_ids`. The request sends `confirm_name` and `acknowledge_scripts`. The server recomputes the list and returns `409` if it differs. Admin.
- `GET /api/maintenance-ops`, `GET /api/devices/{id}/maintenance-ops`, `POST /api/devices/{id}/maintenance`: lists and runs named maintenance operations. A device lists only operations its running services support. Otherwise `409`. Only `factory_reset` needs `admin_password` (the caller's own password).

## Network and VLANs

VLAN discovery and planning are read-only until an administrator applies a plan. Design: [VLANs](dev/design/vlans.md).

### Topology and links

- `GET /api/network/topology`: the topology page model from the store, with no SSH. Each device has `status` (`ready`, `unsupported` or `unreadable`), `reason`, `release`, `switch` (`dsa`, `swconfig`, `bridge` or `unknown`), `ports`, `wan_ports` (Internet ports outside the LAN bridge), `vpn_ifaces` (seen tunnels), `vlans`, `networks`, `warnings`, `read_at` and `offline`. Each link says which device and port an access point was seen behind, with a masked MAC hint. Any role.
- `GET /api/network/link-events`: the newest 50 port link changes (up, down, speed) between stored reads, kept 30 days. Same roles as the topology.
- `POST /api/network/topology/refresh`: reads every enrolled device live, three at a time, within 20 seconds. Stores the configuration and observations, records link evidence and runs the connections resolver. Admin. The raw export never leaves the server.
- `GET /api/network/links`: one row per node uplink: `{child_kind, child_id, child_port, parent_kind, parent_id, parent_port, medium, state, confidence, source, first_seen, last_seen, updated_by?}`. `state` is `confirmed`, `inferred`, `conflict` or `unknown`. No SSH. Any signed-in role.
- `PUT /api/network/links`: body `{child_kind (device|switch), child_id, child_port, parent_kind (device|switch|internet), parent_id, parent_port, medium}`. Refuses loops, unknown nodes and a router with an uplink. Saves a confirmed link. Audited as `network.link.set`. No device is contacted. Admin.
- `DELETE /api/network/links/{kind}/{id}`: clears a user-set link. Inferred rows belong to the resolver and stay. Audited as `network.link.clear`. Admin.
- `POST /api/network/probe`: one active port probe. Sends one frame from each device's bridge and reads the other devices' forwarding tables. Records `source=probe` evidence. At most once every five minutes (`429`). Refused while a selected device is busy. Writes one `network.probe` audit line with counts only. Admin or operator.
- `GET /api/network/switches`, `POST /api/network/switches`, `PATCH /api/network/switches/{id}`, `DELETE /api/network/switches/{id}`: a manual inventory of external switches with `name` (unique, case-insensitive), optional `address`, `port_count` (0 to 128) and `notes`. Each row shows its uplink from the switch's own confirmed link. An uplink must name another switch in the list. A duplicate name is `400`. Reads: any role. Writes: admin. Audited as `network.switch.create`, `.update` and `.delete`.

### VLAN plans and applies

- `POST /api/network/vlan-plan`: a read-only plan for one new VLAN. Body `preset` (`guest`, `iot`, `cameras` or `custom`), optional `name`, `vlan_id`, `subnet`, `internet`, `lan_reach`, `lan_reaches`, pinholes (`home_assistant_ip`, `nvr_ip`, `nvr_ports`, `extra_pinholes`) and service lists `dns_servers`, `ntp_servers` and `dhcp_servers` (up to 8 each). Returns `name`, `vlan_id`, `subnet`, `gateway`, `findings` (`blocker`, `warning` or `note`), `devices` and `switches`. Each device has a status (`ready`, `unchanged` or `blocked`) and `changes` in `{path, kind, old, new}` form. Firewall rules follow the preset table: locked router input, and pinholes only to the listed addresses and ports. Nothing is stored or written. Admin only.
- `POST /api/guest-network/preview`: wraps the guest VLAN plan with the guest wizard's gates. Returns `ready`, `refusal`, `alternative`, `steps` and `skipped`. Nothing is stored or written. Admin only.
- `POST /api/network/vlan-path-tests/preview`: checks a temporary tagged path. Body `vlan_id` and optional `ap_device_id`. Returns a test with `status` (`previewed` or `blocked`), the two temporary diffs and `expires_at`. Admin only. Nothing is written.
- `POST /api/network/vlan-path-tests/{id}/run`: starts a previewed test. Re-reads both devices. Applies temporary sections on the router and one AP with rollback timers (router 120 seconds, AP 90 seconds). The router pings over the VLAN, both devices roll back, and read-backs confirm the cleanup. Returns `202`. Audited as `vlan.path_test` without values.
- `GET /api/network/vlan-path-tests`: the latest 20 tests with `status` (`previewed`, `running`, `passed`, `failed`, `blocked`) and `cleanup`. A `running` row older than four minutes is marked `failed`. Admin only.
- `POST /api/network/vlan-applies/preview`: stores the router part of a plan as ordered UCI operations plus the exact inverse. Body as `POST /api/network/vlan-plan`. Returns an apply run with `ops`, `undo_ops`, `changes` and `expires_at` (10 minutes). Admin only.
- `POST /api/network/vlan-applies/{id}/apply`: applies a previewed router run. Checks stored package digests, takes a baseline snapshot, arms a 60-second rollback, verifies each operation over a fresh export and confirms. Returns `202`. Audited as `vlan.router_apply`.
- `POST /api/network/vlan-applies/{id}/undo`: replays the stored inverse. Accepts only an `applied` run whose digests still match. Admin.
- `GET /api/network/vlan-applies`: the latest 20 applies and undos. A live row older than five minutes is marked `failed`. Admin only.
- `POST /api/network/vlan-ap-applies/preview`: extends an applied router run to one AP. Body `router_run_id` and `ap_device_id`. Network-package operations only. Admin only.
- `POST /api/network/vlan-ap-applies/{id}/apply`, `POST /api/network/vlan-ap-applies/{id}/undo`: apply or undo one AP. Same guard, rollback and read-back as the router apply. Audited as `vlan.ap_apply`.
- `GET /api/network/vlan-ap-applies`: the latest 20 AP applies and undos.
- `POST /api/network/vlan-ssid-applies/preview`: adds a **new** SSID to an applied AP run. Body `ap_apply_id`, `ssid`, and optional `passphrase` (blank generates one). Returns the changes with the key redacted. A generated passphrase is returned once.
- `POST /api/network/vlan-ssid-applies/{id}/apply`, `POST /api/network/vlan-ssid-applies/{id}/undo`: require `acknowledge_reconnect: true`. Use the same rollback and read-back. The sealed key is used only while staging. Audited as `vlan.ssid_apply`.
- `GET /api/network/vlan-ssid-applies`: the latest 20 runs.

### Feature gates and VLAN phase 2

- `GET /api/feature-gates`: admin only. Returns `{vlan2, ap_only, guest_bot_create}` so pages can show "Not available" with a reason.
- `POST /api/network/vlan2/mdns/preview`: adds a 5353/udp rule and an Avahi configuration edit to an applied router run. Limited to the LAN and the chosen network. Refused if `avahi-daemon` is not installed. Guest and isolated presets are refused.
- `POST /api/network/vlan2/mdns/install-avahi`: installs `avahi-nodbus-daemon` from the device's feeds. Body `router_run_id`, `confirm_name`. Audited as `device.avahi.install`. Never run by the preview.
- `POST /api/network/vlan2/ap-guest/preview`: plans a guest network on an access point. Body `ap_device_id`, `name`, optional `subnet` (default `192.168.99.0/24`), `ssid`, optional `passphrase` and `acknowledge_reconnect`. Refused unless the AP's link is `wifi_backhaul`. Creates an address-less guest bridge, a DHCP pool, NAT and a firewall zone that blocks the home LAN and other private ranges.
- `POST /api/network/vlan2/runs/{id}/apply`, `POST /api/network/vlan2/runs/{id}/undo`, `GET /api/network/vlan2/runs`: apply, undo and list VLAN phase 2 runs. Stored in `vlan2_runs`. Audited as `vlan2.mdns` or `vlan2.ap_guest`. Admin only.

## Floor plan and Wi-Fi clients

- `GET /api/floor-plan`, `PUT /api/floor-plan`: the floor-plan layout. It holds up to six floors, rooms with optional `group`, AP placements and doors (`kind` `doorway`, `door` or `glass`, with a `floor` ID). Rooms must not overlap on a floor. `PUT` is admin or operator. With the Home Assistant link on, `GET` also returns `room_hints`.
- `GET /api/floor-plan/reach?band=5|2.4&floor=<id>`: estimated reach per placed access point for one band and floor. Three levels: `strong` (-65 dBm), `usable` (-75) and `weak` (-82). Doors and walls use their own losses. Read-only. Never contacts a device.
- `POST /api/floor-plan/reach/readings`: body `{"scan":false}`. Reads what each AP hears from the others, one device at a time, and stores it for the fit. The default is passive. `"scan":true` is an active scan that runs only when the radio is idle. Up to 8 APs per call. Admin or operator.
- `GET /api/floor-plan/image`, `PUT /api/floor-plan/image`, `DELETE /api/floor-plan/image`: the background picture. `PUT` is admin or operator.
- `GET /api/wifi-clients`: connected and recently seen clients. Tracking is opt-in. Each client has `device_id`, `estimated_device_id`, `placement_confidence` (`high`, `medium`, `low` or `associated-only`) and `signals`. `interface_label` gives the SSID and band. Names and masked MAC hints only. Any role.
- `GET /api/wifi-clients/status`: each AP's latest poll outcome. Held in memory, so empty until the first poll.
- `PATCH /api/wifi-clients/{id}`: sets a label or hides a client. Admin or operator.
- `POST /api/wifi-clients/{id}/kick`: disconnects one connected client now. Body `{ban_seconds}` (0 to 3600, default 0; only sent by a later Block device). Sends hostapd `del_client` (deauth, reason 5) on the AP and interface the store lists; falls back to `hostapd_cli deauthenticate` when there is no ubus object and no ban. 409 when the client is not connected. 20 a minute per user. Audited with the masked MAC hint. Admin or operator. The client may rejoin at once.
- `GET /api/wifi-clients/{id}/diagnosis`: a read-only diagnosis from stored state: current AP and room, signal, roams, ping-pong roams, drops and whether the latest poll had a lease. Returns `verdicts` (`far_ap`, `weak_signal`, `many_drops`, `ping_pong`, `no_lease` or `ok`) with evidence and one `next`. No SSH. Any role.
- `GET /api/wifi-clients/{id}/signal?range=24h|7d`: hourly signal history from `wifi_signal_hourly`, at most 168 points `{hour, median_dbm, min_dbm, max_dbm, link_rate_mbps, retry_pct, samples}`. Store only, cached 60 seconds. Any role.
- `GET /api/wifi-clients/{id}/roams`: the newest 50 roams inside `roam_history_days` with `roam_count`, `roams_per_day`, `ping_pong_count`, `drops`, `time_on_ap` and `excluded`. Store only. Any role.
- `GET /api/wifi-clients/{id}/steering`: the newest 50 5 GHz steering decisions for the client `{at, access_point, decision, reason, signal_dbm}`. `decision` is `accepted`, `refused`, `no_answer`, `failed`, `skipped` or `on_5ghz`. Any role; API tokens may read it.
- `GET /api/wifi-clients/{id}/usage?days=7|30`: daily up and down bytes from the usage tables (at most 30 rows) with today, total and peak hour. `source` is `nlbwmon`, `wifi` or `none`. Store only. Admin or operator (same as `GET /api/usage/clients`).
- `GET /api/wifi-clients/{id}/sites?days=1|7`: the client's top sites (main domain only) from the opt-in site history, with `enabled` and `excluded` flags. Each row has `kind` `name`, `owner` (only the company holding the address is known) or `unnamed`; raw addresses are never returned. `days=1` covers today and yesterday (UTC). Empty and `enabled=false` while the setting is off. Admin or operator.
- `PUT /api/wifi-clients/{id}/sites/exclude`: body `{excluded}`. Stops recording sites for one client and removes its rows when turned on. Admin.
- `DELETE /api/usage/sites`: clears all stored site history. Admin.
- `DELETE /api/wifi-clients`: deletes every tracked client, its last location and its history. Admin.
- `GET /api/wifi-client-events`: association history (connect, roam, disconnect with RSSI), newest first.
- `GET /api/wifi/room-stays?from=&to=&client=`: time spent per room and per device, with one client's timeline when `client` is set. Masked hints only. Any role.
- `GET /api/internet-health?range=1h|24h|7d&device=<id>`: minute-ping history of the router (delay, loss, jitter to the gateway, 1.1.1.1, 9.9.9.9), bucketed, plus stored speed tests (`speed` in range, `speed_recent` last 5), `outages` (start, end, seconds, ongoing, `cause`), `summary` (uptime, loss, median, p95, jitter, 7-day baseline, last reading) and `wan` (stored network check facts, or null). Each bucket also has `lo` and `hi`. Store only. Operator and admin.
- `PUT /api/internet-health`: body `{enabled}`; turns the minute pings on or off. Admin.
- `GET /api/usage?hours=24`: per-interface byte counters, 1 to 720 hours. Returns `{enabled, hours, collecting, interfaces}`. Each interface has `rx_bytes`, `tx_bytes`, an hourly `series`, a friendly `label` and its `clients`. A wired client's `attachment` describes where it is plugged in. Operator and admin. Collection needs `usage_tracking_enabled`.
- `GET /api/usage/clients?hours=24`: the top 100 Wi-Fi clients by bytes. Needs client tracking and usage tracking. Operator and admin.
- `GET /api/usage/devices?hours=24`: the top 100 devices by Internet bytes, from nlbwmon on the WAN router. `available` is false when no WAN router has nlbwmon. Read-only on the device. Operator and admin.
- `GET /api/usage/flows`: live connections from the WAN router, read once over `/proc/net/nf_conntrack`. Admin only. Stores only site history, when that is on. Each destination has `dst_name` or, without one, `owner`. Groups flows by source device, with at most 50 devices and 10 destinations each. `accounting:false` means only connection counts are meaningful. Each view is audited as `usage.flows.view` without addresses. Cached for 10 seconds.
- `DELETE /api/usage`: deletes all stored usage data. Admin.
- `GET /api/dns-server`, `PUT /api/dns-server`: optional read-only AdGuard Home or Pi-hole 6+ connection (`url`, `username`, `password`) for site names. `PUT` tests it before saving; an empty `url` removes it. The password is stored encrypted and never returned. Private or loopback addresses only. Admin.
- `GET /api/home-assistant`, `PUT /api/home-assistant`, `POST /api/home-assistant/test`: opt-in Home Assistant MQTT room counts. Credentials are write-only. Admin only. Design: [Wi-Fi](dev/design/wifi.md).

## Country blocking

Network-wide country blocking on the main router. OpenManage keeps the country list in `geo_blocks`; the router gets runtime nftables rules only. Admin only. Design: [geo-block](dev/design/geo-block.md).

- `GET /api/geo/countries`: the embedded DB-IP Lite IPv4 country list with names and centroids, plus `attribution`, `attribution_url` and `source` (database month). Store-free.
- `GET /api/geo/blocks`: the stored block list for the main router, with `available`, `router_id`, `router_name`, `blocks`, `attribution`, `attribution_url` and `source`. Store only.
- `POST /api/geo/blocks/preview`: body `{country_code, block}`. Returns `country_code`, `country_name`, `block`, `cidr_count`, `ruleset_bytes`, `active_after`, `warnings`, `requires_ack`, `attribution`, `attribution_url` and `source`. Reads the store and the embedded database only; never touches the router.
- `POST /api/geo/blocks/apply`: body `{country_code, block, acknowledge}`. `acknowledge: true` is required to block. Applies the runtime rules to the main router, reads them back, then saves the list and audits. Restores the previous chain when the write or read-back fails. Returns `{detail, blocks}`.
- `POST /api/geo/blocks/reapply`: sends the stored list to the main router again, for example after a reboot cleared the runtime rules. Returns `{detail, blocks}`.

## Wi-Fi users and RADIUS

Wi-Fi (network) users are separate from OpenManage logins. Setup is in [radius](radius.md).

- `GET /api/network-users`, `POST /api/network-users`: list and create Wi-Fi users. `PATCH /api/network-users/{id}` and `POST /api/network-users/{id}/password` change one. Admin.
- `GET /api/radius`: listener and certificate status. Admin.
- `PUT /api/radius/enabled`: turns the listener on or off (`{"enabled": true}`). Refused while `OPENMANAGE_RADIUS_LISTEN` is set. Admin.
- `PUT /api/radius/settings`: saves the OpenManage LAN address that APs send RADIUS requests to. Admin.
- `GET /api/radius/ca.pem`: downloads the RADIUS CA. `GET /api/radius/apple-profile`: generates the Apple Wi-Fi profile. Both admin.

## Guest Wi-Fi

Design: [guest Wi-Fi](dev/design/guest-wifi.md).

- `GET /api/guest-wifi`: guest Wi-Fi groups. Any role.
- `GET /api/devices/{id}/wifi-repair?radio=radio1`: who a radio restart would disconnect (`known`, `clients`). `known` is `false` when it cannot be told. Admin or operator.
- `POST /api/devices/{id}/wifi-repair`: restarts that one radio (`{radio}`) and reads back whether it broadcasts. No setting changes. Returns `status` (`repaired`, `checking` for a radar check, `still_off`, `busy`, `skipped`, `failed`) and `detail`. Audited as `device.wifi_repair`. Admin or operator.
- `GET /api/wifi-repair/settings` (any role), `PUT` (`{automatic}`, admin): whether OpenManage restarts a dead radio by itself when nobody is connected on it. On by default.
- `GET /api/wifi-listen/settings` (any role), `PUT` (`{automatic}`, admin): whether access points listen for each other. On by default.
- `GET /api/devices/{id}/guest-wifi`: guest networks in the latest snapshot (UCI network `guest*`, or the guest label). Never returns a passphrase. Admin or operator.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg`: a join QR code as SVG, `Cache-Control: no-store`. Each fetch is audited without the passphrase. Nothing is served if the audit write fails. Admin or operator.
- `POST /api/devices/{id}/guest-wifi/{section}/send`: sends the guest QR as a PNG to a Telegram or Discord destination. Body `destination_id`, `confirm_passphrase_leaves_network` (must be `true`), and optional `include_passphrase_text`. 10 sends per user per hour (`429`). Audited as `guest_wifi.qr_sent`, including failed attempts. Admin or operator.
- `GET /api/devices/{id}/guest-pass`: guest pass preview (including radio band labels). Never writes.
- `POST /api/devices/{id}/guest-pass/enable`: enables temporary guest passes on matching guest Wi-Fi sections (`{ssid?, section?}`) by initializing the `0644` key file under `/etc/hostapd/` and applying WPA2-PSK, PMF off, and `wpa_psk_file` through the safe change batch pipeline. Admin.
- `POST /api/devices/{id}/guest-pass/install-utils`: installs `hostapd-utils` on the device via a typed package operation and refreshes its stored package list. Admin.
- `POST /api/devices/{id}/guest-pass-keys`: adds a temporary key to the guest network, with `section` and `lifetime` (`10m` to `720h`). Returns the key once with `id`, `ssid`, `key` and `expires_at`. Requires WPA2-PSK, PMF off and a key file on the network. `GET /api/devices/{id}/guest-pass-keys` lists up to 50 keys without key material. `GET /api/devices/{id}/guest-pass-keys/{key}` shows the key again while active. `DELETE /api/devices/{id}/guest-pass-keys/{key}` removes it now. At most 10 live keys per device. Expired keys are removed once a minute. Keys are sealed at rest and never logged. Admin or operator.
- `GET /api/devices/{id}/guest-pass-keys/{key}/qr.svg`: the key's QR code. `POST /api/devices/{id}/guest-pass-keys/{key}/send`: sends it to a chat.
- Temporary guest keys are enabled by default; set `OPENMANAGE_GUEST_PASS_KEYS=0` (or `false`, `no`, `off`) to disable them (routes return `404`).
- `POST /api/guest-wifi/shared`: previews a shared guest network on several devices. Body `{ssid, passphrase, device_ids}`. Plans one new interface per enabled radio, with client isolation on and WPA2-PSK. The passphrase is sealed under the run, never in the run row or the audit log. Admin.
- `POST /api/guest-wifi/shared/{run}/apply`: applies the network on each ready device, access points first, stopping at the first failure. Body `{acknowledge_disruption: true}`. Admin.
- `POST /api/guest-wifi/shared/{run}/undo`: removes the created sections and the sealed passphrase. Only the newest run in effect can be undone. Admin.
- `GET /api/guest-wifi/shared/runs`: the last 20 shared guest runs with per-device status. Admin.

### Chat destinations and the guest bot

- `GET /api/chat-destinations`: destinations (`id`, `kind`, `label`, `disabled`, `created_at`), never credentials. Admin or operator.
- `POST /api/chat-destinations`: adds a `telegram` destination (`bot_token`, `chat_id`) or a `discord` destination (`webhook_url`), with `label`. Admin.
- `PATCH /api/chat-destinations/{id}`: changes `label`, `disabled`, `accept_commands`, `bot_key_text` or the credentials. `accept_commands` and `bot_key_text` are Telegram only. Admin.
- `DELETE /api/chat-destinations/{id}`: removes one (`204`). Admin.
- `POST /api/chat-destinations/telegram/find-chats`: lists chats that recently messaged a bot, to help pick a chat ID. Body `bot_token` or `destination_id`. Returns up to 20 `{chat_id, type, title}`. 10 per user per hour. Audited as `chat_destination.find_chats`. Admin.
- `GET /api/bot-chats/{destination}`: the allowlist for one Telegram destination, with the chat ID masked. Admin.
- `POST /api/bot-chats/{destination}`: adds a chat with `chat_id`, `role` (`qr_only` or `qr_and_create`) and `label`. At most 20 per destination. Audited as `guest_bot.chat_add` without the ID. Admin.
- `DELETE /api/bot-chats/{destination}/{chat}`: removes one allowlist entry (`204`). Audited as `guest_bot.chat_remove`. Admin.
- `GET /api/guest-bot`: the kill-switch status `{killed, enabled_destinations, allowed_chats, running_pollers}`. Admin.
- `PUT /api/guest-bot`: body `{killed}`. Turning it on stops every bot poller and removes live bot-created keys at once. Audited as `guest_bot.kill_switch`. Admin.
- `GET /api/guest-bot/devices`, `PUT /api/guest-bot/devices`: per-device opt-in for bot-created guest networks. `PUT` takes `{device_id, allow_create}`, off by default. Audited as `guest_bot.device_optin`. Admin.
- `GET /api/guest-bot/networks`: live bot-created networks. `DELETE /api/guest-bot/networks/{id}` removes one now. Audited as `guest_bot.network_removed`. Admin.

The inbound bot accepts Telegram commands from allowlisted chats only:

- `/guestqr` returns the standing guest QR.
- `/guestqr <lifetime> [ssid]` creates a temporary key (10 minutes to 720 hours). It needs `qr_and_create` and the temporary-key setting.
- `/guestnetwork [<name>]` (also `/guestnet`) creates a shared guest network on an opted-in device, capped at two live networks per device. Removed after 4 hours unused, or 24 hours at most.

Five commands per hour per chat. Over-limit commands get no reply. The standing passphrase is never sent as text. A temporary key is sent as text only when `bot_key_text` is on. Audited as `guest_bot.command` with the chat ID, command and result, never message text or key material.

## Status, settings and logs

- `GET /api/devices/{id}/activity`: recent activity for one device.
- `GET /api/devices/{id}/nrsyncd`: whether `nrsyncd` is installed and running.
- `GET /api/devices/{id}/status`: the last stored status summary (routes, connections, firewall counters, process count). `POST /api/devices/{id}/status/read` runs a user-started read that refreshes it. Uses fixed commands. Admin and operator. The snapshot also lists `services` (init scripts that use rc.common: name, enabled, running, locked).
- `GET /api/devices/{id}/health-detail`: the stored resource detail (memory, load, flash, hottest temperature in °C and the sensor limit when the kernel exposes one) and when it was read. `{detail: null}` before the first read. Admin and operator. No device call. The scheduled check and **Check health** refresh it. `GET /api/devices` and `GET /api/network-state` add `temperature_c` and `temperature_limit_c` for online or degraded devices read in the last 2 hours (admin and operator).
- `POST /api/devices/{id}/services`: body `{"name","action"}` with action `start`, `stop`, `restart`, `reload`, `enable` or `disable`. Admin only. Audited before it runs, refused while the device is busy, rate limited. `network`, `dropbear` and boot scripts refuse stop, restart and disable; `firewall` refuses stop and disable. Returns the service state read back from the device.
- `GET /api/devices/{id}/tasks`: the stored summary of scheduled tasks (cron jobs with commands masked, whether cron runs, device clock), the startup script (exists, size, hash) and the scripts found in `/root`, `/usr/local/bin`, `/etc/scripts` and `/opt`. Admin and operator. No device call.
- `POST /api/devices/{id}/tasks/read`: user-started read that refreshes that summary and returns the live crontab text and hash for the editor. Admin only.
- `POST /api/devices/{id}/tasks/cron`: body `{"op":"add"|"update"|"delete"|"raw", ...}`. Add and update take `schedule` (five numeric fields) and `kind` (`service` with `name` and `action`, `script` with `path`, `reboot`, or `custom` with `command`). Delete and update take the `id` from the last read. Raw takes `raw` and `expect_hash`. `custom` and `raw` need `confirm_name` (the device name); lines that look dangerous return `422` with `risks` until `ack_risks` is true. Admin only. Audited first; the file is backed up on the device, replaced, read back and restored if the read-back differs. Lines inside the Wi-Fi schedule block are refused.
- `POST /api/devices/{id}/tasks/startup/read`: the text of `/etc/rc.local` and its hash, never stored. Admin only.
- `POST /api/devices/{id}/tasks/startup`: body `{content, expect_hash, confirm_name, ack_risks}`. Syntax-checked on the device with `sh -n` before it is saved; backed up, replaced, read back. Admin only.
- `POST /api/devices/{id}/status/logs`: one scrubbed, capped read of the system or kernel log (`{kind, search, level, lines}`, up to 500 lines). Never stored. Admin, and operators only when `logs_for_operators` is on.
- `GET /api/status/settings`, `PUT /api/status/settings`: the global `logs_for_operators` setting. Any role reads it. Admin writes it. Audited.
- `GET /api/settings/best-practice`: best-practice checks from stored snapshots. Admin.
- `POST /api/settings/best-practice/dismissals`, `DELETE /api/settings/best-practice/dismissals`: dismiss or restore one finding. Audited. No device change.
- `POST /api/settings/best-practice/fix`, `POST /api/settings/best-practice/undo`: store a normal settings-batch preview from a live read. Nothing is written until the batch is applied.

## Not built

- The Wi-Fi quality word (`good`, `fair`, `poor`) on the client diagnosis and client list is not built. The score's cut-offs wait for review.
- Wi-Fi radar and DFS state in the auto-channel view is not built.
- Router setup (`POST /api/devices/{id}/router-setup-probe` and router applies) is built but switched off in this build.
- Swconfig VLAN support is built but switched off in this build. No routes are documented for it.
