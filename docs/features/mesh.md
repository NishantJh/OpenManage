# Mesh: add an access point without a cable

Join access points into one Wi-Fi group over the air, for rooms a cable cannot reach. Devices then roam between rooms on the same Wi-Fi name. A cabled access point does not need a mesh link for roaming.

## Where to find it

- **Add a device**: in the wizard, choose **Join a mesh?**, then **By Wi-Fi**. If the access point is already cabled, the wizard offers **Cable now, Wi-Fi later**. **No, just add it** skips the mesh.
- **Wi-Fi > Networks > Mesh**: your mesh groups and their status.
- **Link by Wi-Fi (WPA3 SAE mesh)** card: on the **Connections > VLAN plan** page (below the VLAN wizard, where it also offers the automatic Wi-Fi software swap) and on the device page. It has the **Mesh link ID** field, the **No cable** option and the **Undo Wi-Fi link** button.

## How to use it

1. Add the access point with **Add a device**. Choose **Join a mesh?**, then **By Wi-Fi**.
2. On the **Link by Wi-Fi** card, enter the **Mesh link ID** and apply. The card checks the signal first. The check also scans Wi-Fi that devices are using, so they may lag for a moment.
3. The link applies with a 5-minute rollback. Unplug the temporary cable only after a wireless peer is visible. A node with the link set up but no peer shows **No wireless peer yet** (not "configured"), with a note to keep the cables in; the access point restores itself within 5 minutes, or use **Undo Wi-Fi link** to go back now.
4. **No cable**: pick **No cable** at the link step, tick each access point that has no cable, and enter the mesh link ID. At least one access point must stay cabled.
5. To undo, press **Undo Wi-Fi link**. Each access point goes back to its old channel, mesh setting and bridge setting. The button says **Undoing Wi-Fi link…** while it runs, and the old "Wireless mesh linked" text clears at once. A new link run clears the old undo message.

## Safety and limits

- At least two nodes are needed. Access points, and routers that have Wi-Fi radios, can be nodes. A router keeps its cable to the internet; an access point joins it by Wi-Fi.
- In no-cable mode, each access point undoes itself after 5 minutes unless every access point shows the new link with traffic. One access point must stay cabled as the way back. Press **Check signal** in the No cable section first: each ticked access point scans briefly and the app stores the signal. Without a stored reading the app says why: a Wi-Fi radio switched off on an access point is named (turn it on in Wi-Fi settings, then press Check signal, or use cable mode). The bridge spanning-tree setting of a no-cable access point is applied inside the same timed change, so a failed link restores it with everything else.
- Wi-Fi uses about half the speed per hop. Use a cable where you can.
- Prefer 5 GHz channels that are not DFS (36 to 48, 149 to 161). 2.4 GHz channels 1, 6 and 11 are the fallback. A weak signal is refused.
- Every access point needs the same `wpad-mesh` build. A different `-rN` revision of the same release is fine. A different release shows "Update firmware first". The card checks this and can install the right one: it shows **Update now** and how many devices are connected to each access point (Wi-Fi restarts there for a moment, so pick a quiet time), and **Change to wpad-mesh-…** per access point.
- Clients reconnect briefly when the mesh is applied. SSIDs and passwords are not changed.

Design notes: ../dev/design/one-button-setup.md

The Add device wizard offers the same nodes when you start a new mesh, so a router with radios appears in its list. A router is listed as a mesh member only when it reports Wi-Fi radios. A router with no radio is never listed.
