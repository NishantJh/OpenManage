import { useEffect, useState } from "react";
import { FileClock, Check, RotateCcw, SlidersHorizontal } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { CaptureResult, ConfigSnapshot, Device, SnapshotChanges } from "../types";
import {
  Loading,
  Button,
  Callout,
  DataTable,
  Modal,
  StatusPill,
  useAutoClear,
  shortTime,
} from "./ui";
import DeviceRoleCard from "./DeviceRoleCard";

// Read-only configuration snapshots and drift review for one device. Values the server treats as
// secret arrive redacted; the raw configuration is never sent to the browser.
export default function ConfigDriftModal({
  device,
  onClose,
  onChanged,
}: {
  device: Device;
  onClose: () => void;
  onChanged: () => void;
}) {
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
    <Modal
      title="Configuration"
      subtitle={`${device.name} · ${device.address} · saved snapshots, not a live read · stored encrypted, secret values hidden`}
      wide
      onClose={onClose}
    >
      {message && (
        <Callout tone={message.tone === "error" ? "error" : "ok"}>{message.text}</Callout>
      )}
      <div className="table-card">
        <div className="table-meta">
          <span>
            Snapshots <b>{snapshots.length}</b>
          </span>
          <span>Newest first · last 100 kept</span>
        </div>
        <DataTable
          ariaLabel="Snapshots"
          rows={snapshots}
          rowKey={(s) => s.id}
          empty={
            loading
              ? "Loading snapshots."
              : "No snapshots yet. Capture one to start tracking changes."
          }
          columns={[
            { key: "captured", label: "Captured", render: (s) => shortTime(s.captured_at) },
            {
              key: "verified",
              label: "Last checked",
              render: (s) => shortTime(s.last_verified_at),
            },
            { key: "option_count", label: "Options" },
            {
              key: "drift",
              label: "Outside changes",
              render: (s) =>
                s.drift ? (
                  <StatusPill tone={s.acknowledged_at ? "ok" : "warn"}>
                    {s.acknowledged_at ? "Reviewed" : "Not reviewed"}
                  </StatusPill>
                ) : (
                  <span className="muted">None</span>
                ),
            },
            {
              key: "actions",
              label: "",
              render: (s) => (
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => showChanges(s.id)}
                  ariaLabel={"Show changes in snapshot " + s.id}
                >
                  {s.id === selected ? "Shown below" : "Changes"}
                </Button>
              ),
            },
          ]}
        />
      </div>
      {selected !== null && (
        <div className="config-changes">
          {changesError ? (
            <p className="health-error">{changesError}</p>
          ) : !changes ? (
            <div className="health-loading">
              <Loading label="Loading changes…" />
            </div>
          ) : changes.first ? (
            <p>This is the first snapshot, so there is nothing to compare it with.</p>
          ) : changes.changes.length === 0 ? (
            <p>No changes from the previous snapshot.</p>
          ) : (
            <div className="table-card">
              <DataTable
                ariaLabel="Changes"
                rows={changes.changes}
                rowKey={(c) => c.path}
                columns={[
                  { key: "path", label: "Setting", render: (c) => <code>{c.path}</code> },
                  {
                    key: "kind",
                    label: "Change",
                    render: (c) => (
                      <StatusPill
                        tone={c.kind === "removed" ? "bad" : c.kind === "added" ? "ok" : "warn"}
                      >
                        {c.kind[0].toUpperCase() + c.kind.slice(1)}
                      </StatusPill>
                    ),
                  },
                  {
                    key: "old",
                    label: "Before",
                    className: "config-value",
                    render: (c) => (c.redacted ? "Hidden (secret)" : (c.old ?? "")),
                  },
                  {
                    key: "new",
                    label: "After",
                    className: "config-value",
                    render: (c) => (c.redacted ? "Hidden (secret)" : (c.new ?? "")),
                  },
                ]}
              />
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
              current configuration and marks it reviewed. To roll back, restore a backup (the whole
              configuration) or edit the setting.
            </small>
          </div>
          <div className="tools">
            <Button
              variant="secondary"
              icon={<Check size={15} />}
              onClick={() => acknowledge(unreviewed.id)}
              disabled={busy}
            >
              Accept changes
            </Button>
            <Button
              variant="secondary"
              icon={<RotateCcw size={15} />}
              onClick={() => {
                onClose();
                navigate("/devices/" + device.id + "/backups");
              }}
            >
              Restore a backup…
            </Button>
            <Button
              variant="secondary"
              icon={<SlidersHorizontal size={15} />}
              onClick={() => {
                onClose();
                navigate("/settings/" + device.id);
              }}
            >
              Edit settings
            </Button>
          </div>
        </div>
      )}
      <DeviceRoleCard device={device} onChanged={onChanged} />
      <div className="modal-actions">
        <Button variant="secondary" onClick={onClose}>
          Close
        </Button>
        {unreviewed && (
          <Button
            variant="secondary"
            icon={<Check size={14} />}
            onClick={() => acknowledge(unreviewed.id)}
            disabled={busy}
            title="Accept the current configuration and mark these changes reviewed"
          >
            Accept changes
          </Button>
        )}
        <Button
          busy={busy}
          variant="primary"
          icon={<FileClock size={15} />}
          onClick={() => capture()}
          disabled={busy}
        >
          {busy ? "Capturing…" : "Capture now"}
        </Button>
      </div>
    </Modal>
  );
}
