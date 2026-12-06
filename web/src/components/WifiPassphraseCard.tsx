import { useCallback, useEffect, useState } from "react";
import { startPoll } from "../useApi";
import { KeyRound } from "lucide-react";
import { apiJSON } from "../api";
import type { RoamingReport, WifiSecretChange } from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Field,
  SecretReveal,
  Select,
  TextInput,
  useAutoClear,
} from "./ui";

type Option = {
  key: string;
  label: string;
  deviceID: string;
  section: string;
  ssid: string;
  band: string;
  encryption: string;
};

export default function WifiPassphraseCard({
  onChanged,
  ssid,
  bare = false,
}: {
  onChanged?: () => void;
  // ssid: only this network's access points; bare: no card, for the network card (UX7).
  ssid?: string;
  bare?: boolean;
}) {
  const [options, setOptions] = useState<Option[]>([]),
    [selected, setSelected] = useState("");
  const [passphrase, setPassphrase] = useState(""),
    [preview, setPreview] = useState<WifiSecretChange | null>(null),
    [generated, setGenerated] = useState("");
  const [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const [history, setHistory] = useState<WifiSecretChange[]>([]);
  useAutoClear(Boolean(notice), () => setNotice(""));
  const load = useCallback(async () => {
    try {
      const r = await apiJSON<RoamingReport>(
        "/api/wifi/roaming-check",
        "GET",
        undefined,
        "Could not list Wi-Fi networks",
      );
      const opts: Option[] = [];
      for (const n of r.networks)
        if (!ssid || n.ssid === ssid)
          for (const m of n.members)
            if (!m.disabled)
              opts.push({
                key: m.device_id + "|" + m.section,
                label: n.ssid + " · " + m.device_name + (m.band ? " (" + m.band + ")" : ""),
                deviceID: m.device_id,
                section: m.section,
                ssid: n.ssid,
                band: m.band,
                encryption: m.encryption,
              });
      setOptions(opts);
      setSelected((s) => s || opts[0]?.key || "");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not list Wi-Fi networks");
    }
  }, [ssid]);
  const option = options.find((o) => o.key === selected);
  const selectedDeviceID = option?.deviceID ?? "";
  const loadHistory = useCallback(async () => {
    if (!selectedDeviceID) {
      setHistory([]);
      return;
    }
    try {
      setHistory(
        await apiJSON<WifiSecretChange[]>(
          "/api/devices/" + selectedDeviceID + "/wifi-secret",
          "GET",
          undefined,
          "Could not load passphrase changes",
        ),
      );
    } catch {
      /* history is optional */
    }
  }, [selectedDeviceID]);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    setHistory([]);
    void loadHistory();
  }, [loadHistory]);
  useEffect(() => {
    if (!preview || preview.status !== "applying") return;
    return startPoll(() => void loadHistory(), 3000);
  }, [preview?.id, preview?.status, loadHistory]);
  const loadKey = useCallback(async () => {
    if (!option) throw new Error("No network chosen");
    const r = await apiJSON<{ key: string }>(
      "/api/devices/" + option.deviceID + "/wifi/" + encodeURIComponent(option.section) + "/reveal",
      "POST",
      {},
      "Could not read the password",
    );
    return r.key;
  }, [option?.deviceID, option?.section]);
  async function doPreview() {
    if (!option) return;
    setBusy(true);
    setError("");
    setNotice("");
    setGenerated("");
    setAck(false);
    setPreview(null);
    try {
      const r = await apiJSON<{ change: WifiSecretChange; passphrase?: string; warning: string }>(
        "/api/devices/" + option.deviceID + "/wifi-secret",
        "POST",
        { section: option.section, passphrase },
        "Could not preview the passphrase change",
      );
      setPreview(r.change);
      if (r.passphrase) setGenerated(r.passphrase);
      setNotice(r.warning);
      setPassphrase("");
      await loadHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the passphrase change");
    } finally {
      setBusy(false);
    }
  }
  async function doApply() {
    if (!option || !preview) return;
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + option.deviceID + "/wifi-secret/" + preview.id + "/apply",
        "POST",
        { acknowledge_disconnect: ack },
        "Could not apply the passphrase change",
      );
      setPreview({ ...preview, status: "applying" });
      setAck(false);
      onChanged?.();
      await loadHistory();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the passphrase change");
    } finally {
      setBusy(false);
    }
  }
  const latest = history[0];
  const content = (
    <>
      {error && <Callout tone="error">{error}</Callout>}
      {notice && <Callout tone="info">{notice}</Callout>}
      {options.length === 0 ? (
        <p className="muted">No access-point network is known yet. Capture a snapshot first.</p>
      ) : (
        <>
          <div className="ui-controls-row">
            <Select
              label="Network"
              value={selected}
              onChange={(v) => {
                setSelected(v);
                setPreview(null);
                setGenerated("");
                setNotice("");
              }}
              disabled={busy}
              options={options.map((o) => ({ value: o.key, label: o.label }))}
            />
            <Field
              label="New passphrase"
              help="8 to 63 printable characters. Leave it blank to generate a strong passphrase shown once."
            >
              <TextInput
                placeholder="Leave blank to generate"
                value={passphrase}
                maxLength={63}
                onChange={setPassphrase}
                disabled={busy}
              />
            </Field>
            <Button onClick={() => void doPreview()} busy={busy} disabled={!option}>
              Preview change
            </Button>
          </div>
          {option && !["", "none", "owe"].includes(option.encryption) && (
            <SecretReveal label="Current password" load={loadKey} resetKey={option.key} />
          )}
          {generated && (
            <div className="wifi-secret-once">
              <b>Copy this passphrase now. It is not shown again.</b>
              <code>{generated}</code>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => void navigator.clipboard?.writeText(generated)}
              >
                Copy
              </Button>
            </div>
          )}
          {preview && (
            <Callout tone="info">
              <div>
                <b>{preview.ssid}</b> · {preview.section} · {preview.status}
              </div>
              <Checkbox
                checked={ack}
                onChange={setAck}
                label="I understand this network's clients disconnect and must use the new passphrase."
              />
              <div className="tools">
                <Button
                  variant="primary"
                  onClick={() => void doApply()}
                  busy={busy}
                  disabled={!ack || preview.status !== "previewed"}
                >
                  Apply passphrase
                </Button>
              </div>
            </Callout>
          )}
          {latest && (
            <div className="muted">
              Last change: {latest.ssid} · {latest.status}
              {latest.detail ? ": " + latest.detail : ""}
            </div>
          )}
        </>
      )}
    </>
  );
  return bare ? (
    <div className="wifi-pass-bare">{content}</div>
  ) : (
    <Card
      icon={<KeyRound size={16} />}
      tone="violet"
      title="Wi-Fi passphrase"
      subtitle="Change one network's personal passphrase with a backup and the 60 second rollback. The passphrase is never stored in change history."
    >
      {content}
    </Card>
  );
}
