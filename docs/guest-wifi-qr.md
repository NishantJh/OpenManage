# Guest Wi-Fi QR (Phase E1)

Shows a QR code on the Wi-Fi page so visitors can join an existing guest network. It is read-only: nothing contacts the device, nothing is written to a router, and no package is installed.

## What counts as a guest network

A `wireless` section of type `wifi-iface`, mode `ap` (or unset), whose `network` option (space separated or a list) names a UCI network matching `^guest[A-Za-z0-9_]{0,27}$`, where `network.<name>` also exists in the same snapshot. The network is identified by name, so a code can never be made for `lan`, `wan`, or the main network.

## Endpoints

- `GET /api/devices/{id}/guest-wifi`: lists guest networks (section, SSID, network, radio, security, hidden, disabled, whether a QR is supported and why not) plus the snapshot time. It never includes the passphrase and is not audited. With no snapshot it returns an empty list and a note.
- `GET /api/devices/{id}/guest-wifi/{section}/qr.svg`: returns the QR as `image/svg+xml` with `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'`.

Both are limited to administrators and operators; read-only users get 403.

## Supported security

`psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` (any `+cipher` suffix) become `WPA`. `none` and `owe` become an open network with no password. Anything else (WEP, enterprise EAP) is refused with 422. A WPA network with an empty passphrase is refused. The payload is `WIFI:T:<type>;S:<ssid>;P:<pass>;H:<true|false>;;` with `\ ; , " :` escaped.

## Audit and failure behaviour

Each image fetch writes a `guest_wifi.qr_fetch` audit event for the device with the section, SSID, and network name. The passphrase and the payload are never recorded. If the audit write fails, no image is returned (500). A missing encryption key returns 503; a snapshot that cannot be decrypted returns a sanitised 500.

## Source and staleness

The SSID and passphrase come from the device's latest stored configuration snapshot, not from the device. If the guest Wi-Fi changed since that snapshot, the code is out of date until a new snapshot is captured. The UI shows the snapshot time.

## Handling

Anyone who scans the code gets the Wi-Fi password. The UI shows the code only after an explicit click, holds it as an in-memory blob URL (revoked when hidden or the panel closes), and never stores it in browser storage or shows the passphrase as text.

## Dependency

QR encoding uses `rsc.io/qr` v0.2.0 (BSD-3-Clause, no further dependencies). The SVG is rendered in `cmd/openmanage/guest_wifi_qr.go`: one path of unit squares, a four-module quiet zone, no text or external references. Rollback is removing the two routes; there is no migration and no data change.
