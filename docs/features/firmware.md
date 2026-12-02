# Firmware

Part of the [docs](../README.md). Deeper: [firmware design](../dev/design/firmware.md).

## Instead of the terminal
Without OpenManage: find the right image, check its hash, `scp` it, `sysupgrade -n/-k`, reinstall packages. With OpenManage: one guided plan shows the package diff, prepares and checks the image, backs up, and flashes after you type the device name.

## What it does
- Shows each device's version and available upgrades.
- **Upgrade plans** with a package diff, so you see what changes.
- Images are prepared and **hash-checked** before use.
- A **pre-flash backup** is pinned automatically.
- **You confirm the flash by typing the device name.**
- Staged rollouts: one canary device first, never more than two at once.
- Package sets and custom package sources are tracked per device.

## What it never does
Flash on its own. Firmware is always started by you. OpenManage does not recover a bricked device; keep a recovery method for your hardware.
