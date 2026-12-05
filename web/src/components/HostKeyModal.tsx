import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { Device } from "../types";
import { Button, Modal } from "./ui";
import { askAdminPassword } from "./AdminPasswordPrompt";

type Status = { pinned: string; observed: string; changed: boolean };

// Shown when a check meets a device whose SSH identity changed (reflash, reset, new install).
// The new key is only saved after the administrator sees both keys and confirms with a password.
export default function HostKeyModal({
  device,
  onClose,
  onAccepted,
  onReconnect,
}: {
  device: Device;
  onClose: () => void;
  onAccepted: () => void;
  onReconnect: () => void;
}) {
  const [status, setStatus] = useState<Status | null>(null),
    [error, setError] = useState(""),
    [lostKey, setLostKey] = useState(false),
    [busy, setBusy] = useState(true),
    base = "/api/devices/" + encodeURIComponent(device.id) + "/host-key";
  const read = async () => {
    setBusy(true);
    setError("");
    try {
      setStatus(await apiJSON<Status>(base, "POST", undefined, "Could not read the device's key"));
    } catch (e) {
      setStatus(null);
      setError(e instanceof Error ? e.message : "Could not read the device's key");
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    void read();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [device.id]);
  const accept = async () => {
    if (!status) return;
    const admin_password = await askAdminPassword(
      "Saving a new key trusts whatever answers at " + device.address + " from now on.",
    );
    if (!admin_password) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        base + "/accept",
        "POST",
        { fingerprint: status.observed, admin_password },
        "Could not save the new key",
      );
      onAccepted();
    } catch (e) {
      setLostKey((e as { code?: string }).code === "login_key_rejected");
      setError(e instanceof Error ? e.message : "Could not save the new key");
      setBusy(false);
    }
  };
  return (
    <Modal
      title="This device has a new identity"
      subtitle={device.name + " · " + device.address}
      onClose={onClose}
    >
      <p>
        OpenManage saved this device's SSH key when you added it. The device now shows a different
        one. That is normal after a reflash, a factory reset or a new install. If you did not do any
        of those, something else may be answering at this address, so do not accept it.
      </p>
      {status && !status.changed && <p>The key matches again. You can run the check now.</p>}
      {status && status.changed && (
        <dl className="health-detail">
          <div>
            <dt>Saved key</dt>
            <dd>
              <code>{status.pinned}</code>
            </dd>
          </div>
          <div>
            <dt>Key shown now</dt>
            <dd>
              <code>{status.observed}</code>
            </dd>
          </div>
        </dl>
      )}
      {error && (
        <p className="health-error" role="alert">
          {error}
        </p>
      )}
      <div className="modal-actions">
        {status?.changed && !lostKey && (
          <Button variant="primary" disabled={busy} onClick={() => void accept()}>
            Accept new key
          </Button>
        )}
        {status && !status.changed && (
          <Button variant="primary" onClick={onAccepted}>
            Run check
          </Button>
        )}
        {lostKey && (
          <Button variant="primary" onClick={onReconnect}>
            Connect device again
          </Button>
        )}
        {!status && !busy && (
          <Button disabled={busy} onClick={() => void read()}>
            Try again
          </Button>
        )}
        <Button variant="ghost" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Modal>
  );
}
