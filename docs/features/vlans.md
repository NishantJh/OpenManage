# VLANs

Part of the [docs](../README.md). For the design behind it, see the [VLANs design](../dev/design/vlans.md).

## Without OpenManage

You would plan the bridge VLAN tables, then edit the `network` and `wireless` configs on the router and on every access point, in the right order. You would also have to avoid locking yourself out partway through.

## With OpenManage

The VLAN wizard builds the plan for you. It tests the tagged path first. Then it applies the changes in a safe order, and you can undo them afterwards.

## What it does

- **Finds your current VLANs** and builds a plan from them.
- **Tests the tagged path before anything changes.** Run this test before the router step. After the VLAN exists, the test refuses to run again and says "VLAN N already exists". That is expected.
- **Applies the plan to the router and access points,** with a rollback and an undo.
- **Moves a Wi-Fi network (SSID) to a VLAN.**
- **Keeps the wizard simple.** You pick a purpose, check the plan, and apply it.
- **Covers smart-home devices.** For Home Assistant and discovery limits, see [IoT VLAN and Home Assistant](iot-vlan-home-assistant.md).

## Firewall defaults per type

Each new network gets its own firewall zone. The router's admin pages are never reachable from it.

| Type | Internet | Reaches home LAN | Home LAN reaches it |
|---|---|---|---|
| Guest | Yes | No | No |
| IoT | Yes | Only Home Assistant (ports 1883, 6053, 8123), if you give its address | Yes |
| Cameras | No | Only your NVR, if you give its address | Yes |
| Custom | Your choice | Your choice: Home Assistant, NVR and your own `address:port` rules | Your choice |

Replies to allowed connections always pass. Custom starts with everything off and lets you add your own rules. Guest is fixed and takes no extra rules.

## Home Assistant and device discovery

- Home Assistant on the main LAN reaches IoT devices, because the LAN may start connections to IoT.
- mDNS discovery (HomeKit, ESPHome, Chromecast) crosses networks only when you turn on the mDNS reflector (avahi) option. It is off by default. If avahi is missing, the card offers an Install button.
- The mDNS reflector and the guest network on an access point (VLAN phase 2) are on since 2026-12-07. The access-point guest zone is untested on an access point that is itself linked by Wi-Fi; the app refuses it unless the access point reports a Wi-Fi backhaul link, and you can undo it.
- SSDP/UPnP and broadcast discovery (some Sonos, Hue v1, DLNA) do not cross networks. Add those devices by IP address.

## What it never does

It does not configure a **switch**. For a switch, the wizard shows you written steps to follow by hand.
