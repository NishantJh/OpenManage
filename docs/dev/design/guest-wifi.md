# Guest Wi-Fi

Guest QR (E1, E2), temporary pass keys (E3), the chat bot (E3d, E4), the shared guest network (E5), and the open-encrypted option (OWE, planned). User page: [guest Wi-Fi](../../features/guest-wifi.md).

Status: E1, E2, E3 (pass keys, one-click enable + create UI, bot), E4 (bot-created networks), and E5 are built and live. Pass keys are enabled by default (disable via `OPENMANAGE_GUEST_PASS_KEYS=0`). E4 is on (`guestBotCreateUnlocked` is true) and passed its lab row with a real bot token. OWE is planned.

## Rules

- A guest network is a `wifi-iface` in AP mode whose `network` matches `^guest[A-Za-z0-9_]{0,27}$` and exists in the snapshot. Never `lan` or `wan`.
- QR and SSID data come from the latest stored snapshot, not the device. The UI shows the snapshot time.
- The Wi-Fi password is shown only after an explicit click. It is held in memory only, never in browser storage.
- The standing guest passphrase never changes through a bot or pass action.
- Chat IDs and bot tokens are secrets. They are sealed with the instance key (AES-256-GCM, AAD bound to the row), never returned by any API or logged, and masked in the UI.
- Anyone in an allowed chat can mint guest access. Chats must be private or small family groups.
- Every device write follows the safe change workflow in [plan.md](../../../plan.md) section 3.
- Rate limits are in memory. A command over the limit is dropped without a reply.
- Audit records IDs, counts, and results only. Never a key, password, token, chat ID, or URL.

## 2 Guest QR and send (E1, E2)

