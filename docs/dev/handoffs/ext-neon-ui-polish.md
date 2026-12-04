# Tasks for Neon: UI polish, audit leftovers (2026-12-03)

Written against `main` (8ed78f33, after #941 and #943). P6-P9 added 2026-12-03 per Nishant. Source: `designs/ui-v3/audit-all/guard-findings-all-pages.txt` (134 findings, 390/1000/1440, light+dark, Simple+Expert stress).
Excluded (other threads own them): page-stack and table gaps ("Fix uneven gaps between cards app-wide"); Roaming advisor lists ("Polish Roaming advisor page").

Verified open in code on `main`. Re-check each with the layout guard before you start; drop any that is gone.

## Rules
- One PR per area (ids P1-P5 below). Branch `ext/<area>`, draft PR, title `[ext] ...`. Never self-merge.
- One commit per task.
- UI RULE: each PR has a real mockup | build side-by-side at 1440 and 390, light and dark, Simple and Expert, stress demo. Save to `designs/ui-v3/<slice>/`. Keep an empty "Differs from mockup" list. Mockup diffs are fixed, not accepted.
- GENERALIZE: a fix to one element applies to every similar element app-wide.
- Docs updated in place (not appended): `docs/dev/ui.md` mapping per `docs/dev/README.md`. One line in `plan.md`.
- Plain words, newbie-simple and expert-friendly. No "claude" in branch names.

## P1. Home hero and KPI tiles (web)
- `web/src/components/HomeHero.tsx:19` headline ("Your network is up. # things need you.") overlaps its count span at 390, 1000, 1440 stress.
- `web/src/styles.css:5619` `.attn-title` (flex 1 1 100%) overlaps `.ui-kpi-value` tiles at 390 and 1000 (`AttentionCard.tsx:246,266`). Also `small` "It runs #.#.#…" overlaps KPI value and `Garage AP` pill at 1000.
- `AttentionCard.tsx:279` "Hide for 7 days" overlaps KPI value / label at 390 and 1000.
- `web/src/components/Home.tsx:826` "Peak … in one hour" overlaps KPI label at 390.
- `Home.tsx:654,684` "Connected to your access points" overlaps `ui-pill` at 390.
- Fix: attention rows and KPI tiles stack on narrow widths, no shared line. Button and pill get `flex-shrink: 0`; text gets `min-width: 0`.
- Done when: layout guard shows zero overlap for `/` at 390, 1000, 1440, light and dark, Simple and Expert stress.

## P2. Usage device rows (web)
- `web/src/styles.css:3566` `.usage-device-meta` is `nowrap`, overlaps `ui-pill` "Online" at all widths (`Usage.tsx:333`).
- Already fixed: ellipsis now has `title` (`Usage.tsx:333`). Do not redo.
- Fix: `.usage-device-title` gets `min-width: 0`; meta truncates with ellipsis; pill `flex-shrink: 0`.
- Done when: guard shows no overlap on `/usage` at 390, 1000, 1440; no "ellipsis without title" finding.

## P3. Form fields and help text (web)
- `web/src/components/ui/ui.css:216` `.ui-field-help` overlaps `.ui-field-label` "Applies to" on Preferences and People > Settings at 1440 (`SharedWifiSettings.tsx:255` shows the help text pattern).
- `.ui-field-help` wraps narrow at 390 and 1000 on the same pages.
- `web/src/components/DesiredPackageSet.tsx:280` "Firmware defaults to remove" label wraps narrow at 1000 on Firmware > Software and Packages.
- `/preferences [Notifications]` has sideways scroll at 390 (light and dark). Find the component on that tab; fix the overflow, do not hide it.
- Fix: help text sits below label with its own line; labels `min-width: 0`; no horizontal overflow on any tab.
- Done when: guard shows no overlap and no sideways scroll on Preferences and People at 390, 1000, 1440.

## P4. Floor plan and attention text (web)
- `web/src/components/RoomPresence.tsx:63` subtitle overlaps the summary "Only Upstairs AP hears this" on `/floor-plan` at 1440 (Simple and Expert, light and dark).
- Fix: summary and subtitle in separate rows; subtitle wraps under summary.
- Done when: guard clean on `/floor-plan` at 1440 and 390.

## P5. Narrow wraps in lists (web)
- Demo names wrap narrow on `/devices` and `/checks [Devices]` at 390 ("Basement workshop access point", "Top floor guest bedroom point"; source `web/src/demo.ts:2067`).
- Fix: name cell wraps at word boundary with `overflow-wrap: anywhere` only as fallback. Do NOT change demo data.
- Done when: guard shows no narrow-wrap finding on these pages at 390.

## P6. Settings Overview (web)
- Entry: `web/src/components/AppSettings.tsx` (tabs list line 30ff, General is the landing tab).
- Fix: every card on the landing tab gets one title inside its card, no duplicate banner, field help below label. Same rules as P3.
- Done when: guard clean on Settings General at 390, 1000, 1440, light and dark, Simple and Expert stress.

## P7. Settings Integrations (web)
- Entry: `AppSettings.tsx:35` tab `integrations`; cards in `HomeAssistantSettings.tsx`, `ChatDestinations.tsx`.
- Fix: one card per service, same status pill spot, same button placement. Labels and help follow P3. Wording pass in `web/src/ui/labels.ts`.
- Done when: guard clean on Settings > Integrations at 390, 1000, 1440; mockup | build pair.

## P8. Addresses Reservations (web)
- Entry: `web/src/components/Ipam.tsx:71` tab `reservations`; form in `IpamReservations.tsx`.
- Fix: table and form do not overlap at 1000; form fields align (P3); narrow wraps in MAC/name cells fixed with word-wrap, not truncation.
- Done when: guard clean on Addresses > Reservations at 390, 1000, 1440; mockup | build pair.

## P9. Wi-Fi Channels page (web)
- Entry: `web/src/components/WifiPage.tsx:30` tab `channels`; `AutoChannel.tsx` holds the auto-channel card.
- Split: Roaming thread owns only the shared findings-list component. Neon does the rest of the page (headers, cards, field help, overlaps).
- Done when: guard clean on Wi-Fi > Channels at 390, 1000, 1440; findings list left to the Roaming thread.

## Out of scope for this handoff
- Gaps between cards (other thread).
- Shared findings-list component on Channels (Roaming thread).
- Roaming advisor lists (other thread).
- Anything in `NetworkTopology*.tsx` (N3 owns it).

## Status
2026-12-03: written. 2026-12-04: P1-P5 merged; P6-P9 done by Claude (Neon never took them), shots in `designs/ui-v3/polish-p6-p9/`. Ask Claude before taking a fix that changes a held gate.
