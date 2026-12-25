import { useEffect, useRef, useState } from "react";
import { startPoll } from "../useApi";
import { Terminal, X } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, DeviceActivity } from "../types";

const keep = 100;
// A small floating window listing the commands OpenManage runs on one device, newest at the
// bottom. The server records only the fixed command text and its outcome, never input or
// output, and the list is in memory there, so it empties when the server restarts.
export default function ActivityWindow({
  device,
  open,
  onOpenChange,
  onRunningChange,
}: {
  device: Device;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onRunningChange?: (running: boolean) => void;
}) {
  const [entries, setEntries] = useState<DeviceActivity[]>([]),
    [failed, setFailed] = useState(false);
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setEntries([]);
    setFailed(false);
    if (!device.has_key) return;
    let live = true;
    async function poll() {
      try {
        const rows = await apiJSON<DeviceActivity[]>(
          "/api/devices/" + device.id + "/activity",
          "GET",
          undefined,
          "Could not load activity",
        );
        if (!live) return;
        setFailed(false);
        setEntries(rows.slice(-keep));
      } catch {
        if (live) setFailed(true);
      }
    }
    void poll();
    const stop = startPoll(
      () => {
        void poll();
      },
      open ? 2000 : 8000,
    );
    return () => {
      live = false;
      stop();
    };
  }, [device.id, device.has_key, open]);
  useEffect(() => {
    if (open) end.current?.scrollIntoView({ block: "end" });
  }, [entries, open]);
  const running = entries.some((e) => e.status === "running");
  useEffect(() => {
    onRunningChange?.(running);
  }, [running, onRunningChange]);
  if (!device.has_key || !open) return null;
  return (
    <aside className="activity-window" aria-label="Device activity">
      <header>
        <b>
          <Terminal size={14} /> Activity · {device.name}
        </b>
        <button onClick={() => onOpenChange(false)} aria-label="Hide device activity">
          <X size={14} />
        </button>
      </header>
      <div className="activity-list" role="log" aria-live="polite">
        {failed && <p className="activity-empty">Could not load activity.</p>}
        {!failed && !entries.length && (
          <p className="activity-empty">No commands since the server started.</p>
        )}
        {entries.map((e) => (
          <div key={e.seq} className={"activity-row " + e.status}>
            <span className="activity-meta">
              <time>{new Date(e.time).toLocaleTimeString([], { hourCycle: "h23" })}</time> {e.label}
              {e.class === "write" && <em>write</em>}
              <span className="activity-state">
                {e.status === "running"
                  ? "running…"
                  : e.status === "ok"
                    ? "ok · " + e.duration_ms + " ms"
                    : e.error || "failed"}
              </span>
            </span>
            <code>{e.command}</code>
          </div>
        ))}
        <div ref={end} />
      </div>
    </aside>
  );
}
