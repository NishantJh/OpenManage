import { LongJobProgress } from "./LongJob";
import { Button, Callout, Checkbox, shortDate, shortTime, StatusPill } from "./ui";
import { startPoll } from "../useApi";
import { Fragment, useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { useRoamingExcludedChange } from "./roamingExclude";
import type { LearnedReport, RoamingRun } from "../types";

// Learned roaming settings (R8). Advice only: shows how much data has been collected, then a
// suggestion to use the roaming profile, and after a profile was applied a before/after
// comparison. The apply button here runs the same preview/backup/rollback workflow.
export default function LearnedRoaming() {
  const [r, setR] = useState<LearnedReport | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true),
    [updated, setUpdated] = useState("");
  const [pending, setPending] = useState<{ ssid: string; id: number } | null>(null),
    [run, setRun] = useState<RoamingRun | null>(null),
    [ack, setAck] = useState(false),
    [busy, setBusy] = useState("");
  async function load() {
    setLoading(true);
    setError("");
    try {
      setR(
        await apiJSON<LearnedReport>(
          "/api/wifi/roaming-learned",
          "GET",
          undefined,
          "Could not load learned roaming settings",
        ),
      );
      setUpdated(shortTime(new Date().toISOString()));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load learned roaming settings");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  useRoamingExcludedChange(() => {
    setRun(null);
    void load();
  });
  useEffect(() => {
    if (!pending) return;
    return startPoll(() => {
      void apiJSON<RoamingRun[]>(
        "/api/wifi/roaming-profile/runs",
        "GET",
        undefined,
        "Could not read the roaming preview",
      )
        .then((runs) => {
          const found = runs.find((x) => x.id === pending.id);
          if (!found || ["previewing", "preparing", "applying"].includes(found.status)) return;
          setPending(null);
          setRun(found);
          if (found.status === "failed")
            setError(found.detail || "The roaming change did not work");
          if (found.status === "applied" || found.status === "partial") void load();
        })
        .catch(() => {
          /* the next poll retries */
        });
    }, 3000);
  }, [pending]);
  async function previewSuggestion(ssid: string) {
    setBusy(ssid);
    setError("");
    setRun(null);
    setAck(false);
    try {
      const started = await apiJSON<RoamingRun>(
        "/api/wifi/roaming-profile/preview",
        "POST",
        { ssid },
        "Could not preview the roaming profile",
      );
      setPending({ ssid, id: started.id });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the roaming profile");
    } finally {
      setBusy("");
    }
  }
  async function applyRun() {
    if (!run) return;
    setBusy("apply");
    setError("");
    try {
      const applying = await apiJSON<RoamingRun>(
        "/api/wifi/roaming-profile/" + run.id + "/apply",
        "POST",
        { acknowledge_reconnect: true },
        "Could not apply the roaming profile",
      );
      setRun(applying);
      setPending({ ssid: applying.ssid, id: applying.id });
      setAck(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the roaming profile");
    } finally {
      setBusy("");
    }
  }
  const p = r?.progress;
  const ready = run?.entries.filter((e) => e.status === "ready") ?? [];
  return (
    <div className="table-card wifi-advisor">
      <div className="table-meta">
        <span>
          Learned from the last 30 days of signal and roaming history. Suggestions only until you
          apply one.
        </span>
        <span className="advisor-meta-tools">
          {updated && <small className="muted">Updated {updated}</small>}
          <Button
            busy={loading}
            variant="secondary"
            size="sm"
            onClick={() => load()}
            disabled={loading}
          >
            <RefreshCw size={14} className={loading ? "spin" : ""} />{" "}
            {loading ? "Refreshing…" : "Refresh"}
          </Button>
        </span>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {p && !p.ready && (
        <Callout tone="info" icon={<Info size={14} />}>
          Collecting data. Needs {p.need_days} days of history ({p.days} so far), {p.need_roams}{" "}
          roams ({p.roams} so far) and {p.need_clients} devices that roamed ({p.clients} so far).
          Turn on device tracking in the monitoring settings.
        </Callout>
      )}
      {r?.notes.map((n) => (
        <Callout tone="info" key={n} icon={<Info size={14} />}>
          {n}
        </Callout>
      ))}
      {((r?.suggestions?.length ?? 0) > 0 || (r?.comparisons?.length ?? 0) > 0) && (
        <div className="roaming-cards-grid">
          {r?.suggestions.map((s) => (
            <Fragment key={s.ssid}>
              <article className="roaming-card roaming-card-info">
                <div className="roaming-head">
                  <b>{s.title}</b>
                  <StatusPill tone="mute" dot={false}>
                    {s.ssid}
                  </StatusPill>
                </div>
                <p>{s.detail}</p>
                <small className="muted">
                  Suggested: {s.setting}. Access points: {s.access_points.join(", ")}. Applying uses
                  the roaming profile: preview each access point, one confirmation, a backup and
                  undo.
                </small>
                {s.evidence.length > 0 && (
                  <div className="roaming-metrics">
                    {s.evidence.map((f, idx) => (
                      <span className="roaming-metric" key={`${f.label}-${idx}`}>
                        <span className="roaming-metric-label">{f.label}</span>
                        <b>
                          {f.value}
                          {f.unit ? ` ${f.unit}` : ""}
                        </b>
                      </span>
                    ))}
                  </div>
                )}
                <div className="roaming-card-foot">
                  <Button
                    busy={busy === s.ssid || pending?.ssid === s.ssid}
                    variant="primary"
                    size="sm"
                    onClick={() => previewSuggestion(s.ssid)}
                    disabled={!!busy || !!pending}
                  >
                    {busy === s.ssid || pending?.ssid === s.ssid
                      ? "Reading access points…"
                      : "Apply to all access points"}
                  </Button>
                </div>
              </article>
              {run && run.ssid === s.ssid && (
                <article className="roaming-card">
                  <div className="roaming-head">
                    <b>{run.ssid}</b>
                    <small className="muted">
                      {ready.length} access point{ready.length === 1 ? "" : "s"} will change
                      {run.entries.some((e) => e.status === "skipped") ? " · some are skipped" : ""}
                    </small>
                  </div>
                  {run.warnings.map((w) => (
                    <Callout tone="warn" key={w} icon={<AlertTriangle size={14} />}>
                      {w}
                    </Callout>
                  ))}
                  <ul className="roaming-change-list">
                    {run.entries.map((e) => (
                      <li key={e.device_id}>
                        <b>{e.device_name}:</b>{" "}
                        {e.status === "ready"
                          ? "will change"
                          : e.status === "unchanged"
                            ? "already set"
                            : e.reason || e.status}
                      </li>
                    ))}
                  </ul>
                  {run.status === "applying" ? (
                    <>
                      <Callout tone="info" icon={<RefreshCw size={14} className="spin" />}>
                        Applying one access point at a time.
                      </Callout>
                      <LongJobProgress kind="roaming_apply" active liveOnly />
                    </>
                  ) : run.status === "applied" ? (
                    <Callout tone="ok">Applied. {run.detail}</Callout>
                  ) : run.status === "partial" || run.status === "failed" ? (
                    <Callout tone="error">{run.detail || "The change did not finish."}</Callout>
                  ) : run.status === "previewed" && ready.length > 0 ? (
                    <div className="ui-stack">
                      <Checkbox
                        checked={ack}
                        onChange={setAck}
                        label="I understand each access point's Wi-Fi restarts briefly and devices reconnect."
                      />
                      <div className="tools">
                        <Button
                          busy={busy === "apply"}
                          variant="primary"
                          onClick={() => applyRun()}
                          disabled={!ack || busy === "apply"}
                        >
                          {busy === "apply" ? "Applying…" : "Apply roaming profile"}
                        </Button>
                        <Button
                          variant="secondary"
                          onClick={() => setRun(null)}
                          disabled={busy === "apply"}
                        >
                          Cancel
                        </Button>
                      </div>
                    </div>
                  ) : (
                    <Callout tone="info" icon={<Info size={14} />}>
                      Nothing to apply for this network.
                    </Callout>
                  )}
                </article>
              )}
            </Fragment>
          ))}
          {r?.comparisons.map((c) => (
            <article className="roaming-card" key={c.run_id}>
              <div className="roaming-head">
                <b>
                  {c.ssid}: roaming profile applied {shortDate(c.applied_at)}
                </b>
                <StatusPill
                  tone={c.status === "better" ? "ok" : c.status === "worse" ? "warn" : "mute"}
                >
                  {c.status === "waiting"
                    ? "Collecting"
                    : c.status === "better"
                      ? "Better"
                      : c.status === "worse"
                        ? "Worse"
                        : "About the same"}
                </StatusPill>
              </div>
              <p>{c.detail}</p>
              <div className="roaming-metrics">
                <span className="roaming-metric">
                  <span className="roaming-metric-label">Before ({c.before.days}d)</span>
                  <b>{c.before.trouble_per_day}/day</b>
                </span>
                <span className="roaming-metric">
                  <span className="roaming-metric-label">After ({c.after_days}d)</span>
                  <b>{c.after.trouble_per_day}/day</b>
                </span>
              </div>
              <small className="muted">
                Before: {c.before.bounces} back-and-forth roams, {c.before.sticky_hours}{" "}
                client-hours on a weak AP. After: {c.after.bounces} and {c.after.sticky_hours}.
                Covers all networks, not only {c.ssid}.
              </small>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
