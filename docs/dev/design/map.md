# Map: floor plan, walls, doors, and Wi-Fi reach

Floor plan with rooms, walls, doors, floors, and the Wi-Fi reach estimate. Also covers the map items M1-M6 and the AP-to-AP readings. User page: [map](../../features/map.md).

Status: built and live: WD1, WD2, WD3, WD4, WD5, WD6, M1-M6. Lab L17 (WD4 on a real AP) passed.

## Rules

- The reach result is always labelled "estimate". The UI says it is not a measurement. Legend: "Estimate from your walls and doors. Checked against N readings." or "Using typical values."
- Rays and the fit use the straight line. The grid adds diffraction and wall reflections. The estimate stays pessimistic behind closed doors and optimistic in long rooms with furniture.
- One floor at a time, unless "Show reach from other floors" is on (WD6).
- Accuracy limits to show: Wi-Fi swings 5-8 dB moment to moment; one door is 3-18 dB, so metal doors matter most; table losses are typical, and the fit's `k` corrects the average, not one bad wall; furniture, fridges, mirrors, and aquariums are not modelled. In a calibrated home expect the Good edge within about 2-3 m, worse without calibration.
- The reach is computed on request by the server from the store, never in the UI. The UI draws what it receives. Nothing derived is stored.
- Plan data is one JSON document, `floor_plan`. No migration. Old plans are read and rewritten on the next save.

## Map items M1-M6 (built)

| id | Item |
| --- | --- |
| M1 | Tracking settings popover: start-aligned, flips inside the viewport, no card clip |
| M2 | Walls tab: bulk "All walls" apply per floor (confirm count, one save and undo); "New rooms start as" (`default_wall`) |
| M3 | Reach drawn as three disjoint, colour-blind-safe bands: Strong (green), Good (amber), Weak (red-orange with hatch); plain legend meanings in place of dBm; dBm only in hover text |
| M4 | Shared walls: editing one room side updates the touching room in one save; open internal joins are marked |
| M5 | Doors: a `doors` list, placed on a wall with the Door tool; material and open or closed state (see WD1) |
| M6 | L-shaped rooms: touching parts on one floor share a `group` id ("Join into one room", "Split"); one outline, label, summed area, and reach band chip |

Floors: a `floors` list in `floor_plan`. Rooms, placements, and doors carry an optional `floor` id. Floor tabs in the page header, with add, rename, and remove (admin). An old plan reads as one ground floor.

Plan fields: `floors`, rooms and `group`, placements (including optional `room_id` naming which room owns a wall-mounted AP), `doors`, `walls` (free walls), `loss_overrides`, per-floor `slab`, `default_wall`, and a material per room side. Stored in device-data section 8.

