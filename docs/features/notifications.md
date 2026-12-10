# Notifications and alerts

Get device alerts and a weekly digest in a chat or on your phone. Alerts name the device and its new status only.

## Where to find it

- **Settings > Notifications**: **Add a chat destination**. The kinds are Telegram, Discord, ntfy (alerts) and Gotify.
- **Send device alerts to**: pick one destination, or **Nowhere (alerts off)**.
- **Settings > Schedules**: **Weekly digest** (day and hour, server time), and **Automatic checks**.
- **Settings > Integrations**: the Home Assistant cards.

## How to use it

1. Press **Add a chat destination**, pick the kind, and enter the token, webhook or topic.
2. Save. The token or webhook is stored encrypted and is never shown again.
3. Pick the destination in **Send device alerts to**.
4. In **Settings > Schedules**, turn on **Weekly digest** and choose the day and hour.

## Safety and limits

- Tokens and webhooks are stored encrypted.
- A destination that points at the OpenManage computer, a link-local address or `0.0.0.0` is refused with a plain reason.
- Alerts come from automatic checks, which are one switch for all devices.
- **Find chat ID** returns an empty list when no chat has messaged the bot yet; send a message first, then look again.
- Guest Wi-Fi QR codes can be sent to the same chat destinations. See [Guest Wi-Fi](guest-wifi.md).
- Delivery depends on the external service. If a message does not arrive, check the destination's status in this list.

Design notes: ../dev/design/settings.md
