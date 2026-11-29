package main

// sqmUnlocked gates OB4 (SQM offer) and OB5 (SQM tuner) from docs/one-button-setup.md
// section 7. It is a compile-time constant, never read from the environment or the browser.
// While false the SQM routes are not registered and every page behaves exactly as before.
// Claude flips it after the lab step in docs/handoffs/lab-launch.md (L11). SQM Auto stays
// off even when the gate is open.
const sqmUnlocked = false
