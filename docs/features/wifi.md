# Wi-Fi and map

Part of the [docs](../README.md). For the design behind it, see the [Wi-Fi design](../dev/design/wifi.md).

## Without OpenManage

You would install `usteer` and `nrsyncd` by hand, write roaming settings for each access point, scan the channels yourself, and edit the radio config on each device.

## With OpenManage

Run **Check roaming**, then apply a roaming profile with one button. Channel advice comes from your own network's data. The map shows where your clients are.

Advisor cards say "No phone is struggling yet; this is a setup tip" when no device is affected. The neighbour report sync card has a button that jumps to the setup section.

![Roaming advisor](../images/wifi-roaming-light.webp)
![Map](../images/map-light.webp)

## What it does

- **Roaming check.** OpenManage looks at how your devices hand off between access points. You can apply a roaming profile with one click. The profile turns on 802.11k neighbour sharing and steering.
- **Floor plan map.** Devices not on the map yet show a notice with **Place on map**; it opens edit mode, then use **Add access point**. If the access points answer but list no connected device, the Devices tab says so. Place your devices on the map, see clients and their roaming history, and calibrate rooms. See [Map: walls, doors and range](#map-walls-doors-and-range) below.
- **Channel suggestions.** Advice is based on data OpenManage collects from your own network. Automatic channel updates are optional. They only run while OpenManage is running. See the [install notes](../install.md#windows-portable-zip).
- **DFS channels.** Optional 5 GHz radar channels, with a country check and a radar wait. See [DFS channels](dfs-channels.md).
- **Mesh.** Join access points into one Wi-Fi group, with or without a cable. See [Mesh](mesh.md).
- **Home Assistant hints.** Tips for placing devices, plus smart-home and Zigbee advice.
- **Schedules and WPA3 options** for your Wi-Fi networks.
- **Showing a network's password.** Administrators can see the password. On a network card, choose **Password**, then press the eye button. It hides again after 30 seconds, and the copy button copies it. Each reveal is written to the Activity log, but the password itself is not. LuCI works the same way: it shows the key to administrators.

## Map: walls, doors and range

The coloured range on the map is an estimate, worked out from the walls and doors you draw. It is not a measurement.

- **Room shapes.** **Draw room** makes a rectangle. For an L-shaped room, press **L-shaped room**: it adds two joined rectangles. Drag or resize either part to fit. To make any other shape, draw rectangles that touch, pick one, then press **Join into one room**. Joined parts count as one room, with no wall between them. **Split** separates a part again.
- **Walls.** For each side of a room, pick a material: open, glass, drywall, wood, brick, concrete, tinted glass or metal. To draw a wall that is not a room edge, use the **Wall** tool.
- **Doors.** Place a door with the **Door** tool, then say what it is made of: wood, heavy wood, glass, metal or fire door, or no door. A new door starts as wood and open. **Click a door on the map to open or close it.** The range redraws straight away.
- **Floors.** If your building has more than one floor, turn on **Show reach from other floors**. This adds the signal that leaks through the floor above or below. Set the floor type (concrete or wood) in Expert mode.
- **Checked against your building.** After you calibrate rooms, the estimate is tuned to your real readings. The line under the map says either "Checked against N readings" or "Using typical values". In Expert mode you can see the numbers, and change the loss for each material.
- **Readings from access points.** Access points that can hear each other add readings. That means the estimate is checked even before you calibrate a room. This read is passive, so it never disconnects a device. An active scan is optional. It skips any radio that has devices connected. In Expert mode, open **Walls** and press **Read AP signals**. Tick **Also scan for a fresh list** only if you want a new scan. Nobody is disconnected.
- **Limits.** A signal moves 5 to 8 dB from moment to moment. A wooden door shifts the good edge by only a metre or two. Furniture is not counted. After calibration, expect the good edge to be within about 2 to 3 metres.

## What it never does

It never changes SSIDs or passphrases on its own. It never makes clients rejoin without your say-so.

## Wi-Fi software

When you add an access point, OpenManage installs the full Wi-Fi software if the device has room. This is the build that supports Wi-Fi links and roaming extras. In Simple mode you are not asked about package names or libraries. OpenManage checks the free space, tells you in plain words, and warns you only if Wi-Fi restarts for a moment. The old software is saved first and put back if anything goes wrong.

**To undo a Wi-Fi link:** on the **Link by Wi-Fi** card, plug the setup cables back in, tick both boxes, and press **Undo Wi-Fi link**. Each access point goes back to its old channel, mesh setting and bridge setting. The usual safety rollback applies.

**No cable to plug in:** on the **Link by Wi-Fi** card, pick **No cable**, tick each access point that has no cable, and type the mesh link ID. At least one access point must stay cabled to your network. Each access point undoes the change by itself after 5 minutes unless every one shows the new link with traffic, so nothing is stranded. If one fails, all go back.

The **Channels** tab has one **Auto channel** card, with a title, a short note, and the DFS and quiet-hours options. A small blue strip sits above it, and it appears only when a device has no snapshot yet.
