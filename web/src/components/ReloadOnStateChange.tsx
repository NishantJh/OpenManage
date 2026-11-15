import { useEffect, useRef } from "react";
import { useNetworkState } from "../networkState";

// Runs onChange when the stored device state moved, not on the first read. Renders nothing.
export default function ReloadOnStateChange({ onChange }: { onChange: () => void }) {
  const { version } = useNetworkState();
  const seen = useRef(version);
  const latest = useRef(onChange);
  latest.current = onChange;
  useEffect(() => {
    if (version === seen.current) return;
    const first = seen.current === 0;
    seen.current = version;
    if (!first) latest.current();
  }, [version]);
  return null;
}
