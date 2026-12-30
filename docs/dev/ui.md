# UI

The rules, shell, page map, kit, motion, guards and review process for the web UI (`web/`), v3 design. Feature status is in [design/](design/). Mockups: [../mockups/ui-v3/README.md](../mockups/ui-v3/README.md) (PNG is the approved look, `html/` is the source).

Run the app with demo data: `cd web && VITE_DEMO=1 npm run dev`. Query flags: `?expert` (Always open Fine-tune on), `?stress` (5 access points, long names), `?empty` (every empty state).

## Principles

Each is a rule for every `web/` change.

Clarity, consistency, hierarchy, feedback, accessibility (WCAG 2.2 AA), simplicity, flexibility, error prevention, affordance, control, efficiency, familiarity, closure and progressive disclosure. Buttons name their action. One primary action per view. Every action shows a result. Advanced options sit behind a disclosure; features are grouped by use, not removed.

## Rules (Rule 0, 0a, rules 1-6)

### Rule 0: same job, same component

One job has one kit component on every page:

| Job | Component |
| --- | --- |
| Dropdown | `Select` |
| Text | `TextInput` (password fields always show the eye toggle) |
| Search | `SearchInput` |
| On/off setting | `Toggle` |
| Checkbox or list tick | `Checkbox` |
| 2 to 5 options | `Segmented` |
| Color choice | `SwatchPicker` |
| Filters with counts | `Chips` |
| Row actions | `Menu` |
| Status | `StatusPill` |
| Button | `Button` |
| List | `DataTable` (on a phone each row becomes a card: first column is the title, every other cell shows its column label) |
| Message | `Callout` (never a styled `div`; icon goes in `icon`) |
| Confirm | `ConfirmDialog` |

No raw `select`, `input`, `textarea`, checkbox or `details` menu in pages. If the kit lacks a control, add it to `web/src/components/ui/` first. Pages do not restyle kit controls.

### Rule 0a: Field vs FieldRow

- `Field` (class `ui-field`, `ui.css`): a label over one control, help under it. Used inside `.ui-controls-row`, where fields wrap (min 200 px) and never squeeze.
- `FieldRow` (class `ui-fieldrow`, `parts.css`): a settings row, label and help left, control right.
- Keep the two class names different. A grid or flex parent that holds a form uses `minmax(0, 1fr)` columns, so a long select cannot widen the page.
- Fields in a row are direct children of `.ui-controls-row` (or `.tz-input` for the timezone pair). Do not wrap a field in another div. The row's label offset and wrapping rules only reach direct children. Buttons and toggles beside fields line up with the control, not the label. The layout guard checks both.

### Rules 1-6

1. **Design system.** No hex colours, `rgba()`, font sizes under 11 px, or z-index numbers in new code. Use tokens from `web/src/theme.css`. Use the 8 pt spacing scale. Build mobile first with `rem`, `%` and `dvh`.
2. **Structure.** Keep components under 150-200 lines and under 12 KB. Separate presentation (props in, callbacks out) from hooks that call the API. Type every prop. No `any`. Do not spread unvalidated `...rest` onto DOM nodes. No new dependencies without approval.
3. **State.** Model multi-step flows as a union (`idle | loading | success | error`), not overlapping booleans. Keep server data out of global stores. Put shareable UI state (tab, filter, range, search) in the URL.
4. **Four states on every data view.** Loading: a layout-matched skeleton. Empty: a message and one primary action. Error: a readable message and Retry, inside a `WidgetBoundary` per widget. Populated: long text ellipsis, avatar fallback, paginate or virtualise over 100 rows. Every mutation shows busy feedback. Destructive actions use `ConfirmDialog`, never `window.confirm`.
5. **Accessibility.** No click handlers on `div` or `span`. 4.5:1 text, 3:1 large text and interactive borders. Visible `:focus-visible` on every interactive element. Modals trap and restore focus. Icon-only buttons have `aria-label`.
6. **Workflow.** Outline the component tree, state and edge cases before coding a new view. Before a PR: `cd web && npx tsc -b && npm run build`. Grep for `console.log` and `TODO` in touched lines. If there is no test runner for the change, say so in the PR body and list the manual checks.

