# Backups and settings

Back up each device, and change its settings safely. Every change gets a preview, a backup, a 60-second rollback, a read-back and an undo. This works on one device or on many.

## Where to find it

- **Devices**, then a device, then the **Backups** tab. The **Backups** page lists the backups of every device.
- **Devices**, then a device, then the **Settings** tab. Settings are grouped in areas: Interfaces, DHCP and DNS (resolver options, plus **Local host names** and **Name aliases** under Names), Wireless, Access (SSH login, SSH keys, device password, web page addresses), System (name, time, description, and sending logs to another computer), Storage (mount points for USB drives; system folders are refused; a device with no storage settings file gets an empty one when you add the first mount), Lights (turn a light off), Dynamic DNS, WireGuard, Firewall and UPnP and NAT-PMP. Storage, Lights, Dynamic DNS, WireGuard and UPnP show in Advanced and Expert; Dynamic DNS shows only on a device with the `ddns` package: enter the provider, domain and account name there and set the account password with **Device secrets** in System, which seals it and never shows it again. Deleting an entry also removes its saved password, and Undo brings the entry back without it; UPnP and Dynamic DNS need a package: on a device without it the page says so and offers **Install** after you type the device name (an extra change, audited); UPnP edits work whatever the device names its one UPnP section, and UPnP stays off until you turn it on. Keep **Secure mode** on so a program can only open ports for its own computer. **WireGuard**: make the tunnel under Interfaces (protocol WireGuard, name wg0 to wg3, address and listen port), set its private key with **Device secrets**, then add each peer on the WireGuard page (name, public key, allowed addresses, and the peer address if you call out). Put the tunnel in a firewall zone or its traffic is blocked. A peer whose allowed addresses include this device's management address is refused; a peer that sends all traffic (0.0.0.0/0) through the tunnel asks you to type the device name. The device needs the `wireguard-tools` package; if it is missing, the WireGuard page offers to install it after you type the device name. On the WireGuard page, **Make a key** creates the tunnel's private key on the server, seals it, and shows only the public key to give to the other end; applying it asks for your password. **Status > WireGuard** shows each peer's last contact and traffic once you read the device.
- **Settings > General**: the card **Time and NTP for all devices**. Devices that differ show **Adopt device value** or **Revert to profile**.
- **Settings > Schedules**: the backup settings card (**Keep per device**) and the automatic backup schedule.
- **Settings > Integrations**: one card per Home Assistant feature. Each card has a status pill: Not set up, Off, On, Connected or Failed.

## How to use it

1. Open the setting you want. Read the preview of what will change.
2. Press apply. OpenManage takes a backup first, then applies the change. If contact with the device is lost for 60 seconds, it rolls back by itself. On a router, a change to the network, firewall or Smart Queue settings also checks the internet (gateway, a public address, a name lookup) before and after, and rolls back when it worked before and no longer does.
   Before applying, OpenManage checks whether the change could cut its own way to the device (the network, port or bridge it connects through, SSH, the firewall, a Wi-Fi link). If so, it refuses with a plain reason. A change that only touches that path shows why in the review and asks you to type the device name.
   In Advanced mode, **Settings > Interfaces** lists the device's networks and bridges. You can add or remove a network, and add a bridge or change its ports. OpenManage refuses to remove a network something else still uses, or the one it manages the device through.
   In Simple mode, **Settings > Interfaces** shows an **Internet** card (how the device connects, the login name, no password) and a **Local network** card (the device address and the addresses it hands out). Change them with the fields below the cards.
   In Advanced mode, **Settings > Firewall > Zones** adds, edits and removes firewall zones and says which networks each zone holds. A network belongs to one zone. OpenManage refuses a zone that would block its own way in, a network the device does not have, or a zone that rules or forwardings still name. In the same area, **Zone forwarding** lets traffic go from one zone to another (never wan to lan), **Address translation (NAT)** changes the sender address for traffic leaving a zone, and **IP sets** keep named lists of addresses that rules can match. **Interfaces** also has IPv6 options (prefix to hand out, fixed address, prefix to ask the provider for) and a site-wide **IPv6 private prefix (ULA)** that keeps local addresses stable when the provider changes your public prefix. Any change that makes devices on a network reconnect needs your tick, and the server checks it.
3. OpenManage connects again and checks that the new values are there.
4. To undo later, use **Undo** on the change in the recent changes list. Undo skips rows that did not change anything.

To restore a backup, open the backup and press **Restore this backup**. The restore asks you to read what happens, then type the device name. The button stays off until the name matches. The restore also asks for your administrator password. Before it replaces anything, OpenManage saves the current configuration as a new backup, so you can undo the restore. After the restart it checks Wi-Fi, DHCP and the internet, and tells you if something is not working.

A backup that OpenManage can never restore (for example, one without the device's board details or without an Ed25519 SSH host key) is marked **CANNOT RESTORE** in the list. Its restore action is off and names the reason. If a restore is refused after the dialog opens, the reason appears next to the disabled **Restore and reboot** button. Success messages for backup, delete and restore appear as a short toast, so the list does not jump. On a phone, the row actions sit in an **Actions** menu. A backup that matches the device right now says **Matches device now**; older ones say when they last matched.

## Safety and limits

- Backups are encrypted and stored in the database. A download asks for your password and warns that the file holds secrets.
- You can keep 1 to 20 backups per device. The backup taken before a firmware flash is always kept.
- If a device changes outside OpenManage, it shows **drift**, so you can see that its settings no longer match the last record.
- The Firewall area shows raw UCI read-only. You cannot break the firewall by typing into it.
- Wi-Fi names and passwords change only when you change them as part of a setting you chose.
- Undo does not cover the management address step or router setup.

Design notes: ../dev/design/settings.md
- In Simple mode the page list ends with a line naming the pages that need Expert. A review and the Recent changes list name each change in plain words (for example "Edit firewall zone “wan”") and show only the options that change; Off and On replace 0 and 1. The WireGuard page lists a peer card only for a tunnel the device has. A choice that can be left unset offers "Not set (device default)". A new empty bridge does not ask you to confirm that devices reconnect.

When you change the address of the router, OpenManage first checks the other devices. If one has a fixed gateway or DNS that points at the old address, it stops and names the device. Change that device first (set its gateway and DNS to the new router address), then move the router.
