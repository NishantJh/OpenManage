# Backups and settings

Part of the [docs](../README.md). For the design behind it, see the [settings design](../dev/design/settings.md).

## Without OpenManage

You would SSH into each device, run `sysupgrade -b`, copy the file off the router with `scp`, and then hand-edit `uci` settings on every device. You would run `uci commit` and hope you do not lock yourself out. If something goes wrong, you would need your own rollback plan.

## With OpenManage

Pick the setting you want to change, read the preview, and click apply. OpenManage takes the backup, applies the change with a 60-second rollback, reads the result back over a fresh connection, and records everything. This works on one device or many.

![Settings](../images/backups-light.webp)

## Backups

- Backups are encrypted and stored in the database.
- Restoring a backup asks for your administrator password. This stops a restore from happening by accident.
- You choose how many backups to keep, from 1 to 20. The backup taken before a firmware flash is kept automatically, so you always have one from before an upgrade.
- OpenManage keeps config snapshots. If someone changes a device outside OpenManage, the device shows **drift**, so you can see that its settings no longer match what OpenManage last recorded.

## Settings

You can change settings for one device, or for several at once. The areas are:

- Interfaces
- DHCP and DNS
- Wireless
- System
- Storage (mount points for USB drives; system folders are refused) and Lights (turn a light off), both in Advanced and Expert
- Firewall (raw UCI is read-only, so you cannot break the firewall by typing into it)

Shared Wi-Fi keys and passphrases can be applied to several devices together. For the smart queue, see [Smart queue (SQM)](smart-queue.md).

Every change follows the same safe path:

1. **Preview.** You see a diff of what will change.
2. **Backup.** OpenManage takes a backup first.
3. **Apply.** The change goes in. If you lose contact with the device within 60 seconds, it rolls back by itself.
4. **Read back.** OpenManage connects again and checks that the new settings are really there.
5. **Undo.** If you change your mind later, you can undo the change from the settings history. This includes smooth-internet (SQM) changes and **Set up this access point**. It does not cover the management address step or router setup. Undo skips rows that did not change anything. It removes options that were not set before. It only asks about Wi-Fi reconnects when Wi-Fi settings are part of the undo. Every step is recorded in the audit trail.

SSIDs and passwords are never changed on their own. They change only when you change them as part of a setting you chose.

### Where to look

- **Settings > General** lists each device whose time setting differs from the shared one. Each row has an **Adopt** button, and each device has a **Revert** button.
- **Settings > Integrations** has one card per Home Assistant feature. Each card shows a status pill in its top-right corner: Not set up, On, Connected or Failed. The setup guide stays folded until you open it.
