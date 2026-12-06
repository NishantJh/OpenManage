# DFS channels

Part of the [docs](../README.md). For the design behind it, see [Wi-Fi design](../dev/design/wifi.md) and [DFS for India](../dev/design/dfs-india.md).

## Without OpenManage

You would read `iw reg get` and `iw phy <phy> info`, pick a radar channel by hand, and wait for the channel availability check without knowing whether your country has radar rules at all.

## With OpenManage

Open **Wi-Fi**, then the **Channels** tab, and turn on **Allow DFS channels**. The channel picker in **Device settings > Wireless** then offers the radar channels too.

## What it does

- **Adds the 5 GHz radar channels** (52-144, except the weather-radar channels 120-128) when you allow them.
- **Waits for the radar check.** A DFS channel stays silent for about a minute while the radio checks for radar. The apply card counts it down.
- **Rolls back if the radio does not come up.** A DFS apply has a 180-second window. A radio that never reaches `ENABLED` restores the old channel.
- **Reads your country's radar rules.** It uses the device's own `iw reg get` and `iw phy` data, so the country setting and the regulatory limits are enforced by the device.
- **Shows radar events.** The Channels card shows when radar was seen on a channel, and the advisor can suggest a free non-DFS channel.

## Country rules and why some devices have none

- **The country must have radar rules.** Some countries list DFS channels but no radar region. The kernel prints `DFS-UNSET`, and a DFS channel cannot start. OpenManage refuses it at preview with the country named.
- **India is one example.** `country IN` has the DFS flag but no radar region in the stock regulatory database. The fix is a user-started change to the device's own `regulatory.db`, with a device-side timer that puts the original back unless the health check passes. It is never automatic.
- **Unknown rules fail closed.** If OpenManage cannot read the radar region, it refuses DFS rather than guessing.
- **Weather radar stays off.** Channels 120-128 are never offered.
- **A channel the device reports unavailable** (recent radar, non-occupancy period) is refused.

## Limits

- **5 GHz only.** 2.4 GHz and 6 GHz have no DFS.
- **About a minute of silence** on the radio while it checks for radar. Clients on that radio wait or move.
- **The radio must not be your only path.** A DFS change on a radio that also carries an uplink or mesh link is refused.
- **The country setting is the device's.** OpenManage never changes the country to get more channels.
- **The India fix is a device change.** It is opt-in, shown as a diff, undoable, and a `wireless-regdb` package update can replace the file. The card reads the device again and offers the fix if the rules are missing.

## What it never does

- Change your country setting.
- Use a DFS channel without your opt-in.
- Offer the weather-radar channels.
- Claim a channel is ready before the radar check finishes.
