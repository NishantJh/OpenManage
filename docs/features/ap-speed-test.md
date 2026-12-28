# AP speed test

Measure the link between two devices, over a cable or over the Wi-Fi link that joins them. You get a plain verdict, and earlier results are kept.

## Where to find it

- **Devices**, then an access point, then the **Overview** tab. The **AP speed test** card is there.
- **Health & logs**, then **Diagnostics**. The same card, where you can also pick the first device.

## How to use it

1. Open the access point's page and find the **AP speed test** card.
2. Choose the other device and press **Run speed test**.
3. On a device that does not have `iperf3` yet, type the device's name to confirm the install. The install runs once per device.
4. Read the verdict: **Great**, **Good**, **OK** or **Slow**.

## Safety and limits

- Both devices must be online and have their SSH key.
- Administrators only.
- The link is busy for about 20 seconds. Do not run the test during a call or a large download.
- Clients are not disconnected, but Wi-Fi clients on those devices may slow down during the test.
- The result measures the path between the two devices, not your internet speed. For internet speed, see [Smart queue](smart-queue.md).
- A Wi-Fi link is usually slower than a cable, and the result shows that.
- The install needs free space and a package feed on the device.
- Nothing is installed, and no setting is changed, without your confirmation.

Design notes: ../dev/design/ap-speed-test.md

Installing the test tool asks you to type the device name. Resent packets are under **Fine-tune**.
