import { Button } from "../ui";
import type { FloorPlacement, ReachView } from "../../types";
import { fadeDelays, reachPolygon } from "./reach";

const LOOP_MS = 4000;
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
  const delays = fadeDelays(FADE_COPIES, LOOP_MS);
  return (
    <g className="fp-reach-layer" pointerEvents="none">
      <defs>
        <clipPath id="fp-reach-clip">
          <rect x={-1} y={-1} width={clip.w + 2} height={clip.h + 2} />
        </clipPath>
      </defs>
      {view.aps.map((ap) => {
        const at = placements.find((p) => p.device_id === ap.device_id);
        if (!at || !online(ap.device_id)) return null;
        const weak = reachPolygon(ap.rays.weak),
          usable = reachPolygon(ap.rays.usable),
          strong = reachPolygon(ap.rays.strong);
        return (
          <g
            key={ap.device_id}
            transform={`translate(${at.x} ${at.y})`}
            clipPath="url(#fp-reach-clip)"
          >
            <polygon points={weak} className="fp-reach-heat fp-reach-heat-weak" />
            <polygon points={usable} className="fp-reach-heat fp-reach-heat-usable" />
            <polygon points={strong} className="fp-reach-heat fp-reach-heat-strong" />
            <polygon points={usable} className="fp-reach-arc fp-reach-arc-usable" />
            <polygon points={weak} className="fp-reach-arc fp-reach-arc-weak" />
            {animate &&
              delays.map((delay, i) => (
                <g key={i} className="fp-reach-pulse" style={{ animationDelay: `${delay}ms` }}>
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
    { key: "usable", label: "Usable", detail: "-60 to -67 dBm" },
    { key: "weak", label: "Weak", detail: "-67 to -75 dBm" },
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
