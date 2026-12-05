package main

// guestBotCreateUnlocked gates E4, the bot command that creates a guest network
// (docs/guest-wifi.md). It is a compile-time constant, never read from the environment or
// the browser. While false the command answers "turned off" and the opt-in routes are not
// registered; Lab L7 passed 2026-12-05 (headless), but the opt-in routes have no web UI yet: stays closed until the UI exists and the lab tests it through the UI.
const guestBotCreateUnlocked = false