Reach calculation (`cmd/openmanage/reach.go`): returns both backward-compatible per-AP radial `rays` and a bounded 2D signal `grid` (`<= 2500` cells, scaled step `>= 0.4 m`, `< 100 KB` JSON; a big plan gets a coarser step, never no grid) with wall reflections and multi-hop dominant-path diffraction through open doors, open walls, and grouped-room joins (each AP uses its 128 nearest vertices within 20 m, with shared per-estimate vertex visibility and free-space upper-bound pruning). The fit, per-AP P0 nudge and AP-to-AP links measure from that same RF origin, not the raw on-wall point (the raw point skipped the AP's own mounting wall for the room behind it and inflated the fitted exponent). Wall-mounted APs use `room_id` to nudge the RF origin slightly inside their owning room so they never attenuate through their own mounting wall; a room containing an AP uses the median sample if a far corner dips to Weak so an AP's own room is never falsely labelled Weak. The radial ray cap is the model maximum (40 m), not the plan extent, so a small plan still reports distinct Strong, Good and Weak distances.

## How it works

### Reach model (WD1, WD3)

`RSSI(d) = P0 - 10 * n * log10(d) - sum(wall and door loss on the straight line)`.

- 72 rays per AP per band. Each ray ends at the Strong, Good, or Weak floor: -65, -75, -82 dBm.
- Fixed `n = 2.2`. `P0` is -35 dBm on 2.4 GHz and -40 dBm on 5 GHz. Room calibration nudges `P0` by the median error, clamped to plus or minus 8 dB.
- Losses (2.4 / 5 GHz): open 0/0, glass 2/3, drywall 3/5, wood 4/6, brick 6/10, coated glass 10/18, concrete 10/16, metal 20/30. Metal caps any ray. Shared edges keep the stronger side.
- Slanted crossings: each wall costs `loss / max(cos a, 0.35)`, where `a` is the angle between the line and the wall normal. A 16 dB wall crossed at 60 degrees costs 32 dB; a perpendicular crossing keeps the table loss. Rays, grid, nudge, fit, and AP-to-AP links share this one function (`wallCrossings`).
- Diffraction (grid only): multi-hop dominant-path graph over opening midpoints and jamb/corner vertices offset 0.15 m into open space (up to 128 nearest vertices within 20 m per AP; vertex-to-vertex visibility cached once per estimate, allowing hops with at most 6 dB wall loss). Dijkstra from the AP origin prices each path by unfolded distance, wall loss, and `5 + 10 log10(1 + 2 phi / pi)` dB (`knifeEdgeLoss`) per bend (5 dB straight through, about 8 dB at 90 degrees). Each cell takes the strongest of direct line-of-sight and all visible vertices. Plans with no openings have an empty graph and match direct-only.
- Reflections (grid only, `reach_reflect.go`): rays leave each AP and split at every wall into a transmitted and a mirrored (specular) ray, up to 2 bounces. Bounce loss is the Fresnel reflection (mean of both polarisations) at that angle, from the ITU-R P.2040-3 Table 3 permittivity and conductivity of the material; metal and coated glass reflect almost all, open walls and open doors nothing. A cell takes a bounced path only when it is stronger than the direct and diffracted ones, so bounces never exceed open-air signal. Path powers are not added: the typical `n` and wall losses already average the echoes. In test plans the second bounce already changes nothing visible. 720-1440 rays per AP; adds about 0.1-0.4 s on a 60-room plan.
- Doors: a span on one room side. A ray through the span uses the door loss instead of the wall loss. Material `none`, `wood`, `solid_wood`, `glass`, or `metal`; state `open` or `closed`. Closed loss: none 0/0, wood 3/4, solid wood 5/7, glass 2/3, metal or fire 12/18. Open is always 0/0. A new door is wood and open. Unknown material or state is rejected on write.
- Calibrated fit (WD3): least squares on `r = P0 - 10 n log10(d) - k W + error`. Bounds: `P0` plus or minus 8 dB, `n` 1.8-2.8 (walls are explicit), `k` 0.5-2.0. Fit level by data: 0 points, defaults; 1-2, `P0` only; 3-5, `P0` and `n`; 6 or more with walls both on and off the path, `P0`, `n`, and `k`. Computed on read. The response carries `fit`. Under 3 points: "Using typical values". Door readings with a changing door state get half weight. `k` scales all materials together.

### Free walls and overrides (WD5)

- `walls` holds lines that are not room edges, with ends and a material. The Wall tool uses the `W` key. Doors stay on room sides.
- Expert loss table per material and band in `loss_overrides`, clamped 0-40 dB, with reset.

### Between floors (WD6)

Optional `slab` per floor: concrete 15/20 dB (default), or wood 6/9. `GET /api/floor-plan/reach?cross_floor=1` adds the APs one floor up and down, each starting `slab` dB lower, using horizontal distance only. Off by default.

### AP-to-AP readings (WD4, `ap_readings.go`)

- Store buckets: `wifi / own BSSID` (each radio's address and band) and `wifi / neighbour reading` (BSSID, band, signal, age; no SSID; strongest 200 per AP). Each read replaces the set.
- Read: `POST /api/floor-plan/reach/readings`, one AP at a time. Passive by default: `iw dev <if> scan dump`, which moves no radio. `{"scan": true}` is the opt-in active scan, once per phy, only when the station dump is readable and empty. Radios with clients are skipped as `busy`. Clients are never disconnected.
- Match: each heard BSSID maps to a placed AP through the stored own addresses. Readings older than 7 days are dropped.
- Fit: each unordered AP pair adds one point to the fit, next to the room readings.
- UI: Expert > Walls > "Read AP signals". An unticked "Also scan for a fresh list" box. One plain line per AP. Disabled with fewer than two placed APs or without edit rights. Hidden in Simple.
- Limit: the reading is the beacon level at the hearing AP, so transmit power and antenna differences sit in the error.

## UI (Simple and Expert)

- Simple: door inspector with "What is it made of?" (Wood, Heavy wood, Glass, Metal or fire door, No door) and "Right now" (Open, Closed). Click a door in view mode to flip it; the range redraws. Walls tab chips: "Tinted glass" and "Metal", with hints "blocks a little / some / a lot".
- Expert: editable loss table, fit card (`P0`, `n`, `k`, RMSE, points, "Use typical values"), free-wall tool, Read AP signals card.
- Mockups come first (1440 and 390 widths, light and dark, Simple and Expert, a stress plan of 40 rooms and 30 doors): [ui-v3 map mockups](../../mockups/ui-v3/html/map-walls.html).

## Open work

None.

## Decisions

1. New door: wood, open.
2. No "varies" state. The user flips each door open or closed on the map, and the range redraws.
3. Free walls (WD5) and floor-to-floor (WD6) are in scope.
4. The fit is computed on read and never stored.
5. The estimate is always labelled. Per-material fitting is not planned: a home has too few readings.
