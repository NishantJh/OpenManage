import { useState } from "react";
import { useNetworkState } from "../networkState";
import { freshnessText } from "../stateRefresh";
import { usePoll } from "../useApi";

// "Updated 2 min ago, from a Refresh." for the newest device read in the store.
export default function StateFreshness({ className = "muted" }: { className?: string }) {
  const { state } = useNetworkState();
  const [now, setNow] = useState(() => Date.now());
  usePoll(() => setNow(Date.now()), 30000);
  if (!state) return null;
  return (
    <small className={className}>{freshnessText(state.read_at, state.read_source, now)}</small>
  );
}
