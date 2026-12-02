package main

// apSpeedUnlocked gates the AP-to-AP speed test (docs/dev/design/ap-speed-test.md). It is a
// compile-time constant, never read from the environment or the browser. While false the
// routes are not registered and no page shows the card. Claude flips it after the lab step
// in docs/dev/launch-checklist.md (L16).
const apSpeedUnlocked = false
