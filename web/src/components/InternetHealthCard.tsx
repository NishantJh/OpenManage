import { useState } from "react";
import { Activity } from "lucide-react";
import { apiJSON } from "../api";
import type { Role } from "../types";
import { useApi } from "../useApi";
import { Callout, Card, Checkbox, Segmented, shortDate, shortTime } from "./ui";
import {
  type HealthPoint,
  type InternetHealth,
  durationText,
  internetVerdict,
  linePath,
  mergePublic,
  niceMax,
  targetLabel,
} from "./internetHealth";

// Internet health history (docs/dev/design/internet-health.md): delay, lost packets and jitter
// from the router's own minute pings, plus the speed tests that already exist. Read-only: the
// numbers come from the store, and the card does not start any test.

type Range = "1h" | "24h" | "7d";
const RANGES: { value: Range; label: string }[] = [
  { value: "1h", label: "1 hour" },
  { value: "24h", label: "24 hours" },
  { value: "7d", label: "7 days" },
];
const SPAN_S: Record<Range, number> = { "1h": 3600, "24h": 86400, "7d": 604800 };
const W = 720;
const H = 140;
const LINE_CLASS = ["ih-line-a", "ih-line-b", "ih-line-c"];

function stamp(t: number, range: Range) {
  return range === "7d" ? shortDate(t * 1000) : shortTime(t * 1000);
}

function Axis({ range, from, to }: { range: Range; from: number; to: number }) {
  return (
    <div className="usage-chart-axis muted">
      <span>{stamp(from, range)}</span>
      <span>{stamp((from + to) / 2, range)}</span>
      <span>{stamp(to, range)}</span>
    </div>
  );
}

