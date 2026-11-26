import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { startPoll } from "./useApi";
import type { ReactNode } from "react";
import { apiFetch } from "./api";
import type { NetworkState, UsageView } from "./types";
import { STATE_REFRESHED_EVENT, coalescedRunner, versionMoved } from "./stateRefresh";

export type NetworkStateValue = {
  state: NetworkState | null;
  loading: boolean;
  error: string;
  refresh: () => Promise<void>;
  // Moves when stored device state changed. 0 until the first read.
  version: number;
};

export const NetworkStateContext = createContext<NetworkStateValue | null>(null);

// One snapshot for the whole signed-in app. The server composes it from the canonical tables
// (docs/device-data.md). Every 30 seconds the provider asks only for the small state version and
// reads the whole snapshot again when that number moved, a window gains focus, or a Refresh
// button read the devices.
export function NetworkStateProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<NetworkState | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const known = useRef<number | null>(null);

  // One read at a time; a call made while one runs makes it go once more afterwards (N5), so a
  // read asked for right after a write is never answered by one that began before the write.
  const refresh = useMemo(
    () =>
      coalescedRunner(async () => {
        try {
          const r = await apiFetch("/api/network-state");
          if (!r.ok) throw Error("request failed");
          const next = (await r.json()) as NetworkState;
          known.current = next.state_version;
          setState(next);
          setError("");
        } catch {
          // Keep the last good snapshot on screen; the page decides how to show the error.
          setError("Could not refresh the network state.");
        } finally {
          setLoading(false);
        }
      }),
    [],
  );

  const checkVersion = useCallback(async () => {
    try {
      const r = await apiFetch("/api/network-state/version");
      if (!r.ok) return;
      const body = (await r.json()) as { state_version?: unknown };
      if (versionMoved(known.current, body.state_version)) await refresh();
    } catch {
      /* the next tick tries again */
    }
  }, [refresh]);

  useEffect(() => {
    void refresh();
    const stopPoll = startPoll(() => void checkVersion(), 30000);
    const onFocus = () => void checkVersion();
    const onRead = () => void refresh();
    window.addEventListener("focus", onFocus);
    window.addEventListener(STATE_REFRESHED_EVENT, onRead);
    return () => {
      stopPoll();
      window.removeEventListener("focus", onFocus);
      window.removeEventListener(STATE_REFRESHED_EVENT, onRead);
    };
  }, [refresh, checkVersion]);

  return (
    <NetworkStateContext.Provider
      value={{ state, loading, error, refresh, version: state?.state_version ?? 0 }}
    >
      {children}
    </NetworkStateContext.Provider>
  );
}

// The shared 24 hour usage view (N3). Null while loading, for roles that may not see traffic, or
// when the server could not read it. Pages that need another window still call /api/usage.
export function useSharedUsage(): UsageView | null {
  return useNetworkState().state?.usage ?? null;
}

export function useNetworkState(): NetworkStateValue {
  const value = useContext(NetworkStateContext);
  if (!value) throw Error("useNetworkState must be used inside NetworkStateProvider");
  return value;
}

export function useOptionalNetworkState(): NetworkStateValue | null {
  return useContext(NetworkStateContext);
}
