# Polish P2: Usage device rows (before | build)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) for `/usage?stress` at `1440` and `390`, `light` and `dark`, `Simple` and `Expert`.

- `origin/main` (`e6e984f0`) already had `min-width: 0` on `.usage-device-title` / `.usage-device-meta`, ellipsis truncation with `title` on `.usage-device-meta`, and `flex: none` on `.usage-device-head .ui-pill` (0 layout-guard findings on `/usage` across 390, 1000, 1440, light/dark, Simple/Expert, normal/stress).
- This polish constrains `.usage-device-title` (`flex: 1 1 auto; grid-template-columns: minmax(0, 1fr)`), wraps unbroken `.usage-device-name` tokens (`min-width: 0; overflow-wrap: anywhere`), uses kit `StatusPill` (`dot={false}`) with `flex-shrink: 0`, guards `.usage-devices` below 372 px (`minmax(min(340px, 100%), 1fr)`), and generalizes `overflow-wrap: anywhere` to similar device-row headers (`.live-flow-device-name`, `.network-switch-text`, `.rollout-device-row > label`, `.ui-device-name h1`).

## Differs from mockup
(none)