export default function InternetHealthCard({
  role,
  simple,
  deviceId,
}: {
  role: Role;
  simple: boolean;
  deviceId?: string;
}) {
  const [range, setRange] = useState<Range>("24h");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");
  const q = `/api/internet-health?range=${range}${deviceId ? `&device=${encodeURIComponent(deviceId)}` : ""}`;
  const { data, loading, error, reload } = useApi<InternetHealth>(q, {
    pollMs: 60_000,
    fallback: "Could not load Internet health",
  });

  const to = Math.floor(Date.now() / 1000);
  const from = to - SPAN_S[range];
  const bucket = data?.bucket_s ?? 300;
  const x = (t: number) => ((t - from) / (to - from)) * W;
  const series = data?.series ?? [];
  const lines: { key: string; label: string; pts: HealthPoint[] }[] = simple
    ? [{ key: "net", label: "Internet", pts: mergePublic(series) }]
    : series.map((s) => ({ key: s.target, label: targetLabel(s.target, false), pts: s.points }));
  const verdict = internetVerdict(series);
  const outages = data?.outages ?? [];
  const ongoing = outages.find((o) => o.ongoing);
  const maxMs = niceMax(Math.max(0, ...lines.flatMap((l) => l.pts.map((p) => p.ms ?? 0))));
  const y = (v: number) => H - 4 - (v / maxMs) * (H - 8);
  const loss = mergePublic(series);
  const speed = (data?.speed ?? []).filter((s) => !s.shaped || !simple);
  const maxMbps = niceMax(Math.max(0, ...speed.flatMap((s) => [s.down_mbps, s.up_mbps])));
  const ys = (v: number) => H - 4 - (v / maxMbps) * (H - 8);
  const num = (v: number | null, unit: string) =>
    v == null ? "-" : `${v < 10 ? v.toFixed(1) : Math.round(v)} ${unit}`;

  async function toggle(on: boolean) {
    setSaving(true);
    setErr("");
    try {
      await apiJSON("/api/internet-health", "PUT", { enabled: on }, "Could not save the setting");
      await reload();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not save the setting");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card
      icon={<Activity size={16} />}
      tone="cyan"
      title="Internet health"
      className="usage-section ih-card"
      subtitle={
        data?.device
          ? `Delay, lost packets and speed seen from ${data.device.name}. Updates every minute.`
          : "Delay, lost packets and speed of your Internet line."
      }
      action={<Segmented label="Time range" value={range} onChange={setRange} options={RANGES} />}
    >
      {error && <Callout tone="error">{error}</Callout>}
      {loading && !data && <div className="muted">Loading…</div>}
      {data && !data.device && (
        <div className="muted">Add a router to see how your Internet line behaves over time.</div>
      )}
      {data?.device && (
        <>
          {!data.enabled ? (
            <div className="muted">
              Internet health history is off. Turn it on below to start collecting.
            </div>
          ) : series.length === 0 ? (
            <div className="muted">
              No readings yet. The first one arrives within a minute of the router being online.
            </div>
          ) : (
            <>
              <div className={`ih-verdict ih-${verdict.tone}`} role="status">
                <i className="usage-dot" /> {verdict.title}
                {ongoing && ` for ${durationText(ongoing.seconds)}`}
              </div>
              {outages.length > 0 && (
                <ul className="ih-outages" aria-label="Times the Internet was down">
                  {[...outages].reverse().map((o) => (
                    <li key={o.start}>
                      <b>{o.ongoing ? "Down now" : `Down for ${durationText(o.seconds)}`}</b>
                      <span className="muted">
                        {" "}
                        {o.ongoing ? "since " : ""}
                        {stamp(o.start, range)}
                        {o.ongoing ? "" : ` to ${stamp(o.end + 60, range)}`}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              <div className="ih-tiles">
                <div>
                  <span className="muted">{simple ? "Delay" : "Latency"}</span>
                  <b>{num(verdict.ms, "ms")}</b>
                </div>
                <div>
                  <span className="muted">{simple ? "Dropped" : "Packet loss"}</span>
                  <b>{verdict.loss == null ? "-" : `${Math.round(verdict.loss)}%`}</b>
                </div>
                <div>
                  <span className="muted">{simple ? "Steadiness" : "Jitter"}</span>
                  <b>{num(verdict.jitter, "ms")}</b>
                </div>
              </div>
              <h4 className="ih-h">{simple ? "Delay" : "Latency (ms)"}</h4>
              <div className="usage-chart-wrap">
                <span className="usage-chart-max muted">Top {maxMs} ms</span>
                <svg
                  className="usage-chart"
                  viewBox={`0 0 ${W} ${H}`}
                  role="img"
                  preserveAspectRatio="none"
                  aria-label="Internet delay over time"
                >
                  {lines.map((l, i) => (
                    <path
                      key={l.key}
                      className={LINE_CLASS[i % 3]}
                      fill="none"
                      strokeWidth="2"
                      vectorEffect="non-scaling-stroke"
                      d={linePath(
                        l.pts.map((p) => ({ t: p.t, v: p.ms })),
                        x,
                        y,
                        bucket,
                      )}
                    />
                  ))}
                </svg>
                <Axis range={range} from={from} to={to} />
              </div>
              <div className="usage-legend muted">
                {lines.map((l, i) => (
                  <span key={l.key}>
                    <i className={`usage-dot ih-dot-${i % 3}`} /> {l.label}
                  </span>
                ))}
              </div>
              <h4 className="ih-h">{simple ? "Dropped packets" : "Packet loss (%)"}</h4>
              <div className="usage-chart-wrap">
                <svg
                  className="usage-chart ih-loss"
                  viewBox={`0 0 ${W} 40`}
                  role="img"
                  preserveAspectRatio="none"
                  aria-label="Dropped packets over time"
                >
                  {loss
                    .filter((p) => p.loss > 0)
                    .map((p) => (
                      <rect
                        key={p.t}
                        className="ih-lossbar"
                        x={x(p.t)}
                        width={Math.max(2, (bucket / (to - from)) * W)}
                        y={40 - Math.max(3, (p.loss / 100) * 38)}
                        height={Math.max(3, (p.loss / 100) * 38)}
                      >
                        <title>
                          {stamp(p.t, range)}: {Math.round(p.loss)}% lost
                        </title>
                      </rect>
                    ))}
                </svg>
                {loss.every((p) => p.loss === 0) && (
                  <div className="muted">No dropped packets in this time.</div>
                )}
              </div>
            </>
          )}
          <h4 className="ih-h">Speed tests</h4>
          {speed.length === 0 ? (
            <div className="muted">
              No speed test in this time. Tests run only when you start one or turn on scheduled
              tests under Speed &amp; smart queue. This card never starts one.
            </div>
          ) : (
            <div className="usage-chart-wrap">
              <span className="usage-chart-max muted">Top {maxMbps} Mbit/s</span>
              <svg
                className="usage-chart"
                viewBox={`0 0 ${W} ${H}`}
                role="img"
                preserveAspectRatio="none"
                aria-label="Speed test results over time"
              >
                {speed.map((s) => (
                  <g key={s.t}>
                    <title>
                      {stamp(s.t, range)}: down {s.down_mbps.toFixed(0)}, up {s.up_mbps.toFixed(0)}{" "}
                      Mbit/s{s.shaped ? " (smart queue on)" : ""}
                    </title>
                    <circle className="ih-line-a-fill" cx={x(s.t)} cy={ys(s.down_mbps)} r="4" />
                    <circle className="ih-line-b-fill" cx={x(s.t)} cy={ys(s.up_mbps)} r="4" />
                  </g>
                ))}
              </svg>
              <Axis range={range} from={from} to={to} />
              <div className="usage-legend muted">
                <span>
                  <i className="usage-dot ih-dot-0" /> Download
                </span>
                <span>
                  <i className="usage-dot ih-dot-1" /> Upload
                </span>
              </div>
            </div>
          )}
          {role === "admin" && (
            <div className="ih-setting">
              <Checkbox
                checked={data.enabled}
                disabled={saving}
                onChange={(v) => void toggle(v)}
                label="Measure every minute"
                help="Sends 12 tiny pings a minute (about 1 KB) from the router. No speed tests, no downloads. History is kept 7 days."
              />
              {err && <Callout tone="error">{err}</Callout>}
            </div>
          )}
        </>
      )}
    </Card>
  );
}
