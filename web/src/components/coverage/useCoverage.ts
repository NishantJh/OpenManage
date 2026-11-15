import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { CoverageView } from "../../types";

export type CoverageLoad =
  | { phase: "idle" }
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ready"; data: CoverageView };

export function useCoverage(enabled: boolean) {
  const [state, setState] = useState<CoverageLoad>({ phase: "idle" });
  const seq = useRef(0);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const reload = useCallback(async () => {
    const id = ++seq.current;
    setState({ phase: "loading" });
    try {
      const data = await apiJSON<CoverageView>(
        "/api/wifi/coverage",
        "GET",
        undefined,
        "Could not estimate coverage",
      );
      if (mounted.current && id === seq.current) setState({ phase: "ready", data });
    } catch (e) {
      if (mounted.current && id === seq.current) {
        setState({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not estimate coverage",
        });
      }
    }
  }, []);

  useEffect(() => {
    if (enabled) void reload();
  }, [enabled, reload]);

  return { state, reload };
}
