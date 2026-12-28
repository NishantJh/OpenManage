import { useEffect, useRef, useState } from "react";
import { Check, Minus, X } from "lucide-react";
import { apiJSON } from "../api";

// One progress view for every long action: which device, which step, how long it has taken
// and how long it usually takes. The server holds the state, so a reload shows it again.

export type JobDevice = {
  id: string;
  name: string;
  state: "waiting" | "running" | "ok" | "failed" | "skipped";
  step?: string;
  detail?: string;
  started_at?: string;
  finished_at?: string;
};
export type Job = {
  id: string;
  status: "running" | "done" | "failed" | "interrupted";
  devices: JobDevice[];
  started_at: string;
  finished_at?: string;
};
export type Usual = { runs: number; low_seconds: number; high_seconds: number };
type JobReply = { now: string; job: Job | null; usual: Usual | null };

export function duration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} s`;
  if (s < 3600) return s % 60 ? `${Math.floor(s / 60)} min ${s % 60} s` : `${s / 60} min`;
  return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}

export function usualText(usual: Usual | null): string {
  if (!usual) return "No usual time yet: it shows after 3 finished runs.";
  const { low_seconds: low, high_seconds: high, runs } = usual;
  const range = low === high ? duration(low) : `${duration(low)} to ${duration(high)}`;
  return `Usually ${range} per device (${runs} earlier runs).`;
}

// Slow means well past the upper end of earlier runs, not one second over it.
export function slowerThanUsual(seconds: number, usual: Usual | null): boolean {
  return !!usual && seconds > Math.max(usual.high_seconds * 1.5, usual.high_seconds + 15);
}

const between = (from: string | undefined, to: number) =>
  from ? (to - Date.parse(from)) / 1000 : 0;

// useLongJob reads the job while `active` (the request is in flight) or while it runs.
export function useLongJob(
  kind: string,
  target = "",
  active = false,
  onSettled?: () => void | Promise<unknown>,
) {
  const [reply, setReply] = useState<JobReply | null>(null);
  const [now, setNow] = useState(Date.now());
  const offset = useRef(0); // server clock minus browser clock
  const wasRunning = useRef(false);
  const settled = useRef(onSettled);
  settled.current = onSettled;
  const running = reply?.job?.status === "running";

  useEffect(() => {
    let stop = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      try {
        const query = new URLSearchParams({ kind, target });
        const data = await apiJSON<JobReply>(
          `/api/long-jobs?${query}`,
          "GET",
          undefined,
          "Could not read progress",
        );
        if (stop || !data || !("job" in data)) return;
        offset.current = Date.parse(data.now) - Date.now();
        setReply(data);
        const live = data.job?.status === "running";
        if (wasRunning.current && !live) void settled.current?.();
        wasRunning.current = live;
        if (!live && !active) return;
      } catch {
        // Progress is a convenience: the action itself reports its own errors.
      }
      if (!stop) timer = setTimeout(read, 2000);
    };
    void read();
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  }, [kind, target, active]);

  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [running]);

  return {
    job: reply?.job ?? null,
    usual: reply?.usual ?? null,
    running,
    now: now + offset.current,
  };
}

export function LongJobView({ job, usual, now }: { job: Job; usual: Usual | null; now: number }) {
  const running = job.status === "running";
  const total = between(
    job.started_at,
    running || !job.finished_at ? now : Date.parse(job.finished_at),
  );
  const finished = job.devices.filter((d) => d.state !== "waiting" && d.state !== "running").length;
  const failed = job.devices.some((d) => d.state === "failed");
  const head = running
    ? `Working · ${duration(total)}` +
      (job.devices.length > 1 ? ` · ${finished} of ${job.devices.length} devices done` : "")
    : job.status === "interrupted"
      ? "Interrupted: OpenManage restarted. Check the devices and run it again."
      : `${failed ? "Finished with problems" : "Finished"} · ${duration(total)}`;
  return (
    <div className="long-job">
      <p className="long-job-head" role="status">
        {head}
      </p>
      <ul>
        {job.devices.map((d) => {
          const spent = between(
            d.started_at,
            d.finished_at ? Date.parse(d.finished_at) : running ? now : Date.parse(job.started_at),
          );
          const slow = d.state === "running" && slowerThanUsual(spent, usual);
          return (
            <li key={d.id} className={`long-job-${d.state}`}>
              <span className="long-job-mark" aria-hidden="true">
                {d.state === "running" && running ? (
                  <span className="ui-spinner" />
                ) : d.state === "ok" ? (
                  <Check size={14} />
                ) : d.state === "failed" ? (
                  <X size={14} />
                ) : (
                  <Minus size={14} />
                )}
              </span>
              <span className="long-job-text">
                <b>{d.name}</b>
                <small>
                  {d.state === "running"
                    ? d.step
                    : d.state === "waiting"
                      ? running
                        ? "Waiting"
                        : "Not reached"
                      : d.state === "ok"
                        ? "Done"
                        : d.detail || (d.state === "failed" ? "Failed" : "Skipped")}
                </small>
                {slow && <small className="long-job-slow">Slower than usual. Still working.</small>}
              </span>
              {d.started_at && <span className="long-job-time">{duration(spent)}</span>}
            </li>
          );
        })}
      </ul>
      {running && <p className="muted">{usualText(usual)} You can leave this page.</p>}
    </div>
  );
}

export function LongJobProgress({
  kind,
  target = "",
  active = false,
  onSettled,
  liveOnly = false,
}: {
  kind: string;
  target?: string;
  active?: boolean;
  // Only while it runs: for pages that already show the result themselves.
  liveOnly?: boolean;
  onSettled?: () => void | Promise<unknown>;
}) {
  const { job, usual, running, now } = useLongJob(kind, target, active, onSettled);
  // A result left over from an earlier run must not pose as the result of this one.
  const earlier = useRef<string | undefined>(undefined);
  const before = useRef(active);
  if (active && !before.current && job && !running) earlier.current = job.id;
  before.current = active;
  if (!job || job.id === earlier.current || (liveOnly && !running)) return null;
  return <LongJobView job={job} usual={usual} now={now} />;
}
