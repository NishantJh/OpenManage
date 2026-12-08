# IoT VLAN and Home Assistant

Put smart-home devices on their own network. Home Assistant can reach them, and the rest of your network stays closed to them.

## Where to find it

- **Connections > VLAN plan**. Choose **Smart home / IoT** as the network purpose, and enter the **Home Assistant IP (optional)**.
- The **mDNS reflector (Avahi)** card is on the same page, below the plan.

## How to use it

1. Choose **Smart home / IoT**, then give the network a name and, optionally, a VLAN number.
2. Enter the Home Assistant IP. The plan lists every firewall rule before anything changes.
3. Apply on the router. The 60-second rollback is armed. Then apply on each access point.
4. Optional: turn on the mDNS reflector if HomeKit, ESPHome or Cast devices must be found across networks.

## Safety and limits

- The IoT preset lets the main LAN start connections to the IoT network. That is how Home Assistant reaches the devices.
- IoT devices reach Home Assistant only on three ports: MQTT 1883, ESPHome 6053 and Home Assistant 8123. The whole LAN is never opened.
- Devices on the IoT network cannot open the router's admin pages, OpenManage or SSH.
- Firewall defaults for each network type are in [VLANs](vlans.md).
- mDNS (HomeKit, ESPHome, Cast) crosses networks only while the reflector is on. If avahi is missing, the card offers an **Install** button. On OpenWrt 25.12, install `avahi-nodbus-daemon`. The dbus build crashes repeatedly.
- SSDP and UPnP, and broadcast discovery (some Sonos, Hue v1 and DLNA devices), do not cross networks. Add those devices by IP address in the app that needs them.
- OpenManage does not configure a switch. For a switch, it shows the steps to set by hand.

Design notes: ../dev/design/vlans.md
