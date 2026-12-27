# WPA2-Enterprise sign-in (RADIUS)

Each person signs in to Wi-Fi with their own username and password. A RADIUS server that OpenManage runs checks them, so you do not share one Wi-Fi password.

## Where to find it

- **Wi-Fi > Wi-Fi users**. Administrators only.
- On that tab: **Add Wi-Fi user**, and **Create secret** for each access point that checks Wi-Fi users.
- The tab has download links for the CA certificate and for an Apple profile.

## How to use it

1. An administrator presses **Turn on** on the **Wi-Fi sign-in is off** card. The card then shows the UDP address it listens on and the one port step for your install (Docker port line, or firewall command). Setting `OPENMANAGE_RADIUS_LISTEN` on the server also turns it on, and locks the switch.
2. Press **Add Wi-Fi user** for each person.
3. For each access point that checks users, press **Create secret**. OpenManage shows the steps to set it on the access point.
4. Install the CA certificate on each phone or computer. Use the download link on the card.
5. For the full setup, see the [RADIUS setup guide](../radius.md).

## Safety and limits

- Wi-Fi users cannot sign in to OpenManage.
- Removing an access point's secret stops that access point from answering.
- Test with one phone before you rely on it for everyone.

Design notes: ../radius.md
