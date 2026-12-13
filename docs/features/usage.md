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

## Internet health

The **Internet health** card at the top of **Usage** shows delay, dropped packets and jitter for your Internet line, with the speed tests you already ran.

- Your router sends 4 tiny pings a minute to its gateway, 1.1.1.1 and 9.9.9.9. That is about 1 KB a minute. It never runs a speed test or a download.
- If the Internet was down, the card says for how long, and lists past outages with their start and end.
- Pick 1 hour, 24 hours or 7 days. History is kept 7 days.
- Speed dots appear only for tests that ran from Speed & smart queue.
- Administrators can turn **Measure every minute** off.

Design notes: ../dev/design/bandwidth.md
