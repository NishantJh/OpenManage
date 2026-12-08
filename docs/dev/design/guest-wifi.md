# Guest Wi-Fi

Part of the plan · all docs

Guest QR (E1, E2), temporary pass keys with the bot (E3), bot-created networks (E4), shared guest network (E5), open-encrypted option (OWE, planned).

Contents:

- [Hard rules](#hard-rules)
- [Guest QR and Wi-Fi key reveal (E1, built)](#guest-qr-and-wi-fi-key-reveal-e1-built)
- [Chat destinations and sending (E2, built)](#chat-destinations-and-sending-e2-built)
- [Temporary pass keys (E3, built)](#temporary-pass-keys-e3-built)
- [Inbound bot (E3d, built)](#inbound-bot-e3d-built)
- [Shared guest network (E5, built)](#shared-guest-network-e5-built)
- [Bot-created networks (E4, built dark)](#bot-created-networks-e4-built-dark)
- [Open-encrypted guest network (OWE, planned)](#open-encrypted-guest-network-owe-planned)
- [Open](#open)

## Hard rules

- A guest network is a `wifi-iface` in AP mode whose `network` matches `^guest[A-Za-z0-9_]{0,27}$` and exists in the snapshot. Never `lan` or `wan`.
- QR and SSID data come from the latest stored snapshot, not the device. The UI shows the snapshot time.
- Anyone who scans a QR gets the Wi-Fi password. Show only after an explicit click. Hold in memory only, never in browser storage.
- The standing guest passphrase never changes by a bot or pass action.
- Chat IDs and bot tokens are secrets. Sealed with the instance key (AES-256-GCM, AAD bound to the row). Never returned by any API, never logged. Masked in UI.
- Chats are private or small family groups. Anyone in an allowed chat can mint guest access.
- Every device write uses the Section 3 workflow (baseline snapshot, live re-check, staged change, 60 s rollback, fresh read-back, confirm, audit).
- Rate limits are in memory. A command over the limit is dropped without a reply, so the bot cannot amplify messages.
- Audit records IDs, counts and results only. Never a key, password, token, chat ID or URL.

## Guest QR and Wi-Fi key reveal (E1, built)

- `GET /api/devices/{id}/guest-wifi` lists guest networks with QR support and reasons. No passphrase. Not audited. Admin and operator only.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg` renders the QR. No-store, nosniff, CSP `default-src 'none'`. Audited `guest_wifi.qr_fetch` (section, SSID, network). If the audit write fails, no image.
- Security: `psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` become WPA. `none` and `owe` become open. WEP and EAP refused (422). Empty WPA passphrase refused.
- Key reveal: `POST /api/devices/{id}/wifi/{section}/reveal` (admin, POST so GET stays side-effect free). Audit `wifi.key_reveal` is written first; if it fails, no key. Shown with `SecretReveal`: hidden by default, auto-hides after 30 s, memory only.
- QR library is BSD-3 (`rsc.io/qr`), rendered as one SVG path with a quiet zone and no text.

## Chat destinations and sending (E2, built)

- Admin manages Telegram (bot token plus chat ID) or Discord (webhook URL) destinations, at most 20. Credentials write-only, sealed as one JSON blob bound to the destination ID.
- Validation: Telegram token and chat ID patterns; Discord webhook only on `discord.com`, `discordapp.com` (or `ptb.` or `canary.`), path `/api/webhooks/<id>/<token>`, no port, userinfo, query or fragment. Re-validated after decryption before every send. Discord forum and media channels are not supported.
- Send: `POST /api/devices/{id}/guest-wifi/{section}/send` with `destination_id`, `confirm_passphrase_leaves_network: true` (required) and `include_passphrase_text` (default false). PNG from the snapshot posted as multipart. Discord uses `?wait=true` and disables mentions.
- What leaves the network: the QR (contains the password), the caption, and for Telegram the token in the request URL (as the Bot API requires). Chat service keeps the picture.
- Network targets: `api.telegram.org` and the stored Discord host, port 443 only. 15 s timeout, TLS verified, no redirects, 64 KiB response cap, status code only. Errors are fixed strings.
- Limit: 10 sends per user per hour. Audit `guest_wifi.qr_sent` with result `sent` or `failed`. If sent but audit fails, return 500 saying so.
- Roles: admin and operator send and list (no credentials). Only admin adds, changes or deletes.
- Find chat ID (Telegram): one `getUpdates` call through the same client, no offset, 256 KiB cap, only chat ID, type and title decoded, at most 20 results, 10 lookups per hour.
- Migration `033_chat_destinations.sql` (additive). Rollback drops the table and destinations are lost. Encryption key must stay the same.
- Setup steps for Telegram (BotFather, token, bot message, find chat) and Discord (Manage Webhooks permission, normal text channel, copy URL) are in the app's "How do I set this up?". Last checked 2026-11-03.

## Temporary pass keys (E3, built)

Owner-approved command in an allowlisted chat, `/guestqr 2h`, creates a key that expires. The standing passphrase never changes.

- **File operation (`psk_file`).** Server-defined only. Path read from UCI `wpa_psk_file`, must be under `/etc/hostapd/` or `/tmp/`, name pattern fixed. Entries `{key, mac, vlanid}` built by the server. Steps: read and hash, refuse if changed since preview, copy to `.om-bak`, temp file mode 0600 then atomic move, tell hostapd to reload, fresh read-back of hash, restore and re-signal on failure, audit each step. Results: `applied`, `refused`, `rolled_back`, `unverified`.
- **Device timer.** A device-side restore is armed before each write and killed after read-back, so a dropped SSH link restores the file by itself.
- **Lab facts (AX23, hostapd 2.12, 25.12.6):**
  - hostapd runs as user `network` under `ujail`. A file at `/etc/<name>.psk` was not found and took the whole 2.4 GHz radio down.
  - `/etc/hostapd/guest.psk` in a `0755` directory with `0644` root-owned file works and survives a flash.
  - The file must be `0644`. `0600` is reported as not found.
  - `wifi reload`, `ubus reload` and SIGHUP do not re-read the file. Create, expiry and remove use a full `wifi down; wifi up` under the standing opt-in, which drops clients briefly.
  - `hostapd_cli reload_wpa_psk` works after installing `hostapd-utils`. It does not kick stations whose key is unchanged. A new key works on a station's next retry.
  - A test AP plus STA on one mt7915 radio does not work.
  - An empty psk file is accepted and radios stay up.
- **Create and expire (E3c).** Table `guest_pass_keys` (sealed key, source `ui` or `bot`, chat ID, expiry, removal time). 16 characters from a 32-letter unambiguous alphabet. Lifetime 10 minutes to 30 days. At most 10 live keys per device. Once-a-minute expiry job, also sweeps on start. Unreachable device: retried, UI shows "expiry pending". Guests already connected stay until they reconnect.
- The guest network must already be WPA2-PSK with PMF off and a key file. The feature manages the file only. Pass keys need `hostapd-utils` installed (preview shows a card with "Open Extra packages").
- Flag `OPENMANAGE_GUEST_PASS_KEYS`, default off.
- Audit `guest_pass.create|expire|remove|qr_fetch|qr_sent` with device, section, lifetime, source and chat ID for sends. Never the key or image.

## Inbound bot (E3d, built)

- Telegram long polling (`getUpdates`, timeout 25 s) outward only. No inbound port, no webhook. Discord stays send-only.
- One poller per enabled bot destination. Opt-in "Accept commands" (off by default). Offset in memory. Updates older than two minutes are dropped on start.
- Allowlist table `bot_chat_roles` (roles `qr_only` or `qr_and_create`). Unlisted chats get no reply. Chat ID sealed, API returns masked only.
- Reads private chats, groups and supergroups. Channels and unlisted chats get no reply.
- Commands: `/guestqr [<lifetime>] [<ssid>]`, also `@BotName`. Lifetime comes before SSID. Several guest networks: the bot lists them and asks. Duplicate SSID on two devices is refused as ambiguous.
- Reply: the QR PNG with caption "Guest Wi-Fi: <SSID>. Works for <time>." Key as text only when the destination opted in (`bot_key_text`).
- Five commands per hour per chat, in memory.
- Kill switch (one admin toggle): stops all pollers, removes every bot-made key, and retries through the expiry loop while on. A command sent while the switch was on never runs after resume.
- Audit `guest_bot.command` with chat ID, command, result and lifetime only.

## Shared guest network (E5, built)

A guest SSID on the home network: no VLAN, no zone, no new subnet, Wi-Fi client isolation on (guests cannot see each other). Offered in both router and AP-only modes.

- Card says plainly: "Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs."
- The SSID is tagged as guest with a user fact (`kind guest_network`, key `<device id>|<section>`), so QR, pass keys and bot find it.
- Section 3 workflow per device, access points first, router last, first failure stops. One shared network at a time. Admin only.
- Passphrase sealed in `shared_wifi_secrets` under `guest-network:<run id>`. Never in a run row or audit.
- Routes: `POST /api/guest-wifi/shared` (preview), `.../apply`, `.../undo`, `GET .../runs`.
- Lab-proven on AX23, 2026-11-24.

## Bot-created networks (E4, built dark)

`/guestnetwork [<name>]` (also `/guestnet`) for a chat with `qr_and_create`. Uses the E5 shared path, so the passphrase never reaches a run row, audit or log. QR goes to the chat; password text only if the destination opted in.

- Standing per-device opt-in (`guest_bot_device_settings`, off by default). Cap of 2 per device.
- Expiry: removed after 24 h, or after 4 h with no connected guest (from client poll data; without poll data only the 24 h rule applies).
- Kill switch removes every bot-created network. The minute loop retries until done.
- Separate guest zones need the VLAN guest wizard; the bot creates a shared network and says so.
- Gate `guestBotCreateUnlocked`, opened 2026-12-06 after lab UI test. Web UI under Settings > Notifications: per-device opt-in, kill switch, list of live networks with Remove now.

## Open-encrypted guest network (OWE, planned)

WPA3 OWE (`encryption owe`) as a choice in the guest network editor, not a new page. Plain words: "Open, but encrypted. Guests join with no password and others in the room cannot read their traffic. Older phones may not see it."

- Only WPA3-era clients join an OWE-only network. Offer OWE transition mode (open plus hidden OWE twin) for older guests, where the build supports it. Warn with a count of stored clients too old for it. Refuse OWE on main networks.
- Needs a full `wpad` build. QR shows "no password" plus a note for older phones.
- Temporary pass keys (WPA2-PSK) do not combine with OWE. Turning pass keys on shows that.
- Done when (lab, needs a WPA3 client): OWE-only takes a WPA3 phone and refuses an old one with a card; transition mode takes both; QR shows "no password".

## Open

- Lab check of OWE with a WPA3 client.
- Pass-key "Create guest pass" button on the Wi-Fi page (API and list built; create button pending).
- Disconnecting guests with removed keys is a separate opt-in, not built.
- Bot in Discord: not planned (Discord cannot receive commands here).
- Decisions (owner, 2026-11-05): commands Telegram only; no plain `/guestqr` before E3a to E3c were lab-tested (now done); minimum lifetime 10 minutes; at most 10 live keys per device.
