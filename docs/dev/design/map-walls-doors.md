# Map reach: door state, more materials, calibrated wall loss

Status: built 2026-12-02 (one draft PR): WD1, WD2, WD3, WD5, WD6. WD4 built 2026-12-02 (separate draft PR on top). Written 2026-12-02. Extends the built reach estimate (UX10c, M4-M6). As-built map items: [ui-redesign.md](../ui-redesign.md) items 5-9. Older calibration idea: project file `designs/ap-range-estimation.md`.

## 1. Goal

Make the map's Wi-Fi reach closer to real life in homes with doors that are open by day and shut at night, metal or fire doors, and thick or coated walls. Keep it newbie-simple: draw, pick a material, done. Experts can tune numbers.

## 2. What exists (built)

- Model (`cmd/openmanage/reach.go`): `RSSI(d) = P0 - 10 * n * log10(d) - sum(wall and door loss on the straight line)`. 72 rays per AP and band, each ends at the Strong / Good / Weak floor (-65 / -75 / -82 dBm; lab: -73 dBm phone got 136 Mbit/s, so Good not Weak, `coverage.go`).
- Fixed constants: `n = 2.2`, `P0` -35 dBm (2.4 GHz) and -40 dBm (5 GHz). Room calibration samples (client signals per room, `wifi_calibration.go`) nudge `P0` by the median error, clamped to +/-8 dB.
- Walls: one material per room side (`floorWalls`): open 0/0, glass 2/3, drywall 3/5, wood 4/6, brick 6/10, concrete 10/16 dB (2.4 / 5 GHz). Shared edges keep the stronger side.
- Doors (M5, `floorDoor`): a span on one room side. Kinds: `doorway` 0/0, `door` (wood) 3/4, `glass` 2/3. A ray through the span uses the door loss instead of the wall loss.
- One floor at a time: no loss or reach across floors.

## 3. Gaps

1. No open/closed state. `door` is always a closed wood door; `doorway` is always open. A user cannot say "this door is usually shut".
2. Door material list is short: no metal, fire, or solid-core door.
3. Wall list lacks metal (lift shafts, cabinets, foil insulation) and coated / low-E glass, which block far more than clear glass.
4. Loss numbers are textbook values, never checked against the building. `n` is fixed; only `P0` is nudged, and only when someone ran room calibration.
5. Walls only follow room rectangles. A free-standing wall or a partition inside a room cannot be drawn.
6. Floors do not leak into each other.

## 4. Design

### 4.1 Door state and material (gaps 1, 2)

Split the door's `kind` into two fields; keep `kind` readable for old plans.

| Field | Values | Default | Old plan maps to |
| --- | --- | --- | --- |
| `material` | `none` (doorway), `wood`, `solid_wood`, `glass`, `metal` | `wood` | `doorway` -> `none`, `door` -> `wood`, `glass` -> `glass` |
| `state` | `open`, `closed` | `open` for a new door; old plans keep their loss (`doorway` -> `open`, else `closed`) | see left |

Loss per crossing (dB, 2.4 / 5 GHz), typical published ranges rounded down to one value:

| Material | Closed | Open |
| --- | --- | --- |
| none (doorway) | 0 / 0 | 0 / 0 |
| wood (hollow core) | 3 / 4 | 0 / 0 |
| solid_wood | 5 / 7 | 0 / 0 |
| glass (clear) | 2 / 3 | 0 / 0 |
| metal / fire door | 12 / 18 | 0 / 0 |

- `open`: the span is treated as a doorway (0 dB). The door leaf can still shadow a corner; we ignore that (section 6).
- No third "changes" state (owner decision). A door that moves through the day is set to whatever it is now: the user toggles each door open / closed right on the map (click the door in view mode) and the reach redraws at once (the toggle saves the plan and the map reads the estimate again).
- Validation on write rejects an unknown material or state (a door with only `kind` is converted on write), like `wallMaterialKnown` today. No DB migration: the plan is one JSON document; old `kind` is read and rewritten on the next save.

### 4.2 More wall materials (gap 3)

Add to `wallMaterials` (rank order kept: stronger later, so shared edges still pick the stronger):

