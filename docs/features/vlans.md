# VLANs

Put a group of devices on its own network, with its own firewall zone. The VLAN wizard builds the plan, tests the path, applies it in a safe order, and can undo it afterwards.

## Where to find it

- **Local network > VLAN**: the wizard. Start with **Network purpose**.
- **Local network > Path test**: the tagged path test on its own.

## How to use it

1. Choose a network purpose and give it a name. The VLAN number is optional.
2. Read the plan. It lists the firewall rules before anything changes.
3. Run the path test before the router step. After the VLAN exists, the test refuses to run again and says "VLAN N already exists". That is expected.
4. Apply on the router. The 60-second rollback is armed. Then apply on each access point.
5. Optional: apply a Wi-Fi network (SSID) on the VLAN in the plan.
6. To undo, use the undo in the plan's history.

## Firewall defaults per type

Each new network gets its own firewall zone. The router's admin pages are never reachable from it. Replies to allowed connections always pass.

| Type | Internet | Reaches the home LAN | The home LAN reaches it |
|---|---|---|---|
| Guest | Yes | No | No |
| IoT | Yes | Only Home Assistant (ports 1883, 6053, 8123), if you give its address | Yes |
| Cameras | No | Only your NVR, if you give its address | Yes |
| Custom | Your choice | Your choice: Home Assistant, NVR and your own `address:port` rules | Your choice |

Custom starts with everything off, and you add your own rules. Guest is fixed and takes no extra rules.

## Discovery and access points

- Home Assistant and device discovery are described in [IoT VLAN and Home Assistant](iot-vlan-home-assistant.md).
- The mDNS reflector card on the VLAN plan page is off until you turn it on.
- The guest network on an access point needs an access point that reports a Wi-Fi backhaul link. The app refuses it otherwise. You can undo it.

## Safety and limits

- OpenManage does not configure a switch. For a switch, the wizard shows the steps to set by hand.
- SSDP, UPnP and broadcast discovery do not cross networks. Add those devices by IP address.

Design notes: ../dev/design/vlans.md
- A plan that cannot be made yet is titled "Network plan", not "VLAN 0". The generic switch checklist says it applies only if a managed switch sits between the router and the access point.

**VLAN plan** shows the guided steps. Administrators find the full plan under **Fine-tune** below them.
