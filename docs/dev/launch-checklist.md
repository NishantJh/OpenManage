# v1 launch checklist (2026-12-02)

Part of the plan · lab rows: [lab-launch](handoffs/lab-launch.md) · detail: [roadmap](roadmap.md)

Rule (owner, 2026-11-25): before launch finish UI leftovers, Map, VLAN phase 2, E4, OB3-OB6, B3, PWA, AO0-AO7, DFS and the lab steps. Not v1: RADIUS extras C5-C7 (lab L13, L14), full settings L0-L24 (paused), Go test speed phases 3-4. Held features are built but dark; a gate flips only after its lab row passes. No dates: order only.

## State 2026-12-02
- Built and merged, dark: VLAN V8-V10, B3a/B3b, E4, AO0-AO7 + easy AP setup (AE1-AE4), OB3-OB6, DFS + India IN1-IN3, mesh join MJ1-MJ3, mesh apply LM1-LM4, Map M1-M6, PWA, Go test speed phase 2.
- `guestBotCreateUnlocked` OPEN 2026-12-06: lab UI e2e passed (opt-in, create, list, Remove now, kill switch, 5/h, 24 h and 4 h expiry); F1 menu clip and F2 late-run-after-resume fixed. Real Telegram not tested (fake server); 4 h keep-with-guest (E3) not run.
- Gates open 2026-12-03 (lab PASS): `wifiLinkUnlocked` (L12), `apSpeedUnlocked` (L16), `liveFlowsUnlocked` (L5). Map has no gate (live).
- Gates closed (checked against `cmd/openmanage/*_gate.go`, 2026-12-06): `routerSetupUnlocked`, `swconfigUnlocked`. Open: `vlan2Unlocked` (2026-12-06), `guestBotCreateUnlocked` (2026-12-06), `apOnlyUnlocked` (2026-12-06), `dfsUnlocked` (2026-12-05), `sqmUnlocked` and `meshJoinUnlocked` (2026-12-03). `vlan2Unlocked` opened: lab UI e2e + retest 2026-12-06 pass (V9 apply/Undo, V10 on a cabled AP with DHCP LAN); V10 on a real Wi-Fi-linked AP and a guest client NOT tested.
- Lab 2026-11-29: L2 FAIL (India DFS), L4 FAIL, L11 FAIL, L3 PASS; L12 PASS with bugs (2026-12-01); L1 steps 4 and 9, L5-L10, L15 not run.
- Open PRs: #897 (VLAN follow-ups, ours), dependabot #906-#908, old draft #21.

## 1. Code left (parallel, no lab)
| Owner | Work | Handoff |
|---|---|---|
| DeepSeek | LB1-LB7 lab bugs (rotate-key digest, log tail, C3p sender, SQM section, package list in refresh, speed test kept, nft counters) | [ext-lab-bugs-2026-11-29](handoffs/ext-lab-bugs-2026-11-29.md) |
| Neon | N2 Wi-Fi quality word (QS3) + Expert drawer (QS4) | [ext-launch-neon](handoffs/ext-launch-neon.md) |
| Neon | N3 Expert "Check connections" button (after LB3 merged, else the probe says "no sender") | [ext-launch-neon](handoffs/ext-launch-neon.md) |
| Neon | NB4 UX12/UX11/UX15 leftovers (banners, titles, wording, guard baseline 230) | [ext-launch-neon-2](handoffs/ext-launch-neon-2.md) |
| Claude | #897 review/merge; ext PR reviews; dfs-global G0-G5 (replaces IN4) | this file |

## 2. Lab (Claude, ONE run at a time; ask before any device write)
Order, each after its code lands:
1. L4 repeat: LB1 (restore after rotate-key), LB3 (C3p finds AX23 port), QS2.
2. L11 repeat: LB4-LB6 (SQM apply, tuner) -> `sqmUnlocked` flipped (PASS 2026-12-03).
3. L12 repeat: LM1-LM4 + LB5 -> flip `wifiLinkUnlocked`, then `meshJoinUnlocked` (Add-wizard join PASS 2026-12-03, flipped).
4. L2: dfs-global §8 (L2a country DE first, can flip `dfsUnlocked`; L2b regdb update after G3; L2c IN after G4 + O2).
5. L8: AP-only + easy AP setup (AE1-AE4); needs a fresh unenrolled AX23-class device (the lab AX23 reset is the only one).
6. L6: V9 mDNS and V10 guest zone PASS through the UI 2026-12-06 (`vlan2Unlocked` open; real Wi-Fi backhaul AP untested); V8 swconfig has no device, so `swconfigUnlocked` stays closed.
7. L10: OB3 router setup on the lab VM router (VM was offline 2026-11-29).
8. L7: E4 bot guest (needs bot token). L15 leftovers.
9. L16: AP-to-AP speed test (iperf3 first-time install on two lab devices, wired + Wi-Fi link) -> flip `apSpeedUnlocked`.
10. L5: B3 live connections on the main router (owner at desk, OK).
10. L1 steps 4, 9: need a tested switch recipe from the owner.
11. L9: phone + PWA on the deployed build (after prod deploy).

## 3. Owner (Nishant)
- Prod deploy of current main (unblocks L9).
- DFS: decisions O1-O3 in [dfs-global](design/dfs-global.md#9-owner-decisions) (O2 = G.S.R. 1048(E) read 2026-12-05: no radar standard named; owner picks region).
- Telegram bot token (L7). Switch recipe OK (L1). Main-router OK + desk time (L5, L10 replace). A spare device for L8.
- License: terms final (no lawyer, his call 2026-12-03; another agent checks). Placeholders filled.

## 4. Release (after sections 1-3, when owner says release-ready)
1. Gates flipped for every row that passed; closed gates named plainly in the docs.
2. Public-readiness pass: secret and history scan, placeholders gone, README install path tested on a clean host.
3. Repo public; GHCR package public + cosign verify (operations).
4. Release tag `vX.Y.Z` from main (publish-image workflow); Windows-native `.exe` built on the owner's PC.
5. Promo video last.
