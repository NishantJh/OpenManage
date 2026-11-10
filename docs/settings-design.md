# Central settings: build design (pillar 7)

Status: design for implementation, 2026-11-10. S4 built 2026-11-10 (pending lab check). W1 interface fields built, with management-address edits held back until the new-address verify path exists. W2 DHCP/DNS fields built. W3 per-network Wireless fields built. W4 settings layout built. F1 extra safe keys, F2 shared Wi-Fi network, F3 passphrase drift, F4 scope explanation and T new device from template built. Extends [shared-settings-design.md](shared-settings-design.md) (S1-S3 built) and [plan.md](../plan.md) section 7.

## Goal

Manage a device without opening LuCI. The settings people change most are Interfaces, DHCP, DNS and Wireless. Pillar 7 gets there in four pieces, built in this order:

1. **S4** Wi-Fi passphrase writes (encrypted, shown once, rollback). Prerequisite for the rest of Wi-Fi.
2. **W** Whole-device settings page (Interfaces, DHCP and DNS, Wireless) on the existing batch engine.
3. **F** Fleet settings, second round (more shared keys, SSID and passphrase as shared Wi-Fi network).
4. **T** New device from template (copy a working device's setup to a new one).

One pull request per slice. Each slice is lab-tested first, then on the Archer AX23 (192.168.1.3, AP). The main router (NanoPi R5S 192.168.1.1, PPPoE WAN) is touched last and only with a recovery path.

## Hard rules (apply to every slice)

- Never disconnect clients without an explicit tickbox, enforced on the server, not only in the UI.
- SSIDs and passphrases are never changed by anything automatic. Only a user action on a named network may write them.
- Nothing writes without: live read over verified SSH, preview with before and after, stale check at apply, device-side rollback timer (60 s), read-back over a fresh connection, confirm. Reuse `runConfigChangeBatch` in `config_change_batch.go`; do not write a second apply path.
- Management-risk fields (`riskManagement`) need the typed device name and a reachability preflight, as the batch engine already requires.
- Secrets are never logged, audited, returned by a list endpoint, or put in an error message.
- Additive migrations only. Admin role only. Every write is audited and has Undo or a stated reason it cannot.
- UI work stays small: reuse the U1-U13 components in `web/src/components`; do not restyle or move navigation.

## What already exists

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

## Slice S4: Wi-Fi passphrase writes

### Scope

Change the passphrase of one personal-security AP network on one device. Out of scope here: changing the SSID, enterprise (EAP), OWE and open networks, `sta` and `mesh` interfaces, fleet-wide passphrases (slice F).

### Why not the batch engine

`config_changes.batch_changes` stores old and new values as plain JSON and shows them in history. A passphrase must never land there. S4 uses its own table and handlers but copies the batch apply sequence step for step.

### Data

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

### Which options are written

Read the live `uci export`. For the section (must be type `wifi-iface`, `mode` empty or `ap`, section name checked against the same pattern the editor uses):

| `encryption` base | Options written | Refuse when |
|---|---|---|
| `psk`, `psk2`, `psk-mixed` | `key` | `key` empty |
| `sae` | `sae_password` | `sae_password` empty |
| `sae-mixed` | `key`, and `sae_password` if present | both present and different (LuCI only) |
| anything else | none | always: "no personal passphrase OpenManage can change" |

Only these options are set. `ssid`, `encryption`, `ieee80211w` and all else stay as they are. Verify the SSID is unchanged after apply.

### API (admin only)

- `POST /api/devices/{id}/wifi-secret` body `{section, passphrase?}`. Empty passphrase means generate. Validates 8-63 printable ASCII. Reads the device, resolves options, refuses if the new value equals the current one, seals new and current, returns `201` with the record and a warning. A **generated** passphrase is returned once, in this response only (so it is in the admin's hands before anything is written). A typed one is never echoed. Responses carry `Cache-Control: no-store`. Unused previews expire after 10 minutes (`changePreviewTTL`); a newer preview for the same network replaces the older.
- `POST /api/devices/{id}/wifi-secret/{change}/apply` body `{acknowledge_disconnect: true}`; the server rejects without it. Claims the preview in a transaction (device row lock, one applying per device, refuse during restore, firmware upgrade, package install or another applying change), opens the sealed values, then runs the apply.
- `GET /api/devices/{id}/wifi-secret` history, no secrets.

Generator: 20 characters from `abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789` (no look-alikes) using `crypto/rand`.

### Apply sequence

1. Reread `uci export`; section still exists, SSID unchanged, current passphrase equals the sealed old value (constant-time compare). Else `failed`, "network changed after preview".
2. Baseline snapshot (`captureSnapshot`, as the batch does).
3. rpcd session, grant `wireless` read and write only, `uci set` of the options on the section.
4. Second read after staging; compare again (narrows the race with LuCI).
5. `uci apply` with rollback timer 60 s.
6. New SSH connection; read back; every written option equals the new value and the SSID is unchanged. Else roll back.
7. `uci confirm`. Then follow-up snapshot.
8. Wipe both ciphertexts, write the audit event.

Outcomes `applied`, `rolled_back`, `failed`. Details never contain a passphrase. The audit event holds change id, section, SSID, options and generated flag only. Run the write operations only through the existing `opUCI*` helpers (they send parameters on stdin and do not log input).

### UI

Per the U10 design, the Wi-Fi > Networks SSID card gets a **Settings** button opening a drawer ([ui-v2 design system](ui-v2/design-system.md), "Section 9"). Fields: new passphrase (or "Generate"), show-once box with copy button for a generated one, the disconnect warning with a required tickbox, Apply, then the result and the device rollback status. Reuse existing components; no new dependency. No QR code here (the guest QR feature already exists).

### Tests

- Go: validation edge cases (7, 8, 63, 64 chars, non-ASCII, control chars); option resolution table above; generated passphrase alphabet and length; ciphertext is not plaintext and fails with the wrong AAD; response and audit JSON do not contain the passphrase, except the one-time generated value in the create/preview response (assert on the raw bytes); apply refuses without the acknowledgement; stale old value fails; both ciphertext columns are NULL after every terminal state.
- Postgres test (as `shared_settings_db_test.go`): preview then claim once, second claim is 409, expired preview is wiped.
- Lab (`openwrt-lab-test.sh`): change a passphrase on the lab AP, confirm the read-back, force a failed read-back and confirm the rollback restores the old one; grep the DB dump and the app log for the new passphrase and expect no hits (same method as the add-AP wizard test).
- AX23: change one passphrase on the test AP, reconnect a phone with the new one, then do a deliberate rollback by not confirming.

### Independent review

Needed (secrets, device writes, migration). A read-only review subagent checks: no plaintext anywhere, claim race, wipe on every path, AAD binding.

## Slice W: whole-device settings page

Today `settingsPages` has System, Interfaces, Wireless, DHCP and DNS, Firewall, Software and Raw UCI, but Interfaces and DHCP only cover the `lan` and `wan` sections, and wireless has no per-network page. Goal: the three most used areas complete enough that LuCI is not needed for normal work.

### W1 Interfaces

- List every `network` `interface` section from the live export, not only `lan` and `wan`. Per interface: proto, ipaddr, netmask, gateway, dns, device, mtu, `peerdns`. PPPoE: username (secret-looking? treat `password` as secret, never shown or written here), `ipv6`.
- Fields generated from the live config the way `wirelessFields` does, keyed by section name, with `SectionType` checks.
- Risk: any change to `proto`, `ipaddr`, `netmask`, `gateway` on the interface that carries the management address is `riskManagement`. Compute this server-side by comparing the section's address with the address OpenManage uses for the device (`devices.address`). Other interfaces are `riskDisruptive`.
- Management-risk changes require: typed device name, reachability preflight, and a **verify step from a second path**: after apply, OpenManage must reach the device at the new address before confirm. If the address changed, the confirm connects to the new one; if that fails the rollback timer restores it. This needs a small change to the batch engine (accept a new target address for the verify connection); do it in W1, behind the management-risk flag only.
- On confirm, persist the verified management address in `devices.address`; `loadDeviceTarget` reads that column, so later SSH checks must use the new one. A rollback leaves the stored address alone, so the timer restores the old UCI value and management continues at the old address.
- Built 2026-11-10: the management interface exposes `ipaddr`, `netmask` and `gateway` as editable address fields (`Management` marker on the live interface field) when that interface is static; `proto` stays visible but read-only, and `device` and addresses on other interfaces are not offered because they cannot be verified at a known address. Any address change requires the typed device name at preview and again at apply. The new address must be a private unicast address (not the subnet network or broadcast address), must not be another enrolled device or a local server address, and must not answer with a different pinned host key; the check runs before staging and again immediately before the write. After apply OpenManage reconnects at the new address (bounded to half the rollback window, leaving time for the read-back and confirm), reads the values back, confirms, then updates `devices.address` and audits `device.address_change`. A pending `device_address_moves` row is written first and resolved in the same transaction as the address update; startup reconciliation retries rows younger than an hour, adopts the new address when the device answers there, and marks older or unverifiable rows failed with an audit. If the new address cannot be reached, the rollback timer restores the old configuration and the inventory keeps the old address. Management moves are excluded from the generic undo.
- Not in W1: bridge ports/VLANs (pillar 8), switch config, firewall zones assignment.

### W2 DHCP and DNS

- Fields: dnsmasq `domain`, `local`, `rebind_protection`, `server` (upstream DNS list, validated IPv4/IPv6 with optional `/domain/`), `cachesize`; per-pool `start`, `limit`, `leasetime`, `ignore`, `dhcp_option` (list; only `6` DNS servers and `3` router, `15` domain are accepted in W2).
- Detect which service runs DNS and DHCP (dnsmasq, odhcpd) before offering fields; this is the same detection the S1 `dhcp.dnsmasq.domain` fleet key waits for. Put the detection in one helper (`detectDNSService(cfg)`) used by both.
- Static leases stay in the IPAM reservation flow. Do not duplicate.
- Lowering `limit` or moving `start` is `riskDisruptive` (shows how many current leases fall outside the new range, from the live lease list when available).
- AdGuard is used on the home network as the DNS server: setting a DHCP option 6 that points at it is the normal use. Preview must show the effective DNS list handed to clients.

### W3 Wireless (per network)

Builds on the S3 helpers and the existing live-section fields.

- Per `wifi-iface` (AP): `ssid` (unlock), `encryption` (unlock), `hidden`, `isolate`, `network`, `disabled`, `ieee80211r`, `ieee80211k`, `ieee80211v`, `wmm`, `dtim_period`, `max_inactivity`. Keep the existing SSID and encryption unlock and disruption rules in the engine.
- Per `wifi-device` (radio): `channel`, `htmode`, `txpower`, `country`, `band` (read-only), `disabled`. Reuse the S3 channel width and country validators; channel validation uses the radio's real channel list (`iwinfo freqlist`, read-only op) so no invalid channel can be staged.
- Passphrase: the button from S4, not a field here.
- Creating or deleting a network is **not** in W3 (creation needs S4 plus VLAN mapping, pillar 8 V5).
- Mesh-on-AP guard (`meshGateLive`, C1f) stays in force.

### W4 Layout

One device page tab "Settings" (U8 device page) with sub-pages Interfaces, DHCP and DNS, Wireless, System, Firewall, Raw UCI. Reuse `DeviceSettings.tsx` rendering of curated fields; add a generic "section card" component only if three or more pages need it.

### W tests and rollout

Each of W1-W3: schema unit tests (every field validates good and bad input, risk class assignment), preview tests against saved `uci export` fixtures from the AX23, the router and a stock VM image, lab apply with a forced rollback. AX23: change `dhcp.lan.leasetime` (safe), then a channel width (disruptive, tickbox). Router: DHCP changes only after the lab and AX23 pass; interface changes on the router only with Nishant at his desk.

## Slice F: fleet settings, round two

S1-S3 and the chosen device set are built. Extend, do not replace.

- **F1 more safe keys.** `dhcp.dnsmasq.domain` (needs `detectDNSService`), `dhcp.lan.leasetime`, upstream DNS list, `system.log_*` where present. Keys are added to `sharedSettingKeys` plus a renderer entry; the scope resolver and run engine are unchanged.
- **F2 shared Wi-Fi network (SSID and passphrase).** One entry type `wifi_network` keyed by SSID plus band group (as S3), holding `ssid`, `encryption`, and a **sealed** passphrase stored in a new table `shared_wifi_secrets(profile_key, ciphertext, updated_at)` (AAD bound to the key). Never returned by the API; the UI shows "set" or "not set" and a Replace button that follows the S4 show-once rule. The profile ciphertext is durable in `shared_wifi_secrets`; only the per-run working copies expire (on run completion or after 10 minutes), so a later preview can reuse the profile without asking for the passphrase again. The entry is scoped like other shared keys: a device- or role-scoped profile only previews and drifts the devices it names, and the narrowest scope wins. The sealed passphrase belongs to the SSID+band, not to one scope: a scoped entry reuses it (blank passphrase) and cannot silently rotate it, so changing the passphrase is an all-devices action. Fleet preview reads the devices in the background (the run starts as `previewing` under its own 5-minute budget) and stores all per-device changes in one transaction, so a slow or failed read leaves no half-preview. Fleet preview shows which devices will change and that clients on the old passphrase will be disconnected; apply requires the disconnect tickbox, runs APs first and the router last, one device at a time, and stops at the first rollback. Per-device writes reuse S4's apply sequence, extracted into a shared function that takes the passphrase from a closure, not from a struct that gets logged.
- **F3 drift for secrets.** Drift compares a keyed hash of the device passphrase with the profile's (HMAC with the server key), never the plaintext. Adopt for a passphrase is not offered (it would copy a secret into the profile); Revert goes through F2.
- **F4 role scoping UI.** Show for each key which scope wins on each device, and a "why" line. Data already exists in the resolver.

Order: F1, then S4 must be merged before F2, F3 after F2, F4 any time.

## Slice T: new device from template

Goal: a fresh OpenWrt device (just flashed or reset) gets the setup of a chosen working device with a few clicks.

Built 2026-11-10 as a first slice: the plan is read on demand from both live devices; applying takes a pinned encrypted backup of the target, runs one ordinary settings batch, then copies each selected Wi-Fi passphrase through the sealed S4 path (read from the source live, never in the plan, audit or change history). Copied: system timezone/zone/NTP, dnsmasq domain and upstream servers, LAN pool values when both devices share a role (an access point only copies "DHCP off"), interface DNS/MTU/peer-DNS/IPv6, radio country, and per-band SSID/encryption/passphrase when each side has exactly one access point on that band. Not copied yet, and listed as skipped in the plan: interface and management addresses, radios/SSIDs beyond one per band, roaming helpers and 802.11w (use S3 instead), and anything that looks secret or is not batch-editable. Undo is the restore of the pinned backup; the UI says so and links the backup ID in the run history. The copy card lives on the device Settings tab.

### Source and what is copied

Pick a source device. OpenManage reads its live `uci export` and builds a **template plan**, a list of items the user can untick:

| Copied | Notes |
|---|---|
| Wi-Fi networks (`wifi-iface` AP) | SSID, encryption, and passphrase copied from the source over the S4 sealed path (never shown, never in the plan JSON); radios mapped by band; channels left on auto or the target's default; `country` copied |
| Interfaces | Only if the user ticks it; address is **always** replaced (see below) |
| DHCP and DNS | AP default: DHCP off, DNS to the router (role AP). Router template copies pools |
| System | timezone, zonename, NTP |
| Roaming helpers, 802.11w | from the S3 mapper |

Never copied: host keys, root password, `dropbear` authorized keys, hostname, MAC addresses, device-specific radio paths, `network.*.ipaddr`, wireguard or VPN keys, anything matching `secretOption` except the Wi-Fi passphrases above.

### Flow

1. Enroll the target with the add-AP wizard (password used once, key installed). The wizard ends with "Copy setup from another device?" for APs. A device already enrolled can start the same flow from its page.
2. Choose source; OpenManage reads both devices live.
3. Preview per item with before and after for the target. Address plan: use the IPAM address plan (I5) to propose the target's management IP, role `ap`; never change a connected device's address; if the target already has a reserved lease, keep it.
4. Disruption: if the target currently serves clients, the Wi-Fi items need the disconnect tickbox (same wording as S4). A freshly flashed device usually has none.
5. Apply through the batch engine plus the S4 secret path: items are applied in order system, interfaces (only if ticked), DHCP and DNS, Wi-Fi radios, Wi-Fi networks. One device, one run row, first failure stops. A pre-apply backup of the target is taken (encrypted device backup) and pinned.
6. Undo = restore that pre-apply backup through the existing restore flow, which already needs the backup password and a typed confirmation. Say so in the UI: template apply has no one-click undo.

### Guards

- Source and target must both be enrolled and verified; refuse a target that is the source.
- Refuse a source with `mesh` or `sta` interfaces unless the user unticks them (a mesh join cannot be copied blindly).
- Radios: map by band and capability from `iwinfo info`; if the target lacks a band, skip those networks and say which.
- Refuse when the source has no snapshot newer than the last change it knows of (use the live read, not the snapshot).
- Package-dependent items (802.11r, usteer) check the target has the package; otherwise skipped with a reason, not installed.

### Data

`device_templates` is not needed in the first version: the plan is built on demand from the live source. If saved templates are wanted later, store the plan **without** secrets plus a reference to the source device, never a secret copy. Run state goes in a new table `template_runs(id, source_id, target_id, plan JSONB, status, backup_id, created_by, created_at, finished_at)` (plan holds no secrets).

### Tests

Fixture-based plan building (AX23 to a second AX23 fixture, router to AP, band mismatch), the never-copied list (a test that feeds every secret-looking option and asserts none reach the plan or the audit), apply on the lab VM pair, then AX23 to a spare device if one exists. Independent review needed.

## Cross-cutting

- **Audit action names:** `device.wifi_secret.*`, `shared_settings.wifi_network.*`, `device.template.*`.
- **Docs:** each slice updates [api.md](api.md), the in-app help text, and the plan.md row in the same PR.
- **Demo mode (`VITE_DEMO=1`):** each new UI gets demo data in `web/src/demo.ts`; secrets in demo are fake strings.
- **Rollback of the feature itself:** all tables are additive; dropping them loses history only, never device state.
- **Static analysis:** gosec and Semgrep will flag secret handling; resolve by design (no logging), not by suppression, unless the finding is a false positive with a comment saying why.

## Order and open questions

Build order: S4, W1, W2, W3, W4, F1, F2, F3, F4, T. W and F1 can run in parallel with S4 by different agents since they touch different files, but W3 and F2 need S4 merged.

Open questions for Nishant (defaults in brackets, so an implementer need not wait):

1. Allow a typed passphrase as well as a generated one in S4? [Yes, both.]
2. Template: copy Wi-Fi passphrases from the source, or make the user type them again? [Copy through the sealed path, since a typo on a new AP is the likelier failure.]
3. Interfaces on the main router (W1): lab and AX23 only until he is at his desk? [Yes.]
4. Should fleet passphrases (F2) exist at all, or is per-device S4 enough? [Build F2 after S4 is proven on the AX23.]
