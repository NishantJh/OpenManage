import { Callout, shortTime } from "./ui";
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Download } from "lucide-react";
import { apiFetch } from "../api";
import type { Device, DeviceBackup } from "../types";
import { Button, Field, TextInput, useDialog } from "./ui";

// A backup archive is root-equivalent for the device (it holds its password hashes, keys and
// Wi-Fi passphrases), so the administrator re-enters their password for every download.
// The password travels in the POST body only.
export default function BackupDownloadModal({
  device,
  backup,
  onClose,
  onDone,
}: {
  device: Device;
  backup: DeviceBackup;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const [password, setPassword] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const titleId = useId(),
    dialogRef = useDialog<HTMLFormElement>(onClose);
  const insecure = !window.isSecureContext,
    abort = useRef<AbortController | null>(null);
  useEffect(() => () => abort.current?.abort(), []);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const r = await apiFetch(
        "/api/devices/" + device.id + "/backups/" + backup.id + "/download",
        "POST",
        { password },
        { signal: (abort.current = new AbortController()).signal },
      );
      if (!r.ok) {
        const data = await r.json().catch(() => ({}));
        throw Error(data.error || "Could not download the backup");
      }
      const url = URL.createObjectURL(await r.blob()),
        a = document.createElement("a");
      a.href = url;
      a.download =
        "openmanage-backup-" +
        device.name.replace(/[^A-Za-z0-9._-]+/g, "_") +
        "-" +
        backup.captured_at.slice(0, 10) +
        ".tar.gz";
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 30000);
      onDone(
        "Backup downloaded. Keep the file private: anyone holding it can read this device's passwords and keys.",
      );
    } catch (e) {
      if (abort.current?.signal.aborted) return;
      setError(e instanceof Error ? e.message : "Could not download the backup");
    } finally {
      setBusy(false);
      setPassword("");
    }
  }
  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <form
        ref={dialogRef}
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        onSubmit={submit}
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">BACKUP</div>
            <h2 id={titleId}>Download backup</h2>
            <p>
              {device.name} · {shortTime(backup.captured_at)}
            </p>
          </div>
          <button type="button" className="close" aria-label="Close" onClick={onClose}>
            ×
          </button>
        </div>
        <Callout tone="warn">
          This file contains the device's root password hash, SSH keys and Wi-Fi passphrases. Store
          it like a password manager export, and do not email or share it.
        </Callout>
        {insecure && (
          <Callout tone="warn">
            You are on plain HTTP, so the file and your password cross the network unencrypted. Use
            HTTPS or a trusted network before downloading.
          </Callout>
        )}
        <Field label="Your password" help="The download is recorded in the audit log.">
          <TextInput
            type="password"
            autoComplete="current-password"
            required
            autoFocus
            value={password}
            onChange={setPassword}
          />
        </Field>
        {error && <Callout tone="error">{error}</Callout>}
        <div className="modal-actions">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button busy={busy} variant="primary" type="submit" disabled={busy || !password}>
            {busy ? (
              "Preparing…"
            ) : (
              <>
                <Download size={15} /> Download
              </>
            )}
          </Button>
        </div>
      </form>
    </div>
  );
}
