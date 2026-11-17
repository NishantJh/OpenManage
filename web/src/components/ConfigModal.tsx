import { useEffect, useId, useState } from "react";
import { RefreshCw, FileClock, Check, RotateCcw, SlidersHorizontal } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { CaptureResult, ConfigSnapshot, Device, SnapshotChanges } from "../types";
import ChangeSettingPanel from "./ChangeSettingPanel";
import { useAutoClear, useDialog, shortTime } from "./ui";
import DeviceRoleCard from "./DeviceRoleCard";

// Read-only configuration snapshots for one device. Values the server treats as
// secret arrive redacted; the raw configuration is never sent to the browser.
export default function ConfigModal({
  device,
  onClose,
  onChanged,
}: {
  device: Device;
  onClose: () => void;
  onChanged: () => void;
}) {
  const titleId = useId(),
    dialogRef = useDialog<HTMLDivElement>(onClose);
  const [snapshots, setSnapshots] = useState<ConfigSnapshot[]>([]),
    [loading, setLoading] = useState(true),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null);
  useAutoClear(message?.tone === "notice", () => setMessage(null));
  const [selected, setSelected] = useState<number | null>(null),
    [changes, setChanges] = useState<SnapshotChanges | null>(null),
    [changesError, setChangesError] = useState("");
  async function load() {
    setLoading(true);
    try {
      setSnapshots(
        await apiJSON<ConfigSnapshot[]>(
          "/api/devices/" + device.id + "/config-snapshots",
          "GET",
          undefined,
          "Could not load configuration snapshots.",
        ),
      );
    } catch (e) {
      setMessage({
        text: e instanceof Error ? e.message : "Could not load configuration snapshots.",
        tone: "error",
      });
    } finally {
      setLoading(false);
    }
  }
  async function showChanges(id: number) {
    setSelected(id);
    setChanges(null);
    setChangesError("");
    try {
      setChanges(
        await apiJSON<SnapshotChanges>(
          "/api/devices/" + device.id + "/config-snapshots/" + id + "/changes",
          "GET",
          undefined,
          "Could not load changes",
        ),
      );
    } catch (e) {
      setChangesError(e instanceof Error ? e.message : "Could not load changes");
    }
  }
  async function capture() {
    setBusy(true);
    setMessage(null);
    try {
      const data = await apiJSON<CaptureResult>(
        "/api/devices/" + device.id + "/config-snapshots",
        "POST",
        undefined,
        "Configuration snapshot failed",
      );
      setMessage({
        tone: "notice",
        text: data.first
          ? "First snapshot stored. Later captures will show what changed."
          : data.changed
            ? "Configuration changed since the last snapshot: " +
              data.change_count +
              " change" +
              (data.change_count === 1 ? "" : "s") +
              "."
            : "No changes since the last snapshot.",
      });
      await load();
      if (data.changed) void showChanges(data.snapshot.id);
      onChanged();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Configuration snapshot failed",
      });
    } finally {
      setBusy(false);
    }
  }
  async function acknowledge(id: number) {
    setBusy(true);
    setMessage(null);
    try {
      const data = await apiJSON<{ acknowledged: number }>(
        "/api/devices/" + device.id + "/config-snapshots/" + id + "/acknowledge",
        "POST",
        undefined,
        "Could not mark the changes as reviewed",
      );
      setMessage({
        tone: "notice",
        text: data.acknowledged
          ? "Changes marked as reviewed."
          : "These changes were already reviewed.",
      });
      await load();
      onChanged();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not mark the changes as reviewed",
      });
    } finally {
      setBusy(false);
    }
  }
  useEffect(() => {
    void load();
  }, [device.id]);
  const unreviewed = snapshots.find((s) => s.drift && !s.acknowledged_at);
  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="modal health-modal config-modal"
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">CONFIGURATION</div>
            <h2 id={titleId}>Configuration</h2>
            <p>
              {device.name} · {device.address} · saved snapshots, not a live read · stored
              encrypted, secret values hidden
            </p>
          </div>
          <button type="button" className="close" aria-label="Close" onClick={onClose}>
            ×
          </button>
        </div>
        {message && <div className={message.tone}>{message.text}</div>}
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Snapshots &nbsp; <b>{snapshots.length}</b>
            </span>
            <span>Newest first · last 100 kept</span>
          </div>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>CAPTURED</th>
                  <th>LAST VERIFIED</th>
                  <th>OPTIONS</th>
                  <th>DRIFT</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {loading ? (
                  <tr>
                    <td colSpan={5} className="empty">
                      Loading snapshots…
                    </td>
                  </tr>
                ) : snapshots.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="empty">
                      No snapshots yet. Capture one to start tracking changes.
                    </td>
                  </tr>
                ) : (
                  snapshots.map((s) => (
                    <tr key={s.id} className={s.id === selected ? "selected" : undefined}>
                      <td className="last-seen">{shortTime(s.captured_at)}</td>
                      <td className="last-seen">{shortTime(s.last_verified_at)}</td>
                      <td>{s.option_count}</td>
                      <td>
                        {s.drift ? (
                          <span className={"status " + (s.acknowledged_at ? "online" : "degraded")}>
                            <i />
                            {s.acknowledged_at ? "REVIEWED" : "UNREVIEWED"}
                          </span>
                        ) : (
                          <span className="last-seen">—</span>
                        )}
                      </td>
                      <td>
                        <button
                          className="secondary"
                          onClick={() => void showChanges(s.id)}
                          aria-label={"Show changes in snapshot " + s.id}
                        >
                          Changes
                        </button>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
        {selected !== null && (
          <div className="config-changes">
            {changesError ? (
              <p className="health-error">{changesError}</p>
            ) : !changes ? (
              <div className="health-loading">
                <RefreshCw size={18} /> Loading changes…
              </div>
            ) : changes.first ? (
              <p>This is the first snapshot, so there is nothing to compare it with.</p>
            ) : changes.changes.length === 0 ? (
              <p>No changes from the previous snapshot.</p>
            ) : (
              <div className="table-card">
                <div className="table-scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>PATH</th>
                        <th>CHANGE</th>
                        <th>BEFORE</th>
                        <th>AFTER</th>
                      </tr>
                    </thead>
                    <tbody>
                      {changes.changes.map((c) => (
                        <tr key={c.path}>
                          <td>
                            <code>{c.path}</code>
                          </td>
                          <td>
                            <span
                              className={
                                "status " +
                                (c.kind === "removed"
                                  ? "offline"
                                  : c.kind === "added"
                                    ? "online"
                                    : "degraded")
                              }
                            >
                              <i />
                              {c.kind.toUpperCase()}
                            </span>
                          </td>
                          {c.redacted ? (
                            <td colSpan={2} className="last-seen">
                              Value hidden (secret)
                            </td>
                          ) : (
                            <>
                              <td className="config-value">{c.old ?? ""}</td>
                              <td className="config-value">{c.new ?? ""}</td>
                            </>
                          )}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}
          </div>
        )}
        {changes && changes.changes.length > 0 && unreviewed && (
          <div className="config-review-actions">
            <div>
              <b>
                Accept these {changes.changes.length} change
                {changes.changes.length === 1 ? "" : "s"}?
              </b>
              <small>
                The table shows exactly what differs from the previous snapshot. Accept keeps the
                current configuration and marks it reviewed. To roll back, restore a backup (the
                whole configuration) or edit the setting.
              </small>
            </div>
            <div className="tools">
              <button
                className="primary"
                onClick={() => void acknowledge(unreviewed.id)}
                disabled={busy}
              >
                <Check size={15} /> Accept changes
              </button>
              <button
                className="secondary"
                onClick={() => {
                  onClose();
                  navigate("/devices/" + device.id + "/backups");
                }}
              >
                <RotateCcw size={15} /> Restore a backup…
              </button>
              <button
                className="secondary"
                onClick={() => {
                  onClose();
                  navigate("/settings/" + device.id);
                }}
              >
                <SlidersHorizontal size={15} /> Edit settings
              </button>
            </div>
          </div>
        )}
        <DeviceRoleCard device={device} onChanged={onChanged} />
        <ChangeSettingPanel
          device={device}
          onChanged={() => {
            void load();
            onChanged();
          }}
        />
        <div className="modal-actions">
          <button className="secondary" onClick={onClose}>
            Close
          </button>
          {unreviewed && (
            <button
              className="secondary"
              onClick={() => void acknowledge(unreviewed.id)}
              disabled={busy}
              title="Accept the current configuration and mark these changes reviewed"
            >
              <Check size={14} /> Accept changes
            </button>
          )}
          <button className="primary" onClick={() => void capture()} disabled={busy}>
            {busy ? (
              "Capturing…"
            ) : (
              <>
                <FileClock size={15} /> Capture now
              </>
            )}
          </button>
        </div>
      </div>
    </div>
  );
}
