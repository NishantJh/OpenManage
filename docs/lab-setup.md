# Isolated test lab (spare router)

A spare OpenWrt router, a spare managed switch and the test AX23 sit behind
their own LAN, `192.168.2.0/24`. The lab's DHCP, VLANs and Wi-Fi never touch
the home LAN (`192.168.1.0/24`). Use this lab for VLAN Phase 4 and switch
tests before any run on home gear.

Status: planned. Spare router arrives in a few days. No device changes yet.

## Topology

```
Internet
   |
[Main router 192.168.1.1]  --- home LAN 192.168.1.0/24 (OpenManage 192.168.1.142)
   |  static route: 192.168.2.0/24 via <spare WAN IP>
[Spare router]  WAN = port on home LAN (DHCP reservation)
   |  LAN = 192.168.2.1/24, own DHCP
   +-- [Spare switch] --- lab AP(s)
   +-- [AX23 test device] (cabled to a spare router LAN port)
```

Rules:
- Spare router WAN plugs into the home LAN. Spare switch and AX23 plug only
  into spare router LAN ports.
- Never cable the spare switch to the home switches (.2 or .230).
- Lab LAN must not use `192.168.1.x`. Lab DHCP serves `192.168.2.x` only.

## 1. Spare router base setup

1. Factory reset the spare router. Connect a PC to its LAN port.
2. LAN: IP `192.168.2.1/24`, DHCP on, pool `192.168.2.100-249`.
3. WAN: DHCP client. Plug WAN into a home LAN port.
4. On the home router, add a DHCP reservation for the spare router's WAN MAC
   so its WAN IP never changes. Note the IP as `<spare WAN IP>`.
5. Set a root password and keep it in the password manager, not in this repo.

## 2. Static route on the main router

Main router (`192.168.1.1`), LuCI: Network > Routes > Static IPv4 Routes:

| Field | Value |
|---|---|
| Interface | lan |
| Target | 192.168.2.0 |
| Netmask | 255.255.255.0 |
| Gateway | `<spare WAN IP>` |

Save and apply. Do not change any other main router setting.

## 3. Spare router: allow OpenManage in

Spare router, LuCI: Network > Firewall > Traffic Rules > Add. Source zone: wan,
source address: `192.168.1.142`, destination port: `22 80`, action: accept.
Do not open WAN to anything else.

Note: OpenManage reaches the lab device at `192.168.2.x` through the main
router. Replies return through the spare router's default gateway. No NAT
rule is needed on the main router.

## 4. Lab Wi-Fi

Use new SSIDs only, so home clients never roam onto the lab:
- `OM-Lab-Main` (WPA2/WPA3 with its own passphrase)
- `OM-Lab-Guest` (guest test)

Do not reuse home SSIDs or passwords. Do not change home SSIDs.

## 5. Spare switch

- Follow [vlan-switch-setup.md](vlan-switch-setup.md) for every VLAN step.
- Trunk rule: native VLAN 1, tagged list 1,20. One port per step.
- Do not click Save until the step passes. Power-cycle is the recovery path.
- The PC port stays Access VLAN 1.
- Never use LAG/LAN bond menus.

## 6. AX23 in the lab

- AX23 moves off `192.168.1.3`. Find its new lab address from the spare
  router's DHCP lease list (`192.168.2.x`).
- In OpenManage: remove the old `192.168.1.3` entry or mark it as moved, then
  add the device at its new `192.168.2.x` address. Use the same device name.
- Check: the device shows online and health loads.

## 7. Verify before any test

From the home LAN PC, then from the OpenManage host (`192.168.1.142`):

```
ping 192.168.2.1          # spare router LAN
ping <AX23 lab IP>        # AX23 in lab
curl -sS http://<AX23 lab IP>/   # reachable
```

Also confirm the home LAN still works: `ping 192.168.1.1` and `ping 192.168.1.3`
(old AX23 address should now be dead or unused).

Pass: all pings reply, OpenManage health loads for the lab AX23, home devices
unchanged.

## 8. Test order

1. **Direct first.** AX23 cabled straight into a spare router LAN port. No
   spare switch, no VLAN. Run sections 6 and 7 and the lab Phase 1-2 checks.
   Pass required before step 2.
2. **VLAN through the switch.** Spare switch between spare router and AX23.
   Run VLAN Phase 4 steps 4.2-4.6 in [tests/ax23-full-run-plan.md](../tests/ax23-full-run-plan.md)
   (path test, router apply, AP apply, SSID, cleanup) using the switch per
   section 5.

## 9. Rollback

- Remove the static route on the main router. Lab becomes unreachable from
  OpenManage, home LAN unaffected.
- Unplug the spare router WAN. Lab keeps running internally.

## Safety rules

- Lab first for every VLAN step. Never run V4/V5a on the home router before
  the lab passes.
- Still never disconnect clients or change SSIDs/passwords on home gear without
  opt-in.
- Firmware flashes stay user-initiated.
