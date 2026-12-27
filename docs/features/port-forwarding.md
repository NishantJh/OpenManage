# Port forwarding

Part of the [docs](../README.md). Design: [settings L18](../dev/design/settings.md).

## Without OpenManage

You would sign in to the router's LuCI, open Firewall > Port Forwards and fill in zones, ports and addresses by hand.

## With OpenManage

Open **Port forwarding** in the sidebar (Network). Say what it is for, pick the device that receives the traffic, enter the port and press **Add to basket**. Review the change, apply it, and Undo it later if needed.

## What it does

- Lists every port forward on your router. Edit or delete any of them.
- Picks the receiving device from the devices OpenManage has seen, or you type its address.
- Uses the zones your router defines (usually wan and lan), not fixed names.
- Asks for extra confirmation for ports 22, 80, 443 and the OpenManage port, and refuses a forward to the router itself.
- Needs an OpenWrt router and an administrator account. Without a router the page offers to add one.
- Nothing changes until you apply the basket. The router checks itself after the change and rolls back if it breaks.

The page also adds a note about zones and the confirmation ports.

## Which device is my router?

A device added without a role shows as an access point. If no device is marked as the router, Port forwarding lists your devices and asks "This is my router". The choice only changes the label in OpenManage; nothing is written to the device.

UPnP, Dynamic DNS and WireGuard pages offer their install only on a device that looks like a router: it is marked as one, or its own config has an internet-side network (wan) or a masquerading firewall zone.
