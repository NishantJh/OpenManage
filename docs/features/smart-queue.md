# Smart queue (SQM)

Part of the [docs](../README.md). For the design behind it, see [one-button setup](../dev/design/one-button-setup.md) section 7.

## Without OpenManage

You would install `sqm-scripts` and `kmod-sched-cake`, find the Internet interface, measure your line, and write the `sqm` UCI section by hand. Get the rate wrong and the line feels slower than it should.

## With OpenManage

Open **Device settings**, pick your router, then **Smart queue (SQM)**. The Home page also offers it when your router is online and has an Internet port. For the exact controls, see **Settings > Smart queue**.

## What it does

- **Keeps calls and games smooth when the line is busy.** It shapes traffic so one big download cannot fill the queue.
- **Measures your line first.** The offer runs a short speed test from the OpenManage host (about 30 seconds) and sets the shaped rate to about 90% of the measured speed.
- **Installs the two official packages** (`sqm-scripts` and `kmod-sched-cake`) after showing you the package line.
- **Lets you tune it.** The tuner suggests a small rate change from your own speed tests and lag. You can apply the suggestion yourself, or turn on Auto and let it apply bounded changes.
- **Undo.** The change goes through the normal settings batch with a backup, a 60-second rollback, a read-back and an undo.

## Limits

- **Router only.** It needs a router with an Internet (WAN) port. Access points do not run it.
- **Top speed drops a little.** The shaped rate is about 90% of the measured speed, so the line is slightly slower in exchange for steady latency.
- **The internet pauses for a few seconds** when SQM is applied or restarted. Wi-Fi stays connected.
- **It needs the two packages.** If they are missing, the offer installs them first. A device with no free space or no package feed cannot finish.
- **Auto is opt-in and bounded.** The tuner keeps the rate between 50% and 95% of the best measured speed, never runs while the device is busy, and never runs on a metered line.
- **The enable flow is being reworked.** The offer and tuner are described here; the controls may move.

## What it never does

- Change your SSIDs or passwords.
- Install anything without showing you the package line first.
- Run a speed test or change the rate on its own unless you turned on Auto.
