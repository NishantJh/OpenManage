# Map editor "Draw room" after floor plan image upload (before | build)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) for `/floor-plan?stress` in Edit mode after uploading a floor plan image and clicking **Draw room** at `1440` and `390`, `light` and `dark`, `Simple` and `Expert`:

- Verified on `fix/map-draw-room-after-image`: clicking **Draw room** (or pressing `R`, or selecting Door/Wall/Select) exits image `adjust`/`cropping` mode, clears `.adjusting`, applies `.drawing` crosshair cursor, highlights `.ui-btn-secondary.active` (`aria-pressed="true"`), updates the Inspector active-tool guidance (`"Drag on the map to draw a room."`), and prevents pan from hijacking room/wall drawing when zoomed in.

## Differs from mockup
(none)
