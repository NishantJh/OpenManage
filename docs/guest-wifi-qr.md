# Guest Wi-Fi QR (Phase E1)

Shows a QR code on the Wi-Fi page so visitors can join an existing guest network. It is read-only: nothing contacts the device, nothing is written to a router, and no package is installed.

## What counts as a guest network

A `wireless` section of type `wifi-iface`, mode `ap` (or unset), whose `network` option (space separated or a list) names a UCI network matching `^guest[A-Za-z0-9_]{0,27}$`, where `network.<name>` also exists in the same snapshot. The network is identified by name, so a code can never be made for `lan`, `wan`, or the main network.

## Endpoints

- `GET /api/devices/{id}/guest-wifi`: lists guest networks (section, SSID, network, radio, security, hidden, disabled, whether a QR is supported and why not) plus the snapshot time. It never includes the passphrase and is not audited. With no snapshot it returns an empty list and a note.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg`: returns the QR as `image/svg+xml` with `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'`.

Both are limited to administrators and operators; read-only users get 403.

## Personal pass QR and send

When `OPENMANAGE_GUEST_PASS_KEYS` is on, a temporary key can be shown and sent too:
- `GET /api/devices/{id}/guest-pass-keys/{key}/qr.svg` renders the active pass as the same kind of QR, with the pass key as the password. A pass is written to one device's key file, so it works only on that device's radios; the UI offers it only when the guest network runs on a single device.
- `POST /api/devices/{id}/guest-pass-keys/{key}/send` sends that QR to a Telegram or Discord destination. Body and confirmation match the network send; the caption shows the expiry in UTC and includes the key as text only when asked.
- Both are audited as `guest_pass.qr_fetch` and `guest_pass.qr_sent` without the key. The same flag gate, role check, rate limit, no-store headers and one-device limitation apply.

## Supported security

`psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` (any `+cipher` suffix) become `WPA`. `none` and `owe` become an open network with no password. Anything else (WEP, enterprise EAP) is refused with 422. A WPA network with an empty passphrase is refused. The payload is `WIFI:T:<type>;S:<ssid>;P:<pass>;H:<true|false>;;` with `\ ; , " :` escaped.

## Audit and failure behaviour

Each image fetch writes a `guest_wifi.qr_fetch` audit event for the device with the section, SSID, and network name. The passphrase and the payload are never recorded. If the audit write fails, no image is returned (500). A missing encryption key returns 503; a snapshot that cannot be decrypted returns a sanitised 500.

## Source and staleness

The SSID and passphrase come from the device's latest stored configuration snapshot, not from the device. If the guest Wi-Fi changed since that snapshot, the code is out of date until a new snapshot is captured. The UI shows the snapshot time.

## Handling

Anyone who scans the code gets the Wi-Fi password. The UI shows the code only after an explicit click, holds it as an in-memory blob URL (revoked when hidden or the panel closes), and never stores it in browser storage or shows the passphrase as text.

## Dependency

QR encoding uses `rsc.io/qr` v0.2.0 (BSD-3-Clause, no further dependencies). The SVG is rendered in `cmd/openmanage/guest_wifi_qr.go`: one path of unit squares, a four-module quiet zone, no text or external references. Rollback is removing the two routes; there is no migration and no data change.

# Send to Telegram or Discord (Phase E2)

