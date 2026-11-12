# Settings editor safety fix plan (P1-1, P1-2, P1-3), 2026-11-12

Design only. No code changed. Source findings: [settings-editor-review-2026-11-11.md](settings-editor-review-2026-11-11.md). Line numbers checked against main `c5b7778`; all paths are under `cmd/openmanage/` unless noted.

Nothing here was run on a device or in the lab. Items marked **(lab first)** rest on OpenWrt behaviour that must be observed before the code is written.

## Build order and PR split

| PR | Item | Size | Touches device apply | Needs lab first |
| --- | --- | --- | --- | --- |
| A | P1-3 stuck rows | S | No (DB only, one migration) | No |
| B | P1-1 confirm hold-off | M | Yes | Yes |
| C | P1-2a string validators | S | No | No |
| D | P1-2b live choices + health step | M | Yes | Yes |

A and C are safe to build now. B and D wait for the lab check and need a review (device apply path). One PR per row; each updates `plan.md`.

## P1-3 Stuck "applying" rows (PR A)

**Where**

- `shared_wifi.go:561-570` `recoverChangeRunsAtStartup`: clears runs, not `wifi_secret_changes` or `config_changes` rows in `applying`.
- `main.go:486`: recovery runs as a goroutine, so the first requests can race it.
- `wifi_secret.go:24` `wifiChangeBusySQL`: no age limit. Used at `config_change_batch.go:626`, `config_changes.go:370`, `device_restore.go:339`. The same check is written inline at `device_template.go:518`, `firmware_upgrade.go:792`, `package_reinstall_batch.go:213`.
- `config_changes` busy checks, also with no age limit: `wifi_secret.go:307`, `device_restore.go:315`, `device_template.go:517`, `firmware_flash.go:555`, `firmware_rollout_controller.go:383`, `firmware_upgrade.go:791`, `package_reinstall_batch.go:212`, `package_remove.go:180`.
- New finding while planning: `config_changes` has no claim time. The stale sweeps at `config_change_batch.go:599-601`, `config_changes.go:337-339` and `dhcp_reservation_changes.go:505-507` compare `created_at` (preview time) with `staleApplyAfter` (5 min), but a preview may be claimed up to 10 min old (`changePreviewTTL`). A batch claimed 5 to 10 min after its preview can be marked failed by another claim on the same device while it is still applying; the one-apply index then lets the second claim through. `wifi_secret_changes` already has `applied_at` (migration 061).

**Fix**

1. Startup: in `recoverChangeRunsAtStartup` add two updates. `wifi_secret_changes`: every `applying` row becomes `failed`, both ciphertexts set to NULL. `config_changes`: every `applying` row becomes `failed`. Detail for both: "interrupted by a server restart; check the device" (this also fixes review item P3-1 for these rows). Pending address moves stay with `reconcileAddressMovesAtStartup`; do not touch `device_address_moves` here.
2. Call the recovery before the HTTP listener starts, not in a goroutine (it already has a 30 s timeout).
3. Migration (next free number, additive): `ALTER TABLE config_changes ADD COLUMN IF NOT EXISTS applied_at TIMESTAMPTZ`. Set `applied_at=NOW()` in the three claim updates (`config_change_batch.go:643`, `config_changes.go:383`, `dhcp_reservation_changes.go:541`). Old app ignores the column; rollback loses nothing.
4. One shared constant per table for "busy", both bounded by age: `status='applying' AND COALESCE(applied_at,created_at) > NOW() - staleApplyAfter`. Replace every inline copy listed above with the two constants. Change the three stale sweeps to the same `COALESCE(applied_at,created_at)` test, so "stale" and "busy" can never both be true or both be false for a row.
5. Reword the sweep detail to "interrupted while applying; check the device" (P3-1).

`staleApplyAfter` stays 5 min: the longest apply is the 60 s rollback window plus step timeouts.

**Done when**

- After a restart, no row in either table is `applying`, and no sealed passphrase remains on a failed row.
- A device with a row stuck `applying` for more than 5 min accepts a batch, a passphrase change, a restore, a firmware upgrade and a package install without a restart.
- A batch claimed from a 9-minute-old preview is not swept by a second claim one second later.

**Test** (Postgres, no device)

- Insert one `applying` row of each kind; run recovery; assert both `failed`, ciphertexts NULL; then a batch claim, a passphrase claim and a restore claim on that device each pass the busy check.
- Insert an `applying` row with `applied_at` 6 min ago, no recovery: each busy check returns false; with `applied_at` 1 min ago: true.
- Insert a `previewed` batch with `created_at` 9 min ago; claim it; run a second claim on the device; first row still `applying`, second claim gets 409.
- Migration test: column exists, old rows NULL, sweeps still work on NULL via `created_at`.

## P1-1 Confirm sent before the device has reloaded (PR B) (lab first)

**Where** (apply followed at once by verify and confirm)

