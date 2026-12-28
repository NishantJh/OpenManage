import type { MtuResult, PathHop, PathRound, PortCheckResult } from "../../types";

export const PATH_ROUNDS = 10;

export type PathRow = { key: string; hop: string; addr: string; sent: number; rtts: number[] };

// Adds one round to the running totals, hop by hop. The destination row comes from ping.
export function addRound(rows: PathRow[], round: PathRound): PathRow[] {
  const hops = new Map(rows.filter((r) => r.key !== "dest").map((r) => [r.key, r]));
  const add = (key: string, label: string, h: PathHop, prev?: PathRow): PathRow => ({
    key,
    hop: label,
    addr: h.addr || prev?.addr || "",
    sent: (prev?.sent ?? 0) + h.sent,
    rtts: [...(prev?.rtts ?? []), ...h.rtts],
  });
  for (const h of round.hops) {
    const key = String(h.hop);
    hops.set(key, add(key, key, h, hops.get(key)));
  }
  const dest = add(
    "dest",
    "Destination",
    round.destination,
    rows.find((r) => r.key === "dest"),
  );
  return [...[...hops.values()].sort((a, b) => Number(a.key) - Number(b.key)), dest];
}

// A hop that never answered has no loss figure: many routers simply do not reply.
export function lossText(row: PathRow): string {
  if (!row.rtts.length) return row.key === "dest" ? "100%" : "-";
  return Math.round(((row.sent - row.rtts.length) * 100) / row.sent) + "%";
}

export function msText(rtts: number[], pick: "avg" | "max"): string {
  if (!rtts.length) return "-";
  const n = pick === "max" ? Math.max(...rtts) : rtts.reduce((a, b) => a + b, 0) / rtts.length;
  return n.toFixed(n >= 100 ? 0 : 1) + " ms";
}

export type Verdict = { tone: "ok" | "warn" | "error" | "info"; title: string; text: string };

export function portVerdict(r: PortCheckResult, where: string): Verdict {
  switch (r.state) {
    case "open":
      return {
        tone: "ok",
        title: "Open",
        text: `${where} accepted the connection in ${r.millis} ms.`,
      };
    case "closed":
      return {
        tone: "warn",
        title: "Closed",
        text: `${where} did not accept: the connection was refused, or the address was not found.`,
      };
    case "no_answer":
      return {
        tone: "warn",
        title: "No answer",
        text: `Nothing came back from ${where} in 8 seconds. A firewall may be dropping it, or the address is off.`,
      };
    default:
      return {
        tone: "error",
        title: "This device cannot check ports",
        text: "Port forwarding is turned off in its SSH server. Pick another device.",
      };
  }
}

export function mtuVerdict(r: MtuResult, target: string): Verdict {
  if (r.status === "no_address")
    return { tone: "warn", title: "Name not found", text: `No IPv4 address for ${target}.` };
  if (r.status === "no_answer")
    return {
      tone: "warn",
      title: "No answer",
      text: `${target} does not answer ping. Try another address, such as 1.1.1.1.`,
    };
  const title = `Largest packet: ${r.mtu} bytes`;
  if (r.silent)
    return {
      tone: "warn",
      title,
      text: "Bigger packets are dropped without any notice, so some pages may half load. On the router, turn on Fix packet size (MSS clamping) for the internet firewall zone, under Fine-tune. Run the test again to rule out random loss.",
    };
  if (r.mtu >= 1500)
    return { tone: "ok", title, text: "Full size gets through. Nothing to change." };
  return {
    tone: "ok",
    title,
    text:
      r.mtu === 1492
        ? "This is normal for a PPPoE internet line."
        : "Smaller than the usual 1500, often a tunnel or mobile line. The path reports it, so this normally works.",
  };
}
