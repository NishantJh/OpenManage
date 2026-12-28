# Map

Draw your home's rooms, walls and doors, place your access points, and see an estimate of Wi-Fi range on each floor. The coloured range is an estimate worked out from the walls and doors you draw. It is not a measurement.

## Where to find it

- **Map** in the sidebar. The page has three tabs: **Floor plan**, **Network picture**, and **Live connections**.
- **Floor plan** is the home map. The toolbar has **Select**, **Draw room**, **L-shaped room**, **Door**, **Wall**, **Add access point**, the plan picture, **Undo**, **Redo** and **Units**. Changes save by themselves; **Done** stays in place while the save status changes.
- The side panel has two tabs: **Room** and **Walls**.
- The **Walls** tab adds the fit to your building, the floor type, and **Read AP signals**.
- **Show reach from other floors** is a map option for multi-floor homes.
- **Live connections** shows the live destination map, the open connections per device, and the **Country blocking** section below the map. See [Live connections](live-connections.md).

## How to use it

1. Press **Draw room** and drag on the map. For an L-shaped room, press **L-shaped room** and drag its two parts.
2. To make another shape, draw rectangles that touch, select one, and press **Join into one room**. **Split** separates a part again.
3. Press **Wall** to draw a wall that is not a room edge. For each room side, pick a wall material: open, drywall, glass, wood, brick, concrete, tinted or energy-saving glass, or metal.
4. Press **Door**, then click a wall to place a door. Choose wood, heavy wood, glass, metal or fire door, or no door. Click a door on the map to open or close it. Open doors and open walls let Wi-Fi pass through and diffract into nearby rooms, and the range redraws at once.
4b. Click any placed access point to choose which **Room** it belongs to in the side panel so wall-mounted access points know which side of the wall they sit on.
5. To calibrate a room, open its menu under the map and pick **Calibrate this room**. Pick your phone, stand in the room, turn the phone's Wi-Fi off and on, wait 10 seconds, and press **Capture**. Repeat from three spots. The dialog shows which access points heard the phone. Telling rooms apart needs two of them; a capture heard by one only improves the coverage map.
6. On the **Walls** tab, press **Read AP signals**. Access points that can hear each other add readings. Tick **Also scan for a fresh list** only if you want a new scan.

## Safety and limits

- The range is an estimate. It counts signal that goes through walls, bends round doorways, and bounces off walls (up to two bounces). A signal varies by 5 to 8 dB from moment to moment. Furniture is not counted.
- The line under the map says "Checked against N readings" or "Using typical values". After you calibrate rooms, expect the good edge to be within about 2 to 3 metres.
- The per-access-point readout shows the real Strong, Good and Weak distances, capped at 40 m, not at the room size.
- Reading access points is passive. Nothing is disconnected. An active scan skips any radio that has devices connected.
- Set the floor type (concrete or wood) on the **Walls** tab.
- The map never changes SSIDs or passwords.

Design notes: ../dev/design/map.md
- On a touch screen, tap the plan to see the reach readout for that spot; it stays until you tap elsewhere.
- Devices that are not on the map yet show a notice with a Place on map button (admins and operators).
- If the access points answer but none lists a connected device while usteer hears some, a warning says to check that Wi-Fi and hostapd are running.
