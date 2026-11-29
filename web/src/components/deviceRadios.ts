import type { DeviceSettings, WifiClient } from "../types";

// One Wi-Fi radio as the device page shows it, built from the stored wireless configuration. No
// device is contacted: the same stored settings the Settings tab opens already say the band,
// channel and width.
export type DeviceRadio = {
  key: string;
  band: string;
  bandLabel: string;
  channel: string;
  width: string;
  enabled: boolean;
  clients: number;
};

const BAND_LABEL: Record<string, string> = {
  "2g": "2.4 GHz",
  "2.4g": "2.4 GHz",
  "5g": "5 GHz",
  "6g": "6 GHz",
};
const BAND_ORDER = ["5g", "6g", "2g"];

function bandOf(options: Map<string, string>): string {
  const raw = (options.get("band") ?? "").toLowerCase();
  if (BAND_LABEL[raw]) return raw.startsWith("2") ? "2g" : raw;
  const channel = Number(options.get("channel"));
  return Number.isFinite(channel) && channel > 14 ? "5g" : "2g";
}

function channelOf(options: Map<string, string>): string {
  const raw = (options.get("channel") ?? "").trim();
  return raw && raw !== "0" ? raw : "Auto";
}

function widthOf(htmode: string | undefined): string {
  const m = /(\d+)/.exec(htmode ?? "");
  return m ? m[1] : "";
}

// sectionBand reads the band of one live radio section from the stored settings, using the same
// rules as the device page: an explicit band, else the channel number.
export function sectionBand(settings: DeviceSettings | null | undefined, section: string): string {
  const s = settings?.packages?.wireless?.sections.find((x) => x.name === section);
  if (!s) return "";
  return bandOf(new Map(s.options.map((o) => [o.name, o.value ?? ""])));
}

export function deviceRadios(settings?: DeviceSettings | null): DeviceRadio[] {
  const sections = settings?.packages?.wireless?.sections ?? [];
  const radios = sections
    .filter((s) => s.type === "wifi-device")
    .map((section) => {
      const options = new Map(section.options.map((o) => [o.name, o.value ?? ""]));
      const band = bandOf(options);
      return {
        key: section.name,
        band,
        bandLabel: BAND_LABEL[band] ?? band,
        channel: channelOf(options),
        width: widthOf(options.get("htmode")),
        enabled: options.get("disabled") !== "1",
        clients: 0,
      };
    });
  return radios.sort(
    (a, b) => (BAND_ORDER.indexOf(a.band) + 1 || 9) - (BAND_ORDER.indexOf(b.band) + 1 || 9),
  );
}

// Connected Wi-Fi clients on one band, from the interface label the client list carries
// ("HomeWiFi · 5 GHz"). A client without a band label is not counted on any radio.
export function clientsOnBand(clients: WifiClient[], bandLabel: string): number {
  return clients.filter((c) => (c.interface_label ?? "").endsWith(" · " + bandLabel)).length;
}
