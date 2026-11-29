# DFS channels, handoff for DeepSeek (2026-11-25)

Owner wants DFS before launch. Today: auto channel has an admin switch `allow_dfs` (off) and works; the settings editor refuses DFS (`apply_health.go:348 dfsChannelGuard`, called at `config_change_batch.go:396`); advisor, mesh, VLAN SSID and setup profiles refuse DFS by design. Lab timings (CAC wait, radar fallback) are **not measured yet**. So: code lands **dark** behind one compile-time constant, Claude runs the lab, then flips it. Rules: [ext-round-12.md](ext-round-12.md) "Base rules" 1-9 and [ext-launch-deepseek.md](ext-launch-deepseek.md) "Extra rules" 1-6. Another DeepSeek agent works D1-D4 there; no shared files except `wifi_radar.go` (read only here) and docs.

## Hard rules for DFS
1. Moving a radio to DFS drops its clients for about 60 s. Needs the existing client-drop opt-in (editor tickbox / auto channel acknowledge). No opt-in, no apply.
2. SSIDs and passwords never change. Weather-radar channels 120-128 stay refused always. A channel the device reports `unavailable` (radar non-occupancy) or unreadable state: refused (fail closed).
3. Mesh (`mesh_sae.go`), VLAN SSID (`vlan_ssid.go:139`), setup profiles, advisor planner (`wifi_advisor_apply.go:410`) **stay non-DFS**. Do not touch them. Their copy keeps "non-DFS".
4. Radar after we set it: hostapd moves the radio itself. OpenManage never fights it: no auto-revert, no nightly reset. It records the event (existing R12) and the advisor warns.
5. Master gate: `const dfsUnlocked = false` in one new file `cmd/openmanage/dfs_gate.go`. While false, behaviour is **identical to today** (refusals, texts, UI). Tests cover both values. Claude flips it after the lab. Never read it from env or the browser.

## Order
DFS1 -> DFS2 -> DFS3. One PR each, branch `ext/dfs-<function>`.

## DFS1. One DFS rule, editor gate (backend)
- Files: `autochannel/plan.go:86 StaticDFS`, `advisor/advisor.go:16 DFSChannel`, `apply_health.go:329-358`, `config_change_batch.go:396,921`.
- Fix: (a) one DFS channel list in `autochannel` (5 GHz 52-144 as today); `advisor.DFSChannel` and `dfsChannelItem` call it (today three copies: 52-144 vs 52-64+100-144). (b) `dfsChannelGuard` takes `allowDFS` (the stored `wifi_auto_channel_settings.allow_dfs`, same admin switch as auto channel, read from the store, no SSH) and `dfsUnlocked`. Locked or switch off: today's message, plus "turn on DFS in Wi-Fi > Channels" when only the switch is off and unlocked. On: refuse weather 120-128; refuse when the live channel list (already read at preview, `radioListMessage`) says that channel is `unavailable`, not allowed, or unreadable; width must fit (`autochannel.Usable` rules, call it, do not copy). (c) Preview text lists the radio, the clients that will drop (count only) and "about 1 minute silent", and requires the client-drop opt-in.
- Done when: table tests (locked, unlocked+off, on+usable, on+unavailable, on+weather, on+unreadable, width 80/160 over a weather channel, 2.4 GHz never DFS); no change in output with `dfsUnlocked=false` (golden test of the old message); `docs/wifi.md` DFS section, `docs/settings-full.md` §5.6 and decision 4 updated in place.

