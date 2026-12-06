package main

// apOnlyUnlocked gates AP-only mode (docs/ap-only-mode.md, slices AO0-AO3). It is a
// compile-time constant, never read from the environment or the browser. While false
// every install stays in router mode exactly as today: no new route answers, no new
// field changes behaviour, and the first-run question is ignored. Opened 2026-12-06 after the AX23 and router lab UI run (sweep, lease import, mode). Flipped after
// the lab step in docs/handoffs/lab-launch.md.
const apOnlyUnlocked = true
