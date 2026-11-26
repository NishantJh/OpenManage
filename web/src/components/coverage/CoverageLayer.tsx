import type { CoverageRoom, CoverageView, FloorRoom } from "../../types";
import { roomGroups, unionOutlinePath } from "../floorplan/geometry";

const verdictText: Record<CoverageRoom["verdict"], string> = {
  good: "Good",
  fair: "Fair",
  weak: "Weak",
  none: "None",
  unknown: "Unknown",
  uncalibrated: "Not calibrated",
};

export function CoverageLegend({ view }: { view: CoverageView }) {
  return (
    <>
      <div className="fp-coverage-legend" aria-label="Coverage legend">
        {(["good", "fair", "weak", "none", "unknown"] as const).map((verdict) => (
          <span key={verdict}>
            <i className={"fp-cov-dot fp-cov-" + verdict} />
            {verdictText[verdict]}
          </span>
        ))}
        <span className="muted">
          {view.source} · click a room for the numbers, double-click to zoom
        </span>
      </div>
      {view.hints.length > 0 && (
        <ul className="fp-coverage-hints" aria-label="Coverage suggestions">
          {view.hints.map((hint) => (
            <li key={hint.code + (hint.room_id ?? "") + (hint.device_id ?? "")}>{hint.text}</li>
          ))}
        </ul>
      )}
    </>
  );
}

export default function CoverageLayer({
  rooms,
  firstFloor = "",
  view,
  P,
  selected,
  onPick,
  onZoom,
}: {
  rooms: FloorRoom[];
  firstFloor?: string;
  view: CoverageView;
  P: (n: number) => number;
  selected?: string;
  onPick: (room: CoverageRoom) => void;
  onZoom: (id: string) => void;
}) {
  const byID = new Map(view.rooms.map((room) => [room.id, room]));
  const groups = roomGroups(rooms, firstFloor);
  return (
    <g className="fp-coverage-layer">
      {groups.map((g) => {
        const room = g.primary;
        const coverage =
          byID.get(room.id) ?? g.parts.map((p) => byID.get(p.id)).find((c) => c !== undefined);
        if (!coverage) return null;
        const label = verdictText[coverage.verdict];
        return (
          <g
            key={g.key}
            role="button"
            tabIndex={0}
            aria-label={`${g.name}: ${label} coverage`}
            className={selected === coverage.id ? "sel" : undefined}
            onClick={() => onPick(coverage)}
            onDoubleClick={() => onZoom(coverage.id)}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                onPick(coverage);
              }
            }}
          >
            <title>
              {g.name}: {label}
              {coverage.samples ? ` · ${coverage.samples} samples` : ""}
            </title>
            {g.parts.length === 1 ? (
              <rect
                x={room.x}
                y={room.y}
                width={room.w}
                height={room.h}
                rx={P(6)}
                className={"fp-cov fp-cov-" + coverage.verdict}
              />
            ) : (
              <path
                d={unionOutlinePath(g.parts)}
                fillRule="evenodd"
                className={"fp-cov fp-cov-" + coverage.verdict}
              />
            )}
            <text
              x={room.x + room.w - P(10)}
              y={room.y + room.h - P(10)}
              textAnchor="end"
              fontSize={P(10)}
              className={"fp-cov-word fp-cov-word-" + coverage.verdict}
            >
              {label}
            </text>
          </g>
        );
      })}
    </g>
  );
}
