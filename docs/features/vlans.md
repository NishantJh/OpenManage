# VLANs

Part of the [docs](../README.md). Deeper: [vlans design](../dev/design/vlans.md).

## Instead of the terminal
Without OpenManage: plan bridge VLAN tables, edit `network` and `wireless` configs on router and every AP in the right order, and avoid locking yourself out. With OpenManage: a wizard builds the plan, tests the tagged path first, applies in a safe order and can undo.

## What it does
- **Discovers** your current VLANs, then builds a plan.
- **Tagged-path test** before anything is applied. Run it before the router step; once the VLAN exists the test refuses ("VLAN N already exists").
- Applies to the **router and APs** with a rollback and undo. Moves an SSID to a VLAN.
- A simple wizard.

## What it never does
Configure a **switch**. For switches it prints instructions for you to follow.
