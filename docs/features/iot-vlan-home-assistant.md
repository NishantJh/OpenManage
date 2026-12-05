# IoT VLAN and Home Assistant

Part of the [docs](../README.md). Deeper: [VLANs design](../dev/design/vlans.md).

## Instead of the terminal
Without OpenManage: write a VLAN, a firewall zone and a set of rules by hand, then guess why Home Assistant cannot see a smart plug. With OpenManage: pick the **Smart home / IoT** preset, give the Home Assistant address, and the plan shows every firewall rule before anything is applied.

## What it does
- **Separates smart-home devices** from phones and computers on their own VLAN.
- **Lets Home Assistant reach them.** The IoT preset allows the main LAN to start connections to the IoT network. That is the default for the IoT type.
- **Lets IoT devices reach Home Assistant** through three narrow pinholes: MQTT 1883, ESPHome 6053 and Home Assistant 8123. The whole LAN is never opened.
- **Keeps the router out of reach.** Devices on the IoT network cannot open the router's admin pages, OpenManage or SSH.

## Discovery across the VLAN
- **mDNS** (HomeKit, ESPHome, Cast) does not cross a VLAN by itself. It crosses only when the mDNS option is turned on. That option is **coming soon**; it is not on the main build yet. When it arrives it uses an avahi reflector limited to the main LAN and the IoT network. On OpenWrt 25.12, install `avahi-nodbus-daemon`: the dbus build crash-loops.
- **SSDP/UPnP and broadcast discovery** (some Sonos, Hue v1, DLNA) do not cross at all. Add those devices by IP in the app that needs them, or keep them on the main LAN.

## Firewall defaults per VLAN type
The wizard starts from one of four presets. These are the defaults; the plan shows the exact rules before you apply anything.

| Preset | Internet | Main LAN can reach it | It can reach the main LAN | Notes |
|---|---|---|---|---|
| Guest | Yes | No | No | Wi-Fi client isolation on. |
| IoT | Yes | Yes | Only the Home Assistant pinholes | The default for smart-home devices. |
| Cameras | No (you can allow it) | Yes | Only the NVR pinhole | Optional pinhole to the NVR. |
| Custom | You choose | You choose | You choose | Starts with only the locked rows: DNS, DHCP and NTP to the router. You add the rest. |

Every new network also gets the same locked rows: replies pass, DNS, DHCP and NTP to the router are allowed, router admin pages and SSH are blocked, and IPv6 is off.

## Where to find it
Open **Connections**, then the **VLAN plan** tab. Pick **Smart home / IoT** as the network purpose and enter the Home Assistant address. The mDNS option is coming soon; it is not on the main build yet.

## What it never does
- Configure a switch. For switches it prints the ports to set by hand.
- Open the whole main LAN to the IoT network.
- Turn on mDNS, SSDP or UPnP by itself.
