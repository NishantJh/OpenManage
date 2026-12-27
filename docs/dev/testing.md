# Testing

How OpenManage is tested by hand, through the browser, on virtual and lab devices. Status below is as of 2026-12-16. Go and frontend test commands are in [development](development.md).

## 1 Rules

1. **Fresh stack per suite.** Own compose project `om-e2e-<suite>`, own port and volumes, only `POSTGRES_PASSWORD` set. Never copy a database or `.env`. Tear down with `down -v`. Never run on production or on a main router.
2. **UI only.** Every step is a click or a typed value in the browser. SSH is allowed only to snapshot, to set up a failure, to check what the UI claims, and to restore. A step done only by API or SSH is not run.
3. **Device lock.** A suite holds its lab devices from start to end. One holder at a time. Announce the start and the end.
4. **Snapshot and restore.** Before the first write, take `sysupgrade -b`, `uci show` and the package list. After the run, also after a failure, restore and diff against the snapshot. Any difference is a finding.
5. **Matrix.** Each journey runs once at 1440 px, light, Fine-tune open. Repeat the visible steps (not device writes) at 390 px, dark, Fine-tune closed. Spot-check 390 light open and 1440 dark closed. Screenshot every step.
6. **Action contract**, for every action that changes something:
   - C1 Confirm first for anything that drops clients, reboots, flashes, deletes, or changes a Wi-Fi name or password. Say plainly what happens.
   - C2 Show progress. Stop or Cancel really stops and leaves nothing half-done.
   - C3 The new value shows without a reload on every page that shows it.
   - C4 Activity gets one plain entry: no raw keys, UCI paths, ids, JSON or English-only error codes.
   - C5 Undo, where promised, restores the device. Check it by SSH.
   - C6 A failure gives a plain message and a next step. Retry really re-runs.
   - C7 With Fine-tune closed the journey reaches the same outcome.
7. **Hostile values** in every name and text field: `Living Room AP`, ` lead and trail `, `Büro 2`, `AP 😀`, a 32-byte Wi-Fi name, a 63-character name, an empty value, and `"quote' $x \`cmd\``. Pass: stored and shown exactly, or refused with a reason. Never run on a device.
8. **Finding tags.** Each finding is **General** (any user can hit it), **Device class** (some chips, releases or countries; name them) or **Lab only**. Record the OpenWrt release, target, model, Wi-Fi driver, `wpad` variant, country and internet state. Fixes detect device state. They do not match the lab.
9. **Every click.** Click every button, link, tab, toggle and row once. Also try a double click, Back or reload mid-action, Cancel and Esc on dialogs, a second tab, and a half-filled form.
10. **Reachability.** A feature with no control a user can find from the sidebar, Home or a device page is a finding, even when its API works.
11. **Strict demo.** The demo backend rejects unknown request fields with 400 like the server. The allowed keys are generated from the server's `decodeJSONBody` structs into `web/src/demoBodySchemas.generated.json`; do not hand-edit it. Regenerate with `go test ./cmd/openmanage -run TestDemoSchema -update`. The layout guard and click audit fail on a `[demo-strict]` console error. Debug a demo-only route with `VITE_DEMO_STRICT=0`.

**Severity:** Blocker (connection lost without opt-in, data lost, device left changed, crash, a journey impossible in the UI). Major (wrong result, missing confirmation or Undo, stale UI that misleads). Minor (wording, raw text, layout). Polish.

**Report:** one per suite, `docs/tests/ui-e2e-<suite>-<date>.md`. Header: commit, devices with release and `wpad` variant, start and end time, restore diff. Then one table: `| ID | Step | Mode/theme/width | Expected | Actual | Screenshot | Severity | Scope | Source |`. Every not-run row says why.

**Suites:** A fresh install and add device (virtual). B every page (virtual). C accounts, backups and settings (virtual). D router journeys (lab router). E access point journeys (lab AP). F multi-device (lab router and AP). Scripts live in `scripts/ui-e2e/`.

