# UI: mockup vs build, 2026-11-21

Side-by-side images (left mockup, right build, normal demo data, real theme): Library `designs/ui-v3/mockup-vs-build/`. Rule (Nishant, 2026-11-18): mockup diffs are fixed, not accepted. Earlier merge reviews (#727, #729, #730) did not do this comparison; this is the first real one. Fix tasks: [ext-ui-mockup-fixes](../handoffs/ext-ui-mockup-fixes.md).

Compared: Home (light 1440, dark 1440, light 390), Devices (1440), Map (1440), Wi-Fi (1440), Device overview (light 1440), Device Settings tab (dark 1440; the `settings-*` mockups are the device Settings tab, not the app Settings page). Not compared: the setup mockup is the Add access point wizard (`FlowShell`), which needs a click path in the demo; first-run setup (N1a) and the app Settings page have no mockup. 390 mockups of Home, Device and Settings were only skimmed (shots in the Library folder).

## Home (`home-*`)
1. Needs-you card: mockup has a warm tint, the device drawing, "I checked, try again" as primary, the "Next: ..." line and "See both"; the pager dots sit top right. Build: plain white card, no drawing, no Next line, dots below, "See all 4" outside the card.
2. Sidebar: mockup shows red count badges on Devices and Updates; build shows grey counts (Devices) and none on Updates.
3. Tiles: Wi-Fi clients sub-line is "8 on 5 GHz · 4 on 2.4 GHz" in the mockup, "Connected to your access points" in the build. "Data today" sparkline is a real small line in the mockup; the build's sparkline is flat and the usage chart below is huge (usage chart kept by decision, but its height should match the devices card height or sit below the fold).
4. "Do something": mockup 2x2 grid of icon tiles; build four full-width rows.
5. Your devices rows: mockup uses device drawings and status pills "Update ready / Changed outside / Offline"; build uses a tiny icon and the pill only for Online/Changed/Offline, with an extra "N clients" text column.
6. Recent activity: mockup rows have a kind icon on a tinted tile and bold names; build rows lead with generic icons and "demo ..." text.

## Devices (`devices-light-1440`)
7. Mockup is a Cards view: filter chips (All, Online, Needs you, Update ready), Cards | Table switch, one card per device with drawing, status pill, address, connected, firmware pill, and a "Got a new router or access point?" card. Build shows only the Table view with four KPI tiles, and no Cards view, no Update-ready chip, no setup card. (UX5.)
8. Page subtitle: "Every OpenWrt device you manage." vs "Every device OpenManage looks after."

## Map (`map-light-1440`)
9. Mockup: floor tabs in the page header (Ground floor, Upstairs, +), icon tool rail, one floating toolbar (Wi-Fi reach switch plus Strong/Good/Weak legend), large canvas with thick wall lines, side panel tabs "Who is where / Rooms / Walls", amber suggestion card, device list with signal bars. Build: a second "Floor plan" heading and text under the page title, floor tabs as chips inside the card, three rows of controls (legend, switches, Tracking settings) above a short canvas, side panel tabs "Room | Walls" plus "Devices | Roaming" (two tab rows), device list with a long note per row, and a large "Time in rooms" table below.
10. Canvas: mockup draws reach as concentric circles per access point in blue/green; build draws a green wash that fills the whole canvas, so room lines and labels lose contrast.

## Wi-Fi (`wifi-light-1440`)
11. Suggestions card: mockup has an illustration and three buttons (primary, "Why?", "Not now"); build has an amber-edged card without picture and with "Review / Later".
12. Network cards: mockup shows name, security chips (WPA2 / WPA3, 2.4 GHz, 5 GHz), "Show QR" and "Password" buttons, a status pill (fast roaming 1 of 3, kept off, kept apart) and Details; build shows one card with Password only, a "Differs · review" link.
13. "Air around you" channel chart exists in the mockup only (needs stored channel data, not built).
14. Build shows a "No snapshot yet" banner at the top and three stacked panels (best-practice, advanced RADIUS, Wi-Fi score) the mockup does not have.

## Device page (`device-light-1440`, `device-dark-390`)
17. Header: mockup is one card with a large device drawing in a tile, name, status and role pills, model and uptime line, a facts row (address, firmware, connected, last backup), Back up now, Run check and a menu. Build has no card, a smaller drawing, and no uptime line.
18. Tabs: mockup has Overview, Settings, Status, Tools, Backups, Firmware, Software; build has four (Status, Tools, Software need new routes: ui.md section 11 item 8).
19. Overview: mockup leads with a "Firmware 24.10.5 is ready for this device" banner and a "Review update" button, then Ports ("3 of 5 in use", tiles with LED and speed), Connected now (device, how, signal, today). Right column: Wi-Fi radios (per band channel, width, clients, Clear/Busy air pill), Health (three big numbers: processor, memory, storage), What changed (New pill). Build leads with a full-width "Set up this router" card, then Ports, Connected now; right column has Health as text only, What changed with a "Keep it" button and a "No Wi-Fi on this device?" card. No Wi-Fi radios card, no health numbers, no firmware banner.

## Device Settings tab (`settings-dark-1440`, `settings-light-390`)
20. Header: mockup collapses the device header to one line (small drawing, name, Online pill, model, address, updated time) plus an "Every change can undo itself" pill; build keeps the large header and adds a "Device settings" title and paragraph above the editor, so the editor starts far lower.
21. Editor: mockup left list has a search box and groups System (Name and time, Access, Services, Storage), Network (Interfaces, Wireless, DHCP and DNS with a count badge, Routes, Firewall) and Expert (All settings); the right panel has its own tabs (General, Addresses handed out, Names, Advanced), rows with label, help and monospace technical name, state marks (Edited, Changed outside), and a floating basket bar "2 changes on Main router / Discard / Review and apply". Build has no search box, a different grouping, a flat "Not on this device" demo state, no tabs in the panel, and no basket bar. (The basket bar and `FieldRow` exist as kit parts, UX9, but are not applied here.)

## Cross-page
15. Page header: mockup puts the page icon and title tight under the top bar with a one-line subtitle; build has more vertical space and the title block is lower.
16. Coach mark (new, W3) sits over page content in the bottom right and covered the last device rows in two shots; move it so it never overlaps content (e.g. above the bottom bar on phones, outside the main column on wide screens).
