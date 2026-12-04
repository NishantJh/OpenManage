# Firmware

Part of the [docs](../README.md). For the design behind it, see the [firmware design](../dev/design/firmware.md).

## Without OpenManage

You would find the right image for your hardware, check its hash, copy it over with `scp`, and run `sysupgrade`, choosing between `-n` (no settings) and `-k` (keep settings). Then you would reinstall your packages.

## With OpenManage

Start an upgrade plan. It shows you the package differences, prepares and checks the image, takes a backup, and waits for you to type the device name before it flashes anything.

## What it does

- Shows each device's current version and any upgrades that are available.
- Builds an **upgrade plan** with a package diff, so you see exactly what will change before you agree to it.
- Prepares images and checks their hashes before they are used.
- Takes a **pre-flash backup** and keeps it pinned. The backup is your saved configuration. OpenManage can restore it over SSH while the device is still reachable. It does not restore firmware.
- Asks you to **confirm the flash by typing the device name.** This stops a click on the wrong device from flashing it.
- Supports **staged rollouts**. The first device is a canary: it upgrades alone and you check it. After that, no more than two devices upgrade at once.
- Tracks package sets and custom package sources for each device.

## What it never does

It never flashes a device on its own. You always start a firmware change yourself.

OpenManage cannot recover a device that has been bricked. Keep a recovery method for your hardware, such as a serial console or your router's own recovery mode, before you upgrade.
