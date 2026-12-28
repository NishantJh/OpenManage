# Live connections

See the connections open on the main router right now, grouped by home device. Nothing is collected in the background and nothing is stored, unless **Sites visited** is on (below).

## Where to find it

- **Map** in the sidebar, then the **Live connections** tab. Press **Show now**.
- Country blocking is the **Country blocking** section below the map on the same tab.

## How to use it

1. Open **Map** and choose the **Live connections** tab.
2. Press **Show now**. The router is read once, on demand.
3. For connection sizes in bytes, install `nlbwmon` on the main router. Without it, only connection counts show.

## Safety and limits

- Main router only. Access points do not have the full connection table.
- A snapshot, not a graph. The card does not poll.
- Connections that are offloaded can read low. Flow offloading skips the router's byte counters.
- The card shows the largest devices and their top destinations, not every connection.
- No reverse DNS is used.
- If no router has been read yet, the card says so. Administrators only.

Design notes: ../dev/design/bandwidth.md

## Website names

Each destination shows a site name above its address when one is known. Names come from, in order:

1. Your DNS server's query log, if it can be read (below).
2. The router's DNS log (needs dnsmasq query logging). OpenManage never turns logging on by itself. When it is off, the card links to **DHCP and DNS** in the device settings, where **Log DNS lookups** turns it on. The log holds the sites your devices visit, in the device's memory only.

Without a name, the row shows who owns the address, for example "Google server" (IP to ASN data by [DB-IP](https://db-ip.com), looked up on your server). Devices that use their own encrypted DNS can only be shown this way.

### Your DNS server

OpenManage can read site names from AdGuard Home and Pi-hole 6 or newer. No other DNS server is supported yet.

If AdGuard Home runs on your main router, there is nothing to set up: OpenManage reads its query log over the connection it already uses. AdGuard Home saves that log in batches, so the newest lookups can take a while to show a name.

If AdGuard Home or Pi-hole runs on another device, connect it:

1. Open **Settings** and find **Site names from your DNS server**.
2. Under **DNS server address**, type its web address (for example `http://192.168.1.1:3000`), then the user name and password. For Pi-hole, leave the user name empty and use the web password or an app password.
3. Press **Test and save**.

OpenManage only reads the log, and only from an address on your home network. The password is stored encrypted. The server's query logging must be on. Pi-hole shares only its newest few hundred log lines, so fewer names show than with AdGuard Home, especially on a busy network.

## Sites visited

Turn on **Sites visited** in **Settings** to keep a 14-day list of top sites per device. OpenManage then reads the main router's open connections every 5 minutes (one small read, nothing sent to your devices or the Internet). This needs [usage tracking](usage.md) on. See the list under a device's **Sites** tab. Data amounts need byte counting and are only those of connections seen open; "–" means not counted (flow offloading skips counting). Hosting server names such as `1e100.net` are shown as the company ("Google server"). The tab says where names come from, and warns when the DNS log is off or the DNS server cannot be read.

## Device totals

Open a device to see its traffic for the last 24 hours, all connections together. It needs per-device usage (nlbwmon on the router, see [Usage](usage.md)); without it only the open connections are shown. The number next to the device name counts open connections only.

## Destination map

The **Where connections go** map shows the countries of the top destinations in the current live view. It is built from the same live read as the device list, so nothing is stored and the map does not poll. IPv4 destinations are placed with the offline DB-IP Lite Country database; IPv6, private and unknown addresses are left off. The map and the country list show the required attribution: **IP Geolocation by DB-IP**, linked to [db-ip.com](https://db-ip.com), with the DB-IP month the data came from. The database is refreshed monthly by the project's update workflow.

## Country blocking

Country blocking is network-wide on the main router. OpenManage keeps the country list; the router gets runtime nftables rules and stores no country sets on flash.

1. Open **Map**, choose the **Live connections** tab, and find the **Country blocking** section below the map. Choose a country and press **Preview block**.
2. Read the warnings. Blocking a country can break apps and websites whose CDN, VPN or shared-hosting IP addresses are in that country, even when the app itself is not from there. Existing connections stop, the router itself is not blocked, IPv6 is not blocked, and the rules are lost on reboot.
3. Tick the acknowledgement and press **Block**. OpenManage applies the rules, reads them back, and saves the country in its own list.
4. To allow the country again, press **Unblock** on its row.
5. After a router reboot, press **Re-apply to router** to send the saved list again.

Large countries can have many IPv4 ranges. The preview shows the range count and rule size, and warns when a set is large enough that a small router may take longer or run low on memory. If flow offloading is on, established connections may bypass the block until they close.

Design notes: ../dev/design/geo-block.md
