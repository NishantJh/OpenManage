# No OpenWrt router (AP-only mode)

Part of the [docs](../README.md). For the design behind it, see the [AP-only design](../dev/design/ap-only-mode.md).

## Without OpenManage

If your main router is an ISP box or other non-OpenWrt device, most tools for OpenWrt routers do not fit your network. You manage each access point by hand.

## With OpenManage

You can still manage every OpenWrt access point. OpenManage never logs in to the router it does not manage and never writes to it. Router tools stay greyed out, with a plain reason, until you add an OpenWrt router.

## What it does

- **Detects the situation by itself.** If no managed device has the router role, the Home page says "Your main router is not managed by OpenManage". You can also tell it what your router is.
- **Easy access point setup.** The add-device wizard has a short path for a new access point. It copies country and Wi-Fi settings from your other access points and keeps your passwords the same.
- **Ping sweep (optional).** On **Addresses**, one click asks an access point to ping its own /24 and lists who answers. It is read-only and only for private networks.
- **Lease import (optional).** Paste or upload a DHCP lease list from your router, and the sweep shows device names. Nothing is sent back to the router.
- **Addresses without a router.** Addresses shows the networks seen on your access points, including a DHCP-client access point's own subnet.

Every change to an access point still goes through preview, backup and rollback, like all [settings](backups-and-settings.md).

## What it never does

- Log in to or change a router it does not manage.
- Scan outside your private networks, or scan without a click.
