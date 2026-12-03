# Guest Wi-Fi

Administrators can also see the guest password as text (eye button, copy button, hides after 30 seconds; each reveal is logged). Visitors still scan the QR code.

Part of the [docs](../README.md). Deeper: [guest design](../dev/design/guest-wifi.md).

## Instead of the terminal
Without OpenManage: build a guest network by hand, generate a QR string, print it. With OpenManage: pick the network, show or send the QR, or make a temporary key.

## What it does
- **QR code** for an existing guest network, to show on screen or send to Telegram or Discord.
- **Temporary guest keys** that expire.
- Optional Telegram bot.
- A shared guest network without a VLAN is possible; the page says plainly that guests then share your home network. For real separation use [VLANs](vlans.md).
