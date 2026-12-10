# Firmware

Plan, check and flash OpenWrt upgrades. OpenManage never flashes a device on its own. You always start a firmware change.

## Where to find it

- **Updates** in the sidebar: the devices, their versions and the upgrades available.
- A device's **Firmware** tab: start an upgrade plan for that device.
- **Updates > Rollouts**: upgrade several devices in stages. Expert mode. If the build server is off, **Create plan** stays off and a line says to turn it on in a device's Firmware tab.
- **Updates > Software** and **Updates > Extra packages**: package sets and custom package sources for each device. Expert mode.

## How to use it

1. Open the upgrade plan. It shows the package differences, so you see what will change.
2. OpenManage prepares the image, checks its hash, and takes a backup. The backup is pinned.
3. To flash, type the device name in the confirm step. Nothing is flashed until you do.
4. For a rollout, the first device is a canary. It upgrades alone, and you check it. After that, at most two devices upgrade at once.

## Safety and limits

- The pre-flash backup holds your configuration. OpenManage can restore it over SSH while the device is reachable. It does not restore firmware.
<<<<<<< HEAD
- Official builds come from an external build server. Turn it on in a device's **Firmware** tab first. Until then, the package lists come from the device's own image copy.
=======
- Official builds come from an external build server. Turn it on in **Updates > Extra packages** first. In Expert mode, the same card has a **Build server address** field for a self-hosted server. Until then, the package lists come from the device's own image copy.
>>>>>>> origin/main
- OpenManage cannot recover a device that has been bricked. Keep a recovery method for your hardware, such as a serial console or your router's recovery mode, before you upgrade.

Design notes: ../dev/design/firmware.md
- The release list on **Updates** puts the installed release first, then final releases, release candidates and snapshots, each named. Choosing the same release, an older one or a non-final one shows a warning.
- **Create plan** refuses a device that runs a snapshot build, or has no firmware details yet, and says what to do; no draft is saved.
