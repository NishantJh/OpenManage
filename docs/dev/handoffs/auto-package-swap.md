# Auto package swap in Simple mode

Rule (Nishant, 2026-12-03): in Simple mode OpenManage never asks technical package questions. Required package changes (wpad swap for mesh, SSL library, variants) happen automatically. OpenManage only checks free flash space, informs in plain words, and at most warns when the network is affected. Too little space: plain message, no swap. Backups before change and rollback stay. Expert may show details. Only truly extra/optional packages are asked.

## Done (this PR)
- `meshWpadCheck` picks the target build itself (majority SSL library, tie: openssl > wolfssl > mbedtls); no `target_choices`, no "Pick one SSL library" text. New `auto_swap` flag.
- `MeshWpadCard` has no picker; `simple` hides per-node "Change to" links.

## Design call (Nishant, 2026-12-03)
Install the full mesh-capable wpad (`wpad-mesh-openssl`, same build on every node) on every wireless device at add time (Add AP / first contact / router setup), so a swap never comes up later. Space check first; low space = plain message, device still added, Wi-Fi link/roaming features show "needs more free space". Simple: inform only. Swap slices below stay as the fallback for devices added earlier.

Lab facts (2026-12-03): AX23 had `wpad-basic-mbedtls`, router `wpad-openssl`; manual `apk del` old, `apk add wpad-mesh-openssl`, `/etc/init.d/wpad restart`, `wifi reload` worked on both. A locally fetched .apk failed UNTRUSTED, so PS0/PS1 must install from the feed (not the staged-file path `wifiSwapScript` uses today). Reports: docs/tests/lab-run-2026-12-02.md, -03.md.

## To do (slices, lab needed)
0. **PS0 install at add time**: add step to the add-device and setup flows: pick `wpad-mesh-openssl` unless the device already runs a full `wpad-mesh-*` (then keep its lib and make later nodes match it). Reuses PS1 engine + PS3 space gate; backup first; rollback as existing. Done when a freshly added AP reports a full mesh build in the store and the mesh pre-check is `ready` with no swap.
1. **PS1 engine**: let `wifi_package_upgrade*.go` take a wanted target (any wpad family -> `wpad-mesh-<lib>`, allowlist, never from request). Today `wifiPackageVariants` only maps basic/mini -> full of the same lib, and full builds return "nothing to upgrade". Done when: wpad-mbedtls -> wpad-mesh-openssl swap passes unit tests and lab.
2. **PS2 orchestrator**: when `auto_swap` and mode Simple, run PS1 on each differing node before mesh apply (`mesh_sae.go`, `setup_apply.go`, add-AP wizard mesh step), one at a time, backup first, existing rollback. Plain progress text. Done when mesh preview no longer ends as a blocker for a swappable node.
3. **PS3 space gate**: read free flash first (`wifiPackagePreSpace`); too low -> "Not enough free space on <name> to update Wi-Fi software. Nothing was changed." Never ask.
4. **PS4 Simple prompts**: the Simple path of `WifiPackageUpgrade.tsx` skips typed device name and the "also upgraded packages" checkbox (inform only; keep the Wi-Fi-restart warning because it impacts the network).
5. **PS5 audit** of other Simple flows that change packages or ask technical questions, each to verify: AP speed test (iperf3 install), SQM offer (sqm-scripts, tc), roaming 802.11k/v (`WifiUsteerCard`, usteer/nrsyncd install, "full wpad" wording), WPA3/OWE (`wpad` full check), Radius setup (manual `wpad-mbedtls` hint), `SoftwareSources`, `PackageRemovalCard`, `MaintenanceCard`, `BestPractice`, `FasterRoutingCard`, `IGMPSnoopingCard`. Rule per flow: required -> automatic + inform; optional -> ask in plain words; impacts network -> warn.
