import { AlertTriangle, Copy, ShieldCheck, Wifi } from "lucide-react";
import { Button, Callout, Checkbox, Field, FlowShell, Segmented, Select, TextInput } from "./ui";
import { DeviceArt } from "./ui/DeviceArt";
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { apiFetch, apiJSON } from "../api";
import { askAdminPassword } from "./AdminPasswordPrompt";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import type { Device, NetworkState, NetworkSwitch, RadiusStatus, Role } from "../types";
import { enrollGuidance } from "../guidance";
import PrepareDevice from "./PrepareDevice";
import RadiusSetupSteps from "./RadiusSetupSteps";
import { shouldFinishOnClose } from "./addApWizardClose";
import AddWizardMeshStep from "./mesh/AddWizardMeshStep";
import WpadAtAdd from "./mesh/WpadAtAdd";
import {
  findPendingMeshMember,
  isMeshGroupList,
  isMeshStepVisible,
  stepsForBackhaul,
  type MeshGroupList,
  type MeshGroupStep,
} from "./mesh/meshGroupTypes";

type Err = { message: string; code?: string };
type WizardWiring = {
  port_count: number;
  uplink_kind: "auto" | "router" | "switch";
  uplink_name: string;
  uplink_port: string;
  local_port: string;
  detected_uplink?: "wired" | "wireless" | "";
};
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

function takenMessage(d: Device) {
  return `${d.name} (${d.address}) is already added. Open it from the device list, or remove it first to add it again.`;
}

