import { TimeChart, shortDate, shortTime } from "./ui";
import type { TimeChartLine } from "./ui";
import {
  type HealthPoint,
  type HealthSeries,
  type Outage,
  mergePublic,
  niceMax,
} from "./internetHealth";

const hhmm = (t: number) =>
  new Date(t * 1000).toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
const num = (v: number | null | undefined, d = 0) => (v == null ? "-" : `${v.toFixed(d)} ms`);

/** The delay chart: median line, min-max band, your normal, outage shading, loss lane. */
export default function InternetHealthChart({
  series,
  outages,
  baseline,
  bucketS,
  from,
  to,
  range,
  simple,
}: {
  series: HealthSeries[];
  outages: Outage[];
  baseline: number | null;
  bucketS: number;
  from: number;
  to: number;
  range: string;
  simple: boolean;
}) {
  const pub = mergePublic(series);
  const gw = series.find((s) => s.target === "gateway")?.points ?? [];
  const byT = new Map<number, HealthPoint>(pub.map((p) => [p.t, p]));
  const gwT = new Map<number, HealthPoint>(gw.map((p) => [p.t, p]));
  const lines: TimeChartLine[] = [
    {
      key: "net",
      label: "Internet",
      tone: "primary",
      points: pub.map((p) => ({ t: p.t, v: p.ms })),
    },
  ];
  if (!simple && gw.length)
    lines.push({
      key: "gw",
      label: "Gateway",
      tone: "violet",
      points: gw.map((p) => ({ t: p.t, v: p.ms })),
    });
  const top = niceMax(Math.max(10, baseline ?? 0, ...pub.map((p) => p.ms ?? 0)) * 1.1);
  const stamp = (t: number) => (range === "7d" ? shortDate(t * 1000) : shortTime(t * 1000));
  return (
    <TimeChart
      label={simple ? "Delay over time" : "Latency over time"}
      from={from}
      to={to}
      unit="ms"
      yMax={top}
      gapS={bucketS * 3}
      lines={lines}
      band={pub.map((p) => ({ t: p.t, lo: p.lo ?? null, hi: p.hi ?? null }))}
      baseline={
        baseline == null
          ? undefined
          : {
              value: baseline,
              label: simple ? "Your normal" : `Baseline ${Math.round(baseline)} ms`,
            }
      }
      shades={outages.map((o) => ({ from: o.start, to: o.end + 60 }))}
      lane={{
        label: simple ? "lost" : "loss",
        points: pub.map((p) => ({ t: p.t, v: p.loss })),
        max: 25,
        spanS: bucketS,
      }}
      xLabel={(t, edge) => (edge === "end" ? "Now" : stamp(t))}
      readout={(t) => {
        const p = byT.get(t) ?? gwT.get(t);
        if (!p) return null;
        const g = gwT.get(t);
        const title = `${stamp(t)}–${hhmm(t + bucketS)}`;
        const loss = p === g ? g.loss : (byT.get(t)?.loss ?? 0);
        const m = byT.get(t);
        return simple
          ? {
              title,
              rows: [
                { label: "Delay", value: num(m?.ms) },
                { label: "Steadiness", value: num(m?.jitter, 1) },
                { label: "Lost", value: `${Math.round(loss)}%` },
              ],
            }
          : {
              title,
              rows: [
                { label: "Latency", value: num(m?.ms) },
                {
                  label: "Range",
                  value:
                    m?.lo == null || m.hi == null
                      ? "-"
                      : `${Math.round(m.lo)}–${Math.round(m.hi)} ms`,
                },
                { label: "Gateway", value: num(g?.ms, 1) },
                { label: "Jitter", value: num(m?.jitter, 1) },
                { label: "Loss", value: `${Math.round(loss)}%` },
              ],
            };
      }}
    />
  );
}
