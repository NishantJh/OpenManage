# UI

Design principles, v2 design system and handover.

## The 14 UI design principles

The 14 UI Design Principles
Principle #1: Clarity
The interface should communicate clearly. Every element — label, icon, button, heading — should tell the user what it is and what it does without ambiguity.

Clarity means:

Button labels describe their action (“Save draft” not “Submit”)
Icons are universally recognized or paired with text labels
Form fields have visible labels (not just placeholder text that disappears)
Error messages explain what went wrong and how to fix it
If a user has to guess what something does, clarity has failed. When in doubt, use plain language and test with real users.

Principle #2: Consistency
Consistent interfaces are predictable interfaces. When buttons, colors, typography, spacing, and interactions follow the same patterns throughout a product, users build mental models that let them navigate without thinking.

Consistency operates on three levels:

Internal consistency — elements behave the same way within your product
External consistency — your product follows conventions users know from other apps
Design system consistency — a shared component library ensures every team member uses the same building blocks
This is where design systems and component libraries become essential. When every designer and developer works from the same source of truth, consistency is built into the process — not layered on afterward.

Principle #3: Visual Hierarchy
Visual hierarchy controls what users see first, second, and third. It uses size, color, contrast, spacing, and position to establish the relative importance of elements on a page.

A strong hierarchy means users can scan a page and immediately understand its structure — the primary action stands out, supporting content is accessible but not distracting, and the eye flows naturally through the layout.

Key techniques: make primary CTAs larger and more colorful, use consistent heading sizes (H1 > H2 > H3), and give the most important content the most visual weight.

Principle #4: Feedback
Every user action should produce a visible response. Feedback confirms that the system received the user’s input and communicates the outcome.

Button clicks → visual state change (pressed, loading, complete)
Form submission → success message or error details
Drag and drop → visual indicators showing valid drop zones
System processing → progress indicators or skeleton screens
Without feedback, users are left wondering “Did that work?” — leading to repeated clicks, frustration, and errors. Even small feedback (a button color change, a subtle animation) makes a significant difference.

Principle #5: Accessibility
An accessible interface works for everyone — including users with visual, motor, auditory, or cognitive disabilities. Accessibility isn’t an afterthought; it’s a fundamental design requirement.

Essential accessibility practices:

Meet WCAG color contrast ratios (4.5:1 for normal text, 3:1 for large text)
Ensure all interactive elements are keyboard-navigable
Provide alt text for images and ARIA labels for custom components
Don’t rely on color alone to convey information
Support screen readers with semantic HTML structure
Designing with real UI components — as opposed to static mockups — makes accessibility easier to validate early. When your prototype uses the same HTML and ARIA attributes as the production code, accessibility issues surface during design rather than after launch.

Principle #6: Simplicity
Simplicity means removing everything that doesn’t serve the user’s goal. Every extra element, option, or decoration adds cognitive load. The best interfaces feel effortless because they’ve been ruthlessly edited.

Simplicity doesn’t mean minimalism for its own sake. A complex dashboard with 50 data points can still feel simple if the information is well-organized and the user can find what they need quickly. The measure of simplicity is task completion — can the user accomplish their goal without confusion or unnecessary steps?

Principle #7: Flexibility
A flexible interface accommodates users with different skill levels, preferences, and contexts. It provides multiple paths to the same outcome.

Examples of flexibility:

Keyboard shortcuts for power users alongside point-and-click for beginners
Search and browse navigation for content discovery
Customizable dashboards that let users prioritize what matters to them
Responsive layouts that adapt to screen sizes and input methods
Principle #8: Error Prevention
The best error handling is preventing errors in the first place. Design interfaces that make it difficult for users to make mistakes.

Use inline validation to catch form errors before submission
Disable buttons when required fields are empty
Show confirmation dialogs for destructive actions (“Delete this item?”)
Use sensible defaults so users start from a reasonable state
Constrain inputs — date pickers instead of free text, dropdowns instead of open fields
When errors do occur, messages should be specific, human-readable, and actionable: “Email address must include an @ symbol” is far better than “Invalid input.”

Principle #9: Affordance
Affordance means an element’s appearance suggests how to interact with it. Buttons should look clickable. Links should look different from regular text. Drag handles should look grabbable.

Good affordance reduces the need for instructions. Users should be able to look at a component and understand what it does. When affordances are ambiguous (Is that a button or a label? Is that text editable?), users hesitate — and hesitation means friction.

Principle #10: User Control
Users should feel in control of the interface, not controlled by it. This means:

