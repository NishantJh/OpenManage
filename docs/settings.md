# Central settings

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Fleet settings, device settings editor and batch changes. Next step for the per-device editor: [full device settings](settings-full.md) (make LuCI redundant).

Contents:

- [Central settings: build design (pillar 7)](#central-settings-build-design-pillar-7)
- [Shared settings and fleet preview: design (pillar 7)](#shared-settings-and-fleet-preview-design-pillar-7)
- [Device settings batch changes](#device-settings-batch-changes)
- [Design notes: 7. Central settings: model](#design-notes-7-central-settings-model)
- [What is built](#what-is-built)


## Central settings: build design (pillar 7)

Status: design for implementation, 2026-11-10. S4 built 2026-11-10 (pending lab check). W1 interface fields built, with management-address edits held back until the new-address verify path exists. W2 DHCP/DNS fields built. W3 per-network Wireless fields built. W4 settings layout built. F1 extra safe keys, F2 shared Wi-Fi network, F3 passphrase drift, F4 scope explanation and T new device from template built. Extends [shared-settings-design.md](#shared-settings-and-fleet-preview-design-pillar-7) (S1-S3 built) and [plan.md](../plan.md) section 7.

### Goal

Manage a device without opening LuCI. The settings people change most are Interfaces, DHCP, DNS and Wireless. Pillar 7 gets there in four pieces, built in this order:

1. **S4** Wi-Fi passphrase writes (encrypted, shown once, rollback). Prerequisite for the rest of Wi-Fi.
2. **W** Whole-device settings page (Interfaces, DHCP and DNS, Wireless) on the existing batch engine.
3. **F** Fleet settings, second round (more shared keys, SSID and passphrase as shared Wi-Fi network).
4. **T** New device from template (copy a working device's setup to a new one).

One pull request per slice. Each slice is lab-tested first, then on the Archer AX23 (192.168.1.3, AP). The main router (NanoPi R5S 192.168.1.1, PPPoE WAN) is touched last and only with a recovery path.

### Hard rules (apply to every slice)

- Never disconnect clients without an explicit tickbox, enforced on the server, not only in the UI.
- SSIDs and passphrases are never changed by anything automatic. Only a user action on a named network may write them.
- Nothing writes without: live read over verified SSH, preview with before and after, stale check at apply, device-side rollback timer (60 s), read-back over a fresh connection, confirm. Reuse `runConfigChangeBatch` in `config_change_batch.go`; do not write a second apply path.
- Management-risk fields (`riskManagement`) need the typed device name and a reachability preflight, as the batch engine already requires.
- Secrets are never logged, audited, returned by a list endpoint, or put in an error message.
- Additive migrations only. Admin role only. Every write is audited and has Undo or a stated reason it cannot.
- UI work stays small: reuse the U1-U13 components in `web/src/components`; do not restyle or move navigation.

### What already exists

| Piece | Where |
|---|---|
| Curated field schema, risk classes, `removable`, `PlainOption` | `settings_schema.go` (`settingsPages`, `settingField`) |
| Read-only redacted view of every UCI option | `settings_view.go` |
| Batch preview, apply, rollback, read-back | `config_change_batch.go`, `config_changes.go` |
| Wi-Fi fields from live sections (named and anonymous), AP-only writes | `wirelessFields` in `settings_schema.go` |
| Undo for editor batches | `settings_undo.go` (migration 044) |
| Fleet profile, scopes, preview, apply, undo, drift, Adopt, Revert | `shared_settings.go`, `shared_settings_runs.go` |
| Sealed secrets (AES-256-GCM, AAD) | `sealSecret` and `openSecret` in `enrollment.go` |
| Guest key file writes with own rollback | `psk_file.go` |
| Encrypted device backups and restore | `device_backups.go`, `device_restore.go` |

The editor deliberately refuses secrets: `batchEditableField` rejects `Secret` fields and names matching `secretOption`. S4 adds a separate path; it does not relax that function.

### Slice S4: Wi-Fi passphrase writes

#### Scope

Change the passphrase of one personal-security AP network on one device. Out of scope here: changing the SSID, enterprise (EAP), OWE and open networks, `sta` and `mesh` interfaces, fleet-wide passphrases (slice F).

#### Why not the batch engine

`config_changes.batch_changes` stores old and new values as plain JSON and shows them in history. A passphrase must never land there. S4 uses its own table and handlers but copies the batch apply sequence step for step.

#### Data

Migration `058_wifi_secret_changes.sql` (check the next free number first):

```
wifi_secret_changes(
  id BIGSERIAL PK, device_id UUID FK devices ON DELETE CASCADE,
  section TEXT, ssid TEXT, options TEXT[], generated BOOLEAN,
  new_ciphertext BYTEA, old_ciphertext BYTEA,        -- NULL once finished or expired
  status CHECK IN (previewed, applying, applied, rolled_back, failed, expired),
  detail TEXT, created_by UUID FK users ON DELETE SET NULL,
  created_at, finished_at)
unique index on (device_id) WHERE status='applying'
```

Ciphertext is `sealSecret(key, plaintext, "openmanage:wifi-secret:<new|old>:<id>:<device>")`. Both columns are set to NULL when the change finishes (any status) or expires, so no passphrase outlives the change. Undo after confirm is **not offered** (the old passphrase is wiped); the user sets a passphrase again. The 60 s device rollback covers failure.

#### Which options are written

Read the live `uci export`. For the section (must be type `wifi-iface`, `mode` empty or `ap`, section name checked against the same pattern the editor uses):

| `encryption` base | Options written | Refuse when |
|---|---|---|
| `psk`, `psk2`, `psk-mixed` | `key` | `key` empty |
| `sae` | `sae_password` | `sae_password` empty |
| `sae-mixed` | `key`, and `sae_password` if present | both present and different (LuCI only) |
| anything else | none | always: "no personal passphrase OpenManage can change" |

Only these options are set. `ssid`, `encryption`, `ieee80211w` and all else stay as they are. Verify the SSID is unchanged after apply.

#### API (admin only)

- `POST /api/devices/{id}/wifi-secret` body `{section, passphrase?}`. Empty passphrase means generate. Validates 8-63 printable ASCII. Reads the device, resolves options, refuses if the new value equals the current one, seals new and current, returns `201` with the record and a warning. A **generated** passphrase is returned once, in this response only (so it is in the admin's hands before anything is written). A typed one is never echoed. Responses carry `Cache-Control: no-store`. Unused previews expire after 10 minutes (`changePreviewTTL`); a newer preview for the same network replaces the older.
- `POST /api/devices/{id}/wifi-secret/{change}/apply` body `{acknowledge_disconnect: true}`; the server rejects without it. Claims the preview in a transaction (device row lock, one applying per device, refuse during restore, firmware upgrade, package install or another applying change), opens the sealed values, then runs the apply.
- `GET /api/devices/{id}/wifi-secret` history, no secrets.

Generator: 20 characters from `abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789` (no look-alikes) using `crypto/rand`.

#### Apply sequence

1. Reread `uci export`; section still exists, SSID unchanged, current passphrase equals the sealed old value (constant-time compare). Else `failed`, "network changed after preview".
2. Baseline snapshot (`captureSnapshot`, as the batch does).
3. rpcd session, grant `wireless` read and write only, `uci set` of the options on the section.
4. Second read after staging; compare again (narrows the race with LuCI).
5. `uci apply` with rollback timer 60 s.
6. New SSH connection; read back; every written option equals the new value and the SSID is unchanged. Else roll back.
7. `uci confirm`. Then follow-up snapshot.
8. Wipe both ciphertexts, write the audit event.

Outcomes `applied`, `rolled_back`, `failed`. Details never contain a passphrase. The audit event holds change id, section, SSID, options and generated flag only. Run the write operations only through the existing `opUCI*` helpers (they send parameters on stdin and do not log input).

#### UI

Per the U10 design, the Wi-Fi > Networks SSID card gets a **Settings** button opening a drawer ([UI design system](ui.md#design-system-v2), "Section 9"). Fields: new passphrase (or "Generate"), show-once box with copy button for a generated one, the disconnect warning with a required tickbox, Apply, then the result and the device rollback status. Reuse existing components; no new dependency. No QR code here (the guest QR feature already exists).

#### Tests

- Go: validation edge cases (7, 8, 63, 64 chars, non-ASCII, control chars); option resolution table above; generated passphrase alphabet and length; ciphertext is not plaintext and fails with the wrong AAD; response and audit JSON do not contain the passphrase, except the one-time generated value in the create/preview response (assert on the raw bytes); apply refuses without the acknowledgement; stale old value fails; both ciphertext columns are NULL after every terminal state.
- Postgres test (as `shared_settings_db_test.go`): preview then claim once, second claim is 409, expired preview is wiped.
- Lab (`openwrt-lab-test.sh`): change a passphrase on the lab AP, confirm the read-back, force a failed read-back and confirm the rollback restores the old one; grep the DB dump and the app log for the new passphrase and expect no hits (same method as the add-AP wizard test).
- AX23: change one passphrase on the test AP, reconnect a phone with the new one, then do a deliberate rollback by not confirming.

#### Independent review

Needed (secrets, device writes, migration). A read-only review subagent checks: no plaintext anywhere, claim race, wipe on every path, AAD binding.

### Slice W: whole-device settings page

Today `settingsPages` has System, Interfaces, Wireless, DHCP and DNS, Firewall, Software and Raw UCI, but Interfaces and DHCP only cover the `lan` and `wan` sections, and wireless has no per-network page. Goal: the three most used areas complete enough that LuCI is not needed for normal work.

#### W1 Interfaces

- List every `network` `interface` section from the live export, not only `lan` and `wan`. Per interface: proto, ipaddr, netmask, gateway, dns, device, mtu, `peerdns`. PPPoE: username (secret-looking? treat `password` as secret, never shown or written here), `ipv6`.
- Fields generated from the live config the way `wirelessFields` does, keyed by section name, with `SectionType` checks.
- Risk: any change to `proto`, `ipaddr`, `netmask`, `gateway` on the interface that carries the management address is `riskManagement`. Compute this server-side by comparing the section's address with the address OpenManage uses for the device (`devices.address`). Other interfaces are `riskDisruptive`.
- Management-risk changes require: typed device name, reachability preflight, and a **verify step from a second path**: after apply, OpenManage must reach the device at the new address before confirm. If the address changed, the confirm connects to the new one; if that fails the rollback timer restores it. This needs a small change to the batch engine (accept a new target address for the verify connection); do it in W1, behind the management-risk flag only.
- On confirm, persist the verified management address in `devices.address`; `loadDeviceTarget` reads that column, so later SSH checks must use the new one. A rollback leaves the stored address alone, so the timer restores the old UCI value and management continues at the old address.
- Built 2026-11-10: the management interface exposes `ipaddr`, `netmask` and `gateway` as editable address fields (`Management` marker on the live interface field) when that interface is static; `proto` stays visible but read-only, and `device` and addresses on other interfaces are not offered because they cannot be verified at a known address. Any address change requires the typed device name at preview and again at apply. The new address must be a private unicast address (not the subnet network or broadcast address), must not be another enrolled device or a local server address, and must not answer with a different pinned host key; the check runs before staging and again immediately before the write. After apply OpenManage reconnects at the new address (bounded to half the rollback window, leaving time for the read-back and confirm), reads the values back, confirms, then updates `devices.address` and audits `device.address_change`. A pending `device_address_moves` row is written first and resolved in the same transaction as the address update; startup reconciliation retries rows younger than an hour, adopts the new address when the device answers there, and marks older or unverifiable rows failed with an audit. If the new address cannot be reached, the rollback timer restores the old configuration and the inventory keeps the old address. Management moves are excluded from the generic undo.
- Not in W1: bridge ports/VLANs (pillar 8), switch config, firewall zones assignment.

#### W2 DHCP and DNS

- Fields: dnsmasq `domain`, `local`, `rebind_protection`, `server` (upstream DNS list, validated IPv4/IPv6 with optional `/domain/`), `cachesize`; per-pool `start`, `limit`, `leasetime`, `ignore`, `dhcp_option` (list; only `6` DNS servers and `3` router, `15` domain are accepted in W2).
- Detect which service runs DNS and DHCP (dnsmasq, odhcpd) before offering fields; this is the same detection the S1 `dhcp.dnsmasq.domain` fleet key waits for. Put the detection in one helper (`detectDNSService(cfg)`) used by both.
- Static leases stay in the IPAM reservation flow. Do not duplicate.
- Lowering `limit` or moving `start` is `riskDisruptive` (shows how many current leases fall outside the new range, from the live lease list when available).
- AdGuard is used on the home network as the DNS server: setting a DHCP option 6 that points at it is the normal use. Preview must show the effective DNS list handed to clients.

#### W3 Wireless (per network)

Builds on the S3 helpers and the existing live-section fields.

- Per `wifi-iface` (AP): `ssid` (unlock), `encryption` (unlock), `hidden`, `isolate`, `network`, `disabled`, `ieee80211r`, `ieee80211k`, `ieee80211v`, `wmm`, `dtim_period`, `max_inactivity`. Keep the existing SSID and encryption unlock and disruption rules in the engine.
- Per `wifi-device` (radio): `channel`, `htmode`, `txpower`, `country`, `band` (read-only), `disabled`. Reuse the S3 channel width and country validators; channel validation uses the radio's real channel list (`iwinfo freqlist`, read-only op) so no invalid channel can be staged.
- Passphrase: the button from S4, not a field here.
- Creating or deleting a network is **not** in W3 (creation needs S4 plus VLAN mapping, pillar 8 V5).
- Mesh-on-AP guard (`meshGateLive`, C1f) stays in force.

#### W4 Layout

One device page tab "Settings" (U8 device page) with sub-pages Interfaces, DHCP and DNS, Wireless, System, Firewall, Raw UCI. Reuse `DeviceSettings.tsx` rendering of curated fields; add a generic "section card" component only if three or more pages need it.

#### W tests and rollout

Each of W1-W3: schema unit tests (every field validates good and bad input, risk class assignment), preview tests against saved `uci export` fixtures from the AX23, the router and a stock VM image, lab apply with a forced rollback. AX23: change `dhcp.lan.leasetime` (safe), then a channel width (disruptive, tickbox). Router: DHCP changes only after the lab and AX23 pass; interface changes on the router only with Nishant at his desk.

### Slice F: fleet settings, round two

S1-S3 and the chosen device set are built. Extend, do not replace.

- **F1 more safe keys.** `dhcp.dnsmasq.domain` (needs `detectDNSService`), `dhcp.lan.leasetime`, upstream DNS list, `system.log_*` where present. Keys are added to `sharedSettingKeys` plus a renderer entry; the scope resolver and run engine are unchanged.
- **F2 shared Wi-Fi network (SSID and passphrase).** One entry type `wifi_network` keyed by SSID plus band group (as S3), holding `ssid`, `encryption`, and a **sealed** passphrase stored in a new table `shared_wifi_secrets(profile_key, ciphertext, updated_at)` (AAD bound to the key). Never returned by the API; the UI shows "set" or "not set" and a Replace button that follows the S4 show-once rule. The profile ciphertext is durable in `shared_wifi_secrets`; only the per-run working copies expire (on run completion or after 10 minutes), so a later preview can reuse the profile without asking for the passphrase again. The entry is scoped like other shared keys: a device- or role-scoped profile only previews and drifts the devices it names, and the narrowest scope wins. The sealed passphrase belongs to the SSID+band, not to one scope: a scoped entry reuses it (blank passphrase) and cannot silently rotate it, so changing the passphrase is an all-devices action. Fleet preview reads the devices in the background (the run starts as `previewing` under its own 5-minute budget) and stores all per-device changes in one transaction, so a slow or failed read leaves no half-preview. Fleet preview shows which devices will change and that clients on the old passphrase will be disconnected; apply requires the disconnect tickbox, runs APs first and the router last, one device at a time, and stops at the first rollback. Per-device writes reuse S4's apply sequence, extracted into a shared function that takes the passphrase from a closure, not from a struct that gets logged.
- **F3 drift for secrets.** Drift compares a keyed hash of the device passphrase with the profile's (HMAC with the server key), never the plaintext. Adopt for a passphrase is not offered (it would copy a secret into the profile); Revert goes through F2.
- **F4 role scoping UI.** Show for each key which scope wins on each device, and a "why" line. Data already exists in the resolver.

Order: F1, then S4 must be merged before F2, F3 after F2, F4 any time.

### Slice T: new device from template

Goal: a fresh OpenWrt device (just flashed or reset) gets the setup of a chosen working device with a few clicks.

Built 2026-11-10 as a first slice: the plan is read on demand from both live devices; applying takes a pinned encrypted backup of the target, runs one ordinary settings batch, then copies each selected Wi-Fi passphrase through the sealed S4 path (read from the source live, never in the plan, audit or change history). Copied: system timezone/zone/NTP, dnsmasq domain and upstream servers, LAN pool values when both devices share a role (an access point only copies "DHCP off"), interface DNS/MTU/peer-DNS/IPv6, radio country, and per-band SSID/encryption/passphrase when each side has exactly one access point on that band. Not copied yet, and listed as skipped in the plan: interface and management addresses, radios/SSIDs beyond one per band, roaming helpers and 802.11w (use S3 instead), and anything that looks secret or is not batch-editable. Undo is the restore of the pinned backup; the UI says so and links the backup ID in the run history. The copy card lives on the device Settings tab.

#### Source and what is copied

Pick a source device. OpenManage reads its live `uci export` and builds a **template plan**, a list of items the user can untick:

| Copied | Notes |
|---|---|
| Wi-Fi networks (`wifi-iface` AP) | SSID, encryption, and passphrase copied from the source over the S4 sealed path (never shown, never in the plan JSON); radios mapped by band; channels left on auto or the target's default; `country` copied |
| Interfaces | Only if the user ticks it; address is **always** replaced (see below) |
| DHCP and DNS | AP default: DHCP off, DNS to the router (role AP). Router template copies pools |
| System | timezone, zonename, NTP |
| Roaming helpers, 802.11w | from the S3 mapper |

Never copied: host keys, root password, `dropbear` authorized keys, hostname, MAC addresses, device-specific radio paths, `network.*.ipaddr`, wireguard or VPN keys, anything matching `secretOption` except the Wi-Fi passphrases above.

#### Flow

1. Enroll the target with the add-AP wizard (password used once, key installed). The wizard ends with "Copy setup from another device?" for APs. A device already enrolled can start the same flow from its page.
2. Choose source; OpenManage reads both devices live.
3. Preview per item with before and after for the target. Address plan: use the IPAM address plan (I5) to propose the target's management IP, role `ap`; never change a connected device's address; if the target already has a reserved lease, keep it.
4. Disruption: if the target currently serves clients, the Wi-Fi items need the disconnect tickbox (same wording as S4). A freshly flashed device usually has none.
5. Apply through the batch engine plus the S4 secret path: items are applied in order system, interfaces (only if ticked), DHCP and DNS, Wi-Fi radios, Wi-Fi networks. One device, one run row, first failure stops. A pre-apply backup of the target is taken (encrypted device backup) and pinned.
6. Undo = restore that pre-apply backup through the existing restore flow, which already needs the backup password and a typed confirmation. Say so in the UI: template apply has no one-click undo.

#### Guards

- Source and target must both be enrolled and verified; refuse a target that is the source.
- Refuse a source with `mesh` or `sta` interfaces unless the user unticks them (a mesh join cannot be copied blindly).
- Radios: map by band and capability from `iwinfo info`; if the target lacks a band, skip those networks and say which.
- Refuse when the source has no snapshot newer than the last change it knows of (use the live read, not the snapshot).
- Package-dependent items (802.11r, usteer) check the target has the package; otherwise skipped with a reason, not installed.

#### Data

`device_templates` is not needed in the first version: the plan is built on demand from the live source. If saved templates are wanted later, store the plan **without** secrets plus a reference to the source device, never a secret copy. Run state goes in a new table `template_runs(id, source_id, target_id, plan JSONB, status, backup_id, created_by, created_at, finished_at)` (plan holds no secrets).

#### Tests

Fixture-based plan building (AX23 to a second AX23 fixture, router to AP, band mismatch), the never-copied list (a test that feeds every secret-looking option and asserts none reach the plan or the audit), apply on the lab VM pair, then AX23 to a spare device if one exists. Independent review needed.

### Cross-cutting

- **Audit action names:** `device.wifi_secret.*`, `shared_settings.wifi_network.*`, `device.template.*`.
- **Docs:** each slice updates [api.md](api.md), the in-app help text, and the plan.md row in the same PR.
- **Demo mode (`VITE_DEMO=1`):** each new UI gets demo data in `web/src/demo.ts`; secrets in demo are fake strings.
- **Rollback of the feature itself:** all tables are additive; dropping them loses history only, never device state.
- **Static analysis:** gosec and Semgrep will flag secret handling; resolve by design (no logging), not by suppression, unless the finding is a false positive with a comment saying why.

### Order and open questions

Build order: S4, W1, W2, W3, W4, F1, F2, F3, F4, T. W and F1 can run in parallel with S4 by different agents since they touch different files, but W3 and F2 need S4 merged.

Open questions for Nishant (defaults in brackets, so an implementer need not wait):

1. Allow a typed passphrase as well as a generated one in S4? [Yes, both.]
2. Template: copy Wi-Fi passphrases from the source, or make the user type them again? [Copy through the sealed path, since a typo on a new AP is the likelier failure.]
3. Interfaces on the main router (W1): lab and AX23 only until he is at his desk? [Yes.]
4. Should fleet passphrases (F2) exist at all, or is per-device S4 enough? [Build F2 after S4 is proven on the AX23.]

## Shared settings and fleet preview: design (pillar 7)

Plan Section 14 (central settings). Status: approved 2026-11-05. S1 built 2026-11-05 (run table `shared_settings_runs`, entries reuse the roaming entry shape with an `items` list; one active apply at a time; undo only for the newest run still in effect). S2 built 2026-11-10: read-only drift from each device's latest snapshot, Adopt writes a device-scoped profile entry, Revert starts a preview limited to one device through the normal apply path. S3 built 2026-11-10: 802.11w, country code, channel width and roaming helpers keyed by SSID plus band, mapped to each device's own wifi-iface or radio sections, with a reconnect acknowledgement at apply. The dedicated R1 panel remains for package-aware previews and its run history. The fleet preview can also be limited to a chosen device set.

### Goal

Set a value once and have every device that should follow it show a preview, then apply safely. Replaces "open each device and type it again".

### Model

A **profile entry** is one curated setting key (from `settings_schema.go`) with a value and a scope: `all`, `role` (router or AP) or `device`. The narrowest scope wins. Table `shared_settings(key, scope_kind, scope_ref, value, updated_by, updated_at)`, `scope_ref` is NOT NULL: empty string for `all`, `router`/`ap` for role, device id for device. Unique on `(key, scope_kind, scope_ref)`, so a global key has exactly one row. Additive migration; dropping the table loses only the profile, never device state.

Only keys already in the curated schema are allowed. No raw UCI, no secrets, no Wi-Fi passphrases (those wait for Section 9 secret writes).

### Slices

| Slice | Content | Device test |
|---|---|---|
| S1 | Safe keys only: `system.timezone`, `system.zonename`, `system.ntp.enabled`, `system.ntp.server`, `dhcp.dnsmasq.domain`. Store profile, resolve per device, fleet preview, apply. | AX23 Saturday |
| S2 | Drift column, Adopt (device value becomes profile) and Revert (apply again). | none |
| S3 | Wi-Fi keys (country, channel width, 802.11w). Wi-Fi entries are keyed by stable network identity (SSID plus band), not by UCI section name; each device maps that to its own section at render time, as R1 does today. R1 roaming profile moves onto this path. Needs the disruption tickbox. | AX23 |
| S4 | Secret keys via Section 9. | lab plus AX23 |

S1 is the next build. Management and disruptive keys (SSH, LAN, DHCP pool, firewall) stay per-device until a later decision.

### Fleet preview (S1)

1. `POST /api/shared-settings/preview`: resolves every enrolled device, reads its live `uci export` over verified SSH (bounded concurrency, same budget as the roaming preview, membership from live config, never snapshots), and builds one ordinary settings-batch preview per device via the existing batch code.
Before building a batch, resolved keys whose value already matches the live device are dropped and reported as `unchanged` (the batch code rejects a request containing a no-op). A device with nothing left is `unchanged` as a whole. `dhcp.dnsmasq.domain` is offered only on devices detected as running dnsmasq DNS/DHCP (plan plan-details.md Section 7); others are `skipped` with a reason. Until that detection exists, S1 ships without this key.
2. Result per device: `ready` (with before/after), `unchanged`, `skipped` (key not present, device unsupported, with reason) or `unreadable`. Header: "3 devices change, 1 already matches".
3. Previews expire after 10 minutes like single-device batches.

### Apply

Reuse the roaming-run engine: one run row, one device at a time, existing batch apply (rpcd session, staged UCI, 60 s device-side rollback, read-back, confirm, audit). First failure or rollback stops the run; later devices are marked not changed. Interrupted runs are marked failed after the same timeout. A device changed after the preview fails its own stale check; nothing is overwritten.

Order: APs first, router last, so a router mistake never strands the APs that were already changed. S1 keys do not touch Wi-Fi, so no clients are disconnected and no tickbox is needed. SSIDs and passwords are never touched.

### Undo

Same as roaming undo: a separate `undo` run restores backed-up values and removes options that were absent. One active run at a time (partial unique index).

### API (S1)

`GET/PUT/DELETE /api/shared-settings` (admin; list, set, remove an entry), `POST /api/shared-settings/preview`, `POST /api/shared-settings/runs/{id}/apply`, `POST .../undo`, `GET /api/shared-settings/runs`. All admin, all audited, errors sanitised.

### UI

Configuration page, new "Fleet settings" panel: table of keys with value and scope, role override chips, "Preview" button, per-device result list, one Apply. Plain labels, `?` help, no new dependency.

### Decisions for Nishant

1. Start with S1 safe keys only? (recommended: yes)
2. Apply order APs then router? (recommended: yes)
3. Keep management keys per-device only for now? (recommended: yes)

### Test plan

Go unit tests for scope resolution and preview building; Postgres test for the run lifecycle; lab script step in `openwrt-lab-test.sh` (timezone and NTP on a lab device); AX23 on Saturday 2026-11-07: set timezone fleet-wide, confirm rollback arms and Keep works, clients stay connected.

## Device settings batch changes

Blueprint for ORIO-4. This is a docs-only deliverable; no application code, tests, or
migrations are changed here.

### Goal and user-visible behavior

An administrator opens a device's settings page, edits several curated fields at once,
and submits them as one batch. Every edited row validates in the page itself: an invalid
row shows its message inline and the submit button stays disabled until the row is fixed.
Submit stores one preview (a diff plus a keyed version token per UCI package) and writes
nothing to the device. Apply is a separate confirmed action that takes a baseline
encrypted snapshot, stages every value in one rpcd session, applies once with the
60-second rollback armed, reads every changed value back over a fresh SSH connection, and
confirms or rolls back. Each user action produces one audit event for the whole batch,
not one per setting.

### Non-goals

Copied from the issue and binding:

- Applying a batch across more than one device.
- Scheduling or deferring application.
- Applying settings during or after a firmware flash.
- Any new runtime service (Redis, worker, queue).
- Redesigning the settings editor layout.

Additional non-goals for this change:

- Secret (Wi-Fi key, RADIUS secret) writes, management-access fields, and the raw UCI
  editor. `batchEditableField` keeps them locked (`cmd/openmanage/settings_schema.go:319`).
- Changing the 10-minute preview TTL, the 1-12 item / 4-section limits, or the apply
  engine.
- A client-side validation engine that can bypass or replace server validation. The
  server stays authoritative in every case.

### Current state

Most of this feature already exists on `main`. This section is the baseline the delta is
measured against, so the implementation stage does not rebuild it.

#### Backend

| Concern | Location | Behavior today |
|---|---|---|
| Routes | `cmd/openmanage/main.go:306-309` | `GET/POST /api/devices/{id}/config-change-batches` and `POST .../{change}/apply`, `POST .../{change}/undo` |
| Create/preview handler | `cmd/openmanage/config_change_batch.go:203-267` | Validates, checks versions, builds diff, inserts one preview row and one audit event. Reads the live UCI export once over pinned SSH. Writes nothing to the device. |
| Input validation | `cmd/openmanage/config_change_batch.go:67-116` | Unknown keys, non-editable fields, duplicates, item/group caps, missing disruption ack, and per-field `validate()` all produce 400. |
| Staleness | `cmd/openmanage/config_change_batch.go:118-129`, `:235-238` | Compares the page's `base_versions` with a fresh export; mismatch is 409 and returns before any insert. |
| Preview record + audit | `cmd/openmanage/config_change_batch.go:291-322` | One row in `config_changes` (`setting='settings.batch'`) and one `device.config_batch.preview` audit event listing only setting keys. |
| Apply | `cmd/openmanage/config_change_batch.go:393-456`, `:458-653` | Claims the row under the per-device lock, re-reads the export and old values, re-checks the disruption ack and mesh gate, snapshots, stages, applies with rollback, verifies, confirms, then writes one `device.config_batch.<outcome>` audit event. |
| Authorization | `cmd/openmanage/main.go:479-491` | `requireAnyRole(w, r, "admin")` writes 403 with a generic message and returns. No audit row is written for the denial. |
| Schema | `cmd/openmanage/settings_schema.go:42-71`, `:300-333` | `/api/config-schema` returns curated fields with `kind`, `min`, `max`, `options`, `help`, `risk`. Validators are Go functions and are not serialized. |
| Settings read | `cmd/openmanage/settings_view.go:52-98`, `:102-154` | `GET /api/devices/{id}/settings` runs one live `uci export`, redacts secret-looking values, and returns a keyed `version` per package. |
| Error sanitation | `cmd/openmanage/operations.go:300-318` | SSH stderr, raw exit text, and output are never placed in `operationResult.Error`; callers see fixed messages. Batch errors use `settingsReadError` (`config_change_batch.go:345-353`) plus generic detail strings. |
| Migrations | `cmd/openmanage/migrations/031_config_change_batches.sql`, `044_editor_batch.sql` | Additive `batch_changes`, `base_versions`, `disruption_acknowledged`, `editor_batch`. |

#### Frontend

- `web/src/components/DeviceSettings.tsx:96-100` derives `changedFields` from drafts and
  live values.
- `:118-129` sends `base_versions`, `changes`, and `acknowledge_disruption` to the preview
  endpoint.
- `:182-186` renders the batch form and disables submit only for `busy`, no changes, or an
  unacknowledged disruptive change. There is no per-row validation and no row error text.
- `:180` renders each editable row; `web/src/settings.css:17-31` has the row and editor
  styles but no error style.
- `web/src/types.ts:15` is the browser-side `SettingField`; it has no validation metadata.

#### Tests and docs

- `cmd/openmanage/config_change_batch_test.go:41-207` covers validation, version
  matching, old-value matching, unlock rules, and grouping with pure unit tests.
- `:209-237` asserts all three batch routes answer 403 for `operator` and `readonly`.
- There is no endpoint-level test that an unknown key leaves `config_changes` empty, that a
  stale `base_versions` returns 409, or that a 403 writes an audit event.
- `docs/api.md:84-86` and `:98` document the endpoints, limits, and rollback semantics.

#### History

`23e7dd4` added the stale-checked settings batches; `e51c555` added list settings;
`3475f57` added history Undo. The acceptance criteria in ORIO-4 describe this built
feature, so the work below is a gap-closing delta, not a greenfield build.

### Gap analysis against ORIO-4 acceptance criteria

| Acceptance criterion | Status | Evidence / gap |
|---|---|---|
| Admin submits N changes for one device as one batch, one audit event | Met | `insertConfigBatchPreview` writes one `device.config_batch.preview` event for the whole batch (`config_change_batch.go:318-320`); apply writes one outcome event (`:441-443`). Preview and apply are two audited steps, not one event per setting. |
| Unknown setting keys reject 400, nothing written | Met, under-tested | `validateConfigBatch` returns 400 before any key/DB/SSH work (`:67-116`, called at `:217-221`). Add an endpoint test that also asserts zero `config_changes` rows. |
| Stale inventory snapshot rejects 409, nothing written | Met, under-tested | Version mismatch returns 409 before the insert (`:235-238`). Add an endpoint test with a fake device and a stale version map, asserting zero rows. |
| Creating a batch never contacts the device; stores intent only | **Conflicting** | The preview handler performs one bounded read-only `uci export` (`config_change_batch.go:229-234` via `readDeviceUCIExport`/`openDeviceSession`) to compute old values and reject a stale page. See "Decision needed". |
| Non-admin 403 and the rejection is audited | **Gap** | 403 is correct, but `requireAnyRole` writes no audit event (`main.go:479-491`). |
| Error bodies/logs contain no credentials, device output, or raw upstream text | Met, prove it | Operation errors are sanitized (`operations.go:300-318`); batch detail strings are fixed. Add a test that a fake device's stdout/stderr sentinel never appears in a response. |
| Settings page shows per-row validation error, disables submit until fixed | **Gap** | No client validation, row error UI, or submit gating (`DeviceSettings.tsx:96-101`, `:182-186`). |

### Decision needed (one question, recommended default)

Criterion 4 says "Creating a batch never contacts the device; it stores intent only."
The built feature deliberately reads the live configuration once at preview to compute
the before/after diff and to refuse a stale page (also required by `plan.md` Section 3 and
`AGENTS.md`: "Preview with a diff; refuse if the device config changed since the preview").
The read is bounded, read-only, and changes nothing.

Options:

- **A (recommended, no change):** Keep the one read-only export at preview. "Create"
  stores intent and never writes to the device; the live read is the stale check. This is
  the smallest diff, preserves the current safety model, and keeps the diff accurate.
- **B (meets criterion literally):** Build the preview from the latest encrypted
  `config_snapshots` row instead of a live read (`config_snapshots.go:190` stores the
  encrypted export). Return 409 when there is no snapshot or it is older than a freshness
  window, or when its keyed versions do not match the page. The settings page would need
  to capture or refresh a snapshot on load. This removes device contact from create but
  makes create depend on snapshot freshness and adds failure modes when snapshots are
  absent.

The question for the owner: **May preview keep its single bounded read-only export
(Option A), or must POST create the batch from the last stored configuration snapshot with
zero device contact (Option B)?** The plan below is written for Option A and marks the
only place Option B changes the work.

### Proposed change, file by file

#### 1. Serialize per-row validation from the server (`cmd/openmanage/settings_schema.go`)

Add one exported JSON field to `settingField`:

```go
// Rule names the client-side check for this field. The browser uses it for
// immediate per-row feedback; the server still re-validates every value.
Rule settingRule `json:"rule"`
```

with a small `settingRule` string type covering the validators the curated editor can
produce:

- `text` (at most 1024 bytes, no NUL/CR/LF)
- `enum` (one of `Options`)
- `bool` (`0`/`1`)
- `int` (`Min`..`Max`, canonical decimal)
- `hostname`
- `ipv4`
- `ssid` (1-32 bytes, no control characters)
- `list` (1..8 non-empty unique lines)
- `ntp_server_list` (`list` plus hostname-or-IP per line)
- `channel` (`auto` or 1..233, canonical decimal)
- `mobility_domain` (four hex characters)
- `uci_local_bool` (UCI boolean spellings; UI only sends `0`/`1`)

Set `Rule` in the existing constructors (`field`, `enumField`, `stringField`,
`ssidField`, `channelField`, `intField`, `boolField`, `hostnameField`, `ipv4Field`,
`listField`, `roamingBoolField`) and in the inline `mobility_domain` field at
`settings_schema.go:388-397`. `getConfigSchema` (`:300-314`) then serializes it with no
extra code.

Add a Go table test that every field for which `batchEditableField` is true has a known,
non-empty `Rule`, and that `wirelessField` covers every Wi-Fi option the editor exposes.
This prevents a new editable field from silently shipping without row validation. The
server remains authoritative; a wrong client rule can only change submit gating, never
bypass validation.

This avoids duplicating ~12 validators in TypeScript. If the owner prefers zero
duplication even at the cost of a network round trip, the alternative is a
`POST /api/devices/{id}/config-change-batches/validate` handler that calls the same Go
validators and returns `{errors: {setting: message}, form_error}`. Do not implement both.

#### 2. Browser validation module (`web/src/settingsValidation.ts`, new)

A pure module:

```ts
export function validateDraft(f: SettingField, value: string): string | null
export function byteLength(value: string): number   // TextEncoder, for SSID
```

It mirrors the rule names above and returns the same user-facing text as the Go
validators (including "at most 1024 characters", "must be 0 or 1", "must be a whole number
between X and Y", "must be one of ...", the SSID byte/control rule, the channel rule, the
mobility-domain rule, and the list blank/duplicate/entry-count rules). Keep it free of
React so it is easy to review and could be tested later if a JS test runner is added (none
exists today; `web/package.json` has only `dev`, `build`, `preview`).

#### 3. Per-row errors and submit gating (`web/src/components/DeviceSettings.tsx`, `web/src/types.ts`)

- `web/src/types.ts:15`: add `rule?:string`.
- In `DeviceSettings`, compute once per render:
  `const fieldErrors = Object.fromEntries(changedFields.map(f => [f.key, validateDraft(f, drafts[f.key]) ?? ""]))`
  and `const invalid = Object.values(fieldErrors).some(Boolean)`.
- Render the error inside the row (`settings-field`), with `role="alert"` and a stable id,
  and set `aria-invalid` plus `aria-describedby` on the input. Show it only for changed
  fields so an unchanged current value is never flagged.
- Disable the preview button for `invalid` in addition to the existing
  `busy || !changedFields.length || (hasDisruptiveChange && !ackDisruption)`
  (`DeviceSettings.tsx:185`). The disabled state must clear as soon as the draft becomes
  valid again.
- Clear the inline error for a row when it stops being changed, and keep the existing
  "a new edit clears the preview" behavior (`:180`).
- On a server 400, keep showing the message in the existing `message` area; the response
  body is already sanitized.

#### 4. Add a `settings-field-error` style (`web/src/settings.css`)

A compact red message under the editor control, matching the existing dark palette; no
layout rework.

#### 5. Audit the authorization denial (`cmd/openmanage/config_change_batch.go`)

Add one helper in the same file:

```go
// auditBatchDenied records a refused settings-batch action. It is best effort: a
// database failure must never replace the 403 the caller already received.
func (a *app) auditBatchDenied(r *http.Request, operation, deviceID string)
```

It writes `device.config_batch.denied` with `{"operation": ..., "role": ...}` only. It
must not store the request body, setting values, or device output. It returns early when
the request has no authenticated user (401 is not a role denial) and when `a.db` is nil
(handler unit tests build `&app{}`).

Call it in `previewConfigChangeBatch` (`:209-211`) and `applyConfigChangeBatch`
(`:400-402`) when `requireAnyRole` returns false, and in the same place in the undo
handler if it has one. Do not change `requireAnyRole` globally: other endpoints have their
own auditing expectations, and this issue only asks for batch denials.

The audit write must use its own short-lived context (2 s) and commit independently of
the request, because the request context may already be cancelling.

#### 6. Tests

New/extended Go tests (PostgreSQL-backed where marked):

1. `cmd/openmanage/config_change_batch_test.go` (pure):
   - every `batchEditableField` field has a `Rule`;
   - `validateDraft`-equivalent table (Go side) keeps the same messages after the
     constructors are annotated.
2. Handler-level 400 without a device (no DB, no SSH):
   - POST preview with `{"setting":"system.definitely_not_real","value":"x"}` and a
     valid `base_versions` map returns 400 and the handler never reaches
     `encryptionKey`/`readDeviceUCIExport`. Assert the body does not contain the key's
     value or a device sentinel.
3. Handler-level 403 and audit (PostgreSQL, admin seeded):
   - operator/readonly POST preview and apply return 403;
   - exactly one `device.config_batch.denied` row exists, with `role` and `operation`
     details, and the body is the generic message.
4. 409 stale preview (PostgreSQL + fake SSH):
   - add the small `batchDeviceDeps` seam described below, serve a fake `uci export`
     whose computed versions differ from the posted `base_versions`, assert 409 and zero
     rows in `config_changes` for the device.
5. 200 preview (PostgreSQL + fake SSH):
   - assert one `config_changes` row, one `device.config_batch.preview` audit event with
     the sorted setting keys, and no device write command in the fake session's log.
6. Secret sanitation:
   - fake device stdout/stderr containing a sentinel token; assert the error response and
     the audit detail contain neither the sentinel nor raw SSH text.

The fake device can reuse `startFakeSSH` (`cmd/openmanage/dhcp_reservation_run_test.go:158`)
and `generatedSigner` from the existing test helpers. To reach it without dialing
`target.Address:22`, add an injection seam modeled on `app.reservationDeps`
(`cmd/openmanage/main.go` app struct + `dhcp_reservation_changes.go:548-578`):

```go
// batchDeviceDeps replaces the device-side effects of a settings batch; tests set it.
// Nil means a real pinned SSH session and real snapshots.
batchDeps func(ctx context.Context, deviceID, userID string) (batchDeviceDeps, string)
```

with `batchDeviceDeps{export func() (uciConfig, error), open func() (*deviceSession, error),
snapshot func(final bool) string}`. Preview uses `export`; apply uses `open` for staging,
`export` for the pre/post checks, and `snapshot` for baselines. The real implementation is
one `loadDeviceTarget` followed by closures around `openDeviceSession`, exactly like
`reservationDepsFor`. This is test-only indirection and does not change production
behavior. If the reviewer wants a smaller diff, keep the pure decision function tests and
drop the fake-SSH integration test, but then the 409 and 200 paths are only unit-tested.

Option B (if chosen) additionally needs:
- a pure `buildBatchFromSnapshot(snapshotText, key, baseVersions, changes)` test for the
  stale/absent snapshot 409;
- a test that the create handler makes no SSH call (fake opener that fails the test if
  called).

No frontend test runner exists, so the row-validation work is verified by `npm run build`
(TypeScript catches shape errors) and a manual browser check listed under "Test plan".
Adding Vitest is out of scope and would be a new dependency.

#### 7. Documentation

Update `docs/api.md:84-86` to state:
- preview rejects unknown keys with 400 and a stale `base_versions` map with 409, and
  writes nothing;
- a refusal for a non-admin caller is audited as `device.config_batch.denied`;
- the per-row `rule` metadata in `/api/config-schema` is advisory UI metadata and the
  server re-validates;
- preview performs one read-only `uci export` (Option A) or none (Option B), whichever the
  owner chooses.

No `plan.md` change: pillar 7 already records batch writes as built.

### Data and migration impact

- No migration. The change adds an audit action string and a JSON field on an existing API
  response; both need no schema.
- Old app / new app: an older server ignores the new `rule` field because it is served by
  the same endpoint and unknown fields are ignored by the browser build. An older browser
  build simply never sends the new validate request and keeps working against the current
  server.
- Rollback: revert the code. New `device.config_batch.denied` audit rows remain and are
  readable by the older `listAudit` implementation because the table shape is unchanged.
  No configuration data, preview rows, or snapshots are touched. No data loss.
- The Go tests in item 4 create rows only in the disposable test database
  (`OPENMANAGE_TEST_DATABASE_URL`).

### Security impact

- Authorization: unchanged (admin-only). The new behavior is that denials are recorded;
  the denial audit deliberately stores only the role and operation, not the caller's
  payload, which may be hostile.
- Secrets: batch-editable fields exclude secrets by construction
  (`settings_schema.go:319-333`). Rule metadata and row errors therefore cannot contain a
  Wi-Fi key or RADIUS secret. No values are logged.
- Untrusted input: every setting key is still looked up in the curated registry and every
  value is re-validated server-side. The client rule is UX only.
- Device output: unchanged. The SSH layer already strips stderr/raw output
  (`operations.go:300-318`); the new tests prove it for this path.
- Network targets: Option A keeps the existing single SSH connection to the enrolled
  device on port 22, bounded by `healthCheckTimeout`/`changeStepTimeout`. Option B removes
  that connection at create and must still re-read live at apply.
- CSRF: the existing middleware covers all POSTs (`main.go:465-471`).
- Denial audit is best effort with a short timeout so a database problem cannot hide the
  403 or hold the request open.
- No new dependency, secret, or container.

### Test plan

Run from the repository root unless stated. These are the commands from `AGENTS.md` and
`AGENTS.md:29-33`.

```powershell
cd web && npm ci && npm run build
cd ..
gofmt -l cmd/openmanage/*.go
go vet ./...
staticcheck ./...
go test ./...
docker compose config
docker build -t openmanage:local .
```

PostgreSQL-backed tests need a disposable database:

```powershell
$env:OPENMANAGE_TEST_DATABASE_URL = "postgres://user:pass@localhost:5432/openmanage_test?sslmode=disable"
go test ./...
```

For the strongest pre-handover evidence, also run `go test -race ./...` with the same
variable, matching `pr-validation.yml:101`.

New tests to run explicitly while iterating:

```powershell
go test ./cmd/openmanage -run 'TestBatchEditableFieldRules|TestConfigBatchEndpointsRequireAdmin|TestConfigBatchUnknownKey|TestConfigBatchStalePreview|TestConfigBatchDeniedAudit|TestConfigBatchPreviewAudit|TestConfigBatchNoDeviceOutput'
```

Manual browser check (no JS test runner exists):

1. Open a device's settings page as admin.
2. Enter a hostname with a leading hyphen, channel `999`, and an IPv4 field with
   `999.1.1.1`; each row shows its message and Preview stays disabled.
3. Fix each row; Preview becomes enabled.
4. Submit, confirm the diff, apply, and confirm the history row.
5. As operator, POST the preview endpoint with curl and confirm 403; as admin, confirm the
   `device.config_batch.denied` row appears in the audit log.

If the environment has no Docker or no PostgreSQL, report which commands could not run and
why; do not claim them.

### Risks and open questions

1. **Criterion 4 interpretation (blocking question).** Recommended default: Option A, keep
   the single read-only export. It is the built design, it makes the diff truthful, and it
   is required by the Section 3 workflow. If the owner chooses B, add the snapshot path as
   a separate commit in the same PR and keep apply's live re-check.
2. **Client/server validation drift.** Recommended default: one `Rule` per field plus a Go
   test that every editable field has one; the server remains authoritative, so drift can
   only over- or under-enable the button. If drift is unacceptable, use the validate
   endpoint alternative instead of the rule module.
3. **SSID byte length in the browser.** Recommended default: `TextEncoder().encode(value).length`
   to match Go's `len(v)` (bytes), not `value.length` (UTF-16 units).
4. **Validation blocking submit when the server is slow.** Recommended default: local rules
   run synchronously, so submit gating does not depend on the network. Only the server 400
   remains a network event.
5. **Denial audit failure.** Recommended default: log nothing extra, return the 403, and do
   not retry; a missing audit row is preferable to a failed request. Do not let the audit
   error change the status code.
6. **"One audit event" wording.** Recommended default: keep one event per user action
   (preview, apply, denial), not one event for the entire preview+apply lifecycle; the
   Section 3 rule requires every step audited.
7. **Repeated denied attempts.** Recommended default: no extra rate limit in this change;
   they are already authenticated admins/operators and the existing login limiter targets
   unauthenticated guessing.

### PR slicing

One implementation PR (the pipeline has one implement stage). The backend audit and tests
and the frontend validation are one user-visible behavior; splitting by layer would make
the feature unverifiable end to end. Suggested commits:

1. `settings_schema.go` rule metadata + Go rule tests.
2. `config_change_batch.go` denial audit + `batchDeps` seam + endpoint tests.
3. `web/src/types.ts`, `web/src/settingsValidation.ts`, `DeviceSettings.tsx`,
   `settings.css`.
4. `docs/api.md`.

If the owner chooses Option B, put the snapshot-sourced create in its own commit before
commit 2 and keep the UI unchanged; the stale-snapshot tests move with it.

### Done checklist for the implement stage

- [ ] Unknown key: 400, zero `config_changes` rows, no SSH call.
- [ ] Stale page: 409, zero `config_changes` rows, no SSH call.
- [ ] Preview: one `config_changes` row, one preview audit event, no device write.
- [ ] Apply: existing rollback/verify/confirm behavior unchanged, one outcome audit event.
- [ ] Non-admin: 403 and one `device.config_batch.denied` audit event.
- [ ] Errors: no credential, device output, or raw upstream text in body or audit.
- [ ] Settings page: inline row error and disabled submit until the row is valid.
- [ ] All commands in "Test plan" run and reported with results, or explicitly listed as
      not run with the reason.
- [ ] `AGENTS.md` Section 18 completion report in the PR body.

## Design notes: 7. Central settings: model

- **Shared settings with scopes:** defined once for all devices, a role (routers or APs), or one device; narrower scope wins. Candidates: Wi-Fi networks, country, timezone, NTP, roaming profile, admin access. DHCP and DNS are not assumed to be on the router: OpenManage finds which devices run them (dnsmasq, odhcpd, or external such as AdGuard Home) and offers those settings only there, per service, each with the subnets it serves.
- **Rendered per device:** intent mapped to each device's radios and sections, diffed against the latest snapshot, one fleet preview (for example "3 devices change, 1 already matches"), applied via the Section 3 workflow.
- **Drift is a choice:** "differs from profile" with Adopt (update profile) or Revert (apply again).
- **Per-device pages** for device-only settings (interfaces, ports, router firewall), grouped like LuCI (System, Network, Wireless, DHCP/DNS, Firewall, Software).
- **Raw UCI editor** (admin-only), validated by option type.
- **UI system (built 2026-11-08):** `web/src/theme.css` is a later-loaded visual layer (palette, shell, cards, tables, controls) so pages can be polished without rewriting markup. The Wi-Fi page is tabbed (Overview/Roaming/Channels/Guests/Advanced), People is its own section, Firmware updates is a four-step single-device flow, and drift review offers Accept / Restore a backup / Edit settings. Selects use a custom chevron; a light theme is deferred.
- **Adopted UI patterns** (ideas only; written fresh, no code taken from untangled, which is GPL):
  - **Rollback-confirm:** the Section 3 apply arms a rollback timer on the device (`uci apply` with rollback, 60 s). The browser shows only the countdown and a Keep button. If the browser, server or SSH link drops, the device reverts by itself. Keep sends `uci confirm` before the timer ends. The UI never runs the timer.
  - **Install-package cards:** an advanced screen for an optional feature (QoS, VPN) whose package is missing shows an "install package X" card, not an error. The install is a typed, user-started operation that updates the desired set.
  - **Plain layout:** plain-language labels, "Advanced" disclosures collapsed by default, and a `?` help beside each setting with a short explanation.
  - **Lightweight:** no CDN, external fonts or scripts, and no telemetry. Known gap: `web/src/styles.css` still imports Google Fonts; fix in a separate change.
  - **Screen per feature:** each settings page lives in its own module, with its logic kept apart from the UI. Current `web/src` keeps components in `components/`; the split is a later refactor, not part of this change.
- **Best-practice checks per role**, read-only from snapshots, can ship early. AP: DHCP off unless deliberate, gateway and DNS point to a working DNS server, WAN unused. Router: SSH and LuCI on LAN only, WAN input rejected, UPnP off unless wanted. Any device: NTP set. Any Wi-Fi: country code, WPA2/WPA3 with 802.11w, sensible widths, uniform roaming. Each finding has severity and reason and can be dismissed per device; fixes use the normal workflow.

## What is built

read-only settings view (secrets redacted); batch writes for curated fields; C1 best-practice checks, C1b dismiss, C1c fixes, C1d and C1e undo, C1f mesh-on-AP guard; S1 fleet safe keys (timezone, zone, NTP); S2 drift with Adopt (device value becomes a device-scoped profile entry) and Revert (per-device preview using the normal apply path); S3 shared Wi-Fi keys (802.11w, country code, channel width, roaming helpers) keyed by SSID plus band, mapped to each device's own radio sections, with the reconnect tickbox. The dedicated R1 panel remains for package-aware previews and its history. Fleet preview can be limited to a chosen device set. S4 Wi-Fi passphrase writes: sealed preview/old values, generated-once passphrase, stale check, baseline snapshot, 60 s rollback, fresh read-back, confirm, wipe on every terminal state. W1: editable fields for every live network interface, with management-interface address changes behind the typed device name, a private/unicast/conflict probe, a verified reconnect at the new address before confirm, a pending move row and startup reconciliation (`devices.address` is updated only after the verified confirm). W2: dnsmasq and DHCP-pool fields from the live configuration, with DNS-service detection and DHCP-option validation; APs cannot allocate DHCP pools or enable their DHCP server, and pool ranges must stay inside the interface subnet. W3: per-network Wireless fields (SSID, encryption, hidden, isolation, network, WMM, DTIM, inactivity, roaming helpers) and per-radio country/channel width/transmit power from the live configuration. W4: one device Settings tab with Interfaces, DHCP and DNS, Wireless, System, Firewall and Raw UCI sub-pages. F1: fleet keys for the dnsmasq domain, upstream DNS servers and DHCP lease time, mapped to the live anonymous dnsmasq section. F2/F3: fleet-shared Wi-Fi SSID and sealed passphrase per SSID+band, preview/apply APs first with the disconnect tickbox, and keyed-hash passphrase drift with Revert. F4: Fleet settings shows which scope wins on each device and why. T: new device from template, built on demand from two live reads, with curated system, DHCP/DNS, interface (addresses excluded), radio and Wi-Fi values, a pinned pre-apply backup, one settings batch, and Wi-Fi passphrases through the sealed S4 path. A failed run always records a reason and a reason per item; the pre-apply backup of a failed or partial run stays pinned until an admin releases it from Copy history.