## Greyed buttons

- A **Save** button for stored values is off until something differs from what is stored. It stays on when saving does something anyway (confirms a guess, creates a new record).
- An **Apply** button is off only on proof that nothing would change, and says why beside it.

## Waits

Every check, refresh, read, scan, test, save, apply, install and page or tab load shows that it is working, and ends in a result, an error or a timeout.

- **Button:** return the promise from `onClick` (`onClick={() => save()}`, never `() => void save()`). `Button` then spins, blocks a second click and announces the wait by itself. Spinner and lock appear after 150 ms, so fast work does not flicker. Pass `busy` when the work outlives the click (a job, a form submit, shared state), and change the label to plain words with an ellipsis (`Checking…`). `Toggle` and `RefreshButton` do the same.
- **Anything else:** `<Loading label="Reading ports…" />`, or `Skeleton` for a data view.
- Long jobs name the step or progress when it is known.
- An action that can take more than about 30 s records a job (`cmd/openmanage/long_jobs.go`: `startLongJob` or `trackDevice`) and shows `<LongJobProgress kind target active />` under its button: device, step, result, elapsed time, the usual time from earlier runs, and a slower-than-usual note. It reappears after a reload. Demo: `?long_job`. Add `liveOnly` when the page already shows the result. Firmware (`firmware_prepare`, `firmware_flash`), restore (`restore`) and package swap (`wifi_swap`) are read from their own run tables (`long_job_runs.go`).
- A fix or review opens over the control that asked for it (card, drawer or dialog). It never moves the page or switches tab.
- The spinner takes the icon's place and a button never shrinks while busy. Under reduced motion it turns slowly instead of stopping.
- `apiFetch` gives up after 2 minutes (reads), 16 minutes (changes) or 45 minutes (mesh); uploads have no limit. A limit must be longer than the server's route budget (`route_limits_test.go`), since giving up cancels the server's work. The message says the work may still be running.
- An overflow `Menu` item returns its promise from `onSelect`; the menu button spins until it ends.
- `web/src/waits.test.ts` fails on wait words without `Loading` or `busy`, and on a `Button` that drops its promise.
- Try it with the demo: `?slow=3000` delays every answer.

## Features that are off

One `FeatureOff` card: what it does, what it needs, and the switch right there. If only a server change can do it, show the exact step for this install. While off, hide the tables and buttons that do nothing, and do not repeat "off" elsewhere on the page. A failed or unfinished check never shows as off. Tracking switches use `TrackingOff`.

## Element checklist

Every element (button, link, field, toggle, tab, chip, card, table, pill, menu, dialog, chart, tile, message) must pass all of these before merge. The PR body carries the list with each item ticked or excepted.

Kit component for its job (Rule 0) · tokens only · plain-word label, icons with text or `aria-label` · same look and wording as the same element elsewhere · one primary action per card or area · hover, focus, pressed, busy, success and error states · keyboard reachable, visible focus, AA contrast, not colour-only, 44 px phone targets · serves the page goal, no duplicate · works at 390 and 1440 px with no sideways scroll · constrained input, sensible default, inline validation, in-app confirm · clickable things look clickable · remembers the last choice · a finished action says what is next · four states handled · matches its mockup at 1440 and 390 with no overlap, clipping or one-word-per-line wrap.

## Layout and shell (was 1.3)

Rules:

1. The sidebar lists places, never actions. At most 12 items.
2. The command palette reaches everything: pages, tabs, devices, actions.
3. Home says what needs doing. The sidebar should rarely be needed to fix a problem.
4. One tab row per page. A second level is a segmented control inside a card, or a settings list.
5. One device = device page. Whole network = sidebar page. A preference = Settings.

**Sidebar** (`web/src/nav.ts`, `components/Sidebar.tsx`), 12 items in three groups:

