# P3: Form fields, help text, and Notifications polish (`before | build`)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) at `1440` and `390`, `light` (Simple / Expert) and `dark` (Expert), with `?stress`:

- `preferences`: `/preferences?stress` (`SharedWifiSettings`, `WifiFleetSettings`, `FleetSettings` unfolded) — `.ui-field-label` and `.ui-field-help` keep `min-width: 0` inside top-aligned single-column `.ui-field` grids (`ui.css`); `.form-grid` stacks to `minmax(0, 1fr)` on phones and does not override `.ui-field`.
- `notifications` & `notifications-botchats`: `/preferences?tab=notifications&stress` — destination rows stack cleanly at `390` with zero sideways scroll; expanding `"Family chat bot"` / `"Allowed chats"` (`BotChats`) now keeps `16 px` card side padding, preserves `.ui-field` grid layout inside `.chat-destinations .audit-section form`, and stacks `.form-row` to `minmax(0, 1fr)` at `<= 760 px`.
- `people`: `/preferences?tab=people&stress` (`nav.ts` `mergeLegacyPath` also merges `?stress`/`?expert` onto `/preferences?tab=people&...` instead of `?tab=people?...`).
- `software`: `/firmware/software?stress&expert` (`DesiredPackageSet`) — `.desired-set-fields` uses `repeat(2, minmax(0, 1fr))` and collapses to `minmax(0, 1fr)` at `<= 760 px`.

## Differs from mockup
(none)
