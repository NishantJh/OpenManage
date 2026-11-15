import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { startPoll } from "./useApi";
import type { ReactNode } from "react";
import { apiFetch } from "./api";
import type { NetworkState } from "./types";
import { STATE_REFRESHED_EVENT } from "./stateRefresh";

type NetworkStateValue = {
  state: NetworkState | null;
  loading: boolean;
  error: string;
  refresh: () => Promise<void>;
};

const NetworkStateContext = createContext<NetworkStateValue | null>(null);

// One snapshot for every page under the provider. The server composes it from the canonical
// tables and caches it briefly, so pages read the same facts instead of fetching their own.
export function NetworkStateProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<NetworkState | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const inFlight = useRef(false);

  const refresh = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    try {
      const r = await apiFetch("/api/network-state");
      if (!r.ok) throw Error("request failed");
      setState((await r.json()) as NetworkState);
      setError("");
    } catch {
      // Keep the last good snapshot on screen; the page decides how to show the error.
      setError("Could not refresh the network state.");
    } finally {
      inFlight.current = false;
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
    const stopPoll = startPoll(() => void refresh(), 30000);
    const onFocus = () => void refresh();
    window.addEventListener("focus", onFocus);
    window.addEventListener(STATE_REFRESHED_EVENT, onFocus);
    return () => {
      stopPoll();
      window.removeEventListener("focus", onFocus);
      window.removeEventListener(STATE_REFRESHED_EVENT, onFocus);
    };
  }, [refresh]);

  return (
    <NetworkStateContext.Provider value={{ state, loading, error, refresh }}>
      {children}
    </NetworkStateContext.Provider>
  );
}

export function useNetworkState(): NetworkStateValue {
  const value = useContext(NetworkStateContext);
  if (!value) throw Error("useNetworkState must be used inside NetworkStateProvider");
  return value;
}
