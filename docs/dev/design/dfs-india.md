# DFS for India (country IN)

Status: 2026-11-29, updated 2026-12-05. Options C and D and IN4 are superseded by [dfs-global](dfs-global.md) (all countries). IN1 to IN3 built dark behind `dfsUnlocked`. Owner decision 2026-12-05: DFS-ETSI for India. Related: [wifi](wifi.md).

## Facts that hold

- Lab (AX23, mt7915, OpenWrt 25.12.6, country `IN`): `iw reg get` shows `DFS-UNSET`. Channel 100 is listed with a radar flag, but hostapd CAC fails. The apply rolled back to channel 48.
- Cause: the `country IN` block in `wireless-regdb` has the DFS flag but no `DFS-ETSI`, `DFS-FCC` or `DFS-JP` region. The kernel has no radar rules, so DFS channels cannot start. Upstream maintainers have not decided which region India follows.
- Rule text: G.S.R. 1048(E), 18 Oct 2018 (gazette read 2026-12-05). DFS and/or TPC mandatory in 5250-5350 and 5470-5725 MHz (TPC not needed under 500 mW e.i.r.p.). It names no radar test standard. The owner's research (TEC ER TEC5943418) accepts ETSI EN 301 893 or FCC 15.407; we have not verified the TEC site ourselves.
- `wireless-regdb` is ISC licensed. No signature check on `regulatory.db`.
- Not yet verified in the lab: whether the kernel accepts a replacement `regulatory.db`, and how it reloads.

## Two defects

1. No DFS region for IN. DFS channels exist but cannot start.
2. The apply HTTP call dropped after about 150 s while the DFS window is 180 s. See the wait fix below.

## Options

| | What | Verdict |
| --- | --- | --- |
| A. Detect and refuse early | Read `iw reg get`; refuse DFS channels with a plain message | Shipped (IN1, IN2). Always right, no device change |
| B. Upstream patch | Send a `country IN` patch once the rule text is confirmed | Owner sends it. Draft only |
| C. Patched regdb from OpenManage | Opt-in user step, write a regdb with IN's DFS region, reboot, one-click revert | Not built. Owner must pick the region (DFS-ETSI chosen 2026-12-05). Needs lab proof |
| D. Custom firmware | Patched regdb in self-hosted ASU builds | Later, only if ASU mode ships |
| E. Another country code | Rejected. Changes power and bands, can be illegal. Never suggested |

Recommendation: A now. B in parallel. C only after B has no answer, and only with the owner's go-ahead. D later.

## Slices

Branch `ext/dfs-india-<function>`. Lands dark behind `dfsUnlocked`. SSIDs and passwords never change. Reboots only user-started.

- **IN1 (built, dark):** `iw reg get` parsed per phy into `DFSRegion` (`ETSI`, `FCC`, `JP`, `UNSET`, `unknown`), stored with the radio state. Guard refuses DFS when `UNSET` or `unknown` (fails closed) with a plain message. Auto channel skips DFS channels for those radios.
- **IN2 (built, dark):** Simple shows one calm line ("DFS is not available with your country setting. A fix is planned."). Expert shows the fact and disables DFS chips with the reason. No raw `iw` text.
- **IN3 (built, dark):** DFS applies return at once with a change id. The browser polls status until confirmed, rolled back or failed. Server work runs detached with its own deadline (window plus 60 s). Route timeout is not raised globally. Progress text comes from the health poll.
- **IN4 (open, owner pick needed):** only if option C is chosen. Typed fixed operations to write `regulatory.db` (ISC notice kept, IN block only changed), keep the original as `.orig`, preview the exact IN diff, typed device name, user-started reboot, check `iw reg get` after reboot, restore on failure. Re-check on every poll: if a regdb upgrade removed the fix, say so and offer a one-click reapply. Never automatic. Ships only with the chosen region and the cited rule text in the preview.

## The 150 s apply drop

A DFS apply takes up to `dfsRollbackSeconds` (180 s) plus confirm and read-back. The route waits for all of it and the client drops at about 150 s. IN3 returns `202` after the first device write; the status poll shows the final state.

Done when: a fake-router test with a 170 s apply returns the HTTP call at once; a client disconnect mid-apply does not abort or leave a half-applied change; `docs/api.md` and the settings-full section 5.6 updated in place.

## Hard rules

- SSIDs and passwords never change. Clients never dropped without the opt-in.
- Never suggest another country code.
- Weather-radar channels 120-128 stay refused. Mesh, VLAN SSID, setup profiles and advisor stay non-DFS.
- Any regulator-data change is user-started, shown as a diff, undoable, never on by default.

## Lab steps (one run at a time, AX23 only)

1. Desk: rule text read. Done 2026-12-05.
2. After IN1: read `iw reg get` on the AX23 (read-only). Expect `DFS-UNSET` for IN and `DFS-ETSI` on a DE-set device. Preview refuses channel 100 at once.
3. Before IN4 only: back up `regulatory.db`, install the patched file, learn whether a reload or a reboot is needed and whether an unsigned file loads on 25.12. Then channel 100 through the editor: record time to `ENABLED`, CAC length, clients dropped and back.
4. Restore the original file, reboot, confirm `DFS-UNSET` returns.
5. Main router: ask first.

## Done when

- A: an India device refuses DFS at preview in under a second with the plain message.
- B: patch text agreed with the owner and sent upstream by the owner. Link recorded here.
- C (if picked): lab steps 3 and 4 pass, undo works, update-overwrite warning proven.
- IN3: a 180 s apply no longer drops the HTTP call.
