# Settings editor review (pillar 7), 2026-11-11

Scope: batch engine, curated schema, Wi-Fi passphrase path (S4), fleet settings (S1-S3, F1-F4), template copy (T), and the device Settings UI. Reviewed at main `e646400`.

Method: code reading only. Nothing was run on a device or in the lab, and no tests were run. Items marked **(confirm in lab)** rest on OpenWrt behaviour that should be checked on the lab VM before the fix is written.

This file lists findings for another agent to fix. No code was changed. Line numbers are for `e646400`.

## What is sound

- Secrets never enter `config_changes`: `batchEditableField` refuses them, and S4 seals new and old values with a change-bound AAD and wipes both on every terminal state (`wifi_secret.go:372-383`).
- Every write is admin-only, re-reads the device, checks stale versions before and after staging, and takes a baseline snapshot.
- Disruption acknowledgement, SSID/encryption unlock, the typed device name and the AP DHCP guard are enforced on the server, at preview and again at apply.
- Management address moves are careful: conflict probe twice, reconnect at the new address inside the rollback window, pending move row, startup reconciliation (`management_address.go`).
- One apply per device is enforced by the database, and applies are serialised with restore, firmware and package work.

## Priority 1: safety

### P1-1 Confirm is sent before the device has reloaded (confirm in lab)

- Where: `config_change_batch.go:790-840`, `wifi_secret.go:505-547`, `config_changes.go:450-473`.
- Problem: after `uci apply` the engine at once opens a new SSH session, reads UCI back and sends `uci confirm`. rpcd commits first and reloads services about a second later (procd reload delay), and netifd or Wi-Fi then take more seconds. So the "fresh connection" check usually runs against the old running network. The UCI read-back always matches because the commit is already on disk. A change that cuts management after the reload is confirmed, and the 60 s rollback is cancelled. LuCI waits a hold-off (4 s by default) before it confirms for this reason.
- Reachable today: a netmask-only or gateway-only change on the management interface (no `ipaddr` change, so `batchManagementMove` returns nil and the verify uses the old address at once); `network.<x>.device` on a DHCP management interface not named `lan` (`interfaceIsManagement`, `settings_schema.go:713`).
- Fix: after apply, wait a hold-off (5 s, or until `ubus call network.interface dump` and `service list` settle) before opening the verify session, and keep the whole verify inside the rollback window. For any batch that touches `network`, `wireless`, `firewall` or `dropbear`, verify twice a few seconds apart. Apply the same wait in S4 and the legacy single-change path.
- Done when: a lab test applies a batch that breaks management only after reload (wrong netmask on the management interface) and the result is `rolled_back` with the device back on its old config; the existing essential suite still passes.

### P1-2 Free-text fields can stop a service and still be confirmed

- Where: `settings_schema.go:257` (`dhcp.lan.interface`), `:261` and `:607` (`leasetime`), `:410` (Wi-Fi `network`), `:685` (interface `device`), `:128-139` and `:433` (`channel`), `:436` (`htmode`), `:439-448` (`country`).
- Problem: these accept almost any string. A bad lease time ("abc") or pool interface stops dnsmasq; a channel that the radio or country does not allow, or a width the band does not support, stops the radio. SSH still works, the UCI value reads back, so the batch is confirmed and DHCP or Wi-Fi stays down. `docs/settings-design.md` W3 asked for channel validation from the radio's real channel list; it is not built (no `iwinfo freqlist` read exists).
- Fix: validate `leasetime` as `infinite` or number plus `s|m|h|d|w` (minimum 2m); make `dhcp.*.interface` and Wi-Fi `network` a choice of live `network` interface sections, or drop `dhcp.lan.interface` from the editor; validate channel and width against the radio's band and a read-only `iwinfo <radio> freqlist`; make interface `device` a choice of live devices. Add a post-apply health step for the touched service (`pgrep dnsmasq`, radio `up` in `ubus call network.wireless status`) before confirm.
- Done when: unit tests reject each bad value; a lab batch with a channel the radio cannot use is refused at preview; a lab batch that kills dnsmasq is rolled back.

