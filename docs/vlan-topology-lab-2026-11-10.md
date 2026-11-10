# VLAN topology lab, 2026-11-10

Router + managed switch + bridged AP + end AP. This run tested the exact V3 payloads against the topologies described by the OpenWrt DSA and VLAN documentation and common managed-switch guidance. It found a **management lockout bug in the current bridge-vlan approach on OpenWrt 25.12.6**.

## Topology

```
router (OpenWrt) -- trunk -- managed switch -- trunk -- bridged AP -- trunk -- end AP
   br-lan/eth0                  VLAN 1 untagged,        br-lan (eth0+eth1)      br-lan/eth0
   VLAN 20 tagged               VLAN 20 tagged          passes tagged frames    VLAN 20 interface
```

Lab: two disposable OpenWrt 25.12.6 containers (router, end AP) plus two Linux bridges on the Docker host. `omv4sw0` is the managed switch; `omv4ap0` is the bridged AP's internal bridge. A veth pair links them. The bridged AP can be VLAN-unaware (dumb bridge) or VLAN-aware with VLAN 1 untagged/PVID and VLAN 20 tagged on both its uplink and downlink.

References used:

- OpenWrt DSA mini-tutorial and VLAN wiki: `bridge-vlan` on `br-lan`, tagged trunk ports, untagged/PVID access ports.
- Linux `bridge(8)`: `pvid`, `untagged`, `self`; a VLAN-aware bridge needs the bridge's own port in the native VLAN to keep an untagged management address.
- Home Network Guy VLAN troubleshooting: the AP uplink carries management untagged and client VLANs tagged; the switch, router and AP must agree on the same VLAN ID; endpoint ports use untagged/PVID.
- Fabian Lee OpenWrt DSA guest Wi-Fi example: `bridge-vlan` sections and `br-lan.N` interfaces, with the management interface moved to a VLAN subinterface.

## Results

"802.1q-only" means the router/AP bridge is VLAN-unaware (`vlan_filtering=0`) and the test network is an 802.1q device `br-lan.20` on that bridge. "bridge-vlan" means the V3 payload: VLAN 1 `eth0:u*`, VLAN 20 `eth0:t`, and `br-lan.20` for the test address.

| Configuration | VLAN 20 ping | Management (VLAN 1) |
|---|---|---|
| 802.1q-only, managed switch trunk, dumb bridged AP | pass | pass |
| 802.1q-only, switch port to bridged AP access-only (no VLAN 20) | fail | pass |
| 802.1q-only, switch port to bridged AP "Trunk" tags VLAN 1 | pass | fail |
| 802.1q-only, bridged AP VLAN-aware, VLAN 1 untagged/PVID + VLAN 20 tagged on both ports | pass | pass |
| 802.1q-only, bridged AP VLAN-aware, VLAN 20 missing on the downlink | fail | pass |
| 802.1q-only, bridged AP VLAN-aware, VLAN 20 missing on the uplink | fail | pass |
| bridge-vlan on router and AP, correct switch and dumb bridged AP | pass | **fail** |
| bridge-vlan plus manual `bridge vlan add dev br-lan vid 1 pvid untagged self` on both | pass | pass |

The failure modes match the live run: an access-only switch port drops VLAN 20; a Trunk mode that tags VLAN 1 keeps VLAN 20 but cuts management. An intermediate bridged AP must carry VLAN 20 on both its uplink and downlink.

## Critical finding: bridge-vlan cuts management on 25.12.6

With `bridge-vlan` enabled, `bridge vlan show` on both router and AP reported:

```
eth0    1 PVID Egress Untagged
        20
br-lan  1
        20
```

The bridge's own port (`br-lan`) is in VLAN 1 but **not untagged/PVID**, so the management IP on `br-lan` sends tagged VLAN 1 frames while the switch expects untagged. Adding the self entry manually:

```
bridge vlan add dev br-lan vid 1 pvid untagged self
```

immediately restored management. This is the missing piece.

Upstream netifd has a `local_pvid` option for exactly this, but **the 25.12.6 netifd binary does not contain it** (`strings /sbin/netifd | grep local_pvid` returns nothing). Setting `local_pvid '1'` in the `bridge-vlan` UCI section is ignored on 25.12.6. The lab confirmed it.

Consequences for the current feature:

- V3 applies `bridge-vlan` on both devices. VLAN 20 works, but management is cut. The new management check will fail the test; the switch hint will wrongly blame the switch when the device configuration is the cause.
- V4/V5 use the same `planVLAN1`/`bridge-vlan` shape. A confirmed V4 apply would lock out the management address; the fresh read-back would fail and the 60 s rollback would restore it, so it should not stay locked out, but the apply cannot succeed on 25.12.6.
- The live run never reached V4/V5, so this was not visible there. It blocks the rest of pillar 8 on 25.12.6.

## Options

1. **802.1q-only on a VLAN-unaware bridge (preferred for plain bridges).** Keep `br-lan` and the management IP untouched; add only `br-lan.20` and pass tagged frames through the bridge to the switch. Proven in this lab on plain Linux bridges (router, bridged AP, end AP). It is additive and avoids the self-port problem entirely. Still needs an AX23 (DSA) hardware check: the DSA switch must forward tagged frames to the CPU with VLAN filtering off; if it does not, this option is not universal.
2. **Keep `bridge-vlan`, add the self VLAN 1 untagged/PVID with a typed operation.** A fixed, server-owned `bridge vlan add dev <bridge> vid 1 pvid untagged self` after `uci apply`; the inverse removes it. The 60 s UCI rollback does not cover a manual bridge command, so the operation needs its own verification and cleanup, and a lost server must not leave management broken. This is more code and more risk.
3. **Move `lan` to `br-lan.1`.** Works technically (the switch still sees VLAN 1 untagged) but violates the additive-only rule and changes the management interface device. Not acceptable for the current design.

Do not ship V4/V5 on 25.12.6 with the current `bridge-vlan` VLAN 1 shape. The next step is a decision between option 1 (with an AX23 DSA test) and option 2.

## Reproduction

- Two OpenWrt 25.12.6 containers on a Docker bridge; router `192.168.1.1`, end AP `192.168.1.3`.
- Managed switch bridge `omv4sw0`: router port and AP-uplink port `1 PVID Egress Untagged`, `20` tagged.
- Bridged AP bridge `omv4ap0`: dumb (`vlan_filtering=0`) or VLAN-aware with VLAN 1/20 on its two ports.
- End AP and router: V3 payload or `br-lan.20` 802.1q interface.
- Test: `ping -c3 169.254.255.2` over VLAN 20 and `ping -c2 192.168.1.3` over the untagged management network.
- For the self-port check: `bridge vlan show` inside each device; the `br-lan` self entry must show `1 PVID Egress Untagged`.
