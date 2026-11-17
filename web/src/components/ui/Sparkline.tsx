import { useId } from "react";
import { signalBars, sparkPath } from "./chart";

// A tiny trend line. Decorative unless `label` is given.
export function Sparkline({
  values,
  width = 96,
  height = 28,
  tone = "accent",
  label,
}: {
  values: number[];
  width?: number;
  height?: number;
  tone?: "accent" | "ok" | "warn" | "bad";
  label?: string;
}) {
  const id = useId(),
    d = sparkPath(values, width, height);
  return (
    <svg
      className={`ui-spark ui-spark-${tone}`}
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      <title id={id}>{label ?? ""}</title>
      {d ? (
        <path d={d} fill="none" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
      ) : null}
    </svg>
  );
}

// Four bars; lit by Wi-Fi signal (dBm). Always carries a text label for readers.
export function SignalBars({ dbm }: { dbm: number | null | undefined }) {
  const n = Math.max(0, Math.min(4, signalBars(dbm)));
  return (
    <span
      className="ui-signal"
      role="img"
      aria-label={dbm == null ? "Signal unknown" : `Signal ${n} of 4 bars (${dbm} dBm)`}
    >
      {[1, 2, 3, 4].map((i) => (
        <i key={i} className={i <= n ? "on" : ""} />
      ))}
    </span>
  );
}
