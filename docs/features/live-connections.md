# Live connections

Part of the [docs](../README.md). For the design behind it, see [bandwidth design](../dev/design/bandwidth.md).

## Without OpenManage

You would read `/proc/net/nf_conntrack` on the router, or run `conntrack` or `ss` by hand, and guess which home device owns each connection.

## With OpenManage

Open **Usage**, then the **Live connections** card. Press **Show now**.

## What it does

- **Shows the open connections on the main router right now,** grouped by home device.
- **Names the service and port** when it can, and shows bytes since each connection opened.
- **Reads on demand only.** Nothing is collected until you press **Show now**, and nothing is stored.
- **Admin only.**

## Limits

- **The main router only.** It reads the router with the Internet port. Access points do not have the full table.
- **A snapshot, not a graph.** It shows the connections at the moment you press the button. It does not poll.
- **Byte sizes need accounting.** If byte accounting is off, only connection counts are shown. Install `nlbwmon` on the main router for sizes.
- **Offloaded connections may read low.** Flow offloading skips the router's byte counters after setup.
- **Top rows only.** The card shows the biggest devices and their top destinations, not every connection.
- **No reverse DNS.** Names come from your stored devices and leases, not from the internet.

## What it never does

- Store the connection table.
- Poll in the background.
- Change any setting.
