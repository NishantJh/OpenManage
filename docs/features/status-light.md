# Status light

Show the network state on a device's own light, so you can see it from across the room. Off by default, per device.

Open the device and find **Status light** on the Overview.

1. Turn on **Use the status light**.
2. The card lists five states and the look each one has:
   - **All good**: the device reaches its gateway and the internet.
   - **Needs a look**: the device answers but a health check failed.
   - **Phone or modem link**: the internet comes in over a USB or mobile link.
   - **No internet**: the gateway answers, the internet does not.
   - **Link down**: no route or no gateway.
3. Press **Show** to see a look on the device now. The real state returns at the next check.

A light with several colors uses colors (green, yellow, blue, red). A one-color light uses blinking instead. Breathing needs a device that supports it; otherwise the light is steady and the card says so.

Expert mode also lets you pick which light, judge by the gateway only (for a device with no internet by design) and change each look. **Use the preset** goes back.

The light is set during automatic checks (Settings > Schedules). If they are off, the card offers to turn them on.

OpenManage sets the light while it runs and writes nothing to the device's flash. After a restart OpenManage sets it again at the next check. If OpenManage stops, the light keeps its last look until the device restarts. Turning the switch off puts the light back as it was.
