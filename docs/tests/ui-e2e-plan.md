# UI end-to-end test plan (pre-launch, 2026-12-05)

Test OpenManage the way a user does: from an empty install, through the browser only, on real lab devices, including failures and Undo. Six suites, run in parallel where they do not share a lab device. Each suite runs in its own thread (Sonnet), reports findings, and fixes nothing; fixes go to separate fix threads.

Builds on [fresh-install-ui-checklist](fresh-install-ui-checklist.md) (suite A runs it in full) and the lab rules in [lab-launch](../dev/handoffs/lab-launch.md).

## Why

Earlier UI runs used a copy of the lab database with devices already added. They missed: fresh-install add-device, failure paths (no internet, Stop, Retry, unreachable packages), fresh APs with no root password or with basic Wi-Fi software (`wpad-basic-*`), names with spaces, missing Wi-Fi name, stale UI after an action (rename shows only after reload), missing confirmations, raw Activity wording, and features with no UI path.

## Rules for every suite

1. **Fresh stack.** Own compose project `om-e2e-<suite>`, own free port, own volumes, only `POSTGRES_PASSWORD` set. Never copy a database or `.env`. Build from current `main` (note the commit). Tear down with `docker compose -p om-e2e-<suite> down -v`. Never prod, never the main router (192.168.1.1) or the switch.
2. **UI only.** Every step is a click or a typed value in Chromium (Playwright, role and label locators, no `page.request`, no API calls, no URL typing except the first page). SSH to a device is allowed only to snapshot, to set up a failure (for example block WAN), to check what the UI claims, and to restore. A step done only by API or SSH counts as **not run**.
3. **Lab device lock.** A suite holds its devices from start to end. Lab router (192.168.2.1) and lab AX23 (192.168.2.3) each have one holder at a time. Tell the coordinator at start and end.
4. **Snapshot and restore.** Before the first write: `sysupgrade -b /tmp/pre-<suite>.tar.gz` copied off the device, plus `uci show` and `apk list -I` (or `opkg list-installed`) saved. After the suite (also after a failed run): restore with `sysupgrade -r` and reboot if needed, then diff `uci show` and the package list against the snapshot. Any leftover difference is a finding. The restore keeps `/etc/dropbear` keys, so the long-lived lab OpenManage still trusts the device. Owner gave blanket OK for these writes on the lab router and AX23 (2026-12-05).
5. **Matrix.** Each journey runs once fully at 1440 light Expert. Then repeat the visible steps (not the device writes) at 390 dark Simple, plus a spot check at 390 light Expert and 1440 dark Simple. Screenshot each step (`deviceScaleFactor: 1`), and look at every screenshot.
6. **Action contract.** Every action that changes something is checked against all of these:
   - C1 Confirmation before anything that drops clients, reboots, flashes, deletes or changes a Wi-Fi name or password, in plain words saying what happens.
   - C2 Progress shown while it runs; Stop or Cancel, where shown, really stops it and leaves nothing half-done.
   - C3 Result shown without a reload: the new value is on this page, the list, Home, the sidebar and the device page (stale-UI check: compare before and after a hard reload).
   - C4 Activity has one entry in plain words: no raw keys, UCI paths, ids, JSON, `om_*` names or English-only error codes.
   - C5 Undo, where promised (toast, Settings history, card button), restores the device; verify by SSH. An Undo that is promised but missing is a finding.
   - C6 Failure gives a plain message and a next step (Retry, Skip, a link). Retry really re-runs.
   - C7 Simple mode reaches the same outcome, or says plainly that it is Expert only.
7. **Hostile values.** Use in every name and text field: `Living Room AP`, ` lead and trail `, `Büro 2`, `AP 😀`, 32-byte Wi-Fi name, 63-character name, empty value, `"quote' $x \`cmd\``. Pass: stored and shown exactly or refused with a reason; never run on a device, never a broken page.
8. **General or lab-specific.** For each finding record: OpenWrt release, target, device model, Wi-Fi driver, `wpad` variant, country, internet yes or no. Then mark it **General** (any user hits it), **Device class** (some chips, releases or countries; name them) or **Lab only**, with the code path and an online source (OpenWrt docs, source, forum) that backs the label. Fixes must detect device state, not match the lab.
9. **Every click.** On each page a journey visits, click every button, link, tab, menu item, toggle, row and chip once, and open every select and pick each option that is not destructive. Also the common user habits: double-click a primary button, press Back or reload mid-action, Cancel and Esc on every dialog, open the same page in a second tab and act in both, leave a form half-filled and navigate away. Pass: each click does what its label says, no dead control, no lost work without a warning. Skip rare events (power cut mid-flash, two admins racing on one field).
10. **UI reachability.** A feature with no button a user can find from the sidebar, Home or a device page is a finding, even if its API works.

