# Wi-Fi and map

Part of the [docs](../README.md). Deeper: [wifi design](../dev/design/wifi.md).

## Instead of the terminal
Without OpenManage: install `usteer` and `nrsyncd`, write roaming settings per AP, scan channels, edit radio config. With OpenManage: **Check roaming**, then one button applies a roaming profile; channel advice comes from your own network data; the map shows where clients are.

![Wi-Fi](../images/wifi-roaming-light.webp)
![Map](../images/map-light.webp)

## What it does
- **Roaming check** and a one-click roaming profile (802.11k neighbour sharing, steering).
- **Floor plan map:** place your devices, see clients and roaming history, calibrate rooms. See [Map: walls, doors and range](#map-walls-doors-and-range).
- **Channel suggestions** from data OpenManage collects on your network. Automatic channel updates are optional and need OpenManage running ([install notes](../install.md#windows-exe)).
- **Home Assistant** placement hints, smart-home and Zigbee tips.
- Wi-Fi schedules and WPA3 options.
- **See a network's password** (administrators): on a network card choose Password, then the eye button. It hides again after 30 seconds, and the copy button copies it. Each reveal is written to the Activity log without the password. Same as LuCI, which shows the key to admins.

## Map: walls, doors and range
The coloured range on the map is an estimate from your walls and doors, not a measurement.
- **Walls:** pick a material per room side (open, glass, drywall, wood, brick, concrete, tinted glass, metal). Draw a wall that is not a room edge with the **Wall** tool.
- **Doors:** place a door with the **Door** tool and say what it is made of (wood, heavy wood, glass, metal or fire door, or no door). A new door is wood and open. **Click a door on the map to open or close it** and the range redraws.
- **Floors:** with more than one floor, **Show reach from other floors** adds the signal that leaks through the floor above or below. Set the floor type (concrete or wood) in Expert.
- **Checked against your building:** after you calibrate rooms, the estimate is tuned to your readings. The line under the map says "Checked against N readings" or "Using typical values". Expert shows the numbers and lets you change the loss per material.
- **AP-to-AP readings:** access points that hear each other add readings, so the estimate is checked even before you calibrate a room. The read is passive and never disconnects a device; an active scan is opt-in and skips any radio with devices connected. In Expert, open **Walls** and press **Read AP signals**. Tick **Also scan for a fresh list** only if you want a new scan: it skips any radio that has devices connected, and nobody is disconnected.
- **Limits:** a signal swings 5-8 dB moment to moment, a wood door moves the good edge by only a metre or two, and furniture is not counted. Expect the good edge within about 2-3 m after calibration.

## What it never does
Change SSIDs or passphrases on its own, or force clients to rejoin without your opt-in.

## Wi-Fi software

OpenManage installs the full Wi-Fi software (the build that supports Wi-Fi links and roaming extras) when you add an access point, if the device has room. In Simple mode it never asks about package names or libraries: it checks free space, tells you in plain words, and warns only when Wi-Fi restarts for a moment. The old software is saved first and put back if anything goes wrong.

**Undo a Wi-Fi link:** on the Link by Wi-Fi card, plug the setup cables back in, tick both boxes and press Undo Wi-Fi link. Each access point goes back to its old channel, mesh setting and bridge setting, with the usual safety rollback.

The **Channels** tab holds one **Auto channel** card with its title, a short note and the DFS and quiet-hours options. A small blue strip above it appears only when a device has no snapshot yet.
