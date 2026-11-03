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
