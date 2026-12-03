# P1: Home hero and KPI tiles (before | build)

Side-by-side visual comparisons (`BEFORE (main)` left | `BUILD (P1)` right) at `1440`, `1000`, and `390`, `light` and `dark`, `Simple` and `Expert` with `?stress`:

- **Re-check on `origin/main`:** `ui-layout-guard.mjs` already reported 0 overlaps on `/` (390, 1000, 1440, light/dark, Simple/Expert stress) because `.ui-scroll-list` clips scrolled attention rows. Visually at `1000px`, `.home-hero` (`minmax(0, 1fr) minmax(0, 560px)`) squeezed the headline into 4 narrow lines with `1.24` line-height, and `.home-needs .ui-list-row` squeezed the 2-button `Note` row text to 176 px.
- **Generalized fixes (`ui.css`, `styles.css`):**
  - `.ui-btn` (except `.ui-btn-link` and `.ui-btn-tile`) and `.ui-pill` get `flex-shrink: 0`.
  - `.ui-list-row` wraps cleanly with `.ui-list-grow` (`flex: 1 1 220px; min-width: 0;`) and `.ui-list-row > .ui-cluster { flex-shrink: 0; max-width: 100%; }` so narrow cards (including 1000 px `Needs you`) wrap actions onto their own line instead of crushing text.
  - `.ui-kpi`, `.ui-kpi-top`, `.ui-kpi-label`, `.ui-kpi-value`, `.ui-kpi-foot` (`flex-wrap: wrap`), `.ui-kpi-foot > span`, `.ui-cluster > *`, `.ui-home-legend > span:last-child`, and `.home-wifi-kpi-foot` get `min-width: 0`.
  - `.home-hero-text { min-width: 0 }`, `.home-hero h2` uses `line-height: 1.28` (`span + span { margin-top: 4px }`), and `@media (max-width: 1100px)` balances `.home-hero` to `minmax(0, 1fr) minmax(0, 1.15fr)`.

## Differs from mockup
(none)
