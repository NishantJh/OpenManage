package main

// dfsUnlocked is the one compile-time gate for DFS outside auto channel
// (docs/handoffs/ext-dfs.md). While it is false the settings editor refuses DFS
// channels exactly as before. Claude flips it in its own one-line PR after the lab
// measures the radar-check (CAC) and fallback timings. Never read it from the
// environment or the browser.
const dfsUnlocked = false
