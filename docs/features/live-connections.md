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
