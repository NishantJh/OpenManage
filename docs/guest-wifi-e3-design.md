# Guest Wi-Fi E3: temporary guest key and `/guestqr` bot command (design)

Pillar 5, plan Section 15. Status: E3a-E3c built; E3d built 2026-11-09 (see section 4). Builds on E1 (QR) and E2 (chat destinations), see [guest-wifi-qr.md](guest-wifi-qr.md).

## Goal

A family member sends `/guestqr 2h` in an allowlisted chat and gets a QR for a key that works for that time, then stops working. The standing guest passphrase never changes, so connected guests stay on.

## Split into four steps (one PR each)

| Step | What | Needs a device? |
|---|---|---|
| E3a | Typed file operation `psk_file` (this doc, section 1) | Built (`cmd/openmanage/psk_file.go`), tested with a fake SSH device and real shell; lab test before E3c |
| E3b | Per-device opt-in "guest pass keys" and WPA2-PSK switch preview (section 2) | Preview only; the switch itself is lab-tested |
| E3c | Temporary key create/expire engine, UI "Create guest pass" | API built behind `OPENMANAGE_GUEST_PASS_KEYS` (2026-11-08); UI list and remove built (2026-11-11); "Create guest pass" button still to do |
| E3d | Inbound bot: `/guestqr` for allowlisted chat IDs (section 4) | Built (2026-11-09); fake Telegram server in tests |

E3d can ship without E3c only if it returns the existing E1 QR (feature 3 in the handoff, no expiry). Recommended order: a, b, c, d.

## 1. Typed non-UCI file operation (E3a)

`uci apply` rollback does not cover files. The operation `psk_file.update` is server-defined, never a generic file write:

- Fixed path per device, read from UCI `wireless.<guest iface>.wpa_psk_file` and checked to be under `/etc/hostapd/` or `/tmp/` with a name matching `^[A-Za-z0-9_.-]{1,40}$`. No path comes from the client.
- Input is a list of entries `{key, mac "00:00:00:00:00:00", vlanid optional}`. Key is 8 to 63 printable ASCII characters; line format hostapd's own `[vlanid=N ]<mac> <key>` (the first draft's `keymaterial=` form was wrong), built by the server. Keys use printable ASCII without spaces. An optional `# om-expires <time>` comment line precedes an entry.
- Steps: (1) read and hash the current file, refuse if it changed since the preview; (2) copy to `<path>.om-bak`; (3) write a temp file in the same directory with mode 0600, then `mv` it over the real file (atomic); (4) tell hostapd to re-read it (`hostapd_cli -i <iface> reload_wpa_psk`, not yet confirmed on a device); (5) read back over a fresh SSH connection and compare the hash; (6) on any failure restore `.om-bak` and re-signal; (7) audit each step.
- Own 60 s timer: a device-side `sh -c 'sleep 60; cp bak path; signal'` is armed before the write and killed after read-back succeeds, mirroring `uci` rollback. If the SSH link drops mid-change, the device restores itself.
- Keys never logged or audited; audit records the count, device, operation and result.
- The file lives on flash under `/etc` so it survives reboot; expired entries are removed by OpenManage, and a reboot-time sweep removes any left because OpenManage was down (section 3).

Lab result (AX23, OpenWrt 25.12.6/apk, 2026-11-08): hostapd runs as user `network` under `ujail`. The psk file must be mode `0644` (a `0600` file is reported as "WPA PSK file ... not found") and the directory `0755`. Neither `wifi reload`, `ubus call hostapd.<iface> reload`, nor `SIGHUP` re-reads the file; a full `wifi down; wifi up` is required, which drops clients on the device briefly. `hostapd_cli`/`hostapd-utils` is not in the 25.12 feed. An empty psk file is accepted and the radios stay up. E3c therefore writes `0644`, creates `/etc/hostapd` `0755`, and uses the full restart at create and expiry under the standing opt-in.

Built behaviour: the request carries the expected file hash from the preview, and the whole file is replaced with the given entries (a parser reads the current file so callers can merge; unknown lines are refused, never overwritten). Results are `applied`, `refused` (nothing touched), `rolled_back`, or `unverified` (restore not confirmed; the device timer restores). The write is not wired to any API or UI yet.

## 2. Opt-in and the WPA2-PSK switch (E3b)

- A per-device setting "Guest pass keys" is off by default. Turning it on shows exactly what changes: guest AP encryption to WPA2-PSK (`psk2`), PMF off, `wpa_psk_file` set, and a note that this reloads the guest radios and can drop guest clients once.
- SSID and passphrase never change. Devices that lack a guest network (E1 detection), or have no psk file support, show the feature as unavailable with the reason.
- The change goes through the Section 3 workflow (preview, backup, `uci apply` with rollback, read-back, confirm), with the opt-in tickbox. Turning it off reverses the three options and removes the file after a second preview.
- Router only until VLANs exist is an E4 rule. E3 adds a key to an existing guest network and does not create one, so it also works on an AP that already has one.

## 3. Create and expire (E3c)

