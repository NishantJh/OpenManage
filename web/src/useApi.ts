import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "./api";

// startPoll calls fn every `ms` while the tab is visible and returns a function that stops it.
// It is the only place in the web code that owns a timer. When the tab becomes visible again after
// missing a tick, fn runs once straight away.
export function startPoll(fn: () => void, ms: number): () => void {
  let missed = false;
  const timer = window.setInterval(() => {
    if (document.visibilityState === "hidden") {
      missed = true;
      return;
    }
    missed = false;
    fn();
  }, ms);
  const onVisible = () => {
    if (document.visibilityState === "visible" && missed) {
      missed = false;
      fn();
    }
  };
  document.addEventListener("visibilitychange", onVisible);
  return () => {
    window.clearInterval(timer);
    document.removeEventListener("visibilitychange", onVisible);
  };
}

// usePoll calls the latest fn every `ms` while `enabled`. Callers need no dependency list.
export function usePoll(fn: () => void, ms: number, enabled = true) {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => {
    if (!enabled) return;
    return startPoll(() => latest.current(), ms);
  }, [ms, enabled]);
}

export type ApiState<T> = {
  data: T | undefined;
  loading: boolean;
  error: string;
  reload: () => Promise<void>;
};

// useApi reads a GET path into state. Pass pollMs to read it again on a timer (paused while the
// tab is hidden) and `enabled: false` to skip. A failed re-read keeps the last good data.
export function useApi<T>(
  path: string,
  {
    pollMs,
    enabled = true,
    fallback = "Request failed",
  }: { pollMs?: number; enabled?: boolean; fallback?: string } = {},
): ApiState<T> {
  const [data, setData] = useState<T | undefined>(undefined);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState("");
  const current = useRef(path);
  current.current = path;
  const abortRef = useRef<AbortController | null>(null);
  const reload = useCallback(async () => {
    const asked = path;
    abortRef.current?.abort();
    const ac = new AbortController();
    abortRef.current = ac;
    try {
      const d = await apiJSON<T>(asked, "GET", undefined, fallback, { signal: ac.signal });
      if (ac.signal.aborted || current.current !== asked) return;
      setData(d);
      setError("");
    } catch (e) {
      if (ac.signal.aborted || current.current !== asked) return;
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      if (!ac.signal.aborted && current.current === asked) setLoading(false);
    }
  }, [path, fallback]);
  useEffect(() => {
    if (!enabled) return;
    setData(undefined);
    setError("");
    setLoading(true);
    void reload();
    return () => {
      abortRef.current?.abort();
    };
  }, [reload, enabled]);
  usePoll(() => void reload(), pollMs ?? 0, enabled && !!pollMs);
  return { data, loading, error, reload };
}
