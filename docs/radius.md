# Built-in RADIUS

Part of the [docs](README.md). Turn-on settings are in [operations](operations.md#wi-fi-sign-in-radius).

OpenManage can answer WPA2-Enterprise sign-in for an OpenWrt access point. Each person gets a Wi-Fi username and password. Passwords are checked by OpenManage itself, so no other RADIUS service is needed. The listener is off unless an administrator turns it on.

## Design rules

These rules constrain new code:

- One RADIUS listener on UDP 1812 inside the OpenManage process. Off by default.
- Only EAP-TTLS with inner PAP is supported. The server receives the password inside the TLS tunnel and verifies it with bcrypt.
- Wi-Fi users are a separate table, `network_users`. They are not OpenManage logins, and a Wi-Fi user can never sign in to OpenManage.
- Each AP has its own random 32-byte shared secret. It is stored with AES-256-GCM, bound to the device ID.
- A request is accepted only from the inventory address of an enrolled AP, with the right secret, and with a valid Message-Authenticator. The Message-Authenticator is required on every Access-Request.
- Inner PAP checks are rate-limited per user and per AP. Unknown user, wrong password and disabled user all get the same generic failure.
- Failures are audited without the password. Audit actions are `radius.auth_accept` and `radius.auth_reject`. Reasons include `bad_credentials`, `disabled`, `tls_failed` and `inner_method_not_pap`. The **Ignored packets** count rises when a request fails the source or secret check.
- Never log passwords or secrets.
- The server certificate is an ECDSA P-256 private CA with a 2-year server certificate, generated on first enable. The CA can be downloaded and its SHA-256 fingerprint is shown in the UI. Clients must trust that CA and check the server name. An administrator can upload their own certificate and key instead.
- Changing an AP's Wi-Fi settings goes through the normal change workflow, with a rollback.

Only the PAP path is built. The alternatives are not built: PEAP-MSCHAPv2 would store NT hashes and is only needed if a client cannot use TTLS.

## Before you start

- OpenManage runs with `OPENMANAGE_ENCRYPTION_KEY` set. The AP is already added as a device, and you know its LAN address. That is the address the AP sends RADIUS requests from.
- The AP has a full `wpad` package. `wpad-basic-*` may lack WPA-Enterprise. Check with `opkg list-installed | grep wpad`, and install `wpad-mbedtls` or `wpad-openssl` if needed.
- The AP's existing networks keep their names and radios, but they switch to per-person sign-in. Every device on them disconnects. Devices that know only the old Wi-Fi password, such as printers and smart plugs, cannot rejoin. To try it on one network first, name only that network in step 2.

## 1. Turn on RADIUS in OpenManage

1. Open **Wi-Fi & mesh > Wi-Fi users** and press **Turn on**. (Or set `OPENMANAGE_RADIUS_LISTEN=:1812` in `.env`, which also locks the switch.) The steps below are for Docker. On Windows or a source install, only open UDP 1812 in the firewall; the tab shows the command.

2. In `compose.yaml`, under the `app` service `ports:`, add a UDP mapping bound to the LAN address only:

   ```yaml
   - "192.168.1.10:1812:1812/udp"
   ```

3. `docker compose up -d`. The switch is remembered. The app log shows `RADIUS listening on udp :1812` and the CA fingerprint.
4. The dashboard's **Wi-Fi sign-in (RADIUS)** section shows the **Server certificate** card and the fingerprint.

Never forward UDP 1812 from the internet.

## 2. Create a Wi-Fi user and the AP secret

1. Choose **Add Wi-Fi user**, for example `alex-phone`, with a password of 12 or more characters.
2. Get the AP's secret. Tick **Also let this device check Wi-Fi sign-ins (RADIUS)** when you add the AP, in the Add device wizard, the **Advanced / manual** form, or **Connect device** on the device page. For an AP already set up, choose **+** (Create secret) on its row on the Configuration page. The secret is shown once. If you lose it, rotate it.

The secret screen also shows every command in step 3, with the secret, port and OpenManage address filled in. Type the OpenManage LAN address the first time. It is saved for later devices. Leave **Wi-Fi networks to change** empty to change every network on the AP, or list network names (comma separated) to change only those.

## 3. Configure the AP

**When the commands run, every device on the changed networks disconnects, including the phone or laptop you are using. The old Wi-Fi password stops working.** Devices without a username field, such as most smart-home devices, cannot rejoin. Install the phone profile from step 4 first, and keep the undo command at the end of this step. The secret screen hides the commands until you tick that you understand this.

On the AP, over SSH:

1. Check WPA2-Enterprise support: `(opkg list-installed 2>/dev/null; apk list --installed 2>/dev/null) | grep wpad`. If it shows `wpad-basic-…`, install `wpad-mbedtls` first.
2. Save the current Wi-Fi settings: `cp /etc/config/wireless /root/wireless.before-radius`.
3. Turn on RADIUS on the existing access-point networks. Paste all lines at once. The command prints each network it changes:

```sh
for s in $(uci show wireless | sed -n 's/^wireless\.\([^.=]*\)=wifi-iface$/\1/p'); do
  [ "$(uci -q get wireless.$s.mode)" = ap ] || continue
  uci set wireless.$s.encryption='wpa2'
  uci set wireless.$s.auth_server='192.168.1.10'
  uci set wireless.$s.auth_port='1812'
  uci set wireless.$s.auth_secret='<secret from step 2>'
  echo "RADIUS on: $(uci -q get wireless.$s.ssid)"
done
uci commit wireless
wifi reload
```

`192.168.1.10` is the OpenManage host. To change only some networks, use the command from the secret screen with **Wi-Fi networks to change** filled in. It skips the other network names.

To undo: `cp /root/wireless.before-radius /etc/config/wireless; wifi reload`.

## 4. Install the profile on the phone

1. In the **Server certificate** card, type the Wi-Fi network name (for example `Home`) and pick the Wi-Fi user from step 2. Press **Download setup profile** and open the file on the phone. With a user picked, the phone asks only for that user's password. With **Ask on the device**, it also asks for a username. That is the Wi-Fi user, not the network name.
2. Settings > **Profile Downloaded** > Install. iOS reports that the profile is unsigned. The profile contains the OpenManage CA, the network settings and the Wi-Fi username, and no password.
3. Before you install, check that the profile shows the CA named "OpenManage RADIUS CA".

## 5. Test checklist

Record pass or fail for each step. **Recent activity** on the dashboard shows the `radius.auth_accept` and `radius.auth_reject` events.

| # | Step | Expected |
|---|------|----------|
| 1 | Join `Home` with the Wi-Fi user's password (and username, if asked) | Connects with no certificate warning. Audit: `radius.auth_accept`, method `eap-ttls` |
| 2 | Reset the Wi-Fi user's password in the dashboard. Toggle Wi-Fi and join | Fails with `bad_credentials`. Joining with the new password works |
| 3 | Disable the Wi-Fi user. Toggle Wi-Fi | Cannot join. Audit reason `disabled`. Re-enable the user; the phone rejoins within a minute |
| 4 | Toggle Wi-Fi, then restart the phone | Rejoins on its own |
| 5 | Stay connected for 15 minutes and browse | Stays connected, so the keys delivered to the AP are correct |
| 6 | Optional: remove the profile and join `Home` by hand | Manual join may use a method other than PAP and fail with `inner_method_not_pap`. The profile is the supported path |

If step 1 fails:

- **No audit event.** The request did not reach OpenManage. Check the **Ignored packets** count. If it rises, the AP's source address or secret does not match the inventory entry.
- **`tls_failed`.** The phone rejected the server. Check the profile's network name and that it installed.
- **`bad_credentials` with the network name as username.** The phone sent the network name as its username. Remove the profile, download it with the Wi-Fi user picked, and reinstall.
- **Accept in the audit, but no connection.** The key delivery to the AP failed. Run `logread | grep hostapd` on the AP.

## 6. Clean up

Restore the AP's Wi-Fi settings with `cp /root/wireless.before-radius /etc/config/wireless; wifi reload`. In the dashboard, remove the AP's RADIUS secret. To turn RADIUS off, press **Turn off** on the Wi-Fi users tab (or unset `OPENMANAGE_RADIUS_LISTEN`), remove the port mapping and restart. The CA is kept, so profiles installed earlier still work if RADIUS is turned on again.

## Open work

| id | item | needs |
|---|---|---|
| R-1 | Real-device test on iPhone (steps in section 5) | An iPhone on iOS 16 or later |
| R-2 | Android and Windows client tests | Devices for each |
| R-3 | PEAP-MSCHAPv2 | Only if a needed client cannot use TTLS. NT hashes must be sealed |
| R-4 | EAP-TLS, RADIUS accounting (UDP 1813), CoA, RadSec, MAC authentication | Not planned. MAC authentication is used in the lab only |
