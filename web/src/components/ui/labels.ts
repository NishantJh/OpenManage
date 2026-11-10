// "HomeWiFi · 5 GHz" -> "HomeWiFi (5 GHz)"; a label without a band is unchanged.
export function wifiLabel(label: string): string {
  const [ssid, band] = label.split(" · ");
  return band ? `${ssid} (${band})` : label;
}
