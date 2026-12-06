# UI

Part of the plan · all docs

Everything for building and reviewing the interface: the design principles every `web/` change must follow, the v2 design system (tokens, components, page plan), and the working process. The v2 HTML mocks were removed once the design was built; the running app (`VITE_DEMO=1 npm run dev` in `web/`) is the reference, and the mock files stay in git history (before the docs cleanup).

Next version: the v3 review and build plan is in [ui-redesign.md](ui-redesign.md) (partly built: UX0-UX3 per plan.md).

Contents:

- [Design principles](#design-principles)
- [Design system (v2)](#design-system-v2)
- [Working on the UI](#working-on-the-ui)

## Design principles

The 14 UI design principles. Each is a rule for every `web/` change.

1. **Clarity.** Every label, icon, button and heading says what it is and does.
   - Name buttons by action: "Save draft", not "Submit".
   - Pair icons with text unless the icon is universal.
   - Give every field a visible label. A placeholder is not a label.
   - Errors say what went wrong and how to fix it.
   - Use plain language. If a user has to guess, fix the wording.
2. **Consistency.** The same job looks and behaves the same everywhere: buttons, colors, type, spacing, interactions. Three levels:
   - Internal: elements behave the same within the product.
   - External: follow conventions users know from other apps.
   - Design system: one shared component kit, so nobody builds a second version of a part.
3. **Visual hierarchy.** Size, color, contrast, spacing and position show what matters first.
   - One primary action per view, larger and more colored than the rest.
   - Consistent heading sizes (H1 > H2 > H3).
   - The most important content gets the most weight; supporting content stays reachable but quiet.
4. **Feedback.** Every action shows a visible result.
   - Click: pressed, loading, done.
   - Form submit: success message or error details.
   - Drag: show valid drop zones.
   - Processing: progress indicator or skeleton.
   - Even a small change (color, brief animation) beats silence, which causes repeated clicks.
5. **Accessibility.** The interface works with visual, motor, auditory and cognitive limits.
   - Contrast 4.5:1 for normal text, 3:1 for large text.
   - Everything interactive works by keyboard.
   - Alt text for images, ARIA labels for custom parts, semantic HTML for screen readers.
   - Never use color alone to carry meaning.
   - Build with real components, so accessibility problems show up during design.
6. **Simplicity.** Remove what does not serve the user's goal. Every extra element, option or decoration adds load.
   - Simple is not minimal: a dense dashboard is simple if it is well organized.
   - The test is task completion without confusion or extra steps.
7. **Flexibility.** Support different skill levels, preferences and contexts, with more than one path to the same result.
   - Keyboard shortcuts next to point and click.
   - Search and browse.
   - Customizable dashboards.
   - Layouts that adapt to screen size and input.
8. **Error prevention.** Make mistakes hard.
   - Inline validation before submit.
   - Disable buttons while required fields are empty.
   - Confirm destructive actions ("Delete this item?").
   - Sensible defaults.
   - Constrain inputs: date pickers, dropdowns.
   - When an error happens, be specific and actionable: "Email address must include an @ symbol", not "Invalid input".
9. **Affordance.** Looks say how to use it: buttons look clickable, links differ from text, drag handles look grabbable. If a user cannot tell a button from a label, or whether text is editable, fix the look.
10. **User control.** The user drives the interface.
    - Undo and redo for significant actions.
    - Cancel for operations in progress.
    - No surprise redirects or modals.
    - User control over notification frequency.
    - Irreversible changes get a warning first.
11. **Efficiency.** Fewer steps, clicks and thought, especially in frequent workflows.
    - Remember preferences and recent choices.
    - Keyboard shortcuts for common actions.
    - Progressive disclosure for advanced options.
    - The minimum number of form fields.
12. **Familiarity.** Use conventions users already know (cart icon, hamburger menu, magnifier for search). Keep primary navigation at the top or left, content in the center, actions at logical endpoints. Be novel in branding and visual style, not in navigation or interaction.
13. **Closure.** Every journey has a clear end. When a task completes (form, purchase, onboarding), confirm it and suggest the next step. Use success states, confirmation screens and completion summaries so users never wonder whether it went through.
14. **Progressive disclosure.** Show only what the current step needs. Put advanced options, detailed settings and edge cases behind expandable sections, "Advanced" links or secondary screens. This applies simplicity (principle 6): features are organized by frequency of use, not removed.

---

### Development rules for large, complex UI

Engineering rules that apply to every UI change. Build standard and how-to: [Working on the UI](#ui-build-standard-was-s0).

0. **Same job, same component.** One job has one kit component and one look on every page: dropdown `Select`, text `TextInput`, search `SearchInput`, on/off setting `Toggle`, list/ack tick `Checkbox`, 2-5 options `Segmented`, filters with counts `Chips`, row actions `Menu`, status `StatusPill`, buttons `Button`, lists `DataTable`, messages `Callout`, confirms `ConfirmDialog`. No raw `select`, `input`, `textarea`, checkbox or `details` menu in pages. If the kit lacks the control, add it to `components/ui` first. Pages never restyle kit controls. Inventory and migration: S15 in the review file.
   0a. **Field vs FieldRow.** `Field` (class `ui-field`, `ui.css`) is a label over one control with help under it, used inside `.ui-controls-row` (fields wrap, min 200 px, never squeeze). `FieldRow` (class `ui-fieldrow`, `parts.css`) is a settings-editor row, label and help left, control right. The class names must stay different: they once clashed and squeezed every form row (audit P1). A grid or flex parent that holds a form must use `minmax(0, 1fr)` columns so a long select cannot widen the page (audit P2). `.ui-field` rows hug the top (`align-content: start`), labels and help text keep `min-width: 0` without `.form-grid`/`.chat-destinations` label overrides breaking `.ui-field` grid layout, and `.form-grid`/`.form-row`/`.desired-set-fields` stack to `minmax(0, 1fr)` on phones (2026-12-03); guard rule (o) fails on side-by-side inputs or selects whose top or height differ by more than 1 px.
1. **Design system.** No hex colours, rgba, pixel font sizes below 11 px or z-index numbers in new code. Use theme tokens. Reuse `components/ui` before writing markup. Use an 8 pt spacing scale. Build mobile first with `rem`, `%`, `dvh`. Use container queries for reusable widgets.
2. **Structure.** Keep components under 150-200 lines (and under 12 KB). Separate presentational components (props in, callbacks out) from containers and hooks that call the API. Type all props explicitly: no `any`, no spreading unvalidated `...rest` onto DOM elements. Do not add new dependencies without approval.
3. **State.** Model multi-step flows as a union (`idle | loading | success | error`), not overlapping booleans. Keep server data out of global stores. Put shareable UI state (tab, filter, range, search) in the URL.
4. **Four states on every data view.** Loading uses a layout-matched skeleton. Empty shows a message and one primary action. Error shows a readable message with Retry, inside an error boundary per widget. Populated handles long text (ellipsis), missing avatars, and long lists (paginate or virtualise over 100 rows). Every mutation shows busy feedback. Destructive actions use an in-app confirm, never `window.confirm`.
5. **Accessibility.** No click handlers on `div` or `span`; use `button`, `a`, `input` or `dialog`. Meet WCAG AA: 4.5:1 text, 3:1 large text and interactive borders. Every interactive element has a visible `:focus-visible`. Modals trap focus and restore it. Icon-only buttons have `aria-label`. Status is never shown by colour alone.
6. **Workflow.** Outline the component tree, state and edge cases before coding a new view. Before a PR: type-check, build, no unused imports, no `console.log`, no leftover `TODO`. State the manual checks in the PR body if there is no test runner.

---

### Element checklist (applies to every element, on every page)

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
14. **Four states:** loading, empty (with next step), error (with Retry) and populated (long text, many rows) are handled, and shown in the stress demo screenshots.
15. **Matches the mockup:** side by side with its v3 mockup at 1440 and 390; no text overlaps, clips or wraps one word per line.

A PR that touches web/ includes this checklist in its body with each item ticked or an exception noted.

## Design system (v2)

Status: approved and implemented. U0-U13 are built (2026-11-10); a real-device UI check remains. Revision 2, 2026-11-09: builds on his own UI work on main (#272 shell, tabbed Wi-Fi, Firmware updates; #273 Package details), adds a flow audit, a Wi-Fi rework, a Settings page and more colour.
Target look: the two Dribbble shots he picked (Salesforce CRM invoice management, HR management dashboard): light canvas, white rounded cards, soft shadows, a strong blue accent, colourful icon tiles, pill status chips, roomy tables, soft charts. Dribbble is blocked from our network, so this follows that style family, not pixel copies.

The v2 mocks (home, devices, device, firmware, wifi) were removed once built; screenshots are in the project files `designs/ui-v2/`. Tokens are in section 3 below and in `web/src/theme.css`.

### 1. Decisions

| #   | Decision                                                                                                                                                                                                                                                                                                                                                                                                                           | Why                                                                                                                        |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| D1  | **Light theme by default.** Dark stays as a toggle (top bar moon icon, saved in localStorage).                                                                                                                                                                                                                                                                                                                                     | Both references are light. Reopens the "light theme deferred" note from #272.                                              |
| D2  | **One font: Plus Jakarta Sans** via `@fontsource/plus-jakarta-sans`. Drop DM Sans and Space Grotesk.                                                                                                                                                                                                                                                                                                                               | Matches the references. No CDN.                                                                                            |
| D3  | **Blue `#3b5bfd` for actions, plus one colour per section** (section hue on its nav tile, page icon and card icons). Status colours mean status only.                                                                                                                                                                                                                                                                              | His ask: more colour and icons, without colour noise on buttons.                                                           |
| D4  | **Every colour is a token.** No hex in components or page CSS.                                                                                                                                                                                                                                                                                                                                                                     | Needed for D1; today `styles.css` has ~520 hard-coded colours.                                                             |
| D5  | **Keep his structure and labels from #272** (Firmware updates, device tab "Firmware", Wi-Fi tabs, People as a Settings tab built 2026-11-21). Firmware updates is split into **Firmware updates · Rollouts · Software · Extra packages**. Add **Usage** (B1c), **Guest Wi-Fi** and **Settings**. Sidebar groups: Overview (Home, Devices, Map, Usage) · Manage (Firmware updates, Wi-Fi, Guest Wi-Fi, People, Activity, Settings). | Builds on his work; each firmware job gets its own tab and guests get their own page.                                      |
| D6  | **Top bar = search + theme + "Needs you" bell + account menu** (Password, Sign out).                                                                                                                                                                                                                                                                                                                                               | Frees the bar; reference pattern.                                                                                          |
| D7  | **Each page answers one job; each setting lives in one place** (see section 2).                                                                                                                                                                                                                                                                                                                                                    | Flow audit.                                                                                                                |
| D8  | No feature removed; moving is fine. Safety rules unchanged (typed device name, no forced disconnect, SSIDs and passwords never change silently).                                                                                                                                                                                                                                                                                   | Project rules.                                                                                                             |
| D9  | **App Settings lives at `/preferences`.** `/settings` and `/settings/<id>` stay the device settings picker and tab; `/backups` stays device backups.                                                                                                                                                                                                                                                                               | F2 keeps those device URLs, so reusing `/settings` for the app page would collide with the device tab and break bookmarks. |

### 2. Flow audit (demo walk-through of every page, 2026-11-09)

What blocks "anyone can use it":

| #   | Problem today                                                                                                                                                                                                      | Fix in v2                                                                                                                                                                                                                                                                                                                                                                                                 |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| F1  | **Settings are scattered**: check interval on Checks, backup schedule and snapshots on Backups, timezone/NTP and Home Assistant under Wi-Fi > Advanced, device alerts (ntfy/Gotify/Telegram) under Wi-Fi > Guests. | New **Settings** page with tabs: General (timezone, NTP for all devices), Schedules (backups, snapshots, checks), Notifications (alerts and chat destinations), Integrations (Home Assistant). Old places show a one-line link "Change in Settings".                                                                                                                                                      |
| F2  | **Device settings and Backups tabs open with an empty device picker**, duplicating the device page tabs.                                                                                                           | Devices section tabs become **Devices · Checks · Addresses**. Settings and Backups live on the device page only. `/settings` and `/backups` open a "Pick a device" card grid (not a dropdown), then go to that device's tab; each card is the mockup Devices card: art panel, name with status pill, model and role, address and firmware. The app-wide Settings page is separate at `/preferences` (D9). |
| F3  | **Wi-Fi page has no Wi-Fi in its Overview** (shows device counts), and the same "turn on fast roaming" advice appears in three panels (roaming check, learned settings, advisor). Advanced mixes unrelated things. | Wi-Fi rework, section 7.                                                                                                                                                                                                                                                                                                                                                                                  |
| F4  | **Devices table actions are four unlabeled icons** (check, key, backup, delete) with delete next to them.                                                                                                          | Row click opens the device. One labelled "Open" button. Delete moves to the device page ⋯ menu with typed confirm.                                                                                                                                                                                                                                                                                        |
| F5  | **Activity shows raw codes** (`device.create`, `snapshot.capture`, `{}`, `device d1`).                                                                                                                             | Plain sentences with names and an icon per kind ("Nishant added **Living room AP**"), grouped by day, filter chips.                                                                                                                                                                                                                                                                                       |
| F6  | **Machine dates** (`11/9/2026, 12:06:14 PM`).                                                                                                                                                                      | Relative time ("2 min ago"), full date in a tooltip.                                                                                                                                                                                                                                                                                                                                                      |
| F7  | **Off switches styled as primary** ("Disable monitoring", "Disable scheduled backups" in the accent colour).                                                                                                       | Toggles with a label and state ("Scheduled backups: On"). Primary colour only for the main forward action.                                                                                                                                                                                                                                                                                                |
| F8  | **Empty states are dead ends** ("No inventory yet", "No router is marked as the DHCP host", "No roles yet").                                                                                                       | Every empty state names the next step and has a button for it ("Read from device", "Mark the DHCP host", "Add a role").                                                                                                                                                                                                                                                                                   |
| F9  | **Long paragraphs under every title** and repeated "Nothing is changed".                                                                                                                                           | One line per card. Safety facts move to the confirm step, where they matter.                                                                                                                                                                                                                                                                                                                              |
| F10 | **Demo mode crashes** on the device page, Map, Rollouts & software and the device Firmware tab (mock data missing for operations, room calibration and package sources).                                           | U0 fixed the demo data (2026-11-09), so every slice can show before/after screenshots. Demo-only; real API unaffected.                                                                                                                                                                                                                                                                                    |
| F11 | Footer "Early development", Password/Sign out buttons in the bar, page subtitle repeated as card subtitle.                                                                                                         | Removed / moved into the account menu.                                                                                                                                                                                                                                                                                                                                                                    |

Main user journeys, after v2 (each must work in at most 3 clicks from Home):

1. _Is everything OK?_ Home: KPIs + Needs you list, each item with one button.
2. _Fix a device that changed or went offline:_ Needs you item → Review / Check → device page.
3. _Update firmware:_ Firmware updates → 4-step strip, one primary button per step, typed name at the end.
4. _Restore a backup:_ Devices → device → Backups tab → Restore (password). A backup without an Ed25519 host key shows a CANNOT RESTORE tag and a disabled Restore button with the reason as its title. Giving OpenManage a login for a device, adding an access point and rebooting a device each ask for your OpenManage password first (`askAdminPassword`, sent as `admin_password`).
5. _Give a guest Wi-Fi:_ Guest Wi-Fi → Show QR (or send it to a chat).
6. _Fix bad roaming:_ Wi-Fi → Suggestions card → Preview fix → confirm.
7. _Reserve an address:_ Devices → Addresses → Reserve.
8. _Change a schedule or alert:_ Settings.

### 3. Tokens

Light values (dark: today's `theme.css` palette mapped to the same names).

| Group                            | Tokens                                                                                                                                                                             |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Surfaces                         | `--bg #f4f6fb` · `--surface #fff` · `--surface-2 #f8fafc` · `--surface-3 #f1f4f9`                                                                                                  |
| Lines                            | `--line #e7eaf0` · `--line-strong #d5dae3`                                                                                                                                         |
| Text                             | `--text #101828` · `--text-2 #344054` · `--muted #667085` · `--faint #98a2b3`                                                                                                      |
| Action                           | `--primary #3b5bfd` · `--primary-hover #2f4be0` · `--primary-soft #eef1ff`                                                                                                         |
| Status (fg / soft)               | ok `#12b76a/#e8f8ef` · warn `#f79009/#fff4e5` · bad `#f04438/#feeceb` · info `#2e90fa/#eaf4ff`                                                                                     |
| Palette (tiles, charts, avatars) | indigo `#6366f1` · violet `#7a5af8` · pink `#ee46bc` · orange `#f97316` · teal `#0e9384` (`--teal-ink #0b7268`, dark `#5eead4`) · cyan `#06aed4`, each with a `-soft` tint         |
| Section hues                     | Home blue · Devices indigo · Map teal · Usage cyan · Firmware updates orange · Wi-Fi violet · Guest Wi-Fi amber · People pink · Activity slate `#475467` · Settings grey `#667085` |
| Shape                            | `--r-card 16px` · `--r-ctl 10px` · `--r-pill 999px` · `--ctl-h 40px` (32 small)                                                                                                    |
| Shadow                           | `--shadow-card 0 1px 2px rgba(16,24,40,.04), 0 6px 20px -8px rgba(16,24,40,.08)` · `--shadow-pop 0 20px 48px -12px rgba(16,24,40,.22)`                                             |
| Spacing                          | 4 8 12 16 20 24 32. Card padding 20, grid gap 20, page padding 32 (16 phone). One page gap `--page-gap` 20 (16 phone) between every stacked page block (page header, tabs, banners, cards, stat-tile grids, tables, callouts); the page container owns it (`.content` and `.ui-page-stack` are flex columns with `gap`), children add no margins. Stat-tile grid gap is the same token. Inside a card body, a block that follows a block gets the token too; several blocks in one card each get a `.ui-subhead` (e.g. Map > Time in rooms: By room, By device). A plain wrapper `<div>` between a page and its blocks must be `.ui-page-stack`. Guard rule (p) fails when two adjacent blocks, or a tile grid, differ from `--page-gap` (2026-12-03).                                                                                                      |

v3 kit parts (UX1, [ui-redesign.md](ui-redesign.md) 3.6), in `components/ui/`, styles in `parts.css`: `DeviceArt` (`artKind(role, model)` picks the drawing (access points are desk boxes unless the model name clearly says ceiling: EAP###, UniFi U6/U7/nanoHD/AC Pro, "ceiling", "disc"; whole words only, so part numbers like JIDU6801 never match); LEDs follow online, attention, offline), `Illustration`, `Sparkline`, `SignalBars` (helpers in `chart.ts`), `GuidedCard` (Later moves on, never dismisses), `Drawer` and `BottomSheet` (use `useDialog`), `Toast` (`ToastProvider` + `useToast`; errors stay until closed; an optional action such as Undo keeps the message up for 8 s; mounted at the app root since C4), `FieldRow` (label, help, technical name, state marks), `BasketBar` (used by the device Settings tab since 2026-11-21), `CopyBlock`, `SubSteps`, `CheckButton`. Forms: in a row of several fields (`.ui-controls-row`) each `Field` stacks label over control with help under it, min 200 px, and wraps to a new line instead of shrinking; label beside control only in a one-field-per-line settings list (audit P1). One card style (kit `Card` header); no card nested more than 2 deep. Demo-only gallery at `/kit` (`VITE_DEMO=1`, lazy loaded, absent from real builds).

v3 foundation (UX0, [ui-redesign.md](ui-redesign.md) 3.2 and 3.5), in `theme.css` for both themes:

| Group      | Tokens                                                                                                                                                               |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Changed    | `--bg` light `#f2f4fb`, dark `#0a0f1e` · dark `--surface #121930`, `--surface-2 #172040`, `--surface-3 #1c274a`, `--line #232e52` · `--r-card 18px` · `--r-ctl 11px` |
| Hero       | `--hero-a` `--hero-b` `--hero-c` · `--r-hero 24px` (one hero per page at most)                                                                                       |
| Glass      | `--glass` with `backdrop-filter: var(--glass-blur)`; floating things only, never cards                                                                               |
| Depth      | `--shadow-1` card · `--shadow-2` floating                                                                                                                            |
| Device art | `--art-body` `--art-body2` `--art-line`                                                                                                                              |
| Density    | `--row-h 44px` · `--card-pad 20px`; `data-density="compact"` on a parent gives 32 and 14                                                                             |
| Motion     | `--dur-1 120ms` · `--dur-2 200ms` · `--dur-3 320ms` · `--dur-4 600ms` · `--ease-out` · `--ease-spring`                                                               |

Motion helpers are classes in `components/ui/motion.css`: `m-enter` (fade in and rise), `m-stagger` (children one after another, six at most), `m-press`, `m-lift`, `m-shimmer`. Only `transform` and `opacity` animate. With the system "reduce motion" setting, or `data-motion="reduce"` on the root, only fades are left and loops stop (`motion.test.ts`). Do not write new keyframes on a page; add a helper.

Pill text uses darker shades for AA contrast: ok `#067647`, warn `#b54708`, bad `#b42318`, info `#175cd3`. Check contrast in each PR.

### 4. Type

Plus Jakarta Sans. Tabular numbers in tables and KPIs. Mono (IP, MAC, versions): system mono 12.5px.
h1 26/700 · KPI 30/700 · card title 16/700 · body 14/400 · secondary 13 · labels, table head, pills 12/600 · nav group 11/600 uppercase.

### 5. Components (`web/src/components/ui/`, no new deps)

| Component        | Spec                                                                                                                                                                                               |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **PageHeader**   | 52px section-hue icon tile (white icon, soft shadow) + h1 + one line; actions right, max one primary.                                                                                              |
| **Card**         | white, 1px line, radius 16, shadow. Header: 32px coloured icon tile + title + optional one-line subtitle; one action right.                                                                        |
| **KpiTile**      | label + 40px coloured icon tile; value; footer = delta pill, note, progress bar or split meter. Variant **hero**: blue→violet gradient, white text (one per page). Compact variant for list pages. |
| **StatusPill**   | dot + text, soft bg. ok/warn/bad/info/mute + palette colours for roles and bands.                                                                                                                  |
| **Button**       | primary, secondary, ghost, danger. Icon left. Busy keeps width, `aria-disabled`.                                                                                                                   |
| **Toggle**       | switch + label + state text. Replaces Enable/Disable button pairs (F7).                                                                                                                            |
| **Tabs**         | segmented, `--surface-3` track, active white; icon + label + optional count pill.                                                                                                                  |
| **Chips**        | filter pills with counts; active dark.                                                                                                                                                             |
| **DataTable**    | soft header, 14px rows, hover tint, first column icon/avatar + name + sub-line (`.ui-table-name` and `.ui-home-device` keep a 13-15.5 rem floor with word-boundary wrapping so multi-word names never squeeze to one word per line), row click opens, footer count + pager. Phone: stacked cards. |
| **ListRow**      | coloured icon tile + title/sub + action(s). Needs you, Suggestions.                                                                                                                                |
| **ActivityFeed** | coloured avatar or kind icon + sentence + relative time.                                                                                                                                           |
| **Stepper**      | numbered circles with connecting line; done/current/next.                                                                                                                                          |
| **Disclosure**   | inset box, icon + title + count, `Chevron` on the right: a chevron in a small round chip that turns when open (also selects, menus, Details; raw `<details>` get it from CSS). Optional choices (arrange, set up later) use `Card collapsible`: header is the fold button, folded by default, state kept per card. |
| **Callout**      | warn/info soft bg, icon, bold first sentence. The text block takes the rest of the row (`.ui-callout > div`, `min-width: 0`) so the icon never sits alone above it (2026-12-04). |
| **EmptyState**   | coloured icon tile, one line, one button (F8).                                                                                                                                                     |
| **DevicePicker** | card grid of devices (icon, name, status) for pages that need a device (F2).                                                                                                                       |
| **Charts**       | hand-rolled SVG: area line with gradient, dashed grid, dark tooltip, legend pills; bar strip; split meter. Series colours from the palette.                                                        |
| **Modal**        | white, radius 20, shadow-pop. Typed-name confirm unchanged.                                                                                                                                        |

Icons: Lucide, everywhere: nav, page header, every card header, tabs, buttons, list rows, empty states. 18px nav/tiles, 16px buttons/tabs.

Round 9 U1 (2026-11-24) moved the remaining page buttons into `Button` and added the `Table` and `TableSortButton` primitives to the kit, so Usage, Users and the Dashboard hold no raw controls. The control gate baseline is now 47 buttons, 6 tables and 37 inline styles (the one remaining Usage style is a live percentage width).

Round 9 U2 (2026-11-24) is the wording pass: the Login screen says "OPENMANAGE" and "Sign in with your administrator account"; Settings People uses "person" for the account list, its column, add/disable messages and the add dialog; the two Integrations CA-certificate disclosures have distinct summaries, so the repeated-sentence guard finding is gone. NB4 (2026-11-25, finished 2026-12-02) finishes UX12/UX15 leftovers: Login, Setup, Ipam notes, FleetSettings, FirmwareRollouts, and PageRouter banners use kit controls (`TextInput`, `TextArea`, `Button`, `Callout`, `TableSortButton`); `web/src/components/ui/labels.ts` centralizes plain role, auth, appearance, and firmware/software/rollout status wording; headings stay inside cards and top page banners stay single; repeated field hints in `NetworkPlan`, `WifiRoaming`, and `WifiAdvisor` are deduplicated; and phone 44 px targets (`.ui-switch > button` cascade order, `input` min-height, `.port-note`, sort/zoom/tool buttons, card/settings links, summaries) plus `.auth-card`/`th`/status AA semantic token contrast are verified (layout-guard baseline 96 → 76, 0 small-target findings).

### 6. Shell

- Device settings freshness (L2): the page header says "Last read from the device <time> (<source>)". It opens on the stored settings at once and refreshes from the device in the background; an offline device still shows its settings with the old time.
- Device Settings tab (UX9, 2026-11-21): the device header folds to one compact line (drawing, name, status, model · address · updated time) with the "Every change can undo itself" pill, so there is no separate "Device settings" title or paragraph. The left catalog has a search box over page and field text, and System / Network / Expert groups with a count of unsaved changes per page. The right panel shows a section picker (for example "Addresses handed out" and "Names" on DHCP and DNS) only when the catalog groups that page by UCI section. Rows use `FieldRow`: label, help, technical name in Expert, and Edited or Locked marks. `BasketBar` counts every change on the device across pages and opens the existing preview; Discard clears the drafts. Same catalog, save path, preview and URLs; no new route.
- v3 shell (UX2): sidebar groups Overview (Home, Devices, Map, Usage) · Network (Wi-Fi, Guest Wi-Fi, Addresses, Connections) · Care (Updates, Activity, Settings). Labels "Updates" and "Connections"; no URL changed. Addresses is its own item (tab of Devices before). People is a tab of Settings (`/people` still works). Top bar: search, `ModeSwitch` (Simple | Expert, same `simple_mode` pref), theme, bell, account; glass background. Sidebar fills the page height; Expert can fold it to a 68 px icon rail (`om_rail` in localStorage) and every user gets the rail from 761 to 1100 px. Phone: bottom bar Home · Devices · Wi-Fi · Map · More; More opens a `BottomSheet`.
- v3 palette (UX3): `GlobalSearch` is gone. The top-bar search button, `/` and Ctrl/⌘ K open `CommandPalette` (Go to: every page and tab; Devices; Actions: add a device, theme, Simple/Expert, share guest Wi-Fi, back up a device, shortcuts). Actions only navigate or toggle; nothing applies a change. Shortcuts in `shortcuts.ts`: `g` then `h d w a m u s`, `[` fold sidebar (Expert), `?` sheet. Single keys never fire while typing in a field (tested). Not yet: Clients and Settings-field results (with L1 catalog), `j k e r` list keys (with tables, UX14), key hints on buttons in Simple.
- Sidebar 248px white. Each item: 30px tile in its section hue (soft), label, optional count. Attention counts are red numbered badges (Devices = needs you, Updates = ready); plain counts stay grey. Active: soft hue background, tile filled with the hue, white icon.
- Top bar on the canvas: search pill (devices, clients, pages), theme toggle, red bell when Needs you > 0, account pill with menu.
- Content max 1400px. Breakpoints: ≤1100 KPI 2 columns, 2:1 rows stack; ≤760 existing phone bottom bar, tables become cards.
- Routes: the app Settings page is `/preferences`; Usage is `/usage`. `/settings` (device picker), `/settings/<id>` (device Settings tab) and `/backups` (device backups) keep their current addresses (D9).

- Workspace (UX14, built 2026-11-24): Expert can pin pages and devices from the quiet "Pin to sidebar" row in the sidebar footer (same style as "Collapse sidebar"; support links sit unboxed under them); pinned links show in a Pinned group, hidden in the icon rail. Home has a folded Customize Home card at the bottom with up/down buttons and Hide (no drag), and the Devices table has a Columns disclosure. All three are stored in `users.ui_prefs`; Simple ignores them and keeps the defaults.

### 7. Page plan

| Page                               | v2                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Home**                           | Greeting + "N things need you". One warm Needs you `GuidedCard` (device art, primary then Open device/Later, dots top right, "Next: ..." with "See both" and "See all N" in its footer; Expert sees the list). Left: Your devices (art, model, clients on wide screens, one status pill, chevron). Right: tiles Online x/y, Wi-Fi clients split by band with the Wi-Fi quality word (`Wi-Fi: Good`/`Fair`/`Poor`, `"Based on coverage and stability"` when partial, Simple single `cause` when fair, and Expert `"Why?"` `WifiQualityDrawer` listing the four parts and time window; poor quality adds one Needs you item `"Wi-Fi quality is poor"` -> `"Make Wi-Fi better"` at `/wifi`, [guided-care](guided-care.md) QS3-QS4), Data today with a real sparkline (hidden until usage data), Updates N ready; Do something as 2x2 icon tiles; Recent activity with a tinted kind icon and bold names. The kept usage chart sits full width under both columns. "More you can do" tiles (2026-12-06): per-feature tone (`.home-feature-<tone>` sets `--ft`/`--ft-ink`) gives a tinted icon chip, soft gradient and tone border; hover lifts 2px with a tone shadow (off under reduced motion); text stays `--text`/`--muted`. Same in Simple and Expert. Narrow-width stacking (2026-12-03): Home hero keeps `min-width: 0`, `1.28` headline line-height, and balanced `<=1100px` columns; `.ui-list-row` (`flex: 1 1 220px` grow), `.ui-kpi-foot`, and `.ui-home-legend` wrap cleanly with `min-width: 0` on text and `flex-shrink: 0` on `.ui-btn`/`.ui-pill`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| **Client MAC** | Admin sees the full MAC for Wi-Fi clients (Map device list and panel, Usage clients and ports, Room presence, Wi-Fi advisor clients, Wi-Fi clients list, ping sweep table, Addresses copy list, Address plan proposals) like LuCI; other roles see the masked hint (`aa:bb:cc:••:••:••`). |
| **Devices**                        | Tabs Devices · Checks. Cards or Table, kept in `?view=` (Cards on phones, Table on wide screens). Chips All · Online · Needs you · Update ready with counts. Cards: one per device with drawing, name, one status pill, address, connected and firmware pill, then the dashed "Got a new router or access point?" card that opens Add device. Table: compact KPIs (Total, Online, Changed outside, Needs you), search, role filter and rows that open the device (F4).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| **Checks**                         | KPI uptime %, history as bar strip per device, table with plain results. Interval moves to Settings.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| **Addresses**                      | KPIs per subnet (used/free bar), "Networks" and "Check my addresses" cards (count + Start checking as the card action; opens conflicts, DHCP check and pool advice one at a time, worst first), plan and reservations as tables; empty states with actions.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| **Device**                         | Header card (large drawing, name, status + role pills, model · last seen, facts row: address, firmware, connected, last backup; Back up now, Run check, ⋯ with Activity, the Wi-Fi warning toggle and Remove). Tabs Overview · Settings · Backups · Firmware (plus Status · Tools (built 2026-11-24) · Software in Expert). Overview: a firmware-ready banner only when the server attention feed says a newer release exists (Review update opens the existing Firmware tab; no new call); Ports with "N of M in use" and LED tiles, wiring edit inside; Connected now (Device, How, Signal, Today; compact rows on a phone); right column Wi-Fi radios (band, channel, width, clients, On/Off from the stored settings), Health (processor, memory and storage from a check, then the check count), What changed with the New pill, the setup card (plus, dark behind `wifi_link_enabled`, the `"This access point has no cable. Link it by Wi-Fi?"` card at AP setup end and the separate `"Link by Wi-Fi"` button / `WifiLinkHealthCard` when `link_health` is `weak` or `down`); the "No Wi-Fi on this device?" action sits in the header menu.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| **Firmware updates**               | Tabs **Firmware updates · Rollouts · Software · Extra packages**. Firmware updates opens with one device card per enrolled device (`DeviceArt`, name, model/address, status pill via `labels.ts` — Latest / Update ready / Earlier version / Not checked); picking a card opens the single-device `FlowShell` (skipped when opened from a single device's Firmware tab). Rollouts: kit `Card` dashboard and status pills via `rolloutStatusLabel`. Software: kit `Card` headers, key/value summary list, desired package set (`TextArea`) and "Software you installed" with Remove (section 10A). Extra packages: third-party sources (`FileInput`) and installs on kit `Card`s. |
| **Wi-Fi**                          | (planned, decision 7c: one "Let OpenManage manage steering" switch installs and sets up usteer on every Wi-Fi device, with a per-device status list and a fail/partial card; decision 7b: Suggestions card also offers usteer values with one-click apply; per-network "Auto-tune" switch, off, with a tuning history list and Undo per step) Tabs **Networks · Clients · Roaming · Channels** (Advanced dissolved, F1/F3; "No snapshot yet" is a small note inside Access points, and other tabs show one muted line with a link). Networks: one **Suggestions card** with a token-built picture, one primary action, a Why? drawer, Not now and "Suggestion 1 of N", merging roaming check, learned roaming, advisor and Wi-Fi best-practice items; one card per SSID (name, security and band chips, Password with a hidden "Current password" row: eye and copy, auto-hide 30 s, admin only, audited; roaming status pill, Details with per-access-point channel and fast-roaming rows; no Show QR on main networks); Access points column (every access point, clients per AP bars, snapshot note); best-practice checks, RADIUS sign-in and the Wi-Fi score under one collapsed **More checks** card. Clients: table (name, AP, band, signal, room, today). Roaming: roaming profile + evidence (learned before/after, by device type); advisor with "Exact radio changes" (admin, advanced; section 10B). Channels: auto channel card with a per-radio table; a radio row shows one muted line per radar channel it saw ("Radar seen 3 times on channel 52, last 2 min ago", "at least" above 100), hidden when none. With the DFS gate open, the same "Allow DFS channels" switch also governs the device Settings channel picker (DFS chips carry a "radar" badge and say about 1 minute; Simple hides them when the switch is off, Expert shows them disabled with the reason), and the apply card counts the radar check down and shows the plain result lines. When a radio's country has no radar rules (`DFS-UNSET`), Simple shows one calm line ("DFS is not available with your country setting. A fix is planned.") and hides the DFS switch, Expert names the fact and disables the DFS chips with the reason; the radio row carries the same plain line (dfs-india IN2). RADIUS sign-in: a card on Networks ("Wi-Fi sign-in: Off · Set up"), steps use Stepper; RADIUS users stay on People. |
| **Guest Wi-Fi**                    | Sidebar page at `/guest-wifi`: one QR card with network picker, Show QR and Send to chat (kit `Modal`), sibling Temporary guest passes card (preview, with an "install hostapd-utils" notice and Open Extra packages button when the add-on is missing, + unified pass list with one empty state); one-line link to Settings > Notifications for destinations. Shared guest network card (E5, built 2026-11-24) sits above the QR card: name, passphrase, device picker, preview per device and band, apply, Remove. Says plainly that guests share the home network. E4's create-guest-network card lands here.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| **Map**                            | Canvas stays; tools in card header (Edit map, legend pills); "Who is where" ListRow card. Click a door in view mode to flip it open or closed and the reach redraws; Expert Walls tab shows the fit, the **Read AP signals** card (WD4b), the loss table and floor slabs ([map-walls-doors](design/map-walls-doors.md)). Card titles/subtitles (including `Time in rooms`), side-panel headers, and placement summaries wrap cleanly without overlap, truncated device/AP lines carry `title` tooltips, and the reach legend clears the zoomed-room breadcrumb.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| **Usage (B1c, B3 dark)**          | Cards for Tracking (Turn off as action), Internet traffic (time range as action, chart), Top devices and Top Wi-Fi devices (tables); range tabs (`Overview · Devices · Clients`), area chart, per-device cards in one even grid (`repeat(auto-fill, minmax(min(340px, 100%), 1fr))`), each with `minmax(0, 1fr)` header wrapping for long device names, single-line ellipsized meta with hover `title`, non-shrinking `StatusPill`, port strip, top clients (kit links to Map), plus the admin-only `Live connections` card at the bottom (B3b, built dark behind `live_connections_enabled`: `"Show now"` button, click-only read with zero polling or DB storage, expandable device rows with top-10 destinations and `Offloaded` pills, and an accounting-off notice when byte counts are disabled). No data: empty state + one Turn-on action. After the first read only sets the baseline, the empty state says “Collecting” and that the first hour appears after the next reading, about a minute away. |
| **People**                         | Table with coloured avatars and role pills; Add user primary.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| **Activity**                       | One unified feed grouped by day with kind icons and filter chips (All, Devices, Backups, Firmware, Wi-Fi, People, Changed outside, URL `?filter=`), plain sentences (F5), check-problem callouts and admin "Keep it" on unreviewed outside changes.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| **Settings** (`/preferences`)      | Tabs General · Appearance · Schedules · Notifications · Integrations · People (F1). Appearance (browser-local `om_theme`, `om_density`, `om_motion`) lets every user choose Light/Dark, Comfortable/Compact density, and Reduce motion; Simple/Expert depth stays in the top bar `ModeSwitch`. General keeps the "Advanced pages" list with one plain sentence ("Pages shown in Expert mode."). Toggles, not Enable/Disable buttons. On a phone (≤760 px) the Notifications destinations table stacks each row into a card (name, service, status, bot commands, menu) so it never scrolls sideways. An alert URL that points at the OpenManage computer (loopback, link-local, unspecified or multicast) is refused when it is saved, with the same rule used at send time; private LAN addresses such as a self-hosted ntfy stay allowed. Planned (ui-redesign 1.4): General gets the OpenManage update line, its own backup and the emergency sheet; Notifications lists chat destinations as alert targets; Integrations gets API tokens. Built: account menu has Two-step login (all users; password, QR + key, code check, recovery codes shown once; off needs password + code) and API tokens (Admin; name, 1 to 365 days, password re-check, token shown once, revoke). People tab shows a "Two-step on" pill; the sign-in form asks for a code only when that user has two-step on. |
| **Login, modals, settings editor** | Tokens + Card/Modal only. Login: centred card, brand mark. First run (N1a): same card as `Setup`, two steps (setup code + administrator, then recovery key shown once). Home top card (UX4): blue gradient card with greeting, two-line verdict, fact line, white primary button and glass tiles for internet, router and access points (name, connected count, status dot; offline dimmed with dashed link); Simple shows one needs-you item at a time with "See all"; no page header on Home; a small "Do something" card holds Add a device. After the first device: Home shows a "Finish setting up" card (backups, alerts, map, guest Wi-Fi; ticks from stored data, can be hidden) until all four are done (UX13).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

### 8. Room for future features

The layout must take every planned feature without a new menu shape. Rule: a feature that acts on **one device** is a device-page tab or card; a feature that acts on **the whole network** is a sidebar section or a tab inside one; a **setting** goes to Settings. The sidebar grows to at most 12 items; past that, new things are tabs.

| Planned feature (plan.md)                                       | Where it goes                                                                                                                            |
| --------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| B1b per-client Wi-Fi bytes, B1c Usage, flows                    | **Usage** section (tabs Overview · Devices · Clients · Flows later); "Today" column in Wi-Fi > Clients and device Overview.              |
| Pillar 7 shared settings, S2 drift Adopt/Revert, fleet profiles | **Settings > General** grows into "Shared settings" with a fleet preview; drift Adopt/Revert stays in the Needs you → Review flow.       |
| Section 9 secret writes (SSID/passphrase change)                | Wi-Fi > Networks SSID card **Settings** button → edit drawer with the encrypted change path.                                             |
| Per-device pages, raw UCI editor, Software page                 | Device page tabs: Settings (L6–L21 Simple guided cards + Advanced `SectionForm`/`SectionList` + Expert raw toggle), Status (L22, Expert), Tools (L23, Expert), **Software** tab next to Firmware. |
| Guest Wi-Fi E4 (guest network)                                  | **Guest Wi-Fi** page: "Create guest network" card (refused on APs until VLANs).                                                          |
| Wi-Fi on-times, Pause now, smart-home network (wifi R10, R11)   | Wi-Fi > Networks card line and drawer; "Pause guest Wi-Fi" on the Guest Wi-Fi page. Placement detail: [ui-redesign](ui-redesign.md) 1.4. |
| Pillar 8 VLANs                                                  | **Connections** sidebar item (tabs **Picture · VLAN plan · Path test** per [ui-redesign](ui-redesign.md) 1.3–1.4; Simple mode renders the 7-step `VlanWizard` in `FlowShell`, Expert opens full diffs/V6 access ports/V7 SSID move; `HoracoSwitchRecipe` warns untested hardware and gates Save on Path test); device Overview gets **Ports** card. |
| Pillar 9 Mobile UI                                              | Built on this system: bottom bar = Home, Devices, Wi-Fi, Firmware, More; tables already become cards.                                    |
| Pillar 10 RADIUS                                                | Wi-Fi > Networks "Wi-Fi sign-in" card; users on People (tab Wi-Fi users).                                                                |
| IPAM I5 role suggestions                                        | Devices > Addresses, inline suggestion pills.                                                                                            |
| IPAM stale live data (P2)                                        | Addresses > Overview: info callout "Showing the last check from <time>" while newest poll is older than 30 min.                         |
| Idea pool: port forwarding, VPN (WireGuard only), dual WAN      | **Network** section tabs (router-only).                                                                                                  |
| Idea pool: USB storage, extend Wi-Fi (mesh/repeater)            | Device page cards ("Storage") / Wi-Fi > Networks per-AP "Add repeater".                                                                  |
| B3 live connections & traffic monitor (**live**)                | **Usage** last section `Live connections` card (`LiveConnectionsCard.tsx`, Admin only, `"Show now"`, zero storage or polling; dark behind `live_connections_enabled` / `liveFlowsUnlocked`). |
| Held plans: Connections C1–C9/C3p (N3 Expert probe & conflict table built), AP-only AO0–AO7, IPAM v2     | **Connections > Picture** (4 plain words, 1 ask card; Expert adds `"Check connections"` probe, per-device results, and `Connection conflicts` table); AP-only keeps greyed router items + Home calm card; **Addresses** P1 1-card queue, Simple hides advanced under More (P6), Home A1/B2 cards, row `"Wake"` (B4), Expert `B3` options & `A4` 90d history (waits on P9 main-router / AX23 / lab gates, [roadmap](roadmap.md#3-planned-not-built)). |
| Alerts, chat bots, integrations                                 | Settings > Notifications / Integrations.                                                                                                 |

### 9. Rules for implementers

- Read this file before each slice; take token values from section 3 and `web/src/theme.css`.
- Tokens only; add a token here first if one is missing. No new dependencies except the font (U2). No chart library.
- Dead CSS: `node scripts/ui-dead-css.mjs` lists class selectors in `styles.css`, `theme.css`, `settings.css`, `parts.css` and `motion.css` that no `web/src/**/*.{ts,tsx}` string mentions; template-literal and concatenation prefixes count as used. Remove only listed classes confirmed unused; keep a documented helper (`scripts/ui-dead-css.allow` lists the motion kit `m-press`, `m-lift`, `m-shimmer`).
- Password fields: `TextInput type="password"` always carries the show/hide eye (`ui-pw-toggle`, 32 px, aria-pressed); no raw `<input type="password">`. Login verifies `/api/auth/me` after sign-in and names a dropped cookie (`loginCheck.ts`).
- Dialog layers: tokens `--z-modal` 50, `--z-sheet` 60 (wizards, sheets), `--z-confirm` 65 (`Modal confirm`: password prompt, ConfirmDialog; always above any open dialog), toasts 70. Test: `confirmLayer.test.ts`.
- CSS layering: `styles.css` is the base, `theme.css` loads after it as the visual layer. 48 selectors appear in both (`node scripts/ui-css-dupes.mjs`): 3 SAFE (merged), 45 RISK (kept on purpose, mostly base element and shell rules whose earlier copy sets layout the later one does not repeat). Do not merge a kept duplicate without a zero-diff pixel and computed-style run.
- Accessibility: run axe (WCAG 2.2 AA) on the layout-guard routes, both themes at 390 and 1440, Simple and Expert, before a CSS or kit change. Serious and critical findings are fixed in the kit or the page, never silenced.
- One primary button per view; buttons name the action. Say "device", never "router" in generic text.
- Every card gets an icon; every empty state gets a next step.

### 10. W10 screens: package removal and radio plan (placement decided 2026-11-15)

Design for review slice W10 (code review, decision D3). Both routes are built; only the screens are missing. One Sonnet PR builds both with kit components only. Rules: section 8 placement rule, D4 (one way to change Wi-Fi in simple mode), plain words, one primary button per view.

#### A. Remove a package you installed (`/api/devices/{id}/package-removals`)

**Where:** Firmware updates > **Software** tab (`/firmware/software`, `DeviceFirmware view="advanced"`), for the device in the picker. New card directly under the facts grid, above the package lists. Not on the device page Firmware tab and not in simple mode: Software is already an advanced page (`advancedPages` in `nav.ts`), and removal is an expert, no-undo action. When the device page gets its own Software tab (section 8), the card moves there unchanged.

**Card** (icon `PackageMinus`, orange, like the other firmware cards):

- Title "Software you installed". Subtitle "Packages added after the firmware. You can remove them one at a time. Packages that came with the firmware are never offered."
- One `ListRow` per name in `user_installed` from the inventory (not the stock diff, which may list dependencies): name, version in `code`, secondary small button **Remove** (admins only).
- Empty: "Nothing to remove. Everything on this device came with the firmware."
- Operators: rows without buttons, plus one muted line "An administrator can remove packages."
- While a removal runs on this device, every Remove button is disabled and the running row shows `StatusPill` "Removing…".
- `Disclosure` "Recent removals" under the rows, only when `GET` returns any: `DataTable` Package · Result (`StatusPill`: Removed green, Failed red, Running blue) · When (relative time) · Detail.

**Remove dialog** (`Modal`, one guided card, title "Remove {package} from {device}?"):

1. Warning `Callout` (tone warn): "This removes **{package}** from **{device}** now. Its removal script runs as root on the device. There is no undo: to get it back, install it again from Extra packages. Settings it added may stay on the device."
2. Info line (muted): "If another package still needs it, nothing is removed and we tell you which one."
3. `Field` "Type the package name to confirm" + `TextInput` (exact, case-sensitive) -> `confirm_package_name`.
4. `Field` "Type the device name to confirm" + `TextInput` -> `confirm_name`.
5. `Checkbox` "I understand its removal script runs as root on {device}." -> `acknowledge_scripts`.
6. Buttons: Cancel (ghost) · **Remove package** (danger primary), disabled until both names match exactly and the box is ticked.

- On press: `askAdminPassword("Removing {package} runs its removal script as root on {device}.")`, then `POST` with `package_name` (the row), the typed names, `apply_now: true`, `acknowledge_scripts`, `admin_password`.
- After start the same modal shows a `Stepper`: Checking the device -> Removing -> Checking the result (map `step`: empty/other = 1, `removing …` = 2, `verifying the result` = 3). Poll `GET` every 2 s while `status` is `running`. Closing the modal does not stop the job; the card keeps polling.
- Done: success `Callout` "{package} is gone from {device}." Reload the inventory so the row disappears. Button **Close**.
- Failed: error `Callout` with `detail`, then each failed check as "{name}: {detail}" in plain words. Button **Close**.
- Server refusals (409/400, e.g. protected package, busy device, wrong password) show as an error `Callout` inside the dialog; typed fields stay filled.

#### B. Exact radio changes (`GET /api/wifi/advisor/radio-plan`)

**Where:** Wi-Fi > **Roaming** tab, inside the "Roaming advisor" section, below the suggestion list. Admins only (route is admin-only) and hidden in simple mode (D4: simple mode keeps "Make my Wi-Fi better" and Auto channel only). It is a **read-only preview**: no apply button of its own. Applying stays in "Make my Wi-Fi better", which already includes this plan with backup and undo, so there is still one way to change radios.

**Layout:** `Disclosure` titled "Exact radio changes", summary "Which channels and power levels Make my Wi-Fi better would change. Nothing changes here."

- Loads on first open, not with the page. `RefreshButton` in the header. Muted line "Built from the last saved settings, {relative generated_at}."
- One block per batch: device name + role pill (Access point / Router), then `DataTable` Setting (`label`) · Now (`old_value`) · Suggested (`new_value`). Phone: rows become cards (kit default).
- `skipped`: info `Callout` "Not changed" with one line each: "{device_name}: {item}. {reason}".
- `physical`: `Callout` "Needs a hand, not a setting" with each title (e.g. move or add an access point).
- `notes`: muted lines at the bottom.
- Empty (no batches, nothing skipped): `EmptyState` "No channel or power changes needed." Next step: "Check again after a few days of use."
- Error: error `Callout` "Could not build the radio plan. Try again." with retry.
- Footer: one line "To make these changes with a backup and undo, use Make my Wi-Fi better." + secondary button **Open Make my Wi-Fi better** that scrolls to and focuses the `OptimizePanel` card.

#### Done when

Both routes have a caller in `web/src` (route/caller test from A1 passes); demo mode has mocks for `GET`/`POST package-removals` (radio plan mock exists); the click audit reaches both screens; screenshots 1440 and 390, light and dark; `ui-control-gate.sh` passes; element checklist in the PR.

### Build history

Slices U0-U13 are all built and merged (2026-11-09 to 2026-11-10); the later review slices are in reviews.md. One slice was one PR with before/after screenshots at 1440 and 390 px in demo mode and no feature removed.

| #   | Slice                                                                                 |
| --- | ------------------------------------------------------------------------------------- |
| U0  | Demo data fix (F10): every page renders with `VITE_DEMO=1`                            |
| U1  | Tokenize colours (hex only in token blocks)                                           |
| U2  | Light palette, font and theme toggle                                                  |
| U3  | UI kit (components above) incl. Toggle, DevicePicker, relative-time helper            |
| U4  | Shell: coloured sidebar, groups, Usage and Settings entries, top bar, PageHeader      |
| U5  | Settings page at `/preferences` (F1)                                                  |
| U6  | Home                                                                                  |
| U7  | Devices section: list, Checks, Addresses; `/settings` and `/backups` use DevicePicker |
| U8  | Device page                                                                           |
| U9  | Firmware updates restyle (flash confirm unchanged)                                    |
| U10 | Wi-Fi rework: Networks, Clients, merged Suggestions, Advanced dissolved               |
| U11 | Activity sentences and feed, People                                                   |
| U12 | Map, settings editor, modals, login                                                   |
| U13 | Cleanup, phone and dark pass                                                          |

Remaining: a real-device UI check (desktop and phone) and a public `COMMERCIAL.md` for the sidebar link. Backend L3 section ops (`add_section`, `delete_section`, `reorder` by real ID, 64/16 limits) add zero UI controls; Phase 2 shell (`L6–L8`) will expose Add/Delete/Reorder UI.

### Mobile

- Same app, phone-first: bottom navigation, card rows instead of wide tables, 44 px touch targets, one-handed primary actions.
- Round 9 U4 (2026-11-24): every route in `scripts/ui-mockup-map.json` was walked at 390 in dark, Simple and Expert. Axe reports no serious or critical finding; the layout-guard baseline fell from 361 to 230 findings. The two axe fixes were the dark contrast of the Software "unsaved changes" line and the topology node's accessible name. NB4 (2026-11-25, finished 2026-12-02) fixes the remaining 20 phone 44 px small-target findings (`Toggle` `.ui-switch > button` cascade in `ui.css`, `input` phone min-height in `theme.css`, `.port-note` phone target in `styles.css`, plus sort/zoom/tool buttons, `.ui-card-link`, `.settings-moved a`, `.device-back`, `<summary>`), wraps `.section-head`/`.tools`/`.table-meta` and fixes `.settings-field` `minmax(0, 1fr)` width plus `.home-hero h2` spacing and AA semantic token contrast on auth/tables/status; `scripts/ui-layout-guard.mjs --update-baseline` reduces `scripts/ui-layout-baseline.txt` from 96 to 76 (0 small-target findings; remaining 76 are intentional `Home`/device-name `h1` exceptions) with side-by-side renders in `designs/ui-v3/nb4-leftovers/`. Real-device check (L9) remains pending.
- Compact device page; the firmware flow reads as one step at a time on a phone.
- Installable PWA (built): `web/public/manifest.webmanifest` (`display: standalone`, `start_url: "/"`, 192/512 icons) and `web/public/sw.js` (registered in production non-demo builds via `web/src/pwa/registerSw.ts`). It caches only hashed `/assets/*` and static public shell files (icons, manifest, `/offline.html`); it never caches `/api/*`, non-GET or cross-origin requests, `Authorization` requests, `Set-Cookie`/`no-store`/`private`/non-200/opaque responses, or HTML after login. Navigations stay network-first and fall back offline to `/offline.html`; updates use a versioned cache with `skipWaiting`/`clients.claim`, drop older cache buckets, and serve `/sw.js` with `Cache-Control: no-cache`. Native app not planned (would be a second codebase).
- No new backend, service or dependency. Test on a real phone on the LAN, over HTTPS where enabled.
- Only after VLANs (pillar 8); RADIUS follows.

### 11. Planned changes (review before build, 2026-11-15)

Nishant reviews these after the other UI work is built. Do not implement yet.

1. **Addresses** (IPAM) gets its own top-level page. It covers the whole network, not one device, so it is no longer a device-page tab. (Built: `/addresses` is its own sidebar page and route.)
2. **People** moves into Settings as a tab (with the phone UI work). Replaces the older People note. (Built 2026-11-21: People is a Settings tab at `/preferences?tab=people`; `/people` redirects there.)
3. **Guest Wi-Fi QR sending** moves into the Guest Wi-Fi page, likely as a tab. (Built: the Guest Wi-Fi page shows the QR and opens the share-to-chat flow.)
4. **Map bug:** selecting a room draws a very thick black oval. Change to a subtle selection style. (Built 2026-11-21: a 2 px accent outline, a faint accent fill and an accent name chip; no oval.)
5. **Map: Wi-Fi coverage from wall types (built 2026-11-19; UX10b/UX10c; M4 shared-wall sync 2026-11-26).** The range estimate uses the walls on the floor plan. The user marks each room side with a material (open, glass, drywall, wood, brick, concrete; drywall is the default, a shared edge keeps the stronger of the two rooms). Editing either touching room's side updates both rooms in one save/undo step and labels shared sides `"<Side>: shared with <Room>"` (showing `"Sides differ, fixed on next edit"` when an existing plan disagrees). Each material has a typical attenuation, and the estimate uses it. The user enters these wall types on the map (Inspector or Walls tab); they are user-layer data, stored per [device-data section 8](device-data.md#8-user-entered-data-and-merge-rules) (`floor_plan` JSON). Estimates are a guide, not a measurement; the page says so. The coverage/reach estimate is computed server-side by a backend module reading from the store (never in the UI); the UI only draws the result it receives.
6. **Map: coverage drawn as radial arcs and heat (built 2026-11-19; slice UX10d).** Nishant prefers coverage as fading arcs that move outward from each AP plus a background colour heat, with a strength indication (legend in words, dBm readout on hover), not the current fixed glow circle (gone). Each arc shows one signal band (strong, good, weak), so the reach reads at a glance. The arcs use the wall-type estimate (item 5); both themes were checked at 1440 and 390 px, and the pulse stops with reduced motion or more than eight access points.
7. **Map backend items.** Floors (built 2026-11-21): a `floors` list in the `floor_plan` JSON document (no migration; an old plan reads as one Ground floor) and an optional `floor` id on rooms, placements and doors, shown as tabs. The no-overlap check runs per floor and the reach estimate stays on the active floor unless "Show reach from other floors" is on (online access points on the floor above and below then also light this floor, through the slab loss). Doors (M5, built 2026-11-26; open/closed and material WD1-WD2, built 2026-12-02): optional `doors` list placed/moved along walls with the **Door** tool (Delete removes). A door has a `material` (wood, heavy wood, glass, metal or fire door, none) and a `state` (open or closed; a new door is wood + open; old `kind` plans still read). Inspector shows "What is it made of?", "Right now" (Open / Closed) and width. In view mode a click on a door flips it open or closed, saves, and the reach redraws. An open door is a 0 dB doorway. Free walls (WD5): the **Wall** tool (`W`) draws a wall that is not a room edge (Inspector picks material, drag moves, Delete removes). Walls list adds tinted glass and metal. Between floors (WD6): per-floor slab (concrete or wood) in Walls > Expert, and a "Show reach from other floors" switch lights this floor from APs above and below. WD3: reach loss is fitted to room readings (Walls > Expert shows the fit and the loss table; legend says "Checked against N readings" or "Using typical values"). Design: [map-walls-doors](design/map-walls-doors.md); mockup `docs/mockups/ui-v3/html/map-walls.html`. L-shaped joined rooms (M6, built 2026-11-26; toolbar button **L-shaped room** (`addLRoom`, `lShapeParts` in geometry.ts) adds two joined parts in one click, built 2026-12-06; no data change, same `group` field): touching rooms on one floor can share a `group` id (validated connected; Inspector `"Join into one room"` / `"Split"`, Shift+click picks neighbour), drawing one union outline/tint/label/summed area/reach band chip with open zero-loss joins and acting as one room for calibration, coverage and client presence. Per-room colour saved on the server remains planned.
8. **UX6/UX7 mockup follow-ups (built 2026-11-19 without these; each needs backend data or new routes, ask before building).** Device page (2026-11-21 P1): the firmware-ready banner and Wi-Fi radios card are built (banner from the server attention feed, radios from stored settings). Status and Tools tabs built 2026-11-24 (Expert; Status reads the stored snapshot and Logs is Admin by default, Tools has ping/traceroute/name lookup and Find this device when a light path is stored). Still out: the Software tab; Health numbers need a stored-health read route (they show after a check in the same tab); the radios' Clear/Busy air pill needs stored channel scans; uptime is not stored, so the header shows the last-seen time. Wi-Fi page: Show QR on main networks (the passphrase is never stored); Air around you channel-crowding bar chart; connected count per network (clients carry no SSID); saturated page-header icon tile (shared header).
9. **Map reach mockup follow-ups (UX10d, built 2026-11-21; legend is a floating pill over the canvas; M1–M3 built 2026-11-25; M4–M6 built 2026-11-26).** Floor tabs in the page header, with add, rename and remove (admin; the URL keeps the floor); the reach estimate stays on the active floor unless "Show reach from other floors" is on (WD6). Reach renders as three disjoint iso-band zones (Strong green, Good amber, Weak red-orange with diagonal hatch; CVD-safe in both themes) with thin low-contrast travelling arcs underneath, neutral room fills when Wi-Fi reach is active, per-room bold band chips (worst of centre and corners across all parts of a room/group, hidden on small/crowded rooms), and plain-word legend swatches ("great for video and games", "fine for browsing and calls", "may drop or be slow"; dBm in hover tooltip only). Band names "Strong, Good, Weak" (the JSON key `usable` stays). The Walls tab adds an admin-only "All walls" bulk card (Outside / Inside / All, confirm count dialog, one save + undo toast; open internal joins excluded) and "New rooms start as" (`default_wall` in `floor_plan` JSON), plus synced shared walls and open-join indicators. The Map editor includes the Door tool (`D` key, drag along wall, Delete) and the Wall tool (`W` key, drag a line) and `"Join into one room"` / `"Split"` for L-shaped rooms. Tracking settings popover aligns `start` and flips cleanly inside the viewport/card. The mockup's icon tool rail and "Weak Wi-Fi in the corner" suggestion card still need new backend data.
10. **Wi-Fi: "Air around you" channel chart.** Shows how busy each channel is on the Networks tab. Needs stored channel scans; today the card only links to Channels. (needs stored channel scans)
11. **Nov-20 feature cards (one guided card at a time; plain words; zero unopted disconnects, existing SSIDs/passwords & RADIUS untouched, DFS refused, WireGuard-only VPN, no GPL/CDN):** Mesh SAE (`OB6`/`OB6a` `MeshWpadCard`, swap-first, 5-min rollback), NSS/flow offload (`NO0–NO4` Wired + Wi-Fi ticks, SQM conflict lock), WPA3/OWE (`L14` fail closed on unknown `wpad` + `hostapd` BSS check), Watchcat (`L19` Expert Services, off default, 3/24 h cap), HTTPS cert (`L11` Expert Access, L5 key, SSH untouched), 802.11k + `nrsyncd` (`#757` built; `#786` AX23 single-AP `nrsyncd` v1.0.5 verified, omit `bss_transition=0` on `wpad-basic`), and IGMP snooping (`L13` Expert bridge + multicast Home `GuidedCard` only). Full spec: [settings-full](settings-full.md#9-nov-20-feature-slices).

### 12. One-button setup screens (planned, not built)

Design: one-button-setup. One guided card at a time, recommended answer pre-filled, plain words.

0. **Prepare a new device (OB0b, built):** link under the Home empty state ("Brand-new device out of the box? Prepare it first"). Three steps in a `FlowShell`: kind and address (filled from the address plan), run it (tabs "Command" and "In the device web page" with copy blocks, numbered sub-steps, a warning when this PC must leave a 192.168.1.x home network, and "Prepared it but changed your mind?" with the undo line), then Check (names the step that failed). Ends in the add-device form with the address filled in.

1. **Set up this access point (built; lab-proven 2026-11-21):** a card on the device overview. Questions (country, name, Wi-Fi name; the router address only when none is known), then the plan with ticks and reasons, then "Apply N changes" behind one tick ("the Wi-Fi restarts and devices reconnect"). A third step follows the run stage by stage (device and radios, Wi-Fi networks, network address, check) and shows the generated Wi-Fi password once in the shown-once card; Done stays off until "I saved it" is ticked. Closing the window does not stop the run. An unticked password item leaves that network untouched. Planned: end of the add-AP wizard and a button on the device page.
2. **Next AP (built; lab proof pending):** same card; when other access points are stored, only the device name is asked and the network is copied; applying writes this device only and never touches the other access points. Planned: a second card offers fast roaming for the earlier AP.
3. **Set up this router (O1, OB3 — built dark behind `routerSetupUnlocked`):** entry from Home guided card and Devices page (`"Set up this router"`, admin-only, gated on `network.globals.packet_steering` in `/api/config-schema`, `?ob3-router` demo preview). Seven `FlowShell` cards in `web/src/components/setup/`: Prepare (role, read-only IPAM address, server SSH/LuCI copy block and connectivity check), Probe result (found at planned address, DHCP off, SSH on, WAN check, verified-backup check for replace), Internet type (Automatic / PPPoE sealed login / Fixed), LAN & Wi-Fi (Wi-Fi shown only when radios exist; advanced pool/timezone/SQM opt-in behind `"More choices"`), Preview (one-sentence Simple group summaries, `"More choices"` item ticks, `"Details"` UCI diff, replace refused without verified backup + exact typed device name), Apply (resumable from `setup-runs`, shown-once device/Wi-Fi passwords with `"I saved it"`), and Result (explicit `"Internet not up yet"` state with `"Check the login"` and `"Put the old settings back"`, never a false `"All good"`).
4. **Smooth internet (SQM) card (OB4 UI behind `sqmUnlocked`, open 2026-12-03):** admin-only router card on Home, Devices, and the router Overview once WAN is up (`SqmOfferCard.tsx`, `?ob4-sqm` demo preview). Design 7.1 plain copy (`Turn on`, `Not now` remembered via `/sqm/not-now`, `What does this do?`), then `FlowShell` with the metered-line check first (`"one capped run, no schedule"`), ~30 s speed-test `<progress>`, plan preview (packages needed before the click, ticked flow-offload trade-off, restart notice, disconnect opt-in), and before/after lag grade (`A` to `F`); `SQM`, `cake`, percentages, and numbers live under `Details` only.
4a. **AP-to-AP speed test card (live; gate `apSpeedUnlocked` open):** `ApSpeedCard.tsx` on the device page, admin-only. Pick the other device, tick "link busy ~20 s", `Run speed test`. First time: per-device "Install the test tool" with typed device name. Simple shows grade and down/up; Expert adds resent packets and per-pair history. Design: [ap-speed-test](design/ap-speed-test.md); mockup `ap-speed.html` (`?view=form|result|install`).
5. **Tuner card (OB5 UI, behind `sqmUnlocked`, open 2026-12-03):** `SqmTunerCard.tsx` on the router's Device > Settings > Smart queue page (`?page=sqm`) and on Home when a `raise` or `lower` suggestion exists. Ask mode default, Auto off by default with disconnect opt-in, scheduled idle off-peak tests, editable limits clamped to 50–95% of best measured speed, `"never while busy"` notice, `"Check now"`, `"Undo"`, and raw `SQM`/`cake`/`kbps`/`tc` terms under `"Details"` only; gate read from `/api/config-schema` (demo `?ob5-tuner`).
6. **Link by Wi-Fi (O4 UI built dark behind `wifi_link_enabled`; `?ob6-link` in demo):** per AP with no cable; button on the AP device page and `"This access point has no cable. Link it by Wi-Fi?"` card at AP setup completion (cable always suggested first). The opt-in checkbox says the wired LAN pauses about 30 s per AP (STP rebuild) and the channel change reconnects clients; a failed link restores the old channel, radio state and mesh key. Signal check (5 GHz, 2.4 GHz fallback, refusal when too weak), plan preview (shared channel, sealed key, STP under Details, disconnect tick), `"Unplug the cable now"` 5-minute countdown + `"Checking the new link"` -> Keep or restored wired setup, and link-health card when weak or down. Pre-check lines include the Wi-Fi package check (`MeshWpadCard`, full `wpad-mesh-*` needed; OpenManage picks the build itself - majority SSL library, tie to openssl > wolfssl > mbedtls - and never asks Simple users to choose; Expert keeps per-node "Change to" links; Simple mode shows `AutoWpadSwap`: one "Update now" button, Wi-Fi-restart note, no names or typed confirmation; Add AP step 3 shows `WpadAtAdd` (installs the full `wpad-mesh-openssl` or informs when space is low); [handoff](handoffs/auto-package-swap.md)) and a plain "Encrypted with WPA3 (SAE), one shared key" line; no key field. Attention card "Open or unknown mesh" when found (one-button-setup 8.4).
6a. **Mesh choice in Add access point (MJ2 built dark; MJ3 built dark):** optional step after "Where it is plugged in" (`AddWizardMeshStep.tsx` inside `AddApWizard.tsx`, hidden when `GET /api/network/mesh-groups` returns 404, for routers, or when no other AP exists): No / Join [group] / Start new via `RadioChoiceGroup`, Cable (default) or Wi-Fi ("Cable now, Wi-Fi later" when cabled, "use a cable if you can"), partner AP with room names, plan sentence per hand-off step (`802.11s`/`SAE`/`channel` under `Details`; Expert `More choices` shows preview routes; `wpad` mismatch blocks commit), and server-resumable Done hand-off opening `SetupPreview`, `RoamingProfile`, or `LinkByWifiCard` in the same `FlowShell`. Group list (`MeshGroupsCard.tsx` in Wi-Fi > Networks: wired `Cable` / `Wi-Fi · N hop` badges, plain link health with `802.11s`/`SAE`/`dBm` under `Details` or Expert, Expert-only `Leave this mesh` list removal with kit confirm, admin `Delete group` for saved groups in both modes, kit confirm, list row only; pending members turn ready when a refresh or mesh apply reads a mesh peer, wired members when a wired uplink is read) and Home `"Finish setting up [name]"` guided card (`MeshPendingHomeCard.tsx`, `pending` members) hidden while `GET /api/network/mesh-groups` returns 404 (MJ3). one-button-setup 12.
7. **Faster routing card (NO2, planned, offload):** on the router Overview (wired) and on each AP (Wi-Fi radios); two ticks, "Wired routing" and "Wi-Fi"; plain recommendation with reason ("Your device can route in hardware. Turn on?"), trade-off list before Apply, "Nothing to speed up here" when no engine. Expert: same in Settings > Services with the engine names and flags under Details.

### 13. Full device settings screens (L0–L2 + UX9 built; L3–L24 designed)

L0d/L0e/L1/L2 (built): Settings read from store (`read_at`, `read_source`); apply waits 5-15 s for reload verify + `apply_health` (incl. `hostapd` BSS check) before confirm; DFS built dark behind `dfsUnlocked` (one admin switch, channel picker with a radar badge, 1 min countdown, DFS-aware apply window; ext-dfs); India DFS IN1-IN3 built dark (no-radar-rules line in Simple/Expert, 202 apply with a detached finish; dfs-india); zones by name; secrets hidden; background-safe apply.

Design: [settings-full](settings-full.md#4-ux) & [L3–L24 specs](settings-full.md#7-slices). Device page tabs **Settings**, plus **Status** (L22) and **Tools** (L23) in Expert.

1. **Simple:** plain cards only (Name and time, Internet, Local network, This device's address, Wi-Fi, Open a port, Access), one open at a time, zero UCI jargon. Existing SSID/password & RADIUS stay untouched; zero unopted client drops.
2. **Advanced:** left list (`System · Network · Services · Expert`), one search box (matches plain label or UCI key), generic `SectionForm` and `SectionList` driven by `/api/config-schema`.
3. **One basket:** edits across sub-pages collect in a bottom bar; plain review + reconnect ack; live step list; Undo forwards ack when disruptive (mgmt moves & L5 secrets replace-only).
4. **Expert > All settings (L9) & L20 files:** raw tree + cron/`rc.local`/`firewall.user` (`#` banned in cron commands), Admin + Expert only, typed name + password recheck.
5. **Find this device (L23):** header `⋯` menu (both modes) + Tools; 30 s timer LED blink with Stop. Built 2026-11-24 in Tools only, and shown only when a LED path is already in the store. **Status light** on/off in Settings > Lights (L19).
6. **Optional safety/security cards (hold until lab):** L14 security picker (`psk2`/`sae-mixed`/`sae`/`owe` built; rest L14 fails closed on unknown `wpad` + omits `bss_transition=0` on `wpad-basic`); L11 "Trusted certificate" **built** (`TrustedCertCard` in Expert `Settings > System`: Own + ACME, 60 s restore timer, TLS probe before HTTPS-only, 14-day expiry alert); L19 watchcat **built** ("Restart if the internet is gone" in Expert System settings, off by default, 3-reboot/24 h cap, lab-verified pending); L13 IGMP snooping **built** (off by default in Expert `Settings > Interfaces`, querier + mDNS ack, conditional IPTV recommendation only). Design: [settings-full](settings-full.md) 5.8–5.10, 7; guest-wifi.
7. **Block this device (L18):** client row menu item; basket shows `"Block <name> from internet"`; Undo removes tagged rule / AP deny entry.

## Working on the UI

The process for any future UI slice. Do not start a slice without Nishant assigning it.

### Live data rule

Pages reload when `state_version` moves (`ReloadOnStateChange`), not on their own 30 s timers. Only a running job polls (2-4 s). Dashboard and Software sources follow this since store review R30; Map, access-point poll status and ports keep a timer for values the version does not carry.

### Read first

1. The Design system above: decisions, flow audit (F1-F11), tokens, components, page plan, future-feature homes.
2. The running demo (`VITE_DEMO=1 npm run dev`) and the screenshots in project files `designs/ui-v2/*.png` (2x).
3. Repo rules: AGENTS.md and plan.md.

### UI build standard (was S0)

Source: Nishant's "UI Development Rules for Large, Complex Applications" (2026-11-13). Every UI change must meet these in the files it touches. Slice ids (S1, S5.4 and so on) name items in the UI review (bodies in git, see its Status line). Do not add new third-party UI or icon packages without his approval.

**Design system (rule 1)**

- No new hex colours, px font sizes or z-index numbers in touched code. Use tokens from `theme.css` (for example `styles.css` has literals today: `grep -nE "#[0-9a-f]{6}" web/src/styles.css` lists them for a later token slice, S12.4).
- Reuse `components/ui` (kit `Button`, `Callout`, `DataTable`, `Field`, `ConfirmDialog`) before writing new markup.
- Use the 8 pt spacing scale. No negative margins, no fixed heights on text, no `position:absolute` outside overlays, badges and tooltips.
- Mobile first with `rem`, `%`, `dvh`. Reusable widgets (KPI tiles, cards, tables) use container queries, not only the viewport (feeds S1).

**Component size and structure (rule 2)**

- Keep each component under 150-200 lines. Many files here pack several statements per line, so also treat a file over ~12 KB as over the limit (`wc -c`). Files over that today and to split when touched: `NetworkPlan.tsx` 526, `FloorPlan.tsx` 374, `Usage.tsx` 266, `DeviceSettings.tsx` 244, `FirmwareRollouts.tsx` 246, `NetworkTopologyGraph.tsx` 254, `NetworkTopology.tsx` 274, `Ipam.tsx` 181 (near limit), `DevicePage.tsx` 150 (ok).
- Split presentational views from containers and hooks (API calls live in hooks such as `useDeviceRoute` pattern).
- Co-locate by feature only for new code. Do not move existing files in a UI slice.
- Props typed explicitly. No `any`. No spreading unvalidated `...rest` onto DOM nodes (check `kit.tsx` `Button` and `Field`).

**State (rule 3)**

- Replace overlapping booleans with a discriminated union in touched flows. Examples: `ActivityWindow` (`open`, `failed`, `running`), `DeviceSettings` apply/confirm flow, `WifiPassphraseCard`, `IpamPoolSuggest` (`busy`, `needsAck`, `record`). Use `IDLE | LOADING | SUCCESS | ERROR`.
- Server data stays in components or hooks, not a global store. (The app has no global store today; keep it that way.)
- Shareable UI state goes in the URL. Already done for Addresses (`?tab=`), Settings (`?tab=`) and Wi-Fi (`/wifi?tab=`). Add to device tabs (already in path), Usage range (`?range=24h`), Activity filter (`?kind=`), Checks range, Map room focus.

**Four UI states on every data view (rule 4)**

- Loading: layout-matched skeleton, not a spinner. Add `Skeleton` to `ui/kit.tsx` (new file-level primitive, no dependency) and use it on Home KPIs, device table, Wi-Fi roaming check, Usage chart.
- Empty: message plus one primary CTA. Covered by S8.3, S11.2, S7.4; check every `DataTable` `empty` prop.
- Error: human message plus a Retry button, inside an error boundary per widget. New `WidgetBoundary` (class component with `componentDidCatch`) in `components/ui/`; wrap each card in `Home`, `DevicePage` sections, `WifiPage` sections, `Usage`, `FloorPlan`. Today one thrown error blanks the whole page. Check: `grep -rn ErrorBoundary web/src` returns nothing.
- Populated: `line-clamp`/ellipsis on long names (device names, SSIDs, client names), avatar fallback when there is no initial, paginate or virtualise lists over 100 rows (Activity, Addresses, Clients, Checks history).
- Optimistic feedback on every mutation: disable and show `busy` on the button (kit `Button` already has `busy`; the raw buttons in S12.1 do not).
- Destructive actions: in-app confirm only (S3).

**Accessibility (rule 5)**

- No `onClick` on `div`/`span`. Known: `kit.tsx:144` (`tr` with `role="link"`, keyboard handled, acceptable for now; prefer a real link in the first cell), `Ipam.tsx:128` and `:133` (fix in S2.4). Run `grep -rn "<div[^>]*onClick\|<span[^>]*onClick" web/src` before each PR.
- Contrast: 4.5:1 text, 3:1 large text and interactive borders. Borders on inputs and chips must pass 3:1 (check `--line` against `--surface` in `theme.css`; add to S2).
- `:focus-visible` on every interactive element. Check `theme.css` for `:focus-visible` coverage on `.ui-chip`, `.ui-tabs button`, `.ui-table-wrap tr`.
- Modals and drawers trap focus and restore it (`ui/dialog.ts` does this; use it for `ConfirmDialog`, `GlobalSearch` and the mobile "More" sheet, S1.2).
- `aria-label` on every icon-only button. Check `grep -rn "<button[^>]*>\s*<[A-Z][a-zA-Z]* size" web/src` for icon-only buttons without `aria-label`; fix in the slice that touches the file.

**Workflow (rule 6)**

- Spec before code for any new view or multi-component feature: write a short component tree, state union and edge-case list in the PR body. S5.1 (Networks tab), S6.2 (header), S11.5 (Activity) need this.
- No new dependencies. Use lucide-react and existing utilities only.
- Before each PR: `cd web && npx tsc -b` (type check), `npm run build`, lint if configured (none today: say so in the PR), no unused imports, no `console.log`, no `TODO` left in touched lines. Use `grep -rn "console.log\|TODO" web/src` to confirm.
- Component tests: the web app has no test runner today. Add one only with Nishant's approval (it is a new dependency). Until then the PR states that the check is manual, with before/after screenshots.

**Done when (whole standard)**

- Each touched file meets rules 1-6 above, or the PR lists the exception with a reason.
- The grep checks in this section return nothing new.

### UI change how-to (was S0-HOWTO)

Use this for every UI change. Do the steps in order. If a step says STOP, stop and report.

#### Per-PR checklist (copy into the PR body)

1. `git fetch origin && git checkout -b <branch> origin/main`. Branch name is the function, no "claude" (for example `fix/ui-contrast-keyboard`).
2. Open only the files named in the slice. Do not refactor other files.
3. Make the change in the smallest form that meets done-when.
4. Run: `cd web && npm ci && npx tsc -b && npm run build`. STOP if either fails and fix it first.
5. Run the grep checks listed in the slice and in the build standard above. Each must return what the slice says.
6. Run `VITE_DEMO=1 npm run dev` in `web/`. Take before and after screenshots at 1440x900 and 390x844 (deviceScaleFactor 2). Attach them to the PR.
7. Update the plan.md 6b line for this slice (add `✓ S<n>` text).
8. PR body: summary, slice id, done-when result, screenshots, "no new dependencies", "manual check: keyboard and screen reader on touched controls".
9. Open a draft PR, then mark it ready (CI and review start on ready). Wait until every run on the final head commit is green. Merge only by the AGENTS.md rule (no conflicts, all checks green on the final head, clean self-review); otherwise ask Nishant.

#### Primitive signatures (add these to `web/src/components/ui/` only if a slice needs them)

`Skeleton` (file `ui/kit.tsx`, export):

```tsx
export function Skeleton({
  rows = 3,
  label = "Loading",
}: {
  rows?: number;
  label?: string;
}) {
  return (
    <div className="ui-skeleton" role="status" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <span key={i} className="ui-skeleton-bar" />
      ))}
    </div>
  );
}
```

CSS (add to `ui/ui.css`): `.ui-skeleton{display:grid;gap:8px}` and `.ui-skeleton-bar{display:block;height:1rem;border-radius:8px;background:var(--surface-2);animation:ui-pulse 1.2s ease-in-out infinite}`; `@keyframes ui-pulse{50%{opacity:.5}}`; wrap in `@media (prefers-reduced-motion: reduce){.ui-skeleton-bar{animation:none}}`. No new tokens; `--surface-2` already exists.

`Field` (file `ui/kit.tsx`, export):

```tsx
export function Field({
  label,
  help,
  children,
}: {
  label: ReactNode;
  help?: ReactNode;
  children: ReactNode;
}) {
  return (
    <label className="ui-field">
      <span className="ui-field-label">{label}</span>
      {children}
      {help && <span className="ui-field-help">{help}</span>}
    </label>
  );
}
```

Use it in S10.1. Placeholders become examples only. Do not put `aria-label` on a control that already has a visible `Field` label.

`WidgetBoundary` (new file `ui/WidgetBoundary.tsx`):

```tsx
import { Component } from "react";
import type { ReactNode } from "react";

export class WidgetBoundary extends Component<
  { name: string; children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch(error: unknown) {
    console.error(this.props.name, error);
  }
  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div className="ui-card-body" role="alert">
        <p>{this.props.name} could not load.</p>
        <button
          type="button"
          className="ui-btn ui-btn-secondary"
          onClick={() => this.setState({ failed: false })}
        >
          Retry
        </button>
      </div>
    );
  }
}
```

`console.error` in `componentDidCatch` is the one allowed console call (rule 6 bans `console.log`, not error reporting from a boundary). Each boundary resets on Retry; if the child throws again it shows the error again. Wrap each card body in S0 rule 4 (Home, WifiPage sections, Usage, FloorPlan, DevicePage sections).

`ConfirmDialog` (S3.1): use `Modal` and `useDialog` from `ui/kit.tsx` and `ui/dialog.ts`. Props: `{ title: string; body: ReactNode; confirmLabel: string; danger?: boolean; onConfirm: () => void; onCancel: () => void }`. Cancel button is the first focusable element. Confirm button text is the action name.

#### Worked example: S2.1 (avatar contrast)

Problem: `.ui-avatar` text `--pink` (#ee46bc) on `--pink-soft` (#fdeaf7) = 2.93:1.

1. Open `web/src/theme.css`. In the light block (`:root`, near line 83) add `--pink-ink: #a3157a;` on the line after `--pink:`. In the dark block (`[data-theme="dark"]`, near line 472) add `--pink-ink: #f9a8d4;`.
2. Make the same change for `--violet-ink: #5b3fd9;` (light, after `--violet:` near line 77) and `--violet-ink: #c4b5fd;` (dark). Use `--indigo-ink: #4338ca;` / `#a5b4fc` for `--indigo` the same way.
3. Open `web/src/components/ui/ui.css` line 252. Change `.ui-avatar` `color:var(--pink)` to `color:var(--pink-ink)`. Keep `background:var(--pink-soft)`.
4. Add `--primary-text: #2f4be0;` (light, after `--primary-soft:` near line 71) and `--primary-text: #8fb0ff;` (dark). Do not reuse `--primary-ink`: it is white button text. Open `web/src/styles.css` lines 577-579 and `web/src/components/ui/ui.css:103` (`.ui-feed-avatar`). Change `color:var(--primary)` to `var(--primary-text)`, `var(--indigo)` to `var(--indigo-ink)`, `var(--violet)` to `var(--violet-ink)`. Lines 580-581 (teal, warn) pass today; leave them. The rgba backgrounds stay (they are existing literals; S12.4 tokenizes them later).
5. Open `web/src/theme.css` line 1521 (`.account-btn .avatar`) and set its `color` to `var(--primary-text)`.
6. Light values above were checked against their soft backgrounds: pink-ink 6.2:1, violet-ink 5.8:1, indigo-ink 6.9:1, primary-text 5.8:1. Check: `cd web && npm run build`. Then run axe in the browser on `/`, `/people`, `/activity` in light and dark (Playwright + axe-core). Expected: no `color-contrast` violations on `.avatar`, `.ui-avatar`, `.ui-feed-avatar`.
7. Done when the axe check above is clean and the screenshots show no visual change except slightly darker initials.

If a value above fails the 4.5:1 check on its soft background, use a darker value and re-run axe. Do not change backgrounds to pass.

#### Rules for weaker models

- Do not invent tokens. Only add a token when a slice names it, and add it to both light and dark blocks.
- Do not change behaviour in a styling slice. If a slice needs a behaviour change, STOP and report.
- Do not add a dependency. If one seems needed, STOP and report.
- One slice per PR. Do not fix other things you notice; list them in the PR body under "Noticed, not changed".

### One slice = one thread = one PR

- Model: Sonnet. No Opus review (styling/layout only). Do not touch the firmware typed-name confirm.
- Each slice assumes earlier ones are merged.
- Branch from latest main. Run `cd web && npm ci && npm run build`.
- Side-by-side images, mockup left and build right, at 1440 and 390 px, light and dark, Simple and Expert where they differ, normal and stress demo (`VITE_DEMO=1 npm run dev`, open `/?stress` for 5 APs and long names, `/?expert` for Expert; the demo starts in Simple). Mockups are in the repo at `docs/mockups/ui-v3/` (Home, Devices, Device, Map, Wi-Fi, Settings, Setup); a page with no mockup (Usage, Connections, Roaming, Addresses, Updates, Guest, Activity) shows before | after instead and says so. `/?empty` shows every page's empty state. CI runs `scripts/ui-layout-guard.mjs` on every PR (all routes and tabs, stress and empty data) — its rules live in `scripts/ui-layout-rules.mjs` with a self-test (`node --test scripts/ui-layout-guard.test.mjs`), and every route must have an entry in `scripts/ui-mockup-map.json` (name + mockup or `null` with reason); reproduce with `node scripts/ui-layout-guard.mjs http://localhost:4173 out/` against `npx vite preview` of a demo build, and list every "Differs from mockup" item in the PR body. The thread checks the match before merge; a non-empty list needs Nishant's OK. A list or picture that draws N items gets a unit test for 1..max items with long names. Every bubble, card and box keeps at least 12 px of empty space between its text and its left and right edges (guard rule `side padding`; full-bleed tables and drawings are exempt, a box may sit flush but never pokes out); content inside a `<details>` follows the same rule. Rules and the CI layout guard: UI v3 audit section 3.
- No feature removed. Moving is fine; old URLs must keep working.
- Update plan.md in the same PR.
- Ask Nishant before merging (not docs-only).

### Prompt template for a slice thread

> Build UI slice <name> for OpenManage. Read docs/dev/ui.md (Design system and Build history). Sonnet, one PR, screenshots before/after, plan.md 6b updated. Caveman replies.

### Known facts

- App Settings route is `/preferences` (D9). `/settings` and `/settings/<id>` stay the device settings picker and tab; `/backups` stays device backups. Use the `settings` nav key for `/preferences` and rename the existing `/settings` page key (for example `deviceSettings`) in `nav.ts`; `useDeviceRoute` keeps `/settings/<id>`.
- Themes: light is the default; dark is `[data-theme="dark"]`, set by the top-bar toggle and saved as `om_theme` in localStorage. Everyone uses Plus Jakarta Sans (`@fontsource/plus-jakarta-sans`). Colours come from the token blocks in `theme.css`; `styles.css` has no literals.
- Demo mode renders every page and tab (U0 merged 2026-11-09). The crash came from the desired package set (`/api/devices/{id}/package-set`), not package sources.
- Nav source: `web/src/nav.ts` (sections) and `components/Sidebar.tsx`. Device tabs: `components/DevicePage.tsx` (art header + facts row, two-column Overview, wiring edit inside the Ports card). Wi-Fi tabs: `components/WifiPage.tsx` (Networks: one Suggestions card, a card per network, Access points column).
- Package details already uses an expandable section with a hint (#273); the kit Disclosure (U3) should reuse that behaviour.
- Deep links (2026-11-16): a link names page, tab and item as `/page?tab=<tab>&focus=<id>`. Mark the target with `data-focus` (`focusAttr`, or `focusId` on `Card`/`Callout`); `web/src/focus.ts` scrolls to it and flashes it once. `attentionPath()` in `web/src/attentionTarget.ts` maps each attention key to its exact spot and rewrites old server paths. New attention sources must add a case there.
- Settings basket (L6): `DeviceSettings.tsx` delegates input/basket/drawer/history to `web/src/settings/`; drift snapshot review lives in `ConfigDriftModal.tsx` (`ChangeSettingPanel.tsx` and `ConfigModal.tsx` removed), all settings writes go through `/api/devices/{id}/config-change-batches`, negative-sense booleans use plain labels (`disabled` -> `Off`/`On`), and `Technical details` stays hidden in Simple mode.
- Secret fields (L5): write-only; the UI never displays current secret values, `WifiPassphraseCard.tsx` stays unchanged, and any non-Wi-Fi secret option routes through `/api/devices/{id}/secrets*` rather than ordinary settings batches.
- Generic section forms (L7): `SectionList.tsx` and `SectionForm.tsx` render catalog `sections` from `/api/config-schema` (`Depends`, `Ref`, `Words`, `OwnerLink`, Add drawer, Delete, and Up/Down real-ID reorder through the L6 basket) with left groups `System · Network · Services · Expert`.
- Faster routing (NO2): `FasterRoutingCard.tsx` renders in `DeviceSettings.tsx` under the Firewall panel in both Simple and Expert using kit controls only; `Usage.tsx` surfaces the offloading visibility note via `usageOffloadNote`.
- AP-only mode (AO1, AO4/AE4 UI, AO5, dark behind server `apOnlyUnlocked`): `web/src/networkMode.ts` mirrors `network_mode.go`; default router mode and default demo routes stay unchanged. Under `network_mode === "ap_only"` (`?ap_only` in demo), `RouterRequiredCard` (`GuidedCard` muted variant), `HomeApOnlyCard` (with admin `"Check my router"`), the unmanaged `"Main router, not managed"` item in `DeviceCards`/`DevicesTable`, the `"Reserved on my router"` `Ipam.tsx` copy list, AP-only Command Palette shortcuts, the AO5 non-interactive foreign router node (`HomeHero`, `NetworkPicture`, `NetworkTopologyGraph`, `PlanCanvas`), and the AE4 easy 4-step AP wizard (`PrepareDevice.tsx`, `EasyApStep1`–`4.tsx`, entry from `AddApWizard.tsx`, gated on both `ap_only` and AE1 `setup_run_id`/`address_mode`; `?ao_find=two|none|need_subnet|slow` and `?ao_adopt_warn` in demo) render with kit controls and tokens only. AE4 mockup: `docs/mockups/ui-v3/html/ao-easy.html`.

- Retry and Refresh buttons (2026-12-06, fix/home-retry-checks): a button that re-fetches must show it is working (busy, disabled, spinner) and say what happened, even when the data did not change. Home "Needs you" Retry calls `GET /api/attention?refresh=1` (skips the 30 s cache, at most one rebuild per 2 s), shows busy, then "Checked again just now." or the error, and lists a plain reason per failed check (`unavailable_reasons`, fixed wording only). `scripts/ui-retry-guard.mjs` (PR Validation, after the layout guard) clicks every Retry/Refresh/Check again button on every route of the demo build, including Home with `/?checks=failed&expert`, and fails when nothing in the button's card changes. Use `RefreshButton` (kit) for new refresh controls. Images: `designs/ui-v3/home-retry-checks/`.
