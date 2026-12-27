import { useState } from "react";
import { apiJSON } from "../api";
import { can } from "../permissions";
import { Activity } from "lucide-react";
import { navigate } from "../nav";
import { Button, Card, StatusPill, clockTime, Callout, FeatureOff } from "./ui";
import {
  type InternetHealth,
  cardVerdict,
  internetVerdict,
  mergePublic,
  pctText,
} from "./internetHealth";

// Compact Home view of the same Internet health history shown on Health & logs > Checks.
// Home loads the history once and shares it with the hero, so both say the same.
// It reads the store only and never starts a test or changes a setting.
export default function HomeInternetHealthCard({
  data,
  loading,
  error,
  onChanged,
}: {
  data: InternetHealth | null | undefined;
  loading: boolean;
  error?: string | null;
  onChanged: () => unknown;
}) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const admin = can("put_internet_health");
  async function turnOn() {
    setBusy(true);
    setFailed("");
    try {
      await apiJSON("/api/internet-health", "PUT", { enabled: true }, "Could not turn it on");
      await onChanged();
    } catch (e) {
      setFailed(e instanceof Error ? e.message : "Could not turn it on");
    } finally {
      setBusy(false);
    }
  }
  const range = "24h";
  const to = Math.floor(Date.now() / 1000);
  const from = to - 86400;
  const series = data?.series ?? [];
  const outages = data?.outages ?? [];
  const summary = data?.summary;
  const state = internetVerdict(series);
  const verdict = cardVerdict({
    state,
    outages,
    summary,
    range,
    at: (t) => clockTime(t * 1000),
  });
  const rawPoints = mergePublic(series).filter((p) => p.t >= from && p.t <= to);
  const maxBars = 48;
  const points: { t: number; ms: number | null; loss: number }[] = [];
  if (rawPoints.length > 0) {
    const step = rawPoints.length / Math.min(maxBars, rawPoints.length);
    const count = Math.min(maxBars, rawPoints.length);
    for (let i = 0; i < count; i++) {
      const slice = rawPoints.slice(
        Math.floor(i * step),
        Math.max(Math.floor((i + 1) * step), Math.floor(i * step) + 1),
      );
      const msValues = slice.flatMap((p) => (p.ms == null ? [] : [p.ms]));
      points.push({
        t: slice[0].t,
        ms: msValues.length ? msValues.reduce((a, b) => a + b, 0) / msValues.length : null,
        loss: Math.max(...slice.map((p) => p.loss)),
      });
    }
  }
  const maxMs = Math.max(1, ...points.map((p) => p.ms ?? 0));
  const tone =
    verdict.tone === "ok"
      ? "ok"
      : verdict.tone === "warn"
        ? "warn"
        : verdict.tone === "bad"
          ? "bad"
          : "mute";
  const word =
    verdict.tone === "ok"
      ? "Good"
      : verdict.tone === "warn"
        ? "Check"
        : verdict.tone === "bad"
          ? "Down"
          : "No data";
  const hasData = Boolean(data?.device && data.enabled && points.length > 0);
  const uptime = summary?.uptime_pct;
  const median = summary?.median_ms;

  return (
    <Card
      className="home-health-card"
      icon={<Activity size={16} aria-hidden="true" />}
      tone="cyan"
      title="Internet health"
      subtitle="Delay and packet loss over the last 24 hours"
      action={<StatusPill tone={tone}>{word}</StatusPill>}
    >
      {error && <p className="muted">{error}</p>}
      {loading && !data && <p className="muted">Loading.</p>}
      {data && !data.device && (
        <p className="muted">
          Add a router to see how your Internet line behaves over time.{" "}
          <Button variant="link" onClick={() => navigate("/internet")}>
            Open Internet
          </Button>
        </p>
      )}
      {data?.device && !data.enabled && (
        <FeatureOff
          title="Internet health history is off"
          does="Records delay, lost data and outages of your Internet line. The router sends 12 tiny pings a minute (about 1 KB)."
          needs={admin ? undefined : "Ask an administrator to turn it on."}
          turnOn={admin && { busy, onClick: () => void turnOn() }}
        >
          {failed && <Callout tone="error">{failed}</Callout>}
        </FeatureOff>
      )}
      {data?.device && data.enabled && !hasData && (
        <p className="muted">
          No readings yet. The first one arrives within a minute of the router being online.
        </p>
      )}
      {hasData && (
        <>
          <div className="home-health-bars" aria-hidden="true">
            {points.map((p) => {
              const down = outages.some((o) => p.t >= o.start && p.t <= o.end + 60);
              const some = !down && p.loss > 0;
              const height =
                p.ms == null ? 18 : Math.max(18, Math.min(100, 100 - (p.ms / maxMs) * 70));
              const level = Math.max(1, Math.min(10, Math.round(height / 10)));
              return (
                <i key={p.t} className={`${down ? "down" : some ? "some" : "up"} h${level}`} />
              );
            })}
          </div>
          <div className="home-health-legend">
            <span>
              <b className="up" /> Good
            </span>
            <span>
              <b className="some" /> Slow
            </span>
            <span>
              <b className="down" /> Down
            </span>
            <span>
              <b className="none" /> No data
            </span>
          </div>
          <div className="home-health-stats">
            <div>
              <b>{uptime == null ? "-" : pctText(uptime, 1) + "%"}</b>
              <small>Uptime</small>
            </div>
            <div>
              <b>{median == null ? "-" : Math.round(median) + " ms"}</b>
              <small>Median delay</small>
            </div>
            <div>
              <b>{outages.length}</b>
              <small>{outages.length === 1 ? "Outage" : "Outages"}</small>
            </div>
          </div>
          <div className="home-health-foot">
            <span className="muted">
              {data?.device?.name ?? ""}
              {summary?.last_at ? " · last check " + clockTime(summary.last_at * 1000) : ""}
            </span>
            <Button variant="link" onClick={() => navigate("/health?tab=checks")}>
              Open Health &amp; logs
            </Button>
          </div>
        </>
      )}
    </Card>
  );
}
