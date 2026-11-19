// Whether the device page offers to hide Wi-Fi warnings. The offer only makes sense for a
// device whose stored snapshot has no radios, or one the user already set, so an access
// point with radios never sees it. When no snapshot has been read, the page stays quiet.
export function showWifiAbsentCard({
  wifiAbsent,
  radiosKnown,
  radios,
}: {
  wifiAbsent: boolean;
  radiosKnown: boolean;
  radios: number;
}): boolean {
  if (wifiAbsent) return true;
  return radiosKnown && radios === 0;
}
