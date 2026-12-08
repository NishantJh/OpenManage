# Map reach: door state, more materials, calibrated wall loss

Status: built 2026-12-02. WD1 to WD6 built (WD4 in a separate draft PR on top). Extends the reach estimate. Map items: [ui-redesign](../ui-redesign.md) items 5 to 9. Older calibration idea: project file `designs/ap-range-estimation.md`.

## Model rules that hold

- `RSSI(d) = P0 - 10 * n * log10(d) - sum(wall and door loss on the straight line)`. 72 rays per AP and band. Floors: Strong -65, Good -75, Weak -82 dBm. Lab check: a phone at -73 dBm got 136 Mbit/s, so -73 counts as Good (`coverage.go`).
- Fixed `n = 2.2`. `P0` -35 dBm on 2.4 GHz, -40 on 5 GHz. Room calibration nudges `P0` by median error, clamped to plus or minus 8 dB.
- Walls: one material per room side. Losses (2.4 / 5 GHz): open 0/0, glass 2/3, drywall 3/5, wood 4/6, brick 6/10, concrete 10/16. Shared edges keep the stronger side.
- Doors: a span on one room side. A ray through the span uses door loss instead of wall loss.
- One floor at a time, unless the between-floors switch is on.
- Estimate, never a measurement. Always labelled.

## Decisions (owner, 2026-12-02)

1. New door: wood, open.
2. No "varies" state. The user flips each door open or closed on the map and the range redraws.
3. Free walls (WD5) and floor-to-floor (WD6) are in v1.

## Built design

- **Door state (WD1).** Door `material` (`none`, `wood`, `solid_wood`, `glass`, `metal`) and `state` (`open`, `closed`). Old `kind` maps: doorway to none, door to wood, glass to glass. Loss when closed (2.4 / 5 GHz): none 0/0, wood 3/4, solid wood 5/7, glass 2/3, metal or fire door 12/18. Open is always 0/0. Old plans keep their loss. Unknown material or state is rejected on write. No DB migration (one JSON plan).
- **Wall materials (WD1).** Added `coated_glass` (10/18, "Tinted or energy-saving glass") and `metal` (20/30, "Metal (lift, cabinet, foil)"). Metal caps any ray.
- **Calibrated fit (WD3).** Least squares on `r = P0 - 10 n log10(d) - k W + error`, bounds: `P0` plus or minus 8 dB, `n` 1.8 to 3.5, `k` 0.5 to 2.0. Level by data: 0 points defaults, 1 to 2 `P0` only, 3 to 5 `P0` and `n`, 6 or more with walls both on and off the path `P0`, `n` and `k`. Computed on read, no storage. Response carries `fit` (level, points, RMSE, values). Under 3 points shows "Using typical values". Door readings with door state changing are half weight. `k` scales all materials together.
- **AP-to-AP readings (WD4, built).** `ap_readings.go`. Buckets `wifi / own BSSID` and `wifi / neighbour reading` (no SSID, volatile). Read passive by default (`iw dev scan dump`, no radio change). Optional active scan only on radios with no clients; busy radios skipped; clients never disconnected. Heard BSSIDs matched to placed APs; readings older than 7 days dropped. Each unordered AP pair adds one fit point.
- **Free walls and overrides (WD5).** `walls` array with ends and material, for lines not on a room edge. Expert loss table per material and band in `loss_overrides`, clamped 0 to 40 dB, with reset. Free-wall tool on the `W` key. Doors stay on room sides.
- **Between floors (WD6, built).** Optional `slab` per floor (concrete 15/20, wood 6/9). `GET /api/floor-plan/reach?cross_floor=1` adds APs one floor up and down with the slab loss, horizontal distance only. Off by default ("Show reach from other floors").

## UI

Simple: door inspector with "What is it made of?" (Wood, Heavy wood, Glass, Metal or fire door, No door) and "Right now" (Open, Closed). Closed is a solid leaf across the gap; open is a dashed leaf swung 90 degrees. Click a door in view mode to flip it. Walls tab chips "Tinted glass" and "Metal" with plain hints ("blocks a little / some / a lot"). Legend: "Estimate from your walls and doors. Checked against N readings." or "Using typical values."

Expert: editable loss table, fit card (P0, n, k, RMSE, points, "Use typical values"), free-wall tool.

Read AP signals card (Expert, Walls): button, unticked "Also scan for a fresh list", one plain line per AP. Disabled with fewer than two placed APs or without edit rights. Hidden in Simple.

Mockups first per the UI rule (1440 and 390, light and dark, Simple and Expert, stress plan with 40 rooms and 30 doors).

## Accuracy limits (say these in the UI)

- Wi-Fi swings 5 to 8 dB moment to moment. One door is 3 to 18 dB. Metal doors matter most.
- Straight-line only. Estimate is pessimistic behind closed doors and optimistic in long rooms with furniture.
- Table losses are typical. Fit `k` corrects the average, not one bad wall.
- Furniture, fridges, mirrors and aquariums are not modelled.
- In a calibrated home expect the Good edge within about 2 to 3 m, worse without calibration.

## Open

- WD4 lab check (step L17): real AP scan output mapping and fit change on the AX23.
- Mockup comparison for the WD4 card is in the Library, not repeated here.
