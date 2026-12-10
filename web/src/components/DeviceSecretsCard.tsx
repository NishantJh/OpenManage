import { useCallback, useEffect, useMemo, useState } from "react";
import { KeyRound } from "lucide-react";
import { apiJSON } from "../api";
import { startPoll } from "../useApi";
import type { DeviceSettings } from "../types";
import { Button, Callout, Card, Checkbox, Field, Select, TextInput } from "./ui";
import { listSecretTargets, validSecretInput } from "./deviceSecretsHelpers";

type SecretChange = {
  id: number;
  config: string;
  section: string;
  option: string;
  status: "previewed" | "applying" | "applied" | "rolled_back" | "failed" | "expired";
  detail: string;
  created_at: string;
};

const statusText: Record<string, string> = {
  previewed: "Waiting for confirmation",
  applying: "Applying…",
  applied: "Applied",
  rolled_back: "Rolled back",
  failed: "Failed",
  expired: "Expired",
};

// Settings > System card (settings L5): replace one device secret (PPPoE or WireGuard keys,
// dynamic DNS, web certificate key, SNMP community, roaming keys). The value is typed into a
// masked box, sent once, sealed on the server, and never shown again. Wi-Fi passphrases have
// their own card. Shown in both Simple and Expert mode; Simple uses plainer words.
export default function DeviceSecretsCard({
  deviceId,
  deviceName,
  settings,
  simple = false,
  wireguardOnly = false,
  onChanged,
}: {
  deviceId: string;
  deviceName: string;
  settings: DeviceSettings | null;
  simple?: boolean;
  // WireGuard page: show only the tunnel and peer keys, and offer "Make a key".
  wireguardOnly?: boolean;
  onChanged?: () => void;
}) {
  const targets = useMemo(
    () =>
      listSecretTargets(settings).filter(
        (t) =>
          !wireguardOnly ||
          (t.config === "network" && (t.option === "private_key" || t.option === "preshared_key")),
      ),
    [settings, wireguardOnly],
  );
  const [publicKey, setPublicKey] = useState("");
  const [selected, setSelected] = useState("");
  const [value, setValue] = useState("");
  const [change, setChange] = useState<SecretChange | null>(null);
  const [needDisconnect, setNeedDisconnect] = useState(false);
  const [ack, setAck] = useState(false);
  const [confirmName, setConfirmName] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [history, setHistory] = useState<SecretChange[]>([]);
  const target = targets.find((t) => t.key === selected) ?? targets[0];

  const loadHistory = useCallback(async () => {
    try {
      setHistory(
        await apiJSON<SecretChange[]>(
          `/api/devices/${deviceId}/secrets`,
          "GET",
          undefined,
          "Could not load secret changes",
        ),
      );
    } catch {
      /* history is optional */
    }
  }, [deviceId]);
  useEffect(() => {
    void loadHistory();
  }, [loadHistory]);
  const applying = change?.status === "applying" || history[0]?.status === "applying";
  useEffect(() => {
    if (!applying) return;
    return startPoll(() => void loadHistory(), 3000);
  }, [applying, loadHistory]);

  function reset() {
    setPublicKey("");
    setValue("");
    setChange(null);
    setAck(false);
    setConfirmName("");
    setPassword("");
  }
  useEffect(() => {
    reset();
    setError("");
  }, [deviceId]);

  if (targets.length === 0 && history.length === 0) return null;

  const valid = target ? validSecretInput(target.config, target.option, value) : false;
  async function doPreview() {
    if (!target) return;
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<{
        change: SecretChange;
        acknowledge_disconnect_required: boolean;
      }>(
        `/api/devices/${deviceId}/secrets`,
        "POST",
        { config: target.config, section: target.section, option: target.option, value },
        "Could not preview the secret change",
      );
      setChange(r.change);
      setNeedDisconnect(r.acknowledge_disconnect_required);
      setValue(""); // the server holds it sealed; the browser keeps nothing
      await loadHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the secret change");
    } finally {
      setBusy(false);
    }
  }
  async function makeKey() {
    if (!target) return;
    setBusy(true);
    setError("");
    try {
      const r = await apiJSON<{
        change: SecretChange;
        acknowledge_disconnect_required: boolean;
        public_key: string;
      }>(
        `/api/devices/${deviceId}/wireguard/key`,
        "POST",
        { section: target.section },
        "Could not make a key",
      );
      setChange(r.change);
      setNeedDisconnect(r.acknowledge_disconnect_required);
      setPublicKey(r.public_key);
      await loadHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not make a key");
    } finally {
      setBusy(false);
    }
  }
  async function doApply() {
    if (!change || !target) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        `/api/devices/${deviceId}/secrets/${change.id}/apply`,
        "POST",
        {
          acknowledge_disconnect: ack,
          confirm_name: confirmName,
          admin_password: password,
        },
        "Could not apply the secret change",
      );
      setChange({ ...change, status: "applying" });
      setPassword("");
      onChanged?.();
      await loadHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the secret change");
    } finally {
      setBusy(false);
    }
  }
  const latest = history[0];
  const canApply =
    change?.status === "previewed" &&
    confirmName === deviceName &&
    (!needDisconnect || ack) &&
    (!target?.needsPassword || password !== "");
  return (
    <Card
      icon={<KeyRound size={16} />}
      tone="violet"
      title={
        wireguardOnly ? "WireGuard keys" : simple ? "Change a saved password" : "Device secrets"
      }
      subtitle={
        wireguardOnly
          ? "Make a new private key for a tunnel here, or paste your own. The private key is sealed on the server and never shown; only the public key is, and that is what the other end needs."
          : simple
            ? "Replace a password or key stored on this device. It is hidden once you save it, and the change rolls back by itself if the device stops answering."
            : "Replace one sealed secret (PPPoE, WireGuard, DDNS, certificate key, SNMP, roaming keys) with a backup and the 60 second rollback. The value is never stored in change history. Wi-Fi passphrases are on the Wi-Fi page."
      }
    >
      {error && <Callout tone="error">{error}</Callout>}
      {targets.length === 0 ? (
        <p className="muted">This device has no secret OpenManage can change.</p>
      ) : (
        <>
          <div className="ui-controls-row">
            <Select
              label="Secret"
              value={target?.key ?? ""}
              onChange={(v) => {
                setSelected(v);
                reset();
              }}
              disabled={busy}
              options={targets.map((t) => ({ value: t.key, label: t.label }))}
            />
            <Field label="New value" help="Printable characters only. It is hidden after you save.">
              <TextInput
                type="password"
                autoComplete="new-password"
                placeholder="Type the new value"
                value={value}
                maxLength={512}
                onChange={setValue}
                disabled={busy || change?.status === "applying"}
              />
            </Field>
            <Button onClick={() => void doPreview()} busy={busy} disabled={!valid}>
              Preview change
            </Button>
            {target?.config === "network" && target.option === "private_key" && (
              <Button variant="secondary" onClick={() => void makeKey()} busy={busy}>
                Make a key
              </Button>
            )}
          </div>
          {publicKey && (
            <Callout tone="info">
              Public key for the other end (not a secret): <code>{publicKey}</code>
            </Callout>
          )}
          {change && change.status !== "applying" && (
            <Callout tone="info">
              <div>
                <b>{target?.label}</b> · {statusText[change.status] ?? change.status}
              </div>
              {change.status === "previewed" && (
                <>
                  <Field label={`Type the device name (${deviceName}) to confirm`}>
                    <TextInput value={confirmName} onChange={setConfirmName} disabled={busy} />
                  </Field>
                  {target?.needsPassword && (
                    <Field label="Your OpenManage password">
                      <TextInput
                        type="password"
                        autoComplete="current-password"
                        value={password}
                        onChange={setPassword}
                        disabled={busy}
                      />
                    </Field>
                  )}
                  {needDisconnect && (
                    <Checkbox
                      checked={ack}
                      onChange={setAck}
                      label="I understand this can disconnect clients until they use the new value."
                    />
                  )}
                  <div className="tools">
                    <Button
                      variant="primary"
                      onClick={() => void doApply()}
                      busy={busy}
                      disabled={!canApply}
                    >
                      Apply change
                    </Button>
                    <Button variant="secondary" onClick={reset} disabled={busy}>
                      Cancel
                    </Button>
                  </div>
                </>
              )}
            </Callout>
          )}
          {latest && (
            <div className="muted">
              Last change: {latest.config}.{latest.option} · {statusText[latest.status]}
              {latest.detail ? ": " + latest.detail : ""}
            </div>
          )}
        </>
      )}
    </Card>
  );
}
