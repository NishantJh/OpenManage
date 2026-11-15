import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { RunbookCatalog, TriageRun } from "../../types";

export type CatalogLoad =
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ready"; data: RunbookCatalog };

export type RunbookFlow =
  | { phase: "idle" }
  | { phase: "starting" }
  | { phase: "running"; run: TriageRun }
  | { phase: "done"; run: TriageRun }
  | { phase: "error"; message: string; run: TriageRun | null };

// Loads the runbook catalog once and runs one check at a time. Progress is polled while the
// server works; the run is memory only and disappears after ten minutes, which the card
// treats as an error with a retry.
export function useRunbooks(enabled: boolean) {
  const [catalog, setCatalog] = useState<CatalogLoad>({ phase: "loading" });
  const [flow, setFlow] = useState<RunbookFlow>({ phase: "idle" });
  const timer = useRef<number | null>(null);
  const alive = useRef(true);

  const stop = useCallback(() => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
    }
  }, []);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
      stop();
    };
  }, [stop]);

  const load = useCallback(async () => {
    setCatalog({ phase: "loading" });
    try {
      const data = await apiJSON<RunbookCatalog>(
        "/api/triage/runbooks",
        "GET",
        undefined,
        "Could not load the checks",
      );
      if (alive.current) setCatalog({ phase: "ready", data });
    } catch (e) {
      if (alive.current)
        setCatalog({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not load the checks",
        });
    }
  }, []);

  useEffect(() => {
    if (enabled) void load();
  }, [enabled, load]);

  const poll = useCallback(
    (id: string) => {
      stop();
      timer.current = window.setTimeout(async () => {
        if (!alive.current) return;
        try {
          const run = await apiJSON<TriageRun>(
            `/api/triage/runs/${id}`,
            "GET",
            undefined,
            "Could not read the check",
          );
          if (!alive.current) return;
          setFlow({ phase: run.status === "running" ? "running" : "done", run });
          if (run.status === "running") poll(id);
        } catch (e) {
          if (!alive.current) return;
          setFlow({
            phase: "error",
            run: null,
            message: e instanceof Error ? e.message : "Could not read the check",
          });
        }
      }, 700);
    },
    [stop],
  );

  const start = useCallback(
    async (runbook: string, deviceID?: string) => {
      stop();
      setFlow({ phase: "starting" });
      try {
        const run = await apiJSON<TriageRun>(
          `/api/triage/runbooks/${runbook}/run`,
          "POST",
          deviceID ? { device_id: deviceID } : {},
          "Could not start the check",
        );
        if (!alive.current) return;
        setFlow({ phase: run.status === "running" ? "running" : "done", run });
        if (run.status === "running") poll(run.id);
      } catch (e) {
        if (alive.current)
          setFlow({
            phase: "error",
            message: e instanceof Error ? e.message : "Could not start the check",
            run: null,
          });
      }
    },
    [poll, stop],
  );

  const reset = useCallback(() => {
    stop();
    setFlow({ phase: "idle" });
  }, [stop]);

  return { catalog, flow, load, start, reset };
}