| Material | 2.4 / 5 GHz | Plain label |
| --- | --- | --- |
| `coated_glass` | 10 / 18 | "Tinted or energy-saving glass" |
| `metal` | 20 / 30 | "Metal (lift, cabinet, foil)" |

`metal` caps any ray: after a metal crossing the ray is almost always past the Weak floor, which matches real life.

### 4.3 Calibrate losses to the building (gap 4)

Today only `P0` moves. Add a fit that also moves `n` and one wall-loss scale per band, from two data sources already in reach or designed:

1. Room calibration samples (built): client signal per AP per room.
2. AP-to-AP signal (designed in `ap-range-estimation.md`, not built): each AP's neighbour scan or 802.11k beacon report, mapped to placed APs by BSSID. Both APs have known positions, so each pair is a clean data point.

Per band, for every data point `i` with distance `d_i`, measured RSSI `r_i` and summed table loss `W_i` on the straight path:

`r_i = P0 - 10 * n * log10(d_i) - k * W_i + error`

Fit by least squares with bounds: `P0` within +/-8 dB of the default, `n` in 1.8-3.5, `k` (wall scale) in 0.5-2.0. Fit only what the data supports:

| Data points per band | Fit |
| --- | --- |
| 0 | Defaults (today) |
| 1-2 | `P0` only (today's nudge) |
| 3-5 | `P0` and `n` |
| 6+, and at least 2 with walls on the path and 2 without | `P0`, `n` and `k` |

- Computed on read (pure, cheap, no new storage); the reach response carries `fit` (`level`, `points`, `rmse_db`, `p0`, `n`, `k`). A point is one access point and one room with readings; the fit is shared by all access points of the band (with 1-2 points, P0 is still tuned per access point).
- Show quality: "Checked against 7 readings, typical error 5 dB" (Expert shows `n`, `k`, RMSE). Below 3 points: "Using typical values".
- `k` scales all materials together. Per-material fitting needs many more readings than a home has; not planned.
- Data points measured with a door in `varies` state are noisy: give them half weight.

### 4.4 Free walls (gap 5)

Add `walls: [{id, floor, x1, y1, x2, y2, material}]` to the plan for lines not on a room edge. The reach code already works on line segments (`reachWall`), so this is a data and editor change only. Doors stay on room sides in this round.

### 4.5 Between floors (gap 6) (built)

Optional `slab` per floor (`concrete` default, 15 / 20 dB; `wood`, 6 / 9 dB) describes the floor between that storey and the one above. `GET /api/floor-plan/reach?cross_floor=1` also returns the access points of the floors directly above and below, each starting `slab` dB lower (the lower floor's slab), using horizontal distance only and this floor's walls; they carry `other_floor`, `floor`, `x`, `y`. Off by default ("Show reach from other floors" switch on the map), because floor-to-floor is the least accurate part. Slab type is set in Walls > Expert.

## 5. UI

Simple (default):

- Door tool as today. Inspector for a door: two pickers, "What is it made of?" (Wood, Heavy wood, Glass, Metal or fire door, No door) and "Right now" (Open, Closed).
- Door drawing: closed door = solid leaf across the gap; open = leaf swung 90 degrees, dashed. Click a door on the map (view mode) to flip it open / closed; the range redraws.
- Walls tab: two new chips, "Tinted glass" and "Metal". Plain hint under each material: "blocks a little / some / a lot".
- Map legend line: "Estimate from your walls and doors. Checked against N readings." or "Using typical values."

Expert:

- Loss table per material and band, editable (stored as `loss_overrides` in the plan JSON, reset button). Server clamps 0-40 dB.
- Fit card: `P0`, `n`, `k`, RMSE, points used, with "Use typical values" to ignore the fit.
- Free-wall tool (`W` key): draw a line, pick a material.

Mockups first per the UI rule: `docs/mockups/ui-v3/html/map-walls.html` (side-by-sides in the Library `designs/ui-v3/map-walls/`) (1440 + 390, light + dark, Simple + Expert, stress plan with 40 rooms and 30 doors).

## 6. Accuracy limits (say these in the UI and docs)

- Wi-Fi signal swings 5-8 dB moment to moment (people, phone angle, hand on the phone). One door is 3-18 dB. So door state matters most for metal doors; a wood door moves the Good edge by about a metre or two.
- Straight-line only. Real signal also bends round door frames and reflects down corridors, so the estimate is pessimistic behind closed doors and optimistic in long rooms with furniture.
- Table losses are typical values; real walls vary a lot (wet plaster, rebar, foil). The fit's `k` corrects the average, not one bad wall.
- Furniture, fridges, mirrors and aquariums are not modelled.
- Expect the Good edge within roughly 2-3 m in a calibrated home, worse without calibration. Always labelled "Estimate, not a measurement".

## 7. Slices

| Slice | What | Done when |
| --- | --- | --- |
| WD1 | Backend: door `material` + `state`, old `kind` mapping, new wall materials, loss table, validation, view param `cross_floor=1` stays WD6; no doors view param (dropped with `varies`) | Unit tests: old plan gives same rays; metal door cuts ray; open = doorway |
| WD2 | UI: Inspector door pickers, door drawing, wall chips, click-to-toggle door on the map, legend text | Mockup side-by-side, empty "Differs from mockup" list |
| WD3 | Fit: least-squares `P0`/`n`/`k` from room samples, bounds, quality text | Synthetic tests recover known `n` and `k` within 10 percent |
| WD4 | AP-to-AP readings feed the fit (built: `ap_readings.go`, passive read first, opt-in scan) | Lab shim canned scan maps BSSIDs and changes the fit |
| WD5 | Expert loss overrides + free-wall tool | Overrides clamp and reset; free wall blocks rays |
| WD6 | Floor-to-floor loss (optional) | Off by default; tests for one floor up/down |

WD1-WD3 need no device and can land any time. WD4 needs a real AP for the RF check (lab step L17). Docs to update per slice: `ui-redesign.md` item 7, `ui.md` Map, `device-data.md` section 8 (plan JSON fields).

## 8. Decisions (2026-12-02, owner)

1. New door: `wood` + `open`.
2. No `varies`. The user flips each door open / closed on the map; range redraws live.
3. WD5 (free walls, overrides) and WD6 (between floors) are in v1.

## 9. WD4: AP-to-AP readings (built)

As built (`cmd/openmanage/ap_readings.go`):

1. **Store buckets** (device-data section 9): `wifi / own BSSID` (each radio interface's address and band) and `wifi / neighbour reading` (BSSID, band, signal, age; no SSID; strongest 200 per AP; volatile, so no change rows). Both are replaced as a set by each read.
2. **Read:** `POST /api/floor-plan/reach/readings`, one AP at a time. Default is passive: `iw dev <if> scan dump` lists the kernel's cached results and moves no radio. Because the kernel drops cached results after about 30 s, a passive read often returns little unless something scanned recently; `{"scan":true}` is the opt-in active scan, run once per radio (phy) and only when `station dump` is readable and empty. A radio with clients is skipped and reported `busy`. Clients are never disconnected. UI (WD4b, built): Expert > Walls > "Read access point signals" card with a **Read AP signals** button, an unticked "Also scan for a fresh list" box (sends `scan:true`; text says radios with devices are skipped, nobody disconnected) and one plain line per AP ("Heard N other access points", "Skipped: devices are connected to its radio", "Could not read it"); the reach redraws afterwards. Disabled with fewer than two placed APs or without edit rights. Simple mode never shows it. Mockup `map-walls.html?view=walls&mode=expert[&read=1]`, shots Library `designs/ui-v3/map-scan/`.
3. **Match:** `matchAPLinks` maps each heard BSSID to a placed AP through the stored own addresses (same `bssidFamily` rule as auto channel; same band; own network and strangers dropped; readings older than 7 days dropped).
4. **Fit:** `GET /api/floor-plan/reach` loads the matched links and `fitReachLinks` adds one point per unordered AP pair (both directions averaged, wall loss on the straight line), next to the room readings. "Checked against N readings" counts them. Fewer than 3 points total still means typical values; the 1-2 point P0 nudge uses room readings only.
5. **Limits:** the reading is the beacon level at the hearing AP, so AP transmit power and antenna gain differences sit in the error, as with client readings. Real RF behaviour (what `iw scan dump` holds on a given chip) is checked on the lab AX23, step L17.