An administrator or operator can send the QR for an existing guest network to a chat, one explicit action at a time. There are no bot commands, no listener, and no polling in this E2 path; OpenManage only makes one outbound HTTPS request per send. (The separate, opt-in inbound `/guestqr` bot is E3d; see [guest-wifi-e3-design.md](guest-wifi-e3-design.md#4-inbound-bot-e3d).)

## Chat destinations

Administrators manage destinations on the Wi-Fi page ("Chat destinations"). A destination is a Telegram bot token plus chat ID, or a Discord webhook URL, with a label of 1 to 60 characters. The credentials are stored as one AES-256-GCM sealed JSON blob in `chat_destinations.secret_ciphertext` (key: `OPENMANAGE_ENCRYPTION_KEY`; additional data bound to the destination id). They are write-only: no API returns them, and the UI clears the fields after saving. At most 20 destinations exist.

Validation: Telegram token `^[0-9]{5,15}:[A-Za-z0-9_-]{30,64}$`; chat ID `^-?[0-9]{1,20}$` or `^@[A-Za-z0-9_]{5,32}$`; Discord webhook `https`, host exactly `discord.com` or `discordapp.com` (or the `ptb.` / `canary.` subdomain), path `/api/webhooks/<id>/<token>`, no port, userinfo, query, or fragment. Credentials are validated again after decryption, immediately before every send. Legacy `discordapp.com` URLs are stored as `discord.com`, because Discord redirects the old host and the client refuses redirects. Discord sends use `?wait=true`, so success means Discord saved the message. Webhooks for Discord forum or media channels are not supported (Discord requires a thread for those and rejects the send); use a webhook on a normal text channel.

## Sending

`POST /api/devices/{id}/guest-wifi/{section}/send` with `destination_id`, `confirm_passphrase_leaves_network` (must be `true`, else 400) and `include_passphrase_text` (default false). The server renders a PNG (8 px per module, 4-module quiet zone) from the latest snapshot, as for the SVG, and posts it as a multipart upload. The caption is "Guest Wi-Fi: <SSID>. Scan to join."; the password is added as text only when `include_passphrase_text` is true. Discord messages disable mention parsing so an SSID cannot ping a channel.

What leaves the network: the QR image (which contains the passphrase), the caption, and for Telegram the bot token (inside the request URL, as the Bot API requires). The chat service keeps the picture. Anyone in the chat can join the guest network.

Network targets: `https://api.telegram.org` and the stored Discord webhook host (`discord.com` / `discordapp.com`), HTTPS port 443 only. The HTTP client has a 15 s timeout, uses the process proxy environment, verifies TLS, refuses every redirect, reads at most 64 KiB of the response and looks only at the status code.

Errors returned to the browser are fixed strings ("the chat service rejected the message (HTTP 4xx)", "could not reach the chat service"). The response body, token, chat ID, and URL are never returned or logged.

## Limits and audit

At most 10 sends per user per hour (in memory; resets on restart), then 429 with `Retry-After`. Each attempt that passes validation counts.

Every send writes a `guest_wifi.qr_sent` audit event: device, section, SSID, network, destination id, kind, label, whether the password text was included, and `result` (`sent` or `failed`). Never the passphrase, token, chat ID, or URL. If the message was sent but the audit insert fails, the API returns 500 saying so. Creating, changing, and deleting a destination audit `chat_destination.create|update|delete` with id, kind, and label only.

## Roles

Administrators and operators can send and can list destinations (id, kind, label, disabled; no credentials). Only administrators can add, change, disable, replace the credentials of, or delete a destination. Read-only users get 403 everywhere.

## Migration and rollback

`033_chat_destinations.sql` adds one table with `CREATE TABLE IF NOT EXISTS`. Older app versions never read it, so running an old and a new version against the same database is safe. Rollback is dropping the table (and the routes); stored destinations are lost and must be re-entered. The encryption key must stay the same, or stored destinations cannot be opened.

## Setting up Telegram / Discord (step by step)

The same steps appear in the app under "How do I set this up?" in the Add destination form. Last checked against the official docs: 2026-11-03. Menus change; if a step differs, follow the official link.

**Telegram** (official: [bot tutorial](https://core.telegram.org/bots/tutorial), [BotFather](https://core.telegram.org/bots/features#botfather))

1. In Telegram, search for `@BotFather` (blue check), send `/newbot`, choose a name and a username ending in `bot`.
2. Copy the token BotFather sends. Treat it like a password.
3. Private chat: open your bot and send it any message (for example `/start`). Family group: add the bot to the group, then send any message in the group. A channel needs the bot as an administrator.
4. In the Add destination form, paste the token and press "Find chat ID", then pick the chat. This avoids opening `getUpdates` in a browser, which would put the token in browser history.

**Discord** (official: [Intro to Webhooks](https://support.discord.com/hc/en-us/articles/228383668-Intro-to-Webhooks))

1. You need the Manage Webhooks permission on the server.
2. Server Settings (or the channel's Edit Channel), Integrations, Webhooks, New Webhook.
3. Choose a normal text channel (not a forum channel), then Copy Webhook URL. Treat it like a password: anyone with it can post.

Privacy: the chat service keeps the picture, which contains the Wi-Fi password. Prefer a private chat or a small family group.

## Find chat ID (Telegram)

`POST /api/chat-destinations/telegram/find-chats`, administrators only, body `{"bot_token"}` or `{"destination_id"}` (uses the stored token). The server calls Telegram `getUpdates` once (`limit=50`, `timeout=0`, `allowed_updates` message, channel_post, my_chat_member; no `offset`, so no update is consumed) through the same dedicated client (15 s timeout, no redirects, HTTPS to `api.telegram.org` only) with a 256 KiB response cap. Only `chat.id`, `chat.type` and the title (`chat.title`, or `first_name` for a private chat) are decoded; message text, usernames and phone numbers never are. The result is a deduplicated list of at most 20 `{chat_id, type, title}`. Fixed errors: "Telegram rejected the bot token (HTTP 401)", "no chats yet: send a message to the bot or in the group, then try again", a webhook-configured message for HTTP 409, "could not reach Telegram". Limit: 10 lookups per user per hour (429). Audited as `chat_destination.find_chats` with kind, count and destination id only.