- Overview: Home, Devices, Map, Usage.
- Network: Wi-Fi & mesh, Guest Wi-Fi, Internet, Local network, Security.
- System: Updates, Health & logs, Settings.

Regroup by task (Internet, Local network, Security, Health & logs): [design/task-hubs.md](design/task-hubs.md). H0 and H2-H5 built; H1 and H6 open.

**Sizes.** Sidebar 248 px. Icon rail 68 px (`--sidebar-w` in `parts.css`). Everyone can fold the sidebar to the rail, saved in `om_rail`. Every user gets the rail from 761 to 1100 px. The code value is 68 px; older text that says 64 px is wrong.

**Phone (760 px and under).** Bottom bar: Home, Devices, Wi-Fi, Map, More. More opens a `BottomSheet` with the other sections. Tables become cards. Targets are 44 px (24 px or more with a mouse); under 375 px wide the top bar buttons are 34 px wide.

**Top bar.** Search (opens the palette), theme toggle, bell (red when Needs you is above 0), account menu.

**Placement rule.** A planned feature fits the built shell and kit. It gets a card, a tab, or a Settings row. It gets no new top-level item unless a decision below says so. A feature that acts on one device is a device-page tab or card. A feature that acts on the whole network is a sidebar page or a tab inside one.

## Route map (was 3.4)

Source of truth: `web/src/nav.ts` (`pages`, `sections`) and `web/src/dashboard/PageRouter.tsx`. Change both when a page moves.

| Sidebar item | Route | Tabs (`?tab=`) and notes |
| --- | --- | --- |
| Home | `/` | Needs-you card, tiles, devices, actions, activity |
| Devices | `/devices` | All devices |
| Device | `/devices/:id` | Overview, Settings, Status, Tools, Backups, Firmware (`updates`) |
| Map | `/floor-plan` | Floor plan (default) and Network picture (`?tab=picture`, Topology & Infrastructure). Floors shown inside Floor plan |
| Usage | `/usage` | One page |
| Wi-Fi & mesh | `/wifi` | Networks, Mesh & extend (`?tab=mesh`), Clients (**Why?** opens the device detail drawer: Signal, Roams, Data, Why & health), Roaming, Channels, Wi-Fi users (RADIUS, administrators) |
| Guest Wi-Fi | `/guest-wifi` | One page |
| Internet | `/internet` | Connection (default: status summary + details + WAN settings), Dual WAN (`?tab=dual-wan`: active line/health, your internet lines, add form; Fine-tune in the lines card; asks before installing mwan3), Speed & smart queue (`?tab=sqm`: status hero, three steps, Find best settings), Dynamic DNS (`?tab=ddns`: install beside entries), IPv6 (`?tab=ipv6`, Expert: prefix cards + settings table) |
| Local network | `/local-network` | Addresses (default, inner segmented control), DHCP and DNS (`?tab=dhcp`), VLAN (`?tab=segments`, VLAN plan), Path test (`?tab=path-test`) |
| Security | `/security` | Port forwarding (default), Firewall (`?tab=firewall`), UPnP (`?tab=upnp`), VPN (`?tab=vpn`), Blocked clients (`?tab=blocked`) |
| Updates | `/firmware` | Firmware |
| Updates | `/firmware/rollouts`, `/firmware/software`, `/firmware/packages` | Rollouts, Software, Extra packages. All three show as tabs (user-started custom installs) |
| Health & logs | `/health` | Checks (`?tab=checks`), Activity (`?tab=activity`), Diagnostics (`?tab=diagnostics`, device Tools, AP speed test) |
| Settings | `/preferences` | Tabs: `people`, `schedules`, `notifications`, `integrations` |

Routes that are not in the sidebar:

