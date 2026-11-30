import type {
  DeviceSettings,
  DeviceSettingsSchema,
  SqmSpeedTestResult,
  SqmTunerMode,
  SqmTunerSuggestion,
} from "../../types";

export const NEVER_WHILE_BUSY_TEXT =
  "Speed tests and automatic adjustments never run while the network is busy or another change is in progress.";

export function isSqmGateOpen(schema: DeviceSettingsSchema | null | undefined): boolean {
  return Boolean(schema?.pages?.some((p) => p.key === "sqm"));
}

export function hasActionableSuggestion(
  suggestion: SqmTunerSuggestion | null | undefined,
): boolean {
  return suggestion?.action === "raise" || suggestion?.action === "lower";
}

export function formatMbpsNumber(kbps: number): string {
  if (!Number.isFinite(kbps) || kbps <= 0) return "";
  const mbps = kbps / 1000;
  return Number.isInteger(mbps) ? String(mbps) : String(Number(mbps.toFixed(2)));
}

export function formatMbps(kbps: number): string {
  const num = formatMbpsNumber(kbps);
  return num ? `${num} Mbit/s` : "Not set";
}

export function currentUploadFromSettings(settings: DeviceSettings | null | undefined): number {
  const sec = settings?.packages?.sqm?.sections.find(
    (s) => s.name === "@queue[0]" || s.type === "queue",
  );
  const raw = Number(sec?.options.find((o) => o.name === "upload")?.value ?? 0);
  return Number.isFinite(raw) && raw > 0 ? Math.round(raw) : 0;
}

export function recommendedUploadKbps(
  suggestion: SqmTunerSuggestion,
  currentUploadKbps?: number,
  history?: SqmSpeedTestResult[] | null,
): number {
  if (suggestion.recommended_kbps <= 0) return 0;
  if (currentUploadKbps && currentUploadKbps > 0 && suggestion.current_kbps > 0) {
    return Math.max(
      1,
      Math.round(currentUploadKbps * (suggestion.recommended_kbps / suggestion.current_kbps)),
    );
  }
  const latest = history && history.length > 0 ? history[history.length - 1] : undefined;
  if (latest && latest.up_mbps > 0) {
    return Math.max(1, Math.round(latest.up_mbps * 0.9 * 1000));
  }
  return Math.max(1, Math.round(suggestion.recommended_kbps / 4));
}

export function clampDownloadKbps(
  downloadMbpsInput: string,
  suggestion: SqmTunerSuggestion,
): { ok: true; downloadKbps: number; clamped: boolean } | { ok: false; error: string } {
  const trimmed = downloadMbpsInput.trim();
  const parsed = Number(trimmed);
  if (!trimmed || !Number.isFinite(parsed) || parsed <= 0) {
    return { ok: false, error: "Enter a positive download limit in Mbit/s." };
  }
  const rawKbps = Math.round(parsed * 1000);
  if (rawKbps <= 0) {
    return { ok: false, error: "Enter a positive download limit in Mbit/s." };
  }
  if (suggestion.min_kbps > 0 && suggestion.max_kbps > 0) {
    const clampedKbps = Math.min(suggestion.max_kbps, Math.max(suggestion.min_kbps, rawKbps));
    return { ok: true, downloadKbps: clampedKbps, clamped: clampedKbps !== rawKbps };
  }
  return { ok: true, downloadKbps: rawKbps, clamped: false };
}

export function parseUploadKbps(
  uploadMbpsInput: string,
  downloadKbps: number,
): { ok: true; uploadKbps: number } | { ok: false; error: string } {
  const trimmed = uploadMbpsInput.trim();
  if (!trimmed) {
    return { ok: true, uploadKbps: Math.max(1, Math.round(downloadKbps / 4)) };
  }
  const parsed = Number(trimmed);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return { ok: false, error: "Enter a positive upload limit in Mbit/s." };
  }
  const kbps = Math.round(parsed * 1000);
  if (kbps <= 0) {
    return { ok: false, error: "Enter a positive upload limit in Mbit/s." };
  }
  return { ok: true, uploadKbps: kbps };
}

export function suggestionHeadline(action: SqmTunerSuggestion["action"]): string {
  if (action === "raise") return "Your internet looks faster than the limit we set. Raise it?";
  if (action === "lower") return "Calls and games lag under load. Lower the limit?";
  return "";
}

export function plainSuggestionReason(suggestion: SqmTunerSuggestion): string {
  if (suggestion.current_kbps <= 0 && /sqm/i.test(suggestion.reason)) {
    return "Smooth internet is not turned on yet. Turn it on first before tuning limits.";
  }
  return suggestion.reason.replace(/\bSQM\b/gi, "smooth internet").trim();
}

export function plainBoundsText(suggestion: SqmTunerSuggestion): string {
  if (suggestion.min_kbps > 0 && suggestion.max_kbps > 0) {
    return `Safe bounds: 50% to 95% of your best measured speed (${formatMbps(suggestion.min_kbps)} to ${formatMbps(suggestion.max_kbps)}). Values outside this range are adjusted to fit.`;
  }
  return "Changes always stay between 50% and 95% of your best measured speed.";
}

export function modeStatusLabel(mode: SqmTunerMode): string {
  return mode === "auto" ? "Auto on" : "Ask · Auto off";
}

export function modeDescription(mode: SqmTunerMode): string {
  return mode === "auto"
    ? "Automatic adjustments are on within safe bounds."
    : "Auto is off by default. OpenManage asks before changing limits.";
}

export function plainTunerError(msg: string): string {
  return msg.replace(/\bSQM\b/gi, "smooth internet");
}

export function canSaveTunerSettings({
  draftMode,
  savedMode,
  draftScheduled,
  savedScheduled,
  ackAuto,
}: {
  draftMode: SqmTunerMode;
  savedMode: SqmTunerMode;
  draftScheduled: boolean;
  savedScheduled: boolean;
  ackAuto: boolean;
}): { dirty: boolean; allowed: boolean } {
  const dirty = draftMode !== savedMode || draftScheduled !== savedScheduled;
  const needsAck = draftMode === "auto" && savedMode !== "auto" && !ackAuto;
  return { dirty, allowed: dirty && !needsAck };
}
