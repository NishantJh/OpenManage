# Internet backup (dual WAN)

Part of the [docs](../README.md). Design: [dual WAN](../dev/design/dual-wan.md).

## Without OpenManage

You would install `mwan3` and `luci-app-mwan3` on the router, then fill in Network > Load Balancing: connections, tracking addresses, members, policies and rules.

## With OpenManage

Open **Internet** in the sidebar, then the **Dual WAN** tab. If the router does not have the `mwan3` package, OpenManage asks first and installs it after you type the device name. Pick the second connection and how it should work, press **Add to basket**, review, apply. Undo restores the old setup.

## What it does

- **Backup only** (recommended): the first connection is used. If it stops working, the second takes over. When the first works again, traffic returns to it.
- **Use both**: traffic is shared between the two connections. If one stops, the other carries everything.
- The router tests each connection by pinging three internet addresses. One lost ping does not switch the connection.
- The second connection can be a network you already have, or a free port of the router. A free port leaves your home network, so anything plugged into it loses its connection. You confirm that first.
- Nothing changes until you apply the basket. The router checks itself after the change and rolls back if it breaks.
- Needs an OpenWrt router and an administrator account.

**Fine-tune** under the card lists every connection, the order and share of each line, the policies and the rules. A router whose mwan3 setup was made by hand is not overwritten; OpenManage shows "Managed by hand".

## Limits

IPv6, a USB modem or phone as the second connection, and sending one device out one connection are planned. Tested only in a virtual lab so far.

## PPPoE second connection

If the second connection needs a PPPoE login, pick **PPPoE login** and enter the username. After you apply, set the password in **Settings > System > Device secrets**. OpenManage never asks for it in the basket.