- `/settings`: device picker for Device settings. `/settings/:id`: device Settings tab.
- `/backups`: device picker for backups.
- `/people`: redirects to `/preferences?tab=people`.
- Legacy redirects in `nav.ts`: `/configuration` to `/wifi`, `/map` to `/floor-plan`, `/addresses` to `/local-network`, `/port-forwarding` to `/security?tab=port-forwarding`, `/checks` and `/monitoring` to `/health?tab=checks`, `/activity` and `/access` to `/health?tab=activity`, `/network` to `/floor-plan?tab=picture`, `/network/plan` to `/local-network?tab=segments`, `/network/path-test` to `/local-network?tab=path-test`, `/firmware/advanced` to `/firmware/software`. Old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.

Labels "Updates" and "Connections" are label changes only; URLs are unchanged.

## One interface (was 2.1)

There is no Simple | Expert switch. Every user sees the same pages, tabs, URLs and safety. A page has three layers: 1 Verdict (one sentence and one button), 2 Details (on click), 3 Fine-tune (technical names, raw values and extra settings, closed by default). Preview, backup, the 60-second automatic undo, a typed device name before a flash, and a password before a restore stay on every page.

One personal setting, **Always open Fine-tune** (Settings > Appearance, stored as `fine_tune_open` through `PUT /api/preferences/ui`), opens every Fine-tune section and turns on technical wording: raw setting names, UCI paths, DFS and link details, and technical error text. `usePlain()` in `useUIPrefs.tsx` is the one read of it. It is true while the setting is off; use it for wording or the short guided version of a flow, never to hide a feature. A person who needs a feature must find it on the page without any setting.

**Tabs.** Every tab and device settings page shows in both modes. A feature that is not set up carries an **Off** label (Dual WAN, Dynamic DNS, IPv6, UPnP, VPN, Wi-Fi users). The label comes from stored router settings (`components/hubs/offFeatures.ts`). When a fact is unknown there is no label.

**Fine-tune.** Settings pages and add or edit forms keep extra settings in one closed section, the `FineTune` kit part. It names what is inside and how many values are set (in a form, how many differ from the default). It opens by itself for an unsaved edit, an error or a search, and starts open when Always open Fine-tune is on. A page with nothing else to show has no Fine-tune section. Cards (Roaming, Dual WAN, Internet health, Home, Smart queue, VLAN plan, Faster routing, AP speed test) show one view with one plain name each; technical names and extra detail are in their Fine-tune. What goes there: `settingscatalog/levels.go`, mirrored for the demo in `web/src/settings/fineTune.json`.

## Shortcuts and palette (was 2.2)

Keys (`web/src/shortcuts.ts`, same for everyone):

| Keys | Action |
| --- | --- |
| Ctrl/⌘ K, or `/` | Open the command palette and search |
| `g` then `h d w i l m u s` | Go to Home, Devices, Wi-Fi & mesh, Internet, Local network (also `g a`), Map, Updates, Settings |
| `[` | Fold or open the sidebar |
| `?` | Show the shortcut list |
| `Esc` | Close what is open |

Single keys never fire while the user types in a field. Ctrl/⌘ K works everywhere. No shortcut changes a device by itself.

Palette groups: Go to (pages and tabs), Devices, Actions. Actions navigate, toggle the theme or mode, or open the normal preview of a change. The palette never applies a change.

Not built yet: Clients and Settings-field results in the palette (needs the settings catalog), the `j k e r` list keys, and key hints on buttons.

Workspace (UX14, built): Everyone can pin pages and devices, reorder Home cards and choose table columns. Stored in `users.ui_prefs`.

## Colour meaning (was 3.1)

| Colour | Means |
| --- | --- |
| Blue | An action you can take |
| Violet | A suggestion from OpenManage |
| Green | Working |
| Amber | Needs you |
| Red | Broken or offline |
| Section hue | Icon tile only, to find your place |

Status is never shown by colour alone. Dark is deep navy, not black. Values: `web/src/theme.css`.

## Tokens and type (was 3.2, 3.3)

Token blocks are in `web/src/theme.css`, one for light and one for dark. Do not copy values from older docs.

