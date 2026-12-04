# Addresses (IPAM)

Part of the [docs](../README.md). Deeper: [addresses design](../dev/design/addresses.md).

## Instead of the terminal
Without OpenManage: read `/tmp/dhcp.leases`, compare across routers, edit `/etc/config/dhcp` host sections by hand. With OpenManage: a list of conflicts with a plain-words fix button each, and reservations in one click.

## What it does
- Lists subnets and every address, and keeps the last poll across restarts.
- Finds **conflicts** (two devices, one address) and explains each fix.
- **Reservations:** pin a device to an address.
- **DHCP cleanup** and pool suggestions; one **Check my addresses** queue with Skip and Later.
- Optional **automatic rules**, off by default, rate limited, audited and undoable. They never move a connected device. A rule acts only after the same finding on two checks (about 5 to 10 minutes), and its card says what it last found or is waiting for.

Changes you start are previewed and undoable like all [settings](backups-and-settings.md).

On **Reservations**, "Find a free address for me" is a folded card; open it to get a suggestion that sits outside the DHCP pool. Nothing is reserved until you add it.
