import type { AttentionItem, DayScore, WifiQualityWord } from "../types";

export type WifiQualitySummary = {
  word: WifiQualityWord;
  label: "Good" | "Fair" | "Poor";
  tone: "ok" | "warn" | "bad";
  quality: number | null;
  partial: boolean;
  weakest: string;
  cause: string;
  day: string;
  clientHours: number;
  windowDays: number;
  qualifyingDays: number;
  latest: DayScore;
};

export type WifiQualityPart = {
  key: "coverage" | "stability" | "speed" | "retries";
  label: string;
  weightPct: number;
  score: number | null;
  detail: string;
};

const WORD_LABELS: Record<WifiQualityWord, "Good" | "Fair" | "Poor"> = {
  good: "Good",
  fair: "Fair",
  poor: "Poor",
};

const WORD_TONES: Record<WifiQualityWord, "ok" | "warn" | "bad"> = {
  good: "ok",
  fair: "warn",
  poor: "bad",
};

// Cut-offs used only when the server has not yet attached `word` to a DayScore row
// (before D4 finalizes server-side cut-offs in cmd/openmanage/wifi_score.go).
// Always prefers `row.word` when provided by the server; never recalculates `quality`.
export function wifiQualityWord(row: Pick<DayScore, "word" | "quality">): WifiQualityWord | null {
  if (row.word === "good" || row.word === "fair" || row.word === "poor") {
    return row.word;
  }
  if (typeof row.quality === "number" && Number.isFinite(row.quality)) {
    if (row.quality >= 80) return "good";
    if (row.quality >= 60) return "fair";
    return "poor";
  }
  return null;
}

export function wifiQualityLabel(word: WifiQualityWord): "Good" | "Fair" | "Poor" {
  return WORD_LABELS[word];
}

export function wifiQualityTone(word: WifiQualityWord): "ok" | "warn" | "bad" {
  return WORD_TONES[word];
}

export function formatScoreValue(v: number | undefined | null): string {
  if (typeof v !== "number" || !Number.isFinite(v)) return "—";
  return v.toFixed(1);
}

export function latestQualifyingScore(rows: DayScore[] | null | undefined): DayScore | null {
  if (!Array.isArray(rows) || rows.length === 0) return null;
  let best: DayScore | null = null;
  let bestTime = -Infinity;
  for (const row of rows) {
    if (!row.enough) continue;
    const t = Date.parse(row.day);
    const stamp = Number.isFinite(t) ? t : 0;
    if (!best || stamp > bestTime || (stamp === bestTime && row.day > best.day)) {
      best = row;
      bestTime = stamp;
    }
  }
  return best;
}

export function summarizeWifiQuality(
  rows: DayScore[] | null | undefined,
): WifiQualitySummary | null {
  const latest = latestQualifyingScore(rows);
  if (!latest) return null;
  const word = wifiQualityWord(latest);
  if (!word) return null;
  const quality =
    typeof latest.quality === "number" && Number.isFinite(latest.quality) ? latest.quality : null;
  return {
    word,
    label: wifiQualityLabel(word),
    tone: wifiQualityTone(word),
    quality,
    partial: Boolean(latest.partial),
    weakest: latest.weakest?.trim() ?? "",
    cause: latest.cause?.trim() ?? "",
    day: latest.day,
    clientHours: latest.client_hours,
    windowDays: rows?.length ?? 0,
    qualifyingDays: rows?.filter((r) => r.enough).length ?? 0,
    latest,
  };
}

export function wifiQualityParts(latest: DayScore): WifiQualityPart[] {
  const hasCov = typeof latest.coverage === "number" && Number.isFinite(latest.coverage);
  const hasStab = typeof latest.stability === "number" && Number.isFinite(latest.stability);
  const hasSpeed = typeof latest.speed === "number" && Number.isFinite(latest.speed);
  const hasRetries = typeof latest.retries === "number" && Number.isFinite(latest.retries);
  return [
    {
      key: "coverage",
      label: "Coverage (40%)",
      weightPct: 40,
      score: hasCov ? (latest.coverage as number) : null,
      detail: `Weak signal (< -72 dBm): ${formatScoreValue(latest.bad_hours_pct)}% of client-hours`,
    },
    {
      key: "stability",
      label: "Stability (40%)",
      weightPct: 40,
      score: hasStab ? (latest.stability as number) : null,
      detail: `Drops: ${formatScoreValue(latest.drops_per_100)} / 100 h · Ping-pong: ${formatScoreValue(latest.ping_pong_per_100)} / 100 h`,
    },
    {
      key: "speed",
      label: "Speed (10%)",
      weightPct: 10,
      score: hasSpeed ? (latest.speed as number) : null,
      detail: hasSpeed
        ? "Negotiated link rate from iw station dump"
        : "Needs station stats from iw",
    },
    {
      key: "retries",
      label: "Retries (10%)",
      weightPct: 10,
      score: hasRetries ? (latest.retries as number) : null,
      detail: hasRetries ? "Tx retries and failed frames from iw" : "Needs station stats from iw",
    },
  ];
}

export function poorWifiAttentionKey(day: string): string {
  const d = day.slice(0, 10);
  return d ? `wifi_quality:poor:${d}` : "wifi_quality:poor";
}

export function buildPoorWifiAttentionItem(
  summary: WifiQualitySummary | null,
): AttentionItem | null {
  if (!summary || summary.word !== "poor") return null;
  return {
    key: poorWifiAttentionKey(summary.day),
    severity: "warning",
    source: "wifi_quality",
    title: "Wi-Fi quality is poor",
    detail: summary.cause || "Some devices had weak signal or dropped often.",
    evidence: {
      from: summary.day,
      to: summary.day,
    },
    action: {
      kind: "navigate",
      path: "/wifi",
      label: "Make Wi-Fi better",
    },
    since: summary.day,
    dismissible: false,
  };
}

// Contributes at most ONE poor-score item for the current qualifying day; repeated calls or
// polls never duplicate an existing `wifi_quality` item or re-add one in `dismissedKeys`.
export function mergeWifiAttentionItems(
  items: AttentionItem[],
  summary: WifiQualitySummary | null,
  dismissedKeys?: Set<string>,
): AttentionItem[] {
  const poor = buildPoorWifiAttentionItem(summary);
  if (!poor) return items;
  if (dismissedKeys?.has(poor.key)) return items;
  if (items.some((it) => it.source === "wifi_quality" || it.key === poor.key)) {
    return items;
  }
  return [poor, ...items];
}
