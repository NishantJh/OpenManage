import type { WifiClient } from "../../types";

// Per-AP signals behind a dot (device names only, no MAC) and how the room was chosen.
export default function PlacementDetail({ c }: { c: WifiClient }) {
  const signals = c.signals ?? [],
    multi =
      c.placement_confidence !== undefined &&
      c.placement_confidence !== "associated-only" &&
      signals.length > 1,
    lo = -90,
    hi = -35,
    pct = (d: number) => Math.max(4, Math.min(100, Math.round(((d - lo) / (hi - lo)) * 100)));
  if (!multi && signals.length === 0) return null;
  const summary = multi
    ? "Placed by strongest signal across " + signals.length + " access points"
    : signals.length > 1
      ? "Placed in the room of the connected access point. Signals from " +
        signals.length +
        " access points are listed below."
      : "Only " +
        signals[0].device_name +
        " hears this device right now. Other access points must report it for better placement.";
  return (
    <details className="fp-placement">
      <summary>
        <span>{summary}</span>
      </summary>
      <ul aria-label="Signal at each access point">
        {signals.map((s) => (
          <li key={s.device_name}>
            <span title={s.device_name}>{s.device_name}</span>
            <span className={"bar" + (s.connected ? "" : " off")} title={s.smoothed_dbm + " dBm"}>
              <i style={{ width: pct(s.smoothed_dbm) + "%" }} />
            </span>
            <span>{s.smoothed_dbm} dBm</span>
          </li>
        ))}
      </ul>
    </details>
  );
}