## 2 Fresh-install checklist

Last run: suite A rerun, 2026-12-16.

| # | Step | Status |
|---|---|---|
| 1 | Setup, admin, recovery key shown once | Pass |
| 2 | Home with no devices | Pass |
| 3 | Add device, host key fingerprint shown | Pass |
| 4 | Add with the right root password, config read | Pass |
| 5 | Rename | Pass |
| 6 | Wi-Fi software install step | Partly run: no-internet case only. A successful install is not run, because virtual devices have no radio |
| F1 | No internet, feeds unreachable | Pass. Wording open (see 5) |
| F2 | Wrong root password | Pass |
| F3 | Host key changed | Pass after rerun |
| F4 | Stop at each step | Pass |
| F5 | Config read fails, Retry | Fix in code, not re-run |
| F6 | Close browser mid-wizard | Pass |

## 3 Lab rows

Lab runs use one lab router and one lab access point, one run at a time. Status is as recorded in the launch checklist and the lab handoff.

| Row | Proves | Status |
|---|---|---|
| L1 | VLAN live test with a switch | Partly: steps 5 to 8 Pass (2026-11-29). Steps 4 and 9 (switch) Not run |
| L2a | DFS, country DE: CAC timing, radar fallback | Pass (`dfs` gate opened) |
| L2b | Regulatory database update | Not run |
| L2c | DFS, country IN | Pass (2026-12-05) with the G4-lite regulatory fix |
| L3 | Round-12 apply, undo and reads | Pass (2026-11-29), with bugs. Leftovers open |
| L4 | Restore after key rotation; connection probe | Fail (2026-11-29). Repeat pending |
| L5 | Live connections (Map tab): operator refused, flat CPU | Pass (2026-12-03) |
| L6 | VLAN phase 2: mDNS reflector and guest zone | Pass on a cabled AP (2026-12-06). Not run: guest zone on a Wi-Fi-linked AP; V8 switch planner (no device) |
| L7 | Guest bot with a real chat token (E4) | Pass |
| L8 | AP-only mode with a fresh unenrolled device | UI retest on the lab AP and router passed (gate opened). Fresh-device run not done: no spare device |
| L9 | Phone and PWA on the deployed build | Not run: needs production deploy |
| L10 | Router setup on the lab VM router | Not run: VM offline |
| L11 | SQM apply, grade moves, Not now | Pass (2026-12-03). LB5 still open (see 6) |
| L12 | Wi-Fi link: join, unplug, forced rollback | Pass (2026-12-03) after LM1-LM4 fixes |
| L13 | RADIUS with phones and EAP test tool | Not run (not v1) |
| L14 | Build server script and Home Assistant add-on | Not run (not v1). Script not in repo |
| L15 | 24.10 leftovers, chat delivery | Not run |
| L16 | AP-to-AP speed test (iperf3, wired and Wi-Fi) | Pass (2026-12-03). Cabled-pair link word retest open |
| L17 | Map AP-to-AP readings | Pass (2026-12-02) |
| L18 | Country blocking (Map > Live connections tab): preview warnings, apply, read-back, unblock, rollback on failure, reboot then re-apply; large-set memory and apply time | Pass (2026-12-20): KP apply 227 ms, unblock 219 ms; US 156,442 CIDRs, 4.5 s apply, about 17 MB router memory; rollback and reboot/re-apply passed. Report: [tests/lab-L18-2026-12-20.md](tests/lab-L18-2026-12-20.md) |

## 4 Not-run list

