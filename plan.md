# OpenManage implementation plan

This is the roadmap and source of truth for sequencing work. Keep it short and update it when a milestone changes. Prefer small, reversible pull requests over broad rewrites.

## Product direction

Build a lightweight, self-hosted control plane for OpenWrt, inspired by useful OpenWISP concepts but implemented around Go, PostgreSQL, and a React/TypeScript UI. Keep the default deployment small; do not add Redis or another service unless a demonstrated requirement justifies it.

Production target: Docker Compose inside a Proxmox LXC. WSL2 is the test environment (the OpenWrt lab, the restore drill, and the [home setup guide](docs/home-setup.md)), not the production host.

## Priority (agreed 2026-10-22, updated 2026-10-23)

Hardening (Sections 0 and 1) and the operations engine, read-only configuration, and first controlled write (Sections 2 and 3) are largely done. Built-in RADIUS (Section 7) is an optional advanced feature that is already built; no further RADIUS work is planned for now (decided 2026-10-24). The next product work is pushing normal Wi-Fi password settings (Section 9), on top of the hostname write and user management already in place. After Section 9, the simple homelab IPAM module (Section 11) is next. The device location map (Section 8) continues in parallel. Remaining safety-audit items, alerts, and the deferred items below come after these. PRs that do not map to a roadmap item get a plan entry first, or are parked as drafts or closed.

## Current baseline

- Go HTTP API and React/TypeScript UI, served by one app process; PostgreSQL persists inventory, users, audit events, encrypted credentials, encrypted configuration snapshots, and monitoring history.
- Administrator bootstrap, session authentication, CSRF protection, security headers, and an audit log are implemented.
- Device inventory CRUD and the audit activity UI are implemented.
- User management (admin, operator, and readonly roles), read-only health checks, opt-in monitoring and scheduled snapshots with drift detection, and one controlled write (system hostname with timed rollback) are implemented.
- Built-in RADIUS is implemented at lab stage: opt-in, EAP-TTLS with inner PAP and plain PAP, off unless `OPENMANAGE_RADIUS_LISTEN` is set.
- SSH enrollment API verifies an independently verified SHA-256 host-key fingerprint and SSH public-key authentication before storing the private key encrypted with AES-256-GCM.
- Enrollment is admin-only, limited to private IP literals on TCP/22, and requires OPENMANAGE_ENCRYPTION_KEY.
- Enrollment does not install or rotate router-side authorized keys, run remote commands, or push configuration.
- Trusted main-branch CI, scheduled CodeQL/security scans, dependency-lockfile generation, and opt-in OpenWrt lab/VM tests run on the persistent Ubuntu self-hosted runner labelled `openmanage-ci`. Pull-request validation and PR-triggered scans remain GitHub-hosted: because this is a public repository, PR authors can modify workflow definitions, so a job-level condition is not a sufficient boundary for a persistent self-hosted runner. See [docs/ci-runners.md](docs/ci-runners.md) for service setup and prerequisites.

## Roadmap

### 0. Security and engineering hardening — in progress

