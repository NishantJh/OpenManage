# Easy AP setup polish (mockup | build)

Handoff K (2026-12-06): four Minor fixes in the AP-only easy setup flow. Mockup `docs/mockups/ui-v3/html/ao-easy.html`. Build: demo `?ap_only&ao_disconnect=no` (`&ao_find=need_subnet` for the network-range state, `&expert` for Expert).

Files `<kind>-<state>-<mode>-<theme>-<width>.png`: `mockup-*` is the mockup, `build-*` is the app, `compare-*` is mockup left and build right. States: step1, step2, step3-range (build only; the mockup has no range screen), step4-one (found), step4-added (build only). 1440 and 390, light and dark, Simple and Expert.

## Fixes shown

1. Step counter: `build-step3-range-*` stays on "Step 3 of 4" while asking for the network range (before: Step 4, then back to Step 3).
2. Names: `compare-step4-one-*` and `build-step4-added-*` show `OM-AP-111111` (hostname) instead of the address twice or "OpenWrt".
3. Expert label: `compare-step1-expert-*` shows "Address mode" (the mockup still has the raw key).
4. Step 2: `compare-step2-*` shows the spare-port copy with no "cannot reach OpenManage" line.

## Differs from mockup

- Expert label is "Address mode"; the mockup still shows "Address mode (ap_address_mode)" (handoff K fix 3).
- Step 2 branches on the spare-port answer: the mockup shows the one-port disconnect copy, the build shows the spare-port copy when the PC has a spare port (handoff K fix 4).
- Step 1 uses the no-overlap demo state (`ao_disconnect=no`) so Step 2 can show the spare-port case. The mockup shows the overlap warning, and the build adds the spare-port question, which the mockup does not have.
- The network-range prompt stays on Step 3 and has no mockup view (handoff K fix 1).
- The added screen has no mockup view; it uses the same name helper as the found screen (handoff K fix 2).