| Group | Tokens (current values) |
| --- | --- |
| Radius | `--r-card` 18 px, `--r-ctl` 11 px, `--r-hero` 24 px, `--r-pill` 999 px |
| Controls | `--ctl-h` 38 px |
| Density | `--row-h` 44 px, `--card-pad` 20 px. Compact (`data-density="compact"`): 32 px and 14 px |
| Glass | `--glass` with `--glass-blur` 14 px. Floating things only (top bar when scrolled, phone bar, basket bar, palette, map panels). Never on cards |
| Depth | Three levels: canvas, card (`--shadow-card`), floating (`--shadow-pop`) |
| Motion | `--dur-1` 120 ms, `--dur-2` 200 ms, `--dur-3` 320 ms, `--dur-4` 600 ms, `--ease-out`, `--ease-spring` |
| Z-layers | See Guards |

Type: Plus Jakarta Sans (`@fontsource/plus-jakarta-sans`). Every size is a token: `--fs-display` 30 px (Home headline, big tile number), `--fs-h1` 26 px (page title), `--fs-num` 22 px (small tile number), `--fs-h2` 18 px (dialog title), `--fs-h3` 16 px bold (card and section title), `--fs-body` 14 px (title inside a card, row title), `--fs-small` 13 px (text in cards, tables, lists, buttons and fields), `--fs-label` 12 px (form field name, notes, fact names, addresses, MACs and versions in mono), `--fs-micro` 11 px (tags, badges, captions; never a sentence). Nothing is smaller than 11 px, except text inside SVG drawings. Use tabular numbers in tables and tiles.

Maker badge (`BrandBadge`): 24 px high everywhere, no size prop. Word logos such as Samsung sit in a 56 px pill.

Light is the default. Dark is `[data-theme="dark"]`, set from the top bar and saved as `om_theme`.

Background is White or Gray (`data-theme="light"`) and Navy or Black (`data-theme="dark"`). Gray and Black add `data-bg`, so theme selectors keep working. `om_bg_light` and `om_bg_dark` remember each side for the top-bar toggle. `web/src/backgrounds.css` is generated from the neutral tokens in `theme.css`: run `python3 scripts/ui-gen-backgrounds.py` after changing a token. In Gray, controls (`--surface-2`) are lighter than cards, edges are darker than the generated ramp, and links use `--primary-text`, so nothing looks disabled. `backgrounds.test.ts` checks text, link and edge contrast.

Accent color is a separate choice (`[data-accent]`, `om_accent`, `web/src/accents.css`): Standard (no attribute, the `theme.css` palette), Blue, Teal, Purple, Pink. An accent sets only the primary, accent and hero tokens; status and section colours never change. Use `var(--primary*)` or `var(--accent*)` for anything that means "action", never a literal blue or teal. `accents.test.ts` checks contrast. A new accent needs a light and a dark block, a swatch dot, and an entry in `accents` (`labels.ts`). Pick it in **Settings > Appearance** (`SwatchPicker`), also reached from the account menu and the command palette.

## Pictures and icons (was 3.4)

Lucide icons only (sizes 16, 18, 20, 24). Every card header and empty state has one. Device art (`DeviceArt`) and `NetworkPicture` are drawn SVG, not photos. `Illustration` pieces stay under 3 KB. Charts are hand-rolled SVG (`chart.ts`, `Sparkline`, `SignalBars`). No CDN, no stock photos, no new packages.
- Ports: always `PortIcon` (`components/ui/PortIcon.tsx`): Ethernet jack, Internet port, radio, tunnel, switch, USB, internal. Never pick a port icon inline.

## Motion kit (was 3.5)

Helpers live in `web/src/components/ui/motion.css`: `m-enter` (fade and rise 8 px), `m-stagger` (six children at most, 40 ms apart), `m-press`, `m-lift`, `m-shimmer`. Do not write new keyframes on a page; add a helper.

Durations: 120 ms hover and press, 200 ms enter and toggle, 320 ms drawer, dialog and guided card, 600 ms map camera and count-up.

