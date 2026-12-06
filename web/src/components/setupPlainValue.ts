// Plain words for plan values. A plan item carries the raw UCI value ("1"); people read On/Off.
// `disabled` is inverted: disabled=1 means the network is Off.
const ON_OFF_OPTIONS = new Set([
  "ieee80211k",
  "bss_transition",
  "ieee80211r",
  "ignore",
  "packet_steering",
  "flow_offloading",
  "dhcpv6_ignore",
]);

export function plainPlanValue(key: string, value: string): string {
  const option = key.split(".").pop() ?? "";
  if (option === "disabled") return value === "1" ? "Off" : "On";
  if (ON_OFF_OPTIONS.has(option) && (value === "0" || value === "1")) {
    return value === "1" ? "On" : "Off";
  }
  return value;
}

// True when the plan writes the wireless config, the only case where Wi-Fi restarts.
export function planTouchesWifi(
  items: { key: string }[],
  off: Record<string, boolean> = {},
): boolean {
  return items.some((it) => it.key.startsWith("wireless.") && !off[it.key]);
}

// True when a ticked item changes more than the device name, so the person must agree to a restart.
export function planNeedsAck(items: { key: string }[], off: Record<string, boolean> = {}): boolean {
  return items.some((it) => !it.key.startsWith("system.") && !off[it.key]);
}
