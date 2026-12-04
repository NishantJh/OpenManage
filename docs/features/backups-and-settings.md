# Backups and settings

Part of the [docs](../README.md). Deeper: [settings design](../dev/design/settings.md).

## Instead of the terminal
Without OpenManage: `ssh` in, `sysupgrade -b`, `scp` the file, hand-edit `uci` settings on every device, run `uci commit`, hope you keep access, and write your own rollback. With OpenManage: pick a setting, read the preview, click apply. Backup, 60 s rollback, read-back and undo happen for you on one device or many.

![Settings](../images/backups-light.webp)

## Backups
- Encrypted device backups stored in the database.
- **Restore needs your administrator password.**
- Retention 1-20 backups; the backup taken before a firmware flash is pinned.
- Config snapshots show **drift** when someone changes a device outside OpenManage.

## Settings
Per-device and fleet settings: interfaces, DHCP and DNS, Wireless, System, Firewall (raw UCI is read-only). Shared Wi-Fi keys and passphrases can be applied to several devices.

Every change follows the same safe path:
1. **Preview** with a diff.
2. **Backup** first.
3. **Apply** with a 60 s automatic rollback if you lose contact.
4. **Read back** over a fresh connection and confirm.
5. **Undo** later if you change your mind. This includes smooth-internet (SQM) changes, from Settings history. This includes Set up this access point (not the management address step or router setup), also after a later change such as roaming was undone first. Undo skips rows that changed nothing, removes options that were not set before, and asks about Wi-Fi reconnects only when Wi-Fi settings are touched. Everything is audited.

SSIDs and passwords are never changed on their own.

**Settings > General** lists each device that differs from the shared time setting, with one Adopt button per row and one Revert button per device. **Settings > Integrations** has one card per Home Assistant feature; each shows a status pill (Not set up, On, Connected or Failed) at the top right and keeps its setup guide folded until you open it.
