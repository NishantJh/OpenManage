import type { CoverageRoom, CoverageView, FloorRoom } from "../../types";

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
  view,
  P,
  selected,
  onPick,
  onZoom,
}: {
  rooms: FloorRoom[];
  view: CoverageView;
  P: (n: number) => number;
  selected?: string;
  onPick: (room: CoverageRoom) => void;
  onZoom: (id: string) => void;
}) {
  const byID = new Map(view.rooms.map((room) => [room.id, room]));
  return (
    <g className="fp-coverage-layer">
      {rooms.map((room) => {
        const coverage = byID.get(room.id);
        if (!coverage) return null;
        const label = verdictText[coverage.verdict];
        return (
          <g
            key={room.id}
            role="button"
            tabIndex={0}
            aria-label={`${room.name}: ${label} coverage`}
            className={selected === room.id ? "sel" : undefined}
            onClick={() => onPick(coverage)}
            onDoubleClick={() => onZoom(room.id)}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                onPick(coverage);
              }
            }}
          >
            <title>
              {room.name}: {label}
              {coverage.samples ? ` · ${coverage.samples} samples` : ""}
            </title>
            <rect
              x={room.x}
              y={room.y}
              width={room.w}
              height={room.h}
              rx={P(6)}
              className={"fp-cov fp-cov-" + coverage.verdict}
            />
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