## DFS2. CAC-aware apply and health (backend)
- Files: `staged_apply.go:39-73,326` (`NoHealth`, `Rollback`), `config_change_batch.go:921`, `apply_health.go` (radio BSS check), `wifi_package_upgrade.go:622-640` (existing `settle`, 152 s, as model).
- Today a DFS batch sets `NoHealth` so the radio is not judged. Replace for DFS batches (only when unlocked): `Rollback` = a named const (start 180 s, Claude tunes after lab; one place); health step polls the BSS state on that radio (`ubus call hostapd.<ifname> get_status` or `hostapd_cli status`: state `DFS` = still checking, `ENABLED` = up) every 4 s until `ENABLED` or window minus 20 s margin. `ENABLED` on the requested channel: confirm as normal. `ENABLED` on another channel (hostapd moved after radar): confirm, report "Radar moved this radio to channel N", record via existing `ingestRadar`. Never `ENABLED`: no confirm; the device rolls back to the old channel by itself; report "radio did not come up on channel X within N s, restored old channel", audit line. Other radios of the same device must stay `ENABLED` the whole time (existing apply_health check); any drop there rolls back at once.
- Keep management reachability check (fresh SSH) as today; a DFS change on the radio carrying the only path to the server is refused (existing rule, add a test).
- Done when: fake-router tests for DFS->ENABLED after 60 s, ENABLED on another channel, never ENABLED (rollback), other radio drops, SSH lost; rollback const used once; with `dfsUnlocked=false` nothing changes; `settings-full.md` §5.6 and L0d row updated in place; `device-data.md` says what is read (BSS state is volatile, nothing new stored).

## DFS3. Switch, picker and copy (UI, Simple and Expert)
- Files: `web/src/components/AutoChannel.tsx:20,51,162-165` (switch + copy), device Settings channel picker (`DeviceSettings.tsx` and the settings catalog channel option), `web/src/outcomes.ts:39` glossary, `web/src/demo.ts`.
- Fix: while locked (API tells it: add `dfs_unlocked` bool to `GET` of the auto channel settings, field only added), the UI is exactly today's. Unlocked: the one admin switch "Allow DFS channels" in Wi-Fi > Channels now also governs the editor; the channel picker lists DFS channels with a "radar check, about 1 min" badge only when the switch is on, otherwise hidden in Simple and disabled with reason in Expert. Apply card shows the countdown ("Checking for radar, 40 s") from the DFS2 poll, and the plain result lines from DFS2. Simple: one guided card, no jargon beyond the existing "DFS" glossary tip. Mesh card keeps "non-DFS".
- UI rule: real side-by-side mockup|build (1440 and 390, light and dark, Simple and Expert, `?stress`) in Library `designs/ui-v3/dfs/`, empty "Differs from mockup" list. Mockup first; ask nothing, follow `docs/ui-redesign.md` styles.
- Done when: component tests for locked and unlocked states; layout-guard run locally; `docs/ui.md`, `docs/ui-redesign.md`, `docs/wifi.md` updated in place; `plan.md` one line.

## Lab steps (Claude, after DFS2 merges; ONE lab run at a time)
1. AX23 (lab, 192.168.2.3, key LAB_Hall unchanged) 5 GHz: set channel 100 through the editor, record apply -> `DFS` -> `ENABLED` seconds, clients dropped and back; repeat twice. Same on the R5S radio only if it has 5 GHz and the owner OKs (main router: ask first).
2. Confirm `ubus hostapd.<if> get_status` / `hostapd_cli status` state words on 23.05, 24.10, 25.12.
3. Radar fallback: if the driver offers a debugfs radar simulator use it; else read `logread | grep DFS-RADAR` for a real event. Check hostapd picks a new channel, OpenManage does not fight it, the event shows in the Channels card, advisor warns.
4. Non-occupancy: after a radar event the channel reads `unavailable`; the editor refuses it.
5. Failure path: unplug the check (set a channel the regdomain forbids) and prove the rollback restores the old channel inside the window.
6. Set the rollback const from step 1 (CAC + 60 s margin), flip `dfsUnlocked = true` in its own one-line PR, update docs "DFS refused" lines in place (`roadmap.md:96`, `ui.md`, `ui-redesign.md`, `settings-full.md`, round-12 base rule 5 text), keep mesh/VLAN/setup/advisor wording.

## Report
`DFSn: PR link, commit hash, gate output, what the lab run must check.`
