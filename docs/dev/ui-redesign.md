# UI redesign (v3): design rules

Part of the plan · all docs · builds on [ui.md](ui.md)

Design rules and placement for the v3 UI. Current pages and their state: [ui.md](ui.md). Per-feature status: the feature's design doc in [design/](design/). Build status of slices is not kept here.

Goal: a polished, logical interface that welcomes a newbie and does not slow an expert. Icons, pictures and motion where they help. One product look on every page.

Mockups (2x PNG, project files `designs/ui-v3/`). They show direction, not final pixels. Data in them is invented.

| Screen                        | Files                                                 |
| ----------------------------- | ----------------------------------------------------- |
| Home                          | `home-light-1440`, `home-dark-1440`, `home-light-390` |
| Devices                       | `devices-light-1440`                                  |
| Device page                   | `device-light-1440`, `device-dark-390`                |
| Wi-Fi                         | `wifi-light-1440`, `wifi-dark-390`                    |
| Set up a device (guided flow) | `setup-light-1440`, `setup-light-390`                 |
| Device settings, Expert       | `settings-dark-1440`, `settings-light-390`            |
| Map with Wi-Fi reach          | `map-light-1440`, `map-dark-1440`                     |

Contents:

1. [Navigation and placement](#1-navigation-and-placement)
2. [Simple and Expert: progressive disclosure](#2-simple-and-expert-progressive-disclosure)
3. [Visual system, motion and pictures](#3-visual-system-motion-and-pictures)
4. [Screens](#4-screens)
5. [Open slices](#5-open-slices)
6. [Decisions](#6-decisions)

## 1. Navigation and placement

### 1.3 Navigation

Rules:

1. The sidebar lists **places**, never actions. At most 12 items (ui.md section 8 rule stays).
2. The **command palette** reaches everything: pages, devices, clients, settings, actions.
3. **Home** says what needs doing. The user should rarely need the sidebar to fix a problem.
4. **One tab row per page.** A second level is a segmented control inside a card, or the settings list.
5. One device = device page. Whole network = sidebar page. A preference = Settings. (ui.md section 8, unchanged.)

Sidebar, 11 items in three groups:

| Group    | Item        | Tabs (Expert-only in italics)                                            | URL                                               |
| -------- | ----------- | ------------------------------------------------------------------------ | ------------------------------------------------- |
| Overview | Home        | –                                                                        | `/`                                               |
|          | Devices     | Devices · Checks                                                         | `/devices`, `/checks`                             |
|          | Map         | floors as tabs                                                           | `/floor-plan`                                     |
|          | Usage       | Overview · Devices · Clients (+ Live connections card, B3 dark)          | `/usage`                                          |
| Network  | Wi-Fi       | Networks · Clients · _Roaming_ · Channels                                | `/wifi`                                           |
|          | Guest Wi-Fi | Share · Guest keys · Send to chat                                        | `/guest-wifi`                                     |
|          | Addresses   | Overview · Addresses · Reservations · _Address plan_ · _Automatic_       | `/addresses`                                      |
|          | Connections | Picture (C1–C9, C3p) · VLAN plan · _Path test_                           | `/network`, `/network/plan`, `/network/path-test` |
| Care     | Updates     | Firmware · _Rollouts_ · _Software_ · _Extra packages_                    | `/firmware…`                                      |
|          | Activity    | –                                                                        | `/activity`                                       |
|          | Settings    | General · Schedules · Notifications · Integrations · People · Appearance | `/preferences`                                    |

- No URL changes. "Updates" and "Connections" are label changes only (decision 1).
- People moves into Settings (ui.md section 11.2). `/people` keeps working.
- Expert can collapse the sidebar to a 64 px icon rail. It collapses by itself under 1100 px.
- Expert can pin devices and pages to a "Pinned" group at the top (UX14).
- Phone: bottom bar Home · Devices · Wi-Fi · Map · More. "More" opens a sheet with the rest.
- Top bar: search (opens the palette) · Simple/Expert switch · theme · bell · account. Account menu: Change password · Two-step login · API tokens (Admin) · Sign out.



Placement rule: a planned feature fits the built shell and kit. It gets a card, a tab or a Settings row, never a new top-level sidebar item unless a decision in section 6 says so. Feature placement is kept in each feature's design doc.

## 2. Simple and Expert: progressive disclosure

### 2.1 One app, two depths

One switch in the top bar: **Simple | Expert**. It replaces the toggle in Settings. It uses the existing `simple_mode` preference (`PUT /api/preferences/ui`); new users already start in Simple.

It is not two apps. Same pages, same URLs, same safety. Each page has three layers:

| Layer     | Content                                   | Simple               | Expert   |
| --------- | ----------------------------------------- | -------------------- | -------- |
| 1 Verdict | One sentence and one button               | shown                | shown    |
| 2 Details | Per-device rows, evidence, options        | on click ("Details") | open     |
| 3 Raw     | Technical names, exact values, raw config | hidden behind "More" | on click |

### 2.2 Patterns

| Pattern                  | Simple                                                            | Expert                                                                       |
| ------------------------ | ----------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| Problems and suggestions | One guided card at a time, recommended answer filled in, "1 of 3" | The same items as a list, all visible; each still applied one at a time      |
| Words                    | Plain: "Wi-Fi name", "Address kept for"                           | Plain label plus the technical name in small mono text: `dhcp.lan.leasetime` |
| Lists                    | Cards with pictures                                               | Tables: sort, column chooser, compact rows                                   |
| Density                  | Rows 44 px, roomy cards                                           | `data-density="compact"`: rows 32 px, tighter cards                          |
| Tabs                     | The everyday ones                                                 | All                                                                          |
| Explanations             | "Why?" link on every suggestion                                   | Same link; "Don't explain again" per kind                                    |
| Settings                 | Seven plain cards (settings-full 3.2), "More settings" link       | Full list, search, All settings                                              |
| Keyboard                 | All shortcuts, with the `?` sheet and key hints on buttons        | Same shortcuts, no hints                                                     |
| First visit              | One coach mark per page, dismissed forever                        | None                                                                         |
| Motion                   | Full                                                              | Entrance stagger and count-up off                                            |

Shortcuts (both modes; shown with `?`): `Ctrl/⌘ K` palette · `g` then `h d w a m u s` go to Home, Devices, Wi-Fi, Addresses, Map, Updates, Settings · `/` search this page · `j` `k` move in a list · `Enter` open · `e` edit · `r` refresh · `[` collapse sidebar · `Esc` close. Single-key shortcuts work for everyone (decision 3): they are an easy win for newbies too. They never fire while the user types in a field, and none of them changes a device by itself.

Command palette (both modes). Sections: Go to (pages, tabs) · Devices · Clients · Settings (labels from the L1 catalog, jumps to the field) · Actions ("Back up Living room", "Run check", "Share guest Wi-Fi", "Switch to dark"). Actions that change a device open their normal preview; the palette never applies anything by itself.

Workspace (Expert, UX14): pin devices and pages to the sidebar; reorder or hide Home cards; choose table columns. Saved per user in `ui_prefs`. Pins come from the sidebar footer's quiet "Pin to sidebar" row (launch polish P23, 2026-12-02) and appear in a Pinned group; Home has a Customize card (folded by default, last on Home) with up/down and Hide buttons (no drag); the Devices table has a Columns disclosure. Simple mode keeps the defaults.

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

| Colour       | Means                                   |
| ------------ | --------------------------------------- |
| Blue         | An action you can take                  |
| Violet       | A suggestion from OpenManage            |
| Green        | Working                                 |
| Amber        | Needs you                               |
| Red          | Broken or offline                       |
| Section hues | Icon tiles only, for finding your place |

Dark theme is deep navy, not black, so shadows and glows still read.

### 3.2 Tokens (add to `theme.css`, both themes; values from the mockup `mock.css`)

| Group      | Change                                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------- |
| Canvas     | `--bg` plus two soft radial tints at the top (violet, cyan). Light `#f2f4fb`, dark `#0a0f1e`      |
| Surfaces   | dark: `--surface #121930`, `--surface-2 #172040`, `--surface-3 #1c274a`, `--line #232e52`         |
| Hero       | `--hero-a`, `--hero-b`, `--hero-c` gradient stops (one hero per page at most)                     |
| Glass      | `--glass: color-mix(in srgb, var(--surface) 92%, transparent)` with `backdrop-filter: blur(14px)` |
| Radius     | `--r-card 18px`, `--r-ctl 11px`, `--r-hero 24px`                                                  |
| Shadow     | `--shadow-1` card, `--shadow-2` floating; dark adds a 1 px inner top highlight                    |
| Device art | `--art-body`, `--art-body2`, `--art-line`                                                         |
| Density    | `--row-h 44px` (compact 32), `--card-pad 20px` (compact 14)                                       |
| Motion     | section 3.5                                                                                       |

Depth has three levels only: canvas, card, floating. Glass is for floating things only: top bar when scrolled, phone bottom bar, basket bar, palette, map panels. Never on cards.

### 3.3 Type

Plus Jakarta Sans. Display 32/800 (hero only) · h1 27/800 · h2 19/700 · card title 16/700 · body 14 · small 13 · label 12/700 · group 11/700 uppercase. Headings use tight tracking (-0.02 to -0.03 em). Addresses, MACs, versions and technical names in system mono 12.5. Tabular numbers in tiles and tables.

### 3.4 Icons and pictures

- **Icons:** Lucide, already bundled. Stroke 1.9. Sizes 16 (buttons, tabs), 18 (nav, card tiles), 20 (phone bar), 24 (page header). Every card header and empty state has one.
- **Device art** (new, `DeviceArt`): small SVG drawings: router, access point (disc), access point (desk), switch, unknown. Chosen by role and model family; access point defaults to desk, disc only on a clear ceiling-model name (whole-word match). LEDs follow live state: green online, amber needs you, grey offline; a soft pulse when traffic flows. Used on device cards, device header, Home list, setup flow. No per-model photos (decision 4).
- **Network picture** (new, `NetworkPicture`): internet, router, access points, client counts, links. Dots travel along live links; a broken link is dashed and red. One renderer for the Home hero (small) and Connections (large, pan and zoom). Fed from the store; the connections links (`links` in `/api/network-state`, C3) are ready and C4 draws them.
- **Spot illustrations** (new, `Illustration`): about eight two-tone SVGs for empty states, first run, success and error. Built from tokens so they follow the theme. Under 3 KB each.
- **Port strip:** rear-panel view with glowing LEDs (keeps the look Nishant liked in S14a).
- **Charts:** hand-rolled SVG stays. Add `Sparkline` and `SignalBars`.
- No CDN, no stock photos, no raster images except the user's own floor plan. No new packages.

### 3.5 Motion

Tokens:

| Token           | Value                                                   | Use                         |
| --------------- | ------------------------------------------------------- | --------------------------- |
| `--dur-1`       | 120 ms                                                  | hover, press                |
| `--dur-2`       | 200 ms                                                  | enter, toggle, tab          |
| `--dur-3`       | 320 ms                                                  | drawer, dialog, guided card |
| `--dur-4`       | 600 ms                                                  | map camera, success         |
| `--ease-out`    | `cubic-bezier(.2,.8,.2,1)`                              | most things                 |
| `--ease-spring` | CSS `linear()` spring curve, falls back to `--ease-out` | things that move into place |

What moves:

| Trigger                      | Motion                                                             | Time           |
| ---------------------------- | ------------------------------------------------------------------ | -------------- |
| Open a page                  | Content fades in and rises 8 px                                    | 200 ms         |
| First load of a page         | Cards appear one after another, 40 ms apart, six at most           | once per visit |
| Change page in sidebar       | Active pill slides to the new item                                 | 320 ms spring  |
| Hover a card you can click   | Lifts 2 px, shadow grows                                           | 120 ms         |
| Press a button               | Scales to 0.98                                                     | 120 ms         |
| Flip a toggle                | Knob springs across                                                | 200 ms         |
| Number first shown           | Counts up                                                          | 600 ms         |
| Number changes on refresh    | Cross-fades                                                        | 200 ms         |
| Guided card: next item       | Slides left, dots follow                                           | 320 ms         |
| Drawer, dialog, sheet        | Slides in with spring; backdrop fades                              | 320 ms         |
| Command palette              | Fades in, scales from 0.98                                         | 120 ms         |
| First edit in settings       | Basket bar springs up; count bumps on each edit                    | 320 ms         |
| Apply steps                  | Step line fills; tick draws itself; one soft ring on final success | 400 to 600 ms  |
| Live link in network picture | Dots travel along the line                                         | 1.2 s loop     |
| Device LED with traffic      | Soft pulse                                                         | 2 s loop       |
| Loading                      | Skeleton shimmer                                                   | 1.2 s loop     |
| Map: turn on Wi-Fi reach     | Arcs grow out from each access point                               | 600 ms         |
| Map: client moved room       | Dot glides                                                         | 600 ms         |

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

`DeviceArt` · `NetworkPicture` · `Illustration` · `GuidedCard` (one item, pager dots, primary, secondary, Later) · `FlowShell` (full-screen guided flow; step parts: `CopyBlock`, `SubSteps`, `CheckButton`, `SecretOnceCard`) · `Drawer` · `Toast` · `BasketBar` · `FieldRow` (label, help, technical name, control, state marks) · `CommandPalette` · `ModeSwitch` · `Sparkline` · `SignalBars` · `PortStrip` (from the existing ports cards) · `BottomSheet`. All follow ui.md: typed props, tokens only, four states, keyboard and focus.

## 4. Screens

Screen-by-screen layout and state: [ui.md](ui.md). Changes to a screen update that page's section there and the design doc of its feature.

### 4.1 Home

Hero with the network picture, one guided "Needs you" card (Simple, one item at a time), tiles, devices, actions, activity. See [ui.md](ui.md).

### 4.2 Guided flows

`FlowShell`: full-screen steps with device art and a step checklist; embedded in a page when needed. `CopyBlock`, `SubSteps` and `CheckButton` are presentation only. Flow logic lives with each flow.

## 5. Open slices

Built slices are not listed. Still open:

- **UX8 guided flow:** `PrepareDevice.tsx` (OB0b) adopts `CopyBlock`, `SubSteps` and `CheckButton`.
- **UX10–UX11 map and connections:** Connections picture pan/zoom and node side panel; topology waits on lab #430 and V1 (`23.05–25.12` tool check).
- **UX12 remaining pages:** wording and card-heading pass on any page not yet checked by the layout guard.
- **UX15 finish:** real-device check (L9) and final consolidation of [ui.md](ui.md) to describe v3 only.

Run UI slices one at a time: they share `theme.css`, `ui.css` and `nav.ts`. Every UI PR still needs the side-by-side mockup|build images, layout guard green and a "Differs from mockup" list in the PR body ([ui.md](ui.md)).

## 6. Decisions


| #   | Question                                                                                       | Answer                                                         |
| --- | ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| 1   | Rename sidebar labels "Firmware updates" → "Updates" and "Network" → "Connections"? URLs stay. | Yes                                                            |
| 2   | Simple/Expert switch in the top bar, replacing the Settings toggle?                            | Yes                                                            |
| 3   | Single-key shortcuts only in Expert?                                                           | No. Single-key shortcuts are for newbies too: on in both modes |
| 4   | Device pictures: drawn by type (router, access point, switch), no per-model photos?            | Yes                                                            |
| 5   | Guest Wi-Fi stays its own sidebar item (not a Wi-Fi tab)?                                      | Yes                                                            |
| 6   | Home drops the big usage chart for the network picture?                                        | No. Home keeps the usage chart, next to the network picture    |
| 7   | Start building (UX0-UX3)?                                                                      | Yes (2026-11-17)                                               |


