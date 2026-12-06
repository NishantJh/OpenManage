# Mesh: add an access point without a cable

Part of the [docs](../README.md). For the design behind it, see [one-button setup](../dev/design/one-button-setup.md) section 8.

## Without OpenManage

You would set up 802.11s or WDS by hand on every access point, match the mesh ID and key, pick a channel, and hope the link comes up before you lose access.

## With OpenManage

A mesh links access points to each other **over Wi-Fi**, for rooms a cable cannot reach. If your access point is already cabled to the router or a switch, you do not need one: roaming between rooms works with the same Wi-Fi name and fast roaming (**Wi-Fi**, **Roaming**). The wizard checks this itself (it reads whether the access point reaches your router over a cable or Wi-Fi), falls back to your **Plugged into** answer when it cannot tell, and says so on the mesh step, and offers **No, just add it** first.

Add the access point first with **Add a device**. In the wizard, choose **Join a mesh?**, then **By Wi-Fi**. The **Mesh** card on the **Wi-Fi** page shows the groups you already have, and the **VLAN plan** page has the same **Link by Wi-Fi** card.

## What it does

- **Joins access points into one Wi-Fi group** so devices roam between rooms.
- **Uses WPA3 SAE** for the wireless backhaul.
- **Tests the link before you unplug.** It checks the signal, applies with a 5-minute rollback, and asks you to unplug the temporary cable only after a wireless peer is visible.
- **No-cable mode.** If an access point has no setup cable, pick **No cable** at the link step. Every node gets its own 5-minute rollback, and at least one access point must stay cabled as the way back.
- **Undo.** The **Link by Wi-Fi** card has an undo. Each access point goes back to its old channel, mesh setting and bridge setting.

## Limits

- **At least two access points.** One access point cannot form a mesh.
- **One access point must stay cabled** in no-cable mode. It is the way back for the others.
- **Wi-Fi uses about half the speed per hop.** Use a cable where you can.
- **5 GHz non-DFS channels are preferred.** The card offers 36-48 and 149-161; 2.4 GHz (1, 6, 11) is the fallback. A weak signal (below about -75 dBm) is refused.
- **The radios reload.** Clients reconnect briefly when the mesh is applied.
- **Matching Wi-Fi packages.** Every node needs a matching `wpad-mesh-*` build. The card checks this and can swap the package; Simple mode picks the build for you.
- **Access points only.** A router keeps its cable to the Internet.
- **The no-cable mode is newer.** Its lab retest is pending. Treat the first run as a test.

## What it never does

- Change your SSIDs or passwords.
- Leave a failed link in place: the 5-minute rollback restores the old settings.
- Link a router by Wi-Fi.
