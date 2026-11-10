# Home Assistant room presence (plan.md Section 12, R4)

Optional and off by default. OpenManage publishes, for each room on the floor plan, how many
tracked Wi-Fi devices are placed there, so Home Assistant can show "people home" style sensors
or drive automations. Administrator-only settings: Configuration, "Home Assistant".

## What is sent

Per room, to the one MQTT broker you configure:

- `<topic prefix>/room/<room id>/count` (retained): the integer count of tracked devices
  currently connected and placed in that room, for example `2`. Rooms with nobody send `0`.
- `<discovery prefix>/sensor/openmanage/<room id>/config` (retained): the Home Assistant MQTT
  discovery config for one sensor per room (`state_class: measurement`, unit `devices`,
  `expire_after` 15 minutes, all under one "OpenManage" device).
- `<topic prefix>/test` (not retained): only when you press Send test.

Never sent: MAC addresses, device names, hostnames, labels, client IDs, signal figures or
anything else per device. The only per-device information that leaves OpenManage is that it is
included in one integer. Room IDs and names are the text you typed on the floor plan. Devices
hidden on the map are not counted. A device counts when it is connected and its access point was
polled recently (the same rule as the green dot), in the room of the access point that hears it
best after the placement hysteresis (R3).

Messages are sent when a count or the room list changes, and at least every 5 minutes. If
OpenManage stops sending, Home Assistant marks the sensors unavailable after 15 minutes. Counts
are published from the client tracking loop, so device tracking (switched on from the floor plan page) must
be on.

## Network targets

The feature reaches one host and port: the broker you enter (default port 8883 for TLS, 1883
without). It is outbound only. OpenManage never subscribes, never listens, and ignores anything
the broker sends. Each publish is one connection (connect, QoS 1 publish, disconnect) with an
8 s connect timeout and a 20 s limit for the whole cycle. After a failure it waits 2 minutes
before the next attempt, so an unreachable broker cannot stall the monitoring loop for long.

## Settings

