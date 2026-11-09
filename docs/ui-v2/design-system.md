# OpenManage UI v2: design system and build plan

Status: plan for Nishant's approval (plan.md step 6b). Nothing built yet.
Target look: the two Dribbble shots he picked (Salesforce CRM invoice management, HR management dashboard). Both use a light canvas, white rounded cards with soft shadows, one strong blue accent, pastel icon tiles, pill status chips, roomy tables and soft charts. Dribbble is blocked from our network, so this follows that style family, not pixel copies.

Mocks (open in a browser; fonts load after U2, or copy them to `fonts/`):
[home](home.html) · [devices](devices.html) · [device](device.html) · [updates](updates.html). Shared [mock.css](mock.css) holds every token below. PNGs: project files `designs/ui-v2/`.

## 1. Decisions

| # | Decision | Why |
|---|---|---|
| D1 | **Light theme is the default.** Dark stays as a toggle (top bar moon icon, saved in localStorage). | Both references are light. Keeping dark costs one token block. |
| D2 | **One font: Plus Jakarta Sans** via `@fontsource/plus-jakarta-sans` (400/500/600/700). Drop DM Sans and Space Grotesk. | Matches the references; one family is lighter. No CDN. |
| D3 | **One accent: blue `#3b5bfd`.** Status colours only mean status. | Teal/violet mix today reads as noise. |
| D4 | **Every colour is a token.** No hex in components or page CSS. | Needed for D1; today `styles.css` has ~520 hard-coded colours. |
| D5 | **Sidebar in two groups** (Overview: Home, Devices, Map, Usage. Manage: Updates, Wi-Fi, Addresses, People, Activity). Addresses moves from a Devices tab to the sidebar; old URLs keep working. | Matches reference nav; Usage (B1c) needs a home. |
| D6 | **Top bar = search + theme + "Needs you" bell + account menu.** Password and Sign out move into the account menu. | Reference pattern; frees the bar. |
| D7 | No feature removed. Moving things in the UI is fine. Safety wording (typed device name, no forced disconnect) unchanged. | Project rules. |

## 2. Tokens

