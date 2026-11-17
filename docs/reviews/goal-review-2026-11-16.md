# Goal review, 2026-11-16

Part of the [plan](../../plan.md) · [all docs](../../plan.md#docs-map)

Review only. No code changed. Read: plan.md, README, roadmap, device-data, settings-full, one-button-setup, connections, ui-redesign (PR #617), guided-care, operations, store review, and code greps on main `33c4ae2`. Nothing was run on a device.

Contents: [1. Verdict](#1-verdict) · [2. Goal A: replace LuCI](#2-goal-a-replace-luci-fully) · [3. Goal B: newbies](#3-goal-b-newbies) · [4. Goal B: experts](#4-goal-b-experts) · [5. Plan risks](#5-plan-risks) · [6. One roadmap order](#6-one-roadmap-order) · [7. Decisions](#7-decisions)

The two goals (his words):

- **A.** LuCI becomes redundant. No one logs into a device for anything.
- **B.** Appeal to newbies and to experts.

## 1. Verdict

1. **The plans point at the goals. The build does not reach them yet.** Today OpenManage is a strong companion to LuCI (health, backups, firmware, addresses, Wi-Fi help). It cannot yet replace it: no new firewall rule, port forward, route, interface or Wi-Fi network from the settings editor ([settings-full](../settings-full.md) section 2).
2. **Four big plans are queued and none is built:** full settings (L0-L24, 30 slices), one-button setup (OB0-OB6, 8), UI v3 (UX0-UX15, 16), connections (C1-C9, 13), plus store fixes R2-R30. About 95 slices, one at a time. There is no single order across them.
3. **The real brake is hardware proof, not code.** Most apply paths are proven on fake devices only ([roadmap](../roadmap.md) section 4). Every new writer adds to that debt. A newbie cannot recover from a bad write, so proof matters more for goal B than new features do.
4. **Six holes in goal A are in no plan** (section 2.2). The largest: a fresh device still needs a paste into LuCI or SSH, and DFS channels are refused for good.
5. **Newbies are lost before the first screen.** Install needs Docker, an `.env` file, `openssl` and a reverse proxy. No plan fixes this except an unscheduled idea (Windows installer).
6. **Experts lack three basics** in every plan: two-step login, API tokens, and a raw edit path that exists soon (L9 is slice 14 of 30).

## 2. Goal A: replace LuCI fully

### 2.1 What the plans already cover

[settings-full](../settings-full.md) maps every LuCI menu to a place (section 3.1) and ends with a parity checklist (L24). The safety model (section 5) is sound. Order inside it is right: safety (L0), engine (L1-L5), shell (L6-L8), coverage (L9-L23). No change needed there.

### 2.2 Holes: not in any plan

| # | Hole | Why it breaks goal A | Fix |
|---|---|---|---|
| A1 | **First contact needs a device login.** OB0b path A tells the user to open the device at 192.168.1.1 and paste a block ([one-button-setup](../one-button-setup.md) 6.1). | That is logging into a device, on day one, for the least skilled user. | ~~Path B (IPv6 link-local) as v1 default.~~ Decided 2026-11-17: no host networking (breaks a Windows installer). Keep the prepare helper: one-line SSH command, or paste in LuCI with the exact click path (decision 3). |
| A2 | **DFS channels refused for good** (settings-full 5.2, decision 4). | Many 5 GHz setups sit on DFS channels (all of 52-144). Those users must keep LuCI for any radio change. | L0d measures timings. Then allow DFS with a longer window for radio-only changes (channel check takes 60 s, up to 10 min on weather channels). Refuse only until that is built, and list it as open in L24. |
| A3 | **Outside changes beyond `/etc/config` are unseen** (store review R29): SSH keys, `rc.local`, crontab, hand-installed packages. | If nobody logs in, anything changed by login must be noticed. L20 edits these files but nothing watches them. | Add digests of the L20 files and the package list to the poll stamp (same command shape as the R1 fix). |
| A4 | **Factory reset and "keep settings" choices** are not in the LuCI table (LuCI: Backup / Flash > Reset to defaults). | A user who wants a clean device must use LuCI or the reset button. | Add "Reset this device" to L19 or Firmware: typed name, pinned backup first, then guided re-setup (OB1/OB3). |
| A5 | **Wi-Fi client links** (device joins another Wi-Fi as a client, WISP, relay). L14 says "mesh and client links read-only". | LuCI's Scan > Join is a common job for travel routers and no-cable APs. | OB6 covers 802.11s only. Add a slice after OB6: "Join a Wi-Fi network" using the OB6 unplug-and-verify flow. Or list it under "not copied" in L24 with the reason. |
| A6 | **No way in when OpenManage is down.** If the server dies, LuCI is the only door. | "Redundant" must not mean "removed". | State the rule: LuCI stays installed (firmware already keeps it), OpenManage never removes it. Add a printable "If OpenManage is down" sheet: device addresses, how to reach each. One docs task. |

### 2.3 Weak spots inside the plans

- **Coverage arrives late.** The jobs people open LuCI for most (internet type, add a Wi-Fi network, port forward) are L12, L14, L18: slices 17, 19 and 23 of 30. Until then goal A is words. Section 6 pulls L9 (raw edit) and these three forward.
- **The store is not ready to be the only reader.** L2 and OB0 read typed records. Today most records are written and read by nobody, and devices that had a snapshot before the store have no typed records at all (store review R2, table at its end). R2 must land before L2 or OB0.
- **60 s window and PPPoE.** Same class as A2. L12 (internet type) cannot be finished on the main router until L0d decides the window. Tie them.
- **swconfig devices** (V8) need a lab device that does not exist. List as "not supported yet" in L24 and README, do not block parity on it.
- **Status and Tools (L22, L23) are last.** They are read-only, need no engine work, and are what experts SSH in for (logs, ping). They can move up at no risk.

## 3. Goal B: newbies

The UI plan (ui-redesign) answers the in-app part well: one guided card, plain words, Simple and Expert as depth. Gaps are around it.

| # | Gap | Evidence | Fix |
|---|---|---|---|
| N1 | **Install is expert-only.** | README "Quick install": 6 steps, `.env`, `openssl rand`, reverse proxy, Proxmox guide. | (a) First-run web setup: create the admin in the browser, app makes the encryption key and shows "save this recovery key" once. (b) One `docker run`-size path. (c) Then one packaged path: see decision 6. |
| N2 | **No "new version" notice, no in-app backup of OpenManage itself.** | No code for either. Update is `git pull && docker compose pull`. Backup is a manual `pg_dump` (operations.md). | Settings > General: "Update ready" line (reads the public image tag, opt-in), and a scheduled encrypted database backup with a download. |
| N3 | **First run is slice UX13 of 16.** | ui-redesign section 5. | Move UX13 next to UX8. The first five minutes decide if a newbie stays. |
| N4 | **Fresh device needs a paste** (same as A1). | one-button-setup 6.1. | A1. |
| N5 | **No user guide.** All docs are for builders. | docs/ list. | One short guide per job, written as each guided flow ships, linked from "Why?" and empty states. |
| N6 | **Alerts need ntfy or Gotify.** | operations.md. Telegram and Discord senders exist for guest Wi-Fi (`chat_destinations.go`) but are not alert targets. | Let alerts use the chat destinations already built. Small. |
| N7 | **Features newbies expect from a store-bought router app are in the idea pool or nowhere:** pause or block one device, "is my internet up" history, speed test (only inside OB4), guest network creation (E4, G6: blocked on the VLAN hardware test). | roadmap idea pool; greps. | Promote two: "Pause this device" and "Internet health" (decision 8). Both read mostly from the store. |
| N8 | **Trust.** README says "tested on a real setup"; roadmap says most writers are proven on fake devices only. | roadmap section 4. | Section 5 risk 1. Until then label untested writers "Beta" in the UI, in plain words. |

Not a gap: the device must already run OpenWrt. Flashing stock firmware is out of scope. Say so in README in one line.

## 4. Goal B: experts

| # | Gap | Fix |
|---|---|---|
| E1 | **No two-step login** for an app that holds root keys to every device. No TOTP or single sign-on anywhere in plans or code. | TOTP for Admin, in "Planned: Device management". Before the first public release. |
| E2 | **No API tokens.** api.md lists every route but only cookie login. Experts script. | Read-only tokens first, then scoped write tokens that still go through preview and apply. |
| E3 | **Raw edit (L9) is far away.** It is the answer to "your form lacks option X". | Build right after L3-L5 (section 6). |
| E4 | **Logs and ping** (L22, L23) are last; see 2.3. | Move up. |
| E5 | **Speed of use**: palette, shortcuts, compact tables (UX3, UX14). Planned; fine. | Keep UX3 early as planned. |
| E6 | **Scale limits are silent**: client poll reads 50 devices, Refresh has 25 s for the fleet (store review R18, R21). | Fix with the R batch; state the tested fleet size in README. |
| E7 | **No stated non-goals.** Experts will ask for multi-site, non-OpenWrt devices, switch config, a terminal. | One "Not planned" list in plan.md (decision 9). |

## 5. Plan risks

1. **Proof debt.** Open real-device checks: store (none), IPAM writers, settings checklist, VLAN live test, Wi-Fi R1-R9, guest keys. The lab router (#430) has not arrived. Rule to add: no new device-writing slice beyond L0 until the AX23 full run passes; read-only and UI slices continue.
2. **No order across plans.** Each plan has its own "next". Section 6 gives one.
3. **Build twice.** Already flagged in ui-redesign (UX8 before OB1, UX9 inside L6-L8, UX11 with C1). Add: do not polish the old settings editor beyond L0; L6 replaces it.
4. **Store churn.** R3, R15, R16 make every open page re-read often. Fix before adding more polls (OB5 tuner, C3 feed).
5. **Secrets in records** (R8). Must land before L2 moves the settings page onto the store and before any public release.
6. **plan.md is hard to scan again.** The "Unified network state" and "Code cleanup" bullets are each a wall of slice notes; his rule is feature names only. Move the detail to roadmap.md in the next docs PR.

## 6. One roadmap order

One slice at a time. "Lab" = needs the lab router or AX23.

| Phase | Slices | Why here |
|---|---|---|
| **1. Make the base true** (no device) | R2+R28, R7+R20, R6, R3+R16+R30, R8, R4, R5 · L0a, L0b, L0c | Every later plan reads the store and uses the apply path. |
| **2. Prove it** (lab) | AX23 full run · L0d, L0e (with the DFS and PPPoE window answer) · VLAN live test · IPAM on a real router | Pays the proof debt once. Gate for all new writers. |
| **3. New shell** | UX0, UX1, UX2, UX3 · L1, L2 | Shell first so nothing is built twice. L1, L2 need no device. |
| **4. First newbie journey, end to end** | N1(a) first-run setup · UX8, UX13 · OB0, OB0b prepare helper (decision 3) · OB1, OB2 · UX4 Home | Install to "my access point works" with one pasted line on the new device. This is the demo of goal B. |
| **5. LuCI core** | L3, L4, L5 · L6-L8 (with UX9) · L9 · L22, L23 · L12, L14, L18, L15 · L11 | The jobs people open LuCI for. After this, goal A is true for most homes. |
| **6. Router and picture** | OB3 · L21 SQM then OB4 · C1-C5 with UX11 · UX6, UX7 | Router setup needs L12 and L5. |
| **7. Finish parity** | L10, L13, L16, L17, L19 (+ reset, A4), L20 (+ watch, A3) · rest of UX · L24 | Then call LuCI redundant. |
| **Later** | OB5, OB6 (+ A5), B3, C6-C9, G3-G9, E1, E2, N2, N6, N7, RADIUS, V6-V11 | E1 (TOTP) and N2 move up if a public release comes first. |

Phases 1, 3 and most of 4 need no hardware and can run while the lab is set up.

## 7. Decisions (his answers, 2026-11-17)

All defaults accepted except decision 3.

1. **One queue:** the order in section 6 is the one queue across all plans.
2. **Gate:** no new device-writing slice beyond L0 until the AX23 full run passes.
3. **Fresh device: no host networking.** It would break a Windows installer, so the IPv6 link-local path (A1) is not built. First contact stays the prepare helper, made as easy as it can be ([one-button-setup](../one-button-setup.md) 6.1):
   - **SSH command:** one line to copy and paste; the user types nothing but the device password when asked (a fresh device has none).
   - **Paste in LuCI:** the full exact click path is shown, kept per OpenWrt version and updated when a new version moves it, with a check.
4. **DFS:** solved in L0d with a longer window for radio-only changes, not refused for good (A2).
5. **LuCI plan additions:** watch non-UCI files (A3), reset device (A4), "If OpenManage is down" sheet and "LuCI stays installed" rule (A6). Wi-Fi client link (A5) after OB6.
6. **Newbie install:** first-run web setup with a generated key (N1a) in phase 4. Packaged path after that: Home Assistant add-on first, then the Windows installer.
7. **Experts:** TOTP (E1) and read-only API tokens (E2) are planned; TOTP before the first public release.
8. **Idea pool:** "Pause this device" and "Internet health" (N7) promoted, after phase 5.
9. **"Not planned" list** in plan.md: multi-site, non-OpenWrt devices, switch configuration, flashing stock firmware, a terminal in the browser.
10. **Beta label** in the UI on writers with no real-device proof (N8).
