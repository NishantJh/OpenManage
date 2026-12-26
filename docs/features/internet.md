# Internet

Manage how your OpenWrt router connects to your internet provider from one place (`/internet`).

## Tabs

- **Connection:** A status summary beside the connection details, then the WAN settings (PPPoE, DHCP, static address, provider DNS).
- **Dual WAN:** what carries your traffic, your internet lines (Main line, Backup line), a form to add a second line with `mwan3`, and **Fine-tune** for tests, rules and the OpenWrt names.
- **Speed & smart queue:** A status summary, then three steps: choose how limits change, run a speed test, and review the suggestion. **Find best settings** sits below.
- **Dynamic DNS:** The install card beside the entries list. Once installed, the entries list holds the domains and the left card explains the page.
- **IPv6:** Delegated prefix and local ULA prefix cards, then the IPv6 settings table and editable fields.

## Safety

- Every edit uses the same review basket, backup, preview, and 60-second automatic undo as Device settings.
- In access-point-only mode (no OpenWrt router managed), the Internet hub shows a read-only notice and no editable fields.
