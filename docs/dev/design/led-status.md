# Status light

Status: built, lab AX23 run found and fixed 3 issues 2026-12-13 (jsonfilter `&&` chain, activity LED groups, automatic-checks dependency); retest pending. Gate `ledStatusUnlocked` open 2026-12-14 (lab UI run passed on router and AP).
User page: [features/status-light.md](../../features/status-light.md).

## Goal

Show the network state on a device's own LED so a person sees it from across the room. Works on any OpenWrt device that exposes LEDs. Opt-in per device. No flash writes.

## How it works

- **Facts.** The poll already reads `/sys/class/leds` (S14, [device-data.md](../device-data.md)). Each `device / led` record also keeps `max`, `multi` (multicolor channel order from `multi_index`), `can_timer` and `can_pattern` (the kernel lists those triggers).
- **Groups.** LEDs that share a function (`green:status` and `red:status`) form one group. Names follow the kernel `devicename:color:function` scheme, read loosely. Port and Wi-Fi activity LEDs are left out, judged by the LED name (lan, wan, wlan, wifi, mt76, phy, 2g, 5g, usb), because board.json roles are not reliable. A group is the unit the user picks. Default: a group that can show colors, then a running/status LED.
- **State.** The monitor session runs one read (`led_status_probe`) only for devices with the light on: default route, its driver, gateway ping, internet ping. The judged state is stored as `device / light state` (volatile) and is one of `ok`, `attention` (device is degraded), `tether` (default route over a USB or mobile driver), `no_internet`, `link_down`. "Judge by gateway only" skips the internet check for devices walled off by design.
- **Looks.** A style is a color plus a pattern (steady, breathe, slow, fast). Preset: groups with color use green, yellow, blue, red. A single-color group tells states apart by pattern only. Expert can change every state.
- **Plan.** `ledPlan` turns a style into sysfs writes per LED. Multicolor LED: `multi_intensity` in channel order, brightness max. Several single-color LEDs: the matching one on, the others off; yellow from red plus green; a color the hardware lacks falls back to the first LED and is flagged "closest look". Breathe uses the `pattern` trigger when the kernel has it, else steady (flagged); on a light with one brightness step (`max_brightness` 1) it is only a one-second blink, so it is flagged too. Slow and fast use `timer`.
- **Needs automatic checks.** The tick runs in the monitor poll, so the light changes and returns to normal only while Settings > Schedules > Automatic checks is on. The card says so and offers **Turn on automatic checks** (admin), and quotes the real interval.
- **Other LED services.** The probe lists boot services with `led` in the name besides the stock `led` script (for example `wan-led`). If one exists the card warns that it may override the light. Found on the lab router, whose `wan-led` script rewrote the status LEDs within seconds.
- **Apply.** `ledStatusTick` runs inside the monitor session. It writes only when the state changed or the LEDs as read do not match the plan. A reboot resets the LEDs, so the next poll puts the look back. It skips while Find this device runs, takes the device direct-op lock, and audits each state change.
- **Restore.** Turning the light off writes each LED's saved trigger and brightness (saved when it was turned on), then runs `/etc/init.d/led restart` so the device's own `system.led` settings apply again. An unreachable device is reported; its light returns at the next reboot.

## Safety

- Writes only `/sys/class/leds/<name>/{trigger,brightness,multi_intensity,delay_on,delay_off,pattern}`. Names and values are checked in Go and in a shell `case`.
- Admin turns it on or off and edits looks. Operator can press Show. Everyone can read.
- If OpenManage stops, the light keeps its last look until the device restarts. A UCI `system.led` reload can reset it too; the next poll sets it again.
- Does not change `system.led` in UCI, so a backup or sysupgrade carries no change.

## API (dark behind the gate)

`GET|PUT /api/devices/{id}/led-status`, `POST /api/devices/{id}/led-status/try`. Table `led_status` (migration 122).

## UI

A card on the device Overview, Simple and Expert. Simple: switch, the five states with their look and **Show**. Expert adds which light, judge by, and per-state color and pattern. Hidden while the gate is closed or when no light was found.

## Lab (open)

Router and AP: turn on, Show each state, unplug WAN for `no_internet`, reboot and see it return, turn off and see the stock light return. Check `/etc/init.d/led restart` restores `system.led` triggers on 25.12.
