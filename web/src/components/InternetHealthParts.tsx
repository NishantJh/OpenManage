import { type ReactNode, useId, useState } from "react";
import { ArrowRight, Gamepad2, Gauge, Globe, RefreshCw, Tv, Video, WifiOff } from "lucide-react";
import { navigate } from "../nav";
import { Button, KpiTile, StatusPill, shortTime } from "./ui";
import {
  type Cell,
  type Grade,
  type HealthEvent,
  type Rating,
  type SpeedPoint,
  type Summary,
  type UseCase,
  type Wan,
  type CardVerdict,
  durationText,
  goodFor,
  gradeJitter,
  gradeLatency,
  gradeLoss,
  gradeTone,
  gradeUptime,
  lastSpeed,
  pctText,
} from "./internetHealth";

// Presentation parts of the Internet health card. Props in, no calls out.

/** Sets a CSS variable on a node; keeps sizes out of inline style objects. */
export const cssVar = (name: string, value: string | number) => (el: HTMLElement | null) =>
  el?.style.setProperty(name, String(value));

const GRADE_WORD: Record<Grade, string> = { good: "Good", fair: "Fair", poor: "Poor" };

export function Verdict({ v, lastAt }: { v: CardVerdict; lastAt: string }) {
  return (
    <div className={`ih-verdict ih-${v.tone}`} role="status">
      <i className="ih-dot" aria-hidden="true" />
      <div className="ih-verdict-text">
        <b>{v.title}</b>
        {v.detail && <span>{v.detail}</span>}
      </div>
      {lastAt && <span className="ih-when muted">{lastAt}</span>}
    </div>
  );
}

export function Kpis({ s, outages }: { s: Summary; outages: { seconds: number }[] }) {
  const down = outages.reduce((a, o) => a + o.seconds, 0);
  const tiles: {
    label: string;
    value: string;
    unit: string;
    grade: Grade | null;
    word?: string;
    foot: string;
  }[] = [];
  const up = s.uptime_pct;
  tiles.push({
    label: "Up time",
    value: up == null ? "-" : pctText(up, 1),
    unit: up == null ? "" : "%",
    grade: up == null ? null : gradeUptime(up),
    foot: outages.length
      ? `${outages.length} drop${outages.length === 1 ? "" : "s"}, ${durationText(down)} in total`
      : "No drops",
  });
  const ms = s.median_ms;
  tiles.push({
    label: "Delay",
    value: ms == null ? "-" : String(Math.round(ms)),
    unit: ms == null ? "" : "ms",
    grade: ms == null ? null : gradeLatency(ms, s.baseline_ms),
    foot:
      s.baseline_ms == null ? "Lower is better" : `Normal for you: ${Math.round(s.baseline_ms)} ms`,
  });
  const j = s.jitter_ms;
  const jg = j == null ? null : gradeJitter(j);
  tiles.push({
    label: "Steadiness",
    value: j == null ? "-" : j.toFixed(j < 10 ? 1 : 0),
    unit: j == null ? "" : "ms",
    grade: jg,
    word: jg === "good" ? "Steady" : jg === "fair" ? "Bumpy" : "Jumpy",
    foot: "How much delay jumps. Under 10 ms is good",
  });
  const l = s.loss_pct;
  tiles.push({
    label: "Lost data",
    value: l == null ? "-" : l.toFixed(l < 10 ? 1 : 0),
    unit: l == null ? "" : "%",
    grade: l == null ? null : gradeLoss(l),
    foot: "Under 1% is good",
  });
  return (
    <div className="ih-kpis">
      {tiles.map((t) => (
        <KpiTile
          key={t.label}
          compact
          label={t.label}
          badge={
            t.grade && (
              <StatusPill tone={gradeTone(t.grade)}>{t.word ?? GRADE_WORD[t.grade]}</StatusPill>
            )
          }
          value={
            <>
              {t.value}
              {t.unit && <small>{t.unit}</small>}
            </>
          }
          footer={<span>{t.foot}</span>}
        />
      ))}
    </div>
  );
}

const USE: Record<UseCase, { label: string; icon: ReactNode }> = {
  video: { label: "Video calls", icon: <Video size={16} aria-hidden="true" /> },
  games: { label: "Online games", icon: <Gamepad2 size={16} aria-hidden="true" /> },
  streaming: { label: "4K streaming", icon: <Tv size={16} aria-hidden="true" /> },
  browsing: { label: "Browsing", icon: <Globe size={16} aria-hidden="true" /> },
};
const RATING_WORD: Record<Rating, string> = {
  great: "Great",
  good: "Good",
  fair: "Fair",
  poor: "Poor",
};

