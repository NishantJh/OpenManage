import { Button, Callout, Checkbox, Disclosure, Select, shortTime } from "./ui";
import { startPoll } from "../useApi";
import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Info, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { RoamingEntry, RoamingReport, RoamingRun } from "../types";
import { roamingOutcome } from "../outcomes";

const optionName: Record<string, string> = {
  ieee80211r: "Fast roaming (802.11r)",
  mobility_domain: "Mobility domain",
  ft_over_ds: "Fast roaming over DS",
  ft_psk_generate_local: "Local fast-roaming keys",
  ieee80211k: "Neighbour reports (802.11k)",
  bss_transition: "Network steering (802.11v)",
  reassociation_deadline: "Reassociation deadline",
};
const bandLabel: Record<string, string> = { "2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz" };
const statusText: Record<string, string> = {
  ready: "Will change",
  unchanged: "Already set",
  skipped: "Skipped",
  applied: "Done",
  failed: "Failed",
  rolled_back: "Rolled back",
  not_attempted: "Not changed",
  previewed: "Previewed",
  previewing: "Reading access points…",
  preparing: "Reading access points…",
  unreadable: "Could not be read",
  applying: "Applying…",
  partial: "Stopped part way",
  expired: "Expired",
  nothing_to_do: "Nothing to change",
};
const kb = (n: number) => (n >= 1024 ? (n / 1024).toFixed(1) + " MB" : n + " KB");
const val = (v: string | null) => (v === null ? "(not set)" : v);
// Dismissed run notes persist across reloads; a note is keyed by run id + text so it never
// reappears for that run.
const DISMISS_KEY = "om_roaming_dismissed";
function loadDismissed(): Set<string> {
  try {
    return new Set(JSON.parse(localStorage.getItem(DISMISS_KEY) || "[]"));
  } catch {
    return new Set();
  }
}

function upgradeNote(e: RoamingEntry, historical = false) {
  const u = e.package_upgrade;
  if (!u) return null;
  // A basic-package entry already has the same limitation (and the suggested package) in its
  // warning above; do not repeat it as a second notice.
  if ((e.warnings ?? []).some((w) => w.includes("full Wi-Fi package"))) return null;
  const steering = u.unlocks.includes("bss_transition");
  return (
    <Callout tone="info" icon={<Info size={14} />}>
      {historical ? "At the time of this run, this access point needed" : "Needs"}{" "}
      {steering ? "its full Wi-Fi software for smoother roaming" : "newer Wi-Fi software"}.
      OpenManage installs it when the access point is added or updated, if there is room.{" "}
      <span title={"Installed: " + u.from + ". Suggested: " + u.to + "."} />
    </Callout>
  );
}

function entryTone(e: RoamingEntry) {
  if (e.status === "applied") return (e.warnings?.length ?? 0) > 0 ? "degraded" : "online";
  if (e.status === "unchanged") return "online";
  if (e.status === "failed" || e.status === "rolled_back" || e.status === "unreadable")
    return "offline";
  return "degraded";
}

function EntryCard({ e, historical = false }: { e: RoamingEntry; historical?: boolean }) {
  const label =
    e.status === "applied" && (e.warnings?.length ?? 0) > 0
      ? "Done with notes"
      : (statusText[e.status] ?? e.status);
  return (
    <div className="roaming-network">
      <div className="roaming-head">
        <b>{e.device_name}</b>
        <span className={"status " + entryTone(e)}>
          <i />
          {label}
        </span>
        <small>
          {historical && "At the time: "}
          {e.package ? (
            <>
              Wi-Fi package: {e.package} ({e.variant})
            </>
          ) : (
            <>Wi-Fi package: unknown</>
          )}
          {e.space && (
            <>
              {" "}
              · free flash {kb(e.space.flash_free_kb)} · free /tmp {kb(e.space.tmp_free_kb)}
            </>
          )}
        </small>
      </div>
      {e.reason && (
        <Callout tone="info" icon={<Info size={14} />}>
          {e.reason}
        </Callout>
      )}
      {e.warnings?.map((w) => (
        <Callout tone="info" key={w} icon={<AlertTriangle size={14} />}>
          {historical && w.includes("full Wi-Fi package") ? "At the time of this run: " : ""}
          {w}
        </Callout>
      ))}
      {upgradeNote(e, historical)}
      {e.sections.map((s) => (
        <div key={s.section}>
          <small>
            <b>{s.band ? (bandLabel[s.band] ?? s.band) : s.section}</b> ({s.section})
          </small>
          <ul>
            {s.changes.map((c) => (
              <li key={c.option}>
                {optionName[c.option] ?? c.option}:{" "}
                <span className="config-value">{val(c.before)}</span> →{" "}
                <span className="config-value">{c.after === null ? "removed" : c.after}</span>
                {c.option === "ft_over_ds" && (
                  <small className="field-help">
                    Off uses the over-the-air fast-transition method, which is more widely
                    compatible.
                  </small>
                )}
              </li>
            ))}
          </ul>
        </div>
      ))}
      {e.detail && <small>{e.detail}</small>}
    </div>
  );
}