- Lab router journeys: settings edits, Addresses queue, SQM with WAN blocked, software install, Updates plan.
- Access point journeys: Wi-Fi software swap, WPA2 length limits, WPA3, OWE, hidden network, on-times, channel and width, roaming profile with undo, DFS country IN, guest QR download and print, temporary key, guest VLAN, Map, Find this device, reboot, health check.
- Two-device rows: no-cable mesh, fleet settings and drift, VLAN plan and path test, AP-to-AP readings.
- External services: Discord and ntfy delivery, firmware build server. Telegram bot passed in L7.
- Fresh-install row 6 on an access point; F5 after its fix.
- Every-button click, double click, Back mid-action, second tab, 390 light closed, 1440 dark closed, 390 light open (all suites).
- Workspace (pins, Home reorder, columns), per-control role check, notification bell, gated feature tiles on Home.

## 5 Open findings

| ID | Page | Finding | Severity |
|---|---|---|---|
| A-F6 | Add device, Wi-Fi step | No-internet message lacks "no internet" and a Retry | Minor |
| A-N1 | Add device, recovery key | Reload loses the key | Polish |
| B-F1 | Device settings | Raw UCI path under each label | Minor (Expert only by design; Simple hides it; harness fixed) |
| B-F2 | Updates > Rollouts | Each visit gets 409; lowercase text, no link | Minor |
| B-F4 | Command palette | Focus lost on Esc | Fixed 2026-12-16 (focus returns to the app landmark) |
| B-F5 | Map | Canvas stays white in dark mode | Polish |
| C-F3 | Appearance | Radio names repeat the group label | Minor |
| C-F4 | Integrations | Send test disabled with no reason | Fixed 2026-12-16 (hint names the missing broker host) |
| C-F5 | Backups, restore | Blocked on a device with no board data; technical wording | Fixed 2026-12-16 (list marks CANNOT RESTORE; plain reason; button disabled) |
| C-F6 | Sign-in | Reused two-step code message | Polish |
| D-1 | Addresses | "This device runs DHCP" unticked for a router; no page control to fix it (label still in code) | Major |
| D-2 | Device settings, SQM | Fields show "Not on this device" after apply. Named-section fix in code; not re-run | Major |
| D-3 | SQM undo preview | "Open (no password)" shown for link layer `none` | Minor |
| D-4 | Device page, What changed | Raw UCI path | Minor |
| D-5 | Usage, Live connections | "Not available yet" with no way to read (code confirmed) | Minor |
| D-6 | Software | No UI to install or remove an official package | Minor |
| D-8 | Device header | Last seen stale | Polish |
| E-1 | Easy AP setup plan | Wi-Fi 6 radio mode may be set to HT20/VHT80. Not confirmed in code | Major |
| E-2 | Wireless, Undo | Previews an older change set; Wi-Fi goes down | Major |
| E-3 | DFS card | "Could not read radar rules" while device reports DFS-ETSI (message confirmed in code) | Major |
| E-4 | Guest Wi-Fi, Remove | No confirmation. Fixed in code (confirm present); not re-run | Major (fixed) |
| E-5 | Guest Wi-Fi, Show QR | QR image broken; cause not isolated | Major |
| E-6 to E-12 | Guest, Wi-Fi, device header | No refresh after create; "2 devices" wording; duplicate change rows; password shown once; no snapshot button on the default network; stale last seen | Minor |
| E-10 | Easy setup | Generated password shown once only | Minor |
| E-13, E-14 | Undo title; Expert UCI paths | Wording | Polish |
| F-1 | Connections | "Unreadable" until Refresh after add. Fixed (`putNetworkLink` runs bounded live port read for unread enrolled devices; `readDeviceNow` also reads ports); lab UI re-run passed 2026-12-13 | Minor (fixed) |
| LB5 | Device refresh | Installed packages read during Refresh (`refreshPackagesOperation` with `apk info -v` / `opkg list-installed` fallback into `device / package`). Lab UI re-run passed 2026-12-13 (310 router + 175 AP packages) | Fixed |
| LB6, LB7 | Speed test kept; nft counters | Not verified in code | Unverified |

