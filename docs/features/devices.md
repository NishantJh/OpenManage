# Devices

Add OpenWrt devices, see their health, and run named maintenance actions. Each device has one page with its settings, status, tools, backups and firmware.

## Where to find it

- **Devices** in the sidebar. The **Add a device** button is also on **Home** and in the command palette.
- The device page has the tabs **Overview**, **Settings**, **Status**, **Tools**, **Backups** and **Firmware**.
- **Status > Services** lists the programs the device starts at boot. Administrators can start, stop, restart, and turn each one on or off at boot. Network and SSH cannot be stopped here, and the firewall cannot be stopped, so a click cannot lock you out. On a device that gives out DHCP and DNS, `dnsmasq` and `odhcpd` cannot be stopped or turned off; on a device with a mesh or Wi-Fi uplink, `wpad` cannot. Scheduled tasks follow the same rule. Restart stays allowed. The list is read when you open the tab (**Read now** reads it again); each change is read back from the device, and the read repeats for a few seconds until the state matches what you asked. A service with no process of its own, such as the firewall, shows **Active** and offers Restart. The Activity page names the service and the action. A line under the table says what a click is doing and that it worked; a stop-only script such as `umount` shows **Stops at shutdown**. On a narrow screen the table scrolls sideways and says so.
- **Settings > Scheduled tasks** lists what the device does on a timer. It is read when you open it. Press **Add a task**: pick what to do (restart or start a service, run a script found on the device, restart the device), pick when (every few minutes, hourly, daily, on chosen weekdays, monthly), and save. Times follow the device's clock, shown on the page. Scripts must be executable files in `/root`, `/usr/local/bin`, `/etc/scripts` or `/opt`. You can also run a custom command and edit the whole list as text; both need the device name typed, and a command that could lock you out needs a second tick. Tasks made by the Wi-Fi schedule are shown but cannot be changed here. The device keeps a copy of the old list and OpenManage puts it back if a change is not saved correctly. Activity names each change.
- **Settings > Startup** shows which services start at boot, with a button to turn each on or off, and the **startup script** (`/etc/rc.local`), commands that run once at the end of every boot. Editing it needs the device name typed; the device checks the syntax first and keeps the old script as a backup. A command that never finishes stops the device finishing its start-up, so end long commands with `&`. A change takes effect at the next restart.
- **Status** reads the device when you open the tab. The last read shows at once with its age while the new one runs, and stays if the device cannot be reached. A read under 15 seconds old is not repeated. **Logs** are read when you open **Logs**. **Settings > Scheduled tasks** and **Startup** read the same way. A read-only user sees only the last read.
- **Status > Connections** shows how many connections the device tracks. An access point does not track the traffic it only passes between cable and Wi-Fi, so its number is at or near zero and the page says so. Administrators get a button to the router's [live connections](live-connections.md). **Status > Counters** lists each firewall rule that counts traffic, with its chain.
- **Status light** card on the Overview: see [status-light.md](status-light.md).
- **Tools**: **Find this device** (blinks the status light, only if OpenManage found one) and the maintenance actions, such as reboot and factory reset. **Find this device** is also in the device page's **More actions** menu.
- **Devices > Checks**: health checks for all devices.
- **Settings > Schedules**: the **Automatic checks** switch and its interval. It is one switch for all devices.

## How to use it

1. Press **Add a device** and enter the device address. If the address is already added, the address field says so once. Press Escape to dismiss the leave prompt and stay in the wizard.
2. Check the host key fingerprint shown in step 2, then confirm it.
3. Enter the root password. A fresh device has no password. The wizard then offers to set one and shows it once.
4. For a new access point, the wizard tells you where to paste the lines in the device web page, and searches for the device after you plug it in.
5. Read a backup before you change anything. See [Backups and settings](backups-and-settings.md).

If a check cannot run, the card **Needs you** on Home says which check and why. Press **Retry**.

**Damaged password file:** if a device has no root line in `/etc/shadow`, the password lands in `/etc/passwd`, and the device web page cannot sign in. OpenManage says so in **Settings**, **Access**, **Sign-in keys and password**. Press **Make a new password** to repair it.

**Reset a device to factory settings** (administrators): on the device page, Maintenance, **Reset device to factory settings**. A reset device comes back as 192.168.1.1 with its own DHCP server, which clashes with a home router, so reset only at the device with its LAN cable unplugged. The page needs an encrypted backup (taken with **Back up first**, at most 24 hours old), then asks you to tick that you are at the device with the cable unplugged, tick the erase box, type the device name and re-enter your password. To manage it again, add it with the add-device wizard; it offers to reconnect the old record so the name and backups stay. The audit log notes whether a backup was on file.

**Run check** also tests the internet connection (WAN state, gateway and internet ping), name lookups (own and upstream servers, made-up answers, DNS leaks, DNSSEC when on), the clock and unexpected restarts. Each finding says what is wrong and how to fix it; the numbers are under it. Online devices are re-checked every 15 minutes in the background. Only built-in device tools are used. Targets: the gateway, 1.1.1.1, 9.9.9.9 and the device's own DNS servers.

## Safety and limits

- The browser never sends a command. The server runs only the named actions it knows.
- The host key is pinned. If it changes, OpenManage refuses the device and shows the new fingerprint. You decide whether to accept it.
- Automatic checks are one switch for all devices, not one per device.
- Alerts go to the destination you choose. See [Notifications](notifications.md).
- Each change is logged with who made it. The audit trail is kept for 90 days. Roles control who can do what.
- Clients are never disconnected unless you opt in.
- **Settings > Startup** reads the device the first time you open it, so the list is not empty. Turning a service on or off at boot shows what it is doing on the button.
- Fleet settings, Time: choosing a city also sets the zone name on the devices. **Revert to profile** shows a line while it reads the device, until the preview appears.
- A **Settings > Scheduled tasks** read also reads the services, so the Add-task form can offer them. The boot toggle takes a few seconds on small devices because it waits for the device to confirm; the button says what it is doing.
- **Status** and **Tools** tabs show in both modes. A **Degraded** device answers, but OpenManage could not sign in or read all of it; run a check for details. A device that refuses the sign-in (reset, or its key removed) is Degraded, not Online. A command that does not finish in time is given up on, so one stuck device does not stop the checks of the others. A check that runs out of time is still recorded, and the device shows **Degraded**.

Design notes: ../dev/device-data.md

The device **Health** card shows processor, memory, storage and, when the device has a sensor, its hottest temperature in °C. The scheduled check reads these, so the card fills without a manual check. **Run check** reads them again. The temperature turns red 10 °C below the sensor's own hot or critical limit, or at 80 °C when the device reports no limit or a higher one. A device with no sensor shows no temperature tile.

The **Your devices** list on Home and the **Devices** page (cards and table) show the same temperature. It is left out for a device that has no sensor, is offline or not checked yet, or has no reading from the last 2 hours. Viewers do not see it.
