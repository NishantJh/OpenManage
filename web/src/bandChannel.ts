type OnAir = { band?: string; channel?: number; interface_label?: string };

// "5 GHz, channel 36" for a Wi-Fi client; "" when the server sent no current reading.
export function bandChannel(c: OnAir): string {
  // Non-breaking spaces: a narrow line wraps after the comma, never inside "5 GHz".
  return [c.band, c.channel ? "channel " + c.channel : ""]
    .filter(Boolean)
    .map((s) => s!.replace(" ", "\u00a0"))
    .join(", ");
}

// The same with the network name in front when the access point reported it.
export function networkBandChannel(c: OnAir): string {
  if (!c.interface_label) return bandChannel(c);
  return c.interface_label + (c.channel ? ", channel\u00a0" + c.channel : "");
}
