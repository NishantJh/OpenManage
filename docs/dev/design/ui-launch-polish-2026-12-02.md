# UI launch polish review (2026-12-02)

Opus review of the final UI gallery (530 shots, `designs/ui-v3/final-review-2026-12-02/` in project files), all pages and dialogs, 1440 light/dark and 390. One PR fixes the items marked Fixed. Open items are for a later slice.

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

## Open (later)

| # | Page | Issue | Suggested fix |
|---|------|-------|---------------|
| O1 | Guest Wi-Fi | Cards nested three deep (card > pass keys box > notice); empty "Guest passes" box very tall. | Flatten to one card with sections; compact `EmptyState`. |
| O2 | Addresses Overview | "Networks" and "Check my addresses" are bare sections, not cards, unlike other pages. | Wrap in `Card`. |
| O3 | Usage | "Tracking" and "Internet traffic" are bare sections; phone tables scroll with no cue. | `Card` + phone stacked rows. |
| O4 | Connections (phone) | Switch rows squeeze text into a narrow column beside pills and icons. | Stack meta under the name on phones. |
| O5 | Add access point wizard | Form column narrow with a wide empty area at 1440. | Widen form column to 560 px. |
| O6 | Device page | Settings tab uses a compact device header, Overview a large one. | One header size. |
