import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent } from "react";
import { bandPath, linePath, mergeTimes, nearestIndex, niceMax, yTicks } from "./timeChartModel";

// Time chart: one shared x axis (unix seconds), y gridlines with unit labels, lines, a min-max
// band, a dashed baseline, shaded ranges, stacked bars and a lane of bars under the plot (for
// loss). A crosshair and readout follow the pointer, a tap, or the arrow keys. The chart is
// one focusable slider whose value text is the readout. Hand-rolled SVG, drawn at pixel size so
// text stays sharp. Used by Internet health and Usage.

export type TimeChartLine = {
  key: string;
  label: string;
  tone: "primary" | "violet";
  points: { t: number; v: number | null }[];
};
export type TimeChartReadout = { title: string; rows: { label: string; value: string }[] };

type Props = {
  /** Accessible name, for example "Delay over the last 24 hours". */
  label: string;
  /** X range, unix seconds. */
  from: number;
  to: number;
  /** Y unit shown in the readout and the axis title, for example "ms". */
  unit: string;
  lines?: TimeChartLine[];
  band?: { t: number; lo: number | null; hi: number | null }[];
  baseline?: { value: number; label: string };
  shades?: { from: number; to: number }[];
  /** Stacked bars in the plot. parts[0] is at the bottom. */
  stacks?: { t: number; parts: number[] }[];
  stackTones?: ("primary" | "violet")[];
  stackSpanS?: number;
  /** A strip of bars under the plot on the same x axis. v is 0..max. */
  lane?: { label: string; points: { t: number; v: number }[]; max: number; spanS: number };
  /** A gap wider than this many seconds breaks a line. */
  gapS?: number;
  /** Fixed top of the y axis. Default: the next round number above the data. */
  yMax?: number;
  formatY?: (v: number) => string;
  xLabel: (t: number, edge: "start" | "mid" | "end") => string;
  readout: (t: number) => TimeChartReadout | null;
};

const NARROW = 520;
const LANE_H = 14;

