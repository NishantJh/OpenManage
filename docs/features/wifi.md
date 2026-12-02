# Wi-Fi and map

Part of the [docs](../README.md). Deeper: [wifi design](../dev/design/wifi.md).

## Instead of the terminal
Without OpenManage: install `usteer` and `nrsyncd`, write roaming settings per AP, scan channels, edit radio config. With OpenManage: **Check roaming**, then one button applies a roaming profile; channel advice comes from your own network data; the map shows where clients are.

![Wi-Fi](../images/wifi-light-1440.webp)
![Map](../images/map-light-1440.webp)

## What it does
- **Roaming check** and a one-click roaming profile (802.11k neighbour sharing, steering).
- **Floor plan map:** place your devices, see clients and roaming history, calibrate rooms.
- **Channel suggestions** from data OpenManage collects on your network. Automatic channel updates are optional and need OpenManage running ([install notes](../install.md#windows-exe)).
- **Home Assistant** placement hints, smart-home and Zigbee tips.
- Wi-Fi schedules and WPA3 options.

## What it never does
Change SSIDs or passphrases on its own, or force clients to rejoin without your opt-in.
