import { useCallback, useEffect, useState } from "react";
import { startPoll } from "../useApi";
import { Copy } from "lucide-react";
import { apiJSON } from "../api";
import type { Device, TemplatePlan, TemplateRun } from "../types";
import { Callout, Card, Checkbox, shortTime, Select } from "./ui";

const runStatus: Record<string, string> = {
  applying: "Copying",
  applied: "Copied",
  partial: "Partly copied",
  failed: "Failed",
  pending: "Waiting",
  not_attempted: "Not tried",
  unchanged: "Already matched",
  skipped: "Skipped",
};

export default function TemplateCopy({
  device,
  devices,
  onChanged,
}: {
  device: Device;
  devices: Device[];
  onChanged?: () => void;
}) {
  const [source, setSource] = useState(""),
    [plan, setPlan] = useState<TemplatePlan | null>(null),
    [runs, setRuns] = useState<TemplateRun[]>([]);
  const [keys, setKeys] = useState<Record<string, boolean>>({}),
    [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const sources = devices.filter((d) => d.id !== device.id && d.has_key);
  const loadRuns = useCallback(async () => {
    try {
      setRuns(
        await apiJSON<TemplateRun[]>(
          "/api/devices/" + encodeURIComponent(device.id) + "/template/runs",
          "GET",
          undefined,
          "Could not load copy history",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load copy history");
    }
  }, [device.id]);
  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);
  useEffect(() => {
    if (!runs.some((r) => r.status === "applying")) return;
    return startPoll(() => void loadRuns(), 3000);
  }, [runs.map((r) => r.status).join()]);
  useEffect(() => {
    setPlan(null);
    setKeys({});
    setAck(false);
    setError("");
  }, [device.id]);
  const all = plan ? [...plan.settings.map((i) => i.key), ...plan.wifi.map((i) => i.key)] : [];
  const selected = all.filter((k) => keys[k] !== false);
  async function doPreview() {
    if (!source) return;
    setBusy(true);
    setError("");
    setPlan(null);
    setAck(false);
    try {
      const p = await apiJSON<TemplatePlan>(
        "/api/devices/" + encodeURIComponent(device.id) + "/template/preview",
        "POST",
        { source_id: source },
        "Could not read the source setup",
      );
      setPlan(p);
      const next: Record<string, boolean> = {};
      for (const item of p.settings) next[item.key] = true;
      for (const item of p.wifi) next[item.key] = true;
      setKeys(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the source setup");
    } finally {
      setBusy(false);
    }
  }
  async function releaseBackup(id: number) {
    setError("");
    try {
      await apiJSON(
        "/api/devices/" +
          encodeURIComponent(device.id) +
          "/template/runs/" +
          id +
          "/release-backup",
        "POST",
        {},
        "Could not release the backup",
      );
      await loadRuns();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not release the backup");
    }
  }
  async function doApply() {
    if (!plan || selected.length === 0) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + encodeURIComponent(device.id) + "/template",
        "POST",
        { source_id: source, keys: selected, acknowledge_disruption: ack },
        "Could not start the copy",
      );
      setPlan(null);
      setAck(false);
      await loadRuns();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the copy");
    } finally {
      setBusy(false);
    }
  }
  const groupOf = (key: string) =>
    plan?.settings.find((i) => i.key === key)?.group ??
    plan?.wifi.find((i) => i.key === key)?.group ??
    "";
  const groups = [...new Set(all.map(groupOf))];
  return (
    <Card
      icon={<Copy size={16} />}
      tone="blue"
      title="Copy setup from another device"
      subtitle="Use a working device as a template for this one. Only curated values are copied; secrets never enter the plan."
    >
      {error && <Callout tone="error">{error}</Callout>}
      <div className="tools" style={{ flexWrap: "wrap" }}>
        <Select
          label="Copy from"
          value={source}
          onChange={(v) => {
            setSource(v);
            setPlan(null);
          }}
          disabled={busy}
          options={sources.map((d) => ({ value: d.id, label: d.name }))}
        />
        <button className="secondary" onClick={() => void doPreview()} disabled={busy || !source}>
          Read source setup
        </button>
      </div>
      {sources.length === 0 && (
        <Callout tone="info">
          Enroll another device first; a copy needs a source that OpenManage can read.
        </Callout>
      )}
      {plan && (
        <div className="roaming-network">
          <div className="roaming-head">
            <b>
              {plan.source_name} → {plan.target_name}
            </b>
            <span className="table-meta">
              {selected.length} of {all.length} selected
            </span>
          </div>
          {plan.warnings.map((w) => (
            <Callout tone="info" key={w}>
              {w}
            </Callout>
          ))}
          {groups.map((group) => {
            const settingItems = plan.settings.filter((i) => i.group === group);
            const wifiItems = plan.wifi.filter((i) => i.group === group);
            return (
              <div key={group} className="template-group">
                <div className="section-head">
                  <div>
                    <h3>{group}</h3>
                  </div>
                </div>
                <ul className="template-items">
                  {settingItems.map((i) => (
                    <li key={i.key}>
                      <Checkbox
                        checked={keys[i.key] !== false}
                        disabled={busy}
                        onChange={(checked) => setKeys((k) => ({ ...k, [i.key]: checked }))}
                        label={
                          <>
                            <b>{i.label}</b>: <code>{i.before || "unset"}</code> →{" "}
                            <code>{i.after}</code>
                          </>
                        }
                      />
                    </li>
                  ))}
                  {wifiItems.map((i) => (
                    <li key={i.key}>
                      <Checkbox
                        checked={keys[i.key] !== false}
                        disabled={busy}
                        onChange={(checked) => setKeys((k) => ({ ...k, [i.key]: checked }))}
                        label={
                          <>
                            <b>{i.label}</b>: {i.before} → {i.after}. The passphrase is copied
                            without being shown.
                          </>
                        }
                      />
                    </li>
                  ))}
                </ul>
              </div>
            );
          })}
          {plan.skipped.length > 0 && (
            <details className="ui-check-list">
              <summary>Not copied ({plan.skipped.length})</summary>
              <ul>
                {plan.skipped.map((s, i) => (
                  <li key={s.label + i}>
                    {s.label}: {s.reason}
                  </li>
                ))}
              </ul>
            </details>
          )}
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand this overwrites the target's settings, restarts its Wi-Fi and disconnects its clients."
          />
          <div className="tools">
            <button
              className="primary"
              onClick={() => void doApply()}
              disabled={busy || !ack || selected.length === 0}
            >
              Copy selected setup
            </button>
          </div>
        </div>
      )}
      {runs.length > 0 && (
        <details className="ui-check-list">
          <summary>Copy history</summary>
          <ul>
            {runs.slice(0, 5).map((r) => (
              <li key={r.id}>
                #{r.id} · {runStatus[r.status] ?? r.status} · {shortTime(r.created_at)}
                {r.detail ? " — " + r.detail : ""}
                {r.plan?.results && r.plan.results.length > 0 && (
                  <ul>
                    {r.plan.results.map((x) => (
                      <li key={x.key}>
                        {x.key}: {runStatus[x.status] ?? x.status}
                        {x.detail ? " — " + x.detail : ""}
                      </li>
                    ))}
                  </ul>
                )}
                {r.backup_id && (
                  <small>
                    {" "}
                    Pre-apply backup {r.backup_id.slice(0, 8)} is{" "}
                    {r.backup_released_at ? "released" : "pinned"} in Backups.
                  </small>
                )}
                {r.backup_id &&
                  !r.backup_released_at &&
                  (r.status === "failed" || r.status === "partial") && (
                    <>
                      {" "}
                      <button onClick={() => void releaseBackup(r.id)}>
                        I have seen this, release the backup
                      </button>
                    </>
                  )}
              </li>
            ))}
          </ul>
        </details>
      )}
    </Card>
  );
}
