import { useEffect, useRef, useState } from "react";
import { AlertTriangle, CheckCircle2, Network, Play, Undo2 } from "lucide-react";
import { apiJSON } from "../../api";
import { useNetworkState } from "../../networkState";
import { startPoll } from "../../useApi";
import { useUIPrefsContext } from "../../useUIPrefs";
import type {
  Device,
  GuestWifiGroup,
  GuestWifiGroups,
  NetworkPlan,
  VlanAPApplyRun,
  VlanApplyRun,
  VlanSSIDRun,
} from "../../types";
import ConfigDiff from "../ConfigDiff";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  Disclosure,
  Field,
  FlowShell,
  Select,
  StatusPill,
  TextInput,
} from "../ui";
import CheckDeviceButton, { needsReach } from "./CheckDeviceButton";
import HoracoSwitchRecipe from "./HoracoSwitchRecipe";
import {
  WIZARD_STEPS,
  buildPlanPayload,
  buildSsidPreviewPayload,
  canAdvanceWizardStep,
  hasBlockingFinding,
  presetPlainDescription,
} from "./vlanWizardHelpers";

// Simple-mode 7-step guided wizard for VLANs phase 1: plain words, one step at a time,
// store-backed plan preview, Horaco switch recipe marked untested, Safety Rule 3 router
// apply (with V6 opt-in access ports), one AP at a time, and V5b/V7 SSID mapping.
export default function VlanWizard({
  isAdmin,
  initialPreset = "guest",
  initialMoveSsid = "",
  onComplete,
}: {
  isAdmin: boolean;
  initialPreset?: string;
  initialMoveSsid?: string;
  onComplete?: () => void;
}) {
  // The Path test page is Expert only; say so instead of leaving a Simple user to hunt for it.
  const simpleMode = useUIPrefsContext().simple;
  const expertNote = simpleMode ? " Path test is in Expert mode: switch to Expert to open it." : "";
  const devices: Device[] = useNetworkState().state?.devices ?? [];
  const apDevices = devices.filter((d) => d.role === "access_point");

  const [step, setStep] = useState(1);
  const [preset, setPreset] = useState(initialPreset);
  const [existingGuests, setExistingGuests] = useState<GuestWifiGroup[]>([]);
  const [reuseExistingGuest, setReuseExistingGuest] = useState(true);
  const [selectedExistingSsid, setSelectedExistingSsid] = useState(initialMoveSsid);
  const [name, setName] = useState("");
  const [vlanID, setVLANID] = useState("");
  const [subnet, setSubnet] = useState("");
  const [internet, setInternet] = useState(false);
  const [lanReach, setLANReach] = useState(false);
  const [lanReaches, setLANReaches] = useState(false);
  const [homeAssistantIP, setHomeAssistantIP] = useState("");
  const [nvrIP, setNVRIP] = useState("");
  const [nvrPorts, setNVRPorts] = useState("");
  const [extraPinholes, setExtraPinholes] = useState("");
  const [accessPortsText, setAccessPortsText] = useState("");
  const [ackDisconnect, setAckDisconnect] = useState(false);
  const [routerOnly, setRouterOnly] = useState(false);

  const [plan, setPlan] = useState<NetworkPlan | null>(null);
  const [routerApply, setRouterApply] = useState<VlanApplyRun | null>(null);
  const [routerAck, setRouterAck] = useState(false);
  const [routerUndoAck, setRouterUndoAck] = useState(false);
  const [apTarget, setAPTarget] = useState("");
  const [apApply, setAPApply] = useState<VlanAPApplyRun | null>(null);
  const [apApplies, setAPApplies] = useState<VlanAPApplyRun[]>([]);
  const [apAck, setAPAck] = useState(false);

  const [ssidTargetKind, setSSIDTargetKind] = useState<"ap" | "router">("ap");
  const [ssidSourceAP, setSSIDSourceAP] = useState("");
  const [ssidMode, setSSIDMode] = useState<"new" | "move">(initialMoveSsid ? "move" : "new");
  const [existingSsid, setExistingSsid] = useState(initialMoveSsid);
  const [existingSection, setExistingSection] = useState("");
  const [ssid, setSSID] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const [ssidApply, setSSIDApply] = useState<VlanSSIDRun | null>(null);
  const [ssidApplies, setSSIDApplies] = useState<VlanSSIDRun[]>([]);
  const [ssidAck, setSSIDAck] = useState(false);

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const pollRef = useRef<(() => void) | null>(null);

  useEffect(
    () => () => {
      pollRef.current?.();
    },
    [],
  );

  // Detect any existing Guest Wi-Fi sharing the home LAN so the Guest VLAN flow can offer to
  // move that exact Wi-Fi name onto the new VLAN without changing its password.
  useEffect(() => {
    if (!isAdmin) return;
    let active = true;
    void apiJSON<GuestWifiGroups>("/api/guest-wifi", "GET")
      .then((res) => {
        if (!active) return;
        const onLan = (res.groups ?? []).filter((g) => !g.disabled && g.network === "lan");
        setExistingGuests(onLan);
        if (!initialMoveSsid && onLan.length > 0) {
          setSelectedExistingSsid((prev) => prev || onLan[0].ssid);
        }
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [isAdmin, initialMoveSsid]);

  if (!isAdmin) {
    return (
      <Callout tone="info" title="Administrator required">
        Only administrators can create or change separated networks.
      </Callout>
    );
  }

  const accessPorts = accessPortsText
    .split(/[,\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);

  function currentPayload(overrideRouterOnly = routerOnly) {
    return buildPlanPayload({
      preset,
      name,
      vlanID,
      subnet,
      internet,
      lanReach,
      lanReaches,
      homeAssistantIP,
      nvrIP,
      nvrPorts,
      extraPinholes,
      accessPorts,
      acknowledgeDisconnect: ackDisconnect,
      routerOnly: overrideRouterOnly,
    });
  }

  async function buildAndAdvance(overrideRouterOnly = routerOnly) {
    setBusy(true);
    setError("");
    setNotice("");
    setRouterApply(null);
    setAPApply(null);
    setSSIDApply(null);
    if (overrideRouterOnly !== routerOnly) setRouterOnly(overrideRouterOnly);
    try {
      const built = await apiJSON<NetworkPlan>(
        "/api/network/vlan-plan",
        "POST",
        currentPayload(overrideRouterOnly),
        "Could not build the plan",
      );
      setPlan(built);
      if (preset === "guest" && reuseExistingGuest && selectedExistingSsid) {
        setSSIDMode("move");
        setExistingSsid(selectedExistingSsid);
        setExistingSection("");
      }
      setStep(2);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the plan");
    } finally {
      setBusy(false);
    }
  }

  async function previewRouter() {
    setBusy(true);
    setError("");
    setNotice("");
    setRouterAck(false);
    try {
      const run = await apiJSON<VlanApplyRun>(
        "/api/network/vlan-applies/preview",
        "POST",
        currentPayload(),
        "Could not preview router changes",
      );
      setRouterApply(run);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview router changes");
    } finally {
      setBusy(false);
    }
  }

  function pollRouter(id: number) {
    pollRef.current?.();
    pollRef.current = startPoll(() => {
      void apiJSON<VlanApplyRun[]>(
        "/api/network/vlan-applies",
        "GET",
        undefined,
        "Could not load router status",
      ).then((rows) => {
        const row = rows.find((r) => r.id === id);
        if (!row) return;
        setRouterApply(row);
        if (["applied", "failed", "rolled_back", "undone"].includes(row.status)) {
          pollRef.current?.();
          pollRef.current = null;
          setNotice(
            row.status === "applied"
              ? "Router updated and verified (every access point stayed reachable)."
              : row.detail || row.status,
          );
        }
      });
    }, 2000);
  }

  async function startRouter(undo: boolean) {
    if (!routerApply) return;
    setBusy(true);
    setError("");
    try {
      const started = await apiJSON<VlanApplyRun>(
        `/api/network/vlan-applies/${routerApply.id}/${undo ? "undo" : "apply"}`,
        "POST",
        undefined,
        "Could not start the router change",
      );
      setRouterApply(started);
      pollRouter(started.id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the router change");
    } finally {
      setBusy(false);
    }
  }

  async function previewAP() {
    if (!routerApply || !apTarget) return;
    setBusy(true);
    setError("");
    setAPAck(false);
    try {
      const run = await apiJSON<VlanAPApplyRun>(
        "/api/network/vlan-ap-applies/preview",
        "POST",
        { router_run_id: routerApply.id, ap_device_id: apTarget },
        "Could not preview access point change",
      );
      setAPApply(run);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview access point change");
    } finally {
      setBusy(false);
    }
  }

  async function startAP() {
    if (!apApply || !apAck) return;
    setBusy(true);
    setError("");
    try {
      const started = await apiJSON<VlanAPApplyRun>(
        `/api/network/vlan-ap-applies/${apApply.id}/apply`,
        "POST",
        undefined,
        "Could not apply to access point",
      );
      setAPApply(started);
      pollRef.current?.();
      pollRef.current = startPoll(() => {
        void apiJSON<VlanAPApplyRun[]>(
          "/api/network/vlan-ap-applies",
          "GET",
          undefined,
          "Could not check access point apply",
        ).then((rows) => {
          setAPApplies(rows);
          const row = rows.find((r) => r.id === started.id);
          if (!row) return;
          setAPApply(row);
          if (["applied", "failed", "rolled_back", "undone"].includes(row.status)) {
            pollRef.current?.();
            pollRef.current = null;
          }
        });
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply to access point");
    } finally {
      setBusy(false);
    }
  }

  async function previewSSID() {
    const built = buildSsidPreviewPayload({
      targetKind: ssidTargetKind,
      apApplyID: ssidSourceAP,
      routerApplyID: routerApply ? String(routerApply.id) : "",
      mode: ssidMode,
      existingSection,
      existingSsid,
      ssid,
      passphrase,
      acknowledgeReconnect: ssidAck,
    });
    if (!built.ok) {
      setError(built.error);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const run = await apiJSON<VlanSSIDRun>(
        "/api/network/vlan-ssid-applies/preview",
        "POST",
        built.body,
        "Could not preview Wi-Fi change",
      );
      setSSIDApply(run);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview Wi-Fi change");
    } finally {
      setBusy(false);
    }
  }

  async function applySSID() {
    if (!ssidApply || !ssidAck) return;
    setBusy(true);
    setError("");
    try {
      const started = await apiJSON<VlanSSIDRun>(
        `/api/network/vlan-ssid-applies/${ssidApply.id}/apply`,
        "POST",
        { acknowledge_reconnect: true },
        "Could not apply Wi-Fi change",
      );
      setSSIDApply(started);
      pollRef.current?.();
      pollRef.current = startPoll(() => {
        void apiJSON<VlanSSIDRun[]>(
          "/api/network/vlan-ssid-applies",
          "GET",
          undefined,
          "Could not check Wi-Fi apply",
        ).then((rows) => {
          setSSIDApplies(rows);
          const row = rows.find((r) => r.id === started.id);
          if (!row) return;
          setSSIDApply(row);
          if (["applied", "failed", "undone", "expired"].includes(row.status)) {
            pollRef.current?.();
            pollRef.current = null;
          }
        });
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply Wi-Fi change");
    } finally {
      setBusy(false);
    }
  }

  const appliedAPs = apApplies.filter((a) => a.status === "applied");
  const blockers = plan?.findings.filter((f) => f.severity === "blocker") ?? [];
  const nextOK = canAdvanceWizardStep(step, {
    plan,
    routerApply,
    apDevices,
    apApplies,
    ssidApplies,
  });

  return (
    <FlowShell
      embedded
      title="Separate network wizard"
      eyebrow={`Step ${step} of ${WIZARD_STEPS.length}`}
      subtitle="Create a separate network cleanly with a 60 second automatic rollback."
      steps={[...WIZARD_STEPS]}
      step={step}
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

      {step === 1 && (
        <Card
          icon={<Network size={18} />}
          title="What kind of network do you want?"
          tone="green"
          subtitle="Built from saved device snapshots — nothing is sent to any device yet."
        >
          <Select
            label="Network purpose"
            value={preset}
            onChange={(next) => {
              setPreset(next);
              if (next === "iot") {
                setInternet(true);
                setLANReach(true);
                setLANReaches(true);
              } else if (next === "cameras") {
                setInternet(false);
                setLANReach(false);
                setLANReaches(true);
              } else {
                setInternet(false);
                setLANReach(false);
                setLANReaches(false);
              }
            }}
            options={[
              { value: "guest", label: "Guest Wi-Fi (Internet only)" },
              { value: "iot", label: "Smart home / IoT" },
              { value: "cameras", label: "Cameras (no Internet)" },
              { value: "custom", label: "Custom" },
            ]}
          />
          <p className="muted">{presetPlainDescription(preset)}</p>
          {preset === "guest" && existingGuests.length > 0 && (
            <Callout tone="info" title="Existing guest Wi-Fi detected">
              <div className="ui-stack">
                <Checkbox
                  checked={reuseExistingGuest}
                  onChange={setReuseExistingGuest}
                  label={
                    existingGuests.length === 1
                      ? `Move existing "${existingGuests[0].ssid}" onto this separate guest VLAN (keeps the same Wi-Fi name and password)`
                      : "Move an existing guest Wi-Fi onto this separate guest VLAN (keeps the same Wi-Fi name and password)"
                  }
                />
                {reuseExistingGuest && existingGuests.length > 1 && (
                  <Select
                    label="Guest Wi-Fi to move"
                    value={selectedExistingSsid}
                    onChange={setSelectedExistingSsid}
                    options={existingGuests.map((g) => ({
                      value: g.ssid,
                      label: `${g.ssid} (${g.devices.length} ${g.devices.length === 1 ? "device" : "devices"})`,
                    }))}
                  />
                )}
              </div>
            </Callout>
          )}
          {preset === "custom" && (
            <div className="ui-controls-row">
              <Field
                label="Interface ID (optional)"
                help="Up to 12 lowercase letters, digits, or _."
              >
                <TextInput value={name} maxLength={12} placeholder="guest" onChange={setName} />
              </Field>
              <Field label="VLAN number (optional)">
                <TextInput
                  value={vlanID}
                  placeholder="automatic"
                  onChange={(v) => setVLANID(v.replace(/\D/g, "").slice(0, 4))}
                />
              </Field>
              <Field label="Address range (optional)">
                <TextInput
                  value={subnet}
                  placeholder="automatic, e.g. 192.168.20.0/24"
                  onChange={setSubnet}
                />
              </Field>
            </div>
          )}
          {(preset === "iot" || preset === "custom") && (
            <Field label="Home Assistant IP (optional)">
              <TextInput
                value={homeAssistantIP}
                placeholder="for example 192.168.1.50"
                onChange={(v) => setHomeAssistantIP(v.trim())}
              />
            </Field>
          )}
          {(preset === "cameras" || preset === "custom") && (
            <div className="ui-controls-row">
              <Field label="NVR IP (optional)">
                <TextInput
                  value={nvrIP}
                  placeholder="for example 192.168.1.60"
                  onChange={(v) => setNVRIP(v.trim())}
                />
              </Field>
              <Field label="NVR ports (optional)">
                <TextInput value={nvrPorts} placeholder="554" onChange={setNVRPorts} />
              </Field>
            </div>
          )}
          {preset === "custom" && (
            <>
              <div className="network-plan-checks">
                <Checkbox checked={internet} onChange={setInternet} label="Internet access" />
                <Checkbox
                  checked={lanReach}
                  onChange={setLANReach}
                  label="This network may reach the Home Assistant and NVR addresses above"
                />
                <Checkbox
                  checked={lanReaches}
                  onChange={setLANReaches}
                  label="The main LAN may reach this network"
                />
              </div>
              <Field label="Your own rules (optional)">
                <TextInput
                  value={extraPinholes}
                  placeholder="192.168.1.50:8123, 192.168.1.51:5353/udp"
                  onChange={setExtraPinholes}
                />
              </Field>
              <p className="muted">
                Each entry lets this network start connections to one home address and port. The
                whole home network is never opened.
              </p>
            </>
          )}
          <div className="ui-controls-row">
            <Button variant="primary" busy={busy} onClick={() => void buildAndAdvance(false)}>
              Check network plan
            </Button>
          </div>
        </Card>
      )}

      {step === 2 && plan && (
        <Card
          title={
            plan.vlan_id > 0 && plan.name ? `${plan.name} · VLAN ${plan.vlan_id}` : "Network plan"
          }
          tone="indigo"
          subtitle={
            plan.subnet
              ? `Subnet ${plan.subnet} · Gateway ${plan.gateway}. Read-only preview from stored snapshots.`
              : "Nothing can be planned yet. Fix the problems below first."
          }
        >
          {blockers.length > 0 ? (
            blockers.map((f, i) => (
              <Callout tone="error" icon={<AlertTriangle size={16} />} key={f.code + i}>
                {f.text}
                {needsReach(f.code, f.device_id) && (
                  <>
                    {" "}
                    <CheckDeviceButton
                      deviceId={f.device_id ?? ""}
                      deviceName={f.device_name}
                      onDone={() => void buildAndAdvance()}
                    />
                  </>
                )}
              </Callout>
            ))
          ) : (
            <Callout tone="info" title="Ready to continue">
              No address or port clashes were found. Nothing has been changed yet.
            </Callout>
          )}
          {plan.devices.map((d) => (
            <Disclosure
              key={d.device_id}
              title={d.device_name}
              count={d.changes.length}
              icon={
                <StatusPill tone={d.status === "blocked" ? "bad" : "ok"}>
                  {d.status === "blocked" ? "Blocked" : "Ready"}
                </StatusPill>
              }
            >
              <ul>
                {d.summary.map((s) => (
                  <li key={s}>{s}</li>
                ))}
              </ul>
              <ConfigDiff changes={d.changes} />
            </Disclosure>
          ))}
          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(1)}>
              Back
            </Button>
            {blockers.some((f) => f.code === "no_wired_ap" || f.code === "ap_path_unknown") && (
              <Button variant="secondary" busy={busy} onClick={() => void buildAndAdvance(true)}>
                Use router-only plan
              </Button>
            )}
            <Button
              variant="primary"
              disabled={hasBlockingFinding(plan)}
              onClick={() => setStep(3)}
            >
              Next: switch steps
            </Button>
          </div>
        </Card>
      )}

      {step === 3 && plan && (
        <>
          <HoracoSwitchRecipe recipes={plan.switch_recipe} switches={plan.switches} />
          {!plan.switch_recipe?.length && !plan.switches.length && (
            <Card
              title="Switch checklist"
              tone="indigo"
              subtitle="No managed switch steps are needed for this plan."
            >
              <p className="muted">
                OpenManage does not write to managed switches. Run the Path test now (Local network,
                Path test, same VLAN id), before the router step: it cannot run once the VLAN
                exists.{expertNote} Then continue to the router step.
              </p>
            </Card>
          )}
          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(2)}>
              Back
            </Button>
            <Button variant="primary" onClick={() => setStep(4)}>
              Next: router setup
            </Button>
          </div>
        </>
      )}

      {step === 4 && plan && (
        <Card
          icon={<Play size={18} />}
          title="Apply on the router"
          tone="green"
          subtitle="Arms a 60 second automatic rollback and checks every access point before confirming."
        >
          <Disclosure title="Optional: plug a wired device directly into this VLAN (V6)">
            <Field
              label="Router ports to move (optional, comma separated)"
              help="Leaves management ports untouched. Anything plugged into these ports loses connection briefly."
            >
              <TextInput
                value={accessPortsText}
                placeholder="e.g. lan3"
                onChange={setAccessPortsText}
              />
            </Field>
            {accessPorts.length > 0 && (
              <Checkbox
                checked={ackDisconnect}
                onChange={setAckDisconnect}
                label="I understand moving these wired ports disconnects anything plugged into them now."
              />
            )}
          </Disclosure>

          {!routerApply && (
            <Button
              variant="secondary"
              busy={busy}
              disabled={accessPorts.length > 0 && !ackDisconnect}
              onClick={() => void previewRouter()}
            >
              Preview router changes
            </Button>
          )}

          {routerApply?.status === "previewed" && (
            <>
              <ConfigDiff changes={routerApply.changes} />
              <Checkbox
                checked={routerAck}
                onChange={setRouterAck}
                label="Apply on router now (60 second rollback armed; rolls back automatically if any access point stops answering)."
              />
              <Button
                variant="primary"
                disabled={!routerAck || busy}
                busy={busy}
                onClick={() => void startRouter(false)}
              >
                Apply on router
              </Button>
            </>
          )}

          {routerApply?.status === "applied" && (
            <>
              <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
                {routerApply.detail || "Router updated."}
              </Callout>
              <Checkbox
                checked={routerUndoAck}
                onChange={setRouterUndoAck}
                label="Restore the exact previous router configuration."
              />
              <Button
                variant="secondary"
                icon={<Undo2 size={15} />}
                disabled={!routerUndoAck || busy}
                onClick={() => void startRouter(true)}
              >
                Undo router changes
              </Button>
            </>
          )}

          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(3)}>
              Back
            </Button>
            <Button variant="primary" disabled={!nextOK} onClick={() => setStep(5)}>
              Next: access points
            </Button>
          </div>
        </Card>
      )}

      {step === 5 && (
        <Card
          title="Update access points"
          tone="green"
          subtitle="Apply tagged VLAN settings to one access point at a time."
        >
          {(plan?.devices.filter((d) => d.role === "access_point").length ?? apDevices.length) ===
          0 ? (
            <p className="muted">
              No access points included in this plan — skip ahead to add a Wi-Fi name on the router
              if needed.
            </p>
          ) : (
            <>
              <Select
                label="Access point"
                value={apTarget}
                onChange={setAPTarget}
                options={[
                  { value: "", label: "Choose an access point" },
                  ...apDevices.map((d) => ({ value: d.id, label: d.name })),
                ]}
              />
              <Button
                variant="secondary"
                disabled={!routerApply || !apTarget || busy}
                onClick={() => void previewAP()}
              >
                Preview access point
              </Button>
              {apApply?.status === "previewed" && (
                <>
                  <ConfigDiff changes={apApply.changes} />
                  <Checkbox
                    checked={apAck}
                    onChange={setAPAck}
                    label="Apply to this access point now (60 second automatic rollback)."
                  />
                  <Button
                    variant="primary"
                    disabled={!apAck || busy}
                    onClick={() => void startAP()}
                  >
                    Apply to access point
                  </Button>
                </>
              )}
              {appliedAPs.length > 0 && (
                <Callout tone="info">
                  Applied APs: {appliedAPs.map((a) => a.ap_name).join(", ")}
                </Callout>
              )}
            </>
          )}
          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(4)}>
              Back
            </Button>
            <Button
              variant="primary"
              disabled={!nextOK}
              onClick={() => {
                if (appliedAPs.length === 0) {
                  setSSIDTargetKind("router");
                }
                setStep(6);
              }}
            >
              Next: Wi-Fi name
            </Button>
          </div>
        </Card>
      )}

      {step === 6 && (
        <Card
          title="Wi-Fi name for this network"
          tone="green"
          subtitle="Add a new Wi-Fi name or move an existing one without changing its password."
        >
          <div className="ui-controls-row">
            <Select
              label="Apply Wi-Fi on"
              value={ssidTargetKind}
              onChange={(v) => setSSIDTargetKind(v === "router" ? "router" : "ap")}
              options={[
                ...(appliedAPs.length > 0 ? [{ value: "ap", label: "Applied access point" }] : []),
                { value: "router", label: "Router (router-only Wi-Fi)" },
              ]}
            />
            <Select
              label="Action"
              value={ssidMode}
              onChange={(v) => setSSIDMode(v === "move" ? "move" : "new")}
              options={[
                { value: "new", label: "Create a new Wi-Fi name (V5b)" },
                { value: "move", label: "Move an existing Wi-Fi name here (V7)" },
              ]}
            />
          </div>
          {ssidTargetKind === "ap" && (
            <Select
              label="Access point run"
              value={ssidSourceAP}
              onChange={setSSIDSourceAP}
              options={[
                { value: "", label: "Choose an applied AP" },
                ...appliedAPs.map((a) => ({
                  value: String(a.id),
                  label: `${a.ap_name} · VLAN ${a.vlan_id}`,
                })),
              ]}
            />
          )}
          {ssidMode === "new" ? (
            <div className="ui-controls-row">
              <Field label="New Wi-Fi name (SSID)">
                <TextInput
                  value={ssid}
                  maxLength={32}
                  placeholder="Guest Wi-Fi"
                  onChange={setSSID}
                />
              </Field>
              <Field label="Passphrase (leave blank to generate)">
                <TextInput value={passphrase} maxLength={63} onChange={setPassphrase} />
              </Field>
            </div>
          ) : (
            <div className="ui-stack">
              {existingGuests.length > 0 && (
                <Select
                  label="Existing Wi-Fi network"
                  value={existingSection ? "__custom__" : existingSsid}
                  onChange={(v) => {
                    if (v === "__custom__") {
                      setExistingSsid("");
                    } else {
                      setExistingSsid(v);
                      setExistingSection("");
                    }
                  }}
                  options={[
                    ...existingGuests.map((g) => ({
                      value: g.ssid,
                      label: `${g.ssid} (currently on ${g.network})`,
                    })),
                    ...(!simpleMode
                      ? [{ value: "__custom__", label: "Other (enter UCI section name)" }]
                      : []),
                  ]}
                />
              )}
              {(existingGuests.length === 0 || (!simpleMode && !existingSsid)) && (
                <Field
                  label={simpleMode ? "Existing Wi-Fi name (SSID)" : "Existing Wi-Fi section name"}
                  help="Keeps the existing Wi-Fi name and passphrase unchanged; connected clients reconnect cleanly."
                >
                  <TextInput
                    value={simpleMode ? existingSsid : existingSection}
                    placeholder={simpleMode ? "e.g. Guest-Wifi" : "e.g. default_radio0"}
                    onChange={(v) => {
                      if (simpleMode) {
                        setExistingSsid(v);
                        setExistingSection("");
                      } else {
                        setExistingSection(v);
                        setExistingSsid("");
                      }
                    }}
                  />
                </Field>
              )}
            </div>
          )}
          <Checkbox
            checked={ssidAck}
            onChange={setSSIDAck}
            label="I understand Wi-Fi clients on this device may briefly reconnect (60 second rollback armed)."
          />
          <Button variant="secondary" busy={busy} onClick={() => void previewSSID()}>
            Preview Wi-Fi change
          </Button>
          {ssidApply?.status === "previewed" && (
            <>
              {ssidApply.passphrase && (
                <Callout tone="info">
                  <b>New passphrase (shown once):</b> <code>{ssidApply.passphrase}</code>
                </Callout>
              )}
              <ConfigDiff changes={ssidApply.changes} />
              <Button
                variant="primary"
                disabled={!ssidAck || busy}
                onClick={() => void applySSID()}
              >
                Apply Wi-Fi change
              </Button>
            </>
          )}
          {ssidApply?.status === "applied" && (
            <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
              Wi-Fi updated ({ssidApply.ssid}).
            </Callout>
          )}
          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(5)}>
              Back
            </Button>
            <Button variant="primary" onClick={() => setStep(7)}>
              Finish summary
            </Button>
          </div>
        </Card>
      )}

      {step === 7 && (
        <Card title="Summary" tone="indigo" subtitle="Current state of your separated network.">
          <ul>
            <li>Router VLAN: {routerApply?.status ?? "not run"}</li>
            <li>Access points applied: {appliedAPs.length}</li>
            <li>
              Wi-Fi changes applied: {ssidApplies.filter((s) => s.status === "applied").length}
            </li>
          </ul>
          <Callout tone="warn" title="Remember switch safety">
            If you configured a Horaco / SST-WTG4E2S managed switch manually, run the Path test
            before the router step (it cannot run once the VLAN exists) and verify traffic before
            pressing Save on the switch.{expertNote}
          </Callout>
          <div className="ui-controls-row">
            <Button variant="secondary" onClick={() => setStep(1)}>
              Start another network
            </Button>
            {onComplete && (
              <Button variant="primary" onClick={onComplete}>
                Done
              </Button>
            )}
          </div>
        </Card>
      )}
    </FlowShell>
  );
}
