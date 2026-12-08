# Devices

Part of the [docs](../README.md). For the details behind the scenes, see [operations](../operations.md) and the [API](../api.md).

## Without OpenManage

You would generate SSH keys, copy them to each device, check the host fingerprint by hand, and edit files under `/etc/config`. To check on health, you would run `logread` and `ubus` by hand, one device at a time.

## With OpenManage

Click **Add a device**, follow the steps, and confirm the fingerprint. After that, health, reboots and alerts are buttons on the device page. You never have to type a command.

For a brand-new access point, the wizard tells you whether this PC must leave its network (a PC with one cable port and no Wi-Fi will), shows where to paste the lines in the device web page, and searches for the device after you plug it into your router. If it finds nothing it asks for the network range without moving the step counter backwards. The device is named by its hostname or model, not its address twice. If you factory reset a device OpenManage already knows, it offers to reconnect the old record so its name and backups stay. A fresh device has no password, so the wizard offers to set one and shows it once.

![Add a device wizard](../images/add-device-wizard-light.webp)

## What it does

- **Adds a device in one guided flow.** OpenManage connects over SSH and remembers the device's host key. If the key later changes, OpenManage notices, so a swapped or spoofed device does not go unseen.
- **Shows health at a glance.** You see whether a device is online, its uptime, load, memory, and how many Wi-Fi clients it has. Monitoring is opt-in per device, so you choose which devices are watched.
- **Runs named maintenance actions,** such as reboot. The browser never sends a free-form command. The server runs only the named actions it knows about.
- **Resets a device to factory settings** (admins). On the device page, Maintenance, **Reset device to factory settings**: it offers an encrypted backup first, warns that the device loses its settings and password and leaves OpenManage, asks you to tick the erase box, type the device name and re-enter your password. To manage it again, add it with the add-device wizard; it offers to reconnect the old record so name and backups stay. The audit log notes whether a backup was on file.
- **Finds a device** by blinking its status light: Device page, Tools tab, **Find this device** (only if OpenManage found a light to blink).
- **Sends alerts to your phone** through ntfy or Gotify. Telegram and Discord are used for guest QR codes. See [guest Wi-Fi](guest-wifi.md).
- **Keeps a record.** Each change is logged with who made it and when. The audit trail is kept for 90 days. Roles control who can do what.
- **Shows the topology.** Device pictures and a topology view show what is plugged into what. The Map, Usage and Addresses pages use the same place for each device, so the names and positions match everywhere.
- **Speed tests between two devices.** On an access point's page, the **AP speed test** card tests the link to another device. A small tool called `iperf3` is installed on each device that does not have it, after you type the device's name to confirm. The test uses the link for about 20 seconds. Nobody is disconnected. See [AP speed test](ap-speed-test.md).

## How to use it

From the home page, choose **Add a device** and follow the guided steps. When the device is added, the next step is usually [backups and settings](backups-and-settings.md), so you have a backup before you change anything.

## What it never does

It never runs arbitrary commands. It never changes a device you did not ask it to change. It never disconnects clients unless you opt in.

## Home "Needs you": some checks could not run

If a check cannot run (for example the firmware check cannot reach the release server), the card says which one and why, in plain words. Press Retry: it runs the checks again, shows "Checking", then "Checked again just now." or the error. A slow internet link used to trip the firmware check; it now waits 8 seconds.
