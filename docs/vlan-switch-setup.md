# VLAN tagging through managed switches

How to carry a new VLAN (example: Guest, VLAN 20) from the router through web-managed switches to an OpenWrt access point, in a safe order. Written for switches with per-port **Access / Trunk** modes, a **Native VLAN** and a **Trunk VLAN list** (Horaco and similar). OpenManage never configures switches; the user sets them by hand.

Every step below is run by `scripts/vlan-switch-lab.sh` on real OpenWrt 25.12.6 userland, with the same order, the same checks and the listed mistakes.

## Why the 2026-11-10 live test failed

Not the switch. The configuration OpenManage wrote turned on VLAN filtering (`bridge-vlan` sections) but left `lan` on the bare bridge `br-lan`. With filtering on, netifd puts the bridge's own port in VLAN 1 as *tagged*, so the device's own address (management, and on the router also gateway, DHCP and DNS) stops answering until the rollback. Lab, 25.12.6: `bridge vlan show` gives `br-lan 1` instead of `br-lan 1 PVID Egress Untagged`, and the address is dead.

This explains each symptom: "no traffic over VLAN 20" even on a direct cable (the router could not be reached to run the ping), and the "LAN drops for about a minute" (the router's address was cut until its rollback timer; the bridge was not rebuilding).

Fix on the OpenWrt side: when the first `bridge-vlan` is added to a bridge, the interfaces on that bridge move from `br-lan` to `br-lan.1` in the same apply. This is the standard OpenWrt DSA layout (LuCI does the same). Subnet, addresses, DHCP, SSIDs and passphrases do not change. Lab: about 4 seconds without answer on that device during the switch-over, then management and the new VLAN both work. `local_pvid` and listing `br-lan` in `ports` do nothing on 25.12.6.

## Words

- **VLAN tagging** on a port: the port carries VLAN 1 untagged plus other VLANs with a tag. On these switches the port mode for this is called **Trunk**.
- This is **not** a bond. Never use Link Aggregation, LAG, "Trunk Group" or "Port Trunking" menus: joining two ports there is what cut the network on 2026-11-10.
- **Access** port: one VLAN, untagged. Every port starts as Access, VLAN 1.

## Rules

1. Management stays in VLAN 1, untagged, on every port. Never change the switch's management VLAN.
2. The port your PC's path uses stays **Access, VLAN 1**. If that same port must carry the VLAN (the AP your PC is on), first plug a laptop into a spare Access port of that switch and work from there.
3. One port per step. After each step, check, then go on.
4. Do **not** press "Save" (save to flash) until the whole path passes. Until then a power-cycle of the switch gives back the last saved settings. That is the recovery for every step.
5. A Trunk port gets: Native VLAN **1**, Trunk VLAN list **1,20**. If the page refuses 1 in the list because it is the native VLAN, leave only 20; the check after the step tells you if untagged traffic still passes.
6. Work from the far end towards the router on each switch; the port towards your PC's path is last.

## Check after every step

From the PC: open the router page (192.168.1.1), each switch page (192.168.1.2, 192.168.1.230) and ping the AP. All must answer. If one does not: set the port back to Access VLAN 1; if the switch page itself is gone, power-cycle that switch (nothing was saved).

## Path A: router - switch 192.168.1.2 - AP

| Step | Where | Set | Expect | Recovery |
|---|---|---|---|---|
| A0 | switch .2 | Add VLAN 20 (name Guest). No port changes. | Nothing changes | Delete VLAN 20 |
| A1 | switch .2, port to the AP | Trunk, native 1, list 1,20 | All pages still answer; VLAN 20 not yet | Port back to Access 1 |
| A2 | switch .2, port to the router | Trunk, native 1, list 1,20 | All pages still answer; path test to this AP passes | Port back to Access 1; else power-cycle |
| A3 | OpenManage | Network, Path test, VLAN 20, this AP | `passed`, cleanup `verified` | Nothing to undo |
| A4 | switch .2 | Save | Survives a reboot | - |

## Path B: router - switch .2 - switch .230 - AP1

Do path A's A0 and A2 on switch .2 first (VLAN 20 exists, router port is Trunk).

| Step | Where | Set | Expect | Recovery |
|---|---|---|---|---|
| B0 | switch .230 | Add VLAN 20. No port changes. | Nothing changes | Delete VLAN 20 |
| B1 | switch .230, port to AP1 | Trunk, native 1, list 1,20 | All pages still answer | Port back to Access 1 |
| B2 | switch .230, port to switch .2 | Trunk, native 1, list 1,20 | Switch .230 page and AP1 still answer | Power-cycle switch .230 |
| B3 | switch .2, port to switch .230 | Trunk, native 1, list 1,20 | All pages still answer; path test to AP1 passes | Port back to Access 1 |
| B4 | OpenManage | Path test, VLAN 20, AP1 | `passed`, cleanup `verified` | Nothing to undo |
| B5 | both switches | Save | Survives a reboot | - |

## Mistakes the lab proves are caught

| Mistake | What you see | Fix |
|---|---|---|
| One port on the path left on Access | Path test fails for APs behind it; all pages still answer | Set that port to Trunk |
| Trunk list without VLAN 1 (strict switches) | Everything behind that port stops answering | Add 1 to the list, or port back to Access |
| Native VLAN set to 20 instead of 1 | The far switch stops answering | Power-cycle the far switch, redo with native 1 |

Wired devices on VLAN 20 ports are not isolated from each other; client isolation is Wi-Fi only.

## Lab limits

The switch is modelled as a strict 802.1Q bridge (a Trunk port carries only listed VLANs; the native VLAN is untagged). A real switch page may name things differently or add the native VLAN to the list by itself; rules 3 and 4 cover that. The lab runs on plain Linux bridges, so it does not prove a hardware switch chip (DSA) passes the tag; the path test on the real device does.

Run: `bash scripts/vlan-switch-lab.sh` (docker, privileged containers, host kernel with bridge VLAN filtering and 802.1Q).
