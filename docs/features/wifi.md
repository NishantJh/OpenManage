# Wi-Fi

Manage your Wi-Fi networks, roaming, channels and clients in one place. OpenManage suggests changes from your own network's data and applies them only when you press a button.

## Where to find it

- **Wi-Fi** in the sidebar. Tabs:
  - **Networks**: each network card. The **Password** button shows its password. The **Mesh** card lists your mesh groups.
  - **Clients**: the Wi-Fi clients connected now. Each row shows the access point with the band and channel the client is on (for example "5 GHz, channel 36"; also shown on Home, device pages, Usage, Map and Topology, and left out when the last reading is old), a device-type icon guessed from the name (phone, tablet, laptop, TV, smart-home or other) and the maker and brand logo from the bundled IEEE OUI database when the MAC prefix is known. Select a client name to open its details, or an access point name to open that device (also on Home and device pages). **Disconnect** kicks one off Wi-Fi. **Why?** opens the device details on **Why & health** (the advice), with tabs for **Signal** (24 hours or 7 days), **Roams** (recent moves between access points and time on each), **Data** (use per day for 7 or 30 days), and **Sites** (top websites for 24 hours or 7 days, only after you turn on **Settings > General > Sites visited**; turn it off per device or **Clear history**; administrators and operators only). You can also open device details from a client row in **Usage**, a client on **Map**, or a client listed on a device page.
  - **Roaming**: **Make roaming better** (one list of problems, each with its own fix) and **Help phones switch access points**. Its **Fine-tune** holds 802.11v, band steering, signal thresholds, per-device status, **Roaming check**, **Roaming profile** and **Learned roaming settings**. When `nrsyncd` is missing on offline servers, the card's **Open Extra packages** button opens **Updates > Extra packages** directly so you can upload and confirm an `.apk`/`.ipk` package before clicking **Retry**.
  - **Channels**: the **Channel congestion** card and the **Auto channel** card.
  - **Wi-Fi users**: the advanced Wi-Fi sign-in (RADIUS), with **Add Wi-Fi user**. Administrators only.
- **More checks** on the **Networks** tab (administrators): best-practice checks.
- The floor plan is on the [Map](map.md) page.

## How to use it

1. Open **Roaming**. Problems are listed once, most important first.
2. Select **Review** on a problem. Its own changes open below it, already ticked, with the access points that restart Wi-Fi. Tick the confirmation, then **Apply**. The result and **Undo** stay in the same place. If OpenManage cannot fix it, the card says why.
3. To change several things in one run, use **Make my Wi-Fi better** under the list.

Advice never works against itself: an access point that devices should move to is not turned down, and on 2.4 GHz only channels 1, 6 and 11 are offered. After a change, only signal history since that change counts for that access point.
2. To use one set of roaming settings on every access point, press **Apply roaming profile** in the **Roaming profile** card. Keep the undo available.
3. Open **Channels** to see **Channel congestion** for each Wi-Fi device: one tile per channel, coloured by how busy it is, with the current channel outlined and a spectrum strip below. It reads the last stored channel scan; **Refresh** reloads the stored view. For automatic changes, turn on **Auto channel** to re-pick 5 GHz and 6 GHz channels every hour by congestion. It is off by default. It changes channels only in a quiet window (default 02:00 to 05:00, your local time) and only watches the rest of the day. Looking for neighbours takes the radio off its channel for a moment, so a radio with more than 3 devices is not scanned, and outside that window the hourly check scans only empty radios. A scan that fails says why. A DFS channel where radar was seen at least twice in the last 14 days is not picked again for that device. Or pick channels yourself.
4. To see a password, open the network card, press **Password**, then the eye button. It hides after 30 seconds. The copy button copies it.
5. In the **802.11k neighbour sharing and usteer steering** card, save a changed setting before pressing **Install & apply to APs**. The card says why the button is off.
   The button is also off when every access point already has steering installed, running and set as saved. It stays on if any access point is offline, could not be read, is not fully set up, or does not have your saved settings yet. With **Also help phones switch** ticked, it stays on until 802.11k/v is on everywhere it is supported.
   Each package installs on its own, after one feed refresh, so one missing package no longer blocks the others. The package list refresh stops after 60 seconds. A failed install names the reason (no feed, no space, would upgrade other packages), and a timeout names the step it stopped at.
   If only `nrsyncd` is missing and `umdns` and `iwinfo` are installed, the device does not use its package feed: OpenManage sends `nrsyncd`.
   Devices are set up side by side, each with its own time limit. `nrsyncd` starts only when every enabled Wi-Fi network is broadcasting; if one is not (for example it is on a switched-off radio), the device shows the counts and the network names, and nothing waits for it.
   **Not installed** means the device was checked and does not have the package. **Not checked** means OpenManage has no answer from the device yet; **Refresh** reads it.
   While it applies, each access point shows its step, result and time taken, with the usual time once OpenManage has three earlier runs. You can leave the page and come back. Mesh links, guest networks, speed tests, backups and package installs show the same view.

