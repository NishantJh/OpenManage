# OpenManage UI v2: design system and build plan

Status: approved and implemented. U0-U13 are built (2026-11-10); a real-device UI check remains. Revision 2, 2026-11-09: builds on his own UI work on main (#272 shell, tabbed Wi-Fi, Firmware updates; #273 Package details), adds a flow audit, a Wi-Fi rework, a Settings page and more colour.
Target look: the two Dribbble shots he picked (Salesforce CRM invoice management, HR management dashboard): light canvas, white rounded cards, soft shadows, a strong blue accent, colourful icon tiles, pill status chips, roomy tables, soft charts. Dribbble is blocked from our network, so this follows that style family, not pixel copies.

Mocks (open in a browser): [home](home.html) · [devices](devices.html) · [device](device.html) · [firmware](firmware.html) · [wifi](wifi.html). Tokens live in [mock.css](mock.css). PNGs: project files `designs/ui-v2/`.

## 1. Decisions

| # | Decision | Why |
|---|---|---|
| D1 | **Light theme by default.** Dark stays as a toggle (top bar moon icon, saved in localStorage). | Both references are light. Reopens the "light theme deferred" note from #272. |
| D2 | **One font: Plus Jakarta Sans** via `@fontsource/plus-jakarta-sans`. Drop DM Sans and Space Grotesk. | Matches the references. No CDN. |
| D3 | **Blue `#3b5bfd` for actions, plus one colour per section** (section hue on its nav tile, page icon and card icons). Status colours mean status only. | His ask: more colour and icons, without colour noise on buttons. |
| D4 | **Every colour is a token.** No hex in components or page CSS. | Needed for D1; today `styles.css` has ~520 hard-coded colours. |
| D5 | **Keep his structure and labels from #272** (Firmware updates, device tab "Firmware", Wi-Fi tabs, People own entry). Firmware updates is split into **Firmware updates · Rollouts · Software · Extra packages**. Add **Usage** (B1c), **Guest Wi-Fi** and **Settings**. Sidebar groups: Overview (Home, Devices, Map, Usage) · Manage (Firmware updates, Wi-Fi, Guest Wi-Fi, People, Activity, Settings). | Builds on his work; each firmware job gets its own tab and guests get their own page. |
| D6 | **Top bar = search + theme + "Needs you" bell + account menu** (Password, Sign out). | Frees the bar; reference pattern. |
| D7 | **Each page answers one job; each setting lives in one place** (see section 2). | Flow audit. |
| D8 | No feature removed; moving is fine. Safety rules unchanged (typed device name, no forced disconnect, SSIDs and passwords never change silently). | Project rules. |
| D9 | **App Settings lives at `/preferences`.** `/settings` and `/settings/<id>` stay the device settings picker and tab; `/backups` stays device backups. | F2 keeps those device URLs, so reusing `/settings` for the app page would collide with the device tab and break bookmarks. |

## 2. Flow audit (demo walk-through of every page, 2026-11-09)

What blocks "anyone can use it":

| # | Problem today | Fix in v2 |
|---|---|---|
| F1 | **Settings are scattered**: check interval on Checks, backup schedule and snapshots on Backups, timezone/NTP and Home Assistant under Wi-Fi > Advanced, device alerts (ntfy/Gotify/Telegram) under Wi-Fi > Guests. | New **Settings** page with tabs: General (timezone, NTP for all devices), Schedules (backups, snapshots, checks), Notifications (alerts and chat destinations), Integrations (Home Assistant). Old places show a one-line link "Change in Settings". |
| F2 | **Device settings and Backups tabs open with an empty device picker**, duplicating the device page tabs. | Devices section tabs become **Devices · Checks · Addresses**. Settings and Backups live on the device page only. `/settings` and `/backups` open a "Pick a device" card grid (not a dropdown), then go to that device's tab. The app-wide Settings page is separate at `/preferences` (D9). |
| F3 | **Wi-Fi page has no Wi-Fi in its Overview** (shows device counts), and the same "turn on fast roaming" advice appears in three panels (roaming check, learned settings, advisor). Advanced mixes unrelated things. | Wi-Fi rework, section 7. |
| F4 | **Devices table actions are four unlabeled icons** (check, key, backup, delete) with delete next to them. | Row click opens the device. One labelled "Open" button. Delete moves to the device page ⋯ menu with typed confirm. |
| F5 | **Activity shows raw codes** (`device.create`, `snapshot.capture`, `{}`, `device d1`). | Plain sentences with names and an icon per kind ("Nishant added **Living room AP**"), grouped by day, filter chips. |
| F6 | **Machine dates** (`11/9/2026, 12:06:14 PM`). | Relative time ("2 min ago"), full date in a tooltip. |
| F7 | **Off switches styled as primary** ("Disable monitoring", "Disable scheduled backups" in the accent colour). | Toggles with a label and state ("Scheduled backups: On"). Primary colour only for the main forward action. |
| F8 | **Empty states are dead ends** ("No inventory yet", "No router is marked as the DHCP host", "No roles yet"). | Every empty state names the next step and has a button for it ("Read from device", "Mark the DHCP host", "Add a role"). |
| F9 | **Long paragraphs under every title** and repeated "Nothing is changed". | One line per card. Safety facts move to the confirm step, where they matter. |
| F10 | **Demo mode crashes** on the device page, Map, Rollouts & software and the device Firmware tab (mock data missing for operations, room calibration and package sources). | U0 fixed the demo data (2026-11-09), so every slice can show before/after screenshots. Demo-only; real API unaffected. |
| F11 | Footer "Early development", Password/Sign out buttons in the bar, page subtitle repeated as card subtitle. | Removed / moved into the account menu. |

Main user journeys, after v2 (each must work in at most 3 clicks from Home):
1. *Is everything OK?* Home: KPIs + Needs you list, each item with one button.
2. *Fix a device that changed or went offline:* Needs you item → Review / Check → device page.
3. *Update firmware:* Firmware updates → 4-step strip, one primary button per step, typed name at the end.
4. *Restore a backup:* Devices → device → Backups tab → Restore (password).
5. *Give a guest Wi-Fi:* Guest Wi-Fi → Show QR (or send it to a chat).
6. *Fix bad roaming:* Wi-Fi → Suggestions card → Preview fix → confirm.
7. *Reserve an address:* Devices → Addresses → Reserve.
8. *Change a schedule or alert:* Settings.

## 3. Tokens

Light values (dark: today's `theme.css` palette mapped to the same names).

| Group | Tokens |
|---|---|
| Surfaces | `--bg #f4f6fb` · `--surface #fff` · `--surface-2 #f8fafc` · `--surface-3 #f1f4f9` |
| Lines | `--line #e7eaf0` · `--line-strong #d5dae3` |
| Text | `--text #101828` · `--text-2 #344054` · `--muted #667085` · `--faint #98a2b3` |
| Action | `--primary #3b5bfd` · `--primary-hover #2f4be0` · `--primary-soft #eef1ff` |
| Status (fg / soft) | ok `#12b76a/#e8f8ef` · warn `#f79009/#fff4e5` · bad `#f04438/#feeceb` · info `#2e90fa/#eaf4ff` |
| Palette (tiles, charts, avatars) | indigo `#6366f1` · violet `#7a5af8` · pink `#ee46bc` · orange `#f97316` · teal `#0e9384` · cyan `#06aed4`, each with a `-soft` tint |
| Section hues | Home blue · Devices indigo · Map teal · Usage cyan · Firmware updates orange · Wi-Fi violet · Guest Wi-Fi amber · People pink · Activity slate `#475467` · Settings grey `#667085` |
| Shape | `--r-card 16px` · `--r-ctl 10px` · `--r-pill 999px` · `--ctl-h 40px` (32 small) |
| Shadow | `--shadow-card 0 1px 2px rgba(16,24,40,.04), 0 6px 20px -8px rgba(16,24,40,.08)` · `--shadow-pop 0 20px 48px -12px rgba(16,24,40,.22)` |
| Spacing | 4 8 12 16 20 24 32. Card padding 20, grid gap 20, page padding 32 (16 phone). |

Pill text uses darker shades for AA contrast: ok `#067647`, warn `#b54708`, bad `#b42318`, info `#175cd3`. Check contrast in each PR.

## 4. Type

Plus Jakarta Sans. Tabular numbers in tables and KPIs. Mono (IP, MAC, versions): system mono 12.5px.
h1 26/700 · KPI 30/700 · card title 16/700 · body 14/400 · secondary 13 · labels, table head, pills 12/600 · nav group 11/600 uppercase.

## 5. Components (`web/src/components/ui/`, no new deps)

| Component | Spec |
|---|---|
| **PageHeader** | 52px section-hue icon tile (white icon, soft shadow) + h1 + one line; actions right, max one primary. |
| **Card** | white, 1px line, radius 16, shadow. Header: 32px coloured icon tile + title + optional one-line subtitle; one action right. |
| **KpiTile** | label + 40px coloured icon tile; value; footer = delta pill, note, progress bar or split meter. Variant **hero**: blue→violet gradient, white text (one per page). Compact variant for list pages. |
| **StatusPill** | dot + text, soft bg. ok/warn/bad/info/mute + palette colours for roles and bands. |
| **Button** | primary, secondary, ghost, danger. Icon left. Busy keeps width, `aria-disabled`. |
| **Toggle** | switch + label + state text. Replaces Enable/Disable button pairs (F7). |
| **Tabs** | segmented, `--surface-3` track, active white; icon + label + optional count pill. |
| **Chips** | filter pills with counts; active dark. |
| **DataTable** | soft header, 14px rows, hover tint, first column icon/avatar + name + sub-line, row click opens, footer count + pager. Phone: stacked cards. |
| **ListRow** | coloured icon tile + title/sub + action(s). Needs you, Suggestions. |
| **ActivityFeed** | coloured avatar or kind icon + sentence + relative time. |
| **Stepper** | numbered circles with connecting line; done/current/next. |
| **Disclosure** | inset box, icon + title + count, blue "Show ⌄ / Hide ⌃" (as #273 started). |
| **Callout** | warn/info soft bg, icon, bold first sentence. |
| **EmptyState** | coloured icon tile, one line, one button (F8). |
| **DevicePicker** | card grid of devices (icon, name, status) for pages that need a device (F2). |
| **Charts** | hand-rolled SVG: area line with gradient, dashed grid, dark tooltip, legend pills; bar strip; split meter. Series colours from the palette. |
| **Modal** | white, radius 20, shadow-pop. Typed-name confirm unchanged. |

Icons: Lucide, everywhere: nav, page header, every card header, tabs, buttons, list rows, empty states. 18px nav/tiles, 16px buttons/tabs.

## 6. Shell

- Sidebar 248px white. Each item: 30px tile in its section hue (soft), label, optional count. Active: soft hue background, tile filled with the hue, white icon.
- Top bar on the canvas: search pill (devices, clients, pages), theme toggle, red bell when Needs you > 0, account pill with menu.
- Content max 1400px. Breakpoints: ≤1100 KPI 2 columns, 2:1 rows stack; ≤760 existing phone bottom bar, tables become cards.
- Routes: the app Settings page is `/preferences`; Usage is `/usage`. `/settings` (device picker), `/settings/<id>` (device Settings tab) and `/backups` (device backups) keep their current addresses (D9).

## 7. Page plan

| Page | v2 |
|---|---|
| **Home** | Greeting + "N things need you". KPIs: Devices (hero), Online x/y, Wi-Fi clients, Data today (hidden until B1c data). Network usage chart · Needs you (one button each). Your devices table · Recent activity. |
| **Devices** | Tabs Devices · Checks · Addresses. Compact KPIs (Total, Online, Changed outside, Firmware update). Chips + search + role filter; row opens device (F4). |
| **Checks** | KPI uptime %, history as bar strip per device, table with plain results. Interval moves to Settings. |
| **Addresses** | KPIs per subnet (used/free bar), conflicts as Callouts with a button, plan and reservations as tables; empty states with actions. |
| **Device** | Header card (icon, name, status + role pills, model · IP · release · uptime; Back up now, Run check, ⋯ with Remove). Tabs Overview · Settings · Backups · Firmware. Overview: CPU, Memory, Clients, Signal KPIs; Connected clients; Details; Checks 24h strip; drift Review card when changed. |
| **Firmware updates** | Tabs **Firmware updates · Rollouts · Software · Extra packages**. Firmware updates: stepper card, plan card with mini stats, Package details Disclosure, warn Callout, Back / Next, device list with Latest / In plan / Waiting pills. Rollouts: plans/dashboard. Software: installed software and desired package set. Extra packages: third-party sources and installs. |
| **Wi-Fi** | Tabs **Networks · Clients · Roaming · Channels** (Advanced dissolved, F1/F3). Networks: KPIs (networks, APs, clients with band split, roaming state); one card per SSID (security, bands, roaming pills, per-AP table: channel, clients, fast roaming, signal); **one Suggestions card** merging roaming check, learned roaming, advisor and Wi-Fi best-practice items, each with Preview fix / Why? / Dismiss; clients per AP bars. Clients: table (name, AP, band, signal, room, today). Roaming: roaming profile + evidence (learned before/after, by device type). Channels: auto channel card with a per-radio table. RADIUS sign-in: a card on Networks ("Wi-Fi sign-in: Off · Set up"), steps use Stepper; RADIUS users stay on People. |
| **Guest Wi-Fi** | Sidebar page at `/guest-wifi`: QR for an existing guest network, guest-pass preview, send to a chat; one-line link to Settings > Notifications for destinations. E4's create-guest-network card lands here. |
| **Map** | Canvas stays; tools in card header (Edit map, legend pills); "Who is where" ListRow card. |
| **Usage (B1c)** | Range tabs, area chart, per-device table with bars, top clients. |
| **People** | Table with coloured avatars and role pills; Add user primary. |
| **Activity** | Feed grouped by day, filter chips (Devices, Backups, Firmware, Wi-Fi, People), plain sentences (F5). |
| **Settings** (`/preferences`) | Tabs General · Schedules · Notifications · Integrations (F1). Toggles, not Enable/Disable buttons. |
| **Login, modals, settings editor** | Tokens + Card/Modal only. Login: centred card, brand mark. |

## 8. PR slices (Sonnet, in order)

Each slice: one PR, `npm run build` green, before/after screenshots at 1440 and 390 in demo mode, no feature removed, plan.md 6b line updated. No Opus review (styling and layout only); the firmware confirm step is not touched.

| # | Slice | Done when |
|---|---|---|
| U0 | **Demo data fix** (F10): add missing mocks so every page renders with `VITE_DEMO=1`. | All pages and tabs render with no console error. |
| U1 | **Tokenize colours** in `styles.css`, `theme.css`, `settings.css`, inline styles; values = today's dark palette. | Screenshots unchanged; hex only in token blocks. |
| U2 | **Light palette + font + theme toggle.** | Both themes readable; AA spot-checked. |
| U3 | **UI kit** (section 5) incl. Toggle, DevicePicker, relative time helper. | Kit used by at least one page. |
| U4 | **Shell**: coloured sidebar, groups, Usage (`/usage`) + Settings (`/preferences`) entries, top bar, PageHeader. | Old URLs work; the `settings` nav key belongs to `/preferences`. |
| U5 | **Settings page** (F1) at `/preferences`: move schedules, notifications, NTP/timezone, Home Assistant; links left in old places. | Each setting in one place only; `/settings` still picks a device. |
| U6 | **Home.** | Matches `home.html`. |
| U7 | **Devices section**: list (F4), Checks, Addresses (F8); `/settings` and `/backups` use DevicePicker (F2). | Matches `devices.html`. |
| U8 | **Device page.** | Matches `device.html`. |
| U9 | **Firmware updates** restyle. | Matches `firmware.html`; flash confirm unchanged. |
| U10 | **Wi-Fi rework** (F3): Networks, Clients, merged Suggestions, dissolve Advanced. | Matches `wifi.html`; every old Wi-Fi feature reachable. |
| U11 | **Activity** sentences + feed (F5), **People**. | No raw action codes shown. |
| U12 | **Map, settings editor, modals, login.** | Tokens and kit only. |
| U13 | **Cleanup + phone + dark pass**: delete CSS made dead, 390px check, focus rings. | CSS smaller than today; no sideways scroll. |

B1c Usage page: build directly in v2 once U3 is in.

## 9. Room for future features

The layout must take every planned feature without a new menu shape. Rule: a feature that acts on **one device** is a device-page tab or card; a feature that acts on **the whole network** is a sidebar section or a tab inside one; a **setting** goes to Settings. The sidebar grows to at most 12 items; past that, new things are tabs.

| Planned feature (plan.md) | Where it goes |
|---|---|
| B1b per-client Wi-Fi bytes, B1c Usage, flows | **Usage** section (tabs Overview · Devices · Clients · Flows later); "Today" column in Wi-Fi > Clients and device Overview. |
| Pillar 7 shared settings, S2 drift Adopt/Revert, fleet profiles | **Settings > General** grows into "Shared settings" with a fleet preview; drift Adopt/Revert stays in the Needs you → Review flow. |
| Section 9 secret writes (SSID/passphrase change) | Wi-Fi > Networks SSID card **Settings** button → edit drawer with the encrypted change path. |
| Per-device pages, raw UCI editor, Software page | Device page tabs: Settings (with "Raw" toggle for admins), **Software** tab next to Firmware. |
| Guest Wi-Fi E4 (guest network) | **Guest Wi-Fi** page: "Create guest network" card (refused on APs until VLANs). |
| Pillar 8 VLANs | New **Network** sidebar item (Manage group), tabs Topology · VLANs · Ports guide; device page gets a "Ports" card. |
| Pillar 9 Mobile UI | Built on this system: bottom bar = Home, Devices, Wi-Fi, Firmware, More; tables already become cards. |
| Pillar 10 RADIUS | Wi-Fi > Networks "Wi-Fi sign-in" card; users on People (tab Wi-Fi users). |
| IPAM I5 role suggestions | Devices > Addresses, inline suggestion pills. |
| Idea pool: port forwarding, VPN, dual WAN | **Network** section tabs (router-only). |
| Idea pool: USB storage, extend Wi-Fi (mesh/repeater) | Device page cards ("Storage") / Wi-Fi > Networks per-AP "Add repeater". |
| Idea pool: traffic monitor | Usage > Flows. |
| Alerts, chat bots, integrations | Settings > Notifications / Integrations. |

## 10. Rules for implementers

- Read this file and the mock HTML before each slice; copy values from `mock.css`.
- Tokens only; add a token here first if one is missing. No new dependencies except the font (U2). No chart library.
- One primary button per view; buttons name the action. Say "device", never "router" in generic text.
- Every card gets an icon; every empty state gets a next step.
