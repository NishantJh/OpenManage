import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { ChannelCongestionReport } from "../types";

// Fetch the stored channel congestion view. refreshTick lets a caller reload after a channel
// check stores a new scan.
export function useChannelCongestion(refreshTick = 0) {
  const [report, setReport] = useState<ChannelCongestionReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError("");
    apiJSON<ChannelCongestionReport>(
      "/api/wifi/channel-congestion",
      "GET",
      undefined,
      "Could not load channel congestion",
    )
      .then((r) => {
        if (!alive) return;
        setReport(r);
        setLoading(false);
      })
      .catch((e) => {
        if (!alive) return;
        setError(e instanceof Error ? e.message : "Could not load channel congestion");
        setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [refreshTick, tick]);
  return {
    report,
    loading,
    error,
    reload: () => setTick((n) => n + 1),
  };
}
