# Connections

See what is plugged into what. Answer the wiring questions OpenManage asks, record what you know about switches, and test a VLAN path.

## Where to find it

- **Connections** in the sidebar. Tabs: **Connections**, **VLAN plan** and **Path test** (Expert mode).
- On the **Connections** tab: the **Topology**, **Switches**, **Connections** and **Devices and ports** cards.
- The card **One question about your wiring** appears when OpenManage needs an answer.
- **Check connections** (Expert mode) checks the links. Problems are listed under **Connection conflicts**.

- On the **Topology** card, the **Infrastructure** tab shows your network as a tree, left to right.

## How to use it

1. Open **Connections** and read the **Topology** card.
2. Answer **One question about your wiring** when it appears.
2b. Open **Infrastructure** on the Topology card. It shows Internet, your router, then one branch for each port, Wi-Fi band and VPN tunnel. A device sits under the port it is plugged into. Press the minus button on a branch to fold it. Use **Find**, **Zoom in**, **Zoom out**, **Whole map**, **Download** (an SVG file) and **Full screen** above the map. In the left panel, switch off Internet, VPN tunnels or single ports, or turn on Wi-Fi names and channels. **Link changes** lists the last ports that went up, down or changed speed (kept 30 days; seen when OpenManage reads the device). Tailscale and other tunnels show as branches too. A port is orange under 1 GbE and green above it. A note such as "device can do 1 GbE" means a cable or port runs slower than the device behind it.
3. In **Devices and ports**, add a note to an Ethernet port to say what is plugged into it.
4. In **Switches**, record a switch by hand. OpenManage never reads or configures a switch.
5. In Expert mode, press **Check connections**. Fix a conflict on the map above it.
6. In **Path test**, press **Test a tagged path** to check a VLAN path before you apply it. See [VLANs](vlans.md).

## Safety and limits

- The page reads devices and changes nothing, except the notes you type and the path test.
- The path test writes a temporary VLAN interface on the router and one wired access point, pings across, then removes both. The configuration is always removed.
- A device you have just added can show **Unreadable** until you press **Refresh**.
- Port notes are stored only in OpenManage.

Design notes: ../dev/design/connections.md