- `GET /api/devices/{id}/guest-wifi` lists guest networks with QR support and reasons. No passphrase. Admin and operator only.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg` renders the QR: no-store, nosniff, CSP `default-src 'none'`, audited `guest_wifi.qr_fetch` before the image. If the audit write fails, no image. The QR is one SVG path, no text.
- Security: `psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` count as WPA; `none` and `owe` as open. WEP and EAP are refused (422). An empty WPA passphrase is refused.
- Key reveal: `POST /api/devices/{id}/wifi/{section}/reveal` (admin). Audit `wifi.key_reveal` is written first; if it fails, no key. Hidden by default, auto-hides after 30 s, memory only.
- Destinations: admin adds Telegram (token and chat ID) or Discord (webhook) destinations, at most 20. Credentials are write-only and sealed per destination. Discord webhooks only on `discord.com` and related hosts, path `/api/webhooks/<id>/<token>`, no port, userinfo, query, or fragment. Re-validated after decryption before each send.
- Send: `POST /api/devices/{id}/guest-wifi/{section}/send` with `destination_id` and `confirm_passphrase_leaves_network: true` (required). What leaves the network: the QR (which contains the password), the caption, and for Telegram the token in the request URL. Targets: `api.telegram.org` or the stored Discord host, port 443 only; 15 s timeout; TLS verified; no redirects; status code only in errors.
- Limit: 10 sends per user per hour. Audit `guest_wifi.qr_sent` with result `sent` or `failed`. If sent but audit fails, return 500 and say so.
- Roles: admin and operator send and list; only admin adds, changes, or deletes destinations.
- Telegram chat ID lookup: one `getUpdates` call, 256 KiB cap, at most 20 results, 10 lookups per hour. No chats is a normal answer: 200 with an empty list, so the browser console stays clean; the UI says to send a message first.

## 3 Temporary pass keys (E3a file op, E3b per-device opt-in and preview, E3c temporary keys)

`/guestqr 2h` creates a key that expires. The standing passphrase never changes. The feature manages the key file only.

- File operation (`psk_file.go`): server-defined path only. The path comes from UCI `wpa_psk_file`, must be under `/etc/hostapd/` or `/tmp/`, and matches a fixed name pattern. Entries `{key, mac, vlanid}` are built by the server. Steps: read and hash; refuse if changed since preview; copy to `.om-bak`; write a 0600 temp file and move it atomically; reload hostapd; read back the hash; restore and re-signal on failure; audit each step. Results: `applied`, `refused`, `rolled_back`, `unverified`.
- Device timer: a device-side restore is armed before each write and killed after read-back, so a dropped SSH link restores the file by itself.
- Device facts (hostapd 2.12, OpenWrt 25.12, lab-verified): hostapd runs as user `network` under `ujail`, so the file must be `0644` in a `0755` directory under `/etc/hostapd/` (a `0600` file reads as not found, and a file at `/etc/<name>.psk` took the 2.4 GHz radio down). `wifi reload`, `ubus reload`, and SIGHUP do not re-read it. Create, expire, and remove use only `hostapd_cli reload_wpa_psk` (needs `hostapd-utils`); it does not kick stations, so the main SSID never drops. A failed expiry is retried once after 30 minutes, then left for the attention feed. An empty psk file is accepted and radios stay up. A test AP plus a station on one mt7915 radio does not work.
- Create and expire: table `guest_pass_keys` (sealed key, source `ui` or `bot`, keyed-hash `chat_id_hash` — legacy `chat_id` column is cleared to `''` on startup and retained only for additive-migration compatibility, expiry, removal time). 16 characters from a 32-letter unambiguous alphabet. Lifetime 10 minutes to 30 days. At most 10 live keys per device. A once-a-minute expiry job also sweeps on start. Unreachable device: retried, and the UI shows "expiry pending". Connected guests stay until they reconnect.
- The guest network must already be WPA2-PSK with PMF off and a key file. Pass keys need `hostapd-utils` (the preview offers Extra packages).
- Audit: `guest_pass.create`, `expire`, `remove`, `qr_fetch`, `qr_sent` with device, section, lifetime, source, and chat ID. Never the key or image.

## 4 Inbound bot (E3d) and bot-created networks (E4)

### 4.1 Inbound bot

- Telegram long polling (`getUpdates`, 25 s timeout), outward only. No inbound port and no webhook. Discord stays send-only.
- One poller per enabled bot destination. "Accept commands" is opt-in, off by default. The offset is kept in memory. Updates older than two minutes are dropped on start.
- Allowlist table `bot_chat_roles`: roles `qr_only` or `qr_and_create`. Unlisted chats get no reply. Channels and unlisted chats get no reply.
- Commands: `/guestqr [<lifetime>] [<ssid>]` (also `@BotName`). Lifetime comes before SSID. With several guest networks, the bot lists them and asks. A duplicate SSID on two devices is refused as ambiguous.
- Reply: the QR PNG with a caption. The key is text only when the destination opted in (`bot_key_text`).
- Five commands per hour per chat, in memory.
- Kill switch (one admin toggle): stops all pollers and removes every bot-made key. While on, expiry keeps retrying. A command sent while it was on never runs after resume.
- Audit `guest_bot.command` with chat ID, command, result, and lifetime only.

### 4.2 Bot-created networks (E4, `guest_bot_create.go`)

`/guestnetwork [<name>]` (also `/guestnet`) for a `qr_and_create` chat. It uses the E5 shared path, so the passphrase never reaches a run row, audit, or log. The QR goes to the chat.

- Standing per-device opt-in (`guest_bot_device_settings`, off by default). Cap of 2 per device.
- Expiry: removed after 24 h, or after 4 h with no connected guest (client poll data; without poll data only the 24 h rule applies).
- Kill switch removes every bot-created network; the minute loop retries until done.
- Separate guest zones need the VLAN guest wizard. The bot creates a shared network and says so.
- Web UI under Settings > Notifications: per-device opt-in, kill switch, list of live networks with "Remove now".

## 5 Shared guest network (E5)

A guest SSID on the home network: no VLAN, no zone, no new subnet, Wi-Fi client isolation on (guests cannot see each other). Offered in router and AP-only modes.

- The card says: "Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs."
- The SSID is tagged as guest with a user fact (`kind guest_network`, key `<device id>|<section>`), so QR, pass keys, and the bot find it.
- Chosen devices only: the form ticks nothing (except the only device). The run row records them. The add-device profile and copy settings ignore guest sections (`om_guest_*`, or a `guest*` network).
- A device is done only when each new section has an enabled hostapd object, polled within the rollback window. A radio in its radar check counts. Otherwise the apply is rolled back.
- Later stops: the client poll stores the broadcasting sections (`wifi`/`on air`). Attention lists every enabled AP network or radio missing from a read newer than 15 minutes, on any device that answers. Scheduled networks are skipped; a radar wait is quiet for 11 minutes.
- Health check: a `wifi_on_air` result row (shown failed when a network is off; it does not mark the device degraded). Scheduled checks read Wi-Fi only when client tracking is off.
- Repair (`wifi_repair.go`): `wifi down <radio>; wifi up <radio>`, detached, under the direct-operation device lock; no setting changes. Automatic at once for a silent radio, after two polls for a part-silent one (no way to start only the dead BSS: `hostapd.uc` returns early on an unchanged config and a BSS that is not running has no ubus object to reload); needs a readable client list showing nobody and no mesh or uplink on the radio; two tries, kept in memory until the radio broadcasts; a radio in a radar check is left alone. Off switch: user fact `wifi_auto_repair_off`.
- Safe change workflow per device: access points first, router last; the first failure stops. One shared network at a time. Admin only.
- The passphrase is sealed in `shared_wifi_secrets` under `guest-network:<run id>`, never in a run row or audit.
- Routes: `POST /api/guest-wifi/shared` (preview), `.../apply`, `.../undo`, `GET .../runs`.
- Lab-proven on the AX23.

## Open-encrypted guest network (OWE, planned)

WPA3 OWE (`encryption owe`) is a choice in the guest network editor. Plain words: "Open, but encrypted. Guests join with no password, and others in the room cannot read their traffic. Older phones may not see it."

- Only WPA3-era clients join an OWE-only network. Transition mode (open plus hidden OWE twin) serves older guests where the build supports it. Warn with a count of stored clients too old for it. Refuse OWE on main networks.
- Needs a full `wpad` build. The QR shows "no password" and a note for older phones.
- WPA2-PSK pass keys do not combine with OWE. Turning pass keys on shows that.

## Open work

| id | Item | Needs |
| --- | --- | --- |
| OWE | Lab: OWE-only refuses an old phone with a card; transition mode takes both; QR shows "no password" | WPA3 client |
| E5 | Disconnecting guests with removed keys: a separate opt-in | Build |
| E3d | Discord commands: not planned (Discord cannot receive commands here) | None |

## Decisions

- Commands are Telegram only.
- Minimum pass-key lifetime 10 minutes; at most 10 live keys per device.
- The bot never changes the standing passphrase.
