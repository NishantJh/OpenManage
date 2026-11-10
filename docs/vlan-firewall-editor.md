# VLAN firewall editor: pick and choose (spec)

Status: draft 2026-11-10. Docs only, nothing built. Builds on the rule table in [vlan-design.md](vlan-design.md) ("Firewall rules per preset") and rule shape. Read those first.

## Goal

Anyone can change what a new network may do, in plain words, with clear picks. Covers every user type, network type and use. The rules stay safe: locked rows stay locked, and nothing is blocked without the user's answer.

## Who uses it

| User type | What they see | What they can do |
|---|---|---|
| Beginner (default) | Presets and "What should this network do?" checklist | Pick uses, see the result, apply |
| Household admin | Same, plus a per-device list | Also pick which devices are on the network |
| Advanced | Rule rows with ports and directions | Add, remove and reorder rules; locked rows still locked |

The mode is a view setting. The same rules sit under all three.

## Network types

Guest, IoT, Cameras, Custom (as in the rule table), plus "extend this guest network to APs" when a `guest*` network already exists.

## Uses (the pick-and-choose list)

Each use is one checkbox. A use maps to rule rows; the row shows on the preview.

| Use | Maps to | Default by network type |
|---|---|---|
| Browse and stream from the internet | new network to internet | Guest on, IoT on, Cameras off |
| Visitors can reach the internet only | same as above, for Guest | Guest on |
| Smart home devices talk to Home Assistant | IoT pinhole to HA address (MQTT 1883, ESPHome 6053, HA 8123) | IoT on (address asked) |
| Phones and PCs on main LAN control the devices | main LAN to new network, new connections | Guest off, IoT on, Cameras on |
| Devices on this network talk to each other | new network to itself | Guest off (client isolation), IoT on, Cameras on |
| NVR records cameras | NVR address pinhole (user picks ports, RTSP 554 suggested) | Cameras off, asked |
| Cameras send to the cloud | new network to internet, cameras | Cameras off, asked |
| Find devices by name (casting, printers) | mDNS reflector (V9, opt-in) | off everywhere; warns about casting and printers |
| Printing from this network to main LAN | new network to printer address on the LAN | off; asked, address picked |
| Use IPv6 | IPv6 on the network | off; asked, later step |

Rule: any use that the default does not allow is shown in the list unticked. Ticking it adds the rule and shows the plain sentence before apply.

## Screens

1. **Pick the network type.** Four cards: Guest, IoT, Cameras, Custom. One short sentence each.
2. **Pick uses.** The checklist above. Unknown ones stay unticked. Each row shows: "Allow", "Block", or "Ask" (see below).
3. **Pick devices (household admin only).** Choose which devices or wired ports join this network. No device is moved without the V6/V7 opt-in.
4. **Review.** Plain-words summary: "These devices can... / These cannot...". Each line has a switch and an info link.
5. **Confirm.** Blocks and pinholes listed again. Apply runs the normal V4 path with rollback.

## Ask before block

- Any row that stops something a device may use is "Ask". It shows as a question with yes and no. Nothing is blocked until the user answers.
- Locked rows (router settings, replies) show a lock and a sentence on why. They cannot be unticked.
- Undo: every applied change can be undone, as V4 defines.

## Advanced view

- Rule rows as in the rule shape: name, from, to, port and protocol, action, locked, asked, plain text.
- Add a row with a port picker and a target picker (zone, address from IPAM, or "router").
- Validation: no row may reach the router settings page or SSH; no row may open the whole main LAN; pinholes need a single address.
- Changes show as a diff before apply.

## Safety rules (apply to the editor)

1. Locked rows cannot be edited in any view.
2. No row may open the whole main LAN or the router's admin pages.
3. Every block is an Ask until the user answers.
4. Presets are starting points only; changes are saved as the user's own rows.
5. The preview is the same data as the apply, so what you see is what gets written.

## Open questions for Nishant

1. Should household admins see device picks, or only admin users? (Default: admin only.)
2. Is a "print from this network" use needed in v1? (Default: later.)
