package main

// geoBlockUnlocked gates network-wide country blocking (docs/dev/design/geo-block.md).
// It is a compile-time constant, never read from the environment or the browser. While
// false the routes are not registered and the UI says the feature is still in lab
// testing. Flip it after the lab row in docs/dev/testing.md passes.
const geoBlockUnlocked = false
