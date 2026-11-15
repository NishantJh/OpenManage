import { toMetres } from "./units";
import type { Unit } from "./units";

// A round length drawn in the bottom-left corner of what is on screen, so it stays in view when zoomed.
export default function ScaleBar({
  x,
  y,
  P,
  len,
  unit,
}: {
  x: number;
  y: number;
  P: (n: number) => number;
  len: number;
  unit: Unit;
}) {
  return (
    <g className="fp-scale" pointerEvents="none" aria-label={"Scale: " + len + " " + unit}>
      <path d={`M${x + P(12)} ${y - P(16)}v${P(6)}h${toMetres(len, unit)}v${-P(6)}`} />
      <text x={x + P(12)} y={y - P(20)} style={{ fontSize: P(10) }}>
        {len} {unit}
      </text>
    </g>
  );
}
