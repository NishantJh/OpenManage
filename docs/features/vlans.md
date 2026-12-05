# VLANs

Part of the [docs](../README.md). For the design behind it, see the [VLANs design](../dev/design/vlans.md).

## Without OpenManage

You would plan the bridge VLAN tables, then edit the `network` and `wireless` configs on the router and on every access point, in the right order. You would also have to avoid locking yourself out partway through.

## With OpenManage

The VLAN wizard builds the plan for you. It tests the tagged path first. Then it applies the changes in a safe order, and you can undo them afterwards.

## What it does

- **Finds your current VLANs** and builds a plan from them.
- **Tests the tagged path before anything changes.** Run this test before the router step. After the VLAN exists, the test refuses to run again and says "VLAN N already exists". That is expected.
- **Applies the plan to the router and access points,** with a rollback and an undo.
- **Moves a Wi-Fi network (SSID) to a VLAN.**
- **Keeps the wizard simple.** You pick a purpose, check the plan, and apply it.
- **Covers smart-home devices.** For Home Assistant and discovery limits, see [IoT VLAN and Home Assistant](iot-vlan-home-assistant.md).

## What it never does

It does not configure a **switch**. For a switch, the wizard shows you written steps to follow by hand.