Light values (dark values: keep today's `theme.css` palette, mapped to the same names).

| Group | Tokens |
|---|---|
| Surfaces | `--bg #f4f6fb` · `--surface #fff` · `--surface-2 #f8fafc` (table head, inset) · `--surface-3 #f1f4f9` (tabs track, hover) |
| Lines | `--line #e7eaf0` · `--line-strong #d5dae3` |
| Text | `--text #101828` · `--text-2 #344054` · `--muted #667085` · `--faint #98a2b3` |
| Accent | `--primary #3b5bfd` · `--primary-hover #2f4be0` · `--primary-soft #eef1ff` · `--primary-ink #fff` |
| Status (fg / soft bg) | ok `#12b76a/#e8f8ef` · warn `#f79009/#fff4e5` · bad `#f04438/#feeceb` · info `#2e90fa/#eaf4ff` |
| Decorative tiles | violet `#7a5af8/#f2eeff` · teal `#0e9384/#e6f7f5` (icon tiles and avatars only) |
| Shape | `--r-card 16px` · `--r-ctl 10px` · `--r-pill 999px` · `--ctl-h 40px` (32px small) |
| Shadow | `--shadow-card 0 1px 2px rgba(16,24,40,.04), 0 6px 20px -8px rgba(16,24,40,.08)` · `--shadow-pop 0 20px 48px -12px rgba(16,24,40,.22)` |
| Spacing | 4-pt scale: 4 8 12 16 20 24 32. Card padding 20. Grid gap 20. Page padding 32 (16 on phone). |

Pill text uses darker shades for contrast: ok `#067647`, warn `#b54708`, bad `#b42318`, info `#175cd3`. All text pairs must pass WCAG AA (4.5:1); check with the browser contrast tool in each PR.

## 3. Type

Plus Jakarta Sans, `-webkit-font-smoothing: antialiased`. Numbers in tables and KPIs: `font-variant-numeric: tabular-nums`. Mono (IPs, MACs, versions): system mono 12.5px.

| Use | Size / weight |
|---|---|
| Page title h1 | 26 / 700, letter-spacing −0.5px (one h1 per page) |
| KPI value | 30 / 700, −0.8px |
| Card title h2 | 16 / 700 |
| Body | 14 / 400, line-height 1.5 |
| Secondary, table cells | 13 / 400-500 |
| Labels, table head, pills | 12 / 600 |
| Nav group label | 11 / 600 uppercase, +0.6px |

## 4. Components

Build these once in `web/src/components/ui/` (small, no new deps), then use them everywhere. Existing class names may stay; restyle through tokens.

| Component | Spec |
|---|---|
| **Card** | white, 1px `--line`, radius 16, `--shadow-card`. Header: title + optional subtitle (13 muted) left, one action right (link or small button). |
| **KpiTile** | label 13 muted + 40px pastel icon tile (radius 12) top row, value 30/700, footer: delta pill or short note or progress bar. Compact variant: icon left, label + 24px value right (Devices page). |
| **StatusPill** | 24px high, dot + text, soft bg. Variants ok/warn/bad/info/mute/violet. Text always present (not colour alone). |
| **Button** | primary (blue, soft blue glow), secondary (white, line), ghost, danger (red text). 40px, 32px small. Icon 16px left. Busy: spinner, keeps width, `aria-disabled`. |
| **Chips (filter)** | 34px pills with count badge; active = dark fill `--text`. |
| **Tabs (segmented)** | `--surface-3` track, radius 12, active tab white with small shadow. Used for page tabs and time ranges. |
| **DataTable** | head `--surface-2` 12/600 muted; rows 14px padding, hover tint; first column = icon/avatar + name + small sub-line; trailing chevron or ⋯ menu; footer with count + pager. Phone: rows become stacked cards. |
| **ListRow** | icon tile + title/sub + action button. Used for "Needs you", device mini-lists. |
| **ActivityFeed** | 32px round avatar (initials or icon tile) + sentence with bold names + time. |
| **Stepper** | numbered circles joined by a line; done = filled blue + check, current = blue ring. |
| **Disclosure** | inset box `--surface-2`, icon + title + count pill, right side **"Show ⌄" / "Hide ⌃" in blue**. Fixes the Package details fold-out that looks empty today. |
| **Callout** | warn/info soft background, icon, bold first sentence. |
| **EmptyState** | icon tile, one line, one primary action. |
| **Charts** | hand-rolled SVG (no chart lib): area line with gradient fill, dashed grid, dark tooltip pill, legend pills. Bar strip for checks history. |
| **SearchBox** | pill, icon left, `/` shortcut hint. |
| **Modal** | white, radius 20, `--shadow-pop`, title 20/700, actions right. Confirm text field for typed device name stays. |

Icons: Lucide (already used), 18px in nav and tiles, 16px in buttons, stroke 2.

## 5. Layout and shell

- Sidebar 248px white, right border. Brand mark = blue rounded square. Nav item 40px, radius 10; active = `--primary-soft` bg, blue text and icon, count badge turns blue. Footer card: support links.
- Top bar 68px on the canvas (no white bar): search pill (filters devices/clients and jumps to pages), theme toggle, bell with red dot when "Needs you" > 0, account pill (avatar, name, role, menu: Password, Sign out).
- Content max 1400px, padding 8/32/40. Page header: breadcrumb (13 muted), h1, one-line subtitle, actions right (max one primary).
- Grids: KPI row 4 columns; main rows 2:1. Breakpoints: ≤1100 KPI 2 columns and 2:1 stacks; ≤760 sidebar becomes the existing phone bottom bar, tables become cards.

## 6. Page plan

| Page | v2 layout |
|---|---|
| Home | Greeting h1 + "N things need you". KPIs: Devices, Online x/y, Wi-Fi clients, Data today (Usage; hide tile until B1c data exists). Row: Network usage chart (24h/7d/30d) · Needs you list. Row: Your devices table (status, clients, load bar, firmware) · Recent activity feed. Checks summary moves to device page. |
| Devices | Compact KPIs (Total, Online, Changed outside, Update available). Table card: filter chips, search, role filter, columns Device/Role/Status/IP/Clients/Firmware (+Update pill)/Last backup/⋯. |
| Device | Header card: big icon tile, name, status + role pills, model · IP · release · uptime, actions Back up now, Run check, ⋯. Segmented tabs Overview/Settings/Wi-Fi/Backups/Updates. Overview: KPIs CPU load, Memory, Clients, Signal; Connected clients table; Details key-value card; Checks 24h bar strip. |
| Updates | Header tabs "Update a device" / "Update plans & software". Stepper card. Plan card: 3 mini stats, Package details Disclosure, warn Callout (downtime, clients reconnect, Wi-Fi names unchanged), Back / Next. Side card: devices with Latest/In plan/Waiting pills. |
| Usage (B1c) | Built directly in v2: range tabs, area chart, per-device table with bars, top clients. |
| Map | Canvas stays; wrap tools in a Card header (Edit map, legend pills); "Who is where" becomes a ListRow card. |
| Wi-Fi | Cards per network (SSID, bands pills, clients), roaming and guest cards below; RADIUS steps use Stepper. |
| Addresses | Table + KPIs (used/free per range bar). |
| People | Table with avatars and role pills; invite as primary action. |
| Activity | Full-width ActivityFeed grouped by day, filter chips. |
| Settings editor, modals, login | Restyle only through tokens and Card/Modal; login = centered card on canvas with brand mark. |

## 7. PR slices (Sonnet, in order)

Each slice: one PR, `npm run build` green, before/after screenshots at 1440 and 390 wide in demo mode (`VITE_DEMO=1`), no feature removed, plan.md 6b line updated. No Opus review needed (styling only); Updates slice keeps the typed-name confirm untouched.

| # | Slice | Done when |
|---|---|---|
| U1 | **Tokenize colours**: replace hard-coded colours in `styles.css`, `theme.css`, `settings.css` and inline styles with tokens; values = today's dark palette. | Screenshots identical; `grep -E '#[0-9a-fA-F]{3,8}'` only in the token block. |
| U2 | **Light palette + font + toggle**: light token block as default, dark under `[data-theme=dark]`, toggle in top bar, Plus Jakarta Sans, drop DM Sans/Space Grotesk. | Every page readable in both themes; AA contrast spot-checked. |
| U3 | **UI kit**: `components/ui/` Card, KpiTile, StatusPill, Button, Chips, Tabs, DataTable shell, ListRow, Feed, Stepper, Disclosure, Callout, EmptyState. Use Disclosure for Package details. | Package details shows "Show ⌄". Kit used by at least that one place. |
| U4 | **Shell**: grouped sidebar (D5), top bar (D6) with search, bell, account menu; breadcrumb page header. | Old URLs work; phone bar unchanged. |
| U5 | **Home** per mock. | Matches `home.html`; Usage tile hidden without data. |
| U6 | **Devices list** per mock. | Filters and search work; phone cards. |
| U7 | **Device page** header + tabs + Overview. | Matches `device.html`. |
| U8 | **Updates** stepper, plan card, side list. | Matches `updates.html`; flash confirm unchanged. |
| U9 | **Wi-Fi, Addresses, People, Activity** restyle with the kit. | No raw old card styles left on these pages. |
| U10 | **Map, settings editor, modals, login** restyle. | Same. |
| U11 | **Cleanup + phone pass**: delete dead CSS made unused by U1-U10, check 390px, focus rings, dark theme pass. | CSS smaller than today; no horizontal scroll at 390px. |

B1c Usage page: build in v2 style if U3 has merged, else restyle in U9.

## 8. Rules for implementers

- Read this file and the mock HTML before each slice; copy values from `mock.css`, not from screenshots.
- Tokens only; no new colours. Add a token here first if one is truly missing.
- No new dependencies except the font package in U2. No chart library.
- One primary button per view. Buttons name the action ("Back up now", not "Submit").
- Say "device", never "router" in generic text.