### P1-3 A stuck "applying" passphrase row blocks the device

- Where: `wifi_secret.go:24` (`wifiChangeBusySQL` has no age limit), `:280-285` (stale rows are only cleared inside `applyWifiSecret`), `shared_wifi.go:561-570` (startup recovery skips `wifi_secret_changes` and `config_changes`).
- Problem: if the server restarts during a passphrase apply, the row stays `applying`. Settings batches, restore, firmware upgrade, package reinstall and VLAN changes on that device then answer "a Wi-Fi passphrase change is running" until someone starts another passphrase change on the same device. The reverse also holds: a stuck `config_changes` row blocks passphrase changes until the next batch claim. Sealed passphrases stay in the row meanwhile.
- Fix: in `recoverChangeRunsAtStartup` fail every `applying` row in `wifi_secret_changes` (wipe both ciphertexts) and `config_changes`; no worker survives a restart. Also bound the busy checks by age.
- Done when: a Postgres test inserts an `applying` row of each kind, runs startup recovery, and a batch claim, a passphrase apply and a restore claim all proceed.

## Priority 2: correctness

### P2-1 Fleet DNS-server and lease-time keys cannot be applied from the UI

- Where: `shared_settings_runs.go:45-54` (`Disruptive` only counts `wireless.*`), `:507-514`; `web/src/components/FleetSettings.tsx:73,76,125`; engine check `config_change_batch.go:707`.
- Problem: `dhcp.dnsmasq.server` and `dhcp.lan.leasetime` are `riskDisruptive`. The run is not marked disruptive, so the tickbox is hidden and `acknowledge_disruption:false` is sent. Each device batch then ends "disruptive changes were not acknowledged; nothing was applied". It fails closed, but F1 does not work.
- Fix: compute `Disruptive` from the field risk of every item, and word the tickbox for the non-Wi-Fi case.
- Done when: a DB test previews a profile with only `dhcp.lan.leasetime`, claims without the ack (400) and with it (batch carries `disruption_acknowledged`).

### P2-2 Fleet preview fails for ordinary profiles (12 items, 4 sections)

- Where: `shared_settings_runs.go:388` and `:704` use `configBatchMaxItems` (12) and `configBatchMaxGroups` (4).
- Problem: a profile with timezone, NTP, DNS domain and one Wi-Fi key on two bands touches five sections; roaming helpers on two bands are 12 items before anything else. One device over the limit fails the whole preview with a raw limit message.
- Fix: use the roaming limits (48, 8) here as the roaming runner does, or split one device's plan into several batches. Report an over-limit device as that device's entry, not as a failed run.
- Done when: a unit test plans timezone + NTP + domain + roaming on 2g and 5g for one device and the preview is `previewed`.

### P2-3 Per-device previews expire in the middle of a fleet run

- Where: `config_change_batch.go:604-605`, `shared_wifi.go:651-653`, `shared_settings_runs.go:499-506`.
- Problem: per-device previews live 10 minutes from the preview. The run claim checks them once; each device claim later expires its own row if the 10 minutes have passed. Apply pressed late, or a run of several devices, stops part-way with "preview expired". For a fleet passphrase this leaves access points on two different passphrases.
- Fix: at run claim require every preview to be inside the TTL, then mark the rows as owned by the run (or refresh `created_at`) so the per-device expiry skips them.
- Done when: a DB test claims a run at minute 9, advances the clock past minute 10, and the second device still claims.

### P2-4 WPA3-only passphrase lives in `key`, not `sae_password` (confirm in lab)

- Where: `wifi_secret.go:100-101`; design table in `docs/settings-design.md` (S4).
- Problem: for `encryption 'sae'` the code only looks at `sae_password`. LuCI and stock OpenWrt store the WPA3 passphrase in `key` (`wifi_consistency.go:139` already reads `key` first). A LuCI-made WPA3 network is refused with "the current passphrase is empty; set one in LuCI first".
- Fix: for `sae`, write `key` when present, and `sae_password` only when that option is present; keep the "both present and different" refusal. Correct the design table.
- Done when: a unit test with `encryption sae` + `key` resolves to `key`; lab WPA3 network changes passphrase and a client joins.

