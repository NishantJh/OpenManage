import {
  Button,
  Callout,
  Checkbox,
  DataTable,
  Select,
  StatusPill,
  TextArea,
  TextInput,
  shortTime,
  useConfirm,
} from "./ui";
import { startPoll } from "../useApi";
import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Clock, Info, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type {
  Device,
  SharedDriftEntry,
  SharedEntry,
  SharedKey,
  SharedResolution,
  SharedRun,
  SharedRunEntry,
} from "../types";
import TimezoneInput from "./TimezoneInput";
import WifiFleetSettings from "./WifiFleetSettings";
import { normalizeTimezone, zoneIdForInput } from "../timezone";

const statusText: Record<string, string> = {
  ready: "Will change",
  unchanged: "Already matches",
  skipped: "Skipped",
  applied: "Done",
  failed: "Failed",
  rolled_back: "Rolled back",
  not_attempted: "Not changed",
  previewed: "Previewed",
  previewing: "Reading devices…",
  preparing: "Reading devices…",
  unreadable: "Could not be read",
  applying: "Applying…",
  partial: "Stopped part way",
  expired: "Expired",
  nothing_to_do: "Nothing to change",
};
const val = (v: string | null) =>
  v === null ? "(not set)" : v === "" ? "(empty)" : v.replace(/\n/g, ", ");
const driftLabel: Record<string, string> = {
  in_sync: "In sync",
  drifted: "Differs",
  no_profile: "No profile",
  unreadable: "Could not read",
  no_snapshot: "No snapshot",
};
const driftTone = (status: string): "ok" | "warn" | "bad" | "mute" =>
  status === "in_sync"
    ? "ok"
    : status === "drifted"
      ? "warn"
      : status === "unreadable"
        ? "bad"
        : "mute";

function EntryCard({ e }: { e: SharedRunEntry }) {
  return (
    <div className="fleet-device-row">
      <div className="fleet-device-head">
        <b>{e.device_name}</b>
        <StatusPill tone={e.status === "applied" ? "ok" : e.status === "failed" ? "bad" : "mute"}>
          {statusText[e.status] ?? e.status}
        </StatusPill>
      </div>
      {e.reason && (
        <Callout tone="info" icon={<Info size={14} />}>
          {e.reason}
        </Callout>
      )}
      {e.warnings?.map((w) => (
        <Callout tone="info" key={w} icon={<AlertTriangle size={14} />}>
          {w}
        </Callout>
      ))}
      {!!e.items?.length && (
        <ul>
          {e.items.map((i) => (
            <li key={i.setting}>
              {i.label}: <span className="config-value">{val(i.before)}</span> →{" "}
              <span className="config-value">{i.after === null ? "removed" : val(i.after)}</span>
            </li>
          ))}
        </ul>
      )}
      {e.detail && <small>{e.detail}</small>}
    </div>
  );
}

