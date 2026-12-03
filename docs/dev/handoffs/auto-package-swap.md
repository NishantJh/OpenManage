# Auto package swap in Simple mode

Rule (Nishant, 2026-12-03): in Simple mode OpenManage never asks technical package questions. Required package changes (wpad swap for mesh, SSL library, variants) happen automatically. OpenManage only checks free flash space, informs in plain words, and at most warns when the network is affected. Too little space: plain message, no swap. Backups before change and rollback stay. Expert may show details. Only truly extra/optional packages are asked.

## Done (this PR)
- `meshWpadCheck` picks the target build itself (majority SSL library, tie: openssl > wolfssl > mbedtls); no `target_choices`, no "Pick one SSL library" text. New `auto_swap` flag.
- `MeshWpadCard` has no picker; `simple` hides per-node "Change to" links.

## Design call (Nishant, 2026-12-03)
Install the full mesh-capable wpad (`wpad-mesh-openssl`, same build on every node) on every wireless device at add time (Add AP / first contact / router setup), so a swap never comes up later. Space check first; low space = plain message, device still added, Wi-Fi link/roaming features show "needs more free space". Simple: inform only. Swap slices below stay as the fallback for devices added earlier.

Lab facts (2026-12-03): AX23 had `wpad-basic-mbedtls`, router `wpad-openssl`; manual `apk del` old, `apk add wpad-mesh-openssl`, `/etc/init.d/wpad restart`, `wifi reload` worked on both. A locally fetched .apk failed UNTRUSTED, so PS0/PS1 must install from the feed (not the staged-file path `wifiSwapScript` uses today). Reports: docs/tests/lab-run-2026-12-02.md, -03.md.

## Built (dark-safe, lab pending)
- PS1: `wifiVariantFor(manifest, want)`, `wifiSwapAllowed` (one allowlist: basic/mini -> full same lib, any wpad -> `wpad-mesh-*`). API: optional `target` (query on preview, body on start), `auto`. Unit tests only; staged-file install path unchanged (lab 2026-12-03: a hand-fetched local .apk was UNTRUSTED, the job already passes `--allow-untrusted` for staged files, confirm in lab, else switch to feed install).
- PS2: `AutoWpadSwap` ("Update now", one click, one AP at a time via the same job: backup, rollback, read-back) in the Link by Wi-Fi flow when `auto_swap`.
- PS3: low flash or /tmp gives `wifiNoSpaceMessage`, nothing changed.
- PS4: `WifiPackageUpgrade simple`: no typed name, no apply-now tick, extra packages inform-only; keeps the Wi-Fi restart tick (affects the network).
- PS0: `WpadAtAdd` on the Add AP wizard step 3: reads the AP, leaves a full `wpad-mesh-*` alone, else offers "Install now" for `wpad-mesh-openssl` if there is room, or informs when there is not.
- PS5 partly: AP speed test install (no typed name, no package name in Simple), SQM offer package line (plain in Simple). Network-impact ticks (Wi-Fi restart, internet pause, link busy) stay.

- PS5 done: Roaming package note and usteer 802.11k/v label + tick are plain in Simple (network-impact tick kept).
- Audited, no change: `IGMPSnoopingCard` (Expert only), `PackageRemovalCard` (Advanced firmware view, user-started), `MaintenanceCard`, `BestPractice` (only network-impact ticks).
- Router (his ask: ALL wireless devices): the job accepts a router only with a mesh `target` (`wifiRouterRefusal` still stands for the plain R1b upgrade). `WpadAtAdd` shows on the router's Updates tab; a router without radios fails the "Wi-Fi is up" check and shows nothing. The swap only replaces the wpad package and reloads Wi-Fi; WAN/PPPoE config is never touched (default route via `pppoe-wan` counts as wired). Plain note: "the internet connection is not changed" - confirm in lab. `RadiusSetupSteps` manual SSH steps are opt-in RADIUS (off by default).

## Still to do
- Lab (ask coordinator first, L12 holds it). AX23 and lab router are already `wpad-mesh-openssl` (manual swap 2026-12-03), so first swap back to basic, then run PS0/PS1/PS2 through the app; low-space case needs a fake or a full overlay.
- Router lab proof: Wi-Fi blip only, WAN stays up.