### P2-5 Fleet Wi-Fi run rewrites devices that already match, and skips unreadable ones

- Where: `shared_wifi.go:436-438` and `:459-494`.
- Problem: (a) there is no "already the same passphrase" check, so every device carrying the network gets a change row and counts as "will change"; an in-sync device that fails then stops the run. (b) An unreadable device is only marked skipped and the rest go ahead, which splits the network across two passphrases. The non-secret fleet path refuses to apply in that case (`shared_settings_runs.go:494-498`).
- Fix: constant-time compare with the profile passphrase and mark `unchanged`; refuse apply while any in-scope device is unreadable, or require a second explicit tick that names those devices.
- Done when: unit tests cover both; the preview shows "already matches".

### P2-6 Template copy sets the SSID before the passphrase

- Where: `device_template.go:632-637`; unused `new_ssid`/`new_encryption` written at `:865` and `shared_wifi.go:474` but never read by `runWifiSecretChange`.
- Problem: the settings batch (with the new SSID) is applied first, the passphrase after. In between, and for good if the passphrase step fails ("partial"), the target broadcasts the live network name with its old passphrase. Nearby clients try it and get "wrong password".
- Fix: copy the passphrase first while the target still has its old SSID, then the SSID; or apply SSID and passphrase in one sealed change (the two unused columns suggest that was the intent). Remove the columns' writes if they stay unused.
- Done when: a run whose passphrase step fails leaves the target SSID unchanged.

### P2-7 Moving a router's address has no router-specific guard

- Where: `config_change_batch.go:285-331`, `settings_guards.go:46-69`.
- Problem: a LAN address move on the router or DHCP host is accepted like one on an access point. Every client keeps the old gateway and DNS until its lease renews, access points with a static gateway lose their route, and the pool guard only runs when `start` or `limit` is in the batch, so the new address may sit inside the DHCP pool.
- Fix: for `role=router` or `dhcp_host`, add a plain warning with its own tickbox ("every device loses internet until it reconnects"), and run `dhcpPoolRangeGuard` for pools on the moved interface even when the pool is unchanged.
- Done when: unit test for the guard; preview on a router shows the warning and is refused without the tick.

### P2-8 Firewall "LAN/WAN zone" fields assume zone order

- Where: `settings_schema.go:284-289`.
- Problem: `@zone[0]` is labelled LAN and `@zone[1]` WAN with no check of the zone `name` and no `SectionType`. On a device with another order (or after VLAN zones are added) the "WAN zone forward" field, which is editable, changes a different zone.
- Fix: build firewall fields from live `zone` sections by `name`, like `wirelessFields`, with `SectionType: "zone"`; or make the page read-only until then.
- Done when: a fixture with zones in another order shows the right names, and a write to a non-`zone` section is refused.

### P2-9 Secret redaction misses some option names

- Where: `uci.go:140`.
- Problem: the pattern does not match `r0kh`, `r1kh` (802.11r keys), `wps_pin`/`ap_pin`, `pincode` (SIM PIN) or `community` (SNMP). These would show in the settings view, drift diffs and Raw UCI.
- Fix: add `pin`, `r0kh`, `r1kh`, `community` to the pattern, with tests. Check `PlainOption` exemptions still hold.
- Done when: `groupSettings` and `diffUCI` tests redact each of these.

### P2-10 Transmit power "0" is described as the default (confirm in lab)

- Where: `settings_schema.go:425` help text, `:421` (`max_inactivity`), `web/src/components/WifiAdvisor.tsx:95`.
- Problem: in OpenWrt an absent `txpower` means automatic; `0` is 0 dBm, the lowest power. The help says "0 uses the driver default", so a user may shrink coverage to almost nothing. The same claim on `max_inactivity` is unchecked.
- Fix: check both on the lab radio; then make "automatic" a Remove of the option and set the minimum to 1, and correct the help.
- Done when: help text matches observed behaviour; "Automatic" in the UI removes the option.