Rules: motion explains a change or shows something is live, with no decoration loops. Nothing the user waits on takes over 320 ms, and animation never blocks input. A refresh never re-runs entrance motion or moves layout. Only `transform` and `opacity` animate. Loops stop when the tab is hidden or a device is offline. Reduced motion (system setting, Settings > Appearance, or `data-motion="reduce"`) leaves fades only. Expert turns off stagger and count-up. CSS and small hooks only; no animation library.

## Kit parts (was 3.6)

In `web/src/components/ui/`, styles in `parts.css`. Typed props, tokens only, four states, keyboard and focus. Main parts: `PageHeader`, `Card` (`collapsible` folds by default), `KpiTile`, `StatusPill`, `Button`, `Toggle`, `Tabs`, `Chips`, `DataTable`, `ListRow`, `Disclosure` (`plain` for setup help inside forms), `Callout`, `EmptyState`, `Modal`, `Drawer`, `BottomSheet`, `Toast`, `FieldRow`, `BasketBar`, `GuidedCard` (Later moves on, never dismisses), `FlowShell`, `CopyBlock`, `SubSteps`, `CheckButton`, `CommandPalette`, `ModeSwitch`, `WidgetBoundary`, `RefreshButton`, `Skeleton`, `DeviceArt`, `ClientTypeIcon`, `NetworkPicture`, `Illustration`, `PortStrip`, `TimeChart` (time x axis, y gridlines with unit, lines, min-max band, dashed baseline, shaded ranges, stacked bars, a lane of bars; crosshair and readout on pointer, tap or arrow keys; the readout shows below the chart on narrow widths; used by Internet health and the Usage traffic chart). Demo-only gallery at `/kit` (`VITE_DEMO=1`).

## Home and guided flows (was 4.1, 4.2)

**Home.** Greeting and a count of items that need the user. One warm "Needs you" `GuidedCard` at a time. The hero keeps the network picture. Below it: **Needs you**, **Connected devices** (client type icon and maker badge), **Your devices**, **At a glance** tiles (online count, Wi-Fi clients by band with a quality word, data today, updates ready), **Internet health** (compact vertical bars, uptime, median delay, outages), **Internet speed**, **Do something**, and **Recent activity**. The usage chart stays on Home (decision 6). Wi-Fi quality poor adds one Needs you item that links to Wi-Fi. The "Needs you" Retry calls `GET /api/attention?refresh=1` and reports what happened. The next item comes from `components/attention/nextItem.ts`.

**Device temperature.** `DeviceTemp` shows it beside the model (Home **Your devices**, Devices table) and as a card fact (Devices cards). Red at the warning point (`tempWarnC`). Nothing without a recent reading.

**Guided flows.** `FlowShell` gives full-screen steps with device art and a step checklist. It can also be embedded in a page. `CopyBlock`, `SubSteps` and `CheckButton` are presentation only. The flow logic lives with each flow (for example `web/src/components/setup/`). A flow's state is a union. Each flow's design lives in its feature design doc.

## Page rhythm (launch polish, 2026-12-02)

- State only what was checked. "Latest", "Connected" and "Working" need a stored reading; without one show "Not checked".
- One count, one source: `needsYouIds` feeds the sidebar badge, the Devices chip and the Devices tile. `internetState` feeds the Home sentence, the network picture and **Internet > Connection**.
- Times: `clockTime`, `shortTime`, `shortDate`, `timeAgo` from the kit (24 h). No raw `toLocaleString`.
- One page gap: `--page-gap` 20 px (16 px on phones), applied by the page container (`.ui-page-stack`). Children add no margins.
- Task hub tabs: the page header and tab row already name the hub and tab, so the tab header keeps only the one-line purpose.
- Cards, not bare sections. One card style. No card nested more than two deep.
- One chevron chip on dropdowns and disclosures; it turns when open. New code uses `Disclosure`, not raw `details`.
- Phone: card header action top right; tab rows scroll sideways; link actions are primary-coloured.
- Optional cards fold by default and keep their state.
- Sidebar footer: quiet rows "Collapse sidebar" and "Pin to sidebar" (P23). Support links sit unboxed below them.

