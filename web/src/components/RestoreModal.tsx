import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { RotateCcw } from "lucide-react";
import { apiFetch } from "../api";
import { Button, Callout, Checkbox, Field, FlowShell, TextInput, shortTime } from "./ui";
import { DeviceArt, artKind } from "./ui/DeviceArt";
import { backupLabel } from "./DeviceBackups";
import type { Device, DeviceBackup, DeviceRestore } from "../types";

// Restoring replaces the device's configuration and reboots it. The server enforces the
// real rules (same device and board, OpenManage's own access preserved); this dialog makes
// the consequences plain and asks for the device name and the administrator's password before anything is sent.
export default function RestoreModal({
  device,
  backup,
  onClose,
  onStarted,
}: {
  device: Device;
  backup: DeviceBackup;
  onClose: () => void;
  onStarted: (r: DeviceRestore) => void;
}) {
  const [confirmName, setConfirmName] = useState(""),
    [password, setPassword] = useState(""),
    [acceptRelease, setAcceptRelease] = useState(false),
    [needRelease, setNeedRelease] = useState(false),
    [releaseMsg, setReleaseMsg] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [blocked, setBlocked] = useState(Boolean(backup.cannot_restore));
  const [lanNew, setLanNew] = useState("");
  useEffect(() => {
    const ac = new AbortController();
    apiFetch(
      "/api/devices/" + device.id + "/backups/" + backup.id + "/restore-preview",
      "GET",
      undefined,
      { signal: ac.signal },
    )
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.address_differs) setLanNew(String(d.lan_address));
      })
      .catch(() => {});
    return () => ac.abort();
  }, [device.id, backup.id]);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await apiFetch(
        "/api/devices/" + device.id + "/backups/" + backup.id + "/restore",
        "POST",
        { confirm_name: confirmName, password, accept_release_mismatch: acceptRelease },
      );
      const data = await r.json().catch(() => ({}));
      if (!r.ok) {
        if (data.code === "release_mismatch") {
          setNeedRelease(true);
          setReleaseMsg(data.error || "");
          return;
        }
        if (
          [
            "board_unknown",
            "board_mismatch",
            "hardware_mismatch",
            "lockout_key",
            "lockout_host_key",
          ].includes(data.code)
        ) {
          setBlocked(true);
        }
        throw Error(data.error || "Could not start the restore");
      }
      onStarted(data as DeviceRestore);
    } catch (e) {
      setPassword("");
      setError(e instanceof Error ? e.message : "Could not start the restore");
    } finally {
      setBusy(false);
    }
  }
  const ready =
    !blocked && confirmName === device.name && password !== "" && (!needRelease || acceptRelease);
  return (
    <FlowShell
      eyebrow="RESTORE"
      title="Restore this backup"
      subtitle={
        <>
          {device.name} · backup from {shortTime(backup.captured_at)}
          {backup.release ? " · " + backup.release : ""}
        </>
      }
      art={<DeviceArt kind={artKind(device.role, device.model)} state="attention" size={72} />}
      short
      steps={["Read what happens", "Confirm and restore"]}
      step={confirmName || password ? 2 : 1}
      dirty={Boolean(confirmName || password)}
      onClose={onClose}
      onSubmit={submit}
      className="restore-modal"
    >
      <div className="restore-summary">
        <b>Restore point: {backupLabel(backup)}</b>
        <div>
          Taken {shortTime(backup.captured_at)}
          {backup.release ? " on " + backup.release : ""}
          {backup.release && device.firmware && !device.firmware.includes(backup.release)
            ? " (the device runs " + device.firmware + " now)"
            : ""}
          . The device goes back to its configuration from that time. Changes made since are lost.
        </div>
      </div>
      <div className="warning backup-warning">
        <ul>
          <li>
            The device's configuration is replaced by this backup and the device <b>reboots</b>. It
            is offline for a few minutes.
          </li>
          <li>
            The device's root password, SSH keys and Wi-Fi passphrases go back to what they were at
            that time. An older backup may still hold a password or key you have since changed.
          </li>
          <li>
            If the backup has a different IP address or SSH port, the device may come back where
            OpenManage cannot reach it.
          </li>
          <li>OpenManage refuses a backup that would lock it out of the device.</li>
        </ul>
      </div>
      {needRelease && (
        <div className="warning backup-warning">
          {releaseMsg ||
            "This backup was taken on a different OpenWrt release than the device is running."}{" "}
          Old settings can misbehave on a newer release.
          <Checkbox
            checked={acceptRelease}
            onChange={setAcceptRelease}
            label="I understand and want to restore anyway"
          />
        </div>
      )}
      <Field
        label={
          <>
            Type <code>{device.name}</code> to confirm
          </>
        }
      >
        <TextInput
          autoFocus
          required
          autoComplete="off"
          value={confirmName}
          onChange={setConfirmName}
        />
      </Field>
      <Field label="Your password" help="Restoring is recorded in the audit log.">
        <TextInput
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={setPassword}
        />
      </Field>
      {lanNew && (
        <Callout tone="warn" title="The address changes">
          This backup sets the device to {lanNew}, not {device.address}. After the restore the
          device comes back at {lanNew}, and OpenManage may lose it until you update the address.
        </Callout>
      )}
      {backup.cannot_restore && !error && <Callout tone="error">{backup.cannot_restore}</Callout>}
      {error && <Callout tone="error">{error}</Callout>}
      <div className="modal-actions">
        <Button variant="secondary" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" type="submit" disabled={busy || !ready}>
          {busy ? (
            "Starting…"
          ) : (
            <>
              <RotateCcw size={15} /> Restore and reboot
            </>
          )}
        </Button>
      </div>
    </FlowShell>
  );
}
