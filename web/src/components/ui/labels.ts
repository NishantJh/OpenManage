// "HomeWiFi · 5 GHz" -> "HomeWiFi (5 GHz)"; a label without a band is unchanged. Split on the
// last separator so an SSID that contains " · " keeps its own text.
export function wifiLabel(label: string): string {
  const i = label.lastIndexOf(" · ");
  return i < 0 ? label : `${label.slice(0, i)} (${label.slice(i + 3)})`;
}
