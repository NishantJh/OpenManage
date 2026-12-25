import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, KeyRound, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type { DeviceAccess, DevicePasswordResult } from "../types";
import {
  Button,
  Callout,
  Card,
  ListRow,
  SecretOnceCard,
  StatusPill,
  TextArea,
  TextInput,
  useConfirm,
} from "./ui";
import { ACCESS_WORDS as W, shortFingerprint } from "./deviceAccessWords";

// Settings > Access (L11, docs/dev/settings-full.md 5.7): SSH keys and the device password.
// Admin only. Every change asks for the signed-in user's password. Keys are shown by
// fingerprint; the device password is made by OpenManage, shown once and never stored.
export default function DeviceAccessCard({
  deviceId,
  deviceName,
  simple,
}: {
  deviceId: string;
  deviceName: string;
  simple: boolean;
}) {
  const { confirm, dialog } = useConfirm();
  const [access, setAccess] = useState<DeviceAccess | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [newKey, setNewKey] = useState("");
  const [pw, setPw] = useState("");
  const [confirmName, setConfirmName] = useState("");
  const [shown, setShown] = useState<DevicePasswordResult | null>(null);
  const [saved, setSaved] = useState(false);

  const load = useCallback(async () => {
    setError("");
    try {
      let next = await apiJSON<DeviceAccess>(
        `/api/devices/${deviceId}/access`,
        "GET",
        undefined,
        "Could not read this device's access settings",
      );
      // The page reads the store; the first time (or on Refresh) ask the device once.
      if (!next.known) {
        next = await apiJSON<DeviceAccess>(
          `/api/devices/${deviceId}/access/refresh`,
          "POST",
          undefined,
          "Could not read this device's access settings",
        );
      }
      setAccess(next);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read this device's access settings");
    }
  }, [deviceId]);

  useEffect(() => {
    setShown(null);
    setSaved(false);
    setNotice("");
    setPw("");
    void load();
  }, [load]);

  async function run(fn: () => Promise<void>, needsPassword = true) {
    if (needsPassword && !pw) {
      setError(`Type ${W.yourPassword.toLowerCase()} first.`);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await fn();
    } catch (e) {
      setError(e instanceof Error ? e.message : "That did not work");
    } finally {
      setPw("");
      setBusy(false);
    }
  }

  const addKey = () =>
    run(async () => {
      const next = await apiJSON<DeviceAccess>(
        `/api/devices/${deviceId}/ssh-keys`,
        "POST",
        { public_key: newKey.trim(), password: pw },
        "Could not add the key",
      );
      setAccess(next);
      setNewKey("");
      setNotice("Key added.");
    });

  const removeKey = async (fingerprint: string) => {
    if (
      !(await confirm({
        title: "Remove this key?",
        body: W.removeConfirm,
        confirmLabel: "Remove key",
        danger: true,
      }))
    )
      return;
    void run(async () => {
      const next = await apiJSON<DeviceAccess>(
        `/api/devices/${deviceId}/ssh-keys/remove`,
        "POST",
        { fingerprint },
        "Could not remove the key",
      );
      setAccess(next);
      setNotice("Key removed.");
    }, false);
  };

  const changePassword = () =>
    run(async () => {
      const res = await apiJSON<DevicePasswordResult>(
        `/api/devices/${deviceId}/device-password`,
        "POST",
        { password: pw, confirm_name: confirmName },
        "Could not change the device password",
      );
      setShown(res);
      setSaved(false);
      setConfirmName("");
      // A warning means the read-back failed, so keep the damaged notice until a refresh.
      setAccess((a) =>
        a
          ? {
              ...a,
              password_set: true,
              password_file_damaged: !!res.warning && a.password_file_damaged,
            }
          : a,
      );
    });

  return (
    <Card
      collapsible={{ id: "device-access" }}
      icon={<KeyRound size={18} />}
      title="Sign-in keys and password"
      tone="indigo"
      subtitle="Who can sign in to this device. OpenManage never loses its own access."
    >
      {error && (
        <Callout tone="error" icon={<AlertTriangle size={16} />}>
          {error}
        </Callout>
      )}
      {notice && (
        <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
          {notice}
        </Callout>
      )}

      {(newKey.trim() !== "" || confirmName !== "") && (
        <TextInput
          type="password"
          label={W.yourPassword}
          value={pw}
          onChange={setPw}
          autoComplete="current-password"
          help="Asked only when you add a key or make a new password."
        />
      )}

      <h4>{W.passwordTitle}</h4>
      <p className="muted">
        {access?.password_set === undefined
          ? W.passwordHelp
          : access.password_file_damaged
            ? W.passwordHelp
            : `${access.password_set ? W.passwordSet : W.passwordNone} ${W.passwordHelp}`}
      </p>
      {access?.password_file_damaged && (
        <Callout tone="warn" title={W.damagedTitle} className="access-damaged">
          {W.damagedText}
        </Callout>
      )}
      {shown ? (
        <>
          <SecretOnceCard
            value={shown.password}
            saved={saved}
            onSaved={setSaved}
            savedLabel={W.saved}
          />
          {shown.warning && <Callout tone="warn">{shown.warning}</Callout>}
          <Button variant="secondary" disabled={!saved} onClick={() => setShown(null)}>
            Done
          </Button>
        </>
      ) : (
        <>
          <TextInput
            label={W.typeName}
            value={confirmName}
            onChange={setConfirmName}
            placeholder={deviceName}
          />
          <Button
            variant="secondary"
            disabled={busy || confirmName !== deviceName}
            onClick={() => void changePassword()}
          >
            Make a new password
          </Button>
        </>
      )}

      {!simple && (
        <>
          <h4>{W.keysTitle}</h4>
          <p className="muted">{W.keysSubtitle}</p>
          {access && access.keys.length === 0 && <p className="muted">No keys are set up.</p>}
          {access?.keys.map((k) => (
            <ListRow
              key={k.fingerprint}
              title={k.comment || k.type}
              subtitle={`${k.type} · ${shortFingerprint(k.fingerprint)}`}
              action={
                k.openmanage ? (
                  <StatusPill tone="ok">{W.ownKey}</StatusPill>
                ) : (
                  <Button
                    variant="secondary"
                    icon={<Trash2 size={15} />}
                    disabled={busy}
                    onClick={() => removeKey(k.fingerprint)}
                  >
                    Remove
                  </Button>
                )
              }
            />
          ))}
          {access && access.unreadable > 0 && (
            <p className="muted">
              {access.unreadable} line(s) in the key list could not be read and are left alone.
            </p>
          )}
          <TextArea
            label={W.addTitle}
            help={W.addHelp}
            value={newKey}
            onChange={setNewKey}
            rows={3}
          />
          <Button
            variant="secondary"
            disabled={busy || !newKey.trim()}
            onClick={() => void addKey()}
          >
            Add key
          </Button>
        </>
      )}
      {dialog}
    </Card>
  );
}
