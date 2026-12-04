# Guest Wi-Fi

Part of the [docs](../README.md). For the design behind it, see the [guest design](../dev/design/guest-wifi.md).

## Without OpenManage

You would set up a guest network by hand on each access point, build the QR code string yourself, and print it out.

## With OpenManage

Pick the guest network. Then show or send its QR code, or create a temporary key that expires.

## What it does

- **Shows a QR code** for an existing guest network. You can display it on screen, or send it to Telegram or Discord.
- **Creates temporary guest keys** that expire on their own. Use these for visitors who will be around for a short time.
- **Optional Telegram bot** for guest access.
- **Shows the guest password to administrators.** Press the eye button to see it as text, and the copy button to copy it. It hides again after 30 seconds. Each reveal is logged. Visitors do not need the text. They can scan the QR code.

## A note on separation

A guest network without a VLAN is possible. The page tells you plainly that in this case guests share your home network, so they can reach your devices. If you want guests kept apart, use a guest [VLAN](vlans.md).
