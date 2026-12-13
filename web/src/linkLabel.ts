// Shared link label and slow-link verdict helper for Topology graph and Infrastructure Board/Tree.
// Both drawings consume this pure helper so words, hop badges, and slow-link reasons always agree.

export type LinkFact = {
  medium?: "cable" | "wifi_backhaul" | "wifi" | string;
  kind?: "wired" | "wifi" | "unknown";
  speedMbps?: number | null;
  capableMbps?: number | null;
  duplex?: string | null;
  port?: string;
  hops?: number | null;
  retriesPct?: number | null;
};

export type DescribedLink = {
  isWifi: boolean;
  iconKind: "radio" | "uplink";
  label: string;
  speedWords: string;
  hopBadge: string;
  port?: string;
  duplex?: string;
  slow: boolean;
  slowReason: string;
};

export function formatSpeedWords(mbps: number | null | undefined): string {
  if (mbps == null || mbps <= 0) return "";
  if (mbps >= 1000) {
    const g = mbps / 1000;
    return `${Number.isInteger(g) ? g : g.toFixed(1).replace(/\.0$/, "")} Gbit`;
  }
  return `${Math.round(mbps)} Mbit`;
}

export function describeLink(fact: LinkFact, simple: boolean): DescribedLink {
  const isWifi = fact.medium === "wifi_backhaul" || fact.medium === "wifi" || fact.kind === "wifi";
  const iconKind: "radio" | "uplink" = isWifi ? "radio" : "uplink";
  const sp = fact.speedMbps != null && fact.speedMbps > 0 ? fact.speedMbps : null;
  const cap = fact.capableMbps != null && fact.capableMbps > 0 ? fact.capableMbps : null;
  const retries = fact.retriesPct != null && fact.retriesPct >= 0 ? fact.retriesPct : null;

  let slow = false;
  let slowReason = "";
  if (isWifi) {
    if (sp != null && sp < 200) {
      slow = true;
      slowReason = `Wi-Fi backhaul is ${formatSpeedWords(sp)} (under 200 Mbit). Moving the access point closer or using a cable helps.`;
    } else if (retries != null && retries > 15) {
      slow = true;
      slowReason = `Wi-Fi retries are ${Math.round(retries)}% (over 15%). Interference or distance may be slowing this link.`;
    }
  } else if (sp != null && sp < 1000 && cap != null && cap >= 1000) {
    slow = true;
    slowReason = `Cable is running at ${formatSpeedWords(sp)}, but both ends can do ${formatSpeedWords(cap)}. Check the cable or port.`;
  }

  const speedText = formatSpeedWords(sp);
  const speedWords = isWifi ? (speedText ? `Wi-Fi ${speedText}` : "Wi-Fi") : speedText || "Cable";

  const hopBadge =
    fact.hops != null && fact.hops > 0 ? (fact.hops === 1 ? "1 hop" : `${fact.hops} hops`) : "";

  const duplex = fact.duplex?.trim() || undefined;
  const port = fact.port?.trim() || undefined;

  let label: string;
  if (simple) {
    if (isWifi) {
      label = slow ? "Wi-Fi, slow" : sp != null && sp >= 200 ? "Wi-Fi, fast" : "Wi-Fi";
    } else {
      label = slow ? "Cable, slow" : sp != null && sp >= 1000 ? "Cable, fast" : "Cable";
    }
  } else {
    label = duplex ? `${speedWords} (${duplex})` : speedWords;
  }

  return {
    isWifi,
    iconKind,
    label,
    speedWords,
    hopBadge,
    port,
    duplex,
    slow,
    slowReason,
  };
}

export function summarizeSpeedChange(
  events: { up: boolean; prev_up: boolean; speed_mbps?: number; prev_speed_mbps?: number; at: string }[],
): string {
  const hit = events.find(
    (e) =>
      e.up &&
      e.prev_up &&
      e.speed_mbps &&
      e.prev_speed_mbps &&
      e.speed_mbps !== e.prev_speed_mbps,
  );
  if (!hit || !hit.speed_mbps || !hit.prev_speed_mbps) return "";
  const d = new Date(hit.at);
  const when = Number.isNaN(d.getTime())
    ? ""
    : " on " + d.toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" });
  const verb = hit.speed_mbps < hit.prev_speed_mbps ? "Slowed to" : "Sped up to";
  return `${verb} ${formatSpeedWords(hit.speed_mbps)}${when}`;
}
