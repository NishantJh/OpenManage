import { useCallback, useEffect, useRef, useState } from "react";
import { apiJSON } from "../api";
import type { AutoChannelPreview, AutoChannelRun } from "../types";

export type AutoChannelCheck = {
  run: AutoChannelRun | null;
  checking: boolean;
  error: string;
  preview: AutoChannelPreview | null;
};

const empty: AutoChannelCheck = { run: null, checking: false, error: "", preview: null };
const KEY = "om_auto_channel_check";

// The server scans in the background, so this maps one run to what the card shows. It is pure so
// the poll outcome can be tested without a React renderer.
export function autoChannelOutcome(run: AutoChannelRun): AutoChannelCheck {
  if (run.status === "running") return { run, checking: true, error: "", preview: null };
  if (run.status === "failed")
    return { run, checking: false, error: run.detail || "Could not check channels", preview: null };
  return { run, checking: false, error: "", preview: run.result ?? { radios: [], applied: 0 } };
}

export const autoChannelPollDelay = 2000;

// A finished report is worth showing after a reload, but not for days: keep it for a short
// window so a stale result does not replace the live radio list.
const RESTORE_MS = 15 * 60 * 1000;

function remembered(): number | null {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (!raw) return null;
    const saved = JSON.parse(raw) as { id?: number; at?: number };
    if (
      !Number.isInteger(saved.id) ||
      typeof saved.at !== "number" ||
      Date.now() - saved.at > RESTORE_MS
    ) {
      window.localStorage.removeItem(KEY);
      return null;
    }
    return saved.id!;
  } catch {
    return null;
  }
}

function remember(id: number | null) {
  try {
    if (id === null) window.localStorage.removeItem(KEY);
    else window.localStorage.setItem(KEY, JSON.stringify({ id, at: Date.now() }));
  } catch {
    // A blocked storage area must not stop the check.
  }
}

// Start one dry run and poll it until it finishes. The run id is remembered so a reloaded page
// finds the same result instead of starting a second scan.
export function useAutoChannelPreview() {
  const [state, setState] = useState<AutoChannelCheck>(empty);
  const timer = useRef<number | null>(null);
  const alive = useRef(true);

  const stop = useCallback(() => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
    }
  }, []);

  const poll = useCallback(
    (id: number) => {
      stop();
      timer.current = window.setTimeout(async () => {
        if (!alive.current) return;
        try {
          const run = await apiJSON<AutoChannelRun>(
            `/api/wifi/auto-channel/preview/${id}`,
            "GET",
            undefined,
            "Could not read the channel check",
          );
          if (!alive.current) return;
          setState(autoChannelOutcome(run));
          if (run.status === "running") poll(id);
          else if (run.status === "failed") remember(null);
        } catch (e) {
          if (!alive.current) return;
          remember(null);
          setState((prev) => ({
            ...prev,
            checking: false,
            error: e instanceof Error ? e.message : "Could not read the channel check",
          }));
        }
      }, autoChannelPollDelay);
    },
    [stop],
  );

  useEffect(() => {
    alive.current = true;
    const id = remembered();
    if (id !== null) {
      setState({ ...empty, checking: true });
      poll(id);
    }
    return () => {
      alive.current = false;
      stop();
    };
  }, [poll, stop]);

  const start = useCallback(async () => {
    stop();
    setState({ ...empty, checking: true });
    try {
      const run = await apiJSON<AutoChannelRun>(
        "/api/wifi/auto-channel/preview",
        "POST",
        {},
        "Could not check channels",
      );
      setState(autoChannelOutcome(run));
      if (run.status === "running") {
        remember(run.id);
        poll(run.id);
      }
    } catch (e) {
      remember(null);
      setState({
        ...empty,
        error: e instanceof Error ? e.message : "Could not check channels",
      });
    }
  }, [poll, stop]);

  const reset = useCallback(() => {
    stop();
    remember(null);
    setState(empty);
  }, [stop]);

  return { state, start, reset };
}