export function GoodFor({ s, down, isDown }: { s: Summary; down: number | null; isDown: boolean }) {
  const labId = useId();
  if (s.median_ms == null) return null;
  const rows = goodFor(
    { ms: s.median_ms, jitter: s.jitter_ms ?? 0, loss: s.loss_pct ?? 0, downMbps: down },
    isDown,
  );
  return (
    <div className="ih-uses">
      <span className="ih-uses-lab" id={labId}>
        {"Good for"}
      </span>
      <ul className="ih-uses-list" aria-labelledby={labId}>
        {rows.map((r) => (
          <li key={r.use} className="ih-use">
            {USE[r.use].icon}
            {USE[r.use].label}
            <em className={`ih-g-${r.rating}`}>{RATING_WORD[r.rating]}</em>
          </li>
        ))}
      </ul>
    </div>
  );
}

const PROTO: Record<string, string> = { pppoe: "PPPoE", dhcp: "DHCP", static: "Static IP" };

export function Facts({ wan }: { wan: Wan }) {
  const f: [string, string][] = [];
  if (wan.proto) f.push(["Connection", PROTO[wan.proto] ?? wan.proto]);
  if (wan.addr)
    f.push(["Public IP", wan.private ? `${wan.addr} (${privateWanNote(wan.addr)})` : wan.addr]);
  // The record is read every 15 min; add the time since it was read so "Up for" stays current.
  if (wan.uptime_s)
    f.push([
      "Up for",
      durationText(
        wan.uptime_s + (wan.checked_at ? Math.max(0, Date.now() / 1000 - wan.checked_at) : 0),
      ),
    ]);
  f.push(["IP changes", `${wan.ip_changes_7d} in 7 days`]);
  if (wan.gateway)
    f.push([
      "Gateway",
      wan.gateway_ms == null ? wan.gateway : `${wan.gateway} · ${wan.gateway_ms.toFixed(1)} ms`,
    ]);
  if (wan.dns_ms != null) f.push(["DNS", `${wan.dns_ms} ms`]);
  if (f.length < 2) return null;
  return (
    <dl className="ih-facts">
      {f.map(([a, b]) => (
        <div key={a}>
          <dt>{a}</dt>
          <dd>{b}</dd>
        </div>
      ))}
    </dl>
  );
}

/** The same figures as the tiles under their technical names, for Fine-tune. */
export function TechFacts({ s }: { s: Summary }) {
  const rows: [string, number | null, number, string][] = [
    ["Availability", s.uptime_pct, 2, "%"],
    ["Latency (median)", s.median_ms, 0, " ms"],
    ["Latency (p95)", s.p95_ms, 0, " ms"],
    ["Baseline", s.baseline_ms, 0, " ms"],
    ["Jitter", s.jitter_ms, 1, " ms"],
    ["Packet loss", s.loss_pct, 1, "%"],
  ];
  return (
    <dl className="ih-facts">
      {rows.map(([name, v, digits, unit]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{v == null ? "-" : v.toFixed(digits) + unit}</dd>
        </div>
      ))}
    </dl>
  );
}

const CELL_WORD: Record<Cell, string> = {
  up: "up",
  some: "some data lost",
  down: "down",
  none: "no reading",
};

export function Strip({
  cells,
  from,
  cellS,
  axis,
}: {
  cells: Cell[];
  from: number;
  cellS: number;
  axis: [string, string, string];
}) {
  const count = (c: Cell) => cells.filter((x) => x === c).length;
  const per = cellS >= 3600 ? `${cellS / 3600} h` : `${cellS / 60} min`;
  return (
    <>
      <div className="ih-h">
        <h3>{"Was the Internet up?"}</h3>
        <span className="muted">Each bar {per}</span>
      </div>
      <div
        className="ih-strip"
        ref={cssVar("--n", cells.length)}
        role="img"
        aria-label={`Availability, bars of ${per}: ${count("up")} up, ${count("some")} with some data lost, ${count("down")} down, ${count("none")} with no reading`}
      >
        {cells.map((c, i) => (
          <i
            key={i}
            className={`ih-c-${c}`}
            title={`${shortTime((from + i * cellS) * 1000)}: ${CELL_WORD[c]}`}
          />
        ))}
      </div>
      <div className="ih-axis muted" aria-hidden="true">
        <span>{axis[0]}</span>
        <span>{axis[1]}</span>
        <span>{axis[2]}</span>
      </div>
      <ul className="ih-key muted">
        <li>
          <i className="ih-c-up" />
          Up
        </li>
        <li>
          <i className="ih-c-some" />
          Some data lost
        </li>
        <li>
          <i className="ih-c-down" />
          Down
        </li>
        <li>
          <i className="ih-c-none" />
          No reading
        </li>
      </ul>
    </>
  );
}

