# Tasks for an outside agent, round 7: lab finds, mesh wpad rule, UI leftovers

Written 2026-11-21 against `main` (after #733). Three PRs, one per area (Nishant's rule), one commit per task, in order. Rules, report format and "Differs from mockup" handling: [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round" 1-8 and [ext-ui-round5.md](ext-ui-round5.md) header, with these changes:

- **PR A and PR B touch Go.** Allowed for the files named there only. Still never: `permissions.go`, firmware flash/image code, VLAN, backup/restore, `.github/`, `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`. **No SQL migration.**
- Go checks: `gofmt -l cmd/openmanage/*.go`, `go vet ./...`, `go test ./...` (DB tests: local Postgres 16, `OPENMANAGE_TEST_DATABASE_URL`, empty `cmd/openmanage/web/dist/index.html`).
- **Lab tests are run by Claude and Nishant, not by you.** Do not touch a real device. Write fixture and table tests; list in the PR "Lab test needed" for each task so we can run it.
- Branch `ext/<function>`, draft PR against `main`, `[ext]` title, never mark ready, never merge. Claude reviews in the evening and fixes CI or conflicts itself.
- Docs in place, same PR: topic doc named per task, [device-data.md](../device-data.md) ("no change" unless stated), `plan.md` one line inside the existing bullet, [lab-proof](../tests/lab-proof-2026-11-21.md) follow-up line marked "handed to ext, PR #".

Sources: [lab-proof 2026-11-21](../tests/lab-proof-2026-11-21.md), [one-button-setup](../one-button-setup.md) 8.4, [ui-v3-audit](../reviews/ui-v3-audit-2026-11-17.md), [ui-redesign](../ui-redesign.md).

## Before each task

Run `gh pr list --state all --limit 40`. Stop if an open PR touches the same file. **Check the problem still exists on `main`**; if fixed, say so in the PR body, mark the row done in place, skip the code.

## PR A. Lab finds (branch `ext/lab-finds-guards`)

### A1. Planner refuses two hand-made DHCP entries on one address
- Finding: two host entries added by hand (LuCI) for one IP (different MACs, or same MAC) are not fixed by the address planner; it neither proposes a fix nor says why.
- Where: `cmd/openmanage/ipam_fix.go`, `ipam_plan.go`, `ipam_plan_suggest.go`, `dhcp_reservations.go` and their tests. Web: the fix card in `web/src/components/Ipam*.tsx` (words only if a new cause needs one).
- Fix: detect `ip_multiple_macs` and `mac_multiple_reservations` rows that come from host sections with no OpenManage tag. The conflict `fix` gets a cause "two entries on this device claim the same address" and options: keep one (pick which, default the one matching a live lease), remove the other. Both go through the existing reservation change engine (preview, ack, backup, rollback, read-back, undo). Nothing automatic; the opt-in automatic rules never touch it.
- Done when: table tests for the two shapes plus lease-match default; preview never removes the entry that matches a live lease unless the user picks it; undo restores both entries; [addresses](../addresses.md) section on conflicts updated in place.

### A2. Reject a loopback or private alert URL at save, with a clear error
- Finding: a destination URL like `http://127.0.0.1:8080/topic` is accepted at save, then silently blocked at send (the send path refuses local dials, `guest_wifi_send.go:374 refuseLocalDial`).
- Where: `cmd/openmanage/alert_webhook.go` (`validPushURL`), `chat_destinations.go` (`validateChatSecret`), tests; web form `ChatDestinations.tsx` (show the server message in the field).
- Fix: at save, reject a host that is `localhost`, a loopback, link-local, unspecified or multicast IP literal, or a name that resolves only to those (resolve with a 2 s timeout; DNS failure = accept with a note, as the host may be reachable later). **Do not** reject private LAN addresses: a self-hosted ntfy on `192.168.x.x` is the normal case; check `refuseLocalDial` and keep both rules in one shared helper so save and send cannot disagree. Message: "This address points at the OpenManage computer itself, so alerts cannot reach it. Use an address other devices can reach."
- Done when: table test (127.0.0.1, ::1, localhost, 169.254.x, 0.0.0.0, a public name, 192.168.1.5 accepted); the Test-send button shows the same error for old saved bad rows; [operations](../operations.md) alerts paragraph updated.

### A3. apk preview warns about feed drift
- Finding: the Wi-Fi package swap preview does not say that it also upgrades other packages (AX23 swap also upgraded six ucode packages and added them to world).
- Where: `cmd/openmanage/wifi_package_upgrade.go`, `wifi_package_upgrade_api.go`, tests; web preview card for the swap (`grep -rn "Wi-Fi package" web/src`).
- Fix: preview lists packages that will change **besides** the Wi-Fi package (name, installed version, new version), taken from the apk dependency set already computed. When the list is non-empty the preview shows a plain warning ("This also upgrades N other packages the new Wi-Fi package needs: ...") and the extra flash estimate; the confirm needs the existing ack plus one more tickbox "I know other packages are upgraded". Empty list: no warning, no tickbox. opkg path: same list if the data is already there; otherwise write "not shown on opkg" in the PR, do not build it.
- Done when: fixture test with drift and without; API field `also_upgraded` documented in [api](../api.md); [firmware](../firmware.md) swap section says the warning exists; Vitest for the list and tickbox gating.

## PR B. Mesh needs one full wpad build on all nodes (branch `ext/mesh-wpad-check`)

### B1. Same full wpad on every mesh node (OB6a package check)
- Finding: lab mesh SAE data path failed between nodes with mixed wpad builds. Many features already need a full wpad, so the rule is one rule: **every node that will join the mesh runs the same full `wpad-mesh-*` package, same name and same version.**
- Where (Go, new files): `cmd/openmanage/mesh_wpad_check.go`, `mesh_wpad_check_test.go`. Reads only the store (installed packages bucket); no device call, no apply. Reuse the wpad classification in `wifi_package_upgrade.go` (list at line 54) and `roaming_profile.go:46`.
- Behaviour: `meshWpadCheck(nodes []nodePackages) result` returns per node one of `ok`, `basic_or_mini` (refused, needs full), `mixed_build` (different name or version from the others), `unknown` (packages not in the store yet, ask for a refresh). Overall `ready` only when all nodes are `ok` and identical. Result text is plain: "Both access points must run the same full Wi-Fi package. Living room has wpad-mesh-mbedtls 2025.x; Upstairs has wpad-basic-mbedtls." Each problem node gets an action that opens the existing Wi-Fi package upgrade preview for **that node, target = the build the others run** (when none is full yet: the build the first node would get; do not auto-pick across SSL libs, show the choice).
- Wire-in: expose it as a read-only field on the setup plan for a mesh link (`setup_plan_api.go`; field `mesh_wpad`), and as a blocking item in the plan so any later apply (OB6) refuses unless `ready`. No mesh apply in this PR. Nothing is flashed or installed by this check.
- Web: the Link-by-Wi-Fi preview (or, if that screen does not exist yet, a small `MeshWpadCard` shown in the `/kit` gallery only) lists nodes with a pill each and the upgrade action.
- Done when: table tests for all four states, identical-name-different-version, three nodes, one node unknown; [one-button-setup](../one-button-setup.md) 8.4 and OB6a row say the rule in place ("same full wpad on all nodes; lab 2026-11-21: mixed builds broke the SAE data path"); [device-data.md](../device-data.md) lists the `packages` bucket as the only input. **Lab test needed:** two-node matrix (same build, mixed builds) after OB6 exists, run by Claude.

## PR C. Round 7 UI batch (branch `ext/ui-audit-rest`)

Nothing here is in rounds 4-6. **Verify each audit row on `main` first**; rounds 5 and 6 may have cured some. Web only. Every UI task: real side-by-side mockup | build where a mockup exists (else before | after, "new, not in mockup"), 1440 and 390, light and dark (`localStorage om_theme`), Simple and Expert, normal and `?stress`. Empty "Differs from mockup" list. Layout guard no new findings; one tab row per page; kit components only; words "device" not "router".

### U1. Settings > Notifications at 390 (audit P2)
Destinations table uses the kit `Table` (scroll wrapper), row actions into one overflow menu. No sideways page scroll. Where: `ChatDestinations.tsx`. Done when: guard clean on `/preferences?tab=notifications` at 390.

### U2. Device Backups and Firmware tabs (audit P5, P6)
Remove the fleet "Device" select inside a device page; Backups shows one "Back up now" (header) and an empty state without a second button; wired client rows in Overview show "wired" not the device name, and the stray signal bar is gone. Where: `components/device/*`. Done when: one primary per card; guard clean.

### U3. Addresses: conflict cards and empty states (audit P10, P11)
Overview conflicts become kit `AttentionCard`/`GuidedCard` rows with the "Fix" action (same look as Home Needs you); "Suggest removing devices not seen" becomes a quiet link. Reservations, Address plan and Automatic tabs get an illustration empty state with one action each instead of a bare button or empty table. Where: `components/Ipam*.tsx`. Done when: zero, one, many conflicts at 1440 and 390 with `?stress`; Vitest for the conflict-to-card helper.

### U4. Home empty state (audit P17)
`/?empty`: no page header, one "Add device" button only, "Prepare it first" becomes a kit link button. Where: `Home.tsx`, `HomeEmpty*`. Done when: both themes at 390 and 1440; guard clean.

### U5. Demo data honesty (audit P18, G10)
One model per demo device everywhere (Updates, Software, Devices); `?stress` and `?empty` profiles thicker (5 APs placed on the Map or listed as "not placed"; long names; many clients). Demo starts in Simple mode. Where: `web/src/demo.ts` only (plus tests). Done when: grep shows one model per device id; guard runs both profiles clean.

### U6. Map overlap at 1000 px (audit P19)
Map summary text no longer overlaps the "How long each tracked device..." line at 1000 px (all modes); stress APs listed when not placed. Where: `components/floorplan/*`. Done when: guard clean on `/floor-plan` at 390/1000/1440.

### U7. Shell: phone bar, top bar words (audit G11-G13)
Verify first (round 6 may touch the shell). Phone bottom bar order Home, Devices, Wi-Fi, Map, More; active pill token colour; phone top bar shows the page name; search pill says "Search devices, settings, actions" with `Ctrl K` hint; mode switch with icons. Sidebar footer links not drawn at page bottom on phone. Where: `dashboard/AppShell.tsx`, `ModeSwitch.tsx`. Done when: nav test and guard green; mockup | build at 390 and 1440.

### U8. Workspace prefs (UX14)
Pins, Home card order and hide, table columns, stored in `ui_prefs`. Go (small): `cmd/openmanage/ui_prefs.go` allows exactly the new keys (`pins`, `home_order`, `home_hidden`, `table_cols`), size-bounded (4 KB per key), values validated as typed JSON (ids from a known list); unknown keys still rejected; `ui_prefs_test.go` for each. Web: `useUIPrefs.ts`, `Sidebar.tsx`, `Home.tsx`, `DeviceTable.tsx`. Done when: prefs survive reload and another browser; unknown key still 400; [api](../api.md) key list, [ui-redesign](../ui-redesign.md) UX14 row and [device-data.md](../device-data.md) (new `ui_prefs` keys) updated in place. Put this task in its own commit last so Claude can drop it from the PR if the Go change needs rework.

## Not for this agent

Mesh apply (OB6), anything needing device traffic, firmware flash, VLAN, backup/restore, AO0+, E5, L3+, C1-C9, B3, IPAM v2 (on hold until lab tests). Device page Status/Tools/Software tabs (new routes). The 4-minute auto-channel preview (needs a background run design).

## Review before merge (Claude)

Same as [ext-ui-leftovers.md](ext-ui-leftovers.md) "Review before merge", plus: Go diff read line by line (no new route without `permissions.go` entry from Claude), tests fail on the old code, and the "Lab test needed" list copied into the lab queue.
