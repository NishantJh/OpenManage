# Guest Wi-Fi

Part of the plan · all docs

Guest QR (E1/E2) and temporary keys with the bot (E3).

Contents:

- [Guest Wi-Fi QR (Phase E1)](#guest-wi-fi-qr-phase-e1)
- [Send to Telegram or Discord (Phase E2)](#send-to-telegram-or-discord-phase-e2)
- [Guest Wi-Fi E3: temporary guest key and `/guestqr` bot command (design)](#guest-wi-fi-e3-temporary-guest-key-and-guestqr-bot-command-design)
- [Design notes: 5. Guest Wi-Fi: E0-E4](#design-notes-5-guest-wi-fi-e0-e4)


## Guest Wi-Fi QR (Phase E1)

Shows a QR code on the Wi-Fi page so visitors can join an existing guest network. It is read-only: nothing contacts the device, nothing is written to a router, and no package is installed.

### What counts as a guest network

A `wireless` section of type `wifi-iface`, mode `ap` (or unset), whose `network` option (space separated or a list) names a UCI network matching `^guest[A-Za-z0-9_]{0,27}$`, where `network.<name>` also exists in the same snapshot. The network is identified by name, so a code can never be made for `lan`, `wan`, or the main network.

### Endpoints

- `GET /api/devices/{id}/guest-wifi`: lists guest networks (section, SSID, network, radio, security, hidden, disabled, whether a QR is supported and why not) plus the snapshot time. It never includes the passphrase and is not audited. With no snapshot it returns an empty list and a note.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg`: returns the QR as `image/svg+xml` with `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'`.

Both are limited to administrators and operators; read-only users get 403.
- `POST /api/devices/{id}/wifi/{section}/reveal` (admin only; POST so GET stays side-effect free; `wifi_key_reveal.go`): returns the key of any `wifi-iface` section from the stored config (`ssid`, `security`, `key`, `captured_at`, `no-store`). Audit `wifi.key_reveal` (SSID, section; never the key) is written first; if it fails, no key is served. 422 for open/OWE or no stored key. UI: `SecretReveal` (`web/src/components/ui/SecretReveal.tsx`), hidden by default, eye + copy, auto-hides after 30 s, value held in memory only. Used in the Wi-Fi network Password card and the Guest Wi-Fi card (admin). Pattern for any secret LuCI shows admins. Mockup/build: `designs/ui-v3/wifi-key-reveal/`.

### Personal pass QR and send

When `OPENMANAGE_GUEST_PASS_KEYS` is on, a temporary key can be shown and sent too:
- `GET /api/devices/{id}/guest-pass-keys/{key}/qr.svg` renders the active pass as the same kind of QR, with the pass key as the password. A pass is written to one device's key file, so it works only on that device's radios; the UI offers it only when the guest network runs on a single device.
- `POST /api/devices/{id}/guest-pass-keys/{key}/send` sends that QR to a Telegram or Discord destination. Body and confirmation match the network send; the caption shows the expiry in UTC and includes the key as text only when asked.
- Both are audited as `guest_pass.qr_fetch` and `guest_pass.qr_sent` without the key. The same flag gate, role check, rate limit, no-store headers and one-device limitation apply.

### Supported security

`psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` (any `+cipher` suffix) become `WPA`. `none` and `owe` become an open network with no password. Anything else (WEP, enterprise EAP) is refused with 422. A WPA network with an empty passphrase is refused. The payload is `WIFI:T:<type>;S:<ssid>;P:<pass>;H:<true|false>;;` with `\ ; , " :` escaped.

### Audit and failure behaviour

Each image fetch writes a `guest_wifi.qr_fetch` audit event for the device with the section, SSID, and network name. The passphrase and the payload are never recorded. If the audit write fails, no image is returned (500). A missing encryption key returns 503; a snapshot that cannot be decrypted returns a sanitised 500.

### Source and staleness

The SSID and passphrase come from the device's latest stored configuration snapshot, not from the device. If the guest Wi-Fi changed since that snapshot, the code is out of date until a new snapshot is captured. The UI shows the snapshot time.

### Handling

Anyone who scans the code gets the Wi-Fi password. The UI shows the code only after an explicit click, holds it as an in-memory blob URL (revoked when hidden or the panel closes), and never stores it in browser storage or shows the passphrase as text.

### Dependency

QR encoding uses `rsc.io/qr` v0.2.0 (BSD-3-Clause, no further dependencies). The SVG is rendered in `cmd/openmanage/guest_wifi_qr.go`: one path of unit squares, a four-module quiet zone, no text or external references. Rollback is removing the two routes; there is no migration and no data change.

## Send to Telegram or Discord (Phase E2)

An administrator or operator can send the QR for an existing guest network to a chat, one explicit action at a time. There are no bot commands, no listener, and no polling in this E2 path; OpenManage only makes one outbound HTTPS request per send. (The separate, opt-in inbound `/guestqr` bot is E3d; see [guest-wifi-e3-design.md](#4-inbound-bot-e3d).)

### Chat destinations

Administrators manage destinations on the Wi-Fi page ("Chat destinations"). A destination is a Telegram bot token plus chat ID, or a Discord webhook URL, with a label of 1 to 60 characters. The credentials are stored as one AES-256-GCM sealed JSON blob in `chat_destinations.secret_ciphertext` (key: `OPENMANAGE_ENCRYPTION_KEY`; additional data bound to the destination id). They are write-only: no API returns them, and the UI clears the fields after saving. At most 20 destinations exist.

Validation: Telegram token `^[0-9]{5,15}:[A-Za-z0-9_-]{30,64}$`; chat ID `^-?[0-9]{1,20}$` or `^@[A-Za-z0-9_]{5,32}$`; Discord webhook `https`, host exactly `discord.com` or `discordapp.com` (or the `ptb.` / `canary.` subdomain), path `/api/webhooks/<id>/<token>`, no port, userinfo, query, or fragment. Credentials are validated again after decryption, immediately before every send. Legacy `discordapp.com` URLs are stored as `discord.com`, because Discord redirects the old host and the client refuses redirects. Discord sends use `?wait=true`, so success means Discord saved the message. Webhooks for Discord forum or media channels are not supported (Discord requires a thread for those and rejects the send); use a webhook on a normal text channel.

### Sending

`POST /api/devices/{id}/guest-wifi/{section}/send` with `destination_id`, `confirm_passphrase_leaves_network` (must be `true`, else 400) and `include_passphrase_text` (default false). The server renders a PNG (8 px per module, 4-module quiet zone) from the latest snapshot, as for the SVG, and posts it as a multipart upload. The caption is "Guest Wi-Fi: <SSID>. Scan to join."; the password is added as text only when `include_passphrase_text` is true. Discord messages disable mention parsing so an SSID cannot ping a channel.

What leaves the network: the QR image (which contains the passphrase), the caption, and for Telegram the bot token (inside the request URL, as the Bot API requires). The chat service keeps the picture. Anyone in the chat can join the guest network.

Network targets: `https://api.telegram.org` and the stored Discord webhook host (`discord.com` / `discordapp.com`), HTTPS port 443 only. The HTTP client has a 15 s timeout, uses the process proxy environment, verifies TLS, refuses every redirect, reads at most 64 KiB of the response and looks only at the status code.

Errors returned to the browser are fixed strings ("the chat service rejected the message (HTTP 4xx)", "could not reach the chat service"). The response body, token, chat ID, and URL are never returned or logged.

### Limits and audit

At most 10 sends per user per hour (in memory; resets on restart), then 429 with `Retry-After`. Each attempt that passes validation counts.

Every send writes a `guest_wifi.qr_sent` audit event: device, section, SSID, network, destination id, kind, label, whether the password text was included, and `result` (`sent` or `failed`). Never the passphrase, token, chat ID, or URL. If the message was sent but the audit insert fails, the API returns 500 saying so. Creating, changing, and deleting a destination audit `chat_destination.create|update|delete` with id, kind, and label only.

### Roles

Administrators and operators can send and can list destinations (id, kind, label, disabled; no credentials). Only administrators can add, change, disable, replace the credentials of, or delete a destination. Read-only users get 403 everywhere.

### Migration and rollback

`033_chat_destinations.sql` adds one table with `CREATE TABLE IF NOT EXISTS`. Older app versions never read it, so running an old and a new version against the same database is safe. Rollback is dropping the table (and the routes); stored destinations are lost and must be re-entered. The encryption key must stay the same, or stored destinations cannot be opened.

### Setting up Telegram / Discord (step by step)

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

### Find chat ID (Telegram)

`POST /api/chat-destinations/telegram/find-chats`, administrators only, body `{"bot_token"}` or `{"destination_id"}` (uses the stored token). The server calls Telegram `getUpdates` once (`limit=50`, `timeout=0`, `allowed_updates` message, channel_post, my_chat_member; no `offset`, so no update is consumed) through the same dedicated client (15 s timeout, no redirects, HTTPS to `api.telegram.org` only) with a 256 KiB response cap. Only `chat.id`, `chat.type` and the title (`chat.title`, or `first_name` for a private chat) are decoded; message text, usernames and phone numbers never are. The result is a deduplicated list of at most 20 `{chat_id, type, title}`. Fixed errors: "Telegram rejected the bot token (HTTP 401)", "no chats yet: send a message to the bot or in the group, then try again", a webhook-configured message for HTTP 409, "could not reach Telegram". Limit: 10 lookups per user per hour (429). Audited as `chat_destination.find_chats` with kind, count and destination id only.

## Guest Wi-Fi E3: temporary guest key and `/guestqr` bot command (design)

Pillar 5, plan Section 15. Status: E3a-E3c built; E3d built 2026-11-09 (see section 4). Builds on E1 (QR) and E2 (chat destinations), see [guest-wifi-qr.md](#guest-wi-fi-qr-phase-e1).

### Goal

A family member sends `/guestqr 2h` in an allowlisted chat and gets a QR for a key that works for that time, then stops working. The standing guest passphrase never changes, so connected guests stay on.

### Split into four steps (one PR each)

| Step | What | Needs a device? |
|---|---|---|
| E3a | Typed file operation `psk_file` (this doc, section 1) | Built (`cmd/openmanage/psk_file.go`), tested with a fake SSH device and real shell; lab test before E3c |
| E3b | Per-device opt-in "guest pass keys" and WPA2-PSK switch preview (section 2) | Preview only; the switch itself is lab-tested |
| E3c | Temporary key create/expire engine, UI "Create guest pass" | API built behind `OPENMANAGE_GUEST_PASS_KEYS` (2026-11-08); UI list and remove built (2026-11-11); "Create guest pass" button still to do |
| E3d | Inbound bot: `/guestqr` for allowlisted chat IDs (section 4) | Built (2026-11-09); fake Telegram server in tests |

E3d can ship without E3c only if it returns the existing E1 QR (feature 3 in the handoff, no expiry). Recommended order: a, b, c, d.

### 1. Typed non-UCI file operation (E3a)

`uci apply` rollback does not cover files. The operation `psk_file.update` is server-defined, never a generic file write:

- Fixed path per device, read from UCI `wireless.<guest iface>.wpa_psk_file` and checked to be under `/etc/hostapd/` or `/tmp/` with a name matching `^[A-Za-z0-9_.-]{1,40}$`. No path comes from the client.
- Input is a list of entries `{key, mac "00:00:00:00:00:00", vlanid optional}`. Key is 8 to 63 printable ASCII characters; line format hostapd's own `[vlanid=N ]<mac> <key>` (the first draft's `keymaterial=` form was wrong), built by the server. Keys use printable ASCII without spaces. An optional `# om-expires <time>` comment line precedes an entry.
- Steps: (1) read and hash the current file, refuse if it changed since the preview; (2) copy to `<path>.om-bak`; (3) write a temp file in the same directory with mode 0600, then `mv` it over the real file (atomic); (4) tell hostapd to re-read it (`hostapd_cli -i <iface> -p /var/run/hostapd reload_wpa_psk`; lab-proven 2026-11-21 on AX23, see below); (5) read back over a fresh SSH connection and compare the hash; (6) on any failure restore `.om-bak` and re-signal; (7) audit each step.
- Own 60 s timer: a device-side `sh -c 'sleep 60; cp bak path; signal'` is armed before the write and killed after read-back succeeds, mirroring `uci` rollback. If the SSH link drops mid-change, the device restores itself.
- Keys never logged or audited; audit records the count, device, operation and result.
- Lab facts (AX23, hostapd v2.12-devel, 2026-11-21): hostapd runs under ujail as user `network`. A file at `/etc/<name>.psk` was "not found" and took the whole 2.4 GHz radio down; `/var/run/hostapd-<ifname>.psk` (owner `network`) works, but is tmpfs, so OpenManage must rewrite it at boot. `/etc/hostapd/guest.psk` (dir 0755, file 0644, root-owned) works under ujail and survives a flash (lab-proven 2026-11-24, lab item 7). `hostapd_cli` is not installed by default: install `hostapd-utils` (it is in the 25.12.6 feed; guest key create checks for it first, and the preview (`GET /api/devices/{id}/guest-pass`, `needs_hostapd_utils` from the stored package list; unknown list never blocks) shows a plain-words card with an "Open Extra packages" button; E3c create fails with "hostapd did not accept the reload" and rolls back without it); the hostapd ubus object has no `reload_wpa_psk`, so there is no ubus fallback. Create retries up to a minute for the guest radio interface while Wi-Fi restarts from the last key. The guest setup wizard refuses a name already used by any network or DHCP section (e.g. `guest`) and offers a free one. `reload_wpa_psk` returns OK, does not kick stations whose key is unchanged, and disconnects only stations whose key was removed. A new key works on the station's next retry. A test AP+STA on one mt7915 radio does not work.
- The file lives on flash under `/etc` so it survives reboot (see lab facts above: the path must be readable by `network`); expired entries are removed by OpenManage, and a reboot-time sweep removes any left because OpenManage was down (section 3).

Lab result (AX23, OpenWrt 25.12.6/apk, 2026-11-08): hostapd runs as user `network` under `ujail`. The psk file must be mode `0644` (a `0600` file is reported as "WPA PSK file ... not found") and the directory `0755`. Neither `wifi reload`, `ubus call hostapd.<iface> reload`, nor `SIGHUP` re-reads the file; a full `wifi down; wifi up` is required, which drops clients on the device briefly. (`hostapd-utils` is in the 25.12.6 feed; the 2026-11-24 run used it.) An empty psk file is accepted and the radios stay up. E3c therefore writes `0644`, creates `/etc/hostapd` `0755`, and uses the full restart at create and expiry under the standing opt-in. Current code reloads with `hostapd_cli reload_wpa_psk`, so `hostapd-utils` must be installed.

Built behaviour: the request carries the expected file hash from the preview, and the whole file is replaced with the given entries (a parser reads the current file so callers can merge; unknown lines are refused, never overwritten). Results are `applied`, `refused` (nothing touched), `rolled_back`, or `unverified` (restore not confirmed; the device timer restores). The write is not wired to any API or UI yet.

### 2. Opt-in and the WPA2-PSK switch (E3b)

- A per-device setting "Guest pass keys" is off by default. Turning it on shows exactly what changes: guest AP encryption to WPA2-PSK (`psk2`), PMF off, `wpa_psk_file` set, and a note that this reloads the guest radios and can drop guest clients once.
- SSID and passphrase never change. Devices that lack a guest network (E1 detection), or have no psk file support, show the feature as unavailable with the reason.
- The change goes through the Section 3 workflow (preview, backup, `uci apply` with rollback, read-back, confirm), with the opt-in tickbox. Turning it off reverses the three options and removes the file after a second preview.
- Separate (zoned) guest networks are router only until VLANs exist (E4 rule); a shared guest network (E5) works anywhere. E3 adds a key to an existing guest network and does not create one, so it also works on an AP that already has one.

### 3. Create and expire (E3c)

- Table `guest_pass_keys(id, device_id, section, key_ciphertext, created_by, source ui|bot, chat_id, created_at, expires_at, removed_at)`. Additive migration, `CREATE TABLE IF NOT EXISTS`. Keys are AES-256-GCM sealed (same key and pattern as `chat_destinations`) so a QR can be shown again before expiry; rollback is dropping the table.
- Generated keys: 16 characters from a 32-letter unambiguous alphabet, from `crypto/rand`. Maximum lifetime 30 days, minimum 10 min, lifetime parsed as `10m`..`720h`. At most 10 live keys per device.
- Expiry job (existing background-job pattern, once a minute): removes due keys through `psk_file.update`, marks `removed_at`. On start it also sweeps keys past `expires_at`. If a device is unreachable at expiry, the job retries and the UI shows "expiry pending". The device-side file also stores the expiry as a comment, so a reachable device can be swept by hand.
- Guests who joined with a key may stay connected after removal until they reconnect (hostapd checks the file at association). Disconnecting them is a separate, opt-in action and is not part of E3.
- Audit: `guest_pass.create|expire|remove|qr_fetch|qr_sent` with device, section, lifetime, source and chat ID (send only). Never the key or the QR image.
- UI: "Create guest pass" on the Wi-Fi page next to the QR panel (admin and operator), showing the QR once plus the expiry time.

Built behaviour (2026-11-08, behind `OPENMANAGE_GUEST_PASS_KEYS`, default off): migration 053, create/list/show/remove endpoints, and a per-minute expiry job that also sweeps on start. Keys are 16 characters from a 32-character alphabet, sealed with the instance key (AAD bound to the row id), never logged. The guest network must already be WPA2-PSK with PMF off and a key file: this slice manages the file only (applying the E3b switch is still the normal settings batch). The hostapd interface comes from UCI `ifname`, else a live `ubus call network.wireless.status` map. The file is written `0644` in `/etc/hostapd` (`0755`) because hostapd runs as `network` under ujail, and each create/remove/expiry ends with `wifi down; wifi up` (the only reload that re-reads the file; `wifi reload`, `ubus reload` and SIGHUP do not). At most 10 live keys per device. A failed device write drops the row; a remove or expiry that cannot reach the device or restart Wi-Fi is retried. The Wi-Fi page lists each device's passes with status and a Remove button (two-step confirm; the list is hidden when the flag is off). No key is shown in the list.

### 4. Inbound bot (E3d)

- Transport: Telegram long polling (`getUpdates`, `timeout` 25 s) from OpenManage out to `api.telegram.org`. No inbound port, no webhook. Discord webhooks are send-only, so E3d is Telegram only; Discord is a documented limit.
- One poller goroutine per enabled bot destination, started and stopped with a setting "Accept commands" on the destination (off by default). Offset kept in memory; on restart, old commands are skipped by dropping updates older than 2 minutes.
- Allowlist: a table `bot_chat_roles(destination_id, chat_id, role qr_only|qr_and_create, label)`. Only listed chat IDs get an answer; others get no reply at all (no information leak). Only `message` updates from private chats and listed groups are read; text, chat ID and sender ID are the only fields decoded.
- Commands: `/guestqr` (existing guest QR, E1 payload) and `/guestqr <lifetime>` (temporary key, section 3). Anything else is ignored. If a device has more than one guest network, the command names the SSID or the bot replies with a list to pick.
- Rate limit 5 commands per hour per chat ID (decided 2026-11-03), in memory, persisted counts not required. Kill switch: one admin toggle stops all pollers and expires bot-made keys now.
- Reply: the QR PNG through the existing E2 sender path, with the caption "Guest Wi-Fi: <SSID>. Works for <time>." The key is never sent as text unless the destination already opts in to password text.
- Audit `guest_bot.command` with chat ID, command name, result. Never message text beyond the command name and lifetime.
- Bot token is read from the sealed destination at each poll start and never logged.

Built behaviour (2026-11-09): `chat_destinations.accept_commands` is the per-destination opt-in (default off) and `bot_key_text` is the separate opt-in for sending a temporary key as text. `bot_chat_roles` stores the allowlist; the chat ID is sealed with the instance key (AAD bound to the row id) and the API returns only `chat_id_masked`, so an existing chat ID cannot be read back in clear. `guest_bot_settings.killed` is the single-row kill switch, default false. A supervisor starts one poller per enabled Telegram destination, re-reads the token and allowlist every cycle, and reconciles on every setting change and every 30 seconds. Updates are polled with `timeout=25`, message updates only; the offset is in memory and updates older than two minutes are dropped. Only private chats, groups and supergroups are read; channels and unlisted chat IDs get no reply. `/guestqr [<lifetime>] [<ssid>]` (also `@BotName`) is the only command; the lifetime must come before the SSID. With several guest networks, the bot lists them and asks for the name; 2.4/5 GHz sections that share one network are treated as one choice, and a duplicate SSID on two devices is refused as ambiguous because E3 keys are written per device. Five commands per hour per chat ID are counted in memory; a command over the limit is dropped without a reply so the bot cannot be used to amplify messages. Temporary keys go through the E3c create path (including the `OPENMANAGE_GUEST_PASS_KEYS` flag) and are audited as `guest_pass.create` with `source=bot` and the chat ID. Command attempts audit `guest_bot.command` with chat ID, command, result and lifetime; message text and key material are never recorded. The kill switch stops every poller first, then removes all live `source=bot` keys and retries through the minute expiry loop while it stays on. The UI is in Chat destinations: Accept commands, Allowed chats (with Find chat ID), the key-text opt-in and the global kill switch. Discord remains send-only. There is no bot "undo" command: temporary keys expire, or an administrator removes one through the E3c `DELETE` path.

### Security notes

- Anyone in an allowlisted chat can mint guest access; the chat must be private or a small family group. The setup text says so.
- The key lives in the chat service after it is sent (as in E2); expiry limits the damage.
- Chat IDs are secrets (plan rule); they are stored sealed with the role row, shown masked in the UI.

### Decisions (Nishant, 2026-11-05)

1. Commands are Telegram only; Discord cannot receive.
2. No plain `/guestqr` before E3a to E3c are lab-tested.
3. Minimum lifetime 10 min; at most 10 live keys per device.

## Open-encrypted guest network (OWE, planned, 2026-11-20)

A guest network with no password that still encrypts each client's traffic (WPA3 OWE, UCI `encryption owe`). It is a security choice in the Wi-Fi network editor (settings-full L14), offered when a network is marked guest, not a new feature page.

- **Plain words:** "Open, but encrypted. Guests join with no password and others in the room cannot read their traffic. Older phones may not see it."
- **Compatibility:** only WPA3-era clients can join an OWE-only network. Default stays what the guest network uses today (WPA2 password or open). For older guests the card offers **OWE transition mode** (an open network plus a hidden OWE twin; both names, one shown), where the wpad build supports it. The editor shows a warning counted from stored clients ("3 of your 41 devices are too old for this") and refuses OWE on a main network.
- Needs a full `wpad` build (S14 hides the choice with the reason when the build lacks it). QR (E1) already treats `owe` as open; the QR for an OWE-only network says "no password" and a note that older phones cannot join.
- Applies to the shared guest network (E5) and separate ones alike, through the normal preview, backup, rollback and reconnect tick. Temporary pass keys (E3) need WPA2-PSK and do not combine with OWE; turning on pass keys on an OWE network shows that.
- Done when (lab, needs a WPA3 client): OWE-only network takes a WPA3 phone and refuses an old one with a clear card; transition mode takes both; QR shows "no password".

## Design notes: 5. Guest Wi-Fi: E0-E5

- E0: only the v2 guest design from the fork is kept; LED, watchdog, battery and adb extras and per-guest speed limits are dropped.
- E1: QR for an existing guest network (a UCI network named `guest...`, or a lan-attached section carrying the guest label), from the latest snapshot.
- E2: encrypted destinations, rate-limited, passphrase warning.
- E3: bot command `/guestqr <lifetime>` for allowlisted chat IDs. Adds a temporary key to the guest `wpa_psk_file` (WPA2-PSK), removes it at expiry (max 30 days). The existing passphrase never changes.
- E5: **shared guest network** (built 2026-11-23). A guest SSID on the home network: no VLAN, no zone, no new subnet, Wi-Fi client isolation on (guests cannot see each other). Offered in both modes (router and [AP-only](ap-only-mode.md)) for users who do not want VLANs. The card says plainly: "Guests share your home network and can reach your devices and the router's page. For a separate guest network, use VLANs." The SSID is tagged as guest by a user fact (`kind guest_network`, key `<device id>|<section>`) in `user_facts`, since its network is `lan`, so E1 QR, E3 keys and E4 find it. Section 3 workflow per device (baseline snapshot, live re-check, staged `uci add`, 60 s rollback, fresh read-back, confirm, follow-up snapshot, audit, undo); devices apply one at a time, access points before the router, first failure stops. The passphrase is sealed in `shared_wifi_secrets` under `guest-network:<run id>`; it never reaches a run row or the audit log. Routes: `POST /api/guest-wifi/shared` (preview), `.../apply`, `.../undo`, `GET .../runs`. One shared network at a time. Admin only. Lab-proven 2026-11-24 on the AX23 (OM_E5_TEST: preview, apply, read-back, undo, start state identical; two read-back bugs found and fixed).
- On-times and "Pause guest Wi-Fi now" (planned): owned by the network, not by the guest pages, so they work for any network; design [wifi R10](wifi.md#r10-on-times-per-network-and-pause-now). The Guest Wi-Fi page shows the schedule and the Pause button for the guest network.
- E4: bot command that creates a guest network. Standing per-device opt-in (off by default; covers the brief radio reload), create-only, cap of 2 per device, expiry after 4 h unused or 24 h at most, Section 3 workflow, roles per chat ID (QR only, or QR and create; admin and operator), 5 commands per hour per chat ID, audit, and a kill switch that stops commands and removes created networks. Built dark 2026-11-25 behind `guestBotCreateUnlocked` (`guest_bot_create_gate.go`): `/guestnetwork [<name>]` (also `/guestnet`) for a chat with the `qr_and_create` role. It uses the shared guest network path (E5): the passphrase is sealed in `shared_wifi_secrets` and never reaches a run row, the audit log or a log line; the QR is sent to the chat and the password is added as text only when the destination opted in. The opt-in is per device (`guest_bot_device_settings`, off by default) and is set with `GET/PUT /api/guest-bot/devices`; the cap counts live `guest_bot_networks` rows. The per-minute expiry loop removes a network after 24 h, or after 4 h with no connected guest (the guest SSID's interfaces come from the last client poll; with no poll data only the 24 h rule applies). The kill switch removes every bot-created network, and the per-minute loop honours it too, so a row left by an unreachable device is retried. A separate guest zone needs the VLAN guest wizard, which is read-only, so the bot creates the shared network and says so plainly. Gate opened 2026-12-06 after the lab UI test. The web UI is Settings > Notifications: per-device opt-in, kill switch, and a list of live bot networks with time left and Remove now (`GET /api/guest-bot/networks`, `DELETE /api/guest-bot/networks/{id}`). A poller drops commands sent before it started, so a command sent while the kill switch was on never runs after Resume.
- Handoff: guest-qr-e1-handoff.md in the project files.