- `config_change_batch.go:793` apply, `:810-817` verify session, `:836` confirm.
- `wifi_secret.go:505` apply, `:516` verify session, `:548` confirm.
- `config_changes.go:450` apply, `:461` verify, `:470` confirm.
- Same pattern, outside the review's scope but the same engine: `dhcp_reservation_changes.go:681`, `vlan_apply.go:415,442-444`.

**Lab check before code** (lab VM, then spare-router lab)

1. Time from `uci apply` returning to the services reloading: watch `logread -f` for netifd/dnsmasq/hostapd while applying a netmask change, a DHCP change and (on real hardware) a channel change. Record seconds for each.
2. Reproduce the bug: apply a wrong netmask on the management interface through the batch API. Expect today: `applied`, device unreachable. This becomes the regression test.
3. Check that `ubus call network.interface dump` and `ubus call network.wireless status` show the new state only after the reload, so they can be used as the "settled" signal.

**Fix**

1. One shared helper, used by all five apply paths, replaces the bare "open verify session" step: `verifyAfterApply(ctx, target, appliedAt, touched)`.
   - Hold-off: wait 5 s after apply (LuCI waits 4 s) before the first connection. Final figure from lab check 1.
   - Verify 1: fresh SSH session, UCI read-back as today.
   - If the batch touches `network`, `wireless`, `firewall` or `dropbear`: wait until 12 s after apply, then verify 2 over another fresh session (connect + trivial read is enough). The passphrase path always counts as touching `wireless`.
   - Deadline: confirm must be sent by 45 s after apply (`changeRollbackSeconds - 15`). Past the deadline, do not confirm; send rollback if reachable, else let the device timer restore. This generalises the move-only guard at `config_change_batch.go:832`.
2. Address moves keep `openSessionAtAddress` for verify 1 but add the same hold-off and verify 2 at the new address.
3. Result detail says what was checked: "read back twice over fresh connections after the device reloaded".
4. Constants next to `changeRollbackSeconds` in `config_changes.go:28-38`: `changeHoldOff`, `changeSecondVerifyAt`, `changeConfirmDeadline`. No per-device tuning.
5. UI: apply now takes 5 to 15 s longer. Progress text should say "Waiting for the device to reload"; no other UI change.

Not in this PR: detaching the apply from the request context (P3-2). Note that a 15 s apply makes a closed tab more likely to cancel mid-apply, which ends in a safe rollback; do P3-2 right after.

**Done when**

- Lab: a batch that breaks management only after the reload (wrong netmask on the management interface; also `network.<x>.device` on a DHCP management interface not named `lan`) ends `rolled_back` and the device is back on its old config and reachable.
- Lab: a harmless batch (hostname) and a harmless network batch (MTU) end `applied`, total time under 30 s.
- A passphrase change and a single legacy change show the same hold-off in their timing.
- Essential lab suite still passes.

**Test**

- Unit: helper with a fake clock and fake session opener. Cases: verify 1 fails; verify 2 fails; non-network batch skips verify 2; deadline passed means no confirm is sent.
- Lab script (`scripts/openwrt-lab-test.sh`): new case "late management loss rolls back" using the netmask batch; assert status and that the old netmask is back after the window.
- Spare-router lab or AX23: channel change on a real radio still ends `applied` (the lab VM has no radio).

## P1-2 Free-text fields that stop a service (PR C, then PR D)

**Where**

| Field | Line (`settings_schema.go`) | Today |
| --- | --- | --- |
| `dhcp.lan.interface` | `:257` | any string |
| `dhcp.lan.leasetime`, pool `leasetime` | `:261`, `:607` | any string |
| Wi-Fi `network` | `:410` | any string |
| interface `device` | `:685` | any string |
| `channel` | `:128-139`, `:433` | `auto` or 1-233, no band or radio check |
| `htmode` | `:436` | fixed list, no band check |
| `country` | `:439-448` | any two capitals |

Validators today take only the new string (`f.validate(item.NewValue)`, `config_change_batch.go:701`), so they cannot see the device. Device-aware rules belong in `settingsGuardMessage` (`settings_guards.go`), which already gets the live config and runs at preview and again at apply (`config_change_batch.go:716`).

### PR C: string validators (no device read)

- `leasetime`: accept `infinite`, or a whole number followed by `s`, `m`, `h`, `d` or `w`; refuse under 2 minutes. One `leaseTimeField` used at `:261` and `:607`. Also check the fleet key for lease time uses it (`shared_settings_runs.go`).
- `country`: enum of ISO 3166 alpha-2 codes (static list in code), not just two capitals.
- `dhcp.lan.interface`: remove from the editor (drop `:257`). The pool-to-interface link is not something a home user should edit; it stays visible under Raw UCI.
- Guards in `settings_guards.go` using only the live config already in hand:
  - Wi-Fi `network` must name an existing `network` section of type `interface`.
  - interface `device` must be a device that already appears in the live `network` config (an interface `device`, a `config device` name, or a bridge). Wider choice comes in PR D.
  - `channel` and `htmode` must fit the radio's `band` (2g: 1-14 and 20/40 MHz only; 5g: 36-177; 6g: 1-233). A batch that changes one is checked against the other's live or new value.
