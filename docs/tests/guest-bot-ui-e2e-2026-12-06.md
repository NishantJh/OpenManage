# Guest bot (E4) UI e2e on the lab, 2026-12-06

- **Build:** `feat/guest-bot-gate` @ `f88c6d01` with `guestBotCreateUnlocked = true` in a local, uncommitted copy. Own stack `om-e2e-gb` (Docker, port 18110), removed after the run.
- **Lab:** router `<lab-router>` (JioRouter AX6000, OpenWrt 25.12-SNAPSHOT) enrolled through the wizard. Lab AX23 was only snapshotted and restored, not enrolled. Never prod or the main router.
- **Telegram:** no real bot token. I pointed the app at a local fake Telegram Bot API (local-only test hook, not committed, not in this PR). The real poller, allowlist, rate limiter, command parser and send path ran unchanged; only the HTTPS host differed. **Not tested:** real Telegram (token check, webhook conflict, real latency).
- **UI only:** destination, accept-commands, allowlist, opt-in, Remove now, kill switch, Resume and client tracking are all clicks. The chat commands came from the fake server. SSH/`uci`/`iw` and `psql` were used only to read device state and, for the expiry steps, to back-date `guest_bot_networks` (as the plan allowed).
- **Path note:** the card is under **Settings > Notifications** (not "Connections").
- **Result:** 2 Major, 4 Minor findings. The happy path works end to end. **Do not open the gate yet** (F1 blocks the UI path for a one-destination user; F2 breaks "refused while killed").
- **Restore:** router and AX23 back to snapshot (`uci show` and `apk list -I` identical, router authorized_keys and root hash identical, AX23 root password empty again). Only the shadow "last changed" day differs. Test stack and fake server removed.

## Steps

| ID | Step | Result | Notes |
|---|---|---|---|
| S0 | Enroll lab router through the wizard | PASS | host key shown, device Online |
| A1-A3 | Add Telegram destination (Find chat ID listed the chat), turn on Accept commands | PASS | |
| A4 | Allowlist chat with "Guest QR and temporary keys" | PASS, but see F1 | menu item only reachable by forced click |
| B1 | Status line counts the allowed chat | PASS after reload | stale right after adding, F5 |
| B2 | `/guestnetwork` with router opt-in off (default) | PASS | refused: "No device allows the bot..."; no SSID created |
| B3 | Toggle "Lab Router (router)" opt-in | PASS | default Off; DB `allow_create=t` |
| B4 | `/guestnetwork` creates the guest SSID | PASS | `Guest` on both radios in `uci` and `iw`, about 30 s; QR photo + caption sent |
| B5 | "Guest networks the bot made" list | PASS | "Guest on Lab Router · 24 h 0 min left", Remove now |
| B6 | Second create while one is live (cap 2) | NOTE | refused "A shared guest network already exists", F3 |
| B7 | Remove now, confirm, SSID gone | PASS | confirm dialog; device clear in about 5 s; retest E0 PASS with list empty and 0 live rows |
| B8 | Create again after remove | PASS (retest) | first try raced the remove (F7) |
| B9 | Stop all bot commands, confirm | PASS | network removed from device, "Bot commands are stopped", 0 live rows |
| B10 | Command refused while killed | **FAIL** | no reply; command ran after Resume, F2 |
| B11 | Resume bot commands | PASS | |
| B12 | Rate limit 5/h | PASS | 6th command dropped silently, no reply, nothing made |
| E1 | `expires_at` passed, per-minute loop removes it | PASS | removed within one minute (direct run; the scripted E1c row failed only because my back-date ran before the row existed) |
| E2 | Unused 4 h, tracking off (default) | **FAIL** | not removed in 4+ min, F4 |
| F2 | Unused 4 h, client tracking on (Map page toggle) | PASS | removed about 60 s after back-dating `last_seen_at` |
| E3 | 4 h rule keeps a network with a connected guest | NOT RUN | needs a real client joining the lab guest SSID |

## Findings

| ID | Severity | Scope | Finding | Evidence |
|---|---|---|---|---|
| F1 | **Major** | General (UI) | With one destination, the row "..." menu opens upward and is clipped by the card: only **Delete** shows; "Allowed chats" and "Turn off" are hidden behind the table header. Without "Allowed chats" a user cannot add a chat from the mouse. Fails the UI-reachability rule. | `designs/ui-v3/guest-bot/F1-actions-menu-clipped-1440-light.png` |
| F2 | **Major** | General (code) | Kill switch stops the pollers, so a command sent while killed gets **no reply** (the "turned off on this server" reply is never seen). Telegram keeps the message; after Resume the poller fetches it and, if under 2 min old, **creates the network**. Expected: refused. | `guest_bot.kill_switch` at 17:54:26, no command row, then network created at 17:55:31 right after Resume |
| F3 | Minor | General (code/docs) | Cap of 2 per device is unreachable: `guestNetworkInEffect` refuses a second one first, so at most one bot network exists. Text "already has two" never shows. Fix the check or the doc. | B6 |
| F4 | Minor | General (code) | 4 h unused rule needs the in-memory SSID-to-interface labels, which only exist after a client poll (client tracking on). With tracking off (default) only the 24 h maximum applies, but the reply promises "4 hours after the last guest leaves". Labels are lost on restart. | E2 vs F2 |
| F5 | Minor | General (UI) | Status line still says "0 chats are allowed" right after "Allow chat"; correct after reload. | first B1 run |
| F6 | Minor | General (UI) | Switch label text is not a click target (only the small switch). "24 h 0 min left" reads oddly. The bot card sits flush under the status callout (no 27 px gap) and above the destinations table it belongs with. At 390 the list row stacks fine. | screenshots 02, 03 |
| F7 | Minor | General (timing) | After Remove now the SSID leaves the router about 5 s before the row clears; a `/guestnetwork` in that window gets "A shared guest network already exists". | B8 first try |

Lab-specific: with a root password set, the AX23 stopped accepting key-only SSH (it accepted it while the password was empty). Test housekeeping only, not an app issue.

## Screenshots

`designs/ui-v3/guest-bot/`: `01-chat-allowed`, `02-opt-in-on`, `03-network-listed`, `04-killed`, each at 1440 and 390, light and dark (`-<width>-<theme>.png`), plus per-step shots (`001-B3.png`, `003-B7-confirm.png`, ...). Full-page 390 shots show the mobile tab bar mid-page; that is a capture artifact, not a layout bug.

## Not covered

Real Telegram; Discord; "Guest QR and temporary keys" role vs QR-only role refusal; E3 connected-guest keep; key text opt-in; restart persistence of pollers; `qr_only` chat refusal.
