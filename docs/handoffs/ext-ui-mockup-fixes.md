# Tasks for an outside agent, round 6: make the build match the mockups

Written 2026-11-21 from [ui-mockup-diff-2026-11-21](../reviews/ui-mockup-diff-2026-11-21.md) (numbered items 1-21; images in Library `designs/ui-v3/mockup-vs-build/`). Rules and report format: [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round" 1-8 and [ext-ui-round5.md](ext-ui-round5.md) header, plus:

- **Fix the diffs, do not accept them.** The PR body must hold a side-by-side `mockup | build` image for every page touched (use `docs/mockups/ui-v3/*.png`, build shot at the same width, real theme via `localStorage om_theme`) and a "Differs from mockup" list that is **empty**. A diff that needs data the store does not hold (diff item 13) stays listed with the reason and a ui.md section 11 line; everything else is fixed.
- Six PRs against `main`, draft, one commit per numbered task, in the order below. Web only; no Go, SQL, route or dependency. Never touch `permissions.go`, firmware, VLAN, backup/restore, `.github/`, lockfiles.
- Round 5 task D1 (Devices Cards | Table) is replaced by task V1 here; do not do D1.
- Demo data may be extended in `web/src/demo.ts` only to match what the mockup shows (names, counts); never invent features.
- Layout guard "no new findings"; kit components only; docs in place (ui-redesign slice rows, ui.md page paragraphs, device-data.md "no change", plan.md one line).

## PR A. Home (branch `ext/home-match-mockup`)
- **A1 (item 1):** Needs-you card: warm tint token for attention, small `DeviceArt` of the device it is about, primary action first, the "Next: ..." line with "See both", pager dots top right inside the card; "See all N" moves inside the card footer. Same data as today.
- **A2 (item 2):** Sidebar badges: red numbered badge for attention counts (Devices = needs you, Updates = ready), grey for plain counts; both from existing store state.
- **A3 (item 3):** Wi-Fi clients tile sub-line "N on 5 GHz · M on 2.4 GHz" from existing client data; Data today shows a real small sparkline; the usage chart card gets the same height as the Your devices card (or sits under the grid), never taller than the left column.
- **A4 (item 4):** Do something: 2x2 grid of icon tiles (kit parts), same four actions.
- **A5 (items 5, 6):** Your devices rows: `DeviceArt`, model line, one status pill (Online, Update ready, Changed outside, Offline), chevron; drop the clients text column on phones. Recent activity: kind icon on a tinted tile, bold object names, no "demo" prefix in demo data.
- **A6 (item 16):** Coach mark never covers page content: wide screens place it in the page's own free corner above the footer; phones above the bottom bar; hide when it would overlap a focused control.

## PR B. Devices (branch `ext/devices-cards-view`)
- **V1 (items 7, 8):** Cards | Table `Segmented` switch kept in the URL (`?view=`, default Cards), filter chips All / Online / Needs you / Update ready with counts, one card per device (drawing, name, status pill, address, connected, firmware pill) and the "Got a new router or access point?" setup card (opens Add device). Table view stays as it is. Subtitle "Every OpenWrt device you manage." Vitest for the chip filters. Guard clean on `/devices` at 390/1000/1440.

## PR C. Map (branch `ext/map-match-mockup`)
- **M1 (item 9):** Header: remove the second "Floor plan" heading and its text; floor tabs (`Ground floor`, `Upstairs`, `+`) in the page header row; one floating toolbar over the canvas (Wi-Fi reach switch + legend); the other controls (Show coverage, wall types, units, Edit map, Tracking settings) move into one "Map options" menu button in the header. Icon tool rail only in edit mode (select, room, ...) using existing tools. One side-panel tab row: "Who is where | Rooms | Walls" (Roaming moves into "Who is where" as a sub-section); device rows one line (name, room, signal bars); long notes go in a tooltip or Details. "Time in rooms" table moves under a collapsed card.
- **M2 (item 10):** Reach drawn so rooms and labels stay readable: room outlines and labels above the heat, heat opacity lowered until text meets 4.5:1, and the dashed arcs as in the mockup. Walls drawn thicker as in the mockup.
- Old floor-tab chips from #727 are replaced; keep `?floor=` working.

## PR D. Wi-Fi (branch `ext/wifi-match-mockup`)
- **W1 (item 11):** Suggestions card: illustration (token-built SVG under 3 KB, same style as `Illustration`), three buttons (primary, "Why?" opening a short explanation in a `Drawer`, "Not now"), pager "Suggestion 1 of N" top left.
- **W2 (item 12):** Network cards: name, security and band chips, Show QR (existing guest/main QR flow only where it exists today; otherwise omit and list in the PR), Password, status pill, Details; same data as today.
- **W3 (item 14):** "No snapshot yet" banner moves into the Access points card as a small note; best-practice checks, RADIUS and Wi-Fi score move under one collapsed "More checks" card.
- Item 13 (Air around you) stays out: list it in ui.md section 11 as "needs stored channel scans".

## PR E. Device page (branch `ext/device-match-mockup`)
- **P1 (items 17, 19):** One header card with the large drawing tile, pills, uptime line and facts row. Overview as in the mockup: "Firmware X is ready" banner with "Review update" (only when the store says a newer version exists; reuses the Updates flow, no new call), Ports with "N of M in use" and LED tiles, Connected now with signal and today columns, right column Wi-Fi radios (band, channel, width, clients, pill) and Health with three big numbers (processor, memory, storage) from stored health; What changed with the New pill; the "Set up this router" card moves into the right column as a small card. The "No Wi-Fi on this device?" card moves into the header menu.
- Item 18 (tabs Status, Tools, Software) stays listed: needs new routes, ui.md section 11 item 8.

## PR F. Device Settings tab (branch `ext/device-settings-match-mockup`)
- **S1 (items 20, 21):** On the Settings tab the header collapses to one line with the "Every change can undo itself" pill; the "Device settings" title and paragraph go. Left list gets the search box and the System / Network / Expert grouping with count badges; the right panel gets its own tab row (General, Addresses handed out, Names, Advanced) where the current catalog groups allow it; rows use `FieldRow` (label, help, technical name, state marks); the `BasketBar` shows "N changes on <device>" with Discard and Review and apply. Same catalog, same save path, same preview, no new route.

## Review before merge (Claude)
Claude compares every PR's side-by-side itself at 1440 and 390; any diff left means the PR is fixed by Claude before merge. No "accepted" diffs.
