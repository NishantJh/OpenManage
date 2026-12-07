# Map room weak reach fix (before | build)

Side-by-side visual comparisons (`BEFORE` left | `BUILD` right) for `/floor-plan?stress` with Wi-Fi reach enabled at `1440` and `390`, `light` and `dark`, `Simple` and `Expert`:

- `BUILD` fixes false `Weak` reach badges on rooms containing an AP by insetting `groupReachBand` corner sample points inside room walls, ignoring origin-collinear wall self-hits in `rayHit`, and insetting newly placed APs from `r.y` by `WALL_INSET` in `placeDevice`.

## Differs from mockup
(none)