- Send the allowed values as `options` in the settings view for `network` and `device` so the UI shows a choice, not a text box (`DeviceSettings.tsx:43-46` already renders `options`). Keep UI edits to that.

Done when: unit tests reject `abc`, `0`, `30s`, `12` and `12 h` as lease times and accept `12h`, `2m`, `infinite`; reject country `XX`; reject Wi-Fi `network` `nosuch`; reject channel 36 on a 2g radio and `VHT80` on 2g; `dhcp.lan.interface` is no longer editable; an undo batch that restores an old valid value still passes. Check that existing lab fixtures and fleet profiles still validate.

### PR D: live radio list and service health before confirm (lab first)

**Lab check before code**

1. On the spare router or AX23: output format of `iwinfo <radio> freqlist` and whether it marks channels the country forbids. Decide the parse from real output.
2. What `ubus call network.wireless status` shows for a radio with a bad channel (expect `up:false`, possibly `retry_setup_failed`) and for a DFS channel during its 60 s check (expect `up:false` for about a minute).
3. What a bad dnsmasq config looks like: `ubus call service list '{"name":"dnsmasq"}'` with no running instance.

**Fix**

1. New read-only typed operation: `iwinfo <radio> freqlist` for each radio (no session grant, no write). Called at preview and at apply only when the batch changes `channel`, `htmode` or `country`. The channel must be in the radio's list. If the read fails, refuse with "could not read the radio's channel list" (fail closed).
2. Channel choice in the UI comes from that list (settings view adds `options` for `channel`).
3. Health step inside the P1-1 helper, after verify 1 and before confirm, for the services the batch touched:
   - `dhcp`: dnsmasq has a running instance (`ubus call service list`), if it had one before the apply.
   - `wireless`: every radio that was `up` before the apply is `up` again (`ubus call network.wireless status`), polled until the confirm deadline.
   - Take the "before" reading in the pre-apply recheck session (`config_change_batch.go:772`).
   - Not healthy by the deadline means rollback, with a plain reason: "Wi-Fi did not come back up; the old settings were restored".
4. Same health step in the passphrase path (`wifi_secret.go`), since a passphrase change restarts the radio.

**Open decision (his call): DFS channels.** A DFS channel keeps the radio down for about 60 s, longer than the rollback window, so the health step would always roll it back. Options: (a) refuse DFS channels in the editor for now with a plain message (recommended; auto-channel already has its own DFS switch); (b) lengthen the rollback window to 120 s for a batch that picks a DFS channel. Pillar 11 G2 has the same question (`allow_dfs`).

Done when: a batch with a channel the radio does not list is refused at preview; a batch that stops dnsmasq is `rolled_back` with DHCP serving again; a batch that leaves a radio down is `rolled_back` with the radio back up; a healthy channel change is `applied`.

Test:

- Unit: freqlist parser from captured real output; health comparison (before/after) table tests; guard refuses on read failure.
- Lab VM: dnsmasq kill case. PR C refuses bad lease times, so drive it with a lab-only wrapper as the forced-rollback test does (`scripts/openwrt-lab-test.sh:673`).
- Real radio only (lab VM has none; it uses a ubus shim at `scripts/openwrt-lab-test.sh:462`): channel refused at preview, radio-down rollback, healthy change. Run in the spare-router lab, then AX23.

## Overlap with Pillar 11 (docs/updateplan.md, as fixed by #433)

No file conflict: #433 (merged 2026-11-12) changed `docs/updateplan.md` and the pillar 11 row in `plan.md`; this plan changes one other line of `plan.md`.

Design overlap, to build once:

- **Every Pillar 11 write goes through the batch engine** (optimize G2, trials, autopilot). They inherit P1-1 and P1-2. Do PR B and D before any Pillar 11 step that applies changes. Read-only steps (attention feed, coverage, client verdict, simple mode) are not blocked.
- **"Wait for the AP to return" in G2** is the same check as the PR D radio health step. Pillar 11 should call that helper, not write a second one.
- **Live radio read.** Pillar 11 needs live transmit power from `iwinfo` (audit finding); PR D needs `iwinfo freqlist`. Make one typed read operation that returns both.
- **Timing.** P1-1 adds 5 to 15 s per device apply. G2 applies one AP at a time, so a three-AP run grows by up to 45 s. The G2 text should say so; preview expiry (review item P2-3) matters more once applies are slower.
- **DFS.** Same open decision as above; settle it once for both.
- **Lab limit.** Both need a real radio for the wireless tests; both wait on the spare-router lab.

## Not in scope

P2 and P3 review items, UI items U1-U8, and any change to the rollback window length (except the DFS option above).
