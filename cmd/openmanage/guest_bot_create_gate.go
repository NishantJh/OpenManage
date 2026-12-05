package main

// guestBotCreateUnlocked gates E4, the bot command that creates a guest network
// (docs/guest-wifi.md). It is a compile-time constant, never read from the environment or
// the browser. While false the command answers "turned off" and the opt-in routes are not
// registered; Opened 2026-12-05 after lab L7 PASS (create, undo, kill switch, rate limit, opt-in refusal).
const guestBotCreateUnlocked = true