## Live data and deep links

- Pages reload when `state_version` changes (`ReloadOnStateChange`). Only a running job polls (2 to 4 s). Map, access-point poll status and ports keep a timer for values the version does not carry.
- Device reads that change nothing start when their tab opens (`web/src/liveRead.ts`): stored copy first, one read at a time, none if the copy is under 15 s old, none for read-only users. No timer.
- A re-fetch button shows it is working, then says what happened (`RefreshButton`).
- Shareable state goes in the URL: `?tab=` (Addresses, Settings, Wi-Fi), `?range=`, `?kind=`.
- Deep links: `/page?tab=<tab>&focus=<id>`. Mark the target with `focusAttr` (or `focusId`); `web/src/focus.ts` scrolls to it and flashes it once. `attentionPath()` in `web/src/attentionTarget.ts` maps each attention key to its spot. A new attention source must add a case there.

## Guards

CI runs the layout guard, retry guard and control gate on every PR (`.github/workflows/pr-validation.yml`). Run the others before a CSS or kit change.

- **Z-layers** (tokens in `theme.css`): coach 22, search and popover 40, modal 50, sheet 60, confirm 65 (above any open dialog), toast 70. Test: `confirmLayer.test.ts`.
- **Layout guard** (`scripts/ui-layout-guard.mjs`, rules in `ui-layout-rules.mjs`, self test `node --test scripts/ui-layout-guard.test.mjs`). Walks every route and tab at 390 and 1440, both themes, stress and empty data. Every route needs an entry in `scripts/ui-mockup-map.json`. Baseline: `scripts/ui-layout-baseline.txt`, updated only with a reason. Rule (o) checks side-by-side controls share a top and height; rule (s) checks field labels in one row share a top and buttons or switches beside a field line up with its control.
- **Control gate** (`scripts/ui-control-gate.sh`) counts raw controls and font sizes that are not tokens against `scripts/ui-control-baseline.txt`. **Retry guard** (`scripts/ui-retry-guard.mjs`) fails when a Retry or Refresh changes nothing in its card.
- **Accessibility:** axe (WCAG 2.2 AA) on layout-guard routes, both themes, 390 and 1440, Fine-tune closed and open. Fix serious and critical findings; never silence them.
- **Dead CSS** (`node scripts/ui-dead-css.mjs`; documented helpers in `scripts/ui-dead-css.allow`). **Duplicate CSS** (`node scripts/ui-css-dupes.mjs`): do not merge a kept duplicate without a pixel and computed-style check.
- **Passwords:** `TextInput type="password"` with the eye toggle. No raw password inputs. Say "device", not "router", unless the router role is meant.

## Mockup or build compare rule

One slice = one thread = one PR. Slices share `theme.css`, `ui.css` and `nav.ts`, so run them one at a time. Do not start a slice without the owner assigning it. Ask the owner before merging any UI slice.

A UI PR attaches side-by-side images under `designs/ui-v3/<slice>/` (mockup left, build right) at 1440 and 390 px, light and dark, Fine-tune closed and open where they differ, normal and `?stress` data. Pages with no mockup (Usage, Connections, Roaming, Addresses, Updates, Guest Wi-Fi, Activity) show before | after, and the PR says so.

The PR body carries the element checklist, the layout guard result, a manual keyboard and screen-reader check for touched controls, and a "Differs from mockup" list. A non-empty list needs the owner's OK. Mockup sources and PNGs: `docs/mockups/ui-v3/`.

## Open work