- Table `guest_pass_keys(id, device_id, section, key_ciphertext, created_by, source ui|bot, chat_id, created_at, expires_at, removed_at)`. Additive migration, `CREATE TABLE IF NOT EXISTS`. Keys are AES-256-GCM sealed (same key and pattern as `chat_destinations`) so a QR can be shown again before expiry; rollback is dropping the table.
- Generated keys: 16 characters from a 32-letter unambiguous alphabet, from `crypto/rand`. Maximum lifetime 30 days, minimum 10 min, lifetime parsed as `10m`..`720h`. At most 10 live keys per device.
- Expiry job (existing background-job pattern, once a minute): removes due keys through `psk_file.update`, marks `removed_at`. On start it also sweeps keys past `expires_at`. If a device is unreachable at expiry, the job retries and the UI shows "expiry pending". The device-side file also stores the expiry as a comment, so a reachable device can be swept by hand.
- Guests who joined with a key may stay connected after removal until they reconnect (hostapd checks the file at association). Disconnecting them is a separate, opt-in action and is not part of E3.
- Audit: `guest_pass.create|expire|remove|qr_fetch|qr_sent` with device, section, lifetime, source and chat ID (send only). Never the key or the QR image.
- UI: "Create guest pass" on the Wi-Fi page next to the QR panel (admin and operator), showing the QR once plus the expiry time.

Built behaviour (2026-11-08, behind `OPENMANAGE_GUEST_PASS_KEYS`, default off): migration 053, create/list/show/remove endpoints, and a per-minute expiry job that also sweeps on start. Keys are 16 characters from a 32-character alphabet, sealed with the instance key (AAD bound to the row id), never logged. The guest network must already be WPA2-PSK with PMF off and a key file: this slice manages the file only (applying the E3b switch is still the normal settings batch). The hostapd interface comes from UCI `ifname`, else a live `ubus call network.wireless.status` map. The file is written `0644` in `/etc/hostapd` (`0755`) because hostapd runs as `network` under ujail, and each create/remove/expiry ends with `wifi down; wifi up` (the only reload that re-reads the file; `wifi reload`, `ubus reload` and SIGHUP do not). At most 10 live keys per device. A failed device write drops the row; a remove or expiry that cannot reach the device or restart Wi-Fi is retried. The Wi-Fi page lists each device's passes with status and a Remove button (two-step confirm; the list is hidden when the flag is off). No key is shown in the list.

## 4. Inbound bot (E3d)

- Transport: Telegram long polling (`getUpdates`, `timeout` 25 s) from OpenManage out to `api.telegram.org`. No inbound port, no webhook. Discord webhooks are send-only, so E3d is Telegram only; Discord is a documented limit.
- One poller goroutine per enabled bot destination, started and stopped with a setting "Accept commands" on the destination (off by default). Offset kept in memory; on restart, old commands are skipped by dropping updates older than 2 minutes.
- Allowlist: a table `bot_chat_roles(destination_id, chat_id, role qr_only|qr_and_create, label)`. Only listed chat IDs get an answer; others get no reply at all (no information leak). Only `message` updates from private chats and listed groups are read; text, chat ID and sender ID are the only fields decoded.
- Commands: `/guestqr` (existing guest QR, E1 payload) and `/guestqr <lifetime>` (temporary key, section 3). Anything else is ignored. If a device has more than one guest network, the command names the SSID or the bot replies with a list to pick.
- Rate limit 5 commands per hour per chat ID (decided 2026-11-03), in memory, persisted counts not required. Kill switch: one admin toggle stops all pollers and expires bot-made keys now.
- Reply: the QR PNG through the existing E2 sender path, with the caption "Guest Wi-Fi: <SSID>. Works for <time>." The key is never sent as text unless the destination already opts in to password text.
- Audit `guest_bot.command` with chat ID, command name, result. Never message text beyond the command name and lifetime.
- Bot token is read from the sealed destination at each poll start and never logged.

Built behaviour (2026-11-09): `chat_destinations.accept_commands` is the per-destination opt-in (default off) and `bot_key_text` is the separate opt-in for sending a temporary key as text. `bot_chat_roles` stores the allowlist; the chat ID is sealed with the instance key (AAD bound to the row id) and the API returns only `chat_id_masked`, so an existing chat ID cannot be read back in clear. `guest_bot_settings.killed` is the single-row kill switch, default false. A supervisor starts one poller per enabled Telegram destination, re-reads the token and allowlist every cycle, and reconciles on every setting change and every 30 seconds. Updates are polled with `timeout=25`, message updates only; the offset is in memory and updates older than two minutes are dropped. Only private chats, groups and supergroups are read; channels and unlisted chat IDs get no reply. `/guestqr [<lifetime>] [<ssid>]` (also `@BotName`) is the only command; the lifetime must come before the SSID. With several guest networks, the bot lists them and asks for the name; 2.4/5 GHz sections that share one network are treated as one choice, and a duplicate SSID on two devices is refused as ambiguous because E3 keys are written per device. Five commands per hour per chat ID are counted in memory; a command over the limit is dropped without a reply so the bot cannot be used to amplify messages. Temporary keys go through the E3c create path (including the `OPENMANAGE_GUEST_PASS_KEYS` flag) and are audited as `guest_pass.create` with `source=bot` and the chat ID. Command attempts audit `guest_bot.command` with chat ID, command, result and lifetime; message text and key material are never recorded. The kill switch stops every poller first, then removes all live `source=bot` keys and retries through the minute expiry loop while it stays on. The UI is in Chat destinations: Accept commands, Allowed chats (with Find chat ID), the key-text opt-in and the global kill switch. Discord remains send-only. There is no bot "undo" command: temporary keys expire, or an administrator removes one through the E3c `DELETE` path.

## Security notes

- Anyone in an allowlisted chat can mint guest access; the chat must be private or a small family group. The setup text says so.
- The key lives in the chat service after it is sent (as in E2); expiry limits the damage.
- Chat IDs are secrets (plan rule); they are stored sealed with the role row, shown masked in the UI.

## Decisions (Nishant, 2026-11-05)

1. Commands are Telegram only; Discord cannot receive.
2. No plain `/guestqr` before E3a to E3c are lab-tested.
3. Minimum lifetime 10 min; at most 10 live keys per device.
