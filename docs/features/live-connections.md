# Live connections

See the connections open on the main router right now, grouped by home device. Nothing is collected in the background and nothing is stored.

## Where to find it

- **Usage** in the sidebar, then the **Live connections** card. Press **Show now**.

## How to use it

1. Open **Usage** and find the **Live connections** card.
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
