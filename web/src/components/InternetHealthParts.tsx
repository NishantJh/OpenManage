import { type ReactNode, useId } from "react";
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

export function Kpis({
  s,
  simple,
  outages,
}: {
  s: Summary;
  simple: boolean;
  outages: { seconds: number }[];
}) {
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
    label: simple ? "Up time" : "Availability",
    value: up == null ? "-" : pctText(up, simple ? 1 : 2),
    unit: up == null ? "" : "%",
    grade: up == null ? null : gradeUptime(up),
    foot: outages.length
      ? simple
        ? `${outages.length} drop${outages.length === 1 ? "" : "s"}, ${durationText(down)} in total`
        : `${outages.length} outage${outages.length === 1 ? "" : "s"} · ${durationText(down)} down`
      : simple
        ? "No drops"
        : "No outages",
  });
  const ms = s.median_ms;
  tiles.push({
    label: simple ? "Delay" : "Latency (median)",
    value: ms == null ? "-" : String(Math.round(ms)),
    unit: ms == null ? "" : "ms",
    grade: ms == null ? null : gradeLatency(ms, s.baseline_ms),
    foot: simple
      ? s.baseline_ms == null
        ? "Lower is better"
        : `Normal for you: ${Math.round(s.baseline_ms)} ms`
      : [
          s.p95_ms == null ? "" : `p95 ${Math.round(s.p95_ms)} ms`,
          s.baseline_ms == null ? "" : `baseline ${Math.round(s.baseline_ms)} ms`,
        ]
          .filter(Boolean)
          .join(" · ") || "Lower is better",
  });
  const j = s.jitter_ms;
  const jg = j == null ? null : gradeJitter(j);
  tiles.push({
    label: simple ? "Steadiness" : "Jitter",
    value: j == null ? "-" : j.toFixed(j < 10 ? 1 : 0),
    unit: j == null ? "" : "ms",
    grade: jg,
    word: simple ? (jg === "good" ? "Steady" : jg === "fair" ? "Bumpy" : "Jumpy") : undefined,
    foot: simple ? "How much delay jumps. Under 10 ms is good" : "Good < 10 · Poor > 30 ms",
  });
  const l = s.loss_pct;
  tiles.push({
    label: simple ? "Lost data" : "Packet loss",
    value: l == null ? "-" : l.toFixed(l < 10 ? 1 : 0),
    unit: l == null ? "" : "%",
    grade: l == null ? null : gradeLoss(l),
    foot: simple ? "Under 1% is good" : "Good < 1% · Poor > 5%",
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

export function GoodFor({
  s,
  down,
  isDown,
  simple,
}: {
  s: Summary;
  down: number | null;
  isDown: boolean;
  simple: boolean;
}) {
  const labId = useId();
  if (s.median_ms == null) return null;
  const rows = goodFor(
    { ms: s.median_ms, jitter: s.jitter_ms ?? 0, loss: s.loss_pct ?? 0, downMbps: down },
    isDown,
  );
  return (
    <div className="ih-uses">
      <span className="ih-uses-lab" id={labId}>
        {simple ? "Good for" : "Use-case rating"}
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
  simple,
  axis,
}: {
  cells: Cell[];
  from: number;
  cellS: number;
  simple: boolean;
  axis: [string, string, string];
}) {
  const count = (c: Cell) => cells.filter((x) => x === c).length;
  const per = cellS >= 3600 ? `${cellS / 3600} h` : `${cellS / 60} min`;
  return (
    <>
      <div className="ih-h">
        <h3>{simple ? "Was the Internet up?" : "Availability"}</h3>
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
  simple,
  rangeLabel,
  at,
}: {
  events: HealthEvent[];
  simple: boolean;
  rangeLabel: string;
  at: (t: number) => string;
}) {
  const shown = events.slice(0, 6);
  return (
    <div className="ih-box">
      <h3>
        {simple ? "What happened" : "Events"}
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
      {events.length > shown.length && (
        <p className="muted">+{events.length - shown.length} earlier. Choose a shorter range.</p>
      )}
    </div>
  );
}

const mbps = (v: number) => (v < 10 ? v.toFixed(1) : String(Math.round(v)));

export function SpeedBox({
  tests,
  simple,
  at,
}: {
  tests: SpeedPoint[];
  simple: boolean;
  at: (t: number) => string;
}) {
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
        <h3>{simple ? "Last speed test" : "Speed tests"}</h3>
        <p className="muted">
          No speed test yet. This card never starts one. Run a test under Speed &amp; smart queue to
          see it here.
        </p>
        {link}
      </div>
    );
  const max = Math.max(1, ...tests.flatMap((t) => [t.down_mbps, t.up_mbps]));
  const letter = { good: "A", fair: "B", poor: "C" }[last.grade];
  return (
    <div className="ih-box">
      <h3>
        {simple ? "Last speed test" : "Speed tests"}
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
          <span className="ih-lab">{simple ? "Lag when busy" : "Loaded latency"}</span>
          <div className="ih-v">
            +{Math.round(last.extraMs)}
            <small>ms</small>
          </div>
          <StatusPill tone={gradeTone(last.grade)}>
            {simple ? GRADE_WORD[last.grade] : `Grade ${letter}`}
          </StatusPill>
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
