import { useCallback, useEffect, useState } from "react";
import { apiJSON } from "../../api";
import type { LinkEvent } from "../../types";

// One short-lived cache for the link-change list. The drawer opens and closes often, and the
// list is the same for every link on a device, so a 30 s cache avoids a fetch per open.
let cache: { key: string; at: number; items: LinkEvent[] } | null = null;
const CACHE_TTL_MS = 30_000;

export function clearLinkEventsCache() {
  cache = null;
}

// useLinkEvents loads the stored port changes for the given devices. The API filters by device,
// so a connection's history is not lost when the global newest-50 list is full.
export function useLinkEvents(deviceIds: string[]) {
  const key = [...new Set(deviceIds.filter(Boolean))].sort().join(",");
  const fresh = () => cache !== null && cache.key === key && Date.now() - cache.at < CACHE_TTL_MS;
  const [events, setEvents] = useState<LinkEvent[]>(() => (fresh() ? cache!.items : []));
  const [loading, setLoading] = useState(() => !fresh());
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);

  useEffect(() => {
    if (tick === 0 && fresh()) {
      setEvents(cache!.items);
      setLoading(false);
      return;
    }
    let alive = true;
    setLoading(true);
    setError("");
    const q = key ? `&device_id=${key}` : "";
    apiJSON<{ events?: LinkEvent[] } | LinkEvent[]>(
      `/api/network/link-events?limit=25${q}`,
      "GET",
      undefined,
      "Could not load link changes",
    )
      .then((res) => {
        if (!alive) return;
        const list = Array.isArray(res) ? res : (res?.events ?? []);
        cache = { key, at: Date.now(), items: list };
        setEvents(list);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load link changes");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, tick]);

  const reload = useCallback(() => setTick((n) => n + 1), []);
  return { events, loading, error, reload };
}
