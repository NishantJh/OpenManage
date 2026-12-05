package main

// vlan2Unlocked gates VLAN phase 2: V9 (opt-in mDNS reflector) and V10 (AP-local guest
// zone for a wireless-backhaul access point). It is a compile-time constant, never read
// from the environment or the browser. While false the new routes are not registered and
// every page behaves exactly as before. Opened after lab L6 passed (VLAN 40 apply, mDNS
// apply, undo race refused, sequential undos clean).
const vlan2Unlocked = true