export default function AddApWizard({
  existing,
  defaultRole = "access_point",
  defaultAddress = "",
  networkState: networkStateProp,
  onPrepareAp,
  role: userRole = "admin",
  simple = true,
  initialMeshGroups,
  devices = [],
  onClose,
  onAdded,
  onAdvanced,
}: {
  existing?: Device | null;
  defaultRole?: "access_point" | "router";
  defaultAddress?: string;
  networkState?: NetworkState | null;
  onPrepareAp?: () => void;
  role?: Role;
  simple?: boolean;
  initialMeshGroups?: MeshGroupList | null;
  /** Devices already added, so an address that is taken is flagged before any probe. */
  devices?: Device[];
  onClose: () => void;
  onAdded: (d: Device) => void;
  onAdvanced: () => void;
}) {
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(networkStateProp !== undefined ? networkStateProp : netCtx?.state);
  const [easyOpen, setEasyOpen] = useState(false);
  const [step, setStep] = useState<number>(1),
    [radiusOn, setRadiusOn] = useState(false),
    [hadSecret, setHadSecret] = useState(false),
    [alsoRadius, setAlsoRadius] = useState(false),
    [added, setAdded] = useState<Device | null>(null),
    [secret, setSecret] = useState<string | null>(null),
    [copied, setCopied] = useState(false),
    [address, setAddress] = useState(existing?.address ?? defaultAddress),
    [fingerprint, setFingerprint] = useState(""),
    [name, setName] = useState(existing?.name ?? ""),
    [role, setRole] = useState<"access_point" | "router">(
      existing?.role === "router" ? "router" : defaultRole,
    ),
    [switches, setSwitches] = useState<NetworkSwitch[]>([]),
    [plugTarget, setPlugTarget] = useState(""),
    [detectedUplink, setDetectedUplink] = useState<"wired" | "wireless" | "">(""),
    [plugPort, setPlugPort] = useState(""),
    [dhcpChoice, setDhcpChoice] = useState<boolean | null>(existing?.dhcp_host ?? null),
    [password, setPassword] = useState(""),
    [trusted, setTrusted] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState<Err | null>(null),
    [meshGroups, setMeshGroups] = useState<MeshGroupList | null>(initialMeshGroups ?? null),
    [chosenMeshSteps, setChosenMeshSteps] = useState<MeshGroupStep[]>([]),
    [meshHandoffIdx, setMeshHandoffIdx] = useState<number | null>(null);
  // OpenWrt routers run dnsmasq DHCP by default, so a router starts ticked; an access point
  // does not. Once the user chooses, their choice stays.
  const dhcpHost = dhcpChoice ?? role === "router";
  const setDhcpHost = (v: boolean) => setDhcpChoice(v);
  const wantsRadius = radiusOn && alsoRadius;
  const isAp = role === "access_point";
  // Cabled = what the device itself reported (uplink probe at add time); the "Plugged into"
  // answer only fills in when nothing was detected.
  const cabled = detectedUplink ? detectedUplink === "wired" : Boolean(plugTarget);
  useEffect(() => {
    if (!added?.id || !isAp || step < meshStep) return;
    let alive = true;
    void apiJSON<WizardWiring>(
      "/api/devices/" + encodeURIComponent(added.id) + "/wiring",
      "GET",
      undefined,
      "Could not read the wiring",
    )
      .then((w) => {
        if (alive) setDetectedUplink(w.detected_uplink ?? "");
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [added?.id, isAp, step]); // eslint-disable-line react-hooks/exhaustive-deps
  const showMeshStep = isAp && isMeshStepVisible(meshGroups);
  const meshStep = 4;
  const radiusStep = isAp ? (showMeshStep ? 5 + chosenMeshSteps.length : 4) : 3;
  // Once the device exists, closing the flow must hand it to the parent (dashboard list and
  // health check), not silently drop it. It is also no longer a manual add.
  const deviceAdded = shouldFinishOnClose(added, step);
  const steps = [
    "Find the device",
    "Confirm and sign in",
    ...(isAp ? ["Where it is plugged in"] : []),
    ...(showMeshStep ? ["Join a mesh", ...chosenMeshSteps.map((s) => s.label)] : []),
    ...(wantsRadius ? ["RADIUS"] : []),
  ];
  const flowStep =
    step === meshStep && showMeshStep && meshHandoffIdx !== null
      ? meshStep + 1 + meshHandoffIdx
      : step;
  // The option is offered only when the built-in RADIUS listener is on.
  useEffect(() => {
    apiFetch("/api/radius")
      .then((r) => (r.ok ? r.json() : null))
      .then((d: RadiusStatus | null) => {
        if (d?.enabled) setRadiusOn(true);
        if (existing && d?.clients?.some((c) => c.device_id === existing.id)) setHadSecret(true);
      })
      .catch(() => {});
    apiJSON<NetworkSwitch[]>(
      "/api/network/switches",
      "GET",
      undefined,
      "Could not load the switch list",
    )
      .then(setSwitches)
      .catch(() => {});
  }, [existing]);
  useEffect(() => {
    if (initialMeshGroups !== undefined) {
      setMeshGroups(initialMeshGroups);
      if (existing && existing.has_key && isAp && !added) {
        const pending = findPendingMeshMember(initialMeshGroups, existing.id);
        if (pending) {
          setAdded(existing);
          setChosenMeshSteps(stepsForBackhaul(pending.member.backhaul));
          setStep(meshStep);
        }
      }
      return;
    }
    let alive = true;
    void apiFetch("/api/network/mesh-groups")
      .then(async (r) => {
        if (!alive || !r.ok) return;
        const data: unknown = await r.json().catch(() => null);
        if (!alive || !isMeshGroupList(data)) return;
        setMeshGroups(data);
        if (existing && existing.has_key && isAp && !added) {
          const pending = findPendingMeshMember(data, existing.id);
          if (pending) {
            setAdded(existing);
            setChosenMeshSteps(stepsForBackhaul(pending.member.backhaul));
            setStep(meshStep);
          }
        }
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [added?.id, existing, initialMeshGroups, isAp]); // eslint-disable-line react-hooks/exhaustive-deps
  async function post(path: string, body: unknown) {
    const r = await apiFetch(path, "POST", body);
    const data = await r.json().catch(() => ({}));
    return { ok: r.ok, data };
  }
  const taken = existing
    ? undefined
    : devices.find((d) => d.address.trim().toLowerCase() === address.trim().toLowerCase());
  async function find(e: FormEvent) {
    e.preventDefault();
    if (taken) {
      // The callout next to the address already says this; do not repeat it as an alert.
      setError(null);
      return;
    }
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
    const adminPassword = await askAdminPassword(
      "Adding " + (name.trim() || address.trim()) + " puts an OpenManage key on the device.",
    );
    if (adminPassword === null) return;
    setBusy(true);
    setError(null);
    try {
      const { ok, data } = await post("/api/device-bootstrap", {
        admin_password: adminPassword,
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
      // Read the settings once so the device page has its Wi-Fi radios straight away. The add
      // already worked, so a failed read is left for the device page's Refresh.
      void apiFetch("/api/devices/" + encodeURIComponent(dev.id) + "/refresh", "POST").catch(
        () => {},
      );
      if (isAp) {
        setAdded(dev);
        setStep(3);
        return;
      }
      if (wantsRadius) {
        await createSecret(dev);
        return;
      }
      onAdded(dev);
    } catch {
      setError({ message: "Could not reach the OpenManage API." });
    } finally {
      setBusy(false);
      setPassword("");
    }
  }
  // The RADIUS secret is created only when its step is reached, so a stop on the optional
  // plug-in step never leaves a secret the user has not seen.
  async function createSecret(dev: Device) {
    setBusy(true);
    setError(null);
    try {
      const sec = await post("/api/devices/" + dev.id + "/radius-secret", undefined);
      setAdded(dev);
      setSecret(sec.ok ? sec.data.secret : null);
      setStep(radiusStep);
      if (!sec.ok)
        setError({
          message:
            "The device was added, but the RADIUS secret could not be created. Create it later on the Configuration page.",
        });
    } catch {
      setAdded(dev);
      setSecret(null);
      setStep(radiusStep);
      setError({ message: "Could not reach the OpenManage API." });
    } finally {
      setBusy(false);
    }
  }
  async function finishMeshStep() {
    if (!added) return;
    if (wantsRadius) {
      await createSecret(added);
      return;
    }
    onAdded(added);
  }
  // Optional step: save where the access point is plugged in as a normal confirmed link. It
  // is skippable, and the wiring PUT is the same path the wiring card uses.
  async function savePlug() {
    if (!added) return;
    if (plugTarget) {
      setBusy(true);
      setError(null);
      try {
        const current = await apiJSON<WizardWiring>(
          "/api/devices/" + encodeURIComponent(added.id) + "/wiring",
          "GET",
          undefined,
          "Could not read the wiring",
        );
        const sw = switches.find((s) => "switch:" + s.id === plugTarget);
        await apiJSON<WizardWiring>(
          "/api/devices/" + encodeURIComponent(added.id) + "/wiring",
          "PUT",
          {
            ...current,
            uplink_kind: plugTarget === "router" ? "router" : "switch",
            uplink_name: sw?.name ?? "",
            uplink_port: plugPort.trim(),
          },
          "Could not save where it is plugged in",
        );
      } catch (e) {
        setError(e instanceof Error ? { message: e.message } : { message: "Could not save." });
        setBusy(false);
        return;
      }
      setBusy(false);
    }
    if (showMeshStep) {
      setStep(meshStep);
      return;
    }
    if (wantsRadius) {
      await createSecret(added);
      return;
    }
    onAdded(added);
  }
  if (easyOpen && apOnly && !existing && isAp) {
    return (
      <PrepareDevice
        networkState={networkStateProp}
        onClose={() => setEasyOpen(false)}
        onAdopted={(d) => {
          setEasyOpen(false);
          onAdded(d);
        }}
        onReady={(nextAddr, nextRole) => {
          setEasyOpen(false);
          setAddress(nextAddr);
          setRole(nextRole);
        }}
      />
    );
  }
  return (
    <FlowShell
      eyebrow={
        (isAp ? "ADD ACCESS POINT" : "ADD OPENWRT ROUTER") +
        " · STEP " +
        flowStep +
        " OF " +
        steps.length
      }
      title={
        step === 3 && isAp
          ? "Where is it plugged in?"
          : step === meshStep && showMeshStep
            ? existing
              ? "Set up " + existing.name
              : "Add an access point"
            : step === radiusStep && wantsRadius
              ? "Set up RADIUS on it"
              : existing
                ? "Set up " + existing.name
                : isAp
                  ? "Add an access point"
                  : "Add an OpenWrt router"
      }
      subtitle={
        step === 1
          ? "Enter the device's IP address. OpenManage will look up its identity first."
          : step === 2
            ? "Confirm the identity, then give the root password once."
            : step === 3 && isAp
              ? "Optional. Pick the router or a switch you recorded, so the Connections picture is right."
              : step === meshStep && showMeshStep
                ? (added?.name || name || "Access point") +
                  (added?.address ? " · " + added.address : "")
                : "The device is added. Set up RADIUS on it with the steps below."
      }
      footer={
        step === meshStep && showMeshStep
          ? "Nothing changes on your devices until you run each next step."
          : undefined
      }
      art={<DeviceArt kind={isAp ? "ap-disc" : "router"} size={72} />}
      steps={steps}
      step={flowStep}
      dirty={
        !deviceAdded &&
        (step === 2 ||
          (step === 1 && Boolean(address) && !existing) ||
          (step === 3 && isAp && Boolean(plugTarget || plugPort)))
      }
      stopLabel={deviceAdded ? "Finish" : undefined}
      stopHint={deviceAdded ? "The device is already added. This skips the rest." : undefined}
      onClose={() => {
        if (deviceAdded && added) onAdded(added);
        else onClose();
      }}
      onSubmit={
        step === 1
          ? find
          : step === 2
            ? add
            : step === 3 && isAp
              ? (e) => {
                  e.preventDefault();
                  void savePlug();
                }
              : step === meshStep && showMeshStep
                ? undefined
                : (e) => {
                    e.preventDefault();
                    if (added) onAdded(added);
                  }
      }
      className="enroll-modal"
    >
      {step !== radiusStep && !(step === meshStep && showMeshStep) && (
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
            <b>Your root password is used once and never stored.</b> OpenManage signs in one time to
            install its own key, then forgets the password. It is not saved, logged or written to
            the audit trail. The password stays valid on the router, so you can turn off SSH
            password login there afterwards.
          </span>
        </div>
      )}
      {step === 1 && (
        <>
          {apOnly && !existing && isAp && (
            <Callout
              tone="info"
              className="easy-entry-callout"
              title="Brand-new access point out of the box?"
            >
              <p>No password or address needed first. Set it up in four guided steps.</p>
              <Button
                variant="secondary"
                onClick={() => {
                  if (onPrepareAp) onPrepareAp();
                  else setEasyOpen(true);
                }}
              >
                Prepare a brand-new access point
              </Button>
            </Callout>
          )}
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
          {taken && (
            <Callout tone="warn" title="Already added">
              {takenMessage(taken)}
            </Callout>
          )}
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
          <Field label="What do you want to call this device?" help="Optional.">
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
              <AlertTriangle size={15} /> This page uses plain HTTP, so the password would cross the
              network unencrypted. Use HTTPS before entering it.
            </div>
          )}
          <Field
            label="Device root password"
            help="Used once, then discarded. Fresh OpenWrt? Leave it empty."
          >
            <TextInput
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
      {step === 3 && isAp && added && (
        <>
          <p className="muted">
            <b>Device added.</b> The steps below are optional. Finish or Skip keeps the device and
            leaves them for later.
          </p>
          <WpadAtAdd device={added} />
          <p className="muted">
            Optional. Pick the router or a switch you recorded, so the Connections picture and the
            usage cards are right. You can skip this and answer it later.
          </p>
          <Field
            label="Plugged into"
            help="Only switches you recorded appear here, so a typo cannot invent one."
          >
            <Select
              value={plugTarget}
              disabled={busy}
              onChange={setPlugTarget}
              options={[
                { value: "", label: "Not sure yet" },
                { value: "router", label: "The router" },
                ...switches.map((s) => ({ value: "switch:" + s.id, label: s.name })),
              ]}
            />
          </Field>
          {plugTarget && (
            <Field label="Port" help="Optional. The port on the router or switch, e.g. eth1 or 4.">
              <TextInput
                value={plugPort}
                onChange={setPlugPort}
                maxLength={64}
                placeholder="e.g. eth1"
              />
            </Field>
          )}
        </>
      )}
      {step === meshStep && showMeshStep && added && (
        <AddWizardMeshStep
          device={added}
          cablePresent={cabled}
          role={userRole}
          simple={simple}
          finishLabel={wantsRadius ? "Continue to RADIUS" : "Finish"}
          initialList={meshGroups}
          onStepsChange={setChosenMeshSteps}
          onActiveStepChange={setMeshHandoffIdx}
          onSkip={() => void finishMeshStep()}
          onComplete={() => void finishMeshStep()}
        />
      )}
      {step === radiusStep && wantsRadius && added && secret && (
        <RadiusSetupSteps deviceName={added.name} deviceAddress={added.address} secret={secret} />
      )}
      {step === radiusStep && wantsRadius && added && !secret && (
        <p className="muted">The device is added. The RADIUS secret could not be created.</p>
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
      {step === radiusStep && wantsRadius ? (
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
      ) : step === meshStep && showMeshStep ? null : (
        <div className="modal-actions" style={{ justifyContent: "space-between" }}>
          {!deviceAdded && (
            <button type="button" className="secondary" onClick={onAdvanced}>
              Advanced / manual
            </button>
          )}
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
            {step === 3 && isAp && (
              <Button
                variant="secondary"
                disabled={busy}
                onClick={() => {
                  if (!added) return;
                  if (showMeshStep) {
                    setStep(meshStep);
                    return;
                  }
                  if (wantsRadius) void createSecret(added);
                  else onAdded(added);
                }}
              >
                Skip
              </Button>
            )}
            <button className="primary" disabled={busy || (step === 2 && !trusted)}>
              {busy ? (
                step === 1 ? (
                  "Looking up…"
                ) : step === 2 ? (
                  "Adding…"
                ) : (
                  "Saving…"
                )
              ) : step === 1 ? (
                "Find device"
              ) : step === 2 ? (
                <>
                  <Wifi size={15} /> Add and connect
                </>
              ) : step === 3 && isAp ? (
                showMeshStep || wantsRadius ? (
                  "Save and continue"
                ) : (
                  "Save and finish"
                )
              ) : (
                "Continue"
              )}
            </button>
          </span>
        </div>
      )}
    </FlowShell>
  );
}
