import { Button } from "../ui";
import type { FloorPlacement, FloorRoom, ReachView } from "../../types";
import { roomGroups, unionOutlinePath } from "../floorplan/geometry";
import { buildReachZones, reachPolygon } from "./reach";
import type { RectBox } from "./reach";

const FADE_COPIES = 3;

// The reach layer (UX10d, M3): thin low-contrast travelling arcs underneath three distinct,
// non-overlapping iso-band zones (Strong green, Good amber, Weak red-orange with diagonal hatch)
// clipped to the union of rooms and the outer weak boundary.
export default function ReachLayer({
  view,
  placements,
  rooms,
  firstFloor = "",
  P,
  animate,
  bounds,
}: {
  view: ReachView;
  placements: FloorPlacement[];
  rooms: FloorRoom[];
  firstFloor?: string;
  P: (n: number) => number;
  animate: boolean;
  bounds: RectBox;
}) {
  const zones = buildReachZones(view, placements, bounds);
  const hatchGap = Math.max(0.05, P(9));
  const rx = P(6);
  const groups = roomGroups(rooms, firstFloor);
  return (
    <g className="fp-reach-layer" pointerEvents="none" clipPath="url(#fp-reach-bounds)">
      <defs>
        <clipPath id="fp-reach-bounds">
          <rect x={bounds.x} y={bounds.y} width={bounds.w} height={bounds.h} />
        </clipPath>
        {/* A mask, not a clipPath: Chromium XORs overlapping even-odd clip shapes, which blanked
            every room that also sat inside the weak contour. */}
        <mask
          id="fp-reach-mask"
          maskUnits="userSpaceOnUse"
          x={bounds.x}
          y={bounds.y}
          width={bounds.w}
          height={bounds.h}
        >
          {zones.weakClipPath && <path d={zones.weakClipPath} fill="white" fillRule="evenodd" />}
          {groups.map((g) =>
            g.parts.length === 1 ? (
              <rect
                key={g.key}
                x={g.primary.x}
                y={g.primary.y}
                width={g.primary.w}
                height={g.primary.h}
                rx={rx}
                fill="white"
              />
            ) : (
              <path key={g.key} d={unionOutlinePath(g.parts)} fill="white" fillRule="evenodd" />
            ),
          )}
        </mask>
        <pattern
          id="fp-reach-weak-hatch"
          width={hatchGap}
          height={hatchGap}
          patternUnits="userSpaceOnUse"
          patternTransform="rotate(45)"
        >
          <line x1={0} y1={0} x2={0} y2={hatchGap} className="fp-reach-hatch-line" />
        </pattern>
      </defs>
      {/* Thin low-contrast arcs sit underneath the zones so direction stays legible without noise. */}
      {view.aps.map((ap) => {
        const at = placements.find((p) => p.device_id === ap.device_id);
        if (!at) return null;
        const weak = reachPolygon(ap.rays.weak),
          usable = reachPolygon(ap.rays.usable);
        return (
          <g key={ap.device_id} transform={`translate(${at.x} ${at.y})`}>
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
      {(zones.strongPath || zones.usablePath || zones.weakPath) && (
        <g mask="url(#fp-reach-mask)">
          {zones.weakPath && (
            <>
              <path
                d={zones.weakPath}
                className="fp-reach-zone fp-reach-zone-weak"
                fillRule="evenodd"
              />
              <path
                d={zones.weakPath}
                className="fp-reach-zone-hatch"
                fill="url(#fp-reach-weak-hatch)"
                fillRule="evenodd"
              />
            </>
          )}
          {zones.usablePath && (
            <path
              d={zones.usablePath}
              className="fp-reach-zone fp-reach-zone-usable"
              fillRule="evenodd"
            />
          )}
          {zones.strongPath && (
            <path
              d={zones.strongPath}
              className="fp-reach-zone fp-reach-zone-strong"
              fillRule="evenodd"
            />
          )}
        </g>
      )}
    </g>
  );
}

// Band legend in plain words; dBm cutoffs live in hover tooltips only.
export function ReachLegend({
  view,
  onSetWalls,
  fitNote = "",
}: {
  view: ReachView;
  onSetWalls: () => void;
  fitNote?: string;
}) {
  const bands = [
    {
      key: "strong",
      label: "Strong",
      meaning: "great for video and games",
      tip: `About ${Math.round(view.floors.strong)} dBm or better`,
    },
    {
      key: "usable",
      label: "Good",
      meaning: "fine for browsing and calls",
      tip: `About ${Math.round(view.floors.usable)} dBm or better`,
    },
    {
      key: "weak",
      label: "Weak",
      meaning: "may drop or be slow",
      tip: `About ${Math.round(view.floors.weak)} dBm or worse`,
    },
  ] as const;
  return (
    <div className="fp-reach-legend" aria-label="Wi-Fi reach legend">
      <small className="fp-reach-band">Wi-Fi reach · {view.band} GHz</small>
      <div className="fp-reach-bands">
        {bands.map((b) => (
          <span key={b.key} title={b.tip}>
            <i className={"fp-reach-swatch fp-reach-swatch-" + b.key} aria-hidden="true" />
            <b>{b.label}:</b>
            <small>{b.meaning}</small>
          </span>
        ))}
      </div>
      <p className="fp-reach-note">
        Estimate from your walls and doors, not a measurement.{fitNote && " " + fitNote} Click a
        door to open or close it.{" "}
        <Button variant="link" onClick={onSetWalls}>
          Set wall types
        </Button>
      </p>
    </div>
  );
}
