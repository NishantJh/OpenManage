import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { OptimizeRun } from "../../types";

export type OptimizeLoad =
  | { phase: "idle"; run: null; message: "" }
  | { phase: "loading"; run: OptimizeRun | null; message: string }
  | { phase: "ready"; run: OptimizeRun; message: string }
  | { phase: "error"; run: OptimizeRun | null; message: string };

const busy = (status: string) =>
  status === "previewing" || status === "applying" || status === "undoing";

// One optimize run with polling while the server is preparing or changing devices. The panel
// owns the selection and acknowledgement; this hook only talks to the API.
export function useOptimizeRun() {
  const [state, setState] = useState<OptimizeLoad>({ phase: "idle", run: null, message: "" });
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

  const poll = useCallback(
    (id: number, status: string) => {
      stop();
      const delay = status === "previewing" ? 2000 : 3000;
      timer.current = window.setTimeout(async () => {
        if (!alive.current) return;
        try {
          const run = await apiJSON<OptimizeRun>(
            `/api/wifi/optimize/${id}`,
            "GET",
            undefined,
            "Could not read the Wi-Fi change",
          );
          if (!alive.current) return;
          setState({ phase: "ready", run, message: "" });
          if (busy(run.status)) poll(id, run.status);
        } catch (e) {
          if (alive.current)
            setState((prev) => ({
              phase: "error",
              run: prev.run,
              message: e instanceof Error ? e.message : "Could not read the Wi-Fi change",
            }));
        }
      }, delay);
    },
    [stop],
  );

  const take = useCallback(
    (run: OptimizeRun) => {
      setState({ phase: "ready", run, message: "" });
      if (busy(run.status)) poll(run.id, run.status);
    },
    [poll],
  );

  const preview = useCallback(async () => {
    stop();
    setState({ phase: "loading", run: null, message: "" });
    try {
      take(
        await apiJSON<OptimizeRun>(
          "/api/wifi/optimize/preview",
          "POST",
          {},
          "Could not prepare the Wi-Fi changes",
        ),
      );
    } catch (e) {
      setState({
        phase: "error",
        run: null,
        message: e instanceof Error ? e.message : "Could not prepare the Wi-Fi changes",
      });
    }
  }, [stop, take]);

  const apply = useCallback(
    async (id: number, items: number[]) => {
      setState((prev) => ({ phase: "loading", run: prev.run, message: "" }));
      try {
        take(
          await apiJSON<OptimizeRun>(
            `/api/wifi/optimize/${id}/apply`,
            "POST",
            { items, acknowledge_disconnect: true },
            "Could not apply the Wi-Fi changes",
          ),
        );
      } catch (e) {
        setState((prev) => ({
          phase: "error",
          run: prev.run,
          message: e instanceof Error ? e.message : "Could not apply the Wi-Fi changes",
        }));
      }
    },
    [take],
  );

  const undo = useCallback(
    async (id: number) => {
      setState((prev) => ({ phase: "loading", run: prev.run, message: "" }));
      try {
        take(
          await apiJSON<OptimizeRun>(
            `/api/wifi/optimize/${id}/undo`,
            "POST",
            { acknowledge_disconnect: true },
            "Could not undo the Wi-Fi changes",
          ),
        );
      } catch (e) {
        setState((prev) => ({
          phase: "error",
          run: prev.run,
          message: e instanceof Error ? e.message : "Could not undo the Wi-Fi changes",
        }));
      }
    },
    [take],
  );

  const reload = useCallback(
    async (id: number) => {
      try {
        setState((prev) => ({ phase: "loading", run: prev.run, message: "" }));
        take(
          await apiJSON<OptimizeRun>(
            `/api/wifi/optimize/${id}`,
            "GET",
            undefined,
            "Could not read the Wi-Fi change",
          ),
        );
      } catch (e) {
        setState((prev) => ({
          phase: "error",
          run: prev.run,
          message: e instanceof Error ? e.message : "Could not read the Wi-Fi change",
        }));
      }
    },
    [take],
  );

  // A change already running (started before a reload, or from another card) is shown
  // instead of a second preview, which the server would refuse.
  const resume = useCallback(async () => {
    try {
      const runs = await apiJSON<OptimizeRun[]>(
        "/api/wifi/optimize",
        "GET",
        undefined,
        "Could not read the Wi-Fi changes",
      );
      const active = Array.isArray(runs)
        ? runs.find((r) => r.status === "applying" || r.status === "undoing")
        : undefined;
      if (active && alive.current) take(active);
      return !!active;
    } catch {
      return false;
    }
  }, [take]);

  const reset = useCallback(() => {
    stop();
    setState({ phase: "idle", run: null, message: "" });
  }, [stop]);

  return { state, preview, apply, undo, reload, reset, resume };
}
