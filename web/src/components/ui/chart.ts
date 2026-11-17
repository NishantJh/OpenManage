// Pure helpers for Sparkline and SignalBars (docs/ui-redesign.md 3.4).

// Turns values into an SVG polyline path inside width x height. Empty or single-value input
// gives a flat line so the part never draws nothing.
export function sparkPath(values: number[], width: number, height: number, pad = 2): string {
  const v = values.filter((n) => Number.isFinite(n));
  if (v.length === 0) return "";
  if (v.length === 1) v.push(v[0]);
  const min = Math.min(...v),
    max = Math.max(...v),
    span = max - min || 1,
    step = (width - pad * 2) / (v.length - 1);
  return v
    .map((n, i) => {
      const x = pad + i * step,
        y = max === min ? height / 2 : pad + (height - pad * 2) * (1 - (n - min) / span);
      return `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`;
    })
    .join(" ");
}

// Wi-Fi signal in dBm to 0..4 bars. Unknown (null) is 0.
export function signalBars(dbm: number | null | undefined): 0 | 1 | 2 | 3 | 4 {
  if (dbm == null || !Number.isFinite(dbm)) return 0;
  if (dbm >= -55) return 4;
  if (dbm >= -65) return 3;
  if (dbm >= -75) return 2;
  if (dbm >= -85) return 1;
  return 0;
}
