package main

// dfsUnlocked is the one compile-time gate for DFS outside auto channel
// (docs/handoffs/ext-dfs.md). While it is false the settings editor refuses DFS
// channels exactly as before. Opened 2026-12-05 after lab L2a (AX23, country DE,
// channel 100: CAC and DFS apply passed; country IN is refused cleanly while its radar rules
// are missing, see dfs_rules_fix.go). Never read it from the
// environment or the browser.
const dfsUnlocked = true