Providing undo/redo for significant actions
Letting users cancel operations in progress
Avoiding unexpected changes to the page (no auto-redirects, no surprise modals)
Giving users control over notification frequency and preferences
An interface that forces users down a single path — or makes irreversible changes without warning — creates anxiety. Control creates confidence.

Principle #11: Efficiency
Efficient interfaces minimize the steps, clicks, and cognitive effort required to complete a task. This is especially important for frequently used features and high-volume workflows.

Efficiency techniques:

Remember user preferences and recent selections
Provide keyboard shortcuts for common actions
Use progressive disclosure to show advanced options only when needed
Reduce form fields to the absolute minimum required
Principle #12: Familiarity
Leverage conventions users already know. A shopping cart icon, a hamburger menu, a magnifying glass for search — these patterns are deeply ingrained. Using established conventions means users spend zero cognitive effort learning your navigation.

Familiarity extends to layout patterns too. Users expect primary navigation at the top or left, content in the center, and actions at logical endpoints. Novelty is welcome in branding and visual design; in navigation and interaction patterns, predictability wins.

Principle #13: Closure — Sequences Should Have Clear Endpoints
Every user journey should have a clear beginning, middle, and end. When a user completes a task (submitting a form, making a purchase, finishing onboarding), the interface should confirm completion and suggest the next step.

Without closure, users feel uncertain: “Did my order go through?” “Is my account set up?” Success states, confirmation screens, and completion summaries provide the psychological closure users need to move forward confidently.

Principle #14: Progressive Disclosure
Show users only what they need at each step. Advanced options, detailed settings, and edge-case features can be hidden behind expandable sections, “Advanced” links, or secondary screens.

Progressive disclosure keeps the interface simple for most users while still providing power and flexibility for those who need it. It’s a practical application of the simplicity principle — you’re not removing features, you’re organizing them by frequency of use.

---

## Development rules for large, complex UI

