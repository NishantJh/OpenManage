package main

// liveFlowsUnlocked gates B3a live connections (docs/bandwidth.md). It is a compile-time
// constant, never read from the environment or the browser. While false the route is not
// registered and the usage answer says live connections are off; Claude flips it after
// the lab step in docs/handoffs/lab-launch.md.
const liveFlowsUnlocked = false
