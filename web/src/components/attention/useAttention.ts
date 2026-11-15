import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import type { AttentionView } from "../../types";

export type Load<T> =
  { phase: "loading" } | { phase: "error"; message: string } | { phase: "ready"; data: T };

export function useAttention() {
  const [state, setState] = useState<Load<AttentionView>>({ phase: "loading" });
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
      const data = await apiJSON<AttentionView>(
        "/api/attention",
        "GET",
        undefined,
        "Could not load what needs your attention",
      );
      if (mounted.current && id === seq.current) setState({ phase: "ready", data });
    } catch (e) {
      if (mounted.current && id === seq.current) {
        setState({
          phase: "error",
          message: e instanceof Error ? e.message : "Could not load what needs your attention",
        });
      }
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const dismiss = useCallback(
    async (key: string, days = 7) => {
      await apiJSON(
        `/api/attention/${encodeURIComponent(key)}/dismiss`,
        "POST",
        { days },
        "Could not hide this item",
      );
      await reload();
    },
    [reload],
  );

  const restore = useCallback(
    async (key: string) => {
      await apiJSON(
        `/api/attention/${encodeURIComponent(key)}`,
        "DELETE",
        undefined,
        "Could not restore this item",
      );
      await reload();
    },
    [reload],
  );

  return { state, reload, dismiss, restore };
}
