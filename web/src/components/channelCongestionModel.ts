import type {
  ChannelCongestionBar,
  ChannelCongestionDevice,
  ChannelCongestionRadio,
} from "../types";

export type ChannelTone = "clear" | "busy" | "crowded";

export const bandLabels: Record<string, string> = {
  "2g": "2.4 GHz",
  "5g": "5 GHz",
  "6g": "6 GHz",
};

// Channel numbers shown under the compact chart axis: enough context without label crowding.
export const channelTicks: Record<string, number[]> = {
  "2g": [1, 6, 11],
  "5g": [36, 44, 52, 100, 149],
  "6g": [1, 53, 101, 149, 197],
};

export function channelTone(busy: number): ChannelTone {
  if (!Number.isFinite(busy) || busy < 30) return "clear";
  if (busy < 60) return "busy";
  return "crowded";
}

export function channelPercent(busy: number): number {
  if (!Number.isFinite(busy) || busy <= 0) return 0;
  return Math.min(100, Math.round(busy));
}

export type RadioInsights = {
  busiest: ChannelCongestionBar | null;
  clearest: ChannelCongestionBar | null;
  current: ChannelCongestionBar | null;
};

export function radioInsights(radio: ChannelCongestionRadio): RadioInsights {
  const bars = radio.channels.filter((b) => Number.isFinite(b.busy));
  if (!bars.length) return { busiest: null, clearest: null, current: null };
  const busiest = [...bars].sort((a, b) => b.busy - a.busy || a.channel - b.channel)[0];
  const clearest = [...bars].sort((a, b) => a.busy - b.busy || a.channel - b.channel)[0];
  const current = bars.find((b) => b.current) ?? null;
  return { busiest, clearest, current };
}

// The band shown in the summary strip and insight cards: 5 GHz first, then 6 GHz, then 2.4 GHz.
export function primaryRadio(device: ChannelCongestionDevice): ChannelCongestionRadio | null {
  return (
    device.radios.find((r) => r.band === "5g") ??
    device.radios.find((r) => r.band === "6g") ??
    device.radios.find((r) => r.band === "2g") ??
    device.radios[0] ??
    null
  );
}

export function radioSummary(radio: ChannelCongestionRadio): string {
  const { busiest, clearest } = radioInsights(radio);
  if (!busiest || !clearest) return "";
  const word = channelTone(busiest.busy);
  let text = `Channel ${busiest.channel} is ${word} (${channelPercent(busiest.busy)}% busy).`;
  if (clearest.channel !== busiest.channel && clearest.busy < 30) {
    text += ` Channel ${clearest.channel} is clear.`;
  }
  return text;
}

export function radioSourceNote(radio: ChannelCongestionRadio): string {
  const measured = radio.channels.filter((b) => b.measured).length;
  if (measured === 0) return "Estimated from nearby networks";
  if (measured === radio.channels.length) return "Measured busy time";
  return "Measured busy time and nearby networks";
}

export function channelBarTitle(bar: ChannelCongestionBar): string {
  const parts = [
    `Channel ${bar.channel}`,
    `${channelPercent(bar.busy)}% ${bar.measured ? "busy" : "estimated busy"}`,
  ];
  if (bar.current) parts.push("current channel");
  if (bar.neighbours)
    parts.push(`${bar.neighbours} nearby ${bar.neighbours === 1 ? "network" : "networks"}`);
  return parts.join(", ");
}
