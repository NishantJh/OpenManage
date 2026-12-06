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

  // refresh=true is the Retry button: it makes the server run the checks again instead of
  // answering from its short cache, and it throws if the request fails so the caller can say so.
  const reload = useCallback(async (refresh = false) => {
    const id = ++seq.current;
    setState((prev) => (prev.phase === "ready" ? prev : { phase: "loading" }));
    try {
      const data = await apiJSON<AttentionView>(
        refresh ? "/api/attention?refresh=1" : "/api/attention",
        "GET",
        undefined,
        "Could not load what needs your attention",
      );
      if (mounted.current && id === seq.current) setState({ phase: "ready", data });
    } catch (e) {
      const message = e instanceof Error ? e.message : "Could not load what needs your attention";
      if (mounted.current && id === seq.current) {
        // A failed Retry keeps the feed on screen; the caller shows the error beside the button.
        setState((prev) => (prev.phase === "ready" ? prev : { phase: "error", message }));
      }
      if (refresh) throw new Error(message);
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