## Priority 2: newbie UX (input for the "Polish device settings UI" thread)

- **U1 Passphrase result is shown for the wrong device.** `WifiPassphraseCard.tsx:23` loads history for the first device in the list, not the selected one, and never updates the preview after apply. For any other device the card stays on "applying" and "Last change" shows an unrelated row. Fix: load history for `option.deviceID`, match the preview id, show applied or rolled back. Done when a change on the second device shows its real result.
- **U2 One access point at a time breaks a shared network.** The card changes one radio on one device. A network on two bands or several access points ends up with different passphrases, against the "uniform Wi-Fi for roaming" rule. Fix: when the SSID exists elsewhere, say so and offer the fleet Wi-Fi flow as the default.
- **U3 "Interface disabled: Enabled".** `DeviceSettings.tsx:44` shows every 0/1 field as Disabled/Enabled, so negative options read backwards ("DHCP server off", "Interface disabled", "Hidden network"). Fix: per-field wording ("Network: On/Off"), and show "Not set" as its own choice.
- **U4 Raw values and jargon.** Encryption shows `psk2`, `sae-mixed`; width shows `HE80`; previews show `0 → 1`; pages show "UCI", "curated", an HMAC token, and the full raw package tables under every form. Fix: plain labels (WPA2, WPA3, 80 MHz), friendly values in the preview, raw tables only under Raw UCI.
- **U5 Edits on another sub-page are silently left out.** Drafts survive a sub-page switch but only the current page is sent (`DeviceSettings.tsx`, `changedFields`). Fix: clear drafts on switch with a prompt, or show a count of pending edits per page.
- **U6 Undo uses a browser confirm box** for the disconnect warning (`undoBatch`), unlike the tickbox used elsewhere.
- **U7 Template copy always asks for the "Wi-Fi restarts" tick**, even for a timezone-only copy (`device_template.go`, `applyDeviceTemplate`).
- **U8 Generated passphrase can be applied without being copied.** Add "I saved it" to the apply tick.

## Priority 3: smaller items

- **P3-1** `config_change_batch.go:600`, `wifi_secret.go:282`: stale rows are recorded as "the device rolled back on its own timer". That is not known (the crash may have come after confirm). Say "interrupted; check the device".
- **P3-2** `config_change_batch.go:512`: apply runs on the request context, so closing the browser tab mid-apply ends in a rollback. Detach with `context.WithoutCancel` plus the 90 s limit.
- **P3-3** `settings_schema.go:508-522`: `detectDNSService` picks a random section when there are several dnsmasq instances (map order). Pick the first by name and say so.
- **P3-4** `settings_schema.go:258-259,603-605`: pool `start`/`limit` are capped at 254, too small for subnets larger than /24. The range guard already checks the real subnet.
- **P3-5** `settings_schema.go:436`: `htmode` lacks 160 MHz and Wi-Fi 7 modes; a device using one cannot be changed back by undo.
- **P3-6** `settings_schema.go:272`: the server accepts any string as `timezone`; only the browser converts a city to a POSIX string. Validate on the server.
- **P3-7** `settings_guards.go:71-73,84-86`: the pool guard passes when the interface or subnet cannot be read. Refuse instead.
- **P3-8** `shared_wifi.go:86-90`: the passphrase fingerprint uses the raw encryption key as the HMAC key. Derive a labelled key as `keyedDigest` does.
- **P3-9** `wifi_secret.go:262-306`: the apply claim does not check VLAN work in flight (`vlanChangeBusySQL`), unlike the batch claim.
- **P3-10** `uci export` over SSH includes uncommitted CLI changes in `/tmp/.uci`. Stale checks and read-back can then see values that are not committed. Rare; note it in `docs/api.md` or export with an empty save dir.

## Suggested order

P1-1, P1-3, P1-2 (validators first, health step second), then P2-1 to P2-3 (fleet runs), P2-4 to P2-6 (passphrases), the rest. P1-1, P1-2, P2-4 and P2-10 need a lab check before the AX23.
