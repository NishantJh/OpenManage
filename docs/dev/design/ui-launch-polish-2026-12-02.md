# UI launch polish review (2026-12-02)

Opus review of the final UI gallery (530 shots, `designs/ui-v3/final-review-2026-12-02/` in project files), all pages and dialogs, 1440 light/dark and 390. PR #928 fixes all items below. Mockup: `docs/mockups/ui-v3/html/launch-polish.html` (views: card folded/open, fold-out, select chip, sidebar footer); mockup|build crops in Library `designs/ui-v3/launch-polish/`.

## Fixed

| # | Page | Issue | Fix | Where |
|---|------|-------|-----|-------|
| P1 | All | Dropdown arrows mixed: text glyphs "Show ⌄ / Hide ⌃", a drawn ">" caret on the left of raw `<details>`, bare chevrons on selects, menus, Details. | One arrow (owner pick A): `Chevron` kit part, a chevron in a small round chip on the right that turns when open. Raw `<details>` draw the same chip with `summary::after`. Selects get a square chip. | `ui/kit.tsx` `Chevron`, `Disclosure`; `ui/ui.css` `.ui-chev`, `.ui-select-wrap > svg`; `theme.css` summary rules |
| P2 | Device settings (phone) | Section picker showed two arrows (left caret + right chevron). | Picker uses `Chevron`; summary `::after` skipped when a `Chevron` is inside. | `DeviceSettings.tsx`, `theme.css` |
| P3 | Settings, Device settings | "Technical details" and "Use another device as a template" fold-outs had no arrow, so they did not look clickable. | They now get the chip. | `theme.css` |
| P4 | All cards (phone) | Card header actions ("All devices", "All", "Open Usage", "All clients", "Refresh", "Add switch") dropped to their own row under the title. | Action stays top right; only a search box takes a full row. | `ui/ui.css` `.ui-card-action` |
| P5 | Addresses (phone) | Tab row wrapped to two rows. | Every tab row scrolls sideways on phones (was page tabs only). | `ui/ui.css` UX6 rule |
| P6 | Home | Customize Home: Hide checkbox sat above the row centre; phone arrows stretched full width. | Own tight action group, centred. | `Home.tsx`, `styles.css` |
| P7 | Home | 40-60 px gaps between cards from empty widget slots and a stray card margin. | Column gap only; empty widgets hidden. | `styles.css` |
| P8 | Wi-Fi (phone) | On-times and Password stacked full width. | Share one row. | `ui/ui.css` |
| P9 | Wi-Fi, Map, many | Link actions ("Take snapshot", "Calibrate next room", "Retry", "Edit anyway") looked like plain text. | Link buttons are primary-coloured by default; names in tables keep `linkTone="inherit"`. | `ui/kit.tsx` |
| P10 | Addresses | "Check my addresses" count glued to the title as a grey square. | Same count pill as tabs, spaced. | `IpamCheckQueue.tsx`, `ipam.css` |
| P11 | Guest Wi-Fi | Pass-key network read "Guestguest". | Name and network split with a gap. | `ui/ui.css` |
| P12 | VLAN plan (mesh) | "Backhaul band" and "Shared channel" labels printed twice; help text touched the next label. | One label; `ui-grid-2` (had no CSS) is a real 2-column grid. | `LinkByWifiCard.tsx`, `ui/ui.css` |
| P13 | Device > Run check | Health dialog showed internal ids ("health_detail", "ssh"), raw buttons and a "×" glyph. | Ids removed; kit `Button`s and X icon. | `HealthModal.tsx` |
| P14 | Settings > General | Time zone pair sat lower than its row; long "Protected management frames (802.11w)" label pushed its select down. | Pair aligns with sibling fields; label "802.11w mode". | `ui/ui.css` `.tz-input`, `WifiFleetSettings.tsx` |
| P15 | Device > Overview (phone) | Health tiles 2 + 1. | Three in one row. | `ui/ui.css` |
| P16 | Updates (phone) | One tall device card per row. | Two compact cards per row. | `styles.css` |
| P17 | Sidebar | Boxed lone collapse icon; tinted pink/blue Ko-fi and PayPal pills. | Quiet "Collapse sidebar" row; neutral support buttons with brand icons. | `Sidebar.tsx`, `ui/parts.css`, `styles.css` |
| P18 | Guest Wi-Fi | Cards nested three deep (card > pass-keys box > notice); empty "Guest passes" box very tall. | Flat sections in the one card, divider between them; compact empty state. | `ui/ui.css` `.guest-pass-*` |
| P19 | Addresses Overview | "Networks" and "Check my addresses" were bare sections, unlike other pages. | Both are `Card`s; the queue's start button is the card action. | `Ipam.tsx`, `IpamCheckQueue.tsx` |
| P20 | Usage | "Tracking", "Internet traffic" and the two top-device tables were bare sections. | `Card`s with the time range and Turn off as card actions. "By device and port" stays a heading over its device cards (no card in card). | `Usage.tsx`, `ui/ui.css` |
| P21 | Connections (phone) | Switch rows squeezed the name and lines into a narrow column. | Text takes the full width; AP count and edit/remove sit on one row under it. | `styles.css` `.network-switch-row` |
| P22 | All pages | Gaps between stacked blocks ranged 0-41 px (Home, device tools, Software, Extra packages, Addresses, Guest Wi-Fi, Connections, Usage, Settings pages, Wi-Fi advanced). | One `--page-gap` 20 px (16 phone); page containers own it, children lose their margins; stacked fold-outs in a card 8 px. | `ui/ui.css` page rhythm, `styles.css`, `settings.css` |
| P23 | Sidebar (Expert) | Boxed Pinned disclosure with a "0" count, boxed support card. | Quiet "Pin to sidebar" row in the footer like "Collapse sidebar"; support unboxed (one line + two buttons); rail hides pinned copies. | `Sidebar.tsx`, `ui/parts.css` |
| P24 | Home + optional cards | Customize Home and other "decide later" cards were always open. | `Card collapsible` (folded by default, state kept): Customize Home (now last on Home), Wi-Fi fleet settings, Wi-Fi mesh link, Watchcat, HTTPS certificate, IGMP snooping, Shared Wi-Fi settings, AP speed test. | `ui/kit.tsx` `Card`, `ui/ui.css` `.ui-card-fold` |

## Checked, no change

| # | Page | Note |
|---|------|------|
| N1 | Add access point wizard | Form column is already 560 px at 1440; it looked narrow only in the scaled gallery shot. |
| N2 | Device page | Settings tab keeps the compact header on purpose (settings mockup), so the editor starts higher. |