## Findings format

One report per suite: `docs/tests/ui-e2e-<suite>-<date>.md`. Header: commit, devices with release and `wpad` variant, start and end time, restore diff (empty or the finding). Then one table:

| ID | Step | Mode/theme/width | Expected | Actual | Screenshot | Severity | Scope | Source |
|---|---|---|---|---|---|---|---|---|

Severity: **Blocker** (connectivity lost without opt-in, data lost, device left changed, crash, a journey impossible from the UI), **Major** (wrong result, missing confirmation or Undo, stale UI that misleads), **Minor** (wording, raw text, layout break), **Polish**. Every not-run row says why.

Also commit the Playwright script as `scripts/ui-e2e/<suite>.mjs` (password from the environment, as in `ui-add-ap-test.mjs`) so the suite can repeat before every release. Report and script go in one PR per suite; then send the coordinator the Blocker and Major list for fix threads.

## Suites

| Suite | Devices held | Can run with | Time |
|---|---|---|---|
| A Fresh install and add device | virtual only | all | ~2 h |
| B Every page, modes, themes, widths | virtual only | all | ~3 h |
| C Accounts, backups, app settings | virtual only | all | ~2 h |
| D Router journeys | lab router | A, B, C, E | ~4 h |
| E Access point journeys | lab AX23 | A, B, C, D | ~4 h |
| F Multi-device | lab router + AX23 | A, B, C (after D and E) | ~4 h |

Virtual devices: `openwrt/rootfs:x86-64-25.12.x` and `24.10.x` containers on a Docker network (as `scripts/openwrt-lab-test.sh` starts them). A fresh container has no root password. An `--internal` network gives "no internet".

### A. Fresh install and add device (virtual)

1. All rows of [fresh-install-ui-checklist](fresh-install-ui-checklist.md), 1-6 and F1-F6.
2. First run: wrong setup code, setup code reused after setup, recovery key shown once, sign out and back in.
3. Add device with: no root password (SSH "none" auth); a set root password; wrong password; port 22 closed; host key changed after adding (refused, explained, a way to accept the new key); IP already added; a device with no internet (`--internal`) at the Wi-Fi software step; a 24.10 (opkg) device and a 25.12 (apk) device.
4. Device names: each hostile value from rule 7 as name and as hostname; rename from the device page and from Devices list, check C3 on every surface.
5. Stop and Retry at every wizard step; close the tab mid-step and reopen: no orphan device, no stuck "in progress".
6. Remove a device, then add it again: same name, no old data mixed in, backups kept or removed as the dialog said.
7. Start Add device from each entry point: Home welcome, Devices button, command palette, empty-state picture. Skip the welcome tour, then find it again.

### B. Every page (virtual)

Stack with two virtual devices added through the UI (one router, one AP role).

1. Every page in `web/src/nav.ts` and every tab, at 1440 and 390, light and dark, Simple and Expert (16 shots per page). Pass: no overflow, no clipped text, no raw control, empty states say what to do next, no console errors.
2. Reachability inventory: list every `/api/` route the server registers and find the UI control that calls it. Routes with no control and no reason (internal, poll) are findings.
3. Closed gates (`apOnlyUnlocked`, `routerSetupUnlocked`, `vlan2Unlocked`, `guestBotCreateUnlocked`, `swconfigUnlocked`): card says "Not available" in plain words, no button that errors. Open gates (SQM, mesh, AP speed, DFS, live flows): reachable from Home tiles and the device page in both modes.
4. Command palette and keyboard: every page reachable, focus visible, Esc closes dialogs, no trap.
5. Activity page and bell: read every entry made by suites A-B, check wording (C4).
6. Roles: same pages as Viewer and Operator: hidden or disabled with a reason, never a 403 error page.
7. Workspace: sidebar pins, Home reorder and hide, Devices columns, search, filter and sort on every list, Simple/Expert and theme toggles while a dialog or wizard is open.
8. Expert pages hidden in Simple (`advancedPages`) still work by direct link and say they are Expert.

### C. Accounts, backups, app settings (virtual)

