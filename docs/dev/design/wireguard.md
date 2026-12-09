# WireGuard

Plan for a WireGuard tunnel on a device (LuCI Network > Interfaces > WireGuard, parity row L21). Status: interface fields, peers and guards built 2026-12-09 (lab pending); key generation, peer status and the package-installed check built the same day (lab pending); installing `wireguard-tools` built too (`POST /wireguard/install`, typed device name, audited; the WireGuard page shows the card only while the tool is missing). User page when built: `docs/features/wireguard.md`.

## Rules

- Typed operations and catalog sections only. No raw `wg` command from the browser.
- A private key or preshared key never appears in a preview, run row, audit row, log or API response. Keys go through the sealed secret path (`secret_change.go`, `secretOptionPolicy`, which already allows `private_key` and `preshared_key` on `network`). Replacing one asks for the administrator's password.
- The public key is not secret. It is read from the device and shown, and a generated key is shown as its public key only.
- A tunnel never carries the path OpenManage uses to reach the device. A peer that would route the management address into the tunnel, or replace the default route, is refused unless the user ticks the disruption box; the 60 s rollback of the safe change workflow covers it.
- The package is `wireguard-tools` (the kernel module ships with 24.10 and later images). The page shows only when it is installed. Installing it is an extra package, so the user is asked first.

## Parts

1. **Interface.** A `network` section with `proto wireguard`, a `listen_port`, `addresses` (list) and `mtu`. Built on the existing Interfaces add form: `wireguard` joins the protocol list, with its own fields.
2. **Key.** "Make a key" generates an X25519 key pair on the server, applies the private half through the sealed secret path, and shows the public half. "Use my own key" takes a pasted private key through the same path. Nothing else ever reads the private half.
3. **Peers.** Sections of type `wireguard_<interface>` in `network`. Catalog lookup gains a type prefix so one catalog entry covers every interface. Fields: `description`, `public_key`, `allowed_ips` (list of IP or CIDR, parsed), `endpoint_host`, `endpoint_port`, `persistent_keepalive` (0 to 65535), `route_allowed_ips`. `preshared_key` uses the sealed path.
4. **Zone.** A new interface needs a firewall zone. The page offers the zone editor (Settings > Firewall > Zones) and says an interface in no zone is blocked.
5. **Status.** A read-only list of peers with last handshake and byte counts, read with a fixed command and stored as a volatile `network / wireguard peer` fact.

## Checks before apply

- `allowed_ips` entries are parsed; `0.0.0.0/0` or `::/0` with `route_allowed_ips` on counts as replacing the default route.
- Two peers on one interface cannot share a public key.
- Listen port is 1 to 65535 and not a port another service on the device uses (web, SSH, DNS).
- The interface name is `wg` plus digits, at most 15 characters.

## Built

- Interface: `proto wireguard` in the Interfaces catalog with `listen_port` and `addresses`; the name must be wg0 to wg3 (`wireguardGuard`).
- Peers: one catalog section per tunnel (`wireguard_wg0` to `wireguard_wg3`, `settingscatalog/wireguard.go`) on the WireGuard page (Advanced only); `sectionTypeAllowed` lets the `wireguard_` prefix through. Fields are validated (public key is 32 bytes of base64, allowed addresses are parsed). `public_key` is plain, not secret (`ucicfg.plainOptions`).
- Guards (`settings_wireguard_guard.go`): peer needs its tunnel, no shared public key, no routed allowed address that covers the management address. A full tunnel (0.0.0.0/0 or ::/0 with routes on) sets the default-route flag, which needs the typed device name.
- Records: peers are `network / wireguard peer`.
- Key: `POST /api/devices/{id}/wireguard/key` (`device_wireguard.go`) makes an X25519 pair, seals the private half with the normal secret preview (`createSecretPreview`) and returns only the public half; the apply step asks for the admin password. The WireGuard page has "Make a key"; the private key is never in a response.
- Status: Status > WireGuard (shown when `wg` exists) lists peers with last contact and bytes. The read is `statusWireGuardOperation`; its awk filter drops the private and preshared key columns on the device. Stored as volatile `network / wireguard tool, tunnel, peer status`.
- The page shows on every device. The status read tells whether `wg` exists; if not, the chip is hidden and the page shows "WireGuard tools" with an install button that asks for the device name first. `opWireGuardInstall` runs opkg or apk with the constant package name.

## Open work

| Item | Needs |
|---|---|
| Peer status read | Volatile record, Status chip |
| Lab | A device with `wireguard-tools` and a second endpoint; no production device |
