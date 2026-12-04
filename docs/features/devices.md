# Devices

Part of the [docs](../README.md). Deeper: [operations](../operations.md), [API](../api.md).

## Instead of the terminal
Without OpenManage: generate SSH keys, copy them to each device, check the fingerprint by hand, edit `/etc/config` files, run `logread` and `ubus` to see health. With OpenManage: click **Add a device**, confirm the fingerprint, done. Health, reboots and alerts are buttons, not commands.

![Devices](../images/add-device-wizard-light.webp)

## What it does
- **Add a device in one step.** OpenManage connects over SSH and pins the device's host key, so a swapped device is noticed.
- **Health.** Online or offline, uptime, load, memory, Wi-Fi clients. Monitoring is opt-in per device.
- **Maintenance actions** with names (for example reboot). The browser never sends a free-form command.
- **Alerts** to your phone with ntfy or Gotify, plus Telegram and Discord for guest QR codes.
- **Roles and audit.** Who changed what and when, kept 90 days.
- **Device pictures and a topology view** of what is plugged into what. The topology page, Map, Usage and Addresses all show the same place for each device.
- **Speed test between two devices** (not available yet; it opens after lab testing) (cable or Wi-Fi link). The first time, a small test tool (`iperf3`) is installed on each device that lacks it, after you type its name. It uses the link for about 20 seconds; nobody is disconnected.

## How to use
Home -> **Add a device**. Follow the guided steps. Next: [backups and settings](backups-and-settings.md).

## What it never does
Run arbitrary commands, change a device you did not ask about, or disconnect clients without your opt-in.
