package main

// wifiLinkUnlocked gates OB6 "Link by Wi-Fi" (docs/one-button-setup.md section 8). It is a
// compile-time constant, never read from the environment or the browser. While false the
// mesh apply, pre-check and preview routes are not registered; the read-only mesh view stays
// available so the UI can say "not supported yet". Claude flips it after the two-device lab
// step in docs/handoffs/lab-launch.md (L12).
const wifiLinkUnlocked = false