const EV_ICON = {
  outage: <WifiOff size={14} aria-hidden="true" />,
  slow: <Gauge size={14} aria-hidden="true" />,
  ip: <RefreshCw size={14} aria-hidden="true" />,
};

export function Events({
  events,
  rangeLabel,
  at,
}: {
  events: HealthEvent[];
  rangeLabel: string;
  at: (t: number) => string;
}) {
  const [all, setAll] = useState(false);
  const shown = all ? events : events.slice(0, 6);
  return (
    <div className="ih-box">
      <h3>
        {"What happened"}
        <span className="muted">{rangeLabel}</span>
      </h3>
      {events.length === 0 ? (
        <p className="muted">Nothing to report. No drops, slow periods or address changes.</p>
      ) : (
        <ul className="ih-ev">
          {shown.map((e) => (
            <li key={`${e.kind}-${e.t}`}>
              <span
                className={`ih-ev-ic ih-ev-${e.kind === "outage" ? "bad" : e.kind === "slow" ? "warn" : "info"}`}
              >
                {EV_ICON[e.kind]}
              </span>
              <div>
                <b>{e.title}</b>
                <span>{e.detail}</span>
              </div>
              <span className="ih-ev-t">{at(e.t)}</span>
            </li>
          ))}
        </ul>
      )}
      {events.length > 6 && (
        <Button variant="link" ariaExpanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show ${events.length - 6} earlier`}
        </Button>
      )}
    </div>
  );
}

const mbps = (v: number) => (v < 10 ? v.toFixed(1) : String(Math.round(v)));

export function SpeedBox({ tests, at }: { tests: SpeedPoint[]; at: (t: number) => string }) {
  const last = lastSpeed(tests);
  const link = (
    <Button
      variant="link"
      icon={<ArrowRight size={14} aria-hidden="true" />}
      onClick={() => navigate("/internet?tab=sqm")}
    >
      {last ? "Run a speed test in Speed & smart queue" : "Open Speed & smart queue"}
    </Button>
  );
  if (!last)
    return (
      <div className="ih-box">
        <h3>{"Last speed test"}</h3>
        <p className="muted">
          No speed test yet. This card never starts one. Run a test under Speed &amp; smart queue to
          see it here.
        </p>
        {link}
      </div>
    );
  const max = Math.max(1, ...tests.flatMap((t) => [t.down_mbps, t.up_mbps]));
  return (
    <div className="ih-box">
      <h3>
        {"Last speed test"}
        <span className="muted">{at(last.t)}</span>
      </h3>
      <div className="ih-speed">
        <div>
          <span className="ih-lab">Download</span>
          <div className="ih-v">
            {mbps(last.down)}
            <small>Mbit/s</small>
          </div>
        </div>
        <div>
          <span className="ih-lab">Upload</span>
          <div className="ih-v">
            {mbps(last.up)}
            <small>Mbit/s</small>
          </div>
        </div>
        <div>
          <span className="ih-lab">{"Lag when busy"}</span>
          <div className="ih-v">
            +{Math.round(last.extraMs)}
            <small>ms</small>
          </div>
          <StatusPill tone={gradeTone(last.grade)}>{GRADE_WORD[last.grade]}</StatusPill>
        </div>
      </div>
      <div
        className="ih-bars"
        role="img"
        aria-label={`Last ${tests.length} speed tests, download and upload`}
      >
        {tests.map((t) => (
          <span
            key={t.t}
            title={`${at(t.t)}: down ${mbps(t.down_mbps)}, up ${mbps(t.up_mbps)} Mbit/s`}
          >
            <i
              className="ih-bar-down"
              ref={cssVar("--h", `${Math.round((t.down_mbps / max) * 100)}%`)}
            />
            <i
              className="ih-bar-up"
              ref={cssVar("--h", `${Math.round((t.up_mbps / max) * 100)}%`)}
            />
          </span>
        ))}
      </div>
      <ul className="ih-key muted">
        <li>
          <i className="ih-sw-down" />
          Download
        </li>
        <li>
          <i className="ih-sw-up" />
          Upload
        </li>
        <li>Last {tests.length} tests · same every time = good</li>
      </ul>
      {link}
    </div>
  );
}

/** 100.64.0.0/10 is carrier-grade NAT; any other private WAN address is another router in front (double NAT). */
export function privateWanNote(addr: string): string {
  const [a, b] = addr.split(".").map(Number);
  return a === 100 && b >= 64 && b <= 127 ? "shared, CGNAT" : "double NAT, behind another router";
}
