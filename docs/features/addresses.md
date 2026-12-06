# Addresses (IPAM)

Part of the [docs](../README.md). For the design behind it, see the [addresses design](../dev/design/addresses.md).

## Without OpenManage

You would read `/tmp/dhcp.leases` on each router, compare the lists by hand, and edit the host sections in `/etc/config/dhcp` one by one.

## With OpenManage

You get one list of your subnets and addresses across all your devices. Conflicts are shown with a plain-words fix for each one. Reservations take one click.

## What it does

- **Shows each device's MAC.** Admins see the full MAC on every row (the same as LuCI); other roles see it partly hidden.
- **Finds devices with a ping sweep (admin).** The result is a table: address, full MAC (the same as LuCI shows), name if OpenManage knows one, and maker. Other roles never see it.
- **Lists subnets and addresses.** It keeps the last poll across restarts, so the list is there as soon as OpenManage starts.
- **Finds conflicts.** A conflict is two devices with the same address. Each conflict comes with an explanation and a suggested fix.
- **Makes reservations.** You can pin a device to an address, so it always gets the same one.
- **Cleans up DHCP** and suggests a pool layout.
- **Gives you one queue.** The **Check my addresses** queue holds everything that needs a look. You can mark an item **Skip** or **Later**.
- **Optional automatic rules.** These are off by default. When you turn them on, they are rate limited, audited and can be undone. A rule never moves a device that is connected. It acts only after the same finding shows up on two checks, about 5 to 10 minutes apart. Its card says what it last found, or what it is waiting for.
- **Works without an OpenWrt router.** When the main router is not managed, Addresses shows the networks seen on your access points, including a DHCP-client AP's own /24. The optional ping sweep lists who answers, with names from an imported lease list.

Any change you start is previewed and can be undone, the same as all [settings](backups-and-settings.md).

On the **Reservations** page, **Find a free address for me** is a folded card. Open it to get a suggested address outside the DHCP pool. Nothing is reserved until you add it yourself.
