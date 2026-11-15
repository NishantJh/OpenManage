import { AlertTriangle, Copy, ShieldCheck, Wifi } from "lucide-react";
import { Checkbox, Field, Segmented, TextInput } from "./ui";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { apiFetch } from "../api";
import type { Device, RadiusStatus } from "../types";
import { enrollGuidance, looksEnrollable } from "../guidance";
import RadiusSetupSteps, { wideModal } from "./RadiusSetupSteps";

type Err = { message: string; code?: string };
const insecurePage =
  typeof location !== "undefined" &&
  location.protocol === "http:" &&
  !["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
const wizardGuidance: Record<string, string> = {
  ...enrollGuidance,
  ssh_password_rejected:
    "Check the username and the device's root password. It is the password you use to sign in to LuCI.",
  no_root_password:
    "The device has no root password, so anyone on the network could sign in. Set one in LuCI (System → Administration), then try again.",
  key_install_failed:
    "The device accepted the password but would not store the key. Check that /etc/dropbear is writable and has free space.",
  host_key_mismatch:
    "The device's identity changed between the two steps. Start again, and only continue if you trust the network you are on.",
};

export default function AddApWizard({
  existing,
  onClose,
  onAdded,
  onAdvanced,
}: {
  existing?: Device | null;
  onClose: () => void;
  onAdded: (d: Device) => void;
  onAdvanced: () => void;
}) {
  const [step, setStep] = useState<1 | 2 | 3>(1),
    [radiusOn, setRadiusOn] = useState(false),
    [hadSecret, setHadSecret] = useState(false),
    [alsoRadius, setAlsoRadius] = useState(false),
    [added, setAdded] = useState<Device | null>(null),
    [secret, setSecret] = useState<string | null>(null),
    [copied, setCopied] = useState(false),
    [address, setAddress] = useState(existing?.address ?? ""),
    [fingerprint, setFingerprint] = useState(""),
    [name, setName] = useState(existing?.name ?? ""),
    [role, setRole] = useState<"access_point" | "router">(
      existing?.role === "router" ? "router" : "access_point",
    ),
    [dhcpHost, setDhcpHost] = useState(existing?.dhcp_host ?? false),
    [password, setPassword] = useState(""),
    [trusted, setTrusted] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState<Err | null>(null);
  // The option is offered only when the built-in RADIUS listener is on.
  useEffect(() => {
    apiFetch("/api/radius")
      .then((r) => (r.ok ? r.json() : null))
      .then((d: RadiusStatus | null) => {
        if (d?.enabled) setRadiusOn(true);
        if (existing && d?.clients?.some((c) => c.device_id === existing.id)) setHadSecret(true);
      })
      .catch(() => {});
  }, [existing]);
  async function post(path: string, body: unknown) {
    const r = await apiFetch(path, "POST", body);
    const data = await r.json().catch(() => ({}));
    return { ok: r.ok, data };
  }
  async function find(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const { ok, data } = await post("/api/device-bootstrap/probe", { address: address.trim() });
      if (!ok) {
        setError({ message: data.error || "Could not reach the device", code: data.code });
        return;
      }
      setFingerprint(data.host_key_fingerprint);
      setStep(2);
    } catch {
      setError({ message: "Could not reach the OpenManage API." });
    } finally {
      setBusy(false);
    }
  }
  async function add(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const { ok, data } = await post("/api/device-bootstrap", {
        device_id: existing?.id,
        name: name.trim(),
        address: address.trim(),
        role,
        dhcp_host: dhcpHost,
        username: "root",
        password,
        expected_fingerprint: fingerprint,
      });
      if (!ok) {
        setError({ message: data.error || "Could not add the device", code: data.code });
        return;
      }
      setPassword("");
      const dev = data as Device;
      if (!(radiusOn && alsoRadius)) {
        onAdded(dev);
        return;
      }
      const sec = await post("/api/devices/" + dev.id + "/radius-secret", undefined);
      setAdded(dev);
      setSecret(sec.ok ? sec.data.secret : null);
      setStep(3);
      if (!sec.ok)
        setError({
          message:
            "The device was added, but the RADIUS secret could not be created. Create it later on the Configuration page.",
        });
    } catch {
      setError({ message: "Could not reach the OpenManage API." });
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
        className="modal enroll-modal"
        style={step === 3 ? wideModal : undefined}
        onSubmit={
          step === 1
            ? find
            : step === 2
              ? add
              : (e) => {
                  e.preventDefault();
                  if (added) onAdded(added);
                }
        }
      >
        <div className="modal-head">
          <div>
            <div className="eyebrow">
              ADD ACCESS POINT · STEP {step} OF {alsoRadius && radiusOn ? 3 : 2}
            </div>
            <h2>{existing ? "Set up " + existing.name : "Add an access point"}</h2>
            <p>
              {step === 1
                ? "Enter the device's IP address. OpenManage will look up its identity first."
                : step === 2
                  ? "Confirm the identity, then give the root password once."
                  : "The device is added. Set up RADIUS on it with the steps below."}
            </p>
          </div>
          {step !== 3 && (
            <button type="button" className="close" aria-label="Close" onClick={onClose}>
              ×
            </button>
          )}
        </div>
        {step !== 3 && (
          <div
            className="warning"
            style={{
              marginBottom: 15,
              borderColor: "var(--green-00)",
              background: "var(--gray-30)",
              color: "var(--green-10)",
            }}
          >
            <ShieldCheck size={15} />
            <span>
              <b>Your root password is used once and never stored.</b> OpenManage signs in one time
              to install its own key, then forgets the password. It is not saved, logged or written
              to the audit trail. The password stays valid on the router, so you can turn off SSH
              password login there afterwards.
            </span>
          </div>
        )}
        {step === 1 && (
          <>
            <Field
              label="Device IP address"
              help="Only private IP addresses are accepted (10.x, 172.16–31.x, 192.168.x)."
            >
              <TextInput
                required
                autoFocus
                readOnly={!!existing}
                value={address}
                onChange={setAddress}
                placeholder="192.168.1.2"
                maxLength={45}
              />
            </Field>
          </>
        )}
        {step === 2 && (
          <>
            <div className="enroll-target">
              <b>Device identity (host key)</b>
              <code style={{ wordBreak: "break-all" }}>{fingerprint}</code>
              <small>
                Found at {address.trim()}. If this network could be tampered with, compare this with
                the fingerprint shown by your router first. Every later connection must present
                exactly this key.
              </small>
            </div>
            <Field label="Name" help="Optional.">
              <TextInput
                value={name}
                onChange={setName}
                placeholder="e.g. Hall access point"
                maxLength={128}
              />
            </Field>
            <div style={{ marginBottom: 15 }}>
              <Segmented
                label="Device role"
                value={role}
                onChange={setRole}
                options={[
                  { value: "access_point", label: "Access point" },
                  { value: "router", label: "Router / gateway" },
                ]}
              />
            </div>
            <Checkbox
              checked={dhcpHost}
              onChange={setDhcpHost}
              label="This device runs DHCP (use its leases to name Wi-Fi clients)"
            />
            <Checkbox
              checked={trusted}
              onChange={setTrusted}
              label="I trust this network, or I have checked that this fingerprint matches my router. Anyone who could impersonate the router here would receive the password."
            />
            {radiusOn && (
              <Checkbox
                checked={alsoRadius && radiusOn}
                onChange={setAlsoRadius}
                label={
                  "Also let this device check Wi-Fi sign-ins (RADIUS). OpenManage creates the shared secret and shows it once." +
                  (hadSecret
                    ? " Ticking this replaces the existing secret; the device stops checking sign-ins until you enter the new one on it."
                    : "")
                }
              />
            )}
            {insecurePage && (
              <div className="warning" style={{ marginBottom: 15 }}>
                <AlertTriangle size={15} /> This page uses plain HTTP, so the password would cross
                the network unencrypted. Use HTTPS before entering it.
              </div>
            )}
            <Field label="Device root password" help="Used once, then discarded.">
              <TextInput
                required
                type="password"
                autoComplete="off"
                autoFocus
                value={password}
                onChange={setPassword}
                maxLength={512}
              />
            </Field>
          </>
        )}
        {step === 3 && secret && added && (
          <RadiusSetupSteps deviceName={added.name} deviceAddress={added.address} secret={secret} />
        )}
        {error && (
          <div className="error enroll-error" role="alert">
            <AlertTriangle size={17} />
            <div>
              <b>{error.message}</b>
              {error.code && wizardGuidance[error.code] && <p>{wizardGuidance[error.code]}</p>}
            </div>
          </div>
        )}
        {step === 3 ? (
          <div className="modal-actions">
            {secret && (
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  void navigator.clipboard.writeText(secret).then(
                    () => setCopied(true),
                    () => setCopied(false),
                  );
                }}
              >
                <Copy size={15} /> {copied ? "Copied" : "Copy"}
              </button>
            )}
            <button className="primary">{secret ? "I have saved it" : "Done"}</button>
          </div>
        ) : (
          <div className="modal-actions" style={{ justifyContent: "space-between" }}>
            <button type="button" className="secondary" onClick={onAdvanced}>
              Advanced / manual
            </button>
            <span style={{ display: "flex", gap: 9 }}>
              {step === 2 && (
                <button
                  type="button"
                  className="secondary"
                  onClick={() => {
                    setStep(1);
                    setError(null);
                    setPassword("");
                    setTrusted(false);
                  }}
                >
                  Back
                </button>
              )}
              <button className="primary" disabled={busy || (step === 2 && !trusted)}>
                {busy ? (
                  step === 1 ? (
                    "Looking up…"
                  ) : (
                    "Adding…"
                  )
                ) : step === 1 ? (
                  "Find device"
                ) : (
                  <>
                    <Wifi size={15} /> Add and connect
                  </>
                )}
              </button>
            </span>
          </div>
        )}
      </form>
    </div>
  );
}
