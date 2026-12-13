package main

// wolUnlocked gates Wake on LAN (docs/dev/design/addresses.md B4). It is a compile-time
// constant, never read from the environment or the browser. While false the routes are not
// registered and Addresses does not show the Wake button. Flipped only after the lab UI pass.
const wolUnlocked = false
