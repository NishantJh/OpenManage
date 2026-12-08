# DFS channels

Use the 5 GHz radar channels (DFS) where your country allows them. OpenManage checks the radar rules before it offers a channel, and it waits for the radar check before a channel is used.

## Where to find it

- **Wi-Fi > Channels**: the **Auto channel** card has the switch **Allow DFS channels**. Tick it and press **Save options**.
- Device **Settings > Wireless**: the channel picker offers the radar channels once DFS is allowed.

## How to use it

1. Tick **Allow DFS channels** and press **Save options**.
2. In a device's **Wireless** settings, pick a DFS channel. Read the preview, then apply.
3. The apply card counts down the radar check, about one minute. The radio is silent during the countdown.
4. If the radio does not come up within 180 seconds, the old channel comes back.

## Safety and limits

- DFS works on 5 GHz only. Channels 52 to 144 can be offered, except 120 to 128, which are weather radar and are never offered.
- The country must have radar rules on the device. If it does not, DFS is refused and the message names the country. If OpenManage cannot read the rules, it refuses DFS.
- A DFS change is refused on a radio that carries an uplink or mesh link.
- A channel the device reports unavailable, for example after recent radar, is refused.
- OpenManage never changes your country setting.
- Some countries, such as India, have no radar rules in the stock regulatory database. The fix changes the device's own regulatory file. It is opt-in, shown as a diff, undoable, and a device-side timer restores the original unless the health check passes. It is never automatic. A `wireless-regdb` package update can replace the file. The card then checks again and offers the fix if the rules are missing.

Design notes: ../dev/design/dfs.md
