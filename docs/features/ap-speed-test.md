# AP speed test

Part of the [docs](../README.md). For the design behind it, see [AP speed test design](../dev/design/ap-speed-test.md).

## Without OpenManage

You would install `iperf3` on two devices, run a server on one and a client on the other, and read the numbers by hand.

## With OpenManage

Open **Devices**, pick an access point, then the **AP speed test** card. Choose the other device and run the test.

## What it does

- **Tests the link between two devices** over the cable or the Wi-Fi link that joins them.
- **Installs `iperf3` the first time** on each device that does not have it, after you type the device's name to confirm.
- **Shows a plain verdict** (Great, Good, OK, Slow) and keeps the earlier results.
- **Nobody is disconnected.** The test uses the link for about 20 seconds. Wi-Fi clients on those devices may feel it slow down.

## Limits

- **Two online devices.** Both must be enrolled, online, and have their SSH key.
- **Admin only.**
- **The link is busy for about 20 seconds.** Do not run it during a call or a big download.
- **It measures the path between the two devices,** not your internet speed. For internet speed, use the speed test in the SQM offer.
- **`iperf3` must fit.** A device with no free space or no package feed cannot install it.
- **Wi-Fi results include Wi-Fi.** A wireless link is usually slower than a cable, and the result reflects that.

## What it never does

- Disconnect clients.
- Install anything without your confirmation.
- Change any setting.
