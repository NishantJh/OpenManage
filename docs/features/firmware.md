# Firmware

Plan, check and flash OpenWrt upgrades. OpenManage never flashes a device on its own. You always start a firmware change.

## Where to find it

- **Updates** in the sidebar: the devices, their versions and the upgrades available.
- A device's **Firmware** tab: start an upgrade plan for that device.
- **Updates > Rollouts**: upgrade several devices in stages. If the build server is off, a card with **Turn on** shows instead of **New update plan**.
- **Updates > Extra packages**: install packages by name from a device's software feed, or add your own `.apk`/`.ipk` file and install it. Feed installs need an administrator and the typed device name, and are refused if they would change other installed packages.
- **Confirmed packages** (same tab): **Check for update** asks GitHub for a newer release and shows the answer or the error under that package. **Install…** opens a dialog where you pick the device and type its name. After a flash, **Needs reinstalling** lists third-party packages to put back.
- **Updates > Software**: what a device runs, feed installs, and package sets for each device.

## How to use it

1. Open the upgrade plan. Choose the release in the list at the top of the card. It shows the package differences, so you see what will change.
2. OpenManage picks the image that fits how the device starts (BIOS or EFI on PCs) and prepares the image, checks its hash, and takes a backup. The backup is pinned.
   The public build server is often busy. OpenManage then keeps trying, shows your place in the queue, and waits up to 12 hours. You can close the page, restart OpenManage (rollouts pause instead), or select **Cancel**. Other changes to the device wait until the job ends or you cancel it. A ready image expires after 30 minutes; getting it ready again is usually quick within a day.
3. To flash, type the device name in the confirm step. Nothing is flashed until you do.
4. For a rollout, the first device is a canary. It upgrades alone, and you check it. After that, at most two devices upgrade at once.

## Safety and limits

- The pre-flash backup holds your configuration. OpenManage can restore it over SSH while the device is reachable. It does not restore firmware.
- Official builds come from an external build server. Turn it on in a device's **Firmware** tab first. Once on, **Build server** at the bottom of the same card turns it off. The same card has a **Build server address** field for a self-hosted server. Until then, the package lists come from the device's own image copy.
- OpenManage cannot recover a device that has been bricked. Keep a recovery method for your hardware, such as a serial console or your router's recovery mode, before you upgrade.
- If the device has too little free memory, the plan says how much is free and how much the flash needs, and suggests a reboot or stopping optional services.
- After a router flash, OpenManage tests the internet: the connection must be up, a public address must answer a ping and a name must resolve (it waits up to 3 minutes). A failed test marks the upgrade "needs attention" and stops a rollout. Access points skip it.
- A library keeps its place when its installed name carries a version suffix (`libiptext6-0` is `libiptext6` in the feeds).
- A same-release reinstall can rename a library (`libgcc1` to `libgcc`, `jansson4` to `jansson`). The plan and the after-flash check treat that as a rename, not a lost package, and a version bump alone is not a change.

Design notes: ../dev/design/firmware.md
- The release list on **Updates** puts the installed release first, then final releases, release candidates and snapshots, each named. Choosing the same release, an older one or a non-final one shows a warning.
- Home flags a device when a newer final release exists on its own release branch. The release list is cached for one hour; the **Retry** button on the Home attention card reads it fresh. Devices on a snapshot build are not offered a stable release there. OpenManage does not upgrade snapshot builds: the plan says so and **Get ready** is not offered. Move the device to a release with its own web interface or `sysupgrade`.
- When update checks are off or fail, a device is labelled **Not checked** and Home says so.
- A snapshot-build device is labelled **Snapshot**, never **Latest**. A device that was never reached says so on Home.
- **Create plan** refuses a device that runs a snapshot build, or has no firmware details yet, and says what to do; no draft is saved.

While an update or a Wi-Fi package swap runs, the page shows the current step, the time so far and the usual time.
