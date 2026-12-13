package main

// ledStatusUnlocked gates the status light (docs/dev/design/led-status.md). It is a compile-time
// constant, never read from the environment or the browser. While false the routes are not
// registered, the poll never writes a light and no page shows the card. It opens after the lab
// UI run on a router and an AP passes.
const ledStatusUnlocked = false