Engineering rules that apply to every UI change. Full how-to and per-slice checks: [docs/reviews.md](reviews.md#ui-review-against-uidesignprinciplesmd-2026-11-13) (section S0).

0. **Same job, same component.** One job has one kit component and one look on every page: dropdown `Select`, text `TextInput`, search `SearchInput`, on/off setting `Toggle`, list/ack tick `Checkbox`, 2-5 options `Segmented`, filters with counts `Chips`, row actions `Menu`, status `StatusPill`, buttons `Button`, lists `DataTable`, messages `Callout`, confirms `ConfirmDialog`. No raw `select`, `input`, checkbox or `details` menu in pages. If the kit lacks the control, add it to `components/ui` first. Pages never restyle kit controls. Inventory and migration: S15 in the review file.
1. **Design system.** No hex colours, rgba, pixel font sizes below 11 px or z-index numbers in new code. Use theme tokens. Reuse `components/ui` before writing markup. Use an 8 pt spacing scale. Build mobile first with `rem`, `%`, `dvh`. Use container queries for reusable widgets.
2. **Structure.** Keep components under 150-200 lines (and under 12 KB). Separate presentational components (props in, callbacks out) from containers and hooks that call the API. Type all props explicitly: no `any`, no spreading unvalidated `...rest` onto DOM elements. Do not add new dependencies without approval.
3. **State.** Model multi-step flows as a union (`idle | loading | success | error`), not overlapping booleans. Keep server data out of global stores. Put shareable UI state (tab, filter, range, search) in the URL.
4. **Four states on every data view.** Loading uses a layout-matched skeleton. Empty shows a message and one primary action. Error shows a readable message with Retry, inside an error boundary per widget. Populated handles long text (ellipsis), missing avatars, and long lists (paginate or virtualise over 100 rows). Every mutation shows busy feedback. Destructive actions use an in-app confirm, never `window.confirm`.
5. **Accessibility.** No click handlers on `div` or `span`; use `button`, `a`, `input` or `dialog`. Meet WCAG AA: 4.5:1 text, 3:1 large text and interactive borders. Every interactive element has a visible `:focus-visible`. Modals trap focus and restore it. Icon-only buttons have `aria-label`. Status is never shown by colour alone.
6. **Workflow.** Outline the component tree, state and edge cases before coding a new view. Before a PR: type-check, build, no unused imports, no `console.log`, no leftover `TODO`. State the manual checks in the PR body if there is no test runner.

---

## Element checklist (applies to every element, on every page)

Every button, link, field, dropdown, toggle, tab, chip, card, table, pill, menu, dialog, chart, tile and message must pass all of these before a PR merges. Reviewers check the elements the PR adds or touches.

1. **Component:** it is the kit component for its job (rule 0). No raw control, no page-level restyle.
2. **Tokens:** colours, sizes, radius and spacing come from tokens. No literals.
3. **Label (P1):** visible, plain-word label or text; buttons name their action; icons have text or `aria-label`.
4. **Same as elsewhere (P2):** same look, wording and behaviour as the same element on other pages (same status words, same date format, same confirm).
5. **Hierarchy (P3):** at most one primary action per card or page area; destructive actions are not next to everyday ones at the same weight.
6. **Feedback (P4):** shows hover, focus, pressed, busy, success and error states.
7. **Accessible (P5):** keyboard reachable, visible focus ring, 4.5:1 text and 3:1 borders, not colour-only, 44 px tap target on phones.
8. **Necessary (P6, P14):** it serves the page's goal; advanced options sit behind a disclosure; no duplicate of something already on the page.
9. **Responsive (P7):** works at 390 px and 1440 px without sideways page scroll.
10. **Safe (P8, P10):** constrained input where choices are known, sensible default, inline validation, in-app confirm for destructive actions, undo or cancel where possible.
11. **Looks like what it does (P9, P12):** clickable things look clickable; read-only text does not look like a field; familiar icons.
12. **Fast (P11):** remembers last choices where useful; no extra steps.
13. **Ends clearly (P13):** a finished action says it is done and what is next.
14. **Four states:** loading, empty (with next step), error (with Retry) and populated (long text, many rows) are handled.

A PR that touches web/ includes this checklist in its body with each item ticked or an exception noted.

## OpenManage UI v2: design system and build plan

Status: approved and implemented. U0-U13 are built (2026-11-10); a real-device UI check remains. Revision 2, 2026-11-09: builds on his own UI work on main (#272 shell, tabbed Wi-Fi, Firmware updates; #273 Package details), adds a flow audit, a Wi-Fi rework, a Settings page and more colour.
Target look: the two Dribbble shots he picked (Salesforce CRM invoice management, HR management dashboard): light canvas, white rounded cards, soft shadows, a strong blue accent, colourful icon tiles, pill status chips, roomy tables, soft charts. Dribbble is blocked from our network, so this follows that style family, not pixel copies.

Mocks (open in a browser): [home](ui-v2/home.html) · [devices](ui-v2/devices.html) · [device](ui-v2/device.html) · [firmware](ui-v2/firmware.html) · [wifi](ui-v2/wifi.html). Tokens live in [mock.css](ui-v2/mock.css). PNGs: project files `designs/ui-v2/`.

### 1. Decisions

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

### 2. Flow audit (demo walk-through of every page, 2026-11-09)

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

### 3. Tokens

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

### 4. Type

Plus Jakarta Sans. Tabular numbers in tables and KPIs. Mono (IP, MAC, versions): system mono 12.5px.
h1 26/700 · KPI 30/700 · card title 16/700 · body 14/400 · secondary 13 · labels, table head, pills 12/600 · nav group 11/600 uppercase.

### 5. Components (`web/src/components/ui/`, no new deps)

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

### 6. Shell

- Sidebar 248px white. Each item: 30px tile in its section hue (soft), label, optional count. Active: soft hue background, tile filled with the hue, white icon.
- Top bar on the canvas: search pill (devices, clients, pages), theme toggle, red bell when Needs you > 0, account pill with menu.
- Content max 1400px. Breakpoints: ≤1100 KPI 2 columns, 2:1 rows stack; ≤760 existing phone bottom bar, tables become cards.
- Routes: the app Settings page is `/preferences`; Usage is `/usage`. `/settings` (device picker), `/settings/<id>` (device Settings tab) and `/backups` (device backups) keep their current addresses (D9).

### 7. Page plan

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

### 8. PR slices (Sonnet, in order)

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

### 9. Room for future features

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

### 10. Rules for implementers

- Read this file and the mock HTML before each slice; copy values from `mock.css`.
- Tokens only; add a token here first if one is missing. No new dependencies except the font (U2). No chart library.
- One primary button per view; buttons name the action. Say "device", never "router" in generic text.
- Every card gets an icon; every empty state gets a next step.

## UI v2 handover (for the agent that builds a slice)

Status: design approved and merged 2026-11-09. U0-U13 are built (2026-11-10). Remaining: a real-device UI check and a public `COMMERCIAL.md` for the sidebar link. The slice process below is for future UI work; do not start a new slice without Nishant assigning it.

### Read first
1. [design-system.md](#openmanage-ui-v2-design-system-and-build-plan): decisions, flow audit (F1-F11), tokens, components, page plan, future-feature homes, slices U0-U13.
2. The mock for your page: `home.html`, `devices.html`, `device.html`, `firmware.html`, `wifi.html`. Shared: `mock.css` (all tokens), `shell.js` (sidebar + top bar), `icons.js` (Lucide icons, ISC).
3. Repo rules: AGENTS.md, AGENTS.md, plan.md 6b.

Screenshots of the mocks: project files `designs/ui-v2/*.png` (2x).

### View the mocks
Open the HTML in a browser. The font loads from `docs/ui-v2/fonts/pjs-{400,500,600,700}.woff2`, which is not committed; without it the mocks fall back to the system font. To get it: `npm i @fontsource/plus-jakarta-sans` anywhere, then copy `files/plus-jakarta-sans-latin-<w>-normal.woff2` to `fonts/pjs-<w>.woff2` (keep that folder out of Git).

### One slice = one thread = one PR
- Model: Sonnet. No Opus review (styling/layout only). Do not touch the firmware typed-name confirm.
- Order: U0 first (demo data fix), then U1, U2 ... Each slice assumes the previous ones merged.
- Branch from latest main. Run `cd web && npm ci && npm run build`.
- Before/after screenshots at 1440 and 390 px wide with `VITE_DEMO=1 npm run dev`; attach to the PR.
- No feature removed. Moving is fine; old URLs must keep working.
- Update the plan.md 6b line (mark the slice done) in the same PR.
- Ask Nishant before merging (not docs-only).

### Prompt template for a slice thread
> Build UI v2 slice U<n> (<name>) for OpenManage. Read docs/ui.md and design-system.md section 8 row U<n>, plus the matching mock. Sonnet, one PR, screenshots before/after, plan.md 6b updated. Caveman replies.

### Known facts
- App Settings route is `/preferences` (D9). `/settings` and `/settings/<id>` stay the device settings picker and tab; `/backups` stays device backups. Use the `settings` nav key for `/preferences` and rename the existing `/settings` page key (for example `deviceSettings`) in `nav.ts`; `useDeviceRoute` keeps `/settings/<id>`.
- Themes: light is the default; dark is `[data-theme="dark"]`, set by the top-bar toggle and saved as `om_theme` in localStorage. Everyone uses Plus Jakarta Sans (`@fontsource/plus-jakarta-sans`). Colours come from the token blocks in `theme.css`; `styles.css` has no literals.
- Demo mode renders every page and tab (U0 merged 2026-11-09). The crash came from the desired package set (`/api/devices/{id}/package-set`), not package sources.
- Nav source: `web/src/nav.ts` (sections) and `components/Sidebar.tsx`. Device tabs: `components/DevicePage.tsx`. Wi-Fi tabs: `components/WifiPage.tsx`.
- Package details already uses an expandable section with a hint (#273); the kit Disclosure (U3) should reuse that behaviour.

## Plan notes: UI layout (target)

The menu follows the pillars. Every built page stays; some move, each as its own small UI PR.

- **Home:** what needs attention, plus suggestions from every pillar.
- **Devices:** list, device page (Overview, Settings, Wi-Fi, Backups, Updates tabs), Checks.
- **Updates:** firmware and packages; Advanced keeps plans for many devices, package sets, inventory, rollouts.
- **Addresses:** IPAM, moved out of Devices.
- **Map:** floor plan at `/floor-plan`.
- **Wi-Fi:** roaming check, profile, advisor, channels. **Guest Wi-Fi:** guest QR, temporary keys and chat delivery. People and RADIUS in a collapsed Advanced block.
- **Usage:** new, pillar 6.
- **Settings:** fleet settings and best-practice checks, plus app settings (users, chat destinations, Home Assistant).
- **Activity:** audit log.

## Plan notes: 9. Mobile UI

- Same app, phone-first: bottom navigation, card rows instead of wide tables, 44 px touch targets, one-handed primary actions.
- Compact device page; the firmware flow reads as one step at a time on a phone.
- Installable PWA only if it never caches authenticated responses, secrets or stale device data. Native app not planned (would be a second codebase).
- No new backend, service or dependency. Test on a real phone on the LAN, over HTTPS where enabled.
- Only after VLANs (Pillar 8); RADIUS follows.
