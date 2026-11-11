import { useEffect, useRef } from "react";

// Auto-clears a transient success/info message after a few seconds. Pass a boolean `active`
// (the message is showing) and the setter that clears it. Do not use this for errors: they
// stay until the next action so they are not missed.
export function useAutoClear(active: boolean, clear: () => void, ttl = 7000) {
  const ref = useRef(clear);
  useEffect(() => { ref.current = clear; });
  useEffect(() => {
    if (!active) return;
    const timer = window.setTimeout(() => ref.current(), ttl);
    return () => window.clearTimeout(timer);
  }, [active, ttl]);
}
