# Guest Wi-Fi

Share a guest network with a QR code, send the code to a chat, and create temporary keys that expire on their own.

## Where to find it

- **Guest Wi-Fi** in the sidebar. Create the guest network with **Create the guest network**.
- For each guest network: **Show QR** draws the code on screen, and **Send to chat** sends it to a chat destination.
- **Temporary guest passes**: time-limited keys for this guest network.

## How to use it

1. Choose **Shared guest Wi-Fi**, then tick each device that must broadcast it. Nothing is ticked for you unless you have only one device. Press **Plan the network**, then **Create the guest network**. It succeeds only when every chosen device is broadcasting it; otherwise that device's settings are restored and the reason is shown.
2. Press **Show QR** and let visitors scan the code. Visitors do not need the password text. The card counts devices, not radios, and lists the radios under each device.
3. To send the code, press **Send to chat**, pick the destination, and press **Send**. Chat destinations are set up in [Notifications](notifications.md).
4. For a visitor who stays a short time, open **Temporary guest passes**, press **Enable temporary passes** once (installs the key file and enables WPA2-PSK key lookup without changing your main guest password), then pick a duration and press **Create temporary pass**. Use **Show QR** or **Remove** on any active pass.

## Where a guest network goes

- It stays on the devices you chose. Adding an access point or copying settings between devices never copies it.

## If a network stops broadcasting

Home shows **<name> is not broadcasting on <device>** (or a whole band) when a network or radio is on in the settings but not on the air, and the guest network card names the band. This covers every Wi-Fi network, not only guests. It uses the Wi-Fi client check, or the scheduled device check when client tracking is off. A device **Health check** also has a **Wi-Fi broadcasting** line. A device that does not answer shows nothing. A 5 GHz radar check counts as waiting for up to 11 minutes.

Press **Repair** on that alert. It says who is connected on that radio, then restarts only that radio and reports the result. No setting changes. OpenManage also does this by itself: at once when nothing on the radio is broadcasting, and after two checks when one network is off beside working ones and no one is connected on that radio (a restart would drop them, so otherwise you decide). At most twice until the radio works again. Turn that off under **Wi-Fi > Networks > Repair by itself**.

## Safety and limits

- A guest network without a VLAN shares your home network, so guests can reach your devices. The page says so. To keep guests apart, use a guest [VLAN](vlans.md).
- Administrators can reveal the password with the eye button. It hides after 30 seconds, and the copy button copies it. Each reveal is logged.
- Removing a guest network asks for confirmation first. After the network is created, **Remove** is available without a reload.

Design notes: ../dev/design/guest-wifi.md
