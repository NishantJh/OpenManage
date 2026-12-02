import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { ReachView } from "../../types";

export type ReachLoad =
  | { phase: "idle" }
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ready"; data: ReachView };

export type ReachBand = "5" | "2.4";

// The reach estimate is read once per band when the layer is on, and again after the map is
// saved. It never polls: walls and placements change only when the user saves them.
export function useReach(enabled: boolean, band: ReachBand, floor = "", cross = false) {
  const [state, setState] = useState<ReachLoad>({ phase: "idle" });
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
    setState((prev) => (prev.phase === "ready" ? prev : { phase: "loading" }));
    try {
      const data = await apiJSON<ReachView>(
        "/api/floor-plan/reach?band=" +
          band +
          (floor ? "&floor=" + encodeURIComponent(floor) : "") +
          (cross ? "&cross_floor=1" : ""),
        "GET",
        undefined,
        "Could not estimate Wi-Fi reach",
      );
      if (mounted.current && id === seq.current) setState({ phase: "ready", data });
    } catch (e) {
      if (mounted.current && id === seq.current) {
        setState({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not estimate Wi-Fi reach",
        });
      }
    }
  }, [band, floor, cross]);

  useEffect(() => {
    if (enabled) void reload();
    else setState({ phase: "idle" });
  }, [enabled, reload]);

  return { state, reload };
}