- [x] Make credential persistence, device status update, and the enrollment audit event atomic in one database transaction.
- [x] Add handler/integration-style tests for enrollment success, bad host fingerprint, failed SSH authentication, re-enrollment preserving old credentials on failure, and persistence/audit failures (merged in PR #34).
- [x] Make inventory create/delete and login/logout audit writes atomic with their corresponding state changes; mandatory audit failure must fail the action (merged in PR #15; post-merge CI, security checks, and CodeQL passed).
- [x] Add bounded login rate limiting with safe peer-address parsing, no trust in forwarded headers, and Retry-After responses (merged; post-merge verification tracked as OM-SAF-04 in docs/security-audit.md).
- [ ] Complete the safety-audit findings in docs/security-audit.md before treating this as a routine LAN management plane. OM-SAF-01, 03, 04, 05, 06, 07 and 08 are remediated; OM-SAF-02 (direct HTTP and cookie-secure defaults) is partly addressed and stays open until HTTPS is the documented default.
- [x] Format Go sources and make CI reject unformatted Go files.
- [x] Reject malformed device IDs before database queries.
- [x] Add an enrollment request body-size cap and test malformed/oversized enrollment payloads.
- [x] Verify request-size and timeout behavior across all API handlers (per-endpoint body caps, single-object decoding, field-length limits, and a per-request API deadline below the server write timeout).
- [x] Improve dependency reproducibility: generated `go.sum` and `web/package-lock.json` were committed in PR #32 (generator run [39588749075](https://github.com/NishantJh/OpenManage/actions/runs/39588749075)); post-merge main CI passed ([run 39816060882](https://github.com/NishantJh/OpenManage/actions/runs/39816060882)). CI and PR validation use `npm ci` and `go mod tidy -diff`, and the Dockerfile builds from the lockfiles with `npm ci` and `go mod verify`.
- [x] Document the PostgreSQL and OPENMANAGE_ENCRYPTION_KEY backup/restore procedure; recovery testing remains an operator task.
- [x] Run and record a disposable-stack restore exercise, including verification that an enrolled credential decrypts with the restored key (passed 2026-10-22 on WSL2; drill record in docs/backup-recovery.md). Re-run it on the production LXC host before go-live.
- [x] Default the Compose port binding to `127.0.0.1:8080`; LAN access becomes an explicit `OPENMANAGE_PORT` choice.

Exit criteria: tests cover critical enrollment failure paths; credential changes cannot commit without their audit event; CI passes on the PR head and after merge.

### 1. Enrollment UX and device lifecycle — done

- [x] Add an admin-only enrollment form with independent host-key fingerprint verification guidance.
- [x] Keep private-key material out of local storage, logs, audit details, analytics, and API responses; clear form state after submission and on close.
- [x] Refresh device status and last-seen data after successful SSH authentication.
- [x] Allow admins to re-enroll from the inventory without exposing stored secrets.
- [x] Verify UI error handling for missing encryption-key configuration, invalid key formats, unreachable devices, and fingerprint mismatch. Return stable error codes from the API so the UI can show specific guidance.
- [x] Validate inventory addresses at creation so devices that cannot be enrolled (hostnames, public or link-local IPs) are flagged up front.

Exit criteria: the user can enroll a device through the UI, see a safe outcome, and cannot retrieve the stored private key.

### 2. Shared device-operations engine and health — done

Read-only health checks and monitoring are shipped and run through the typed operation engine in `operations.go`.

- [x] Read-only health checks with bounded output and timeouts, reused by monitoring.
- [x] Extract a typed operation engine (name, read/write class, role, timeout, output limit, audit policy) and move health checks and monitoring onto it with no behaviour change. Document that read-only operation audits may be best-effort, while write operations must audit transactionally. (`cmd/openmanage/operations.go`; write-class operations are refused until Section 3 adds transactional audit and rollback.)
- [x] Populate device model and firmware automatically from `ubus call system board` results (the basis for firmware inventory). Health checks and monitoring overwrite them with what the device reports; fields it does not report are left as entered.
- [x] Split the frontend into components with a shared fetch/CSRF helper, with no behaviour change, before configuration UI is added. (`web/src/api.ts`, `web/src/components/`.)

Design notes:

- Reuse stored credentials and pinned host keys; enforce per-device timeouts, cancellation, concurrency limits, output-size limits, and safe error handling.
- Represent work as typed, named operations with explicit policies: allowed operation, read/write classification, validated parameters, privilege requirements, timeout, and audit requirements.
- Keep command construction and validation server-side. Do not expose a generic shell/command field to the browser or accept arbitrary commands from API clients.
- Start with a small allowlist of read-only OpenWrt health commands; parse structured output where possible and handle firmware/version differences.
- Record operation identity, initiator, target, start/end status, and sanitized result metadata in the audit trail. Do not log credentials, secret-bearing arguments, or full command output by default.
- Keep execution in the existing app initially. Add a queue or Redis only if measured fleet size or reliability needs justify the added service.

Exit criteria: health checks are reliable, resource-bounded, auditable, and use the same policy/execution boundary intended for later controlled writes.

### 3. Versioned configuration workflows — in progress

Start read-only: capture configuration snapshots (`uci export`), encrypted at rest because they can contain Wi-Fi keys and other secrets, then detect drift between snapshots. Only then add writes, starting with one narrow setting on a single device. Prefer OpenWrt's rpcd `uci apply` with `rollback` and `confirm` for timed rollback.

- [x] Read-only snapshots: `uci export` captured on demand by administrators, AES-256-GCM encrypted and bound to the device, keyed-HMAC digest for drift, last 100 kept per device.
- [x] Drift: UCI-aware diff between consecutive snapshots, with secret-looking option values redacted.
- [x] Snapshot and drift UI: per-device capture, history, and change view with secrets hidden.
- [x] Scheduled snapshots alongside monitoring (opt-in, 15 min to 24 h), so drift is noticed without a manual capture; drift stays flagged on the device until an administrator acknowledges it.
- [x] Dashboard "Configuration drift" count, a drift tag per device, snapshot schedule settings, and "Mark changes reviewed" in the UI.
- [x] First controlled write (API): the system hostname on one device. Preview stores the current value; an administrator applies it through an rpcd session with `uci apply` rollback armed (60 s); a fresh SSH connection must read the new value back before `uci confirm`, otherwise OpenManage rolls back. Stale previews and concurrent applies (including one pending from LuCI) are refused. A baseline snapshot is taken first and the follow-up snapshot is not counted as drift. Lab-tested for apply, confirm surviving the window, stale preview, pending apply, and forced rollback.
- [x] Hostname change UI: preview, apply with rollback, and per-device change history in the configuration dialog.
- [ ] Next settings on the same engine (for example Wi-Fi SSID/channel), each with a lab rollback test.

- Model templates and revisions in PostgreSQL with explicit validation and immutable revision history.
- Render a preview and diff before applying; validate target compatibility and require explicit operator confirmation.
- Apply structured, validated configuration changes (prefer UCI-aware operations) rather than arbitrary shell text.
- Use a staged workflow: preflight, preview, approval/confirmation, apply, verify connectivity and intended state, then mark success.
- Where feasible, arrange a timed rollback before applying network-affecting changes; verify rollback behavior on representative devices before relying on it.
- Roll out to one device or a small canary group first, then expand in batches.
- Audit who proposed, approved, applied, verified, or rolled back each change.

Exit criteria: changes are reviewable, staged, auditable, and have a tested recovery procedure with clearly documented limits.

### 4. Guarded maintenance operations and SSH key lifecycle

- Add only named, server-defined maintenance operations with validated parameters (for example, collecting diagnostics or restarting a specific service); never accept arbitrary command strings.
- Design router-side key installation, rotation, and revocation as explicit workflows with preflight checks, audit records, and recovery access.
- Require explicit authorization, confirmation for disruptive actions, bounded execution, and post-operation verification.
- Preserve least privilege on routers where feasible and ensure failures do not silently remove the only management path.
- Plan rotation of `OPENMANAGE_ENCRYPTION_KEY` (re-encrypt stored credentials without downtime or data loss).
- Add minimal user management (create operator/readonly users, change password) when a second user needs access, and before the first configuration write so writes can be authorised by role.
  - [x] API: administrators create users, change roles, disable/re-enable and reset passwords; everyone can change their own password. Role changes, disabling and password changes revoke sessions; the last active administrator cannot be demoted or disabled.
  - [x] UI: a Users section for administrators (add, role, disable, reset password) and "Password" in the top bar for everyone.

Exit criteria: maintenance and credential lifecycle operations have tested failure recovery and cannot silently lock out management access.

### 5. Firmware upgrades and staged fleet rollout — single-device path built; staged rollout planned

The single-device firmware path is implemented: inventory, plan, image preparation and validation, encrypted/pinned config backup, explicit administrator flash confirmation, reboot verification, and acknowledgement. The VM flash workflow validates a real reboot in QEMU, but this is **not physical-hardware qualification**.

Fleet rollout is a separate, gated workflow. Do not enable fleet/batch flashing until a single-device upgrade **and recovery scenario** have been exercised successfully on supported physical hardware and an administrator has recorded the qualification evidence in OpenManage. A container or QEMU VM test does not satisfy this prerequisite.

- [x] Read-only inventory and upgrade planning, including model/target, release path, packages, and blockers.
- [x] Single-device prepare, stage, hash-check, backup, and `sysupgrade -T`.
- [x] Single-device explicit flash, post-reboot verification, backup acknowledgement, and restart recovery.
- [x] QEMU VM real-restart workflow. Physical-hardware upgrade and recovery qualification remains an operator prerequisite.
- [x] **6a — Campaign drafts and immutable membership.** Admin selects a target release, exactly one canary, and ordered batches. Snapshot device identity, latest stored inventory id/digest, and desired-package-set revision. Draft creation is metadata-only: no device contact, build-server call, package operation, or flash.
- [x] **6b — Server-computed plan preview.** Implemented in the Step 6b PR: plans use the draft's stored inventory and exact desired-set revision, persist immutable plan JSON and a SHA-256 digest, and reject stale inputs or plan blockers transactionally. Compute and persist each member's target plan and digest from the draft snapshots. Reject stale/missing inventories, changed desired-set revisions, blockers, unsupported release paths, or device identity changes. Preview is immutable; changes require a new draft.
- [x] **6c — Physical-hardware qualification gate.** Step 6c adds immutable admin-recorded hardware qualification evidence, required upgrade/recovery outcomes, exact board/model/release matching, and a 365-day validity window; Step 6d enforces the gate before canary execution. Admin records the tested board/model, source and target releases, date, successful upgrade checks, recovery method exercised, and recovery outcome. Require a current matching qualification before any campaign can flash. Qualification is an explicit human attestation backed by recorded test evidence, not an inference from VM CI.
- [ ] **6d — Canary-gated rollout controller (implementation in PR #143; CI validation pending).** Start with the one canary. Require the existing per-device typed flash confirmation. Do not advance unless the canary finishes as `done` with all verification checks successful and is acknowledged. Any warning, failure, timeout, lost device, or ambiguous state pauses the campaign. Then expose the next ordered batch; each device still requires its own explicit flash confirmation. Default maximum concurrent flashes: 2, configurable downward only in the first release.
- [ ] **6e — Rollout UI, audit, recovery and integration tests.** Show campaign, canary, batch, per-device state, progress and stop reason. Provide explicit pause/cancel controls and operator recovery guidance. Exercise partial failure, concurrent confirmations, app restart, duplicate requests, stale plans, and audit failures.

Safety invariants:
- Reuse the existing single-device firmware-upgrade job and checks; a rollout must never create a second flashing implementation or bypass per-device name confirmation, warning acknowledgement, backup pinning, image validation, or post-reboot checks.
- Snapshot membership and plan inputs at campaign creation. Revalidate device identity, inventory digest, desired-package-set revision, release path, and plan before preparing/flashing; stale entries require a fresh preview.
- Only one open firmware job per device. Campaign-level concurrency must also respect the existing image-memory limit and never exceed the configured flash limit.
- No automatic retry after `flash_sent_at` is set. Never send a second flash command to resolve an ambiguous result.
- Stop progression on anything other than a fully successful canary/batch result. `done_with_warnings` is not a success gate.
- No automatic package installation/removal or post-flash custom-package reinstall. No generic shell, forced sysupgrade flags, downgrade, snapshot, or release-family skipping.
- A campaign is not a fleet-wide approval to flash silently: every device flash remains an explicit administrator action with its own confirmation.
- Failed flashes may require failsafe, physical reset, serial, or TFTP recovery. Never claim automatic rollback on single-partition hardware.

Exit criteria: hardware qualification is recorded; a canary must pass all checks before any batch is released; batches are bounded and individually confirmed; every state survives process restart; any failure halts further flashing; and CI plus the documented physical-hardware drill pass.

### 6. Monitoring and later integrations

- [x] Add opt-in server-side monitoring in the existing Go process, persisted settings and per-device check history in PostgreSQL, bounded three-worker batches, PostgreSQL advisory-lock coordination, and 30-day history retention.
- [x] Validate real SSH checks against a disposable OpenWrt VM/device and exercise outage, bad credential, pinned-host-key mismatch, and restart recovery scenarios. (`scripts/openwrt-lab-test.sh`, OpenWrt rootfs container, default 25.12.6 (apk); 24.10.x (opkg) still works. Select with the `openwrt_image` workflow input or `OPENWRT_IMAGE`.)
- [x] Add a disposable OpenWrt VM/container smoke job (opt-in) so enrollment and monitoring are exercised against real OpenWrt in CI. (`.github/workflows/openwrt-lab.yml`: manual dispatch and weekly, GitHub-hosted.)
- [ ] Add alert delivery after persistent monitoring is validated: one outbound webhook (ntfy/Gotify-compatible), no new service.
- Consider topology, IPAM, PKI/VPN, Wi-Fi planning, and larger-fleet features only when a concrete use case warrants them.

### 7. Built-in RADIUS for WPA-Enterprise

Status: optional advanced feature, built; no further RADIUS work for now. RADIUS is built into the Go application rather than run as a separate FreeRADIUS container. It comes after user management and the first controlled configuration write, because it needs user identities and a safe way to push RADIUS settings to APs. EAP (PEAP/TTLS) is security-sensitive protocol code with no mature Go server library, so treat it as high-risk.

- [x] Design doc: scope, EAP methods, server certificate handling, per-AP shared-secret storage, threat model. ([docs/radius-design.md](docs/radius-design.md); EAP-TTLS/PAP first, `layeh.com/radius` for packet encoding.)
- [ ] Opt-in UDP 1812 listener in the app with PAP and MAC authentication for a lab, per-AP secrets encrypted at rest, rate limiting, and audit. (PAP, secrets, rate limits, audit and the dashboard section done; MAC authentication remains.)
- [ ] EAP-TTLS with a server certificate, tested against real phone and laptop clients. (EAP-TTLS/PAP done and tested with `eapol_test`; iPhone test pending; Android and Windows untested. PEAP-MSCHAPv2 only if a needed client cannot use TTLS.)
- [ ] Push AP RADIUS configuration through the Section 3 configuration workflow. Parked with the rest of RADIUS; Section 9 comes first.

Exit criteria: a client can join a managed AP with per-user credentials, failures are audited without logging secrets, and the listener is off unless enabled.

### 8. Device location map — in progress

Show each client device as a dot on a persistent Wi-Fi floor plan. Design: [device-location-map.md](docs/device-location-map.md) (approved 2026-10-23). Placement is room-of-connected-AP only; finer position (multi-AP fingerprinting) is a later goal.

- [x] PR 1 (#68): rebase and reduce #26 to floor plan and AP placement only (DB-persisted, audited, on current main). Close #25 and #26 once it merges.
- [x] PR 2: client tracking backend and roaming history. One typed read operation `wifi_clients` (hostapd `get_clients` for each AP), opt-in `client_tracking_enabled` (off by default), 5 min default poll adjustable 60-600 s, state rows hard-capped at 24 h, `wifi_client_events` history (connect, roam, disconnect with RSSI) kept 30 days, hashed MAC identity with encrypted MAC, label/hide/clear API. Migration 012. Not yet exercised against a real hostapd.
- [ ] Lab test with real hostapd `get_clients` (a 60 s poll may be needed for roam tests); configurable roam-history retention.
- [x] PR 3 (UI): green/red dots on the floor plan (room of the connected AP), legend, labels, hide, "Clear client data", client tracking toggle with 1/5/10 min poll, and a roaming history list. Verified against mocked API in a browser; not yet against a real AP.
- [ ] Privacy: keyed-hash identity, masked MACs, reveal audited, never logged. Feature off by default.
- [ ] Optional later: manual room pin and fingerprinting calibration.

### 9. Wi-Fi password settings — next

Push normal WPA2/WPA3 password Wi-Fi settings (SSID, passphrase, band, radio on/off) to APs through the Section 3 controlled-change workflow. Use the same rules as the hostname write: preview and diff, `uci apply` with a 60 s rollback, read-back over a fresh connection, then confirm. Passphrases are secrets: encrypted at rest, shown once, and never logged or left unredacted in snapshots.

- [ ] Preview and apply SSID, passphrase, and band on one AP, with rollback, lab-tested like the hostname write.
- [ ] Same flow in the configuration dialog, with per-device change history.

Exit criteria: a changed SSID or passphrase applies safely on one AP, rolls back when the read-back fails, and never logs the passphrase.

### 10. Optional later: IoT/guest VLAN separation

Put chosen devices on their own VLAN with its own firewall zone, selected by SSID or by a per-device passphrase. On the AP, hostapd can map a passphrase to a VLAN ID (`wpa_psk_file` with `vlanid`), so RADIUS is not needed. RADIUS dynamic VLAN is the alternative. Dependencies: the VLANs and firewall zones live on the main router, which is not enrolled yet, and the path from AP to router must carry tagged VLANs. Firewall rules stay on the router, so separation only works once that path is set up.

Trusted hosts such as Home Assistant still need to reach IoT devices. Policy: main to IoT is allowed. IoT to main is allowed only for established traffic, plus narrow pinholes: IoT devices may open connections to the HA address only (for example MQTT 1883, ESPHome API, and webhooks). mDNS does not cross VLANs by default, so it needs a reflector (avahi or umdns), or HA with an interface on the IoT VLAN.

Safety defaults: the IoT VLAN is opt-in and off by default. Cast and print devices stay on the main network unless the user moves them. A scoped reflector (avahi or umdns, limited to the chosen service types and the IoT and main interfaces) is offered only to users who move such devices, with a pre-flight warning listing what may break, such as phone casting and printer discovery. A second HA interface on the IoT VLAN helps HA only; it does not let phones on the main network see IoT devices.

### 11. Simple homelab IPAM — in progress (I1, I2, I2b and I3 merged; I3b implemented, awaiting review; I4 not started)

Requested by Nishant 2026-11-03. A small address-management view for a homelab: which subnets exist, which address each device has, which addresses are reserved, and where two things collide. It reuses data OpenManage already reads (client names from router DHCP leases, static hosts, and DNS, #120, #122, #124) and does not become a full IPAM product.

Network facts this builds on:
- DHCP is served by an enrolled OpenWrt router (dnsmasq) or by another DHCP server on the network. Static reservations live in the OpenWrt router's UCI `dhcp` `host` sections. Other DHCP servers are shown read-only.
- Local names come from the network's own DNS. The local domain is a per-network setting, not a fixed name. An external DNS resolver (for example AdGuard Home) is optional and is never the source of truth for addresses; OpenManage reads it only if a later phase needs it.
- Wi-Fi APs are managed devices, not DHCP servers. Their addresses are shown but not allocated by OpenManage.

Scope (v1):
- Subnets: the LAN subnets read from enrolled routers (interface address and netmask), with the DHCP pool range where dnsmasq reports one.
- Address list: one row per known address, with IP, hostname, source (live DHCP lease, static reservation, or manual note), device it was seen on, and last seen time. MAC identity uses the same keyed-hash and masked-display rules as the client map (Section 8).
- Reservations: view existing reservations; add, edit, and remove them as typed controlled changes (Section 3 workflow: preview and diff, `uci apply` with 60 s rollback, read-back over a fresh connection, then confirm).
- Conflicts, reported read-only: the same IP claimed by two MACs, one MAC with two reservations, a reservation inside the DHCP pool, a live client on an address with no record, duplicate hostnames, and addresses outside every known subnet.
- Free-address hint: suggest the first free address in a chosen range. A suggestion is never applied on its own.
- Fixed-IP devices: devices with a static address set on the device itself (servers, printers, some IoT) do not appear in DHCP leases. They are found from the router's ARP/neighbour table. A fixed address inside the DHCP pool is a clash risk: the router can lease the same address to another device, causing intermittent loss on both. Flagged as a clash risk, read-only.

Safety rules:
- Writes are user-initiated only. Nothing reserves, renames, or releases an address automatically, and discovered clients are not turned into reservations without a person choosing it.
- Changing a reservation can move a connected client to a new address when it renews, which drops its current connections. Such a change needs the explicit per-change opt-in tickbox; existing SSIDs and passphrases are not touched.
- Automatic conflict resolution: an opt-in rule the user sets, off by default. It may only take safe actions: (a) add a DHCP reservation for the fixed-IP device's MAC and IP, so the router never leases that address; or (b) exclude that address from the DHCP pool. Each automatic change notifies the user and is logged with an undo. It never re-addresses a device and never disconnects a client. If a lease is already live on the clashing address, it notifies and waits for the user.
- Reservation writes go to the main router only, through the same operation engine as other writes. No generic UCI or shell field.
- Lease and reservation data counts as device data: no MAC or hostname is logged, and API responses mask MACs unless a reveal is audited.

Non-goals (v1): IPv6 planning, WAN or public address tracking, OpenManage running a DHCP server, writes to any external DNS resolver, VLAN and firewall planning (Section 10), and automatic address assignment.

Phases (I1, I2, I2b and I3 merged; I3b implemented, awaiting review; I4 not started):
- I0: this design (docs only), reviewed by Nishant before code.
- I1: read-only subnets, address list, and source attribution from existing lease, host, and DNS data. Additive migration only if a table is needed for manual notes. **Merged:** `GET /api/ipam` and the Addresses page, no migration; see [docs/ipam.md](docs/ipam.md).
- I2: read-only conflict detection and free-address hint, with lab tests against a disposable OpenWrt container with real dnsmasq leases. **Merged:** `conflicts` in `GET /api/ipam`, `GET /api/ipam/free` (skips DHCP pools; decided by Nishant 2026-11-03), Conflicts and suggestion controls on the Addresses page, and an IPAM check in `scripts/openwrt-lab-test.sh` (not yet run against a real lab).
- I2b: fixed-IP detection from the ARP/neighbour table and clash flags (read-only). **Merged:** `fixed_ip` on address rows and the `fixed_ip_in_pool` conflict; heuristic, see [docs/ipam.md](docs/ipam.md).
- I3: add, edit, and remove reservations through the Section 3 workflow, with the client-impact opt-in and rollback test. **Merged:** typed `add`/`edit`/`remove` of named `dhcp` host sections (`om_<hex>`), preview and apply endpoints, stale-preview refusal, client-impact opt-in, sealed names and MACs, audit events, Addresses page controls, lab section in `scripts/openwrt-lab-test.sh` (not yet run against a real lab or device). Additive migration 032; see [docs/ipam.md](docs/ipam.md).
- I3b: automatic conflict-resolution rule (off by default), limited to the safe actions above, with notification, audit, and undo. **Implemented, awaiting review:** per-router opt-in (admin), default action reservation, pool exclusion only at a pool edge (a typed `start`/`limit` op of the I3 workflow), never while a live lease holds the address (rechecked with a fresh lease read), two sightings, one change per router per poll and 5 per day, no retry after undo or failure until re-enabled per address, in-app list plus optional chat message (the only notification channel), admin-only undo. Additive migration 039; see [docs/ipam.md](docs/ipam.md). Not yet run against a real device or the lab.
- I4: manual notes and labels per address, audited, no device writes.

Decisions (Nishant, 2026-11-03):
1. Automatic conflict rule (I3b): when both safe actions are possible, the default is (a) add a DHCP reservation for the fixed-IP device, which leaves the pool unchanged. Pool exclusion (b) stays available.
2. Addresses with no device (printer, VM): manual notes per address (I4) are enough for v1; no separate entry form. Revisit if notes prove too thin.
3. The free-address hint searches only outside the DHCP pool for now.
4. Revealing an unmasked MAC is admin only, and each reveal is audited. Operators and read-only users see masked MACs.

### 12. Wi-Fi roaming profile and multi-AP client placement — R1 implemented, awaiting review (requested by Nishant 2026-11-03)

Goal: better roaming between the APs, and a floor plan that places clients by how strongly every AP hears them, not only by which AP they are connected to. Design notes and sources: [docs/device-location-map.md](docs/device-location-map.md). Sources: the OpenWrt 24.10 `hostapd.sh` (UCI options and defaults), the openwrt/usteer and DAWN source, the hostapd ubus patch, and forum guidance. Ideas from NishantJh/RuView (MIT) are used without its code.

Why placement is weak today: hostapd `get_clients` only lists clients connected to that AP, so each client has one signal reading, and its room is the room of its AP. The other APs' view of the client is never collected.

Phases:
- R1, roaming profile (UCI write, all APs) — implemented, awaiting review; see [docs/roaming-profile.md](docs/roaming-profile.md). The usteer steering level is not built. Installing a fuller wpad package is a separate staged phase, R1b (staged download, free-space check, atomic swap with automatic fallback to the old package):
  - Typed profile options: `ieee80211r` with an explicit, identical `mobility_domain`, `ft_over_ds 0`, `ft_psk_generate_local 1` for PSK networks, `ieee80211k`, and `bss_transition` (802.11v; there is no `ieee80211v` option).
  - Profile levels: the safe default is only these; the stronger level adds usteer steering thresholds. AP-side minimum-signal kicks (`rssi_reject_assoc_rssi`) are not offered, because sources report sticky clients and reconnect loops.
  - Flow: one combined preview for all APs and one tickbox for the brief Wi-Fi reconnect. A backup of every option the profile changes is taken first, and one "Undo roaming profile" button restores it.
  - Each AP still applies with the 60 s rollback and read-back, as AGENTS.md requires.
  - Refused on APs without full wpad (FT needs it). The UI warns that some older or IoT devices fail with 802.11r.
- R2, multi-AP signal collection (read-only). **Implemented, awaiting review** (additive migration 035; see [docs/device-location-map.md](docs/device-location-map.md)). hostapd probe and beacon-report notifications were not built; usteer is the only source, and its install is documented, not automated:
  - Read per-client signal from every AP: `ubus call usteer get_clients` where usteer is installed (it shares probe-based signal between APs on UDP 16720), otherwise hostapd probe and beacon-report notifications.
  - Signal is stored per client per AP. MACs are keyed and masked as in Section 8; nothing new is logged.
  - Installing usteer is an explicit, per-device package operation, never automatic.
- R3, placement. **Implemented, awaiting review:** EMA alpha 0.3 per client and AP, 6 dB margin held for 2 polls, confidence high/medium/low/associated-only, fallback to the connected AP's room without usteer data, dots fainter at low confidence, per-AP signal list per client:
  - Each AP's signal is smoothed (running average) before use.
  - Placement uses the strongest smoothed signal, with a hysteresis margin and a hold time, so dots stop flickering between rooms.
  - Each dot shows a confidence level. Per-room fingerprint calibration is a later option.
- R4, from the RuView review. **Implemented, awaiting review** (additive migration 038; `GET /api/wifi/room-stays`, "Time in rooms" panel under the floor plan, admin-only "Home Assistant" settings; see [docs/device-location-map.md](docs/device-location-map.md) and [docs/home-assistant.md](docs/home-assistant.md)). Not yet exercised against a real Home Assistant or Mosquitto broker:
  - Room entry and exit events with time spent in each room, derived from the stored placement (the R3 estimate, so its hysteresis applies), kept 30 days with the roaming history (Section 8, pruned in `pruneWifiClients`); the 24 h cap stays on map dots only. A stay closes when the room changes or when the client has been unseen for max(15 min, 3 poll intervals), ending at the last time it was seen. Keyed by hashed client ID; any signed-in role can read, like the floor plan.
  - Opt-in Home Assistant room presence over MQTT, sending counts only, never MACs or names. It is outbound only and its credentials are stored encrypted. The Eclipse Paho Go client does the MQTT; one connection per publish, QoS 1 retained, HA discovery config per room, publish on change plus a 5 min heartbeat, "Send test" button, status shown in the UI, disabling clears the retained topics.
  - CSI-based sensing is out of scope (it needs special hardware).

- R5, roaming advisor (read-only suggestions; each fix is a previewed change you approve). **Implemented, awaiting review** (additive migration 036, `GET /api/wifi/advisor`, advisor panel on the Wi-Fi page; hourly summaries use a fixed histogram for the median; see [docs/device-location-map.md](docs/device-location-map.md)). Not yet built: grouping roam quality by device type (no device type is stored), and links into the roaming profile workflow (R1, PR #196) - setting suggestions show the setting as text and point at the settings preview for now:
  - Builds on the R2/R3 signal data and the roaming history. It never changes a device by itself; every device change stays user-started.
  - Sticky clients: a client that stays on an AP with a weak signal while another AP hears it much stronger (for example 10 dB or more), repeatedly. Suggests 802.11v (needs the full Wi-Fi package, R1b), usteer steering, or slightly lower transmit power on the AP it clings to.
  - Coverage: rooms whose best AP is always weak (suggest AP placement or power), and APs that hear each other's clients about equally well (too much overlap).
  - Roaming quality: roam counts and ping-pong between two APs, grouped by device type, to spot devices that struggle with 802.11r.
  - Channels: APs on the same or overlapping channels.
  - Each suggestion shows its evidence (time range, clients affected, signal figures).
  - Suggestions that change device settings (802.11v, usteer, transmit power, channel) open the usual workflow: preview, one confirmation, backup and undo, and the 60 s rollback and read-back.
  - Suggestions that need a physical change, such as moving or adding an AP, are informational only and offer no device controls.
  - Evidence needs history, not just the latest reading. Each poll adds to hourly summaries per client and AP: median, minimum and maximum signal, and sample count. They are keyed by client ID (no MAC) and kept 30 days, like the roaming history. Only clients already tracked are counted.
- R1b, Wi-Fi package upgrade (typed and per AP). **Implemented, awaiting review** (additive migration 037; see [docs/wifi-package-upgrade.md](docs/wifi-package-upgrade.md)). opkg (24.10) only: apk devices (25.12) are refused until the swap is redesigned for apk (see the doc). The opkg command shapes and the read-back heuristic are not yet qualified on real hardware or in the container lab; that is the next step before relying on it:
  - Installs the full hostapd/wpad build where the profile needs it (802.11v), when the device has space.
  - Downloads and verifies, to `/tmp`, both the new package with its dependencies and the exact installed package versions needed to go back. If either set cannot be obtained, nothing is changed.
  - Checks that flash and `/tmp` have room for both sets.
  - Swaps in one step, from the staged files only (no network during the swap). If the swap or the Wi-Fi read-back fails, the staged old packages are reinstalled automatically.
  - Refused on APs whose only link to the router is Wi-Fi.
  - Audited, with an explicit confirmation per AP.

Decisions (Nishant, 2026-11-03):
- Add the roaming advisor (R5). It suggests changes only and never applies them by itself.
- OpenManage may install the required hostapd/wpad package when there is space on the device (R1b).
- The roaming profile gets a backup and a one-click undo of every changed option, and one combined confirmation.
- The 60 s rollback and the read-back stay, as AGENTS.md requires.
- Multi-AP signal is the core of the placement work.

### Later: per-device firmware build and upgrade — in progress

Started 2026-10-29. Goal: build and flash a firmware image per device that keeps all installed packages (including third-party ones such as `luci-theme-fluent`) and reapplies configuration, like ASU. Design, feasibility verdict and open questions: [docs/firmware-upgrades.md](docs/firmware-upgrades.md). It refines Section 5 and inherits its safety rules.

- [x] Phase 0: device config backup (#92, #94, #98, #99). A typed `firmware_backup` operation (`sysupgrade -b` archive of `/etc/config` and the keep-list files), stored encrypted with the existing key bound to device and backup id, size-capped, never logged, never extracted on the server. Download and restore are admin-only and audited; restore takes only an OpenManage-captured archive to the same device and board, with lockout checks. Last 5 kept per device, pre-flash backup pinned. Usable as a standalone "back up this router" button and optional schedule, and required before any firmware flash. Agreed by Nishant 2026-10-26; security rules from the review agreed 2026-10-26 (see the firmware design doc).
- [ ] Phase 1: package and feed inventory (read-only `firmware_inventory`: release, board, package manager, hand-installed packages, removed defaults, custom feeds with credentials stripped, keep list, extroot, free space, shown on the Firmware page; done), a read-only upgrade plan for any release the build server offers (opt-in build server; done), preparing an upgrade (build, hash check, pinned backup, staged image, `sysupgrade -T`; done), flashing it with post-reboot checks (done, tested in the container lab and in a real OpenWrt x86-64 VM; hardware test next), plan-only package diff (read-only), and a package source registry (stored release file or upload, installed allow-untrusted after admin review of its control data; the registry and installing a confirmed source on a device are done; reinstalling after a flash is reported (never automatic) and installed on request) for installing external packages such as themes, with source-unknown packages flagged, and a versioned desired package set per device (group inheritance deferred) that is diffed against the installed packages. Step 5a is implemented in PR #132 as metadata-only immutable revisions; Step 5b is implemented in PR #133 to merge the selected revision into the firmware plan and post-flash reinstall report; Step 5c is implemented in PR #134 as a typed, administrator-started package removal with explicit apply-now confirmation. Step 5d is implemented in PR #135 as the Firmware-page editor for desired package sets, confirmed custom-source tracking, revision history, and restore-as-new-revision. Editing and restoring remain metadata-only; no package operation is triggered. Package changes remain person-started and are never automatic.
- [ ] Phase 2: single-device upgrade through the ASU API, third-party packages reinstalled afterward, encrypted config backup, post-reboot verification and drift review.
- [ ] Phase 3: staged rollout (canary, concurrency limit, stop on failure).
- [ ] Phase 4 (optional): self-hosted ASU mode. A build-server URL setting plus a single setup script for a separate Linux machine (outside the OpenManage stack), with optional extra feeds. Public ASU stays the default. Decided by Nishant 2026-10-23.

### Later: per-device settings editor (read-only foundation in progress; writes after firmware)

Agreed in principle by Nishant 2026-10-29. Goal: view and change each device's settings from OpenManage, with a LuCI-like menu (System, Network, Wireless, DHCP/DNS, Firewall, Software) so users find things where they expect them. LuCI's own pages are not reused; OpenManage builds its own pages. The read-only schema and UCI viewer are implemented as a foundation; configuration writes follow the changeset safety work below.

- [x] Read-only view of UCI settings per device, grouped in the LuCI-like menu, secret-looking values redacted; package versions are keyed HMACs.
- [x] Widen the Section 3 controlled-change workflow from one setting to a batch (curated non-secret fields only): pre-change backup, diff, `uci apply` with 60 s rollback, read-back over a fresh connection, confirm. Refuse if the device config changed since the page loaded.
- [x] Wireless fields follow the live sections (named or anonymous `wifi-device` and AP `wifi-iface`), with the section type checked before any write; passphrase editing still waits for the encrypted-change path.
- [x] Roaming check: read-only comparison of the Wi-Fi setup across APs and radios (security, passphrase, 802.11r/k/v, missing bands) from stored snapshots. Applying one uniform profile to many APs is a later, opt-in step.
- [ ] Hand-built pages for common sections, Wireless first (built on the Section 9 Wi-Fi write, which stays scheduled as next and is not deferred), then System, Network interfaces, DHCP/DNS, Firewall.
- [ ] Admin-only raw UCI editor for everything else, including third-party apps, through the same workflow.

Safety rules: changes that can drop clients (wireless, network, firewall, management access) need an explicit opt-in tickbox; existing SSIDs and passphrases stay locked unless the user unlocks that field; no change ever forces clients to rejoin without opt-in.

### Later: Software page (package install and remove)

Builds on the firmware package work (inventory, package source registry, desired package sets); not a separate package system. Search the package list, install, remove, and refresh lists, for apk and opkg, through typed operations.

- [ ] Software page with search, install, remove, refresh lists; installs and removes update the device's desired package set so they survive a firmware upgrade.
- [ ] Guardrails: core packages (dropbear, wpad/hostapd, firewall, kernel modules, OpenManage dependencies) blocked or behind a typed confirmation; free-space check before install; kernel modules must match the running kernel; note that removing a package that shipped in the firmware image frees no space.

### Later: optional per-device extras and guest Wi-Fi QR (E1 and E2 implemented, awaiting review; the rest is idea stage)

Requested by Nishant 2026-11-03. Inspired by community LuCI extras for the Jio 6J11 router (devprateekagrawal/Jio-6J11-openwrt-luci-extras). Ideas only: no code is copied from that project. Its feature list still needs a review before Phase E1 starts, because that repository is outside this session's GitHub scope. Nishant wants the current feature set debugged first, so nothing here starts until he says so.

Goal: an optional catalogue of extras that an administrator installs per device, chosen by use. The extras must work on any OpenWrt device, the main router and APs as needed, not only Jio 6J11 hardware. Each device is opted in separately, each extra is listed on that device, removable, and never installed automatically. Hardware-specific behaviour is limited to detection (board and release checks), and an extra is hidden or refused on a device that lacks what it needs.

Decisions (Nishant, 2026-11-03):
- Plan for both Telegram and Discord.
- A chat command may also create a new guest network, without a UI confirmation for each one. The safety rules below apply.
- The extras are device-agnostic: any OpenWrt device, with per-device opt-in.

Priority feature: guest Wi-Fi QR code.

- Generate a QR code for an existing guest network so phones can scan it to join. Generation runs in the OpenManage server from the stored SSID and passphrase, so no package is needed on the router.
- Send the QR image to Telegram or Discord, on an explicit admin action for each send.
- Bot commands in that chat (for example `/guestqr`) return a guest QR on request, and can also create a new guest network.

Constraints that apply to everything here:
- Existing SSIDs and passphrases never change, and no existing network is removed, without Nishant's explicit opt-in.
- A passphrase sent to Telegram or Discord leaves the network. Sends from the UI need a per-send confirmation, with a warning that the chat service will hold the passphrase.
- Bot tokens and chat IDs are secrets: encrypted at rest, never logged, and never returned by the API.
- Bot commands run only typed, server-defined operations. Telegram and Discord connect outbound only (polling or outbound gateway). No inbound port is opened, and the listener stays on 127.0.0.1 by default.

Safety rules for chat-created guest networks:
- Standing opt-in: an administrator turns on "allow chat-created guest networks" for each device in the UI. It is off by default. Turning it on is the one-time approval, so chat commands need no UI confirmation after that. This also covers the brief client drop when that radio reloads (confirmed by Nishant, 2026-11-03).
- Create only: a chat command can add a new guest SSID. It never edits or removes an existing SSID, passphrase, or network, and never touches the main network.
- Guest isolation: client isolation on, and the guest network placed in its own firewall zone with no access to LAN. The router-side firewall work sits in Section 10, so until it is ready, chat-created guests are limited to a new guest SSID with client isolation only.
- Limits: at most a fixed number of chat-created guest networks per device (default 2), and each one expires after a set time (default 24 h, maximum 7 days). Expired networks are removed through a typed, audited operation.
- Apply through the Section 3 workflow: preview, `uci apply` with 60 s rollback, read-back over a fresh connection, then confirm. A pending apply on the same device blocks a new one.
- Allowlisted chat IDs only. Each command is rate limited (default 5 per hour per chat ID). Each chat ID has a role: QR only, or QR and create.
- Audit each creation with requester, chat ID, device, time, and result. The chat message carries the QR. The passphrase text is sent only when the sender asks for it.
- Kill switch: one UI control disables all chat commands and removes chat-created guests at once.

Proposed phases (E0 done, E1 and E2 implemented; the rest not started):
- E0: done (review via handoff). Catalogue: only the v2 guest design is kept; LED, watchdog, battery, and adb extras are excluded; per-device speed limits are dropped; a bot's maximum lifetime is 6 h.
- E1: implemented (PR pending review): guest QR for an existing guest network, shown in the UI to administrators and operators from the latest snapshot. No chat, no router changes. See docs/guest-wifi-qr.md.
- E2: implemented (awaiting review): send the QR to Telegram or Discord, on an explicit per-send action with the passphrase warning and confirmation. Admin-managed encrypted destinations (migration 033), 10 sends per user per hour, audited, outbound HTTPS only. Not yet tried against the real services. See docs/guest-wifi-qr.md.
- E3: bot command that sends an existing guest QR to allowlisted chat IDs, with rate limiting.
- E4: bot command that creates a guest network, with the standing opt-in and the safety rules above.
- E5: extras catalogue install and remove on the Software page, as user-initiated operations.

## Deferred and optional items

- SSH key ciphertext is bound to a fixed domain label (`sshKeyAAD`), not to the device. Binding it to the device is deferred to the encryption-key rotation work in Section 4, because existing ciphertext must be re-encrypted in the same change.
- PostgreSQL 18 is optional and not scheduled; Compose currently uses `postgres:17-alpine`.
- RADIUS client coverage: the iPhone test is pending; Android and Windows are untested. MAC authentication remains open in Section 7.

## Delivery rules

1. Work from a feature branch and open a PR for every logical change; never commit directly to main.
2. Keep PRs small and reversible. Database changes should be additive where possible, with documented compatibility and rollback/data-loss implications.
3. Validate frontend build, go test ./..., Docker image build, and relevant security tests in CI. Report the actual run URL and result; do not infer success from a previous commit.
4. The self-hosted runner is trusted infrastructure. Do not add pull_request execution for untrusted fork code; gate the CI job to refs/heads/main so workflow_dispatch cannot execute a non-main ref on that runner.
5. After each major merge, audit the merged diff and current project for security, correctness, migrations/rollback, dependencies, Compose hardening, tests/CI, and roadmap consistency.
6. Update this file when scope, sequencing, or milestone status materially changes.
