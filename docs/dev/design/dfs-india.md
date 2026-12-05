# DFS for India (country IN)

Status: design, 2026-11-29. **IN4 and options C/D superseded 2026-12-04 by [dfs-global](dfs-global.md)** (all countries); IN1-IN3 stay. Owner wants DFS to work for India users. IN1-IN3 built dark behind `dfsUnlocked` (PR #893); IN4 waits for the rule text and the owner's region pick. Related: ext-dfs (DFS1-3, dark behind `dfsUnlocked`), [wifi](wifi.md).

## 1. Problem

Lab L2 (AX23, mt7915, OpenWrt 25.12.6, country `IN`): `iw reg get` shows `country IN: DFS-UNSET`. hostapd `start_dfs_cac()` failed (-1). The radio never came up on channel 100. The apply rolled back and restored channel 48. Channel 100 is allowed in the channel list (`iw phy info` shows it with a radar flag), so OpenManage's list guard passes it. The device cannot use it.

Two separate defects:

1. **No DFS region for IN.** DFS channels exist for India but the kernel has no radar-detection rules to apply, so cfg80211 refuses a CAC.
2. **OpenManage waits for a result that cannot come.** The apply HTTP call dropped after about 150 s while the DFS window is 180 s (route timeout 90 s). See section 6.

## 2. Cause, with sources

- The `country IN` block in `wireless-regdb` lists 5250-5350 and 5470-5725 MHz with the `DFS` flag but has no `DFS-ETSI` / `DFS-FCC` / `DFS-JP` region tag. The kernel prints that as `DFS-UNSET` and does not do radar detection (so DFS channels cannot start). Source: a 2025 India patch shows the block as `(5250 - 5350 @ 80), (24), DFS` and `(5470 - 5725 @ 160), (24), DFS` ([patch](https://lists.infradead.org/pipermail/wireless-regdb/2025-July/001756.html)).
- Maintainers do not know which region India follows: [2024-07 thread](https://lists.infradead.org/pipermail/wireless-regdb/2024-July/001553.html) ("what about the DFS region?"). The 2023 update added the DFS flags only ([2023 thread](https://lists.infradead.org/pipermail/wireless-regdb/2023-April/001427.html)).
- Same symptom reported by OpenWrt users: [India DFS regulations](https://forum.openwrt.org/t/are-the-dfs-regulations-for-india-up-to-date/148827), [DFS and 160 MHz with country IN](https://forum.openwrt.org/t/dfs-channels-and-160mhz-with-country-code-in/246509). `IN` is on the known-broken list in the 25.12 release-candidate thread.
- The rule text is India's G.S.R. 1048(E), 22 Oct 2018 (licence exemption in 5 GHz). **Read 2026-12-05 ([G.S.R. 1048(E)](https://indiacode.ecourtsindia.com/rules/the-use-of-wireless-access-system-including-radio-local-area-network-b289ae20/) (gazette PDF read 2026-12-05, Extraordinary No. 754, 18 Oct 2018, published 22 Oct 2018)):** DFS and/or TPC is mandatory in 5250-5350 and 5470-5725 MHz (TPC not needed under 500 mW e.i.r.p.); 24 dBm conducted or 11 dBm + 10 log B, 11 dBm/MHz PSD for 6 dBi antennas, less above. It does **not** name ETSI EN 301 893, FCC or any radar pattern or threshold; ETSI appears only for safety in rule 7(2). See dfs-global §3 for all bands and limits. Section 8 step 1 is done; region chosen 2026-12-05: DFS-ETSI (TEC ER TEC5943418, see dfs-global §3).
- Licence: wireless-regdb is ISC (OpenWrt `package/firmware/wireless-regdb`, `PKG_LICENSE:=ISC`). OpenWrt installs it as `/lib/firmware/regulatory.db` with no signature. No GPL code is involved in any option below.
- Not yet verified (lab, section 8): the running kernel accepts an unsigned replacement `regulatory.db`; how it is reloaded (reboot or module reload).

## 3. Options

| | What | Pros | Cons |
|---|---|---|---|
| **A. Detect and refuse early** | At preview read `iw reg get`. If the radio's country shows `DFS-UNSET`, refuse DFS channels at once with a plain message. | Always right, no regulatory claim, no device change. Stops a 180 s wait and rollback. | DFS still does not work for India. |
| **B. Upstream patch** | Send a `country IN` patch adding the right DFS region once the rule text confirms it. OpenWrt picks it up in a later regdb release. | The only real fix for everyone, nothing for us to maintain. | Slow, not in our control, maintainers have asked and not decided. Old firmware never gets it. |
| **C. Patched regdb from OpenManage** | User-started "Fix India DFS" step: write a `regulatory.db` built from upstream (ISC) with the DFS region set for IN, then reboot. Reverts to the stock file in one click. | Works on devices already installed, any release. | Our file overrides a regulator database: wrong region = illegal radar behaviour. Package upgrade of `wireless-regdb` overwrites it. Needs reboot (about 1 min dropout). Needs lab proof the kernel accepts it. |
| **D. Custom firmware with patched regdb** | OpenManage firmware builds (ASU) include the patched `wireless-regdb`. | Survives upgrades, one flash. | Needs the self-hosted ASU mode (not built). Tied to the flash flow. Overkill for one data file. |
| **E. Use another country code** | Tell users to set e.g. PA. | none | Changes power limits and bands, can be illegal. **Rejected**, never suggested by OpenManage. |

## 4. Recommendation

1. **Ship A now.** Small, safe, lab-proven in one step. Also fixes the 180 s hang for any country whose DFS state is unset.
2. **Start B in parallel** once the rule text is confirmed (section 8, step 1). Docs and a draft patch only; the user (not Claude) sends it.
3. **Build C as an opt-in expert step after B has no answer**, not before the owner picks the region. **Needs his decision (section 9).**
4. D later, only if self-hosted ASU ships anyway.

## 5. Slices (handoffs for outside agents)

One PR each, branch `ext/dfs-india-<function>`. Rules as in ext-dfs: lands dark behind the existing `dfsUnlocked`, SSIDs and passwords never change, firmware and reboots only user-started.

### IN1. Read the DFS region (backend)
- Files: `acInfoOperation` (fixed read; add `iw reg get` output in the same read), `parseACScan`, `cmd/openmanage/apply_health.go` (`radioListMessage`, `dfsChannelGuard`).
- Fix: parse `iw reg get` into a typed per-phy field `DFSRegion` (`ETSI`, `FCC`, `JP`, `UNSET`, `unknown`). Store it with the other radio facts (see `docs/dev/device-data.md`, bucket for channel scan; volatile, no new table if the scan bucket already holds per-phy rows). `dfsChannelGuard` refuses when the radio's `DFSRegion` is `UNSET` or `unknown` (fail closed) with: "this device's country (IN) has no radar rules in its regulatory database, so DFS channels cannot start; pick a channel from 36 to 48 or 149 to 165". Same refusal in auto channel (`autochannel` already skips DFS unless allowed; when allowed and UNSET it must also skip, with a line on the Channels card).
- Done when: table tests (IN unset, DE etlsi, US fcc, unreadable); with `dfsUnlocked=false` nothing changes; `docs/dev/design/wifi.md`, `docs/dev/device-data.md` updated in place.

### IN2. Plain India message (UI, Simple and Expert)
- Files: `web/src/components/AutoChannel.tsx`, device Settings channel picker, `web/src/outcomes.ts`, `web/src/demo.ts` (`?stress` demo with an IN device).
- Fix: when the API says a radio has no DFS rules: Simple hides the DFS switch effect and shows one calm line "DFS is not available with your country setting. A fix is planned." (no jargon, no blame). Expert shows the DFS-UNSET fact and the reason; DFS channels disabled with that reason. No raw `iw` text in the UI. Link to the fix card once IN4 exists.
- UI rule: mockup|build side by side in Library `designs/ui-v3/dfs-india/`, empty "Differs from mockup" list.

### IN3. Apply returns at once (backend, the 150 s bug)
See section 6.

### IN4. Patched regdb step (backend + UI, only after the owner picks option C and the region)
- Typed fixed operations only (no shell field): read current `regulatory.db` hash and package version; write `/lib/firmware/regulatory.db` from a file OpenManage builds (generated from upstream `db.txt`, ISC notice kept, IN block gets the chosen region tag, nothing else changed); keep the original as `regulatory.db.orig`; "Undo" restores it.
- Safe-change rules: preview with the exact diff of the IN block, backup, user confirms by typing the device name, then a reboot the user starts. Never automatic, never on a device in an uplink/mesh role without the usual reachability check.
- Health: after reboot `iw reg get` must show the chosen region for IN; else restore the original and report.
- Re-check on every poll: if a `wireless-regdb` upgrade replaced the file, show "India DFS fix was removed by an update" with a one-click reapply (never silently).
- Ships only with the owner's chosen region, the cited rule text in the preview, and a plain line that the fix follows India's published rule.

## 6. The 150 s apply drop

The route waits for the whole apply. A DFS apply is up to `dfsRollbackSeconds` (180 s) plus the confirm and read-back steps. The route timeout is 90 s and the client drops at about 150 s, so the user sees a failure while the device is still checking radar, then rolling back.

Fix (IN3):
- DFS applies (and any batch whose window is over 60 s) return `202` with the change id right after the first device write. The browser polls the existing change status (it already shows states for staged applies) until `confirmed`, `rolled_back` or `failed`. The server keeps working on a context detached from the request (`context.WithoutCancel`, as `recordRadarAfterApply` already does) with its own deadline of window + 60 s.
- Window constant stays one place (`dfsRollbackSeconds`). Do not raise the route timeout globally.
- Progress text for the card comes from the health poll ("Checking for radar, 40 s") as DFS3 planned.
- Done when: fake-router test where the apply takes 170 s (fake clock) and the HTTP call returns immediately; status poll shows the final state; client disconnect mid-apply does not abort or leave a half applied change; `docs/api.md` route and `docs/dev/settings-full.md` §5.6 updated in place.

## 7. Hard rules

- SSIDs and passwords never change. Clients are never dropped without the existing opt-in.
- Never suggest another country code (option E).
- Weather-radar channels 120-128 stay refused. Mesh, VLAN SSID, setup profiles and the advisor stay non-DFS.
- A regulator-data change (IN4) is user-started, shown as a diff, undoable, and never on by default.

## 8. Lab steps (one lab run at a time; the lab AX23 is the only one)

Docs-only PR: none of these ran. Order after the owner picks.
1. (Desk, no device) **Done 2026-12-05.** G.S.R. 1048(E) read: DFS and/or TPC mandatory, no radar standard named (section 2). Next: owner asks WPC/TEC which radar standard applies, or accepts ETSI as a labelled assumption.
2. After IN1 merges: read `iw reg get` on the AX23 and the R5S (read-only); both should show `DFS-UNSET` for IN; a DE-set device shows `DFS-ETSI`. Check preview refuses channel 100 at once.
3. Before IN4 (only if option C): on the AX23 copy `/lib/firmware/regulatory.db` aside, install the patched file, learn whether `iw reg reload`/module reload is enough or a reboot is needed, and whether an unsigned file loads on 25.12 (`dmesg | grep regulatory`). Then channel 100 through the editor: record apply -> `DFS` -> `ENABLED` seconds, CAC length, clients dropped and back (this is also ext-dfs lab step 1, run it once for both).
4. Restore the original file, reboot, confirm `DFS-UNSET` returns (undo proof).
5. Check the main router (R5S): ask first.

## 9. Done when

- A: an India device refuses DFS at preview in under a second with the plain message; no rollback, no 180 s wait.
- B: patch text agreed with the owner and sent upstream by the owner; link recorded here.
- C (if picked): lab step 3-4 pass; undo works; update-overwrite warning proven.
- IN3: a 180 s apply no longer drops the HTTP call.

## 10. Owner decisions

1. Build option C (patched regdb on the device, opt-in) after A, or wait for upstream only?
2. If C: which DFS region for India. The gazette (read 2026-12-05) names no radar standard, but TEC ER TEC5943418 accepts ETSI EN 301 893 or FCC 15.407. **Decided 2026-12-05: DFS-ETSI** (owner-supplied research; TEC site not verified by us). WPC/TEC query is optional confirmation.
