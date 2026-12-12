import { useCallback, useEffect, useState } from "react";
import { apiJSON } from "../../api";
import type {
  Role,
  SqmTunerApplyResult,
  SqmTunerMode,
  SqmTunerRunResult,
  SqmTunerState,
} from "../../types";
import {
  formatMbps,
  hasActionableSuggestion,
  plainTunerError,
  recommendedUploadKbps,
} from "./sqmTunerHelpers";

export type AppliedTunerChange = {
  previousDownKbps: number;
  previousUpKbps: number;
  appliedDownKbps: number;
  appliedUpKbps: number;
  detail: string;
};

export type TunerNotice = {
  tone: "ok" | "warn" | "info";
  text: string;
};

type UseSqmTunerArgs = {
  deviceId: string;
  role: Role | string;
  sqmUnlocked: boolean;
  currentUploadKbps?: number;
  initialState?: SqmTunerState | null;
  initialLastApplied?: AppliedTunerChange | null;
  onStateChange?: (state: SqmTunerState | null) => void;
  onLastAppliedChange?: (applied: AppliedTunerChange | null) => void;
  onApplied?: () => void;
};

export function inferPrevUploadKbps(currentDownKbps: number, currentUploadKbps?: number): number {
  if (currentUploadKbps && currentUploadKbps > 0) return currentUploadKbps;
  return Math.max(1, Math.round(currentDownKbps / 4));
}