Virtual lab run 2026-12-16 (merged main `03276879`): suite A 1 harness failure fixed (A6.3), suite B 0 fail of 177, suite B2 0 fail of 78, suite C 0 fail of 46. Product fixes: manual health and network checks use a fresh SSH login; command palette focus fallback; Home Assistant Send test hint; restore blocked wording and list flag; plain setup disclosures; backup row menu on phones; client type icons and maker labels.

Virtual lab run 2026-12-25 (main `53a067c6` plus the fixes): suite B 0 fail of 177, suite C 0 fail of 46. A click run pressed every button on 48 pages of the demo at 1440 and 390 px, light and dark, with axe on each page and dialog. Font sizes were measured on the same pages: every text uses a `--fs-*` size. The reusable UI suite (axe, contrast, focus, targets, headings; 390, 1440 and 320 px) reported 60 majors on those pages; 59 are fixed. The last one, focus on a floor plan room, is a false report: the room shows focus with its outline stroke. The minors were grouped by cause: title sizes, table padding, field names, button heights, phone top bar targets and cut titles are fixed; the rest are deliberate variants (small and link buttons, chips, tiles, stacked phone tables, checkbox labels, headline).

## 6 Open handoff items

- L1: owner supplies a tested switch recipe for steps 4 and 9.
- L2b: revert-timer proof after a power cut in the window (DFS design).
- L4: repeat after LB1 and LB3 land. Confirm restore after key rotation.
- L6: V8 switch planner needs a switch. V10 on a Wi-Fi-linked AP is untested.
- L8: a spare unenrolled device for AP-only mode.
- L9: production deploy, then the phone and PWA pass.
- L10: lab VM router back online for router setup.
- L11 and L12: reconcile gate records. The launch checklist says the gates are open; the lab handoff says L12 stays closed until LM1 to LM4 land.
- Auto package swap: lab run waits for L12. Still to do: WAN-stays-up proof and low-space test.
- LB5 fix, then LB6 and LB7 verification. LB1 to LB4 are done in code (LB2 log tail, LB4 SQM named section) and need a device re-run.
- NB4 UX leftovers. Baseline count not rechecked.
- Topology fixes T1 to T4 are partly done. Held: wired-client resolve.
- Test speed: 8 database test files do not call `t.Parallel()`. Race-detector gate not verified.
- Release gates flip only with a passing row. Not v1: L13, L14.

## 7 Lab UI run 2026-12-08

Through the UI, on a rebuilt test instance (never prod). Lab: router 25.12-SNAPSHOT, AX23 25.12.6. Both devices restored to the pre-run state (uci diff identical, root password and authorized keys restored). Fixes are in PR 1104.

| Feature (PR) | Result | Notes |
|---|---|---|
| Port forwarding (1084) | Pass after fix | Edit and delete were impossible on anonymous sections (Blocker). Fixed: server resolves `@type[n]` |
| LuCI logging and DNS (1083) | Pass | Add and delete host name and alias pass after the same fix |
| Lights (1086) | Pass after fix | `system/led` was refused at preview. Edit, Undo pass |
| Storage (1086) | Partly | Add mount point refused at preview (fixed). Still fails without `/etc/config/fstab` (no block-mount). Open |
| Health check networks (1089) | Pass | |
| Find this device (1096) | Pass after fix | LED names with a colon were rejected (502). Error now shown in the Find card |
| Device reset (1096) | Pass | Factory reset on the AX23, restored from a snapshot. Re-adopt at 192.168.1.1 not run (Docker cannot reach it) |
| Access: SSH keys, password, password login (1088) | Pass after fix | Add and Remove key failed for lack of a trailing newline. `PasswordAuth` was redacted. Named dropbear section (`main`) read fixed |
| Lockout check (1095) | Pass | Editing the management network is refused at preview, nothing sent |
| Interfaces (1097) | Pass after fix | Add and delete network pass. Add network now asks for a name. Add bridge not applied |

Not run: L9, L10, L13, the other open retests. Minor and Polish findings are in the handoff file ext-agent-2026-12-08-a.md.