export default function TimeChart({
  label,
  from,
  to,
  unit,
  lines = [],
  band,
  baseline,
  shades = [],
  stacks,
  stackTones = ["primary", "violet"],
  stackSpanS = 0,
  lane,
  gapS = 600,
  yMax,
  formatY = (v) => String(Math.round(v * 10) / 10),
  xLabel,
  readout,
}: Props) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(720);
  const [at, setAt] = useState<number | null>(null);
  const tipId = useId();

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const read = () => setWidth(Math.max(240, Math.round(el.getBoundingClientRect().width)));
    read();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const narrow = width < NARROW;
  const H = (narrow ? 150 : 190) + (lane ? LANE_H + 6 : 0) + 22;
  const T = 8;
  const B = 22 + (lane ? LANE_H + 6 : 0);
  const ih = H - T - B;

  const dataMax = Math.max(
    0,
    baseline?.value ?? 0,
    ...lines.flatMap((l) => l.points.map((p) => p.v ?? 0)),
    ...(band ?? []).map((p) => p.hi ?? 0),
    ...(stacks ?? []).map((s) => s.parts.reduce((a, b) => a + b, 0)),
  );
  const top = yMax ?? niceMax(dataMax);
  const ticks = yTicks(top, ih);
  const tickText = ticks.map((v, i) =>
    i === ticks.length - 1 ? `${formatY(v)} ${unit}` : formatY(v),
  );
  const L = Math.max(28, Math.max(...tickText.map((s) => s.length)) * 6.6 + 12);
  const R = 8;
  const iw = width - L - R;
  const span = Math.max(1, to - from);
  // Axis labels: drop the middle one when the three would touch (long dates on a phone).
  const xStart = xLabel(from, "start");
  const xMid = xLabel(from + span / 2, "mid");
  const xEnd = xLabel(to, "end");
  const textW = (t: string) => t.length * 6.6;
  const showMid = textW(xStart) + textW(xMid) + textW(xEnd) + 32 <= iw;
  const x = (t: number) => L + ((t - from) / span) * iw;
  const y = (v: number) => T + ih - (Math.min(v, top) / top) * ih;

  const times = useMemo(
    () =>
      mergeTimes(
        lines.flatMap((l) => l.points.map((p) => p.t)),
        (band ?? []).map((p) => p.t),
        (stacks ?? []).map((s) => s.t),
        (lane?.points ?? []).map((p) => p.t),
      ),
    [lines, band, stacks, lane],
  );
  const idx = at == null ? -1 : nearestIndex(times, at);
  const cur = idx >= 0 ? times[idx] : null;
  const info = cur == null ? null : readout(cur);

  function setFromX(clientX: number, el: SVGSVGElement) {
    const r = el.getBoundingClientRect();
    if (r.width <= 0) return;
    const px = ((clientX - r.left) / r.width) * width;
    const t = from + ((px - L) / iw) * span;
    setAt(times[nearestIndex(times, t)] ?? null);
  }
  function onPointer(e: PointerEvent<SVGSVGElement>) {
    setFromX(e.clientX, e.currentTarget);
  }
  function onKey(e: KeyboardEvent<SVGSVGElement>) {
    if (e.altKey || e.ctrlKey || e.metaKey || times.length === 0) return;
    const i = idx < 0 ? times.length - 1 : idx;
    let next = i;
    if (e.key === "ArrowLeft" || e.key === "ArrowDown") next = idx < 0 ? i : Math.max(0, i - 1);
    else if (e.key === "ArrowRight" || e.key === "ArrowUp")
      next = idx < 0 ? i : Math.min(times.length - 1, i + 1);
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = times.length - 1;
    else if (e.key === "Escape") {
      setAt(null);
      return;
    } else return;
    e.preventDefault();
    setAt(times[next]);
  }

  const cx = cur == null ? 0 : x(cur);
  const flip = cx > width / 2;
  useEffect(() => {
    const tip = tipRef.current;
    if (tip) tip.style.setProperty("--tc-x", `${Math.round(cx)}px`);
  }, [cx, info]);

  const valueText = info
    ? `${info.title}: ${info.rows.map((r) => `${r.label} ${r.value}`).join(", ")}`
    : "No reading selected. Use the arrow keys to move through the readings.";
  const bw = stackSpanS ? Math.max(1, (stackSpanS / span) * iw - 1) : 0;
  const laneY = T + ih + 6;

  return (
    <div className={`tc${narrow ? " tc-narrow" : ""}`} ref={wrapRef}>
      <svg
        className="tc-svg"
        viewBox={`0 0 ${width} ${H}`}
        width={width}
        height={H}
        role="slider"
        tabIndex={0}
        aria-label={`${label}. Use the left and right arrow keys to read values.`}
        aria-orientation="horizontal"
        aria-valuemin={0}
        aria-valuemax={Math.max(0, times.length - 1)}
        aria-valuenow={idx < 0 ? Math.max(0, times.length - 1) : idx}
        aria-valuetext={valueText}
        aria-describedby={info ? tipId : undefined}
        onPointerMove={onPointer}
        onPointerDown={onPointer}
        onPointerLeave={(e) => {
          if (e.pointerType === "mouse") setAt(null);
        }}
        onKeyDown={onKey}
        onBlur={() => setAt(null)}
      >
        <g className="tc-grid">
          {ticks.map((v, i) => (
            <g key={v}>
              <line x1={L} x2={width - R} y1={y(v)} y2={y(v)} />
              <text className="tc-ylab" x={L - 6} y={y(v) + 4} textAnchor="end">
                {tickText[i]}
              </text>
            </g>
          ))}
        </g>
        {shades.map((s) => (
          <rect
            key={`${s.from}-${s.to}`}
            className="tc-shade"
            x={x(Math.max(from, s.from))}
            width={Math.max(4, x(Math.min(to, s.to)) - x(Math.max(from, s.from)))}
            y={T}
            height={ih}
          />
        ))}
        {band && <path className="tc-band" d={bandPath(band, x, y, gapS)} />}
        {stacks?.map((s) => {
          let acc = 0;
          return (
            <g key={s.t}>
              {s.parts.map((p, i) => {
                const h = (Math.min(p, top) / top) * ih;
                const yy = T + ih - (Math.min(acc + p, top) / top) * ih;
                acc += p;
                return (
                  <rect
                    key={i}
                    className={`tc-bar-${stackTones[i % stackTones.length]}`}
                    x={x(s.t)}
                    width={bw}
                    y={yy}
                    height={Math.max(0, h)}
                  />
                );
              })}
            </g>
          );
        })}
        {baseline && baseline.value <= top && (
          <g>
            <line
              className="tc-base"
              x1={L}
              x2={width - R}
              y1={y(baseline.value)}
              y2={y(baseline.value)}
            />
            <text className="tc-baselab" x={L + 6} y={y(baseline.value) - 5} textAnchor="start">
              {baseline.label}
            </text>
          </g>
        )}
        {lines.map((l) => (
          <path
            key={l.key}
            className={`tc-line tc-line-${l.tone}`}
            d={linePath(l.points, x, y, gapS)}
          />
        ))}
        {lane && (
          <g>
            <rect className="tc-lane" x={L} y={laneY} width={iw} height={LANE_H} rx="3" />
            {lane.points
              .filter((p) => p.v > 0)
              .map((p) => {
                const h = Math.max(3, Math.min(1, p.v / lane.max) * (LANE_H - 2));
                return (
                  <rect
                    key={p.t}
                    className="tc-lanebar"
                    x={x(p.t)}
                    width={Math.max(2, (lane.spanS / span) * iw - 0.5)}
                    y={laneY + LANE_H - h}
                    height={h}
                    rx="1"
                  />
                );
              })}
            <text className="tc-ylab" x={L - 6} y={laneY + LANE_H - 3} textAnchor="end">
              {lane.label}
            </text>
          </g>
        )}
        {cur != null && (
          <g>
            <line className="tc-cross" x1={cx} x2={cx} y1={T} y2={lane ? laneY + LANE_H : T + ih} />
            {lines.map((l) => {
              const p = l.points.find((q) => q.t === cur);
              return p && p.v != null ? (
                <circle
                  key={l.key}
                  className={`tc-pt tc-pt-${l.tone}`}
                  cx={cx}
                  cy={y(p.v)}
                  r="4.5"
                />
              ) : null;
            })}
          </g>
        )}
        <text className="tc-ylab" x={L} y={H - 4}>
          {xStart}
        </text>
        {showMid && (
          <text className="tc-ylab" x={L + iw / 2} y={H - 4} textAnchor="middle">
            {xMid}
          </text>
        )}
        <text className="tc-ylab" x={width - R} y={H - 4} textAnchor="end">
          {xEnd}
        </text>
      </svg>
      {info && (
        <div
          id={tipId}
          ref={tipRef}
          className={`tc-tip${flip ? " tc-flip" : ""}`}
          aria-hidden="true"
        >
          <b>{info.title}</b>
          {info.rows.map((r) => (
            <div key={r.label}>
              <span>{r.label}</span>
              <span>{r.value}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
