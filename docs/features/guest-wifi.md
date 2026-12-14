# Guest Wi-Fi

Share a guest network with a QR code, send the code to a chat, and create temporary keys that expire on their own.

## Where to find it

- **Guest Wi-Fi** in the sidebar. Create the guest network with **Create the guest network**.
- For each guest network: **Show QR** draws the code on screen, and **Send to chat** sends it to a chat destination.
- **Temporary guest passes**: time-limited keys for this guest network.

## How to use it

1. Press **Create the guest network**. The devices that can broadcast it are already ticked; untick any you do not want.
2. Press **Show QR** and let visitors scan the code. Visitors do not need the password text. The card counts devices, not radios, and lists the radios under each device.
3. To send the code, press **Send to chat**, pick the destination, and press **Send**. Chat destinations are set up in [Notifications](notifications.md).
4. For a visitor who stays a short time, open **Temporary guest passes**, press **Enable temporary passes** once (installs the key file and enables WPA2-PSK key lookup without changing your main guest password), then pick a duration and press **Create temporary pass**. Use **Show QR** or **Remove** on any active pass.

## Safety and limits

- A guest network without a VLAN shares your home network, so guests can reach your devices. The page says so. To keep guests apart, use a guest [VLAN](vlans.md).
- Administrators can reveal the password with the eye button. It hides after 30 seconds, and the copy button copies it. Each reveal is logged.
- Removing a guest network asks for confirmation first. After the network is created, **Remove** is available without a reload.

Design notes: ../dev/design/guest-wifi.md