export function useSqmTuner({
  deviceId,
  role,
  sqmUnlocked,
  currentUploadKbps,
  initialState,
  initialLastApplied = null,
  onStateChange,
  onLastAppliedChange,
  onApplied,
}: UseSqmTunerArgs) {
  const [state, setState] = useState<SqmTunerState | null>(initialState ?? null);
  const [phase, setPhase] = useState<"loading" | "ready" | "error">(
    initialState !== undefined ? "ready" : "loading",
  );
  const [error, setError] = useState("");
  const [notice, setNotice] = useState<TunerNotice | null>(null);
  const [busyKind, setBusyKind] = useState<"" | "mode" | "run" | "apply" | "undo">("");
  const [lastApplied, setLastApplied] = useState<AppliedTunerChange | null>(initialLastApplied);

  const updateState = useCallback(
    (next: SqmTunerState | null) => {
      setState(next);
      onStateChange?.(next);
    },
    [onStateChange],
  );

  const updateApplied = useCallback(
    (next: AppliedTunerChange | null) => {
      setLastApplied(next);
      onLastAppliedChange?.(next);
    },
    [onLastAppliedChange],
  );

  const load = useCallback(
    async (signal?: AbortSignal) => {
      setPhase("loading");
      setError("");
      try {
        const data = await apiJSON<SqmTunerState>(
          `/api/devices/${encodeURIComponent(deviceId)}/sqm/tuner`,
          "GET",
          undefined,
          "Could not load tuner settings",
          signal ? { signal } : undefined,
        );
        updateState(data);
        setPhase("ready");
      } catch (e) {
        if (!signal?.aborted) {
          setError(
            plainTunerError(e instanceof Error ? e.message : "Could not load tuner settings"),
          );
          setPhase("error");
        }
      }
    },
    [deviceId, updateState],
  );

  useEffect(() => {
    if (!sqmUnlocked || role !== "admin") return;
    if (initialState !== undefined) {
      if (initialState) updateState(initialState);
      setPhase("ready");
      return;
    }
    const controller = new AbortController();
    setNotice(null);
    setLastApplied(null);
    void load(controller.signal);
    return () => controller.abort();
  }, [deviceId, sqmUnlocked, role]);

  async function saveMode(
    draftMode: SqmTunerMode,
    draftScheduled: boolean,
    ackAuto: boolean,
  ): Promise<boolean> {
    if (!state) return false;
    setBusyKind("mode");
    setError("");
    setNotice(null);
    try {
      const res = await apiJSON<{ mode: SqmTunerMode; scheduled_tests: boolean }>(
        `/api/devices/${encodeURIComponent(deviceId)}/sqm/tuner`,
        "PUT",
        {
          mode: draftMode,
          scheduled_tests: draftScheduled,
          acknowledge_disconnect:
            draftMode === "auto" ? state.settings.mode === "auto" || ackAuto : false,
        },
        "Could not save tuner settings",
      );
      updateState({
        ...state,
        settings: { ...state.settings, mode: res.mode, scheduled_tests: res.scheduled_tests },
      });
      setNotice({
        tone: "ok",
        text:
          res.mode === "auto"
            ? "Auto mode is now on within safe bounds."
            : "Saved: Ask mode is active and Auto is off.",
      });
      return true;
    } catch (e) {
      setError(plainTunerError(e instanceof Error ? e.message : "Could not save tuner settings"));
      return false;
    } finally {
      setBusyKind("");
    }
  }

  async function runCheckNow() {
    if (!state) return;
    setBusyKind("run");
    setError("");
    setNotice(null);
    try {
      const res = await apiJSON<SqmTunerRunResult>(
        `/api/devices/${encodeURIComponent(deviceId)}/sqm/tuner/run`,
        "POST",
        undefined,
        "Could not check the speed limit",
      );
      if (res.busy) {
        setNotice({
          tone: "warn",
          text: "Skipped because the device is busy right now. Adjustments never run while busy.",
        });
        return;
      }
      if (res.applied && res.suggestion) {
        if (res.suggestion.current_kbps > 0) {
          updateApplied({
            previousDownKbps: res.suggestion.current_kbps,
            previousUpKbps: inferPrevUploadKbps(res.suggestion.current_kbps, currentUploadKbps),
            appliedDownKbps: res.suggestion.recommended_kbps,
            appliedUpKbps: recommendedUploadKbps(
              res.suggestion,
              currentUploadKbps,
              state.history ?? [],
            ),
            detail: plainTunerError(res.detail || ""),
          });
        }
        await load();
        onApplied?.();
        return;
      }
      if (res.suggestion) {
        // The server read the device first, so reload the card: current rates, counters and
        // the parent settings must show that fresh read, not the page's older copy.
        await load();
        onApplied?.();
        const measured = res.suggestion.max_kbps > 0;
        setNotice({
          tone: measured ? "info" : "warn",
          text: hasActionableSuggestion(res.suggestion)
            ? "Checked: a speed limit adjustment is ready to review."
            : measured
              ? "Checked: your current limit matches your recent speed tests."
              : "Checked: no speed has been measured with smart queue off yet, so there is nothing to compare. Use Find best settings.",
        });
      }
    } catch (e) {
      setError(plainTunerError(e instanceof Error ? e.message : "Could not check the speed limit"));
    } finally {
      setBusyKind("");
    }
  }

  async function applyLimit(downloadKbps: number, uploadKbps: number): Promise<boolean> {
    if (!state) return false;
    const prevDown = state.suggestion.current_kbps;
    const prevUp = inferPrevUploadKbps(prevDown, currentUploadKbps);
    setBusyKind("apply");
    setError("");
    setNotice(null);
    try {
      const res = await apiJSON<SqmTunerApplyResult>(
        `/api/devices/${encodeURIComponent(deviceId)}/sqm/tuner/apply`,
        "POST",
        { download_kbps: downloadKbps, upload_kbps: uploadKbps, acknowledge_disconnect: true },
        "Could not apply the new speed limit",
      );
      if (res.status === "applied") {
        if (prevDown > 0) {
          updateApplied({
            previousDownKbps: prevDown,
            previousUpKbps: prevUp,
            appliedDownKbps: downloadKbps,
            appliedUpKbps: uploadKbps,
            detail: plainTunerError(res.detail || ""),
          });
        }
        await load();
        onApplied?.();
        return true;
      }
      setError(plainTunerError(res.detail || "The change did not apply."));
      return false;
    } catch (e) {
      setError(
        plainTunerError(e instanceof Error ? e.message : "Could not apply the new speed limit"),
      );
      return false;
    } finally {
      setBusyKind("");
    }
  }

  async function undoLimit(): Promise<boolean> {
    if (!lastApplied) return false;
    setBusyKind("undo");
    setError("");
    setNotice(null);
    try {
      const res = await apiJSON<SqmTunerApplyResult>(
        `/api/devices/${encodeURIComponent(deviceId)}/sqm/tuner/apply`,
        "POST",
        {
          download_kbps: lastApplied.previousDownKbps,
          upload_kbps: lastApplied.previousUpKbps,
          acknowledge_disconnect: true,
        },
        "Could not restore the previous speed limit",
      );
      if (res.status === "applied") {
        const restoredLabel = formatMbps(lastApplied.previousDownKbps);
        updateApplied(null);
        await load();
        setNotice({
          tone: "ok",
          text: `Restored the previous download limit (${restoredLabel}).`,
        });
        onApplied?.();
        return true;
      }
      setError(plainTunerError(res.detail || "Could not restore the previous limit."));
      return false;
    } catch (e) {
      setError(
        plainTunerError(
          e instanceof Error ? e.message : "Could not restore the previous speed limit",
        ),
      );
      return false;
    } finally {
      setBusyKind("");
    }
  }

  return {
    state,
    phase,
    error,
    setError,
    notice,
    setNotice,
    busyKind,
    lastApplied,
    load,
    saveMode,
    runCheckNow,
    applyLimit,
    undoLimit,
  };
}
