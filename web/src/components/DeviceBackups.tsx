import { useEffect, useRef, useState } from "react";
import { startPoll } from "../useApi";
import { Download, HardDriveDownload, MoreHorizontal, Pin, RotateCcw, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type {
  BackupResult,
  Device,
  DeviceBackup,
  DeviceRestore,
  MonitoringSettings,
  Role,
} from "../types";
import BackupDownloadModal from "./BackupDownloadModal";
import { navigate } from "../nav";
import RestoreModal from "./RestoreModal";
import {
  rememberDevice,
  rememberedDevice,
  BottomSheet,
  Button,
  EmptyState,
  RefreshButton,
  Select,
  shortTime,
  useConfirm,
  useToast,
} from "./ui";

/** Restore-point label: why this backup exists, in plain words. */
export function backupLabel(b: DeviceBackup): string {
  if (b.source === "change") return b.reason || "Before a change";
  return b.scheduled ? "Scheduled" : "Manual";
}

const restoreLabel: Record<DeviceRestore["status"], string> = {
  running: "RESTORING",
  done: "RESTORED",
  failed: "FAILED",
  interrupted: "INTERRUPTED",
};
const restoreTone: Record<DeviceRestore["status"], string> = {
  running: "degraded",
  done: "online",
  failed: "offline",
  interrupted: "offline",
};
const size = (n: number) => (n < 1024 ? n + " B" : (n / 1024).toFixed(n < 10240 ? 1 : 0) + " KiB");

// Backups of one device at a time. Everyone can read the list; operators and administrators
// can back up now; downloading, deleting and restoring are administrator-only and the
// server enforces that. The archive itself never reaches the browser except by download.
export default function DeviceBackups({
  devices,
  role,
  settings,
  onChanged,
}: {
  devices: Device[];
  role: Role;
  settings: MonitoringSettings | null;
  onChanged: () => void;
}) {
  const enrolled = devices.filter((d) => d.status !== "unknown");
  const [deviceId, setDeviceId] = useState(""),
    [backups, setBackups] = useState<DeviceBackup[]>([]),
    [restores, setRestores] = useState<DeviceRestore[]>([]),
    [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [downloading, setDownloading] = useState<DeviceBackup | null>(null),
    [restoring, setRestoring] = useState<DeviceBackup | null>(null),
    [actionsFor, setActionsFor] = useState<DeviceBackup | null>(null);
  const { confirm, dialog } = useConfirm();
  const toast = useToast();
  const current = useRef(""),
    device = enrolled.find((d) => d.id === deviceId) ?? null,
    isAdmin = role === "admin",
    canBackUp = role === "admin" || role === "operator";
  useEffect(() => {
    if (!device && enrolled.length) setDeviceId(rememberedDevice(enrolled));
  }, [enrolled.map((d) => d.id).join()]);
  async function load(quiet = false) {
    if (!deviceId) return;
    const id = deviceId;
    if (!quiet) setLoading(true);
    try {
      const [b, r] = await Promise.all([
        apiJSON<DeviceBackup[]>(
          "/api/devices/" + id + "/backups",
          "GET",
          undefined,
          "Could not load backups",
        ),
        apiJSON<DeviceRestore[]>(
          "/api/devices/" + id + "/restores",
          "GET",
          undefined,
          "Could not load restore history",
        ),
      ]);
      if (current.current !== id) return;
      setBackups(b);
      setRestores(r);
    } catch (e) {
      if (current.current !== id) return;
      setError(e instanceof Error ? e.message : "Could not load backups");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    current.current = deviceId;
    setBackups([]);
    setRestores([]);
    setError("");
    setBusy(false);
    setActionsFor(null);
    void load();
  }, [deviceId]);
  const running = restores.some((r) => r.status === "running");
  useEffect(() => {
    if (!running) return;
    return startPoll(() => {
      void load(true);
    }, 4000);
  }, [running, deviceId]);
  useEffect(() => {
    if (!running && restores.length) onChanged();
  }, [running]);
  async function backUp() {
    const id = deviceId;
    setBusy(true);
    setError("");
    try {
      const data = await apiJSON<BackupResult>(
        "/api/devices/" + id + "/backups",
        "POST",
        undefined,
        "Backup failed",
      );
      if (current.current !== id) return;
      toast(
        data.unchanged
          ? "The device has not changed since its newest backup, so no new copy was stored."
          : "Backup stored.",
        "ok",
      );
      await load(true);
      onChanged();
    } catch (e) {
      if (current.current === id) setError(e instanceof Error ? e.message : "Backup failed");
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  async function remove(b: DeviceBackup) {
    const id = deviceId;
    if (
      !(await confirm({
        title: "Delete backup?",
        body: "Delete the backup from " + shortTime(b.captured_at) + "? This cannot be undone.",
        confirmLabel: "Delete backup",
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError("");
    try {
      await apiJSON<void>(
        "/api/devices/" + id + "/backups/" + b.id,
        "DELETE",
        undefined,
        "Could not delete the backup",
      );
      if (current.current !== id) return;
      toast("Backup deleted.", "ok");
      await load(true);
      onChanged();
    } catch (e) {
      if (current.current === id)
        setError(e instanceof Error ? e.message : "Could not delete the backup");
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  const kept = backups.filter((b) => !b.pinned).length,
    pinned = backups.length - kept,
    limit = settings?.backup_retention ?? 5,
    latest = restores[0];
  return (
    <div className="device-backups">
      <div className="section-head">
        <div>
          <h2>Device backups</h2>
          <p>
            Settings and keys of each OpenWrt device, stored encrypted. Deleting a device deletes
            its backups.
          </p>
        </div>
        <div className="ui-controls-row">
          {devices.length > 1 && (
            <Select
              label="Device"
              value={deviceId}
              onChange={(v) => {
                rememberDevice(v);
                setDeviceId(v);
              }}
              disabled={!enrolled.length}
              options={enrolled.map((d) => ({ value: d.id, label: d.name }))}
            />
          )}
          <RefreshButton
            onRefresh={() => {
              setError("");
              return load();
            }}
            disabled={!deviceId}
          />
          {canBackUp && (
            <Button
              variant="primary"
              onClick={() => void backUp()}
              disabled={busy || !deviceId || running}
            >
              {busy ? (
                "Working…"
              ) : (
                <>
                  <HardDriveDownload size={15} /> Back up this device
                </>
              )}
            </Button>
          )}
        </div>
      </div>
      {error && <div className="error backup-message">{error}</div>}
      {latest && latest.status === "running" && (
        <div className="notice">
          Restore in progress{latest.step ? " (" + latest.step + ")" : ""}. The device reboots; this
          can take a few minutes.
        </div>
      )}
      {latest && (latest.status === "failed" || latest.status === "interrupted") && (
        <div className="error">
          The last restore {latest.status === "failed" ? "failed" : "was interrupted"}
          {latest.detail ? ": " + latest.detail : "."}
        </div>
      )}
      {!loading && backups.length === 0 ? (
        <EmptyState
          picture="setup"
          tone="blue"
          title={
            enrolled.length
              ? "No backups yet. Back up this device to keep a copy of its configuration."
              : "Enroll a device to back it up."
          }
          action={
            enrolled.length ? (
              <Button onClick={() => void backUp()}>Back up now</Button>
            ) : (
              <Button onClick={() => navigate("/devices")}>Open Devices</Button>
            )
          }
        />
      ) : (
        <div className="table-card">
          <div className="table-meta">
            <span>
              ● &nbsp; Backups &nbsp; <b>{backups.length}</b>
            </span>
            <span>
              Keeping {kept} of {limit}
              {pinned ? " · " + pinned + " pinned" : ""}
              {kept > limit ? " · trimmed at the next new backup" : ""} · newest first
            </span>
          </div>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>CAPTURED</th>
                  <th>RELEASE</th>
                  <th>SIZE</th>
                  <th>FILES</th>
                  <th>HOW</th>
                  <th>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {loading ? (
                  <tr>
                    <td colSpan={6} className="empty">
                      Loading backups…
                    </td>
                  </tr>
                ) : (
                  backups.map((b) => (
                    <tr key={b.id}>
                      <td className="last-seen">
                        {shortTime(b.captured_at)}
                        <small>
                          {Date.now() - Date.parse(b.last_verified_at) < 5 * 60 * 1000
                            ? "Matches device now"
                            : "Last matched " + shortTime(b.last_verified_at)}
                        </small>
                      </td>
                      <td>
                        {b.release || "—"}
                        <small>{b.board_name}</small>
                      </td>
                      <td>{size(b.size_bytes)}</td>
                      <td>{b.file_count}</td>
                      <td>
                        {backupLabel(b)}
                        {b.cannot_restore && (
                          <span className="drift-tag" title={b.cannot_restore}>
                            CANNOT RESTORE
                          </span>
                        )}
                        {b.pinned && (
                          <span
                            className="drift-tag"
                            title="Pinned for a firmware upgrade, so it is kept and cannot be deleted yet"
                          >
                            <Pin size={9} /> PINNED
                          </span>
                        )}
                      </td>
                      <td>
                        <div className="row-actions row-actions-desktop">
                          {isAdmin && device && (
                            <Button
                              variant="icon"
                              size="sm"
                              icon={<Download size={15} />}
                              title="Download backup"
                              ariaLabel={"Download backup from " + shortTime(b.captured_at)}
                              onClick={() => setDownloading(b)}
                            />
                          )}
                          {isAdmin && device && (
                            <Button
                              variant="icon"
                              size="sm"
                              icon={<RotateCcw size={15} />}
                              title={b.cannot_restore ?? "Restore this backup"}
                              ariaLabel={"Restore backup from " + shortTime(b.captured_at)}
                              onClick={() => setRestoring(b)}
                              disabled={running || !!b.cannot_restore}
                            />
                          )}
                          {isAdmin && (
                            <Button
                              variant="icon"
                              size="sm"
                              icon={<Trash2 size={15} />}
                              title={b.pinned ? "Pinned for a firmware upgrade" : "Delete backup"}
                              ariaLabel={"Delete backup from " + shortTime(b.captured_at)}
                              onClick={() => void remove(b)}
                              disabled={busy || b.pinned}
                            />
                          )}
                        </div>
                        {isAdmin && (
                          <div className="row-actions-mobile">
                            <Button
                              variant="secondary"
                              size="sm"
                              icon={<MoreHorizontal size={14} />}
                              ariaLabel={"Actions for backup from " + shortTime(b.captured_at)}
                              onClick={() => setActionsFor(b)}
                            >
                              Actions
                            </Button>
                          </div>
                        )}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
      {restores.length > 0 && (
        <div className="table-card restore-history">
          <div className="table-meta">
            <span>● &nbsp; Restore history</span>
            <span>Latest {restores.length}</span>
          </div>
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>STARTED</th>
                  <th>BACKUP</th>
                  <th>RESULT</th>
                  <th>DETAIL</th>
                </tr>
              </thead>
              <tbody>
                {restores.map((r) => (
                  <tr key={r.id}>
                    <td className="last-seen">{shortTime(r.created_at)}</td>
                    <td>
                      <code>{r.backup_id.slice(0, 8)}</code>
                    </td>
                    <td>
                      <span className={"status " + restoreTone[r.status]}>
                        <i />
                        {restoreLabel[r.status]}
                      </span>
                    </td>
                    <td className="last-seen">{r.detail || r.step || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
      {downloading && device && (
        <BackupDownloadModal
          device={device}
          backup={downloading}
          onClose={() => setDownloading(null)}
          onDone={(text) => {
            setDownloading(null);
            toast(text, "ok");
            onChanged();
          }}
        />
      )}
      {actionsFor && (
        <BottomSheet
          title={"Backup from " + shortTime(actionsFor.captured_at)}
          onClose={() => setActionsFor(null)}
        >
          <div className="ui-stack">
            {device && (
              <Button
                variant="secondary"
                icon={<Download size={15} />}
                onClick={() => {
                  setDownloading(actionsFor);
                  setActionsFor(null);
                }}
              >
                Download backup
              </Button>
            )}
            {device && (
              <Button
                variant="secondary"
                icon={<RotateCcw size={15} />}
                disabled={running || !!actionsFor.cannot_restore}
                onClick={() => {
                  setRestoring(actionsFor);
                  setActionsFor(null);
                }}
              >
                {actionsFor.cannot_restore ? "Restore blocked" : "Restore backup"}
              </Button>
            )}
            {actionsFor.cannot_restore && (
              <small className="muted">{actionsFor.cannot_restore}</small>
            )}
            <Button
              variant="danger"
              icon={<Trash2 size={15} />}
              disabled={busy || actionsFor.pinned}
              onClick={() => {
                const b = actionsFor;
                setActionsFor(null);
                void remove(b);
              }}
            >
              {actionsFor.pinned ? "Pinned for a firmware upgrade" : "Delete backup"}
            </Button>
          </div>
        </BottomSheet>
      )}
      {restoring && device && (
        <RestoreModal
          device={device}
          backup={restoring}
          onClose={() => setRestoring(null)}
          onStarted={(r) => {
            setRestoring(null);
            setRestores((prev) => [r, ...prev]);
            toast(
              "Restore started. The device will reboot; this page follows its progress.",
              "info",
            );
            onChanged();
          }}
        />
      )}
      {dialog}
    </div>
  );
}