// Admin-only: set a value once and apply it to every device that should follow it, access points
// first and the router last, one device at a time, with a backup and one-click undo.
export default function FleetSettings({
  devices,
  onChanged,
}: {
  devices: Device[];
  onChanged?: () => void;
}) {
  const [keys, setKeys] = useState<SharedKey[]>([]),
    [entries, setEntries] = useState<SharedEntry[]>([]),
    [runs, setRuns] = useState<SharedRun[]>([]),
    [drift, setDrift] = useState<SharedDriftEntry[]>([]),
    [resolutions, setResolutions] = useState<SharedResolution[]>([]);
  const [key, setKey] = useState(""),
    [scope, setScope] = useState("all"),
    [value, setValue] = useState("");
  const [preview, setPreview] = useState<SharedRun | null>(null),
    [previewId, setPreviewId] = useState<number | null>(null);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [note, setNote] = useState(""),
    [ack, setAck] = useState(false),
    [selected, setSelected] = useState<string[]>([]);
  const { confirm, dialog } = useConfirm();
  // A preview is tied to the device set it read. Changing the set must not leave an
  // Apply button for devices the person no longer has selected.
  useEffect(() => {
    setPreview(null);
    setPreviewId(null);
    setAck(false);
  }, [selected.join(",")]);
  const load = useCallback(async () => {
    try {
      const s = await apiJSON<{
        entries: SharedEntry[];
        keys: SharedKey[];
        resolutions?: SharedResolution[];
      }>("/api/shared-settings", "GET", undefined, "Could not load shared settings");
      setEntries(s.entries);
      setKeys(s.keys);
      setResolutions(s.resolutions ?? []);
      setKey((k) => k || s.keys[0]?.key || "");
      setRuns(
        await apiJSON<SharedRun[]>(
          "/api/shared-settings/runs",
          "GET",
          undefined,
          "Could not load shared settings history",
        ),
      );
      const d = await apiJSON<{ devices: SharedDriftEntry[] }>(
        "/api/shared-settings/drift",
        "GET",
        undefined,
        "Could not read shared-setting drift",
      );
      setDrift(d.devices);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load shared settings");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    setSelected(devices.map((d) => d.id));
  }, [devices.map((d) => d.id).join()]);
  const running = runs.find((r) => r.status === "applying" || r.status === "preparing");
  const reading = runs.some((r) => r.status === "previewing" || r.status === "preparing");
  useEffect(() => {
    if (!running && !reading && previewId === null) return;
    return startPoll(() => void load(), 3000);
  }, [running?.id, reading, previewId, load]);
  useEffect(() => {
    if (previewId === null) return;
    const r = runs.find((x) => x.id === previewId);
    if (!r || r.status === "previewing") return;
    setPreviewId(null);
    setNote("");
    if (r.status === "failed") setError(r.detail || "Could not preview");
    else setPreview(r);
  }, [runs, previewId]);
  const wasRunning = running?.id;
  useEffect(() => {
    if (wasRunning === undefined) onChanged?.();
  }, [wasRunning]); // eslint-disable-line react-hooks/exhaustive-deps

  const info = keys.find((k) => k.key === key);
  const isTimezone = info?.key === "system.timezone";
  const scopeBody = (s: string) =>
    s === "all"
      ? { scope_kind: "all", scope_ref: "" }
      : s === "router" || s === "ap"
        ? { scope_kind: "role", scope_ref: s }
        : { scope_kind: "device", scope_ref: s };
  const scopeName = (e: SharedEntry) =>
    e.scope_kind === "all"
      ? "All devices"
      : e.scope_kind === "role"
        ? e.scope_ref === "router"
          ? "Router"
          : "Access points"
        : (devices.find((d) => d.id === e.scope_ref)?.name ?? "One device");
  const entryLabel = (e: SharedEntry) =>
    e.key.startsWith("wifi:")
      ? "Wi-Fi management frame protection (802.11w)"
      : (keys.find((k) => k.key === e.key)?.label ?? e.key);
  async function call(fn: () => Promise<unknown>, fallback: string) {
    setBusy(true);
    setError("");
    try {
      await fn();
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy(false);
    }
  }
  const tz = isTimezone ? normalizeTimezone(value) : null;
  const stored = entries.some(
    (e) =>
      e.key === key &&
      e.scope_kind === scopeBody(scope).scope_kind &&
      e.scope_ref === scopeBody(scope).scope_ref &&
      e.value === (tz && !tz.error ? tz.value : value),
  );
  const save = () =>
    call(async () => {
      let next = value;
      if (isTimezone) {
        const tz = normalizeTimezone(value);
        if (tz.error) throw Error(tz.error);
        next = tz.value;
      }
      await apiJSON(
        "/api/shared-settings",
        "PUT",
        { key, ...scopeBody(scope), value: next },
        "Could not save the setting",
      );
      // Write the city name too, so the device shows the same zone name it would from LuCI.
      const city = isTimezone ? zoneIdForInput(value) : "";
      if (city && keys.some((k) => k.key === "system.zonename")) {
        await apiJSON(
          "/api/shared-settings",
          "PUT",
          { key: "system.zonename", ...scopeBody(scope), value: city },
          "Could not save the zone name",
        );
      }
      setValue("");
      setPreview(null);
    }, "Could not save the setting");
  const remove = (e: SharedEntry) =>
    call(async () => {
      await apiJSON(
        "/api/shared-settings",
        "DELETE",
        { key: e.key, scope_kind: e.scope_kind, scope_ref: e.scope_ref },
        "Could not remove the setting",
      );
      setPreview(null);
    }, "Could not remove the setting");
  const doPreview = (deviceID?: string) =>
    call(async () => {
      setPreview(null);
      // The preview opens lower on the page; say so instead of leaving the click looking dead.
      setNote("Reading the device to prepare the revert…");
      setAck(false);
      const ids = deviceID ? [] : selected.length === devices.length ? [] : selected;
      const r = await apiJSON<SharedRun>(
        "/api/shared-settings/preview",
        "POST",
        { device_id: deviceID ?? "", device_ids: ids },
        "Could not preview",
      );
      setPreviewId(r.id);
    }, "Could not preview");
  const doAdopt = (deviceID: string, key: string) =>
    call(async () => {
      await apiJSON(
        "/api/shared-settings/adopt",
        "POST",
        { device_id: deviceID, key },
        "Could not adopt the device value",
      );
      setPreview(null);
    }, "Could not adopt the device value");
  const doApply = () =>
    call(async () => {
      await apiJSON(
        `/api/shared-settings/runs/${preview?.id}/apply`,
        "POST",
        { acknowledge_disruption: ack },
        "Could not apply",
      );
      setPreview(null);
      setAck(false);
    }, "Could not apply");
  const doUndo = (id: number) =>
    call(
      () => apiJSON(`/api/shared-settings/runs/${id}/undo`, "POST", {}, "Could not undo"),
      "Could not undo",
    );
  const blocked = !!preview && preview.entries.some((e) => e.status === "unreadable");
  const canApply =
    !!preview &&
    preview.status === "previewed" &&
    !blocked &&
    preview.entries.some((e) => e.status === "ready") &&
    (!preview.disruptive || ack);
  const valueInput = !info ? null : info.kind === "bool" ? (
    <Select
      label="Value"
      value={value}
      onChange={setValue}
      options={[
        { value: "", label: "Choose…" },
        { value: "1", label: "On" },
        { value: "0", label: "Off" },
      ]}
    />
  ) : info.kind === "list" ? (
    <TextArea
      label="Value"
      help="One per line."
      ariaLabel="Value"
      rows={3}
      value={value}
      placeholder="e.g. pool.ntp.org"
      onChange={setValue}
    />
  ) : isTimezone ? (
    <TimezoneInput value={value} onChange={setValue} disabled={busy} />
  ) : (
    <TextInput label="Value" value={value} onChange={setValue} />
  );
  return (
    <div className="ui-stack">
      <div className="table-card wifi-roaming">
        <header className="ui-card-head">
          <span className="ui-tile ui-tile-violet">
            <Clock size={16} aria-hidden="true" />
          </span>
          <div className="ui-card-title">
            <h2>Time and NTP for all devices</h2>
            <p>
              Set it once for every device. A single device overrides its role, which overrides all
              devices.
            </p>
          </div>
        </header>
        <div className="table-meta">
          <span>
            Only safe shared settings (such as time zone, NTP, and DNS defaults) can be synced
            across devices. Wi-Fi names and passwords are never touched.
          </span>
        </div>
        {error && <Callout tone="error">{error}</Callout>}
        {note && !error && <Callout tone="info">{note}</Callout>}
        {drift.length > 0 && (
          <section className="fleet-section">
            <div className="fleet-section-head">
              <div>
                <h3>Devices that differ</h3>
                <p>
                  Compared with each device's latest saved snapshot. Adopt keeps this device's value
                  as its own profile entry; Revert applies the profile again.
                </p>
              </div>
              <StatusPill tone={drift.some((d) => d.status === "drifted") ? "warn" : "mute"}>
                {drift.length} {drift.length === 1 ? "device" : "devices"}
              </StatusPill>
            </div>
            <ul className="fleet-device-list">
              {drift.map((d) => (
                <li className="fleet-device-row" key={d.device_id}>
                  <div className="fleet-device-main">
                    <div className="fleet-device-head">
                      <b>{d.device_name}</b>
                      <StatusPill tone={driftTone(d.status)}>
                        {driftLabel[d.status] ?? d.status}
                      </StatusPill>
                    </div>
                    {d.reason &&
                      (d.status === "unreadable" ? (
                        <Callout tone="warn" icon={<Info size={14} />}>
                          {d.reason}
                        </Callout>
                      ) : (
                        <p className="fleet-device-note">{d.reason}</p>
                      ))}
                    {d.items.filter((i) => i.current !== i.profile).length > 0 && (
                      <ul className="drift-items">
                        {d.items
                          .filter((i) => i.current !== i.profile)
                          .map((i) => (
                            <li key={i.key} className="drift-item">
                              <span>
                                {i.label}: profile{" "}
                                <span className="config-value">{val(i.profile)}</span>, device{" "}
                                <span className="config-value">{val(i.current)}</span>
                              </span>
                              <Button
                                variant="secondary"
                                disabled={busy || i.current === null}
                                onClick={() => doAdopt(d.device_id, i.key)}
                              >
                                Adopt device value
                              </Button>
                            </li>
                          ))}
                      </ul>
                    )}
                  </div>
                  {d.status === "drifted" && (
                    <div className="fleet-device-actions">
                      <Button
                        variant="secondary"
                        disabled={busy || !!running || previewId !== null}
                        onClick={() => doPreview(d.device_id)}
                      >
                        Revert to profile
                      </Button>
                    </div>
                  )}
                </li>
              ))}
            </ul>
          </section>
        )}
        <section className="fleet-section">
          <div className="fleet-section-head">
            <div>
              <h3>Set a shared value</h3>
              <p>
                Choose a setting and the devices it applies to. OpenManage previews the change
                before applying it.
              </p>
            </div>
          </div>
          <div className="ui-controls-row">
            <Select
              label="Setting"
              value={key}
              onChange={setKey}
              disabled={busy}
              options={keys.map((k) => ({ value: k.key, label: k.label }))}
            />
            <Select
              label="Applies to"
              value={scope}
              onChange={setScope}
              disabled={busy}
              options={[
                { value: "all", label: "All devices" },
                { value: "router", label: "Router only" },
                { value: "ap", label: "Access points only" },
                ...devices.map((d) => ({ value: d.id, label: d.name + " only" })),
              ]}
            />
            {valueInput}
            <Button
              variant="primary"
              onClick={() => save()}
              disabled={busy || !key || value === "" || stored}
            >
              Save setting
            </Button>
          </div>
          {info && (
            <small className="fleet-form-help">
              {isTimezone
                ? "A city such as Asia/Kolkata, or a UTC offset such as UTC+5:30."
                : info.help}
            </small>
          )}
        </section>
        {entries.length > 0 && (
          <section className="fleet-section">
            <div className="fleet-section-head">
              <div>
                <h3>Shared settings</h3>
                <p>
                  Values that apply across devices. Remove one to stop syncing it; devices keep
                  their current value.
                </p>
              </div>
            </div>
            <ul>
              {entries.map((e) => (
                <li key={e.key + e.scope_kind + e.scope_ref}>
                  {entryLabel(e)} ({scopeName(e)}):{" "}
                  <span className="config-value">{val(e.value)}</span>{" "}
                  <Button
                    variant="secondary"
                    onClick={async () => {
                      if (
                        await confirm({
                          title: "Remove setting?",
                          body:
                            "Remove the " +
                            entryLabel(e) +
                            " setting for " +
                            scopeName(e) +
                            "? Devices keep their current value.",
                          confirmLabel: "Remove setting",
                          danger: true,
                        })
                      )
                        return remove(e);
                    }}
                    disabled={busy}
                  >
                    Remove
                  </Button>
                </li>
              ))}
            </ul>
            {resolutions.length > 0 && (
              <details className="ui-check-list">
                <summary>Which value wins on each device</summary>
                <DataTable<(typeof resolutions)[number]>
                  rowKey={(r) => r.device_id + r.key}
                  rows={resolutions}
                  columns={[
                    { key: "device", label: "Device", render: (r) => r.device_name },
                    { key: "setting", label: "Setting", render: (r) => r.label },
                    {
                      key: "value",
                      label: "Value",
                      className: "config-value",
                      render: (r) => val(r.value),
                    },
                    { key: "why", label: "Why", render: (r) => r.reason },
                  ]}
                />
              </details>
            )}
            <details className="ui-check-list">
              <summary>
                Devices ({selected.length} of {devices.length})
              </summary>
              <Checkbox
                checked={selected.length === devices.length}
                onChange={(checked) => setSelected(checked ? devices.map((d) => d.id) : [])}
                disabled={busy}
                label="All devices"
              />
              {devices.map((d) => (
                <Checkbox
                  key={d.id}
                  checked={selected.includes(d.id)}
                  onChange={(checked) =>
                    setSelected((prev) =>
                      checked
                        ? [d.id, ...prev.filter((x) => x !== d.id)]
                        : prev.filter((x) => x !== d.id),
                    )
                  }
                  disabled={busy}
                  label={d.name}
                />
              ))}
            </details>
            <div className="tools">
              <Button
                busy={previewId !== null}
                variant="secondary"
                onClick={() => doPreview()}
                disabled={busy || !!running || previewId !== null || selected.length === 0}
              >
                {previewId !== null
                  ? "Reading devices…"
                  : selected.length === devices.length
                    ? "Preview on all devices"
                    : "Preview on " +
                      selected.length +
                      " " +
                      (selected.length === 1 ? "device" : "devices")}
              </Button>
            </div>
            <small>
              Preview reads each device and changes nothing. Devices are changed one at a time,
              access points first and the router last, each with an automatic 60 second rollback.
            </small>
          </section>
        )}
        {preview && (
          <section className="fleet-section">
            <div className="fleet-section-head">
              <div>
                <h3>Preview</h3>
                <p>{preview.summary}</p>
              </div>
            </div>
            {preview.warnings.map((w) => (
              <Callout tone="info" key={w} icon={<AlertTriangle size={14} />}>
                {w}
              </Callout>
            ))}
            {preview.entries.map((e) => (
              <EntryCard key={e.device_id} e={e} />
            ))}
            {preview.disruptive && (
              <Checkbox
                checked={ack}
                onChange={setAck}
                label="I understand the Wi-Fi radios restart briefly and clients reconnect."
              />
            )}
            {canApply ? (
              <div className="tools">
                <Button variant="primary" onClick={() => doApply()} disabled={busy}>
                  Apply to devices
                </Button>
              </div>
            ) : (
              <Callout tone="info" icon={<Info size={14} />}>
                {blocked
                  ? "Some devices could not be read. Fix their connection and preview again; applying is blocked until then."
                  : "Nothing to apply."}
              </Callout>
            )}
          </section>
        )}
        {runs.some(
          (r) => !["previewed", "expired", "previewing", "nothing_to_do"].includes(r.status),
        ) && (
          <section className="fleet-section">
            <div className="fleet-section-head">
              <div>
                <h3>History</h3>
                <p>Recent shared-setting previews, applies and undos.</p>
              </div>
            </div>
            {runs
              .filter(
                (r) => !["previewed", "expired", "previewing", "nothing_to_do"].includes(r.status),
              )
              .map((r) => (
                <div className="fleet-device-row" key={r.id}>
                  <div className="fleet-device-head">
                    <b>{r.kind === "undo" ? "Undo" : "Apply"}</b>
                    <StatusPill
                      tone={
                        r.status === "applied" ? "ok" : r.status === "applying" ? "warn" : "bad"
                      }
                    >
                      {statusText[r.status] ?? r.status}
                    </StatusPill>
                    <small>{shortTime(r.finished_at ?? r.started_at ?? r.created_at)}</small>
                  </div>
                  {r.detail && <small>{r.detail}</small>}
                  {r.warnings.map((w) => (
                    <Callout tone="info" key={w} icon={<Info size={14} />}>
                      {w}
                    </Callout>
                  ))}
                  <details open={r.status === "applying"}>
                    <summary>Devices</summary>
                    {r.entries.map((e) => (
                      <EntryCard key={e.device_id} e={e} />
                    ))}
                  </details>
                  {r.kind === "apply" && r.can_undo && (
                    <div className="tools">
                      <Button
                        variant="secondary"
                        onClick={() => doUndo(r.id)}
                        disabled={busy || !!running}
                      >
                        <Undo2 size={14} /> Undo
                      </Button>
                    </div>
                  )}
                  {r.kind === "apply" && !r.can_undo && r.undo_blocked_reason && (
                    <small>{r.undo_blocked_reason}</small>
                  )}
                </div>
              ))}
          </section>
        )}
        {dialog}
      </div>
      <WifiFleetSettings devices={devices} onChanged={onChanged} />
    </div>
  );
}
