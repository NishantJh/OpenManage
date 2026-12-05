package main

// guestBotCreateUnlocked gates E4, the bot command that creates a guest network
// (docs/guest-wifi.md). It is a compile-time constant, never read from the environment or
// the browser. While false the command answers "turned off" and the opt-in routes are not
// registered; Claude flips it after the lab step in docs/handoffs/lab-launch.md (L7 kill switch and undo failed 2026-12-05; retest pending).
const guestBotCreateUnlocked = false
