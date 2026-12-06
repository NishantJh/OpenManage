# AP-only Addresses polish (2026-12-06)

Build screenshots for the AP-only Addresses fixes, at 1440 and 390, light and dark, Simple and Expert.

- `addresses-simple-light-1440.png`
- `addresses-expert-light-1440.png`
- `addresses-simple-light-390.png`
- `addresses-expert-light-390.png`
- `addresses-simple-dark-1440.png`
- `addresses-expert-dark-1440.png`
- `addresses-simple-dark-390.png`
- `addresses-expert-dark-390.png`

What the screenshots show:

- The **Networks** card shows the access point's /24 even when the AP is a DHCP client (the subnet comes from the AP's managed address).
- The router-only "No device is marked as the DHCP host" note is not shown in AP-only mode.
- The ping-sweep card is available in AP-only mode; its result line joins imported lease names, for example `192.168.2.182 (iPhone, 66:70:ba:••:••:••)`.

The demo uses `?ap_only` and the build screenshots are the after state. There is no separate mockup for this page; the three fixes are described in the PR and covered by the Go and frontend tests.
