import { Globe2 } from "lucide-react";
import type { UsageFlowCountry } from "../types";
import { bytesText } from "./ui/format";
import { Button, StatusPill } from "./ui";
import { WORLD_DOTS } from "./ui/worldMap";

const MAP_W = 360;
const MAP_H = 180;

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function markerRadius(connections: number, maxConnections: number): number {
  const ratio = maxConnections > 0 ? Math.max(0, connections) / maxConnections : 0;
  return 1.8 + Math.sqrt(ratio) * 3.2;
}

export type ConnectionMapProps = {
  countries: UsageFlowCountry[];
  accounting: boolean;
  source?: string;
  blocked?: string[];
  selected?: string;
  onSelect?: (code: string) => void;
};

// Live destination map. The dots are a generated Natural Earth land outline; the markers
// are the countries in the current live view. Nothing is stored and the map does not poll.
export default function ConnectionMap({
  countries,
  accounting,
  source,
  blocked = [],
  selected,
  onSelect,
}: ConnectionMapProps) {
  const maxConnections = Math.max(1, ...countries.map((c) => c.connections));
  const ariaLabel =
    countries.length === 0
      ? "World map with no public IPv4 destinations in the current live view"
      : `World map with ${countries.length} ${countries.length === 1 ? "country" : "countries"} highlighted: ${countries
          .map((c) => c.name)
          .join(", ")}`;

  return (
    <section className="conn-map" aria-labelledby="conn-map-title">
      <div className="conn-map-head">
        <div>
          <h3 id="conn-map-title" className="conn-map-title">
            <Globe2 size={15} aria-hidden="true" /> Where connections go
          </h3>
          <p className="conn-map-note muted">
            Top destinations in this live view. IPv4 only; IPv6 and private addresses are not
            placed.
          </p>
        </div>
      </div>

      <div className="conn-map-body">
        <div className="conn-map-canvas">
          <svg
            className="conn-map-svg"
            viewBox={`0 0 ${MAP_W} ${MAP_H}`}
            role="img"
            aria-label={ariaLabel}
          >
            <rect className="conn-map-bg" x="0" y="0" width={MAP_W} height={MAP_H} rx="8" />
            <g className="conn-map-dots" aria-hidden="true">
              {WORLD_DOTS.map(([x, y], i) => (
                <circle key={i} cx={x} cy={y} r={0.85} />
              ))}
            </g>
            {countries.map((c) => {
              const x = clamp(c.lon + 180, 2, MAP_W - 2);
              const y = clamp(90 - c.lat, 2, MAP_H - 2);
              const r = markerRadius(c.connections, maxConnections);
              const isBlocked = blocked.includes(c.code);
              return (
                <g
                  key={c.code}
                  className={`conn-map-marker${selected === c.code ? " is-selected" : ""}${isBlocked ? " is-blocked" : ""}`}
                >
                  <title>
                    {c.name}: {c.connections} {c.connections === 1 ? "connection" : "connections"}
                  </title>
                  <circle className="conn-map-marker-ring" cx={x} cy={y} r={r + 1.8} />
                  <circle className="conn-map-marker-dot" cx={x} cy={y} r={r} />
                </g>
              );
            })}
          </svg>
        </div>

        {countries.length === 0 ? (
          <p className="conn-map-empty muted">
            No public IPv4 destinations in this view. IPv6 and private addresses are not placed on
            the map.
          </p>
        ) : (
          <div className="conn-map-list" role="list">
            {countries.map((c) => {
              const isBlocked = blocked.includes(c.code);
              const content = (
                <>
                  <span className="conn-map-row-name">
                    <b>{c.name}</b>
                    <code>{c.code}</code>
                    {isBlocked && (
                      <StatusPill tone="warn" dot={false}>
                        Blocked
                      </StatusPill>
                    )}
                  </span>
                  <span className="conn-map-row-stats">
                    <span className="num">
                      {c.connections} {c.connections === 1 ? "connection" : "connections"}
                    </span>
                    {accounting && (
                      <span className="num">Down {bytesText(Math.max(0, c.down_bytes))}</span>
                    )}
                    {accounting && (
                      <span className="num">Up {bytesText(Math.max(0, c.up_bytes))}</span>
                    )}
                  </span>
                  {c.devices && c.devices.length > 0 && (
                    <span className="conn-map-row-devices muted">{c.devices.join(", ")}</span>
                  )}
                </>
              );
              return onSelect ? (
                <div key={c.code} role="listitem">
                  <Button
                    variant="tile"
                    className={`conn-map-row${selected === c.code ? " is-selected" : ""}`}
                    ariaPressed={selected === c.code}
                    onClick={() => onSelect(c.code)}
                  >
                    {content}
                  </Button>
                </div>
              ) : (
                <div
                  key={c.code}
                  role="listitem"
                  className={`conn-map-row${selected === c.code ? " is-selected" : ""}`}
                >
                  {content}
                </div>
              );
            })}
          </div>
        )}
      </div>

      <p className="conn-map-attribution muted">
        IP Geolocation by{" "}
        <a href="https://db-ip.com" target="_blank" rel="noreferrer">
          DB-IP
        </a>
        {source ? ` · ${source}` : ""}
      </p>
    </section>
  );
}
