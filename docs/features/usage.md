# Usage

See the traffic per interface, per device and per Wi-Fi client. OpenManage collects the numbers only while it runs.

## Where to find it

- **Usage** in the sidebar.
- To turn tracking on, open a device's page, go to the **Overview** tab and press **Turn on usage tracking** in the **Ports** card.
- The **Ports** card shows cable link and speed for each port, and names a switch or device you saved on that port (Network → Topology). A port with link but no known device reads **Link up**.
- For connections open right now, see the **Live connections** card on the same page. See [Live connections](live-connections.md).

## How to use it

1. Turn on usage tracking for the router.
2. Open **Usage**. The numbers appear after the next few readings, about every 5 minutes.
3. Read the traffic by interface, by device or by Wi-Fi client. Downloaded and Uploaded are always from the clients' side, so a Wi-Fi or LAN port shows what its devices downloaded and uploaded. The Downloaded and Uploaded totals on a device card count the traffic once: the Internet port on a router, the uplink port on an access point (set it under **Edit wiring**). On a narrow screen a wide table scrolls sideways.

## Safety and limits

- Data is collected only while OpenManage is running.
- Data expires after 30 days. You can also delete it.
- Only administrators can turn tracking on. Other users see "An administrator can turn it on."

Design notes: ../dev/design/bandwidth.md
