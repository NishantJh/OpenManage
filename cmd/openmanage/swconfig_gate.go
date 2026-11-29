package main

// swconfigUnlocked gates V8 swconfig support (docs/vlans.md). It is a compile-time
// constant, never read from the environment or the browser. While false the Network page
// keeps saying "not supported" and the V2 plan refuses swconfig devices; the pure planner
// and its fixtures are built and tested, ready to wire after a lab device proves the CPU
// port and port numbering. Claude flips it after the lab step in
// docs/handoffs/lab-launch.md.
const swconfigUnlocked = false
