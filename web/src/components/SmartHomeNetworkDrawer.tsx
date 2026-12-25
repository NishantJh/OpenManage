import { useState } from "react";
import { ShieldCheck } from "lucide-react";
import { apiJSON } from "../api";
import type { SmartHomeApplyResult, SmartHomePreview } from "../types";
import {
  Button,
  Callout,
  Checkbox,
  Drawer,
  Field,
  SecretOnceCard,
  Select,
  StatusPill,
  TextInput,
} from "./ui";

export default function SmartHomeNetworkDrawer({
  existingSSIDs,
  onClose,
  onCreated,
}: {
  existingSSIDs: string[];
  onClose: () => void;
  onCreated: () => void;
}) {
  const [mode, setMode] = useState<"create" | "apply_existing">("create");
  const [ssid, setSSID] = useState("");
  const [network, setNetwork] = useState("lan");
  const [preview, setPreview] = useState<SmartHomePreview | null>(null);
  const [ack, setAck] = useState(false);
  const [stopOtherBands, setStopOtherBands] = useState(false);
  const [result, setResult] = useState<SmartHomeApplyResult | null>(null);
  const [savedPass, setSavedPass] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  async function runPreview() {
    setBusy("preview");
    setError("");
    setPreview(null);
    setResult(null);
    setAck(false);
    try {
      const p = await apiJSON<SmartHomePreview>(
        "/api/wifi/smart-home/preview",
        "POST",
        { mode, ssid: ssid.trim(), network: network.trim() || "lan" },
        "Could not prepare smart-home network preview",
      );
      setPreview(p);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not prepare smart-home network preview");
    } finally {
      setBusy("");
    }
  }

  async function applyPreset() {
    if (!preview) return;
    setBusy("apply");
    setError("");
    try {
      const res = await apiJSON<SmartHomeApplyResult>(
        "/api/wifi/smart-home/apply",
        "POST",
        {
          mode: preview.mode,
          ssid: preview.ssid,
          network: preview.network,
          acknowledge_reconnect: ack,
          disable_other_bands: stopOtherBands,
        },
        "Could not apply smart-home Wi-Fi preset",
      );
      setResult(res);
      setSavedPass(!res.generated_password);
      onCreated();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply smart-home Wi-Fi preset");
    } finally {
      setBusy("");
    }
  }

  const canClose = !result?.generated_password || savedPass;

  return (
    <Drawer
      title="Add smart-home Wi-Fi network"
      onClose={() => {
        if (canClose) onClose();
      }}
      footer={
        result ? (
          <Button variant="primary" disabled={!canClose} onClick={onClose}>
            Done
          </Button>
        ) : preview ? (
          <Button
            busy={busy === "apply"}
            variant="primary"
            disabled={!ack || busy !== ""}
            onClick={() => applyPreset()}
          >
            {busy === "apply" ? "Applying to APs…" : "Apply smart-home network"}
          </Button>
        ) : (
          <Button
            busy={busy === "preview"}
            variant="primary"
            disabled={!ssid.trim() || busy !== ""}
            onClick={() => runPreview()}
          >
            {busy === "preview" ? "Checking APs…" : "Preview changes"}
          </Button>
        )
      }
    >
      <div className="ui-stack">
        {error && <Callout tone="error">{error}</Callout>}

        {!result ? (
          <>
            <p className="muted">
              Smart-home plugs, bulbs, and sensors often drop on WPA3 or fast roaming. This preset
              creates a dedicated 2.4 GHz network with WPA2, PMF optional, fast roaming off, and
              DTIM 3, while leaving your main network untouched.
            </p>
            <div className="wifi-net-chips">
              <StatusPill tone="info" dot={false}>
                2.4 GHz only
              </StatusPill>
              <StatusPill tone="info" dot={false}>
                WPA2 (PMF optional)
              </StatusPill>
              <StatusPill tone="mute" dot={false}>
                802.11r / v off · DTIM 3
              </StatusPill>
              <StatusPill tone="ok" dot={false}>
                Roaming kept off
              </StatusPill>
            </div>

            <Field label="Setup mode">
              <Select
                ariaLabel="Smart-home setup mode"
                value={mode}
                disabled={busy !== ""}
                onChange={(v) => {
                  const m = v === "apply_existing" ? "apply_existing" : "create";
                  setMode(m);
                  setPreview(null);
                  setSSID(m === "apply_existing" ? (existingSSIDs[0] ?? "") : "");
                }}
                options={[
                  { value: "create", label: "Create a new 2.4 GHz network (recommended)" },
                  ...(existingSSIDs.length > 0
                    ? [
                        {
                          value: "apply_existing",
                          label: "Apply preset to an existing non-main network",
                        },
                      ]
                    : []),
                ]}
              />
            </Field>

            {mode === "create" ? (
              <div className="ui-controls-row">
                <Field label="Smart-home SSID">
                  <TextInput
                    value={ssid}
                    disabled={busy !== ""}
                    placeholder="e.g. Home-IoT"
                    maxLength={32}
                    onChange={(v) => {
                      setSSID(v);
                      setPreview(null);
                    }}
                  />
                </Field>
                <Field label="Bridge / interface" help="Defaults to lan (use iot if VLANs exist).">
                  <TextInput
                    value={network}
                    disabled={busy !== ""}
                    maxLength={32}
                    onChange={(v) => {
                      setNetwork(v);
                      setPreview(null);
                    }}
                  />
                </Field>
              </div>
            ) : (
              <Field label="Existing non-main SSID">
                <Select
                  ariaLabel="Existing SSID"
                  value={ssid}
                  disabled={busy !== ""}
                  onChange={(v) => {
                    setSSID(v);
                    setPreview(null);
                  }}
                  options={existingSSIDs.map((s) => ({ value: s, label: s }))}
                />
              </Field>
            )}

            {preview && (
              <div className="ui-stack">
                {preview.warnings.map((w) => (
                  <Callout key={w} tone="warn">
                    {w}
                  </Callout>
                ))}
                <b>
                  Plan preview ({preview.devices.length} AP{preview.devices.length === 1 ? "" : "s"}
                  )
                </b>
                {preview.devices.map((d) => (
                  <small key={d.device_id} className="muted">
                    <b>{d.device_name}:</b> {d.summary}
                  </small>
                ))}
                {preview.devices.some((d) => (d.disable_5g?.length ?? 0) > 0) && (
                  <Checkbox
                    checked={stopOtherBands}
                    onChange={setStopOtherBands}
                    disabled={busy !== ""}
                    label="Stop the 5/6 GHz copy of this network."
                    help="Devices on 5/6 GHz reconnect on 2.4 GHz. Left on, the 5/6 GHz copy is not touched."
                  />
                )}
                <Checkbox
                  checked={ack}
                  onChange={setAck}
                  disabled={busy !== ""}
                  label="Access points restart Wi-Fi briefly and connected devices rejoin."
                  help="One access point at a time. If one does not confirm, it is put back and the rest are left untouched."
                />
              </div>
            )}
          </>
        ) : (
          (() => {
            const anyOK = result.devices.some((d) => d.status === "ok");
            return (
              <div className="ui-stack">
                <Callout tone={anyOK ? "ok" : "error"} icon={<ShieldCheck size={14} />}>
                  {anyOK ? (
                    <>
                      Smart-home preset applied for <b>{result.ssid}</b> and added to &quot;Never
                      add roaming&quot;.
                    </>
                  ) : (
                    <>
                      Could not apply the smart-home preset on any access point for{" "}
                      <b>{result.ssid}</b>.
                    </>
                  )}
                </Callout>
                {result.generated_password && (
                  <>
                    <b>Generated Wi-Fi password (shown once)</b>
                    <SecretOnceCard
                      value={result.generated_password}
                      saved={savedPass}
                      onSaved={setSavedPass}
                      savedLabel="I saved the smart-home Wi-Fi password"
                    />
                  </>
                )}
                {result.devices.map((d) => (
                  <small key={d.device_id} className="muted">
                    <b>{d.device_name}:</b> {d.status.replace("_", " ")} — {d.detail}
                  </small>
                ))}
              </div>
            );
          })()
        )}
      </div>
    </Drawer>
  );
}