| Setting | Notes |
|---|---|
| Enable | Off by default. Disabling stops publishing and clears the retained topics (see below). |
| Broker host, port | Hostname or IP address only; no scheme or path. |
| TLS | On by default. Certificates are always verified; there is no skip-verify option. Turning TLS off sends the password and counts in clear text and shows a warning. |
| CA certificate | Optional PEM for a broker signed by your own authority. It replaces the system roots. A public certificate, so the API returns it. |
| Username, password | Optional. Stored encrypted (AES-256-GCM with `OPENMANAGE_ENCRYPTION_KEY`, authenticated data bound to this setting). The API only says whether they are set. Leave the fields empty to keep them; "Remove" clears them. A password needs a username. |
| Topic prefix | Default `openmanage`. Letters, digits, `-`, `_`, up to four `/`-separated parts. |
| Discovery prefix | Default `homeassistant` (Home Assistant's default). |

### Broker account

Two kinds of login work, depending on the broker:

- **Home Assistant user.** With the Mosquitto app's default `logins: []`, the app authenticates
  against Home Assistant's own user database. Create a dedicated user under Settings → People →
  Users (for example `openmanage`) with a username and password. Any active user is accepted:
  the account does not need to be an administrator, because it only publishes MQTT messages.
  `homeassistant` and `addons` are reserved for Home Assistant itself and cannot be used by a
  client.
- **Local MQTT login.** The Mosquitto app can also hold its own users (`logins:` in its
  configuration). Those are not Home Assistant users and need no Home Assistant account.

The Mosquitto app grants any accepted user full publish/subscribe access unless ACLs are enabled.
With ACLs, the OpenManage user needs read/write on the topic prefix and the discovery prefix;
`homeassistant` and `addons` keep their unrestricted access. Home Assistant's MQTT integration
connects with its own account, so nothing here changes how Home Assistant itself reaches the broker.

Ports: the app listens on 1883 without TLS, and on 8883 with TLS only when `certfile` and
`keyfile` are configured. A default install therefore needs port 1883 and TLS off. Use the Home
Assistant host's IP address; `homeassistant.local` is mDNS and does not resolve inside the app
container.

The audit log records each settings change (enabled, host, port, TLS, prefixes, whether
credentials were set or cleared) and each test, never the credentials.

## Status, test and disabling

The settings page shows the outcome of the last attempt: worked, or a fixed message such as
"the broker refused the username or password", "the TLS handshake with the broker failed" or
"could not connect to the broker". Messages never contain broker output or credentials, and
failures are logged without detail. Send test publishes one non-retained message using the saved
settings, whether or not the feature is enabled, so you can check the connection first.

Disabling, or changing the broker, credentials or either prefix, empties the retained discovery
and state topics of every room it published, using the old settings, if the old broker can be
reached. If it cannot, the list of published rooms is kept and the loop retries while the feature
is off and tracking is on. A room removed from the floor plan is cleared on the next publish.
After pointing at a different broker while the old one was down, the old topics cannot be
cleared and the list is dropped; clear them on that broker with any MQTT client.

While retained topics are still waiting to be cleared, a save that turns publishing off and also
changes the broker, TLS, CA, credentials or a prefix is refused (409). Disable first; once the
clear succeeds, change the broker.

## Why the Paho client

MQTT 3.1.1 over TLS with QoS 1 acknowledgements is easy to get subtly wrong by hand (packet
framing, keep-alive, acknowledgement handling, TLS dialling). `github.com/eclipse/paho.mqtt.golang`
is the Eclipse Foundation's reference Go client, widely deployed and maintained, with a small
dependency set (`gorilla/websocket`, `golang.org/x/net`, `golang.org/x/sync`). Only the plain
`tcp://` and `ssl://` transports are configured. Its logging is left disabled, so no connection
detail reaches the log. The alternative, hand-rolled protocol code, would be more code to review
than the dependency.

## Rollback

Migration 038 is additive. An older app version ignores `home_assistant_settings`. Rolling back
loses the settings only; retained topics already on the broker stay until cleared (turn the
feature off in a version that has it first, or clear them with an MQTT client).

## Update: placement hints from Home Assistant devices (plan.md Section 12, R7)

Separate from the MQTT room counts above, and opt-in. Configuration page, "Home Assistant room hints". Read-only: nothing is ever written to Home Assistant.

**Link.** Address (`http://host:8123` or `https://…`, no path or login) and a long-lived access token of a Home Assistant administrator (only administrators can list the registries). The token is sealed with the instance key (AAD `openmanage:home-assistant-api:v1`), never returned, never in the audit log. An optional private CA is supported; certificates are always checked. With plain `http` the token crosses the LAN in clear text (the form warns).

**Sync.** About hourly, and on "Read areas now" (works before turning it on), the app opens one WebSocket to `/api/websocket`, authenticates, runs `config/area_registry/list` and `config/device_registry/list`, and closes. A device is an anchor when it is enabled, sits in a known area and has a `mac` connection. Only the keyed hash of the address (the Wi-Fi client key) is stored, in `ha_anchors`, with the device name. Areas that vanish, and anchors that vanish, are dropped with their fingerprints. Entity-level area overrides and integrations without a MAC (Zigbee) are not used; Zigbee presence hints are not built.

**Anchors.** Each HA area is mapped once to a floor plan room (`PUT /api/home-assistant/api/areas/{id}`; changing it drops that area's anchor fingerprints). While a non-excluded anchor with a mapped room is connected and two or more access points hear it, its signals are stored as one fingerprint in `wifi_room_samples` (`anchor_key`, migration 050), refreshed at most every 10 minutes. These count toward the 3 fingerprints per room and use the R6 matching unchanged. Exclude a device that moves (`PUT …/anchors/{id}`); that removes its fingerprint. Calibration Reset removes hand-made fingerprints only. Turning the feature off removes all anchor fingerprints.

An anchor is also a tracked Wi-Fi client, so its own mapped area places it directly: the Map shows it in that room, and the room counts and stays use the same room, **ahead of calibration and the room pin**. This is the administrator's manual choice and does not wait for a fingerprint match. It applies only while the link is on and the anchor is not excluded; a mapping to a room that no longer exists on the floor plan is ignored.

**Limits.** Endpoints are administrator only. A wrong area in Home Assistant gives a wrong fingerprint: check the list. Not tested against a real Home Assistant or real APs.

**Rollback.** Migration 050 is additive. Rolling back loses the settings, the mapping, the anchor list and anchor fingerprints; hand-made calibration stays.
