import { useEffect, useState } from "react";
import { CheckCircle2, AlertTriangle, Info, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type {
  AppliedFix,
  ConfigChangeBatchRecord,
  PracticeFinding,
  PracticeReport,
} from "../types";
import { Button, Callout, Checkbox, RefreshButton, shortTime, useAutoClear } from "./ui";

function offlineSince(iso: string) {
  const t = new Date(iso),
    mins = Math.max(0, Math.round((Date.now() - t.getTime()) / 60000));
  const h = Math.floor(mins / 60),
    dur =
      mins < 1
        ? "under 1m"
        : h < 1
          ? mins + "m"
          : h < 24
            ? h + "h " + (mins % 60) + "m"
            : Math.floor(h / 24) + "d " + (h % 24) + "h";
  return shortTime(iso) + " · " + dur;
}

// Read-only best-practice checks from each device's latest saved snapshot. Changes nothing;
// a finding with a Fix button is corrected through the normal preview, rollback and confirm flow.
export default function BestPractice({ onChanged }: { onChanged?: () => void }) {
  const [report, setReport] = useState<PracticeReport | null>(null),
    [fixing, setFixing] = useState<PracticeFinding | null>(null),
    [ack, setAck] = useState(false),
    [preview, setPreview] = useState<ConfigChangeBatchRecord | null>(null),
    [busy, setBusy] = useState(false),
    [result, setResult] = useState(""),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true),
    [undoing, setUndoing] = useState<AppliedFix | null>(null),
    [undoAck, setUndoAck] = useState(false);
  async function load() {
    setLoading(true);
    setError("");
    try {
      setReport(
        await apiJSON<PracticeReport>(
          "/api/settings/best-practice",
          "GET",
          undefined,
          "Could not run the checks",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run the checks");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  useAutoClear(Boolean(result), () => setResult(""));
  async function setDismissed(x: PracticeFinding, dismiss: boolean) {
    setError("");
    try {
      await apiJSON(
        `/api/settings/best-practice/dismissals`,
        dismiss ? "POST" : "DELETE",
        { device_id: x.device_id, code: x.code },
        "Could not save the change",
      );
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the change");
    }
  }
  function startFix(x: PracticeFinding) {
    setUndoing(null);
    setFixing(x);
    setAck(false);
    setPreview(null);
    setError("");
    setResult("");
  }
  async function doPreview() {
    if (!fixing) return;
    setBusy(true);
    setError("");
    try {
      setPreview(
        await apiJSON<ConfigChangeBatchRecord>(
          "/api/settings/best-practice/fix",
          "POST",
          { device_id: fixing.device_id, code: fixing.code, acknowledge_disruption: ack },
          "Could not preview the fix",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the fix");
    } finally {
      setBusy(false);
    }
  }
  async function doApply() {
    if (!fixing || !preview) return;
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<ConfigChangeBatchRecord>(
        `/api/devices/${encodeURIComponent(fixing.device_id)}/config-change-batches/${preview.id}/apply`,
        "POST",
        undefined,
        "Could not apply the fix",
      );
      setResult(
        r.status === "applied"
          ? "Fixed, checked over a fresh connection and confirmed."
          : (r.status === "rolled_back" ? "Rolled back: " : "Not applied: ") + r.detail + ".",
      );
      setFixing(null);
      setPreview(null);
      onChanged?.();
      if (r.status === "applied") setReport(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the fix");
    } finally {
      setBusy(false);
      await load();
    }
  }
  async function undoPreview(x: AppliedFix) {
    setBusy(true);
    setError("");
    try {
      setPreview(
        await apiJSON<ConfigChangeBatchRecord>(
          "/api/settings/best-practice/undo",
          "POST",
          { change_id: x.change_id, acknowledge_disruption: undoAck },
          "Could not preview the undo",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the undo");
    } finally {
      setBusy(false);
    }
  }
  async function undoApply() {
    if (!undoing || !preview) return;
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<ConfigChangeBatchRecord>(
        `/api/devices/${encodeURIComponent(undoing.device_id)}/config-change-batches/${preview.id}/apply`,
        "POST",
        undefined,
        "Could not undo the fix",
      );
      setResult(
        r.status === "applied"
          ? "Undone, checked over a fresh connection and confirmed."
          : (r.status === "rolled_back" ? "Rolled back: " : "Not undone: ") + r.detail + ".",
      );
      setUndoing(null);
      setPreview(null);
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the fix");
    } finally {
      setBusy(false);
      await load();
    }
  }
  const f = report?.findings ?? [],
    d = report?.dismissed ?? [];
  return (
    <div className="table-card best-practice">
      <div className="table-meta">
        <span>
          Uses each device's latest saved snapshot
          {report?.oldest_snapshot_at && (
            <>, the oldest from {shortTime(report.oldest_snapshot_at)}</>
          )}
        </span>
        <RefreshButton
          readDevices
          onRefresh={() => {
            setResult("");
            setError("");
            return load();
          }}
          label="Check again"
          disabled={loading}
        />
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {result && <Callout tone="info">{result}</Callout>}
      {report?.offline?.map((o) => (
        <Callout key={o.device_id} tone="error" icon={<AlertTriangle size={14} />}>
          <b>{o.device_name}</b> ({o.role === "router" ? "router" : "access point"}) is offline
          {o.since ? " since " + offlineSince(o.since) : ""}. Its checks use an older snapshot.
        </Callout>
      ))}
      {report && !loading && report.devices_checked > 0 && f.length === 0 && (
        <Callout tone="info" icon={<CheckCircle2 size={14} />}>
          Nothing to fix on {report.devices_checked} device{report.devices_checked === 1 ? "" : "s"}
          .
        </Callout>
      )}
      {report && report.devices_checked === 0 && !loading && (
        <Callout tone="info">Take a snapshot of a device first.</Callout>
      )}
      {f.map((x) => (
        <Callout
          key={x.device_id + x.code}
          focusId={"best_practice:" + x.device_id + ":" + x.code}
          tone={x.severity === "problem" ? "error" : "info"}
          icon={x.severity === "problem" ? <AlertTriangle size={14} /> : <Info size={14} />}
        >
          <b>{x.device_name}</b>: {x.title}
          <details>
            <summary>Why it matters</summary>
            <small>{x.reason}</small>
          </details>
          {x.fix && (
            <Button
              variant="secondary"
              onClick={() => startFix(x)}
              disabled={busy || fixing !== null || undoing !== null}
              title="Preview first. Nothing changes until you apply."
            >
              Fix…
            </Button>
          )}
          {fixing && fixing.device_id === x.device_id && fixing.code === x.code && x.fix && (
            <Callout tone="info">
              <b>{x.fix.summary}</b>
              {!preview && (
                <>
                  {x.fix.disruptive && (
                    <Checkbox
                      checked={ack}
                      onChange={setAck}
                      label="I understand Wi-Fi clients may briefly reconnect."
                    />
                  )}
                  <Button
                    variant="primary"
                    onClick={() => void doPreview()}
                    disabled={busy || (x.fix.disruptive && !ack)}
                  >
                    Preview
                  </Button>{" "}
                  <Button variant="secondary" onClick={() => setFixing(null)} disabled={busy}>
                    Cancel
                  </Button>
                </>
              )}
              {preview && (
                <>
                  <ul>
                    {preview.changes.map((c) => (
                      <li key={c.setting}>
                        {c.label}:{" "}
                        <span className="config-value">{c.old_value || "(not set)"}</span> →{" "}
                        <span className="config-value">{c.new_value}</span>
                      </li>
                    ))}
                  </ul>
                  <small>
                    Applied with a 60 second automatic rollback, checked over a fresh connection,
                    then confirmed. A backup snapshot is taken first.
                  </small>
                  <div>
                    <Button variant="primary" onClick={() => void doApply()} disabled={busy}>
                      Apply
                    </Button>{" "}
                    <Button
                      variant="secondary"
                      onClick={() => {
                        setFixing(null);
                        setPreview(null);
                      }}
                      disabled={busy}
                    >
                      Cancel
                    </Button>
                  </div>
                </>
              )}
            </Callout>
          )}
          <Button
            variant="secondary"
            onClick={() => void setDismissed(x, true)}
            title="Hide this on this device only. Nothing is changed on the device."
          >
            Dismiss
          </Button>
        </Callout>
      ))}
      {(report?.applied_fixes?.length ?? 0) > 0 && (
        <details>
          <summary>Fixes you applied ({report!.applied_fixes!.length})</summary>
          {report!.applied_fixes!.map((x) => (
            <div key={x.change_id} className="applied-fix">
              <b>{x.device_name}</b>:{" "}
              {x.changes
                .map((c) => c.label + " " + (c.old_value || "(not set)") + " → " + c.new_value)
                .join(", ")}{" "}
              <small>({shortTime(x.applied_at)})</small>
              {undoing?.change_id !== x.change_id && (
                <Button
                  variant="secondary"
                  disabled={busy || fixing !== null || undoing !== null}
                  onClick={() => {
                    setFixing(null);
                    setUndoing(x);
                    setUndoAck(false);
                    setPreview(null);
                    setError("");
                    setResult("");
                  }}
                  title="Put the old values back. Preview first."
                >
                  <Undo2 size={14} /> Undo
                </Button>
              )}
              {undoing?.change_id === x.change_id && (
                <Callout tone="info">
                  {!preview && (
                    <>
                      <Checkbox
                        checked={undoAck}
                        onChange={setUndoAck}
                        label="I understand Wi-Fi clients may briefly reconnect, if this fix touched Wi-Fi."
                      />
                      <Button variant="primary" onClick={() => void undoPreview(x)} disabled={busy}>
                        Preview undo
                      </Button>{" "}
                      <Button variant="secondary" onClick={() => setUndoing(null)} disabled={busy}>
                        Cancel
                      </Button>
                    </>
                  )}
                  {preview && (
                    <>
                      <ul>
                        {preview.changes.map((c) => (
                          <li key={c.setting}>
                            {c.label}:{" "}
                            <span className="config-value">{c.old_value || "(not set)"}</span> →{" "}
                            <span className="config-value">{c.new_value || "(not set)"}</span>
                          </li>
                        ))}
                      </ul>
                      <small>
                        Applied with a 60 second automatic rollback, checked over a fresh
                        connection, then confirmed. A backup snapshot is taken first.
                      </small>
                      <div>
                        <Button variant="primary" onClick={() => void undoApply()} disabled={busy}>
                          Undo now
                        </Button>{" "}
                        <Button
                          variant="secondary"
                          onClick={() => {
                            setUndoing(null);
                            setPreview(null);
                          }}
                          disabled={busy}
                        >
                          Cancel
                        </Button>
                      </div>
                    </>
                  )}
                </Callout>
              )}
            </div>
          ))}
        </details>
      )}
      {d.length > 0 && (
        <details>
          <summary>Dismissed ({d.length})</summary>
          {d.map((x) => (
            <Callout key={x.device_id + x.code} tone="info">
              <b>{x.device_name}</b>: {x.title}{" "}
              <Button variant="secondary" size="sm" onClick={() => void setDismissed(x, false)}>
                Show again
              </Button>
            </Callout>
          ))}
        </details>
      )}
    </div>
  );
}