## Move devices to 5 GHz

Turn on **Prefer 5 GHz and 6 GHz (band steering)** in **Wi-Fi > Roaming > Fine-tune**, then press **Install & apply to APs**. Every 30 seconds OpenManage asks devices that sit on 2.4 GHz with a good signal to switch. A device can say no and stays connected. It does not need to have been seen on 5 GHz before.

How soon it asks again:

- No answer (for example, a sleeping phone): 2, 5, 15 and 60 minutes, then every 6 hours.
- Said no: 30 minutes, 6 hours, then once a day.
- Moved and came back: 5 minutes. After three moves in an hour: 1 hour.

An access point can go on listing a device that has moved to another one. OpenManage counts the newer connection, so the device is not shown moving back and forth. Its steering history says **old entry**.

To see what happened and why, open **Wi-Fi > Clients**, select the device, then **Roams > Moves to 5 GHz**. History is kept for 7 days. The access point needs 802.11v.

If **Make roaming better** says that 2.4 GHz sends as strong as 5 GHz or stronger, **Review** offers to lower the 2.4 GHz power. Far 2.4 GHz-only devices can get a weaker signal. You can undo it.

## Networks that must not roam

Open **Wi-Fi > Roaming > Fine-tune > Roaming check** and select **Never add roaming to** *network*. For that network:

- No roaming warnings or suggestions, on any page. Roaming history of devices on it is not judged (bouncing, clinging to a weak access point). Weak coverage and channel warnings still count these devices.
- Setup, the roaming profile and the 802.11k option never turn on 802.11r, k or v for it. Settings already on the device stay as they are.
- usteer stops steering it the next time you press **Install & apply to APs**. Nothing changes on a device before that.

## Disconnect a device from Wi-Fi

1. Open **Wi-Fi**, then **Clients**. You can also use **Connected now** on a device page.
2. Press **Disconnect** on the device's row and confirm.
3. The device drops off at once. It can rejoin with its saved password, so this is a nudge, not a block.

Administrators and operators only. It never runs by itself. Each use is in the audit log with the masked address.

## Access points check each other

With two or more access points, one listens for the others, only on a radio with no one connected, at night or during a health check. After a few days it knows the normal picture and warns if a neighbour stops hearing a Wi-Fi, or hears it much weaker. APs far apart show "unknown". It never restarts or changes anything. Turn it off on the Wi-Fi page under Access points check each other.

## Safety and limits

- Wi-Fi names and passwords are never changed on their own. Clients never rejoin without your say-so.
- Only administrators see passwords and the advanced checks.
- Bounce warnings (ping-pong) only look at static devices. Phones, tablets and laptops move between access points normally, so they are ignored.
- Automatic channel updates run only while OpenManage is running.
- Schedules and WPA3 options are set per network. A schedule switch restarts that radio for a moment, so other networks on the same radio drop briefly. The device waits (up to about 6 minutes) while OpenManage has a change waiting for confirmation, then switches.
- When you add an access point, OpenManage installs the full Wi-Fi build if there is room. The old build is saved and put back if something goes wrong.
- A device with no Wi-Fi radio gets no offer, no card and no Wi-Fi warnings around a firmware update. A radio whose driver failed still counts as a radio.
- The smart-home network changes one access point at a time and stops at the first one that does not confirm; that one is put back. An existing network keeps its security. Stopping its 5/6 GHz copy is a tick you choose.
- Installing a package from the internet (SQM, WireGuard, UPnP and others) first checks free space and refuses if it would upgrade other packages. Then you see "update the firmware first".
- Mesh and DFS have their own pages: [Mesh](mesh.md) and [DFS channels](dfs-channels.md).

Design notes: ../dev/design/wifi.md

Wi-Fi changes show each access point, its step and time while they run. Suggestions on the Networks tab open in a panel on the same page.
