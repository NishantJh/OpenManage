# Usage

See the traffic per interface, per device and per Wi-Fi client. OpenManage collects the numbers only while it runs.

## Where to find it

- **Usage** in the sidebar.
- To turn tracking on, open a device's page, go to the **Overview** tab and press **Turn on usage tracking** in the **Ports** card.
- The **Ports** card shows cable link and speed for each port, and names a switch or device you saved on that port (Network → Topology). A port with link but no known device reads **Link up**.
- For connections open right now, open **Map** and choose the **Live connections** tab. See [Live connections](live-connections.md).

## How to use it

1. Turn on usage tracking for the router.
2. Open **Usage**. The numbers appear after the next few readings, about every 5 minutes.
3. Read the traffic by interface, by device or by Wi-Fi client. Downloaded and Uploaded are always from the clients' side, so a Wi-Fi or LAN port shows what its devices downloaded and uploaded. The Downloaded and Uploaded totals on a device card count the traffic once: the Internet port on a router, the uplink port on an access point (set it under **Edit wiring**). On a narrow screen a wide table scrolls sideways.

## Safety and limits

- Data is collected only while OpenManage is running.
- Data expires after 30 days. You can also delete it.
- Only administrators can turn tracking on. Other users see "An administrator can turn it on."

## Internet health

The **Internet health** card at the top of **Usage** shows how your Internet line works, with the speed tests you already ran.

- A banner says if the Internet works, with the number and length of drops in the range. If the line is down, it says "Internet is down now". If it is slow or unstable, it names what is wrong (lost data, slow replies or unsteady delay). With less history than the range, a line says "Measured so far" and how long.
- With no router yet but other devices added, the card says so and links to **Internet**, where you press **This is my router**.
- Four tiles grade up time, delay (against what is normal for you over 7 days), steadiness (jitter) and lost data.
- "Good for" rates video calls, online games, 4K streaming and browsing.
- A strip shows when the line was up, lost some data, or was down.
- One chart shows delay with the usual range, your normal, outages and lost data. Point at it, tap it, or use the arrow keys to read a time.
- "What happened" lists drops with a likely cause (your provider's line, or further out), slow periods and address changes. "Last speed test" shows the latest test and the last five, with a link to Speed & smart queue.
- Always open Fine-tune (Settings > Appearance) also shows the gateway line and connection facts (type, public IP with "CGNAT" for 100.64.x.x or "double NAT" for other private addresses, up time, address changes, gateway, DNS). They come from the last network check. The gateway counts as a problem only when the internet is down too (many modems ignore pings), and one lost ping is a finding only when the last half hour of samples shows loss. "Slow" means three times this router's usual delay, at least 100 ms (150 ms until a week of samples exists).
- Your router sends 4 tiny pings a minute to its gateway, 1.1.1.1 and 9.9.9.9. That is about 1 KB a minute. The card never runs a speed test or a download.
- Pick 1 hour, 24 hours or 7 days. History is kept 7 days.
- Administrators can turn **Measure every minute** off.

Design notes: ../dev/design/bandwidth.md
