# UI redesign (v3): review and build plan

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map) · builds on [ui.md](ui.md)

No UI change from store review R5/R16/R20/R30 beyond the live data rule in [ui.md](ui.md#live-data-rule). A "could not store the last read" line on the device page is still open (the warning shows on "What changed" and as an attention card).

Status: design review, 2026-11-16. Decisions answered by Nishant the same day (section 6). UX0-UX3 built (#636, #638-#640); the rest follows the goal review order (phase 4: UX8, UX13, UX4). Placement re-checked 2026-11-17 against every feature planned after this review (section 1.4): all fit the built shell and kit, none needs a new sidebar item or page.

Goal: a fancy, polished, logical interface that welcomes a newbie and does not slow an expert. Icons, pictures and motion where they help. One product look on every page.

Scope: every built page and every planned feature in [plan.md](../plan.md), [ui.md](ui.md), [one-button-setup](one-button-setup.md) (OB0-OB6), settings-full (L0-L24, PR #616), [connections](connections.md) (C0-C9), [device-data](device-data.md), [guided-care](guided-care.md), [bandwidth](bandwidth.md), [vlans](vlans.md), [radius](radius.md), [ap-only-mode](ap-only-mode.md) (AO0-AO7), [openUF ideas](ideas/openuf-ideas.md), usteer steering ([wifi](wifi.md) decision 7), [goal review](reviews/goal-review-2026-11-16.md) (N, E, A items).

Mockups (2x PNG, project files `designs/ui-v3/`; HTML source in `designs/ui-v3/src/`):

| Screen | Files |
|---|---|
| Home | `home-light-1440`, `home-dark-1440`, `home-light-390` |
| Devices | `devices-light-1440` |
| Device page | `device-light-1440`, `device-dark-390` |
| Wi-Fi | `wifi-light-1440`, `wifi-dark-390` |
| Set up a device (guided flow) | `setup-light-1440`, `setup-light-390` |
| Device settings, Expert | `settings-dark-1440`, `settings-light-390` |
| Map with Wi-Fi reach | `map-light-1440`, `map-dark-1440` |
| Today, for comparison | `current/*.png` |

Mockups show direction, not final pixels. Data in them is invented.

Contents:

1. [Audit and navigation](#1-audit-and-navigation)
2. [Simple and Expert: progressive disclosure](#2-simple-and-expert-progressive-disclosure)
3. [Visual system, motion and pictures](#3-visual-system-motion-and-pictures)
4. [Screens](#4-screens)
5. [Build slices](#5-build-slices)
6. [Decisions](#6-decisions)

## 1. Audit and navigation

### 1.1 Verdict

The v2 work gave a sound base: tokens, a shared kit, light and dark, phone layouts. Three things are still missing.

1. **Hierarchy.** Most pages are a stack of cards of equal weight. Nothing says "look here first".
2. **Identity.** No pictures, no motion language, every device is the same glyph. It reads as an admin template.
3. **Two audiences.** Simple mode hides pages. It does not change depth. Experts get no compact view, no shortcuts and no quick way to a deep setting.

### 1.2 Findings

Walked every page and tab in demo mode (`VITE_DEMO=1`, main `b993be7`) at 1440 and 390 px. No page scrolls sideways at 390 px.

| # | Where | Problem | Fix (slice) |
|---|---|---|---|
| A1 | Home | "Needs you", the most important thing, sits in a one-third column. Text wraps one word per line and the third item is cut off. | Full-width guided card, one item at a time (UX4) |
| A2 | Home | Four KPI tiles, a chart, a troubleshooter, a table and a feed, all the same weight. No picture of the network. | Hero with the network picture and one verdict sentence (UX4) |
| A3 | Home | "Something's wrong?" card touches "Your devices" with no gap. The usage card leaves a blank band beside the taller column. | Grid with fixed gaps, cards size to content (UX0, UX4) |
| A4 | Shell | Sidebar background stops at one screen height; long pages show a bare strip below it. | Sidebar fills the page height (UX2) |
| A5 | Addresses | Two tab rows (Devices · Checks · Addresses, then Overview · Addresses · Reservations · Address plan · Automatic). | Addresses becomes its own page, one tab row (UX5, already in ui.md section 11) |
| A6 | Device page | Tiles repeat the header: "Status: Online", "Role: Main router". "Details" repeats it a third time. | Header carries the facts once; tiles show live numbers only (UX6) |
| A7 | Device page | "Wiring" is a form (a setting) on Overview. | Moves into the Ports card as an edit action (UX6) |
| A8 | Device settings | Three levels of navigation on screen: sidebar, device tabs, settings list. Rows say "Not on this device". | Settings list stays, hides rows the device does not have; phone shows it as one picker (UX9 with L7) |
| A9 | Wi-Fi > Networks | A password form is always open. Best-practice checks, RADIUS and "Wi-Fi score (test)" are stacked under the network table. | One card per network with Show QR and Password buttons; checks feed the one Suggestions card (UX7) |
| A10 | Wi-Fi > Roaming | Four sections (check, profile, learned settings, advisor) give overlapping advice. ui.md F3 asked for one Suggestions card; the page still has four. | One guided Suggestions card on Networks; Roaming tab keeps the evidence for experts (UX7) |
| A11 | Many pages | Too many banners: "No snapshot yet", "Demo data", "No usteer", offline notes. When everything is highlighted, nothing is. | Banner budget: one per page, the rest become quiet lines or Home items (UX12) |
| A12 | Firmware updates | Stepper marks step 2 as current while the page still asks you to choose. Large empty page. | Guided flow shell, one step on screen (UX8) |
| A13 | Map | Tools, legend, room chips and "How placement works" crowd the canvas. The side panel repeats the same sentence under each client. | Canvas fills the card; floating tool rail and side panel; one hint, shown once (UX10) |
| A14 | Network | Topology nodes are small in a large white card ("1 cl" labels). Three more cards repeat the same facts as tables. | Large network picture; tables move into a side panel (UX11 with C1-C9) |
| A15 | Many pages | Section titles sit sometimes inside a card, sometimes above it. Uneven rhythm. | Rule: a title always lives in its card header (UX12) |
| A16 | Words | "snapshot", "SSID", "usteer", "DHCP host", "SSH key installed" on Simple surfaces. | Plain word first, technical word beside it in Expert only (section 2) |
| A17 | Motion | Six unrelated keyframes. No page, card or dialog transitions. | Motion tokens and rules (UX0) |
| A18 | Phone | Device header puts three rows of buttons and wrapped tabs before any content. | One primary button, rest under the menu; tabs scroll sideways (UX6) |
| A19 | Experts | Search finds pages and devices only. No shortcuts, no compact tables, no way to pin things. | Command palette, shortcuts, density, pins (UX3, UX14) |

Pitfalls of feature-heavy apps that these map to: navigation that mirrors the code instead of the user's job (A5, A8), every feature claiming top-level space (A2, A9), warnings without ranking (A11), and hiding features from beginners instead of layering them (A19).

### 1.3 Navigation

Rules:

1. The sidebar lists **places**, never actions. At most 12 items (ui.md section 8 rule stays).
2. The **command palette** reaches everything: pages, devices, clients, settings, actions.
3. **Home** says what needs doing. The user should rarely need the sidebar to fix a problem.
4. **One tab row per page.** A second level is a segmented control inside a card, or the settings list.
5. One device = device page. Whole network = sidebar page. A preference = Settings. (ui.md section 8, unchanged.)

Sidebar, 11 items in three groups:

| Group | Item | Tabs (Expert-only in italics) | URL |
|---|---|---|---|
| Overview | Home | – | `/` |
| | Devices | Devices · Checks | `/devices`, `/checks` |
| | Map | floors as tabs | `/floor-plan` |
| | Usage | Overview · Devices · Clients · *Live* (B3) | `/usage` |
| Network | Wi-Fi | Networks · Clients · *Roaming* · Channels | `/wifi` |
| | Guest Wi-Fi | Share · Guest keys · Send to chat | `/guest-wifi` |
| | Addresses | Overview · Addresses · Reservations · *Address plan* · *Automatic* | `/addresses` |
| | Connections | Picture · *VLANs* · *Path test* | `/network`, `/network/plan`, `/network/path-test` |
| Care | Updates | Firmware · *Rollouts* · *Software* · *Extra packages* | `/firmware…` |
| | Activity | – | `/activity` |
| | Settings | General · Schedules · Notifications · Integrations · People · Appearance | `/preferences` |

- No URL changes. "Updates" and "Connections" are label changes only (decision 1).
- People moves into Settings (ui.md section 11.2). `/people` keeps working.
- Expert can collapse the sidebar to a 64 px icon rail. It collapses by itself under 1100 px.
- Expert can pin devices and pages to a "Pinned" group at the top (UX14).
- Phone: bottom bar Home · Devices · Wi-Fi · Map · More. "More" opens a sheet with the rest.
- Top bar: search (opens the palette) · Simple/Expert switch · theme · bell · account. Account menu: Change password · Two-step login · API tokens (Admin) · Sign out.

Device page tabs: Overview · Settings · *Status* · *Tools* · Backups · Firmware · *Software*. Simple shows four tabs, Expert seven. Same URLs either way.

### 1.4 Where each planned feature goes

| Planned | Place |
|---|---|
| One-button setup OB1-OB3 (OB1 and OB2 preview built: `SetupPreview.tsx`, card on the device overview, Apply off; next AP asks only the name) | Guided flow shell (UX8). Entry: Home "Add a device", Devices "Set up a new device" card, device page button |
| OB0b first contact (prepare helper, 6.1 path A) **built** (`PrepareDevice.tsx`; reached from the Home empty state; the DHCP-off check waits for enrolment) | One `FlowShell` step: two tabs "Command" and "In the device web page" (LuCI click path for the device's version), each a copy block; numbered sub-steps (copy, disconnect this PC when computed, cable, run, reconnect, Check); "Check" names the failed step; one-line undo block under "Prepared it but changed your mind?" |
| Shown-once secrets (N1a recovery key, OB1/OB3 device password, API token) | One kit part: value in mono, Copy, "I saved it" tick that unlocks Continue; never shown again |
| OB4 smooth internet (SQM), OB5 tuner | Guided card on Home and on the router's Overview; details in Settings > Services |
| OB6 link by Wi-Fi (security lines, OB6a) | Guided flow from Connections and the AP's Overview |
| NO2 faster routing ([offload](offload.md)) | Guided card on the router Overview and on AP radios; details in Settings > Services |
| Full settings L6-L8 | Device > Settings: Simple cards, search, basket bar (UX9 gives the kit parts) |
| L9-L21 coverage | Settings list groups: System · Network · Services · Expert |
| L22 Status, L23 Tools | Device tabs Status and Tools (Expert) |
| WPA3 and OWE (L14), device HTTPS certificate (L11), watchcat (L19) | Security choice on the network editor (Wi-Fi > Networks > Details, Expert; Simple shows only the recommended WPA2 and a guest "Open but encrypted" option with the compatibility sentence); "Trusted certificate" card in Settings > Access (Expert); "Restart if the internet is gone" switch with its limits on the router's Services card (Expert), one attention card per automatic restart |
| IGMP snooping (L13) | Expert only: switch on the bridge row in Settings > Network, with the known-issues list in the preview; a recommendation `GuidedCard` appears on Home only when the store shows IPTV or heavy multicast |
| Find this device (L23), status light (L19) | "Find this device" in the device header menu (both modes), on the setup result card and as a palette action; status light in Settings > Lights |
| Block this device (L18, L14), Pause this device (goal review N7) | Client row menu (Wi-Fi clients, Addresses, device "Connected now"); lands in the basket like any edit; a paused client shows a "Paused until" pill with Resume |
| Board facts (S14) | No screen; a field the device cannot do is hidden with a "Why?" reason |
| Connections C1-C9, C3p probe | Connections > Picture; ask cards also appear on Home as guided cards |
| B3 live connections | Usage > Live; a "Live" pill on the Home data tile |
| VLAN work, firewall editor | Connections > VLANs |
| RADIUS | Wi-Fi > Networks "Wi-Fi sign-in" card; users in Settings > People |
| Wall types, coverage arcs | Map: "Walls" section in the room panel and "Wi-Fi reach" toggle (UX10b-UX10d) |
| "Fix roaming automatically", guided-care trials | The one Suggestions card on Wi-Fi and Home |
| Wi-Fi on-times and Pause (R10) | Wi-Fi > Networks card: "On-times" line, edit in a drawer, "Pause now" in the card menu (any network); Guest Wi-Fi page: "Pause guest Wi-Fi" button and the schedule line |
| usteer steering (decision 7, 7b, 7c) | Simple: the Suggestions card offers "Let OpenManage manage steering" once, then tuning values as normal guided items (one-click apply through preview). Expert: Wi-Fi > Roaming holds the switch, the per-device setup list (ok, partial, failed + Retry) and the tuning history with Undo per step. Per-network "Auto-tune" and "Hard kick" switches in the network card's Details drawer (hard kick with its warning). Setup failure: one Home guided card |
| Smart-home network (R11), tuning advice | Wi-Fi > Networks "Add a network for smart-home devices" (guided flow); advice in the one Suggestions card |
| Radar events (R12) **built** | Wi-Fi > Channels: the auto channel card's per-radio rows, one muted "Radar seen N times on channel X, last …" line per channel ("at least" above 100); advice in Suggestions |
| Client quality word (G7a) | Word pill in "Connected now" and Wi-Fi clients; reason in the "Why?" drawer |
| New-device alerts, rogue DHCP, wake-on-LAN | Home guided cards; Addresses row actions |
| Port forwarding, VPN, dual WAN, DDNS | Device > Settings (router only): Simple "Open a port" card; rest under Services |
| USB storage | Device > Settings > Storage |
| Guest network creation (E4) | Guest Wi-Fi page, guided flow |
| Phone app (PWA) | Same shell; nothing new to place |
| AP-only mode ([ap-only-mode](ap-only-mode.md), AO1) | No new page. Router-only items stay in place, greyed with the "Needs an OpenWrt router" card (`GuidedCard` variant, "Why?" in Simple, reason list in Expert); a page Simple already hides stays hidden. Devices: "Main router, not managed" card with greyed router `DeviceArt` (no LEDs, no actions). Home: one calm card with "Check my router" (only when no router is added) and "Add an OpenWrt router". Palette: router actions open the grey card. |
| AP-only Addresses (AO3) | Addresses page: source line "seen on the network", Reservations tab becomes "Reserved on my router" with the copy list, "Find everything on my network" button + schedule (Expert shows the interval) |
| Shared guest network (E5) | Guest Wi-Fi page, guided flow next to E4, with the plain "guests share your home network" line on the card |
| Foreign router node (AO5) | Connections > Picture and Map, same node style as an unmanaged switch |
| Router question and check (AO2) | First run: one `FlowShell` step after the admin account, before "Add your first device" ("What is your main router?"). Later: "Check my router" on the AP-only Home card and the foreign router's card; "Your router looks like OpenWrt" as a Home guided card |
| Replace or keep both routers (AO6) | `FlowShell` from the foreign router's card and the add-router flow; double-router explainer as a guided card |
| Lease import (AO7) | Addresses > "Reserved on my router" tab: "Import names from my router" button, drawer with paste or upload |
| Two-step login (TOTP, E1) | Account menu "Two-step login": drawer with QR, code check, recovery codes (shown-once part). Settings > People shows who has it on (Admin) |
| API tokens (E2) | Account menu "API tokens" (Admin) and Settings > Integrations: list, create (scope, expiry), token shown once |
| OpenManage itself: update notice, own backup, "If OpenManage is down" sheet (N2, A6) | Settings > General: "Update ready" line, backup schedule and "Back up now", "Print emergency sheet" |
| Alerts by chat (N6) | Settings > Notifications: chat destinations from Guest Wi-Fi listed as alert targets |
| Internet health (N7) | Home hero fact line ("Internet up 99.8% this week") and a Usage > Overview card with outages |
| Untested writers labelled Beta (N8) | `Pill` "Beta" beside the action button and in the review drawer, plain line "Not yet tested on a real device" |
| Reset this device (A4) | Device header menu (Expert, Admin), typed name, pinned backup first, then the set-up `FlowShell` |
| Join a Wi-Fi network (A5) | `FlowShell` from the device page, same unplug-and-verify steps as OB6 |

Nothing above needs a new sidebar item, a new page or a new layout pattern: everything is a card, a drawer, a `FlowShell` step, a menu item or a palette action. New kit needs are small and land with their slice (copy block and shown-once part with UX8). AP-only mode greys items, it never removes or adds one, so the layout does not jump when a router is added. Rule for later features: add a row here in the same PR; a feature that needs a new sidebar item or page asks Nishant first.

## 2. Simple and Expert: progressive disclosure

### 2.1 One app, two depths

One switch in the top bar: **Simple | Expert**. It replaces the toggle in Settings. It uses the existing `simple_mode` preference (`PUT /api/preferences/ui`); new users already start in Simple.

It is not two apps. Same pages, same URLs, same safety. Each page has three layers:

| Layer | Content | Simple | Expert |
|---|---|---|---|
| 1 Verdict | One sentence and one button | shown | shown |
| 2 Details | Per-device rows, evidence, options | on click ("Details") | open |
| 3 Raw | Technical names, exact values, raw config | hidden behind "More" | on click |

### 2.2 Patterns

| Pattern | Simple | Expert |
|---|---|---|
| Problems and suggestions | One guided card at a time, recommended answer filled in, "1 of 3" | The same items as a list, all visible; each still applied one at a time |
| Words | Plain: "Wi-Fi name", "Address kept for" | Plain label plus the technical name in small mono text: `dhcp.lan.leasetime` |
| Lists | Cards with pictures | Tables: sort, column chooser, compact rows |
| Density | Rows 44 px, roomy cards | `data-density="compact"`: rows 32 px, tighter cards |
| Tabs | The everyday ones | All |
| Explanations | "Why?" link on every suggestion | Same link; "Don't explain again" per kind |
| Settings | Seven plain cards (settings-full 3.2), "More settings" link | Full list, search, All settings |
| Keyboard | All shortcuts, with the `?` sheet and key hints on buttons | Same shortcuts, no hints |
| First visit | One coach mark per page, dismissed forever | None |
| Motion | Full | Entrance stagger and count-up off |

Shortcuts (both modes; shown with `?`): `Ctrl/⌘ K` palette · `g` then `h d w a m u s` go to Home, Devices, Wi-Fi, Addresses, Map, Updates, Settings · `/` search this page · `j` `k` move in a list · `Enter` open · `e` edit · `r` refresh · `[` collapse sidebar · `Esc` close. Single-key shortcuts work for everyone (decision 3): they are an easy win for newbies too. They never fire while the user types in a field, and none of them changes a device by itself.

Command palette (both modes). Sections: Go to (pages, tabs) · Devices · Clients · Settings (labels from the L1 catalog, jumps to the field) · Actions ("Back up Living room", "Run check", "Share guest Wi-Fi", "Switch to dark"). Actions that change a device open their normal preview; the palette never applies anything by itself.

Workspace (Expert, UX14): pin devices and pages to the sidebar; reorder or hide Home cards; choose table columns. Saved per user in `ui_prefs`.

### 2.3 What Expert never skips

Preview, backup, 60-second automatic undo, typed device name before a flash, password before a restore. Expert removes explanation and clicks, not safety. The win for experts is the basket (many edits, one review), the palette and density.

### 2.4 Help that fits both

- **Smart defaults.** Every question arrives answered. The user confirms.
- **"Why this?"** popover beside a recommended value: one sentence, then the technical reason.
- **Locked fields say why and where** ("Edit in Addresses, so there is one list").
- **Empty states teach:** picture, one sentence, one button.
- **First run:** welcome screen, "Add your first device", guided setup, then a "Finish setting up" card on Home (backups schedule, alerts, map, guest Wi-Fi) until all four are done or dismissed.
- **Growing up:** when a Simple user opens "More" three times on one page, show once: "Expert mode keeps these open." Never switch by itself.

## 3. Visual system, motion and pictures

### 3.1 Direction

Calm, bright, layered. Keep what v2 decided (Plus Jakarta Sans, blue for action, one hue per section, tokens only) and raise the craft: stronger type, softer depth, a few floating glass surfaces, pictures of real things (devices, the network, the home).

Colour meaning (never mixed):

| Colour | Means |
|---|---|
| Blue | An action you can take |
| Violet | A suggestion from OpenManage |
| Green | Working |
| Amber | Needs you |
| Red | Broken or offline |
| Section hues | Icon tiles only, for finding your place |

Dark theme is deep navy, not black, so shadows and glows still read.

### 3.2 Tokens (add to `theme.css`, both themes; values from the mockup `mock.css`)

| Group | Change |
|---|---|
| Canvas | `--bg` plus two soft radial tints at the top (violet, cyan). Light `#f2f4fb`, dark `#0a0f1e` |
| Surfaces | dark: `--surface #121930`, `--surface-2 #172040`, `--surface-3 #1c274a`, `--line #232e52` |
| Hero | `--hero-a`, `--hero-b`, `--hero-c` gradient stops (one hero per page at most) |
| Glass | `--glass: color-mix(in srgb, var(--surface) 92%, transparent)` with `backdrop-filter: blur(14px)` |
| Radius | `--r-card 18px`, `--r-ctl 11px`, `--r-hero 24px` |
| Shadow | `--shadow-1` card, `--shadow-2` floating; dark adds a 1 px inner top highlight |
| Device art | `--art-body`, `--art-body2`, `--art-line` |
| Density | `--row-h 44px` (compact 32), `--card-pad 20px` (compact 14) |
| Motion | section 3.5 |

Depth has three levels only: canvas, card, floating. Glass is for floating things only: top bar when scrolled, phone bottom bar, basket bar, palette, map panels. Never on cards.

### 3.3 Type

Plus Jakarta Sans. Display 32/800 (hero only) · h1 27/800 · h2 19/700 · card title 16/700 · body 14 · small 13 · label 12/700 · group 11/700 uppercase. Headings use tight tracking (-0.02 to -0.03 em). Addresses, MACs, versions and technical names in system mono 12.5. Tabular numbers in tiles and tables.

### 3.4 Icons and pictures

- **Icons:** Lucide, already bundled. Stroke 1.9. Sizes 16 (buttons, tabs), 18 (nav, card tiles), 20 (phone bar), 24 (page header). Every card header and empty state has one.
- **Device art** (new, `DeviceArt`): small SVG drawings: router, access point (disc), access point (desk), switch, unknown. Chosen by role and model family; access point defaults to desk, disc only on a clear ceiling-model name (whole-word match). LEDs follow live state: green online, amber needs you, grey offline; a soft pulse when traffic flows. Used on device cards, device header, Home list, setup flow. No per-model photos (decision 4).
- **Network picture** (new, `NetworkPicture`): internet, router, access points, client counts, links. Dots travel along live links; a broken link is dashed and red. One renderer for the Home hero (small) and Connections (large, pan and zoom). Fed from the store and, later, the connections module.
- **Spot illustrations** (new, `Illustration`): about eight two-tone SVGs for empty states, first run, success and error. Built from tokens so they follow the theme. Under 3 KB each.
- **Port strip:** rear-panel view with glowing LEDs (keeps the look Nishant liked in S14a).
- **Charts:** hand-rolled SVG stays. Add `Sparkline` and `SignalBars`.
- No CDN, no stock photos, no raster images except the user's own floor plan. No new packages.

### 3.5 Motion

Tokens:

| Token | Value | Use |
|---|---|---|
| `--dur-1` | 120 ms | hover, press |
| `--dur-2` | 200 ms | enter, toggle, tab |
| `--dur-3` | 320 ms | drawer, dialog, guided card |
| `--dur-4` | 600 ms | map camera, success |
| `--ease-out` | `cubic-bezier(.2,.8,.2,1)` | most things |
| `--ease-spring` | CSS `linear()` spring curve, falls back to `--ease-out` | things that move into place |

What moves:

| Trigger | Motion | Time |
|---|---|---|
| Open a page | Content fades in and rises 8 px | 200 ms |
| First load of a page | Cards appear one after another, 40 ms apart, six at most | once per visit |
| Change page in sidebar | Active pill slides to the new item | 320 ms spring |
| Hover a card you can click | Lifts 2 px, shadow grows | 120 ms |
| Press a button | Scales to 0.98 | 120 ms |
| Flip a toggle | Knob springs across | 200 ms |
| Number first shown | Counts up | 600 ms |
| Number changes on refresh | Cross-fades | 200 ms |
| Guided card: next item | Slides left, dots follow | 320 ms |
| Drawer, dialog, sheet | Slides in with spring; backdrop fades | 320 ms |
| Command palette | Fades in, scales from 0.98 | 120 ms |
| First edit in settings | Basket bar springs up; count bumps on each edit | 320 ms |
| Apply steps | Step line fills; tick draws itself; one soft ring on final success | 400 to 600 ms |
| Live link in network picture | Dots travel along the line | 1.2 s loop |
| Device LED with traffic | Soft pulse | 2 s loop |
| Loading | Skeleton shimmer | 1.2 s loop |
| Map: turn on Wi-Fi reach | Arcs grow out from each access point | 600 ms |
| Map: client moved room | Dot glides | 600 ms |

Rules:

1. Motion explains a change or shows something is live. No decoration loops.
2. Nothing the user waits on takes over 320 ms. Input is never blocked by an animation.
3. A data refresh never re-runs entrance animations and never moves layout.
4. Only `transform` and `opacity` animate.
5. Loops stop when the tab is hidden and when a device is offline.
6. `prefers-reduced-motion`, or "Reduce motion" in Settings > Appearance: fades only, loops off.
7. Expert: entrance stagger and count-up are off.
8. CSS and small hooks only. No animation library.

### 3.6 New kit parts (`web/src/components/ui/`)

`DeviceArt` · `NetworkPicture` · `Illustration` · `GuidedCard` (one item, pager dots, primary, secondary, Later) · `FlowShell` (full-screen guided flow; step parts: copy block, numbered sub-steps, shown-once secret) · `Drawer` · `Toast` · `BasketBar` · `FieldRow` (label, help, technical name, control, state marks) · `CommandPalette` · `ModeSwitch` · `Sparkline` · `SignalBars` · `PortStrip` (from the existing ports cards) · `BottomSheet`. All follow ui.md: typed props, tokens only, four states, keyboard and focus.

## 4. Screens

### 4.1 Home (mockups `home-*`)

Top to bottom:

1. **Hero** (one gradient card). Left: greeting, one verdict sentence ("Your network is up. 2 things need you."), one fact line, primary "Fix the first one", secondary "Something's wrong?" (opens the existing troubleshooter in a drawer). Right: the network picture. *Motion:* dots on live links, numbers count up. *All good:* hero turns calm green-blue, verdict "Everything is working", button "See what was checked".
2. **Needs you**, a `GuidedCard`: one item, plain cause, one primary button, device art. "Next:" line shows what follows; "See both" opens the list. Expert sees the list directly. Sources: the existing attention feed, claim checks, tidy-up cards, later connection ask cards and the SQM offer.
3. **Four tiles:** Online, Wi-Fi clients, Data today (sparkline), Updates. Each opens its page.
4. **Network usage chart** stays on Home (decision 6): the existing 24-hour area chart, full width, with a link to Usage. The mockups do not show it.
5. **Your devices:** art, name, model, one fact, status pill. Row opens the device.
6. **Do something:** Add a device · Share guest Wi-Fi · Make Wi-Fi better · Back up a device.
7. **Recent activity:** three plain sentences, link to all.

Phone: hero, guided card, tiles two by two, chart, then the rest. Bottom bar floats.

Moved on Home: the always-open troubleshooter becomes a hero button that opens it in a drawer. Nothing is removed.

### 4.2 Device page, the main workspace (mockups `device-*`, `settings-*`)

1. **Header card:** large device art with live LEDs, name, status and role pills, model, then four facts once (address, firmware, connected, last backup). Right: "Back up now", "Run check", menu (Find this device, Restart, Rename, Reset (Expert), Remove). Phone: one primary button; the rest in the menu.
2. **Tabs:** one row, icons and labels. Simple four, Expert seven. Scrolls sideways on a phone.
3. **Overview, left column:** a guided card when this device needs something (update ready, changed outside, set up this access point). **Ports** strip with LEDs, what is plugged in, speed warnings ("100 Mb, slow cable?"); click a port to name it; "Edit wiring" lives here. **Connected now** table with signal bars.
4. **Overview, right column:** Wi-Fi radios (channel, clients, "Clear" or "Busy air"), Health (processor, memory, storage, checks), What changed.
5. **Settings tab** (per settings-full section 4). Simple: seven plain cards. Expert: search box, list grouped System · Network · Services · Expert with a count of pending edits per group, `FieldRow`s with marks "Edited" and "Changed outside", locked rows that say where to edit, and the **basket bar** floating at the bottom: "2 changes on Main router · Discard · Review and apply". Phone: the list becomes one picker above the form.
6. **Review and apply:** drawer with plain before and after lines, warnings with a tickbox each, then live steps: Backup taken, Sent, Waiting, Checking we can still reach it, Kept. Tick draws on each step.

### 4.3 Other pages

| Page | Redesign | Mockup |
|---|---|---|
| Devices | Filter chips with counts; Cards or Table switch (Simple opens Cards, Expert opens Table); dashed "Set up a new device" card with art | `devices-*` |
| Guided flows | `FlowShell`: left panel shows device art and a checklist of done and coming steps; right panel shows one question with its recommended answer, "More choices" disclosure, Back and Continue. Phone: left panel shrinks to a header. Used by add device, set up AP or router, firmware update, restore, guest network, link by Wi-Fi. Typed-name confirm unchanged. | `setup-*` |
| Wi-Fi | Suggestions `GuidedCard` on top. One card per network: name, security, bands, access points, connected count, Show QR, Password, one roaming status pill, Details. Right: access points with art and load, "Air around you" channel bars with one verdict sentence. | `wifi-*` |
| Map | Canvas fills the card. Floating tool rail (select, room, wall, device, measure), floating legend with the "Wi-Fi reach" toggle and "an estimate, not a measurement", zoom bottom-left, side panel with tabs Who is where · Rooms · Walls. Reach drawn as three bands per access point, clipped to the house. Subtle selection style (fixes ui.md 11.4). | `map-*` |
| Connections | Large network picture with pan and zoom; click a node for a side panel (ports, what is behind it, "Is this right?" ask). Switches and tables move into the panel. | – |
| Addresses | Own page. Top: one bar per network (used and free). Conflicts as one guided card. Tables below. | – |
| Usage | Range control, one area chart, per-device bars with art, top clients. Live tab later. | – |
| Updates | Device cards with "Latest", "Update ready", "Old". Pressing Update opens the guided flow. Expert tabs unchanged in function. | – |
| Guest Wi-Fi | Big QR card with network picker, "Send to chat", guest keys list. | – |
| Activity | Day groups, icon per kind, filter chips, "What changed" merged in as a filter. | – |
| Settings | Tabs as in 1.3. Appearance: theme, mode, density, reduce motion. | – |
| Login, first run | Centered card on the gradient canvas with the network illustration; first run adds "Add your first device". Built (N1a): a fresh server shows `Setup` instead of sign-in: step 1 setup code (from the server log), name, password twice; step 2 recovery key shown once, copy button, tick box before "Continue to sign in". Demo preview: `/?setup`, code `demo-code`. | – |

## 5. Build slices

Ids are `UX0` to `UX15` (U and S ids are taken). Each slice: one thread, one PR, Sonnet, branch named by function. Every PR follows [ui.md](ui.md) and the `ui-build-standard` skill: kit components only, tokens only, four states, side-by-side images (mockup left, build right) at 1440 and 390, light and dark, Simple and Expert, normal and stress demo, with a "Differs from mockup" list in the PR body that the thread checks before merge (auto-merge only when empty and the layout guard is green; [audit](reviews/ui-v3-audit-2026-11-17.md) section 3), `scripts/ui-control-gate.sh`, axe clean, click audit, checklist in the PR body, plan.md line. No feature removed. No URL removed. No new package.

| # | Slice | Scope | Main files | Done when |
|---|---|---|---|---|
| UX0 **done** | Foundation | New tokens (3.2) in both themes; motion tokens and `motion.css` helpers (enter, stagger, press, shimmer); reduced-motion rule; `data-density`. No page layout change. | `web/src/theme.css`, `components/ui/ui.css`, new `components/ui/motion.css` | Every page still renders; no literals outside token blocks; with reduced motion on, no transform animation runs (test) |
| UX1 **done** | Kit parts | `DeviceArt`, `Illustration`, `Sparkline`, `SignalBars`, `GuidedCard`, `Drawer`, `Toast`, `FieldRow`, `BasketBar`, `BottomSheet`. Demo-only gallery page `/kit`. | `components/ui/*` (one file per part, under 200 lines) | Gallery shows every part in every state, both themes; Vitest for pure helpers; nothing used by pages yet |
| UX2 **done** | Shell | Sidebar groups and labels (1.3), full-height fix (A4), icon rail, glass top bar, `ModeSwitch` in the top bar (same `useUIPrefs`), phone bottom bar (Home, Devices, Wi-Fi, Map, More; active pill in the primary tint) with More sheet (also holds the support links, no longer drawn at the page bottom); phone top bar shows the page name at the left; search pill reads "Search devices, settings, actions" with a Ctrl K hint (Cmd K on Mac); `ModeSwitch` has icons, labels hidden on phones (G11-G13). People and Addresses move in the nav; old paths keep working. | `nav.ts`, `components/Sidebar.tsx`, `dashboard/AppShell.tsx`, `components/AppSettings.tsx` | `scripts/ui-nav-test.mjs` and click audit pass; every old URL opens the same content; mode switch survives reload |
| UX3 **done** | Command palette and shortcuts | Replace `GlobalSearch` with `CommandPalette` (pages, tabs, devices, clients, actions); shortcut map and `?` sheet; single keys in both modes, with key hints in Simple. | `components/GlobalSearch.tsx` → `components/ui/CommandPalette.tsx`, new `shortcuts.ts` | Every page reachable by keyboard only; typing in a field never fires a shortcut (test); actions open their normal preview |
| UX4 **part built** (look matches except the guided-card art and "Next:" line; usage chart kept by decision; [audit](reviews/ui-v3-audit-2026-11-17.md) G1-G8) | Home | Built: `HomeHero` (verdict sentence, fact line, "Fix the first one" or "See what was checked", "Something's wrong?" opening the troubleshooter in a `Drawer`) and `NetworkPicture` (gradient hero card like the mockup; glass tiles with icons for internet, router and up to five access points, each with name, "N connected" and status dot; dots on live links; offline device dimmed with dashed link; page greeting moved into the hero; no-overlap test for 1-5 access points; no fetch added); no page header on Home (greeting is in the hero); a row under the hero holds Needs you in the left 2/3 (Simple: `GuidedCard` one item at a time with "See all N" opening the list; Expert: the list, each item once, actions under the text on phones) and, from G6-G8, two columns like the mockup: left Needs you, "Your devices" as list rows with `DeviceArt`, model line, clients or last seen, one status pill and a chevron, then the kept usage chart and the setup cards; right a 2x2 of tiles (Online x/y, Wi-Fi clients, Data today with a sparkline, Updates N ready), "Do something" (Add a device, Share guest Wi-Fi, Make Wi-Fi better, Back up a device) and Recent activity with a kind icon per row (backup, firmware, Wi-Fi, people, device). Phone order: needs, tiles, devices, actions, chart, activity. Not yet: device art in the guided card, the "Next:" line. Hero with `NetworkPicture`, guided Needs you, tiles, usage chart (kept), devices list, actions, activity (4.1). Troubleshooter moves to a drawer. | `components/Home.tsx`, `components/attention/*`, new `components/NetworkPicture.tsx` | Zero, one and many attention items look right; all-good state; offline device shows a broken link; no fetch added (uses the shared network state) |
| UX5 | Devices and Addresses | Cards or Table switch (in the URL), chips, set-up card; Addresses as its own page with one tab row. | `components/DeviceTable.tsx`, `components/Ipam*.tsx`, `nav.ts` | A5 gone; 100 devices paginate; phone cards; the Backups and Device settings pickers use the mockup Devices card: art panel, name with status pill, model and role, address, firmware (2026-11-19) |
| UX6 **built** (2026-11-19: art header with facts row, Back up now + Run check, Activity and Remove under the menu, one primary on phone, tabs scroll sideways, two-column Overview, Wiring inside Ports; tabs unchanged: Overview, Settings, Backups, Firmware. Not built, needs backend or new routes: Status, Tools and Software tabs, firmware-ready banner, Wi-Fi radios and health-number cards) | Device page | Header with art, tabs by mode, Overview rework (A6, A7, A18), `PortStrip`. | `components/DevicePage.tsx`, `components/ports/*`, `DeviceWiringCard.tsx`, `DeviceRoleCard.tsx` | No fact shown twice; wiring edit reachable from Ports; phone header shows one primary button; the "No Wi-Fi on this device?" card needs `wifi_absent` or a stored snapshot with no radios; wired clients show the port name and kit `SignalBars` (2026-11-19) |
| UX7 **built** (2026-11-19: Networks tab = one Suggestions card (points at roaming check, advisor and best-practice results; details stay in their sections), one card per network with a Password action, Access points column, best-practice checks collapsed; no "Show QR" on main networks and no channel-crowding chart: both need data not stored) **earlier part built** (Roaming tab one-primary: the advisor leads with its primary in a plain header row, tinted card gone, Learned roaming rows secondary with kit pills and a flat run preview — audit P9 complete, 2026-11-19) | Wi-Fi | (usteer tuning suggestions and per-network Auto-tune switch land in the Suggestions card and Roaming tab after L14.) Network cards, one Suggestions `GuidedCard` (display merge of roaming check, learned settings, advisor, best-practice; no backend change), access-point and channel cards. Roaming tab becomes Expert evidence. | `components/WifiPage.tsx`, `WifiNetworks.tsx`, `WifiAdvisor.tsx`, `WifiRoaming.tsx`, `LearnedRoaming.tsx`, `BestPractice.tsx` | Each piece of advice appears once on the page; every old action still reachable; D4 holds (one way to change Wi-Fi in Simple); the snapshot banner is on Networks only with a quiet link elsewhere (2026-11-19) |
| UX8 **part built** (look matches `setup-*` since G9; tabbed copy block, sub-steps and Check button still missing) | Guided flow shell | `FlowShell` (two or more steps = full screen: gradient left panel with brand, device art in a glass tile, title and step checklist; right: "Step N of M", progress bar, Stop, the step, optional `footer` reassurance line; one-step flows and `short` (restore) keep the modal card; phone: left panel becomes a top strip; Esc and × ask "Leave this?" when `dirty`; `embedded` mode draws the same panels inside a page) and `SecretOnceCard` (value, copy, "I saved it" tick; used by first-run setup, later OB1). Built: add device, add AP wizard, SSH enrollment, restore, and the firmware "Update one device" view (embedded; its steps follow the real job through `onStep`, so the old 4-step stepper that disagreed with the page is gone, A12). Not yet: the tabbed copy block, numbered sub-steps and Check button with per-step reasons (OB0b adds them as step parts). No step logic changes; typed confirm untouched. | new `components/ui/FlowShell.tsx`, `AddApWizard.tsx`, `EnrollModal.tsx`, `UpgradePlan.tsx`, `UpgradeJob.tsx`, `RestoreModal.tsx` | Lab UI tests (`ui-add-ap-test.mjs`, `ui-backups-test.mjs`) pass unchanged in behaviour; Back never loses answers; Esc asks before leaving |
| UX9 | Settings look | Apply `FieldRow`, search box, `BasketBar` look to the settings shell. Built **inside** L6, L7, L8, not as a separate PR, so the shell is written once. | per settings-full | L6-L8 PRs match `settings-*` mockups |
| UX10 | Map | Full canvas, floating panels, side-panel tabs, selection style, the old fixed glow circle per access point is gone (2026-11-19). Wall types and reach are UX10b-UX10d below. | `components/floorplan/*`, `components/coverage/*` | Editor keys and drag still work; 390 px usable; A13 gone |
| UX10b **built** (2026-11-19: wall material per room side, "Walls" in the room editor, four labelled selects; wall lines use the material's dash and thickness, shared edges keep the stronger material; old plans read as all drywall) | Map: wall materials | Wall material per room side (open, glass, drywall default, wood, brick, concrete) stored inside the `floor_plan` JSON document (no migration); "Walls" section in the room panel; walls drawn as material-styled lines (dash differs per material, not colour only). Shared edge between touching rooms uses the stronger material. | `floor_plan.go`, `floorplan/Inspector.tsx`, `floorplan/RoomDetail.tsx`, `geometry.ts`, `PlanCanvas.tsx` | Set, save, reload keeps it; old plan reads as all drywall; editor keys and drag still work |
| UX10c **built** (2026-11-19: pure `estimateReach`, 72 rays per AP and band, three floors, shared walls once with the stronger material, calibration nudge clamped to ±8 dB) | Map: reach estimator | Server-side pure estimator, read-only route `GET /api/floor-plan/reach?band=`. Model `P0 - 10 n log10(d) - wall losses`; 72 rays per access point and band, three floors (-60, -67, -75 dBm, same as room verdicts); nudged by stored calibration fingerprints (max 8 dB). Derived on request, never stored, no device traffic. | new `cmd/openmanage/reach.go`, `api.md` | Table tests (no walls = analytic circle, brick halves reach, shared edge, nudge clamp); no device call |
| UX10d **built** (2026-11-19: nested heat from the three band polygons, dashed usable and weak arcs, three staggered travelling copies per online access point (transform and opacity only), the old fixed glow gone, legend in words with swatches and dashes, hover and tap dBm readout, per-AP reach in ft or m, 2.4/5 GHz switch in Expert, static with reduced motion or more than eight access points) | Map: reach drawing | Heat fill from nested band polygons, 3 staggered dashed arcs per online access point moving outward and fading (transform + opacity, off with reduced motion or more than 8 APs), legend in words with dash/pattern, hover readout "about -63 dBm, usable", per-AP reach in ft or m, 2.4/5 GHz switch, "estimate, not a measurement" note. | `components/coverage/ReachLayer.tsx`, `useReach.ts`, `PlanCanvas.tsx` | Strong zone smaller behind concrete than drywall; both themes 1440 and 390; no AP label hidden with 5 APs |
| UX11 **part built** (Topology switch rows one-per-line at 390; path-test callout inside its card, standard card gap, and both Connection forms on full-width kit controls rows — audit P12 complete, 2026-11-19) | Connections | Large `NetworkPicture` with pan and zoom, node side panel. Built with C1 so ask cards land in the panel. | `components/NetworkTopology*.tsx`, `NetworkPicture.tsx` | Offline devices stay drawn; no SSH on open (S12 holds) |
| UX12 **part built** (Usage: even grid + hover meta + kit link names + one empty state — P7 complete; Settings Simple-mode card dropped, top bar owns the switch — P3 complete; 2026-11-19) | Remaining pages | Usage, Updates list, Guest Wi-Fi, Activity, Settings tabs (People, Appearance), Login. Titles inside cards (A15), banner budget (A11), wording pass (A16); audit 5.2 P3, P7, P13-P16. | page components | One banner per page at most; no heading outside a card; word list in `ui/labels.ts` |
| UX13 **part built** | First run and empty states | Built: Home empty state with the "setup" picture and a three-line "what happens" list; "Finish setting up" card on Home (admin only): keep backups, get told when something breaks, put devices on a map, add a guest Wi-Fi. Each tick is read from stored data (monitoring settings, chat destinations, floor plan, guest Wi-Fi), so it fills in by itself; hidden when all four are done or after "Hide this" (kept per browser); any failed read shows nothing, never a wrong tick. Not yet: the welcome as `FlowShell` steps (room for the AO2 router question later), illustrations on every other empty state, one coach mark per page. | `Home.tsx`, `FinishSetupCard.tsx`, `components/ui/Illustration.tsx` | Fresh database shows the first-run card then Home empty state; every empty state has picture, sentence, button |
| UX14 | Workspace | Pins, Home card order and hide, table columns. Backend: allow these keys in `ui_prefs` (small, reviewed). | `cmd/openmanage/ui_prefs.go`, `useUIPrefs.ts`, `Sidebar.tsx`, `Home.tsx` | Prefs survive reload and another browser; unknown keys still rejected |
| UXG | Layout guard | `scripts/ui-layout-guard.mjs` in PR CI: every route and in-page tab at 390/1000/1440, both themes, both modes, normal and stress demo (`?stress`: 5 APs, 30-character names; `?expert` opens Expert mode); fails on overlapping or clipped text, element outside its card, sideways scroll, one-word wrap, console error, and (side padding, 2026-11-18) any text closer than 12 px to the left or right edge of the bordered or filled box around it, or a box poking out of its host; every collapsed `<details>` is opened first so hidden content is checked. Since 2026-11-19 the rules live in `scripts/ui-layout-rules.mjs` and also fail on: two kit primaries in one card or page header, raw controls outside the kit, a card nested three deep, an `h2` on the page root, the same sentence twice in a view, two tab rows, an interactive target under 44 px at phone widths, and a page `h1` that does not name the sidebar item; each rule has a self-test (`node --test scripts/ui-layout-guard.test.mjs`, run in the same CI step) with a broken and a clean fixture. Every route must appear in `scripts/ui-mockup-map.json` with its sidebar name and its mockup under `docs/mockups/ui-v3/` (or `null` with a reason): a new route without a map entry fails the guard, and a page with no mockup shows before | after in its PR. | `scripts/ui-layout-rules.mjs`, `scripts/ui-layout-guard.mjs`, `scripts/ui-layout-guard.test.mjs`, `scripts/ui-mockup-map.json`, `web/src/demo.ts`, `.github/workflows/pr-validation.yml` | BUILT 2026-11-17: runs on every PR (validate job). P18: `?stress` adds the extra APs, long-named clients, usage ports, map placement, topology links, guest and Wi-Fi networks; `?empty` empties every list; every other route and in-page tab is walked. Known findings sit in `scripts/ui-layout-baseline.txt` (ratchet: new findings fail, fixed ones are dropped with `--update-baseline`). Mockup-plan rules + map: 2026-11-19 |
| UX15 | Finish | Remove dead CSS, full axe run, phone and dark pass, real-device check, update ui.md to describe v3 and drop this plan's built parts. | – | Click audit and nav test green; ui.md is the single reference again |

Order: UX0 → UX1 → UX2 → UX3 → UX4 → UX6 → UX8, then the rest one at a time. After the 2026-11-17 audit: Home fixes (G1-G5), then UXG, then FlowShell look (G9), then form-row kit fix and demo stress everywhere (audit 5.4: P1, P2, P18), before UX5-UX7. Run UI slices in sequence, not in parallel (they share `theme.css`, `ui.css`, `nav.ts`).

Fit with other work:

- **Before OB1:** UX0, UX1, UX8, so the setup wizard is built once in the new shell.
- **With L6-L8:** UX9. **With C1:** UX11.
- Store review fixes (R1-R4) and settings safety (L0) are independent and stay first.
- UX14 is the only slice with backend code.

## 6. Decisions

Answered by Nishant, 2026-11-16.

| # | Question | Answer |
|---|---|---|
| 1 | Rename sidebar labels "Firmware updates" → "Updates" and "Network" → "Connections"? URLs stay. | Yes |
| 2 | Simple/Expert switch in the top bar, replacing the Settings toggle? | Yes |
| 3 | Single-key shortcuts only in Expert? | No. Single-key shortcuts are for newbies too: on in both modes |
| 4 | Device pictures: drawn by type (router, access point, switch), no per-model photos? | Yes |
| 5 | Guest Wi-Fi stays its own sidebar item (not a Wi-Fi tab)? | Yes |
| 6 | Home drops the big usage chart for the network picture? | No. Home keeps the usage chart, next to the network picture |
| 7 | Start building (UX0-UX3)? | Yes, 2026-11-17 (UX0 merged; UX1-UX3 in progress) |
