# Central settings

Part of the plan · all docs

Fleet settings, device settings editor and batch changes. Built features are summarised with a code pointer. Rules, security design, data facts and open items stay here.

Contents:

- [Hard rules](#hard-rules)
- [Secret writes (S4) rules](#secret-writes-s4-rules)
- [Fleet settings (S1-S3, F1-F4) rules](#fleet-settings-s1-s3-f1-f4-rules)
- [Template for a new device (T)](#template-for-a-new-device-t)
- [Device settings batch changes: open items](#device-settings-batch-changes-open-items)
- [Model](#model)
- [What is built](#what-is-built)

## Hard rules

- Never disconnect clients without an explicit tickbox. Enforced on the server, not just the UI.
- SSIDs and passphrases are never changed by anything automatic. Only a user action on a named network may write them.
- Every write: live read over verified SSH, preview with before and after, stale check at apply, device rollback timer (60 s), read-back over a fresh connection, confirm. Reuse `runConfigChangeBatch` (`config_change_batch.go`). No second apply path.
- Management-risk fields (`riskManagement`) need the typed device name and a reachability preflight.
- Secrets are never logged, audited, returned by a list, or put in an error message.
- Additive migrations only. Admin role only. Every write audited, with Undo or a stated reason it cannot.
- UI reuses the shared components in `web/src/components`. No restyling or navigation moves.
- Management address changes: verified reconnect at the new address before confirm. The stored address changes only after a verified confirm. A rollback leaves the stored address alone.
- Keep the editor's refusal of secrets (`batchEditableField`). Secret writes use their own path.

## Secret writes (S4) rules

Wi-Fi passphrase on one personal-security AP network, one device. Not SSID, EAP, OWE, open, `sta`, `mesh`, or fleet-wide.

- Own table (`wifi_secret_changes`), not `batch_changes`. Old and new passphrases sealed with AAD `openmanage:wifi-secret:<new|old>:<id>:<device>`. Both ciphertexts wiped on any terminal state or expiry.
- No undo after confirm (old passphrase is gone). The 60 s device rollback covers failure.
- Options written by encryption base: psk family writes `key`; sae writes `sae_password`; sae-mixed writes what is present. Other types refused. Only those options are set.
- Generated passphrase: 20 chars, no look-alikes, `crypto/rand`. Returned once in the create response only. Typed passphrase never echoed. `Cache-Control: no-store`.
- Apply: admin, `acknowledge_disconnect` required. Re-read and compare the old value (constant time). Baseline snapshot. Stage via `opUCI*` helpers (parameters on stdin, no logging). Re-read. `uci apply` with 60 s rollback. Fresh-connection read-back. Confirm. Wipe ciphertexts. One audit event with change id, section, SSID, options and generated flag only.
- Tests to keep: passphrase length and charset edges, ciphertext fails with wrong AAD, no plaintext in responses or audit (except the one-time generated value), claim race, both ciphertexts NULL after every terminal state.
- Independent review needed for any secret-path change.

## Fleet settings (S1-S3, F1-F4) rules

- **Model:** profile entry per curated key with scope `all`, `role` (router or AP) or `device`. Narrowest scope wins. Table `shared_settings`. Only curated keys; no raw UCI, no secrets.
- **Fleet preview:** read live `uci export` per device (bounded concurrency, 10 min expiry). Keys already matching are dropped and reported `unchanged`. Results per device: `ready`, `unchanged`, `skipped` (with reason), `unreadable`.
- **Apply:** one run at a time, one device at a time, APs before router. First failure or rollback stops the run. Undo is a separate run for the newest run only.
- **Wi-Fi keys (S3):** keyed by SSID plus band, not UCI section name. Each device maps to its own section at render time. Needs the disconnect tickbox.
- **Shared Wi-Fi passphrase (F2):** sealed per SSID+band in `shared_wifi_secrets`. Never returned by the API. Only per-run working copies expire. Changing the passphrase is an all-devices action; a scoped entry cannot rotate it. Apply APs first, router last.
- **Drift (S2, F3):** compare against the latest snapshot. Secrets compared by keyed hash. Adopt is not offered for passphrases. Revert goes through the normal apply.
- **Scope UI (F4):** each key shows which scope wins per device and why.
- **Safe keys (S1):** timezone, zone, NTP. F1 adds dnsmasq domain (needs DNS service detection), upstream DNS, DHCP lease time.
- **Management and disruptive keys (SSH, LAN, DHCP pool, firewall)** stay per-device.
- Where DHCP and DNS run (dnsmasq, odhcpd, or external such as AdGuard Home) is detected per device, not assumed on the router.
- Decisions (owner defaults applied): S4 accepts typed and generated passphrases. F2 only after S4 is proven on the AX23.

## Template for a new device (T)

Copy a working device's setup to a fresh device. Built as a first slice.

- Plan read on demand from both live devices. Never stored with secrets.
- Copied: system timezone and NTP, dnsmasq domain and upstream, LAN pool values only when roles match, interface DNS, MTU, peer-DNS, IPv6, radio country, and per-band SSID, encryption and passphrase when each side has one AP on that band (passphrase through the sealed S4 path).
- Never copied: host keys, root password, authorized keys, hostname, MACs, device radio paths, interface and management addresses, WireGuard or VPN keys, anything secret-looking except the Wi-Fi passphrases above. Listed as skipped in the plan.
- Guards: source and target both verified; refuse target = source; refuse source with `mesh` or `sta` unless unticked; band mismatch skips and says so; package-dependent items skipped when the package is missing (never installed).
- Apply: pinned encrypted backup of target first, then one settings batch. Undo is restore of that backup (no one-click undo; UI says so).
- Address: propose target management IP from the address plan. Never change a connected device's address.

## Device settings batch changes: open items

The editor batch (preview, apply, undo) is built. Gaps against the acceptance list, still open:

1. **Denial audit.** Non-admin 403 on batch preview and apply writes no audit event. Add `device.config_batch.denied` with role and operation only. Best effort, 2 s context, never changes the status code. Do not change `requireAnyRole` globally.
2. **Per-row validation.** Editor shows no per-row errors and does not gate submit. Plan: add a `rule` field per curated field (`settings_schema.go`), a pure `web/src/settingsValidation.ts`, inline `role="alert"` error, submit disabled while any changed row is invalid. Server stays authoritative. Go test that every editable field has a rule.
3. **Under-tested paths.** Add endpoint tests: unknown key gives 400 with zero `config_changes` rows; stale `base_versions` gives 409 with zero rows; denial audit row exists; device stdout and stderr sentinel never reaches a response or audit.
4. **Owner decision (open):** "creating a batch never contacts the device." Option A (recommended, current): keep one bounded read-only `uci export` at preview. It is the stale check and makes the diff truthful. Option B: build preview from the latest encrypted snapshot, returning 409 when absent or old. Ask owner before changing.

Docs to update in the same PR: `docs/api.md` batch section.

## Model

- Shared settings with scopes, rendered per device, diffed against latest snapshot, one fleet preview, applied via Section 3.
- Drift is a choice: Adopt (update profile) or Revert (apply again).
- Device-only settings (interfaces, ports, router firewall) on per-device pages.
- Raw UCI editor: admin only, validated by option type.
- UI: plain labels, "Advanced" collapsed, `?` help beside settings. No CDN, fonts or scripts. Known gap: `web/src/styles.css` imports Google Fonts (separate change).
- **Rollback-confirm:** apply arms a 60 s device timer. The browser shows only a countdown and Keep. If the link drops the device reverts itself. The UI never runs the timer.
- **Best-practice checks** (read-only from snapshots): AP DHCP off unless deliberate; gateway and DNS working; router SSH and LuCI on LAN only, WAN input rejected, UPnP off unless wanted; NTP set; Wi-Fi country code and WPA2/WPA3 with 802.11w. Each finding can be dismissed per device.

## What is built

- Read-only settings view (secrets redacted). Batch writes for curated fields with preview, stale check, apply, undo.
- Best-practice checks with dismiss, fixes through the normal workflow, undo, and a mesh-on-AP guard.
- Fleet S1-S3 (safe keys, drift with Adopt and Revert, shared Wi-Fi keys with the disconnect tickbox, fleet preview limited to a chosen device set). R1 roaming panel remains for package-aware previews.
- S4 passphrase writes (sealed preview, one-time generated value, rollback, wipe on every terminal state).
- W1 interfaces (all live interfaces; management address changes gated by typed name, private-address probe, verified reconnect, pending move row and startup reconciliation).
- W2 dnsmasq and DHCP pool fields with DNS service detection. APs cannot run DHCP pools. Pool ranges stay in the interface subnet.
- W3 per-network Wireless and per-radio country, width, transmit power.
- W4 device Settings tab: Interfaces, DHCP and DNS, Wireless, System, Firewall, Raw UCI.
- F1-F4 fleet keys, shared Wi-Fi passphrase with drift, scope explanation.
- T new device from template (first slice, see above).

Open after built: the batch items above, and the lab and AX23 proof for S4 and W1 (lab first, router last with a recovery path).
