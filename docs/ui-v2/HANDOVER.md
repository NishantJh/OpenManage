# UI v2 handover (for the agent that builds a slice)

Status: design approved and merged 2026-11-09. U0-U13 are built (2026-11-10). Remaining: a real-device UI check and a public `COMMERCIAL.md` for the sidebar link. The slice process below is for future UI work; do not start a new slice without Nishant assigning it.

## Read first
1. [design-system.md](design-system.md): decisions, flow audit (F1-F11), tokens, components, page plan, future-feature homes, slices U0-U13.
2. The mock for your page: `home.html`, `devices.html`, `device.html`, `firmware.html`, `wifi.html`. Shared: `mock.css` (all tokens), `shell.js` (sidebar + top bar), `icons.js` (Lucide icons, ISC).
3. Repo rules: AGENTS.md, CODEQUALITY.md, plan.md 6b.

Screenshots of the mocks: project files `designs/ui-v2/*.png` (2x).

## View the mocks
Open the HTML in a browser. The font loads from `docs/ui-v2/fonts/pjs-{400,500,600,700}.woff2`, which is not committed; without it the mocks fall back to the system font. To get it: `npm i @fontsource/plus-jakarta-sans` anywhere, then copy `files/plus-jakarta-sans-latin-<w>-normal.woff2` to `fonts/pjs-<w>.woff2` (keep that folder out of Git).

## One slice = one thread = one PR
- Model: Sonnet. No Opus review (styling/layout only). Do not touch the firmware typed-name confirm.
- Order: U0 first (demo data fix), then U1, U2 ... Each slice assumes the previous ones merged.
- Branch from latest main. Run `cd web && npm ci && npm run build`.
- Before/after screenshots at 1440 and 390 px wide with `VITE_DEMO=1 npm run dev`; attach to the PR.
- No feature removed. Moving is fine; old URLs must keep working.
- Update the plan.md 6b line (mark the slice done) in the same PR.
- Ask Nishant before merging (not docs-only).

## Prompt template for a slice thread
> Build UI v2 slice U<n> (<name>) for OpenManage. Read docs/ui-v2/HANDOVER.md and design-system.md section 8 row U<n>, plus the matching mock. Sonnet, one PR, screenshots before/after, plan.md 6b updated. Caveman replies.

## Known facts
- App Settings route is `/preferences` (D9). `/settings` and `/settings/<id>` stay the device settings picker and tab; `/backups` stays device backups. Use the `settings` nav key for `/preferences` and rename the existing `/settings` page key (for example `deviceSettings`) in `nav.ts`; `useDeviceRoute` keeps `/settings/<id>`.
- Themes: light is the default; dark is `[data-theme="dark"]`, set by the top-bar toggle and saved as `om_theme` in localStorage. Everyone uses Plus Jakarta Sans (`@fontsource/plus-jakarta-sans`). Colours come from the token blocks in `theme.css`; `styles.css` has no literals.
- Demo mode renders every page and tab (U0 merged 2026-11-09). The crash came from the desired package set (`/api/devices/{id}/package-set`), not package sources.
- Nav source: `web/src/nav.ts` (sections) and `components/Sidebar.tsx`. Device tabs: `components/DevicePage.tsx`. Wi-Fi tabs: `components/WifiPage.tsx`.
- Package details already uses an expandable section with a hint (#273); the kit Disclosure (U3) should reuse that behaviour.
