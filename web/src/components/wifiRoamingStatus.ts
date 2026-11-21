import type { RoamingNetwork } from "../types";

export type RoamingStatus = { tone: "ok" | "warn" | "mute"; label: string };

// One line for a network card: did fast roaming reach every radio that serves this SSID?
export function roamingStatus(n: RoamingNetwork): RoamingStatus {
  const active = n.members.filter((m) => !m.disabled),
    fast = active.filter((m) => m.fast_roaming).length;
  if (n.excluded) return { tone: "mute", label: "Roaming kept off (your choice)" };
  if (active.length === 0) return { tone: "mute", label: "Off on every access point" };
  if (fast === 0) return { tone: "mute", label: "Fast roaming off" };
  if (fast === active.length)
    return {
      tone: "ok",
      label: `Fast roaming on all ${active.length} access point${active.length === 1 ? "" : "s"}`,
    };
  return { tone: "warn", label: `Fast roaming on ${fast} of ${active.length}` };
}
