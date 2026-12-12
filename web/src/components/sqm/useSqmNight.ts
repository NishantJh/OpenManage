import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { Role, SqmNightSettings, SqmNightState } from "../../types";
import { plainTunerError } from "./sqmTunerHelpers";

const POLL_MS = 5000;

type Args = {
  deviceId: string;
  role: Role | string;
  sqmUnlocked: boolean;
  onApplied?: () => void;
};

/** Find best settings and night tune: load, poll while a run is going, act. */
export function useSqmNight({ deviceId, role, sqmUnlocked, onApplied }: Args) {
  const [state, setState] = useState<SqmNightState | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState<"" | "run" | "apply" | "save">("");
  const base = `/api/devices/${encodeURIComponent(deviceId)}/sqm/night`;
  const active = sqmUnlocked && role === "admin";
  const wasRunning = useRef(false);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const data = await apiJSON<SqmNightState>(
          base,
          "GET",
          undefined,
          "Could not load the night tune state",
          signal ? { signal } : undefined,
        );
        setState(data);
      } catch (e) {
        if (!signal?.aborted) {
          setError(plainTunerError(e instanceof Error ? e.message : "Could not load the state"));
        }
      }
    },
    [base],
  );

  useEffect(() => {
    if (!active) return;
    const c = new AbortController();
    setState(null);
    setError("");
    setNotice("");
    void load(c.signal);
    return () => c.abort();
  }, [active, load]);

  const running = state?.running ?? false;
  useEffect(() => {
    if (!active || !running) return;
    const t = setInterval(() => void load(), POLL_MS);
    return () => clearInterval(t);
  }, [active, running, load]);

  // When a run ends, the rates on the device may have changed: tell the parent to refresh.
  useEffect(() => {
    if (wasRunning.current && !running) onApplied?.();
    wasRunning.current = running;
  }, [running, onApplied]);

  async function runNow(): Promise<void> {
    setBusy("run");
    setError("");
    setNotice("");
    try {
      await apiJSON(
        base + "/run",
        "POST",
        { acknowledge_disconnect: true },
        "Could not start the test",
      );
      await load();
    } catch (e) {
      setError(plainTunerError(e instanceof Error ? e.message : "Could not start the test"));
    } finally {
      setBusy("");
    }
  }

  async function applySuggestion(runId: number): Promise<void> {
    setBusy("apply");
    setError("");
    setNotice("");
    try {
      const res = await apiJSON<{ status: string; detail: string }>(
        base + "/apply",
        "POST",
        { run_id: runId, acknowledge_disconnect: true },
        "Could not apply the best settings",
      );
      if (res.status === "applied") {
        setNotice("Best settings are on.");
        onApplied?.();
      } else {
        setError(plainTunerError(res.detail || "The change did not apply."));
      }
      await load();
    } catch (e) {
      setError(
        plainTunerError(e instanceof Error ? e.message : "Could not apply the best settings"),
      );
    } finally {
      setBusy("");
    }
  }

  async function saveSettings(next: SqmNightSettings, ack: boolean): Promise<boolean> {
    setBusy("save");
    setError("");
    setNotice("");
    try {
      await apiJSON(
        base,
        "PUT",
        { ...next, acknowledge_disconnect: ack },
        "Could not save night tune",
      );
      setNotice(next.night_tune ? "Night tune is on." : "Night tune is off.");
      await load();
      return true;
    } catch (e) {
      setError(plainTunerError(e instanceof Error ? e.message : "Could not save night tune"));
      return false;
    } finally {
      setBusy("");
    }
  }

  return { state, error, notice, busy, runNow, applySuggestion, saveSettings };
}
