import { Button, Callout, Checkbox, shortDate, shortTime, StatusPill } from "./ui";
import { startPoll } from "../useApi";
import { Fragment, useEffect, useState } from "react";
import { AlertTriangle, Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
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
          if (!found || found.status === "previewing" || found.status === "preparing") return;
          setPending(null);
          setRun(found);
          if (found.status === "failed")
            setError(found.detail || "Could not preview the roaming profile");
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
      await apiJSON<RoamingRun>(
        "/api/wifi/roaming-profile/" + run.id + "/apply",
        "POST",
        { acknowledge_reconnect: true },
        "Could not apply the roaming profile",
      );
      setRun(null);
      setAck(false);
      await load();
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
        <span className="tools">
          <small className="muted">{updated ? "Updated " + updated : ""}</small>
          <Button variant="secondary" onClick={() => void load()} disabled={loading}>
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
      {r?.suggestions.map((s) => (
        // One suggestion row, and the run preview beside it as a sibling row: never a card
        // inside a card inside a card (audit P9).
        <Fragment key={s.ssid}>
          <div className="advisor-item">
            <div className="roaming-head">
              <b>{s.title}</b>
              <StatusPill tone="mute" dot={false}>
                {s.ssid}
              </StatusPill>
            </div>
            <p>{s.detail}</p>
            <small>
              Suggested: {s.setting}. Access points: {s.access_points.join(", ")}. Applying uses the
              roaming profile: preview each access point, one confirmation, a backup and undo.
            </small>
            <small>
              {s.evidence
                .map((f) => f.label + ": " + f.value + (f.unit ? " " + f.unit : ""))
                .join("  |  ")}
            </small>
            <div className="tools">
              <Button
                variant="secondary"
                onClick={() => void previewSuggestion(s.ssid)}
                disabled={!!busy || !!pending}
              >
                {busy === s.ssid || pending?.ssid === s.ssid
                  ? "Reading access points…"
                  : "Apply to all access points"}
              </Button>
            </div>
          </div>
          {run && run.ssid === s.ssid && (
            <div className="roaming-network">
              <div className="roaming-head">
                <b>{run.ssid}</b>
                <small>
                  {ready.length} access point{ready.length === 1 ? "" : "s"} will change
                  {run.entries.some((e) => e.status === "skipped") ? " · some are skipped" : ""}
                </small>
              </div>
              {run.warnings.map((w) => (
                <Callout tone="warn" key={w} icon={<AlertTriangle size={14} />}>
                  {w}
                </Callout>
              ))}
              <ul>
                {run.entries.map((e) => (
                  <li key={e.device_id}>
                    {e.device_name}:{" "}
                    {e.status === "ready"
                      ? "will change"
                      : e.status === "unchanged"
                        ? "already set"
                        : e.reason || e.status}
                  </li>
                ))}
              </ul>
              {run.status === "previewed" && ready.length > 0 ? (
                <>
                  <Checkbox
                    checked={ack}
                    onChange={setAck}
                    label="I understand each access point's Wi-Fi restarts briefly and devices reconnect."
                  />
                  <div className="tools">
                    <Button
                      variant="secondary"
                      onClick={() => void applyRun()}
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
                </>
              ) : (
                <Callout tone="info" icon={<Info size={14} />}>
                  Nothing to apply for this network.
                </Callout>
              )}
            </div>
          )}
        </Fragment>
      ))}
      {r?.comparisons.map((c) => (
        <div className="advisor-item" key={c.run_id}>
          <div className="roaming-head">
            <b>
              {c.ssid}: roaming profile applied {shortDate(c.applied_at)}
            </b>
            <span
              className={
                "status " +
                (c.status === "better" ? "online" : c.status === "worse" ? "degraded" : "")
              }
            >
              {c.status === "waiting"
                ? "Collecting"
                : c.status === "better"
                  ? "Better"
                  : c.status === "worse"
                    ? "Worse"
                    : "About the same"}
            </span>
          </div>
          <p>{c.detail}</p>
          <small>
            Before: {c.before.trouble_per_day}/day trouble over {c.before.days} days (
            {c.before.bounces} back-and-forth roams, {c.before.sticky_hours} client-hours on a weak
            access point). After: {c.after.trouble_per_day}/day over {c.after_days} days (
            {c.after.bounces} and {c.after.sticky_hours}). Covers all networks, not only {c.ssid}.
          </small>
        </div>
      ))}
    </div>
  );
}