| ID | Item | Needs |
| --- | --- | --- |
| UX8 | `PrepareDevice.tsx` (OB0b) does not yet use `CopyBlock`, `SubSteps` and `CheckButton` | Code change only |
| UX11 | Connections picture: pan and zoom, node side panel | Lab #430 and V1 (VLAN) |
| UX15 | Real-device check (L9) on a phone; this guide describes v3 only | A phone on the LAN |
| UX3 | Palette: Clients and Settings-field results; `j k e r` list keys; key hints in Simple | Settings catalog (L1); tables (UX14, built) |
| UX12 | Wording and card-heading pass on pages the layout guard has not checked | Listed open in the v3 plan; not verified |
| Map | Icon tool rail and "Weak Wi-Fi in the corner" suggestion card | New backend data |
| Wi-Fi | "Air around you" channel chart | Stored channel scans |
| Device | Health numbers (processor, memory, storage, temperature when a sensor exists) and uptime | Stored-health read route; uptime is not stored |
| Device | Software tab | Not built |
| Mockups | Usage, Connections, Roaming, Addresses, Updates, Guest Wi-Fi, Activity | Designs. Until then use before | after |

Stale text: "Firmware" in the phone bar (it is Home, Devices, Wi-Fi, Map, More); "64 px" rail (it is 68 px).

## Slice index

A slice marked Part has an open item in Open work.

| Slice | Scope | Status |
| --- | --- | --- |
| UX0 | Tokens and motion | Built |
| UX1 | Kit parts | Built |
| UX2 | Shell, sidebar, top bar | Built |
| UX3 | Command palette and shortcuts | Part (see Open work) |
| UX4 | Home top card | Built |
| UX5 | Devices cards and table; Addresses page | Built |
| UX6 | Device header and tabs | Built (Software tab not built). Run check dialog has a Network section |
| UX7 | Wi-Fi Networks tab | Built |
| UX8 | Guided flow kit (`FlowShell`, `CopyBlock`, `SubSteps`, `CheckButton`) | Part (see Open work) |
| UX9 | Device Settings: `FieldRow` and `BasketBar` | Built |
| UX10 | Map: canvas, UX10b wall materials, UX10c reach estimate, UX10d arcs and floor bar | Built |
| UX11 | Connections picture | Part (see Open work) |
| UX12 | Remaining pages | Built (wording pass open) |
| UX13 | Illustrations and first run | Built |
| UX14 | Pins, Customize Home, table columns | Built |
| UX15 | Finish: real-device check and this guide | Part (see Open work) |
| UXG | Layout guard | Built (CI wired) |
| W10 | Package removal and radio plan | Built (2026-12-08) |

Decisions still in force (from the v3 plan):

| # | Decision | Answer |
| --- | --- | --- |
| 1 | Sidebar labels "Updates" and "Connections"; URLs unchanged | Yes |
| 2 | One interface; the Simple/Expert switch is removed | Yes |
| 3 | Single-key shortcuts | Yes |
| 4 | Device pictures drawn by type, no per-model photos | Yes |
| 5 | Guest Wi-Fi stays its own sidebar item | Yes |
| 6 | Home keeps the usage chart next to the network picture | Yes |

Code cites 1.3, 2.1, 2.2, 3.2, 3.4, 3.5, 3.6, 4.1 and 4.2; the tags above keep those ids. Old review ids (S0 to S15, F1 to F11) point at a file no longer in the tree.

## Map touch readout, place notice, empty-poll warning
- `PlanCanvas`: pointer-up without a drag (6 px) shows the reach readout; pointer-leave keeps it for touch.
- `MapPage`: `.fp-unplaced` Callout with Place on map when `unplaced.length > 0` (not editing).
- `ApPollStatus`: warn Callout when every polled AP reports 0 clients and usteer hears some.
- Guard: `scripts/ui-map-place-test.mjs` (demo build).
- Origin: ideas ported from the ccaiccie/OpenManage fork (Nishant/Claude-authored).

## Home speed card

`HomeSpeedCard` (admin, router online, not AP-only) sits in the Home side column under **Internet health**. Shows last speed test from the store; **Test speed** posts `/api/devices/{id}/sqm/speedtest` (live, never a snapshot). Server refuses with 409 when the line is busy; the card shows that text. `HomeInternetHealthCard` is the compact Home view of the same history shown on **Health & logs > Checks**; it reads the store only.
