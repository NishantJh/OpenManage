# Live connections

See the connections open on the main router right now, grouped by home device. Nothing is collected in the background and nothing is stored.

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
- Names come from your stored devices and leases. No reverse DNS is used.
- If no router has been read yet, the card says so. Administrators only.

Design notes: ../dev/design/bandwidth.md

## Website names

Each destination shows a name above its address when one is known. The name comes from the device's DNS log (what a device asked for, needs dnsmasq query logging on the router), or else from a reverse lookup of the address, which often gives a hosting name. Devices that use their own DNS or DNS over HTTPS show the address only. OpenManage never turns logging on by itself. When it is off, the card says so and links to **DHCP and DNS** in the device settings, where **Log DNS lookups** turns it on. The log holds the sites your devices visit, in the device's memory only.

## Device totals

Open a device to see its traffic for the last 24 hours, all connections together. It needs per-device usage (nlbwmon on the router, see [Usage](usage.md)); without it only the open connections are shown. The number next to the device name counts open connections only.

## Destination map

The **Where connections go** map shows the countries of the top destinations in the current live view. It is built from the same live read as the device list, so nothing is stored and the map does not poll. IPv4 destinations are placed with the offline DB-IP Lite Country database; IPv6, private and unknown addresses are left off. The map and the country list show the required attribution: **IP Geolocation by DB-IP**, linked to [db-ip.com](https://db-ip.com), with the DB-IP month the data came from. The database is refreshed monthly by the project's update workflow.

## Country blocking

Country blocking is network-wide on the main router. OpenManage keeps the country list; the router gets runtime nftables rules and stores no country sets on flash. The feature is behind a compile-time gate until the lab proof passes, so the section says it is still being tested.

1. Open **Map**, choose the **Live connections** tab, and find the **Country blocking** section below the map. Choose a country and press **Preview block**.
2. Read the warnings. Blocking a country can break apps and websites whose CDN, VPN or shared-hosting IP addresses are in that country, even when the app itself is not from there. Existing connections stop, the router itself is not blocked, IPv6 is not blocked, and the rules are lost on reboot.
3. Tick the acknowledgement and press **Block**. OpenManage applies the rules, reads them back, and saves the country in its own list.
4. To allow the country again, press **Unblock** on its row.
5. After a router reboot, press **Re-apply to router** to send the saved list again.

Large countries can have many IPv4 ranges. The preview shows the range count and rule size, and warns when a set is large enough that a small router may take longer or run low on memory. If flow offloading is on, established connections may bypass the block until they close.

Design notes: ../dev/design/geo-block.md
