# Addresses

See every subnet and address across your devices in one list. Each conflict comes with a plain explanation and a fix. You can pin a device to an address with one click.

## Where to find it

- **Addresses** in the sidebar. Tabs: **Overview**, **Addresses**, **Reservations**, **Address plan**, **Automatic**.
- **Overview > Check my addresses**: one queue of conflicts, DHCP checks and pool advice. It shows one card at a time. Each card says which device is behind the address: name, kind of device, where it connects (access point, network, band, signal, or the cable port) and when it was last seen. **Details** opens the device panel. When two devices claim one address, each shows its own name (or "Unnamed device"), also in the Addresses table. While no device is marked as handing out addresses, an empty queue says it is not fully checked.
- **Overview > Find devices (ping sweep)**: lists the devices that answer on your network, with the maker and brand logo when the MAC prefix is known. Administrators only.
- **Device names** in the address lists, reservations, plan and change logs show a device-type icon and the maker logo, as on the Clients page. An unknown or private address gets the plain icon and no logo, unless the device name says the maker.
- **Reservations > Reserved addresses**: every reserved address with its name and MAC. Administrators edit or remove a reservation from the row menu.
- **Reservations > Find a free address for me**: a folded card that suggests an address outside the DHCP pool.

## How to use it

1. Open **Addresses** and read the list. Conflicts show first.
2. Work through **Check my addresses**. Press **Apply** on a card to make a change. Press **Skip** to hide a card for you, or **Later** to hide it for seven days.
3. To pin a device, add a reservation on the **Reservations** tab. Nothing is reserved until you add it.
4. To pin one of your own devices (an access point, for example), open **Addresses**, use the **⋯** menu on its row and choose **Reserve this address**, then **Apply**. This works even when client tracking is off. A VLAN path test or plan that stops because a device gets its address by DHCP shows the same button.
5. **Wake on LAN**: on an offline device row that has a stored lease or reservation, press **Wake** (available once enabled after lab verification) and confirm. OpenManage sends a typed `etherwake` packet from the router serving the LAN and logs it in Activity. If `etherwake` is not installed on the router, OpenManage asks an administrator to confirm before installing it.

## One device on two connections

A computer, such as a Raspberry Pi, that is on the same network by cable and Wi-Fi can answer for one address from both connections. Addresses shows this as **one device on two connections**, not as a conflict between two devices. OpenManage recognises it when the other connection holds its own lease or reservation under the same name. To end it, turn off one of the connections on the device.

The same name on two addresses is not reported when the two network ports are clearly from one board. An old entry left by a phone under an earlier private Wi-Fi address is not reported either.

## Safety and limits

- Nothing changes until you press **Apply**. Every change can be previewed and undone, the same as [settings](backups-and-settings.md).
- Automatic rules are off by default. When you turn one on, it is rate limited, audited and can be undone. It acts only after the same finding appears on two checks, about 5 to 10 minutes apart. It never moves a connected device.
- The ping sweep is read-only. It runs only on a click and only on private networks.
- Administrators see the full MAC address on each row. Other roles see part of it.

Design notes: ../dev/design/addresses.md
