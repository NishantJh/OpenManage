# NB4 UX12/UX15 leftovers (before | build)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) at `1440` and `390`, `light` (Simple) and `dark` (Expert), with `?stress`, for the 5 pages whose 390 px phone touch targets were fixed:

- `addresses`: `/addresses?tab=addresses&stress` — `.ui-input` search box reaches 44 px phone height (`theme.css` `@media (max-width: 760px)`).
- `connections`: `/network?stress` — `.port-note` buttons (`Add note…`, `Living room TV`) reach 44 px phone touch height (`styles.css` `@media (max-width: 760px)`).
- `device-settings-firewall`: `/settings/d2?page=firewall&stress` — `.ui-switch > button` toggles reach 44×44 phone touch size (`ui.css` `@media (max-width: 760px)` placed after base `.ui-switch > button`).
- `map`: `/floor-plan?stress` — `.ui-switch > button` toggles reach 44×44 phone touch size (`ui.css`).
- `settings-schedules`: `/preferences?tab=schedules&stress` — `.ui-switch > button` toggles reach 44×44 phone touch size (`ui.css`).

Layout guard baseline shrunk from 96 to 76 findings (0 small-target, 0 banner/heading/repeated-sentence findings).

## Differs from mockup
(none)
