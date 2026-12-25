import { useState } from "react";
import { Activity } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { Role } from "../types";
import { useApi } from "../useApi";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Segmented,
  shortTime,
  timeAgo,
  useMediaQuery,
  Loading,
} from "./ui";
import {
  type InternetHealth,
  buildEvents,
  cardVerdict,
  durationText,
  internetVerdict,
  lastSpeed,
  rangeWord,
  stripCellS,
  stripCells,
} from "./internetHealth";
import InternetHealthChart from "./InternetHealthChart";
import { Events, Facts, GoodFor, Kpis, SpeedBox, Strip, Verdict } from "./InternetHealthParts";

// Internet health (docs/dev/design/internet-health.md): delay, lost packets and jitter from the
// router's own minute pings, plus the speed tests that already exist. Read-only: every number
// comes from the store, and the card never starts a test.

type Range = "1h" | "24h" | "7d";
const RANGES: { value: Range; label: string }[] = [
  { value: "1h", label: "1 hour" },
  { value: "24h", label: "24 hours" },
  { value: "7d", label: "7 days" },
];
const SPAN_S: Record<Range, number> = { "1h": 3600, "24h": 86400, "7d": 604800 };

export default function InternetHealthCard({
  role,
  simple,
  deviceId,
  hasAccessPoints,
}: {
  role: Role;
  simple: boolean;
  deviceId?: string;
  /** True when devices exist but none is marked as the router. */
  hasAccessPoints?: boolean;
}) {
  const [range, setRange] = useState<Range>("24h");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");
  const phone = useMediaQuery("(max-width: 760px)");
  const q = `/api/internet-health?range=${range}${deviceId ? `&device=${encodeURIComponent(deviceId)}` : ""}`;
  const { data, loading, error, reload } = useApi<InternetHealth>(q, {
    pollMs: 60_000,
    fallback: "Could not load Internet health",
  });

  const to = Math.floor(Date.now() / 1000);
  const from = to - SPAN_S[range];
  const bucketS = data?.bucket_s ?? 300;
  const series = data?.series ?? [];
  const outages = data?.outages ?? [];
  const summary = data?.summary;
  const baseline = summary?.baseline_ms ?? null;
  const at = (t: number) => shortTime(t * 1000);
  const state = internetVerdict(series);
  const verdict = cardVerdict({ state, outages, summary, range, simple, at });
  const speedRecent = data?.speed_recent ?? [];
  const speed = lastSpeed(speedRecent);
  const cellS = stripCellS(SPAN_S[range], phone);
  const cells = stripCells(series, outages, from, to, cellS);
  const events = buildEvents({
    series,
    outages,
    baseline,
    bucketS,
    wan: data?.wan,
    from,
    to,
    simple,
    at,
  });
  const shortBy =
    summary != null && summary.measured_s > 0 && summary.measured_s < SPAN_S[range] * 0.9
      ? durationText(summary.measured_s)
      : "";
  const lastAt = summary?.last_at
    ? `Last check ${timeAgo(new Date(summary.last_at * 1000).toISOString())}`
    : "";
  const hasKpis =
    summary != null &&
    [summary.uptime_pct, summary.median_ms, summary.jitter_ms, summary.loss_pct].some(
      (v) => v != null,
    );

  async function toggle(on: boolean) {
    setSaving(true);
    setErr("");
    try {
      await apiJSON("/api/internet-health", "PUT", { enabled: on }, "Could not save the setting");
      await reload();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not save the setting");
    } finally {
      setSaving(false);
    }
  }

  const name = data?.device?.name;
  return (
    <Card
      icon={<Activity size={16} />}
      tone="cyan"
      title="Internet health"
      className="usage-section ih-card"
      subtitle={
        simple
          ? `How well your Internet line works${name ? `, checked every minute by ${name}` : ""}.`
          : name
            ? `Measured on ${name}: 12 pings a minute to gateway, 1.1.1.1 and 9.9.9.9.`
            : "Measured by the router: 12 pings a minute to gateway, 1.1.1.1 and 9.9.9.9."
      }
      action={<Segmented label="Time range" value={range} onChange={setRange} options={RANGES} />}
    >
      {error && <Callout tone="error">{error}</Callout>}
      {loading && !data && (
        <div className="muted">
          <Loading />
        </div>
      )}
      {data && !data.device && (
        <div className="muted">
          {hasAccessPoints ? (
            <>
              No router yet. If one of your devices is your router, mark it in Internet &gt; This is
              my router.{" "}
              <Button variant="ghost" onClick={() => navigate("/internet")}>
                Open Internet
              </Button>
            </>
          ) : (
            "Add a router to see how your Internet line behaves over time."
          )}
        </div>
      )}
      {data?.device && (
        <>
          {!data.enabled ? (
            <div className="muted">
              Internet health history is off. Turn it on below to start collecting.
            </div>
          ) : series.length === 0 ? (
            <div className="muted">
              No readings yet. The first one arrives within a minute of the router being online.
            </div>
          ) : (
            <>
              <Verdict v={verdict} lastAt={lastAt} />
              {shortBy && (
                <div className="muted ih-short">
                  Measured so far ({shortBy}). The {rangeWord(range).replace("the last ", "")} view
                  fills in as history grows.
                </div>
              )}
              {hasKpis && summary && <Kpis s={summary} simple={simple} outages={outages} />}
              {summary && (
                <GoodFor
                  s={summary}
                  simple={simple}
                  down={speed?.down ?? null}
                  isDown={verdict.tone === "bad"}
                />
              )}
              {!simple && data.wan && <Facts wan={data.wan} />}
              <Strip
                cells={cells}
                from={from}
                cellS={cellS}
                simple={simple}
                axis={[at(from), at(from + (to - from) / 2), "Now"]}
              />
              <div className="ih-h">
                <h3>
                  {simple ? "Delay" : "Latency"} <span className="muted">ms</span>
                </h3>
                <span className="muted">
                  {simple
                    ? "Lower is better. Point at the chart for details."
                    : `${Math.round(bucketS / 60)} min buckets · point or tap for values`}
                </span>
              </div>
              <InternetHealthChart
                series={series}
                outages={outages}
                baseline={baseline}
                bucketS={bucketS}
                from={from}
                to={to}
                range={range}
                simple={simple}
              />
              <ul className="ih-key muted">
                <li>
                  <i className="ih-sw-line" />
                  {simple ? "Delay (ms)" : "Internet median (1.1.1.1 + 9.9.9.9)"}
                </li>
                <li>
                  <i className="ih-sw-band" />
                  {simple ? "Usual range" : `Min–max per ${Math.round(bucketS / 60)} min`}
                </li>
                {!simple && series.some((s) => s.target === "gateway") && (
                  <li>
                    <i className="ih-sw-gw" />
                    Gateway (ISP access)
                  </li>
                )}
                <li>
                  <i className="ih-sw-loss" />
                  {simple ? "Lost data" : "Loss"}
                </li>
                <li>
                  <i className="ih-sw-out" />
                  {simple ? "Internet down" : "Outage"}
                </li>
              </ul>
            </>
          )}
          <div className="ih-two">
            {data.enabled && series.length > 0 && (
              <Events
                events={events}
                simple={simple}
                rangeLabel={`Last ${rangeWord(range).replace("the last ", "")}`}
                at={at}
              />
            )}
            <SpeedBox tests={speedRecent} simple={simple} at={at} />
          </div>
          {role === "admin" && (
            <div className="ih-setting">
              <Checkbox
                checked={data.enabled}
                disabled={saving}
                onChange={(v) => void toggle(v)}
                label="Measure every minute"
                help="Sends 12 tiny pings a minute (about 1 KB) from the router. No speed tests, no downloads. History is kept 7 days."
              />
              {err && <Callout tone="error">{err}</Callout>}
            </div>
          )}
        </>
      )}
    </Card>
  );
}
