# P4 Floor plan and RoomPresence UI polish (before | build)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) for `/floor-plan?stress` at `1440` and `390`, `light` and `dark`, `Simple` and `Expert`:

- Verified on `origin/main` and build that `RoomPresence.tsx` (`Time in rooms`) `subtitle` and `PlacementDetail.tsx` (`"Only … hears this"`) render in separate non-overlapping regions with 0 layout-guard findings on `/floor-plan` across `390`, `1000`, and `1440`.
- `PlacementDetail.tsx` wraps `<summary>` text in a flexible `<span>` (`min-width: 0`) and adds `title` on truncated AP name spans (`ellipsis without title` fix).
- `DeviceRow.tsx` adds `title` on the truncated `.fp-device-main small` subtitle line (`ellipsis without title` fix).
- `ui.css` / `styles.css` ensure `.ui-card-title` (`h2` + `p`), `.fp-side-head`, `.fp-cal-sum`, and `.fp-room-detail-head` wrap cleanly without overlap, and shift `.fp-stage:has(> .fp-crumb) > .fp-reach-legend` below the zoomed-room breadcrumb.

## Differs from mockup
(none)
