# Connections

See what is plugged into what. Answer the wiring questions OpenManage asks, record what you know about switches, and test a VLAN path.

## Where to find it

- **Connections** in the sidebar. Tabs: **Connections** and **VLAN plan**. The tagged path test is under **Local network > Path test** .
- On the **Connections** tab: the **Topology**, **Switches**, **Connections** and **Devices and ports** cards.
- The card **One question about your wiring** appears when OpenManage needs an answer.
- **Check connections** checks the links. Problems are listed under **Connection conflicts**.

- On the **Topology** card, the **Infrastructure** tab shows your network two ways: **Board** (the router with a lane under each port) and **Tree** (left to right). Phones show the Board. Switching between **Infrastructure** and **Topology** re-reads the saved store (no SSH), so connection and switch edits match in both views.

## How to use it

1. Open **Connections** and read the **Topology** card.
2. Answer **One question about your wiring** when it appears.
2a. On the **Topology** tab, a device shows only some clients. Press **+N more** under it to show the rest; press **Show fewer** to hide them.
2b. Open **Infrastructure**. If a device sits behind the wrong port, drag its card onto the right router port, switch or access point (admins only). On a phone or with the keyboard, press **Move** on the card and pick the place. OpenManage saves it as "You set this" and shows it on every page; press **Undo** in the message to take it back. Switch that OpenManage cannot log in to? Press **Add switch**, name it and pick where it plugs in, then drag devices onto it. Nothing changes on any device. It shows Internet, your router and its ports, Wi-Fi bands and VPN tunnels, with each device under the port it is plugged into. Each port has an icon and a speed light: orange under 1 GbE, blue 1 GbE, green above, grey no cable. A note such as "device can do 1 GbE" means the cable or port runs slower than the device behind it. Switch between **Board** and **Tree** at the top. Use the arrow or minus button to fold a branch, **Collapse all** to fold everything, **Find** to search, **Export** to save an outline, and **Full screen**. The buttons below switch Internet, VPN tunnels, Wi-Fi names and Channels on or off. **Link changes** at the bottom lists the last ports that went up, down or changed speed (kept 30 days, seen when OpenManage reads the device). The link detail drawer adds one line such as "Slowed to 100 Mbit on Dec 3" when a Wi-Fi link's speed changed by a quarter or more.
3. In **Devices and ports**, add a note to an Ethernet port to say what is plugged into it.
4. In **Switches**, record a switch by hand. OpenManage never reads or configures a switch.
5. Press **Check connections**. Fix a conflict on the map above it.
6. In **Local network > Path test**, press **Test a tagged path** to check a VLAN path before you apply it. See [VLANs](vlans.md).

## Safety and limits

- The page reads devices and changes nothing, except the notes you type and the path test.
- The path test writes a temporary VLAN interface on the router and one wired access point, pings across, then removes both. The configuration is always removed.
- A device you have just added can show **Unreadable** until you press **Refresh**.
- Port notes are stored only in OpenManage.

Design notes: ../dev/design/connections.md
