# Tasks for Neon, one-button setup UI (OB3-OB6, 2026-11-29)

Written against `main` (1a4d2d8). Backend for OB3-OB6 landed dark in #870 (merged 2026-11-26). This is UI only. Design: [one-button-setup.md](../one-button-setup.md) sections 2, 6, 7, 8 and slice table section 9. UI slice list: [ui.md](../ui.md) section 12. Rules: [ext-launch-neon.md](ext-launch-neon.md) "Extra rules" 1-6 apply in full.

## Do not touch
- Backend files: `setup_*.go`, `router_setup_gate.go`, `sqm_gate.go`, `wifi_link_gate.go`. Open PR #878 (DHCP pool offsets, `fix/router-setup-dhcp-offset-2026-11-29`) edits router setup. Do not edit `setup_*.go` until #878 is merged.
- If a UI needs a new field or route, stop and ask in the thread. Do not invent API shapes: read them from the handler and `docs/api.md`.

## Dark rule
Every new screen is hidden while its gate is off. Read the gate from the server (the same flag the API already uses). Gate off = today's UI, byte-for-byte on Home, device page and Wi-Fi page. Vitest proves both states.

## Rules for every slice
- Simple: plain words, one guided card at a time, one sentence per plan group. Expert: "More choices" opens the item list with tickboxes. Same plan, same safety.
- Raw terms (UCI, 802.11s, cake, tc) only under "Details".
- Flows run in `FlowShell` (UI slice UX8). Build on the shared kit `Button`. No raw `<button>`.
- Secrets (device password, PPPoE login, mesh key) are never shown back after entry, never kept in browser storage, never in a URL. The device password is shown once with an "I saved it" tick.
- No client is disconnected without the ticked opt-in. SSIDs and passwords are never changed here.
- A setup run is resumable: the step comes from the server record, so a reload resumes at the same step.
- Mockup first: if `designs/ui-v3/<slice>/` has no mockup, make it first in its own commit (same style as `designs/ui-redesign/`), then build to it.

## O1. OB3 "Set up this router" flow (dark)
- Spec: design 6 and slice OB3. Backend: `setup_plan_api.go`, `setup_apply.go`, `first_run_setup.go`.
- Where: new `web/src/components/setup/RouterSetup*.tsx`, entry from Home guided card and the Devices page ("Set up this router").
- Build, in order, one card each:
  1. Prepare: role, address from IPAM (read-only), copy-button SSH line and LuCI paste path (text from the server, not hard-coded).
  2. Probe result: device found at planned address, DHCP off, SSH on. A failed step is named.
  3. Internet type: Automatic / PPPoE / Fixed. Pre-selected from the WAN check. PPPoE login and password go to the sealed path, typed once, never echoed.
  4. LAN and Wi-Fi from the plan. Wi-Fi name and password only if the device has radios.
  5. Preview with diff, checks, then typed device-name confirm for a replace. Replace is refused without a typed confirm and a verified backup.
  6. Apply, then device password shown once, "I saved it" tick, not stored.
  7. Result: "Internet not up yet" is its own state with "Check the login" and "Put the old settings back". Never a false "All good".
- Done when: Vitest for each card, the refusal path, the password-once screen and the gate-off state; mockup | build in `designs/ui-v3/ob3-router/`; `ui.md`, `ui-redesign.md`, `device-data.md` updated in place.

## O2. OB4 SQM offer card (dark)
- Spec: design 7.1-7.3 and slice OB4. Backend `sqm_gate.go`.
- Where: the router card on Home and Devices, shown after WAN is up. Card text exactly as design 7.1 (Simple). "Details" names SQM, cake and the percentages.
- Build: "Turn on" and "Not now" (remembered) and "What does this do?". Speed test progress (about 30 seconds). Plan lines: package needed (before the click), restart warning ("internet pauses a few seconds, Wi-Fi stays"), ticked flow-offload item with its trade-off. Result card: grade A to F before and after, numbers under Details.
- Metered-line question first ("Is your internet limited by data?"). If yes: say one capped run, no schedule.
- Done when: Vitest for the offer, "Not now" memory, metered path, grade states; mockup | build in `designs/ui-v3/ob4-sqm/`; docs updated in place.

## O3. OB5 SQM tuner card (dark, Ask default)
- Spec: design 7.4 and slice OB5. Backend `sqm_gate.go`.
- Where: one card on the SQM settings page and on Home when a suggestion exists.
- Build: suggestion card "Your internet looks faster than the limit we set. Raise it?" with recommended value filled. Ask and Auto switch; Auto is off by default and labelled as off until the user turns it on. Show the bounds (50 to 95% of best measured) in plain words. Undo for an applied change.
- Done when: Vitest for Ask and Auto states, bounds text, "never while busy" text; mockup | build in `designs/ui-v3/ob5-tuner/`; docs updated in place.

## O4. OB6 "Link by Wi-Fi" flow (dark)
- Spec: design 8 and slice OB6. Backend `wifi_link_gate.go`.
- Where: a separate button on the AP device page. AP setup (O-set-up-AP, already built) shows the card "This access point has no cable. Link it by Wi-Fi?" that opens this button. The cable is always the first suggestion ("use a cable if you can").
- Build, in order:
  1. Pre-check: signal to each parent on 5 GHz, then 2.4 GHz fallback as design 8.2 (text from server). Refuse with "too far, move it or add a cable" when both are too weak.
  2. Plan preview: parent, shared channel (says it undoes the channel spread), key (sealed, not shown), STP note. Disconnect tick if an AP with clients changes channel.
  3. "Unplug the cable now": 5-minute countdown, then "Checking the new link". Reachable and stable: Keep. Not reachable: say the wired setup is restored and to plug the cable back.
  4. Link health card when the peer drops or signal falls below -75 dBm.
- Done when: Vitest for pre-check states, refusal, unplug countdown, restore message; mockup | build in `designs/ui-v3/ob6-link/`; docs updated in place.

## Order
O1, O2, O3, O4. O2 and O3 share the router card, so they go one after another, not in parallel. Each slice is its own PR, one commit per task, draft, `ext/` branch, title `[ext] ...`.

## Report
Per slice: branch, PR number, commit hash, screenshot folder, guard output lines, "Differs from mockup" list (must be empty), and the gate-off test result. Ask for CI only after local gates pass.
