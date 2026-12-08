# No OpenWrt router (AP-only mode)

Use OpenManage with your OpenWrt access points when your main router is an ISP box or another device OpenManage does not manage. OpenManage never logs in to a router it does not manage, and never writes to it.

## Where to find it

- **Home** shows the card **Your main router is not managed by OpenManage** when no managed device has the router role.
- **Devices > Add a device**: choose the access point path. It copies the country and Wi-Fi settings from your other access points and keeps their passwords the same.
- **Addresses > Overview**: **Find devices (ping sweep)** and **Import leases from your router**. Administrators only.

## How to use it

1. Add each OpenWrt access point with **Add a device**.
2. Optional: on **Addresses > Overview**, press **Find devices (ping sweep)**. An access point pings its own network once and lists the devices that answer.
3. Optional: paste your router's lease list under **Import leases from your router**. Run the sweep first, so the names match devices already seen.

## Safety and limits

- OpenManage never logs in to or changes a router it does not manage.
- The ping sweep scans only private networks, only after a click, and stores nothing. Nothing is sent back to the router.
- Changes to an access point go through preview, backup and rollback, like all [settings](backups-and-settings.md).
- Needs at least one OpenWrt access point.

Design notes: ../dev/design/ap-only-mode.md
