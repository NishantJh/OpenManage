import { Button } from "../ui";
import type { FloorPlacement, ReachView } from "../../types";
import { heatID, heatStops, reachPolygon } from "./reach";

const FADE_COPIES = 3;

// The reach layer (UX10d): nested heat polygons for the three bands, dashed arc lines, and three
// staggered copies per online access point that scale outward and fade. Colours come from the
// `.fp` tokens, the dash pattern and legend words carry the band meaning, not colour alone.
export default function ReachLayer({
  view,
  placements,
  online,
  animate,
  clip,
}: {
  view: ReachView;
  placements: FloorPlacement[];
  online: (id: string) => boolean;
  animate: boolean;
  clip: { w: number; h: number };
}) {
  const bands = ["weak", "usable", "strong"] as const;
  return (
    <g className="fp-reach-layer" pointerEvents="none" clipPath="url(#fp-reach-clip)">
      <defs>
        <filter id="fp-reach-soft" x="-20%" y="-20%" width="140%" height="140%">
          <feGaussianBlur stdDeviation="0.4" />
        </filter>
        <clipPath id="fp-reach-clip">
          <rect x={-1} y={-1} width={clip.w + 2} height={clip.h + 2} />
        </clipPath>
        {view.aps.map((ap) =>
          bands.map((band) => (
            <radialGradient
              key={heatID(ap.device_id, band)}
              id={heatID(ap.device_id, band)}
              gradientUnits="userSpaceOnUse"
              cx={0}
              cy={0}
              r={Math.max(1, ...ap.rays[band])}
            >
              {heatStops(band).map((s) => (
                <stop
                  key={s.offset}
                  offset={s.offset}
                  stopColor={`var(--reach-${band})`}
                  stopOpacity={s.opacity}
                />
              ))}
            </radialGradient>
          )),
        )}
      </defs>
      {view.aps.map((ap) => {
        const at = placements.find((p) => p.device_id === ap.device_id);
        if (!at || !online(ap.device_id)) return null;
        const weak = reachPolygon(ap.rays.weak),
          usable = reachPolygon(ap.rays.usable),
          strong = reachPolygon(ap.rays.strong);
        return (
          <g key={ap.device_id} transform={`translate(${at.x} ${at.y})`}>
            <g filter="url(#fp-reach-soft)">
              <polygon
                points={weak}
                className="fp-reach-heat fp-reach-heat-weak"
                fill={`url(#${heatID(ap.device_id, "weak")})`}
              />
              <polygon
                points={usable}
                className="fp-reach-heat fp-reach-heat-usable"
                fill={`url(#${heatID(ap.device_id, "usable")})`}
              />
              <polygon
                points={strong}
                className="fp-reach-heat fp-reach-heat-strong"
                fill={`url(#${heatID(ap.device_id, "strong")})`}
              />
            </g>
            <polygon points={usable} className="fp-reach-arc fp-reach-arc-usable" />
            <polygon points={weak} className="fp-reach-arc fp-reach-arc-weak" />
            {animate &&
              Array.from({ length: FADE_COPIES }, (_, i) => (
                <g key={i} className={"fp-reach-pulse fp-reach-pulse-" + i}>
                  <polygon points={usable} className="fp-reach-arc fp-reach-arc-usable" />
                  <polygon points={weak} className="fp-reach-arc fp-reach-arc-weak" />
                </g>
              ))}
          </g>
        );
      })}
    </g>
  );
}

// Band legend in words plus the plain note. The per-access-point figures live in the side panel,
// where the device names already appear once.
export function ReachLegend({
  view,
  onSetWalls,
  floorNote = false,
}: {
  view: ReachView;
  onSetWalls: () => void;
  floorNote?: boolean;
}) {
  const bands = [
    { key: "strong", label: "Strong", detail: "about -60 dBm or better" },
    { key: "usable", label: "Good", detail: "about -67 dBm or better" },
    { key: "weak", label: "Weak", detail: "about -75 dBm or worse" },
  ] as const;
  return (
    <div className="fp-reach-legend" aria-label="Wi-Fi reach legend">
      <small className="fp-reach-band">Wi-Fi reach · {view.band} GHz</small>
      <div className="fp-reach-bands">
        {bands.map((b) => (
          <span key={b.key}>
            <i className={"fp-reach-swatch fp-reach-swatch-" + b.key} aria-hidden="true" />
            <b>{b.label}</b>
            <small>{b.detail}</small>
          </span>
        ))}
      </div>
      <p className="fp-reach-note">
        Estimated from wall types, not measured.{" "}
        <Button variant="link" onClick={onSetWalls}>
          Set wall types
        </Button>
      </p>
      {floorNote && (
        <p className="fp-reach-note">
          One floor at a time: walls above and below this one are not counted.
        </p>
      )}
    </div>
  );
}