1. People: add, edit role, disable, delete user; hostile names; last admin cannot be removed.
2. Sign-in: wrong password, case of username, lockout and its message, two-step login on and off, recovery key use, session expiry mid-action (message, no lost form data).
3. Backups: create, download, restore with wrong and right password, restore into a fresh stack, scheduled backups; each with C1-C6.
4. Settings: every tab (General, Appearance, Notifications, Integrations): change, save, reload; test notification with a bad ntfy URL (plain error) and a good one.
5. In-app update check: no network and normal (plain messages).
6. Read-only API tokens: create, copy once, revoke.

### D. Router journeys (lab router 192.168.2.1)

Add the lab router to a fresh stack through the UI (rule 1). Then:

1. Settings, every tab (Interfaces, DHCP and DNS, Wireless, System, Firewall, Status, Tools): one change each, apply, C1-C7, then Undo from Settings history. Includes Simple "Open a port", a DHCP reservation, a DNS entry, "Change a saved password" (Device secrets).
2. Rename the device and the hostname (C3 on Home, Devices, Map, Activity, page title).
3. Addresses: "Check my addresses" queue (Skip, Later, apply one fix, Undo), tidy card, reservation from a client row.
4. SQM: speed test, apply, grade before and after, "Not now" remembered, Undo; then with WAN blocked by a firewall rule (package install fails: plain message, Retry after unblock works).
5. Software and Extra packages: install one small package, remove it; same with feeds unreachable.
6. Updates: firmware check, plan with package diff, prepare image, stop at the "type the device name" step and cancel (no flash). Note "no release found" wording.
7. Usage and live connections: data appears, operator role sees the plain refusal.
8. Checks and Backups for this device: run, restore a config backup (C1, C5).

### E. Access point journeys (lab AX23 192.168.2.3)

1. **Fresh AP.** After the snapshot, `firstboot -y && reboot` on the AX23 (no root password, default `wpad-basic-*`, Wi-Fi off, no Wi-Fi name). Add it as an access point through the UI: easy AP setup steps, Wi-Fi name asked when none, generated password shown once, `wpad` swap with and without internet, Stop mid-swap, Retry. Also with a root password set before adding.
2. Wi-Fi page: change network name (hostile values, 32 bytes, empty refused), password (8 and 63 chars, confirm warns clients rejoin), WPA2, WPA3, WPA3 mixed and OWE (gated by `wpad` build), hidden network, on-times (R10, Pause now), channel and width, auto channel, roaming profile and Undo.
3. DFS: country DE then IN (one-click prompt, countdown, revert timer, Undo) and one country with no note (plain reason and issue link). Record what is AX23 (mt76) specific.
4. Guest Wi-Fi: create shared guest network, password eye and copy, QR (show, download, print), temporary key, guest VLAN check, remove; each with C1-C5.
5. Map: place the AP, draw a room, walls and doors, reach drawing, Undo of each edit, 390 touch.
6. Device page: Find this device (light), reboot (C1), health check, Ports, Connected now.
7. AP-only mode (`apOnlyUnlocked`): repeat step 1 on a local build with the gate flipped (never committed), under the lab router as a foreign router. Report as gate evidence for lab L8.

### F. Multi-device (lab router + AX23, after D and E release them)

Fresh stack, add both devices through the UI.

1. Link by Wi-Fi (mesh): cabled join from the Add AP wizard, no-cable apply, unplug the cable, link health card, Undo Wi-Fi link, forced failure restores wired config. Repeat with a basic `wpad` on one node (plain refusal or auto swap).
2. AP speed test: first-time `iperf3` install, wired then Wi-Fi link, with one device offline (plain error).
3. Connections: Check connections probe, ask cards, fix in place, Undo toast, topology at 390.
4. Fleet settings: shared Wi-Fi keys, drift shown after an SSH change outside the app, fix drift, template copy to the second device.
5. Firmware rollout: staged plan for both, stop before any flash.
6. VLAN plan: path test, V9 mDNS and V10 guest zone (`vlan2Unlocked` flipped on a local build only), Undo. Report as gate evidence for lab L6.
7. Map AP-to-AP readings (Read AP signals).

## Order and hand-off

1. Start A, B, C, D, E together (five threads). Start F when D and E have restored and released their devices.
2. Each thread: post findings to its PR, then message the coordinator with the Blocker and Major list. Fix threads start from that list; a fix is not done until the same suite step passes again through the UI.
3. After all fixes, rerun only the failed steps, then update [launch-checklist](../dev/launch-checklist.md) gate rows.
