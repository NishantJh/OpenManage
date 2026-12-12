// Pure signal history summary and SVG chart path helpers for DeviceDetailDrawer (B1).

export type ClientSignalPoint = {
  hour: string;
  median_dbm: number | null;
  min_dbm: number | null;
  max_dbm: number | null;
  link_rate_mbps: number | null;
  retry_pct: number | null;
  samples: number;
};

export type SignalBand = "good" | "ok" | "weak" | "none";

export type SignalSummary = {
  band: SignalBand;
  label: string;
  sentence: string;
  latestMedian: number | null;
  minDbm: number | null;
  maxDbm: number | null;
  avgLinkRate: number | null;
  avgRetryPct: number | null;
  pointCount: number;
};

export function signalBandOf(dbm: number | null): SignalBand {
  if (dbm == null) return "none";
  if (dbm >= -65) return "good";
  if (dbm >= -75) return "ok";
  return "weak";
}

export function summarizeSignal(
  points: ClientSignalPoint[],
  range: "24h" | "7d",
): SignalSummary {
  const valid = points.filter((p) => p.median_dbm != null);
  if (valid.length === 0) {
    return {
      band: "none",
      label: "No readings",
      sentence: "No signal readings yet for this device.",
      latestMedian: null,
      minDbm: null,
      maxDbm: null,
      avgLinkRate: null,
      avgRetryPct: null,
      pointCount: 0,
    };
  }
  const latestMedian = valid[valid.length - 1].median_dbm!;
  let minDbm = valid[0].min_dbm ?? valid[0].median_dbm!;
  let maxDbm = valid[0].max_dbm ?? valid[0].median_dbm!;
  let rateSum = 0,
    rateN = 0,
    retrySum = 0,
    retryN = 0,
    weakHours = 0;

  for (const p of valid) {
    const lo = p.min_dbm ?? p.median_dbm!;
    const hi = p.max_dbm ?? p.median_dbm!;
    if (lo < minDbm) minDbm = lo;
    if (hi > maxDbm) maxDbm = hi;
    if (p.median_dbm! < -75) weakHours++;
    if (p.link_rate_mbps != null && p.link_rate_mbps > 0) {
      rateSum += p.link_rate_mbps;
      rateN++;
    }
    if (p.retry_pct != null && p.retry_pct >= 0) {
      retrySum += p.retry_pct;
      retryN++;
    }
  }

  const band = signalBandOf(latestMedian);
  const windowWords = range === "7d" ? "the last 7 days" : "the last 24 hours";
  const label = band === "good" ? "Strong" : band === "ok" ? "Fair" : "Weak";
  const sentence =
    band === "good" && weakHours === 0
      ? `Signal has been strong over ${windowWords}.`
      : band === "weak" || weakHours > Math.max(1, Math.floor(valid.length / 3))
        ? `Signal was weak at times over ${windowWords}. Moving closer to an access point may help.`
        : `Signal has been fair over ${windowWords}.`;

  return {
    band,
    label,
    sentence,
    latestMedian,
    minDbm,
    maxDbm,
    avgLinkRate: rateN > 0 ? Math.round(rateSum / rateN) : null,
    avgRetryPct: retryN > 0 ? Math.round((retrySum / retryN) * 10) / 10 : null,
    pointCount: valid.length,
  };
}

// Maps dBm in [-95, -35] to SVG y coordinates [height - pad, pad].
export function buildSignalGeometry(
  points: ClientSignalPoint[],
  width: number,
  height: number,
  pad = 8,
): { line: string; band: string } {
  const valid = points.filter((p) => p.median_dbm != null);
  if (valid.length === 0) return { line: "", band: "" };
  const loDbm = -95,
    hiDbm = -35;
  const xAt = (i: number) =>
    valid.length === 1
      ? width / 2
      : pad + (i / (valid.length - 1)) * Math.max(1, width - pad * 2);
  const yAt = (dbm: number) => {
    const clamped = Math.max(loDbm, Math.min(hiDbm, dbm));
    const t = (clamped - loDbm) / (hiDbm - loDbm);
    return Math.round((height - pad - t * Math.max(1, height - pad * 2)) * 10) / 10;
  };
  const line = valid
    .map((p, i) => `${Math.round(xAt(i) * 10) / 10},${yAt(p.median_dbm!)}`)
    .join(" ");
  const top = valid.map(
    (p, i) => `${Math.round(xAt(i) * 10) / 10},${yAt(p.max_dbm ?? p.median_dbm!)}`,
  );
  const bot = [...valid]
    .reverse()
    .map(
      (p, i) =>
        `${Math.round(xAt(valid.length - 1 - i) * 10) / 10},${yAt(p.min_dbm ?? p.median_dbm!)}`,
    );
  return { line, band: [...top, ...bot].join(" ") };
}