// Admin-only: apply the Wi-Fi roaming helpers to every access point that carries one network,
// one access point at a time, with a backup and a one-click undo.
export default function RoamingProfile({ onChanged }: { onChanged?: () => void }) {
  const [ssids, setSsids] = useState<string[]>([]),
    [ssid, setSsid] = useState(""),
    [preview, setPreview] = useState<RoamingRun | null>(null),
    [runs, setRuns] = useState<RoamingRun[]>([]);
  const [previewId, setPreviewId] = useState<number | null>(null);
  const [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [undoing, setUndoing] = useState<number | null>(null),
    [undoAck, setUndoAck] = useState(false);
  const [dismissed, setDismissed] = useState<Set<string>>(() => loadDismissed());
  function dismiss(key: string) {
    const next = new Set(dismissed);
    next.add(key);
    setDismissed(next);
    try {
      localStorage.setItem(DISMISS_KEY, JSON.stringify([...next]));
    } catch {
      /* storage may be unavailable */
    }
  }
  const loadRuns = useCallback(async () => {
    try {
      setRuns(
        await apiJSON<RoamingRun[]>(
          "/api/wifi/roaming-profile/runs",
          "GET",
          undefined,
          "Could not load the roaming profile history",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the roaming profile history");
    }
  }, []);
  useEffect(() => {
    void loadRuns();
    apiJSON<RoamingReport>("/api/wifi/roaming-check", "GET", undefined, "Could not list networks")
      .then((r) => {
        const names = r.networks.filter((n) => !n.excluded).map((n) => n.ssid);
        setSsids(names);
        setSsid((s) => s || names[0] || "");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Could not list networks"));
  }, [loadRuns]);
  const running = runs.find((r) => r.status === "applying" || r.status === "preparing");
  const reading = runs.some((r) => r.status === "previewing" || r.status === "preparing");
  useEffect(() => {
    if (!running && !reading && previewId === null) return;
    return startPoll(() => void loadRuns(), 3000);
  }, [running?.id, reading, previewId, loadRuns]);
  useEffect(() => {
    if (previewId === null) return;
    const r = runs.find((x) => x.id === previewId);
    if (!r || r.status === "previewing") return;
    setPreviewId(null);
    if (r.status === "failed") setError(r.detail || "Could not preview the roaming profile");
    else setPreview(r);
  }, [runs, previewId]);
  const wasRunning = running?.id;
  useEffect(() => {
    if (wasRunning === undefined) onChanged?.();
  }, [wasRunning]); // eslint-disable-line react-hooks/exhaustive-deps

  async function doPreview() {
    setBusy(true);
    setError("");
    setPreview(null);
    setAck(false);
    try {
      const r = await apiJSON<RoamingRun>(
        "/api/wifi/roaming-profile/preview",
        "POST",
        { ssid },
        "Could not preview the roaming profile",
      );
      setPreviewId(r.id);
      await loadRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the roaming profile");
    } finally {
      setBusy(false);
    }
  }
  async function doApply() {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON<RoamingRun>(
        `/api/wifi/roaming-profile/${preview.id}/apply`,
        "POST",
        { acknowledge_reconnect: ack },
        "Could not apply the roaming profile",
      );
      setPreview(null);
      setAck(false);
      await loadRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the roaming profile");
    } finally {
      setBusy(false);
    }
  }
  async function doUndo(id: number) {
    setBusy(true);
    setError("");
    try {
      await apiJSON<RoamingRun>(
        `/api/wifi/roaming-profile/${id}/undo`,
        "POST",
        { acknowledge_reconnect: undoAck },
        "Could not undo the roaming profile",
      );
      setUndoing(null);
      setUndoAck(false);
      await loadRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the roaming profile");
    } finally {
      setBusy(false);
    }
  }
  const blocked = !!preview && preview.entries.some((e) => e.status === "unreadable");
  const canApply =
    !!preview &&
    preview.id > 0 &&
    preview.status === "previewed" &&
    !blocked &&
    preview.entries.some((e) => e.status === "ready");
  const outcome = roamingOutcome(
    preview?.ssid ?? ssid,
    preview?.entries.filter((e) => e.status === "ready").length ?? 0,
  );
  return (
    <div className="table-card wifi-roaming">
      <div className="table-meta">
        <span>
          Turns on fast roaming (802.11r), neighbour reports (802.11k) and, where the access point
          supports it, network steering (802.11v) for one network on every access point that offers
          it.
        </span>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      <div className="roaming-network">
        <div className="tools">
          <Select
            label="Network"
            value={ssid}
            onChange={(v) => {
              setSsid(v);
              setPreview(null);
            }}
            disabled={busy || !!running}
            options={
              ssids.length === 0
                ? [{ value: "", label: "No networks found" }]
                : ssids.map((s) => ({ value: s, label: s }))
            }
          />
          <Button
            variant="secondary"
            onClick={() => void doPreview()}
            disabled={busy || !ssid || !!running || previewId !== null}
          >
            {previewId !== null ? "Reading access points…" : "Preview roaming profile"}
          </Button>
        </div>
        <small>
          The network list comes from saved snapshots. Preview reads each access point live and
          changes nothing. Access points are changed one at a time, each with an automatic 60 second
          rollback if it stops responding.
        </small>
      </div>
      {preview && (
        <div className="roaming-network">
          <div className="roaming-head">
            <b>{preview.ssid}</b>
            <small>Mobility domain {preview.mobility_domain}</small>
          </div>
          {preview.warnings.map((w) => (
            <Callout tone="info" key={w} icon={<AlertTriangle size={14} />}>
              {w}
            </Callout>
          ))}
          {preview.entries.map((e) => (
            <EntryCard key={e.device_id} e={e} />
          ))}
          {canApply ? (
            <>
              <Checkbox checked={ack} onChange={setAck} label={outcome.notice} />
              <Disclosure title="Technical details">{outcome.technical}</Disclosure>
              <div className="tools">
                <Button variant="primary" onClick={() => void doApply()} disabled={!ack || busy}>
                  Apply roaming profile
                </Button>
              </div>
            </>
          ) : (
            <Callout tone="info" icon={<Info size={14} />}>
              {blocked
                ? "Some access points could not be read. Fix their connection and preview again; applying is blocked until then."
                : "Nothing to apply."}
            </Callout>
          )}
        </div>
      )}
      {runs.length > 0 && (
        <div className="roaming-network">
          <b>History</b>
          {runs
            .filter(
              (r) => !["previewed", "expired", "previewing", "nothing_to_do"].includes(r.status),
            )
            .map((r) => {
              const notes = r.entries.some((e) => (e.warnings?.length ?? 0) > 0);
              const runLabel =
                r.status === "applied" && notes
                  ? "Done with notes"
                  : (statusText[r.status] ?? r.status);
              const runTone =
                r.status === "applied"
                  ? notes
                    ? "degraded"
                    : "online"
                  : r.status === "applying"
                    ? "degraded"
                    : "offline";
              return (
                <div className="roaming-network" key={r.id}>
                  <div className="roaming-head">
                    <b>
                      {r.kind === "undo" ? "Undo" : "Apply"} · {r.ssid}
                    </b>
                    <span className={"status " + runTone}>
                      <i />
                      {runLabel}
                    </span>
                    <small>{shortTime(r.finished_at ?? r.started_at ?? r.created_at)}</small>
                  </div>
                  {r.detail && <small>{r.detail}</small>}
                  {r.warnings
                    .filter((w) => !dismissed.has(r.id + ":" + w))
                    .map((w) => (
                      <Callout tone="info" key={w} icon={<Info size={14} />}>
                        {w}
                        <Button
                          variant="secondary"
                          size="sm"
                          onClick={() => dismiss(r.id + ":" + w)}
                          ariaLabel="Dismiss note"
                        >
                          Dismiss
                        </Button>
                      </Callout>
                    ))}
                  <details open={r.status === "applying"}>
                    <summary>Access points</summary>
                    {r.entries.map((e) => (
                      <EntryCard key={e.device_id} e={e} historical />
                    ))}
                  </details>
                  {r.kind === "apply" && r.can_undo && undoing !== r.id && (
                    <div className="tools">
                      <Button
                        variant="secondary"
                        onClick={() => {
                          setUndoing(r.id);
                          setUndoAck(false);
                        }}
                        disabled={busy || !!running}
                        icon={<Undo2 size={14} />}
                      >
                        Undo roaming profile
                      </Button>
                    </div>
                  )}
                  {r.kind === "apply" && undoing === r.id && (
                    <Callout tone="info">
                      <div>
                        This puts every option the profile changed back to its original value
                        (options that were not set are removed), one access point at a time.
                      </div>
                      <Checkbox checked={undoAck} onChange={setUndoAck} label={outcome.notice} />
                      <div className="tools">
                        <Button
                          variant="primary"
                          onClick={() => void doUndo(r.id)}
                          disabled={!undoAck || busy}
                        >
                          Undo now
                        </Button>
                        <Button
                          variant="secondary"
                          onClick={() => setUndoing(null)}
                          disabled={busy}
                        >
                          Cancel
                        </Button>
                      </div>
                    </Callout>
                  )}
                  {r.kind === "apply" && !r.can_undo && r.undo_blocked_reason && (
                    <small>{r.undo_blocked_reason}</small>
                  )}
                </div>
              );
            })}
        </div>
      )}
    </div>
  );
}
