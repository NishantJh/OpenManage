package main

// guestBotCreateUnlocked gates E4, the bot command that creates a guest network
// (docs/dev/design/guest-wifi.md). It is a compile-time constant, never read from the
// environment or the browser. Opened 2026-12-06 after the lab tested it through the web UI
// (docs/tests/guest-bot-ui-e2e-2026-12-06.md): opt-in per device (Settings > Notifications),
// kill switch, list with Remove now, 24 h and 4 h expiry, rate limit.
const guestBotCreateUnlocked = true
