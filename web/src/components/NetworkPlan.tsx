import ReserveAddress from "./ReserveAddress";
import { sanitizeVlanInterfaceName } from "./vlan/vlanWizardHelpers";
import { useEffect, useRef, useState } from "react";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import { useUIPrefsContext } from "../useUIPrefs";
import { startPoll } from "../useApi";
import {
  AlertTriangle,
  CheckCircle2,
  ListChecks,
  Network,
  Play,
  RefreshCw,
  Undo2,
} from "lucide-react";
import { apiJSON } from "../api";
import type {
  Device,
  NetworkPlan as Plan,
  NetworkState,
  Role,
  VlanAPApplyRun,
  VlanApplyRun,
  VlanSSIDRun,
} from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Disclosure,
  Field,
  FineTune,
  Select,
  StatusPill,
  TextInput,
  WidgetBoundary,
  timeAgo,
  Loading,
} from "./ui";
import ConfigDiff from "./ConfigDiff";
import HoracoSwitchRecipe from "./vlan/HoracoSwitchRecipe";
import VlanWizard from "./vlan/VlanWizard";
import VlanExtras from "./vlan/VlanExtras";
import { buildSsidPreviewPayload } from "./vlan/vlanWizardHelpers";
import CheckDeviceButton, { needsReach } from "./vlan/CheckDeviceButton";
import LinkByWifiCard from "./mesh/LinkByWifiCard";
import RouterRequiredCard from "./RouterRequiredCard";

const presets = [
  {
    key: "guest",
    label: "Guest",
    description: "Internet only. The LAN cannot reach guests and guests cannot reach the LAN.",
  },
  {
    key: "iot",
    label: "IoT",
    description: "Internet plus small pinholes to Home Assistant. The LAN can reach IoT devices.",
  },
  {
    key: "cameras",
    label: "Cameras",
    description:
      "No Internet. The LAN can reach the cameras; they get DHCP, DNS and NTP from the router.",
  },
  {
    key: "custom",
    label: "Custom",
    description: "Choose Internet and LAN access yourself. Advanced.",
  },
] as const;

// The first bridge-vlan on a bridge moves the device's own address from the bare bridge
// to <bridge>.1, so the apply preview must say the address is briefly silent.
function movesAddress(changes: { path: string }[]) {
  return changes.some((c) => c.path === "network.lan.device");
}

// "192.168.1.53, 192.168.1.53:5353" -> [{address, port?}]. The server validates again.
function serviceTargets(text: string) {
  return text
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => {
      const i = s.lastIndexOf(":");
      if (i > 0) {
        const port = Number(s.slice(i + 1));
        if (Number.isInteger(port)) return { address: s.slice(0, i).trim(), port };
      }
      return { address: s };
    });
}

// VLAN plan, phase V2 (pillar 8). Read-only: reads every device and shows the exact
// UCI changes, blockers and the switch checklist. Nothing is applied or stored.
export default function NetworkPlan({
  role,
  onAddRouter,
  networkState: networkStateProp,
  simple: simpleProp,
}: {
  role: Role;
  onAddRouter?: () => void;
  networkState?: NetworkState | null;
  simple?: boolean;
}) {
  const isAdmin = role === "admin";
  const uiSimple = useUIPrefsContext().simple;
  const simple = simpleProp ?? uiSimple;
  const netCtx = useOptionalNetworkState();
  const netState = networkStateProp !== undefined ? networkStateProp : netCtx?.state;
  const apOnly = isApOnlyMode(netState);
  const [preset, setPreset] = useState<string>("guest");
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
  const [dnsServers, setDNSServers] = useState("");
  const [ntpServers, setNTPServers] = useState("");
  const [dhcpServers, setDHCPServers] = useState("");
  const [accessPortsText, setAccessPortsText] = useState("");
  const [ackDisconnect, setAckDisconnect] = useState(false);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [requestBody, setRequestBody] = useState<Record<string, unknown> | null>(null);
  const [applyPreview, setApplyPreview] = useState<VlanApplyRun | null>(null);
  const [applies, setApplies] = useState<VlanApplyRun[]>([]);
  const [applyAck, setApplyAck] = useState(false);
  const [undoAck, setUndoAck] = useState(false);
  const [applying, setApplying] = useState(false);
  const [apTarget, setAPTarget] = useState("");
  const [routerRunID, setRouterRunID] = useState("");
  const devices: Device[] = netState?.devices ?? [];
  const [apApply, setAPApply] = useState<VlanAPApplyRun | null>(null);
  const [apApplies, setAPApplies] = useState<VlanAPApplyRun[]>([]);
  const [apAck, setAPAck] = useState(false);
  const [apUndoAck, setAPUndoAck] = useState(false);
  const [apApplying, setAPApplying] = useState(false);
  const [apNotice, setAPNotice] = useState("");
  const apPoll = useRef<(() => void) | null>(null);
  const [ssidSource, setSSIDSource] = useState("");
  const [ssidMode, setSSIDMode] = useState<"new" | "move">("new");
  const [existingSection, setExistingSection] = useState("");
  const [ssid, setSSID] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const [ssidApply, setSSIDApply] = useState<VlanSSIDRun | null>(null);
  const [ssidApplies, setSSIDApplies] = useState<VlanSSIDRun[]>([]);
  const [ssidAck, setSSIDAck] = useState(false);
  const [ssidUndoAck, setSSIDUndoAck] = useState(false);
  const [ssidApplying, setSSIDApplying] = useState(false);
  const [ssidNotice, setSSIDNotice] = useState("");
  const ssidPoll = useRef<(() => void) | null>(null);
  const [applyNotice, setApplyNotice] = useState("");
  const poll = useRef<(() => void) | null>(null);

  async function loadApplies() {
    if (!isAdmin || apOnly) return;
    try {
      const [router, ap, ssids] = await Promise.all([
        apiJSON<VlanApplyRun[]>(
          "/api/network/vlan-applies",
          "GET",
          undefined,
          "Could not load applies",
        ),
        apiJSON<VlanAPApplyRun[]>(
          "/api/network/vlan-ap-applies",
          "GET",
          undefined,
          "Could not load AP applies",
        ),
        apiJSON<VlanSSIDRun[]>(
          "/api/network/vlan-ssid-applies",
          "GET",
          undefined,
          "Could not load SSID applies",
        ),
      ]);
      setApplies(router);
      setAPApplies(ap);
      setSSIDApplies(ssids);
    } catch {
      /* the page still works without history */
    }
  }
  useEffect(() => {
    void loadApplies();
  }, [isAdmin, apOnly]);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (poll.current) {
        poll.current();
        poll.current = null;
      }
      if (apPoll.current) {
        apPoll.current();
        apPoll.current = null;
      }
      if (ssidPoll.current) {
        ssidPoll.current();
        ssidPoll.current = null;
      }
    };
  }, []);

  async function build() {
    if (poll.current) {
      poll.current?.();
      poll.current = null;
    }
    if (apPoll.current) {
      apPoll.current?.();
      apPoll.current = null;
    }
    if (ssidPoll.current) {
      ssidPoll.current?.();
      ssidPoll.current = null;
    }
    setApplying(false);
    setAPApplying(false);
    setSSIDApplying(false);
    setAPApply(null);
    setAPNotice("");
    setAPAck(false);
    setAPUndoAck(false);
    setSSIDApply(null);
    setSSIDNotice("");
    setSSIDAck(false);
    setSSIDUndoAck(false);
    setLoading(true);
    setError("");
    setPlan(null);
    setApplyPreview(null);
    setApplyAck(false);
    setUndoAck(false);
    setApplyNotice("");
    const body: Record<string, unknown> = { preset };
    const cleanName = sanitizeVlanInterfaceName(name);
    if (cleanName) body.name = cleanName;
    if (vlanID.trim()) body.vlan_id = Number(vlanID.trim());
    if (subnet.trim()) body.subnet = subnet.trim();
    if (homeAssistantIP.trim()) body.home_assistant_ip = homeAssistantIP.trim();
    if (nvrIP.trim()) body.nvr_ip = nvrIP.trim();
    if (nvrPorts.trim()) body.nvr_ports = nvrPorts.trim();
    if (preset !== "guest" && extraPinholes.trim()) body.extra_pinholes = extraPinholes.trim();
    if (serviceTargets(dnsServers).length) body.dns_servers = serviceTargets(dnsServers);
    if (serviceTargets(ntpServers).length) body.ntp_servers = serviceTargets(ntpServers);
    if (serviceTargets(dhcpServers).length) body.dhcp_servers = serviceTargets(dhcpServers);
    const accessPorts = accessPortsText
      .split(/[,\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (accessPorts.length > 0) {
      body.access_ports = accessPorts;
      body.acknowledge_disconnect = ackDisconnect;
    }
    if (preset !== "guest") {
      body.internet = internet;
      body.lan_reach = lanReach;
      body.lan_reaches = lanReaches;
    }
    try {
      setPlan(
        await apiJSON<Plan>(
          "/api/network/vlan-plan",
          "POST",
          body,
          "Could not build the VLAN plan",
        ),
      );
      setRequestBody(body);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not build the VLAN plan");
    } finally {
      setLoading(false);
    }
  }

  async function prepareApply() {
    if (!requestBody) return;
    setLoading(true);
    setError("");
    setApplyNotice("");
    try {
      setApplyPreview(
        await apiJSON<VlanApplyRun>(
          "/api/network/vlan-applies/preview",
          "POST",
          requestBody,
          "Could not preview the router apply",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the router apply");
    } finally {
      setLoading(false);
    }
  }

  async function checkApply(id: number) {
    try {
      const list = await apiJSON<VlanApplyRun[]>(
        "/api/network/vlan-applies",
        "GET",
        undefined,
        "Could not load applies",
      );
      setApplies(list);
      const row = list.find((x) => x.id === id);
      if (!row) return;
      setApplyPreview(row);
      if (["applied", "failed", "rolled_back", "undone"].includes(row.status)) {
        setApplying(false);
        if (poll.current) {
          poll.current?.();
          poll.current = null;
        }
        setApplyNotice(
          row.status === "applied"
            ? "Applied on the router, read back and confirmed."
            : row.status === "undone"
              ? "Undone: the previous router configuration was restored."
              : "Apply finished: " + (row.detail || row.status),
        );
        if (row.status === "applied") setRouterRunID(String(row.id));
      }
    } catch {
      /* retry */
    }
  }

  async function startApply() {
    if (!applyPreview || !applyAck) return;
    setLoading(true);
    setError("");
    setApplyNotice("");
    try {
      const started = await apiJSON<VlanApplyRun>(
        `/api/network/vlan-applies/${applyPreview.id}/apply`,
        "POST",
        undefined,
        "Could not start the apply",
      );
      if (!mountedRef.current) return;
      setApplyPreview(started);
      setApplying(true);
      poll.current?.();
      poll.current = startPoll(() => {
        void checkApply(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the apply");
    } finally {
      setLoading(false);
    }
  }

  async function undoApply() {
    if (!applyPreview || !undoAck) return;
    setLoading(true);
    setError("");
    setApplyNotice("");
    try {
      const started = await apiJSON<VlanApplyRun>(
        `/api/network/vlan-applies/${applyPreview.id}/undo`,
        "POST",
        undefined,
        "Could not undo the apply",
      );
      if (!mountedRef.current) return;
      setApplyPreview(started);
      setApplying(true);
      poll.current?.();
      poll.current = startPoll(() => {
        void checkApply(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the apply");
    } finally {
      setLoading(false);
    }
  }

  const appliedAPRuns = apApplies.filter((a) => a.status === "applied");
  async function prepareSSID() {
    if (!ssidSource) return;
    const [kind, rawID] = ssidSource.includes(":") ? ssidSource.split(":", 2) : ["ap", ssidSource];
    const built = buildSsidPreviewPayload({
      targetKind: kind === "router" ? "router" : "ap",
      apApplyID: kind === "router" ? "" : rawID,
      routerApplyID: kind === "router" ? rawID : "",
      mode: ssidMode,
      existingSection,
      ssid,
      passphrase,
      acknowledgeReconnect: ssidAck,
    });
    if (!built.ok) {
      setError(built.error);
      return;
    }
    setLoading(true);
    setError("");
    setSSIDNotice("");
    try {
      setSSIDApply(
        await apiJSON<VlanSSIDRun>(
          "/api/network/vlan-ssid-applies/preview",
          "POST",
          built.body,
          "Could not preview the Wi-Fi mapping",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the Wi-Fi mapping");
    } finally {
      setLoading(false);
    }
  }
  async function checkSSID(id: number) {
    try {
      const list = await apiJSON<VlanSSIDRun[]>(
        "/api/network/vlan-ssid-applies",
        "GET",
        undefined,
        "Could not load SSID applies",
      );
      setSSIDApplies(list);
      const row = list.find((x) => x.id === id);
      if (!row) {
        if (ssidPoll.current) {
          ssidPoll.current?.();
          ssidPoll.current = null;
        }
        setSSIDApplying(false);
        return;
      }
      setSSIDApply(row);
      if (["applied", "failed", "undone"].includes(row.status)) {
        setSSIDApplying(false);
        if (ssidPoll.current) {
          ssidPoll.current?.();
          ssidPoll.current = null;
        }
        setSSIDNotice(
          row.status === "applied"
            ? "SSID applied on the access point, read back and confirmed."
            : row.status === "undone"
              ? "Undone: the SSID was removed."
              : "Wi-Fi mapping finished: " + (row.detail || row.status),
        );
      }
    } catch {
      /* retry */
    }
  }
  async function startSSID() {
    if (!ssidApply || !ssidAck) return;
    setLoading(true);
    setError("");
    setSSIDNotice("");
    try {
      const started = await apiJSON<VlanSSIDRun>(
        `/api/network/vlan-ssid-applies/${ssidApply.id}/apply`,
        "POST",
        { acknowledge_reconnect: true },
        "Could not apply the SSID",
      );
      if (!mountedRef.current) return;
      setSSIDApply(started);
      setSSIDApplying(true);
      ssidPoll.current?.();
      ssidPoll.current = startPoll(() => {
        void checkSSID(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the SSID");
    } finally {
      setLoading(false);
    }
  }
  async function undoSSID() {
    if (!ssidApply || !ssidUndoAck) return;
    setLoading(true);
    setError("");
    setSSIDNotice("");
    try {
      const started = await apiJSON<VlanSSIDRun>(
        `/api/network/vlan-ssid-applies/${ssidApply.id}/undo`,
        "POST",
        { acknowledge_reconnect: true },
        "Could not undo the SSID",
      );
      if (!mountedRef.current) return;
      setSSIDApply(started);
      setSSIDApplying(true);
      ssidPoll.current?.();
      ssidPoll.current = startPoll(() => {
        void checkSSID(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the SSID");
    } finally {
      setLoading(false);
    }
  }

  if (apOnly) {
    return (
      <div className="network-plan">
        <RouterRequiredCard
          action="preview_vlan_apply"
          role={role}
          simple={simple}
          onAddRouter={onAddRouter}
        />
        <WidgetBoundary name="Link by Wi-Fi">
          <LinkByWifiCard role={role} simple={simple} />
        </WidgetBoundary>
      </div>
    );
  }
  // The guided wizard is the page. Administrators find the full plan in Fine-tune under it.
  const wizard = (
    <>
      <VlanWizard isAdmin={isAdmin} />
      {/* The Link by Wi-Fi card is where the automatic Wi-Fi software swap lives. */}
      <WidgetBoundary name="Link by Wi-Fi">
        <LinkByWifiCard role={role} simple={simple} />
      </WidgetBoundary>
    </>
  );
  if (!isAdmin) return <div className="network-plan">{wizard}</div>;

  const apDevices = devices.filter((d) => d.role === "access_point");
  const appliedRouterRuns = applies.filter((a) => a.status === "applied");
  async function prepareAPApply() {
    if (!routerRunID || !apTarget) return;
    setLoading(true);
    setError("");
    setAPNotice("");
    try {
      setAPApply(
        await apiJSON<VlanAPApplyRun>(
          "/api/network/vlan-ap-applies/preview",
          "POST",
          { router_run_id: Number(routerRunID), ap_device_id: apTarget },
          "Could not preview the AP apply",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the AP apply");
    } finally {
      setLoading(false);
    }
  }
  async function checkAPApply(id: number) {
    try {
      const list = await apiJSON<VlanAPApplyRun[]>(
        "/api/network/vlan-ap-applies",
        "GET",
        undefined,
        "Could not load AP applies",
      );
      setAPApplies(list);
      const row = list.find((x) => x.id === id);
      if (!row) return;
      setAPApply(row);
      if (["applied", "failed", "rolled_back", "undone"].includes(row.status)) {
        setAPApplying(false);
        if (apPoll.current) {
          apPoll.current?.();
          apPoll.current = null;
        }
        setAPNotice(
          row.status === "applied"
            ? "Applied on the access point, read back and confirmed."
            : row.status === "undone"
              ? "Undone: the previous AP configuration was restored."
              : "AP apply finished: " + (row.detail || row.status),
        );
      }
    } catch {
      /* retry */
    }
  }
  async function startAPApply() {
    if (!apApply || !apAck) return;
    setLoading(true);
    setError("");
    setAPNotice("");
    try {
      const started = await apiJSON<VlanAPApplyRun>(
        `/api/network/vlan-ap-applies/${apApply.id}/apply`,
        "POST",
        undefined,
        "Could not start the AP apply",
      );
      if (!mountedRef.current) return;
      setAPApply(started);
      setAPApplying(true);
      apPoll.current?.();
      apPoll.current = startPoll(() => {
        void checkAPApply(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not start the AP apply");
    } finally {
      setLoading(false);
    }
  }
  async function undoAPApply() {
    if (!apApply || !apUndoAck) return;
    setLoading(true);
    setError("");
    setAPNotice("");
    try {
      const started = await apiJSON<VlanAPApplyRun>(
        `/api/network/vlan-ap-applies/${apApply.id}/undo`,
        "POST",
        undefined,
        "Could not undo the AP apply",
      );
      if (!mountedRef.current) return;
      setAPApply(started);
      setAPApplying(true);
      apPoll.current?.();
      apPoll.current = startPoll(() => {
        void checkAPApply(started.id);
      }, 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the AP apply");
    } finally {
      setLoading(false);
    }
  }

  const blockers = plan?.findings.filter((f) => f.severity === "blocker") ?? [];
  const warnings = plan?.findings.filter((f) => f.severity === "warning") ?? [];
  const notes = plan?.findings.filter((f) => f.severity === "note") ?? [];
  const routerPlan = plan?.devices.find((d) => d.role === "router");
  const routerBlockers =
    plan?.findings.filter(
      (f) => f.severity === "blocker" && (!f.device_id || f.device_id === routerPlan?.device_id),
    ) ?? [];
  return (
    <div className="network-plan">
      {wizard}
      <FineTune items={["Full network plan", "Router and access point steps"]}>
        <Card
          icon={<Network size={18} />}
          title="What to separate"
          tone="green"
          subtitle="Pick a preset and let OpenManage work out the VLAN. This only reads the devices."
        >
          <div className="network-plan-form">
            <Select
              label="Preset"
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
              options={presets.map((p) => ({ value: p.key, label: p.label }))}
            />
            <p className="muted">{presets.find((p) => p.key === preset)?.description}</p>
            <div className="ui-controls-row">
              <Field
                label="Interface ID (optional)"
                help="1–12 lowercase letters, digits or _ (e.g. guest). Hyphens and capitals are auto-converted."
              >
                <TextInput value={name} maxLength={12} placeholder="guest" onChange={setName} />
              </Field>
              <Field label="VLAN id (optional)" help="Leave empty for a suggested ID.">
                <TextInput
                  value={vlanID}
                  inputMode="numeric"
                  placeholder="suggested"
                  onChange={(v) => setVLANID(v.replace(/\D/g, "").slice(0, 4))}
                />
              </Field>
              <Field label="Subnet (optional)" help="Leave empty for a suggested subnet.">
                <TextInput
                  value={subnet}
                  placeholder="suggested, e.g. 192.168.20.0/24"
                  onChange={setSubnet}
                />
              </Field>
            </div>
            {(preset === "iot" || preset === "custom") && (
              <div className="ui-controls-row">
                <Field label="Home Assistant address (optional)" help="Pinhole target.">
                  <TextInput
                    value={homeAssistantIP}
                    placeholder="for example 192.168.1.50"
                    onChange={(v) => setHomeAssistantIP(v.trim())}
                  />
                </Field>
              </div>
            )}
            {(preset === "cameras" || preset === "custom") && (
              <div className="ui-controls-row">
                <Field label="NVR address (optional)" help="Pinhole target.">
                  <TextInput
                    value={nvrIP}
                    placeholder="for example 192.168.1.60"
                    onChange={(v) => setNVRIP(v.trim())}
                  />
                </Field>
                <Field label="NVR ports" help="Default 554.">
                  <TextInput value={nvrPorts} placeholder="554" onChange={setNVRPorts} />
                </Field>
              </div>
            )}
            {preset !== "guest" && (
              <Field
                label="Your own rules (optional)"
                help="address:port or address:port/udp, comma separated. Each lets this network start connections to that one home address."
              >
                <TextInput
                  value={extraPinholes}
                  placeholder="192.168.1.50:8123, 192.168.1.51:5353/udp"
                  onChange={setExtraPinholes}
                />
              </Field>
            )}
            <Disclosure title="Advanced: wired access ports on this VLAN (V6, opt-in)">
              <div className="ui-controls-row">
                <Field
                  label="Router ports to move (optional)"
                  help="Comma or space separated port names (e.g. lan2, lan3). Management and uplink ports are refused."
                >
                  <TextInput
                    value={accessPortsText}
                    placeholder="lan3"
                    onChange={setAccessPortsText}
                  />
                </Field>
              </div>
              {accessPortsText.trim() !== "" && (
                <Checkbox
                  checked={ackDisconnect}
                  onChange={setAckDisconnect}
                  label="I understand moving these wired ports to another VLAN disconnects anything plugged into them now."
                />
              )}
            </Disclosure>
            <Disclosure title="Advanced: servers for this VLAN">
              <div className="ui-controls-row">
                <Field label="DNS servers (optional)" help="Router answers DNS by default.">
                  <TextInput
                    value={dnsServers}
                    placeholder="192.168.1.53, 192.168.1.53:5353"
                    onChange={setDNSServers}
                  />
                </Field>
                <Field label="NTP servers (optional)" help="Router provides time by default.">
                  <TextInput
                    value={ntpServers}
                    placeholder="192.168.1.53"
                    onChange={setNTPServers}
                  />
                </Field>
                <Field label="DHCP servers (optional)" help="Router assigns leases by default.">
                  <TextInput
                    value={dhcpServers}
                    placeholder="192.168.1.54"
                    onChange={setDHCPServers}
                  />
                </Field>
              </div>
              <p className="muted">
                Add servers as <code>address</code> or <code>address:port</code>, comma separated. A
                non-53 DNS port is only reachable by clients configured to use it; DHCP option 6
                cannot carry a port. A DHCP server outside this VLAN needs a relay on the router.
              </p>
            </Disclosure>
            {preset !== "guest" && (
              <div className="network-plan-checks">
                <Checkbox checked={internet} onChange={setInternet} label="Internet access" />
                <Checkbox
                  checked={lanReach}
                  onChange={setLANReach}
                  label="This network may reach Home Assistant / chosen targets (pinholes only)"
                />
                <Checkbox
                  checked={lanReaches}
                  onChange={setLANReaches}
                  label="The main LAN may reach this network"
                />
              </div>
            )}
            <div>
              <Button
                variant="primary"
                icon={<ListChecks size={15} />}
                busy={loading}
                onClick={() => build()}
              >
                Build plan
              </Button>
            </div>
          </div>
        </Card>

        {error && (
          <Callout tone="error" icon={<AlertTriangle size={16} />}>
            {error}
          </Callout>
        )}

        {plan && (
          <>
            <Card
              icon={<RefreshCw size={18} />}
              title={`${plan.name} · VLAN ${plan.vlan_id}`}
              tone="indigo"
              subtitle={`${plan.subnet} · gateway ${plan.gateway}. ${plan.auto_id ? "VLAN id suggested; " : ""}${plan.auto_subnet ? "subnet suggested. " : ""}Plan only: nothing was written.`}
            >
              {blockers.length > 0 || warnings.length > 0 ? (
                <div className="network-plan-findings">
                  {[...blockers, ...warnings].map((f, i) => (
                    <Callout key={f.code + i} tone={f.severity === "blocker" ? "error" : "warn"}>
                      {f.device_name && <b>{f.device_name}: </b>}
                      {f.text}
                      {needsReach(f.code, f.device_id) && (
                        <>
                          {" "}
                          <CheckDeviceButton
                            deviceId={f.device_id ?? ""}
                            deviceName={f.device_name}
                            onDone={() => void build()}
                          />
                        </>
                      )}
                    </Callout>
                  ))}
                </div>
              ) : (
                <Callout tone="info" title="No blockers.">
                  The plan can be applied in a later step. Until then, nothing on any device
                  changes.
                </Callout>
              )}
              {notes.length > 0 && (
                <details className="network-plan-notes">
                  <summary>Notes ({notes.length})</summary>
                  {notes.map((f, i) => (
                    <p key={f.code + i} className="muted">
                      {f.text}
                    </p>
                  ))}
                </details>
              )}
            </Card>

            <HoracoSwitchRecipe recipes={plan.switch_recipe} switches={plan.switches} />

            <Card
              icon={<Network size={18} />}
              title="Per-device changes"
              tone="blue"
              subtitle="The exact configuration OpenManage would add through the Section 3 workflow."
            >
              {plan.devices.length === 0 && <div className="muted">No device changes.</div>}
              {plan.devices.map((d) => (
                <Disclosure
                  key={d.device_id}
                  title={d.device_name}
                  icon={
                    <StatusPill
                      tone={d.status === "blocked" ? "bad" : d.status === "ready" ? "ok" : "mute"}
                    >
                      {d.status === "blocked"
                        ? "Blocked"
                        : d.status === "ready"
                          ? "Ready"
                          : "Unchanged"}
                    </StatusPill>
                  }
                  count={d.changes.length}
                >
                  {d.reason && (
                    <Callout tone="error" icon={<AlertTriangle size={16} />}>
                      {d.reason}
                    </Callout>
                  )}
                  {d.reason_code === "dhcp_duid" && (
                    <ReserveAddress deviceId={d.device_id} deviceName={d.device_name} />
                  )}
                  {d.summary.length > 0 && (
                    <ul className="network-plan-summary">
                      {d.summary.map((s) => (
                        <li key={s}>{s}</li>
                      ))}
                    </ul>
                  )}
                  <ConfigDiff changes={d.changes} />
                </Disclosure>
              ))}
            </Card>

            {routerPlan && routerBlockers.length === 0 && (
              <Card
                icon={<Play size={18} />}
                title="Apply on the router"
                tone="green"
                subtitle="V4 applies the router changes only. Access points wait for V5; undo restores the exact previous router configuration."
              >
                {applyNotice && <Callout tone="info">{applyNotice}</Callout>}
                {!applyPreview && (
                  <Button
                    variant="secondary"
                    icon={<Play size={15} />}
                    busy={loading}
                    onClick={() => prepareApply()}
                  >
                    Preview router apply
                  </Button>
                )}
                {applyPreview && applyPreview.status === "previewed" && (
                  <>
                    <p className="muted">
                      Router: <b>{applyPreview.router_name}</b>. {applyPreview.changes.length}{" "}
                      configuration change{applyPreview.changes.length === 1 ? "" : "s"}; the 60
                      second automatic rollback is armed first.
                      {movesAddress(applyPreview.changes)
                        ? " It also moves the router's own address to br-lan.1 (same address), which does not answer for a few seconds."
                        : ""}
                    </p>
                    <ConfigDiff changes={applyPreview.changes} />
                    <Checkbox
                      checked={applyAck}
                      onChange={setApplyAck}
                      label="I understand the router network configuration is written now, with a 60 second automatic rollback and a fresh-connection check."
                    />
                    <Button
                      variant="primary"
                      icon={<Play size={15} />}
                      disabled={!applyAck || applying}
                      busy={loading}
                      onClick={() => startApply()}
                    >
                      Apply on router
                    </Button>
                  </>
                )}
                {applyPreview &&
                  (applyPreview.status === "applying" || applyPreview.status === "undoing") && (
                    <div className="muted">
                      {applyPreview.status === "undoing" ? (
                        <Loading label="Undoing the applied changes…" />
                      ) : (
                        <Loading label="Applying on the router…" />
                      )}
                    </div>
                  )}
                {applyPreview && applyPreview.status === "applied" && (
                  <>
                    <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
                      {applyPreview.detail || "Applied."}
                    </Callout>
                    <Checkbox
                      checked={undoAck}
                      onChange={setUndoAck}
                      label="I understand undo restores the exact previous router configuration, with a 60 second automatic rollback too."
                    />
                    <Button
                      variant="secondary"
                      icon={<Undo2 size={15} />}
                      disabled={!undoAck || applying}
                      busy={loading}
                      onClick={() => undoApply()}
                    >
                      Undo on router
                    </Button>
                    {error && <Callout tone="error">{error}</Callout>}
                  </>
                )}
                {applyPreview &&
                  ["failed", "rolled_back", "undone"].includes(applyPreview.status) && (
                    <Callout tone={applyPreview.status === "undone" ? "ok" : "error"}>
                      {applyPreview.detail || applyPreview.status}
                    </Callout>
                  )}
                {applies.length > 0 && (
                  <details className="network-plan-notes">
                    <summary>Recent applies ({applies.length})</summary>
                    <p className="muted">Select an applied run to undo it.</p>
                    <DataTable
                      columns={[
                        { key: "id", label: "RUN", render: (a) => "#" + a.id },
                        { key: "vlan", label: "VLAN", render: (a) => String(a.vlan_id) },
                        { key: "name", label: "NETWORK", render: (a) => a.name },
                        {
                          key: "status",
                          label: "RESULT",
                          render: (a) => (
                            <StatusPill
                              tone={
                                a.status === "applied"
                                  ? "ok"
                                  : a.status === "failed" || a.status === "rolled_back"
                                    ? "bad"
                                    : "mute"
                              }
                            >
                              {a.status}
                            </StatusPill>
                          ),
                        },
                        {
                          key: "when",
                          label: "WHEN",
                          render: (a) => timeAgo(a.finished_at || a.started_at || a.created_at),
                        },
                      ]}
                      rows={applies}
                      rowKey={(a) => a.id}
                      empty="No applies yet."
                      onRowClick={(a) => {
                        setApplyPreview(a);
                        setUndoAck(false);
                        setApplyAck(false);
                        setApplyNotice("");
                        if (a.status === "applied") setRouterRunID(String(a.id));
                      }}
                    />
                  </details>
                )}
              </Card>
            )}

            {apDevices.length > 0 && (
              <Card
                icon={<Network size={18} />}
                title="Apply on an access point"
                tone="green"
                subtitle="Extends a router VLAN that is already applied. This tags one AP's trunk/uplink and adds the address-less interface; attach an SSID in the Wi-Fi card below."
              >
                {apNotice && <Callout tone="info">{apNotice}</Callout>}
                {appliedRouterRuns.length === 0 && (
                  <Callout tone="info">
                    Apply the router first; the access-point step extends an applied router VLAN.
                  </Callout>
                )}
                {!apApply && appliedRouterRuns.length > 0 && (
                  <>
                    <div className="ui-controls-row">
                      <Select
                        label="Applied router run"
                        value={routerRunID}
                        onChange={setRouterRunID}
                        options={[
                          { value: "", label: "Choose an applied router run" },
                          ...appliedRouterRuns.map((a) => ({
                            value: String(a.id),
                            label: "#" + a.id + " · " + a.name + " · VLAN " + a.vlan_id,
                          })),
                        ]}
                      />
                      <Select
                        label="Access point"
                        value={apTarget}
                        onChange={(v) => {
                          setAPTarget(v);
                          setAPAck(false);
                        }}
                        options={[
                          { value: "", label: "Choose an access point" },
                          ...apDevices.map((d) => ({ value: d.id, label: d.name })),
                        ]}
                      />
                    </div>
                    <Button
                      variant="secondary"
                      icon={<Play size={15} />}
                      disabled={!apTarget || !routerRunID}
                      busy={loading}
                      onClick={() => prepareAPApply()}
                    >
                      Preview AP apply
                    </Button>
                  </>
                )}
                {apApply && !["applying", "undoing"].includes(apApply.status) && (
                  <Button
                    variant="secondary"
                    onClick={() => {
                      setAPApply(null);
                      setAPNotice("");
                    }}
                  >
                    Preview another AP
                  </Button>
                )}
                {apApply && apApply.status === "previewed" && (
                  <>
                    <p className="muted">
                      Access point: <b>{apApply.ap_name}</b> · {apApply.name} · VLAN{" "}
                      {apApply.vlan_id}. {apApply.changes.length} configuration change
                      {apApply.changes.length === 1 ? "" : "s"}; the 60 second automatic rollback is
                      armed first.
                      {movesAddress(apApply.changes)
                        ? " It also moves the access point's own address to br-lan.1 (same address), which does not answer for a few seconds."
                        : ""}
                    </p>
                    <ConfigDiff changes={apApply.changes} />
                    <Checkbox
                      checked={apAck}
                      onChange={setAPAck}
                      label="I understand this writes the access point network configuration now, with a 60 second automatic rollback and a fresh-connection check."
                    />
                    <Button
                      variant="primary"
                      icon={<Play size={15} />}
                      disabled={!apAck || apApplying}
                      busy={loading}
                      onClick={() => startAPApply()}
                    >
                      Apply on this AP
                    </Button>
                  </>
                )}
                {apApply && (apApply.status === "applying" || apApply.status === "undoing") && (
                  <div className="muted">
                    {apApply.status === "undoing" ? (
                      <Loading label="Undoing the AP change…" />
                    ) : (
                      <Loading label="Applying on the access point…" />
                    )}
                  </div>
                )}
                {apApply && apApply.status === "applied" && (
                  <>
                    <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
                      {apApply.detail || "Applied."}
                    </Callout>
                    <Checkbox
                      checked={apUndoAck}
                      onChange={setAPUndoAck}
                      label="I understand undo restores the previous access point configuration, with a 60 second automatic rollback too."
                    />
                    <Button
                      variant="secondary"
                      icon={<Undo2 size={15} />}
                      disabled={!apUndoAck || apApplying}
                      busy={loading}
                      onClick={() => undoAPApply()}
                    >
                      Undo on this AP
                    </Button>
                    {error && <Callout tone="error">{error}</Callout>}
                  </>
                )}
                {apApply && ["failed", "rolled_back", "undone"].includes(apApply.status) && (
                  <Callout tone={apApply.status === "undone" ? "ok" : "error"}>
                    {apApply.detail || apApply.status}
                  </Callout>
                )}
                {apApplies.length > 0 && (
                  <details className="network-plan-notes">
                    <summary>Recent AP applies ({apApplies.length})</summary>
                    <p className="muted">Select an applied AP run to undo it.</p>
                    <DataTable
                      columns={[
                        { key: "id", label: "RUN", render: (a) => "#" + a.id },
                        { key: "vlan", label: "VLAN", render: (a) => String(a.vlan_id) },
                        { key: "ap", label: "ACCESS POINT", render: (a) => a.ap_name },
                        {
                          key: "status",
                          label: "RESULT",
                          render: (a) => (
                            <StatusPill
                              tone={
                                a.status === "applied"
                                  ? "ok"
                                  : a.status === "failed" || a.status === "rolled_back"
                                    ? "bad"
                                    : "mute"
                              }
                            >
                              {a.status}
                            </StatusPill>
                          ),
                        },
                        {
                          key: "when",
                          label: "WHEN",
                          render: (a) => timeAgo(a.finished_at || a.started_at || a.created_at),
                        },
                      ]}
                      rows={apApplies}
                      rowKey={(a) => a.id}
                      empty="No AP applies yet."
                      onRowClick={(a) => {
                        setAPApply(a);
                        setAPUndoAck(false);
                        setAPAck(false);
                        setAPNotice("");
                      }}
                    />
                  </details>
                )}
              </Card>
            )}

            <VlanExtras routerRuns={appliedRouterRuns} apDevices={apDevices} />

            {(appliedAPRuns.length > 0 || appliedRouterRuns.length > 0) && (
              <Card
                icon={<Network size={18} />}
                title="Wi-Fi for this VLAN (AP or router)"
                tone="green"
                subtitle="Add a new SSID (V5b) or move an existing one without changing its password (V7). Apply one device at a time."
              >
                {ssidNotice && <Callout tone="info">{ssidNotice}</Callout>}
                {!ssidApply && (
                  <>
                    <div className="ui-controls-row">
                      <Select
                        label="Target run"
                        value={ssidSource}
                        onChange={setSSIDSource}
                        options={[
                          { value: "", label: "Choose an applied AP or router run" },
                          ...appliedAPRuns.map((a) => ({
                            value: "ap:" + a.id,
                            label: "AP #" + a.id + " · " + a.ap_name + " · VLAN " + a.vlan_id,
                          })),
                          ...appliedRouterRuns.map((r) => ({
                            value: "router:" + r.id,
                            label:
                              "Router #" + r.id + " · " + r.router_name + " · VLAN " + r.vlan_id,
                          })),
                        ]}
                      />
                      <Select
                        label="Action"
                        value={ssidMode}
                        onChange={(v) => setSSIDMode(v === "move" ? "move" : "new")}
                        options={[
                          { value: "new", label: "New SSID (V5b)" },
                          { value: "move", label: "Move existing SSID (V7)" },
                        ]}
                      />
                    </div>
                    {ssidMode === "new" ? (
                      <div className="ui-controls-row">
                        <Field label="SSID">
                          <TextInput
                            value={ssid}
                            maxLength={32}
                            placeholder="for example Guest Wi-Fi"
                            onChange={setSSID}
                          />
                        </Field>
                        <Field label="Passphrase" help="Leave blank to generate one.">
                          <TextInput value={passphrase} maxLength={63} onChange={setPassphrase} />
                        </Field>
                      </div>
                    ) : (
                      <>
                        <Field
                          label="Existing Wi-Fi section"
                          help="Changes only wireless.<section>.network; SSID and password stay unchanged."
                        >
                          <TextInput
                            value={existingSection}
                            placeholder="default_radio0"
                            onChange={setExistingSection}
                          />
                        </Field>
                        <Checkbox
                          checked={ssidAck}
                          onChange={setSSIDAck}
                          label="I understand moving an existing SSID makes its clients reconnect, with a 60 second automatic rollback."
                        />
                      </>
                    )}
                    <Button
                      variant="secondary"
                      icon={<Play size={15} />}
                      disabled={
                        !ssidSource ||
                        (ssidMode === "new" ? !ssid.trim() : !existingSection.trim() || !ssidAck)
                      }
                      busy={loading}
                      onClick={() => prepareSSID()}
                    >
                      Preview SSID
                    </Button>
                  </>
                )}
                {ssidApply && ssidApply.status === "previewed" && (
                  <>
                    <p className="muted">
                      <b>{ssidApply.ssid}</b> · {ssidApply.name} · VLAN {ssidApply.vlan_id} on{" "}
                      {ssidApply.ap_name}. {ssidApply.changes.length} configuration change
                      {ssidApply.changes.length === 1 ? "" : "s"}.
                    </p>
                    {ssidApply.passphrase && (
                      <Callout tone="info">
                        <b>New passphrase (shown once):</b> <code>{ssidApply.passphrase}</code>
                        <br />
                        <small>
                          Write it down or send it before applying. It is not shown again.
                        </small>
                      </Callout>
                    )}
                    <ConfigDiff changes={ssidApply.changes} />
                    <Checkbox
                      checked={ssidAck}
                      onChange={setSSIDAck}
                      label="I understand Wi-Fi clients on this AP may briefly reconnect, with a 60 second automatic rollback and a fresh-connection check."
                    />
                    <Button
                      variant="primary"
                      icon={<Play size={15} />}
                      disabled={!ssidAck || ssidApplying}
                      busy={loading}
                      onClick={() => startSSID()}
                    >
                      Apply SSID
                    </Button>
                    <Button
                      variant="secondary"
                      onClick={() => {
                        setSSIDApply(null);
                        setSSIDNotice("");
                      }}
                    >
                      Preview another SSID
                    </Button>
                  </>
                )}
                {ssidApply &&
                  (ssidApply.status === "applying" || ssidApply.status === "undoing") && (
                    <div className="muted">
                      {ssidApply.status === "undoing" ? (
                        <Loading label="Removing the SSID…" />
                      ) : (
                        <Loading label="Applying the SSID…" />
                      )}
                    </div>
                  )}
                {ssidApply && ssidApply.status === "applied" && (
                  <>
                    <Callout tone="ok" icon={<CheckCircle2 size={16} />}>
                      {ssidApply.detail || "Applied."}
                    </Callout>
                    <Checkbox
                      checked={ssidUndoAck}
                      onChange={setSSIDUndoAck}
                      label="I understand removing the SSID disconnects its clients, with a 60 second automatic rollback too."
                    />
                    <Button
                      variant="secondary"
                      icon={<Undo2 size={15} />}
                      disabled={!ssidUndoAck || ssidApplying}
                      busy={loading}
                      onClick={() => undoSSID()}
                    >
                      Remove SSID
                    </Button>
                  </>
                )}
                {ssidApply && ["failed", "undone", "expired"].includes(ssidApply.status) && (
                  <Callout tone={ssidApply.status === "undone" ? "ok" : "error"}>
                    {ssidApply.detail || ssidApply.status}
                  </Callout>
                )}
                {ssidApply && ssidApply.status === "failed" && (
                  <>
                    <p className="muted">
                      The apply failed. The SSID may still be live on the access point if the
                      rollback could not run; remove it here.
                    </p>
                    <Checkbox
                      checked={ssidUndoAck}
                      onChange={setSSIDUndoAck}
                      label="I understand removing the SSID disconnects its clients, with a 60 second automatic rollback too."
                    />
                    <Button
                      variant="secondary"
                      icon={<Undo2 size={15} />}
                      disabled={!ssidUndoAck || ssidApplying}
                      busy={loading}
                      onClick={() => undoSSID()}
                    >
                      Remove SSID
                    </Button>
                  </>
                )}
                {ssidApply &&
                  ["applied", "failed", "undone", "expired"].includes(ssidApply.status) && (
                    <Button
                      variant="secondary"
                      onClick={() => {
                        setSSIDApply(null);
                        setSSIDNotice("");
                      }}
                    >
                      Preview another SSID
                    </Button>
                  )}
                {ssidApplies.length > 0 && (
                  <details className="network-plan-notes">
                    <summary>Recent SSID runs ({ssidApplies.length})</summary>
                    <p className="muted">
                      Select an applied SSID run to remove it. The passphrase is never shown again.
                    </p>
                    <DataTable
                      columns={[
                        { key: "id", label: "RUN", render: (a) => "#" + a.id },
                        { key: "ssid", label: "SSID", render: (a) => a.ssid },
                        { key: "ap", label: "ACCESS POINT", render: (a) => a.ap_name },
                        {
                          key: "status",
                          label: "RESULT",
                          render: (a) => (
                            <StatusPill
                              tone={
                                a.status === "applied"
                                  ? "ok"
                                  : a.status === "failed"
                                    ? "bad"
                                    : "mute"
                              }
                            >
                              {a.status}
                            </StatusPill>
                          ),
                        },
                        {
                          key: "when",
                          label: "WHEN",
                          render: (a) => timeAgo(a.finished_at || a.started_at || a.created_at),
                        },
                      ]}
                      rows={ssidApplies}
                      rowKey={(a) => a.id}
                      empty="No SSID runs yet."
                      onRowClick={(a) => {
                        if (["applied", "failed", "undone"].includes(a.status)) {
                          setSSIDApply(a);
                          setSSIDUndoAck(false);
                          setSSIDAck(false);
                          setSSIDNotice("");
                        } else {
                          setSSIDNotice(
                            "Old previews cannot be applied; preview the SSID again. A generated passphrase is shown only at preview time.",
                          );
                        }
                      }}
                    />
                  </details>
                )}
              </Card>
            )}

            <Callout tone="info" title="Read-only plan.">
              The LAN, its subnet, DHCP, management address and existing SSIDs are not touched.
              Router and AP apply/undo use the normal 60 second rollback. A new SSID is created only
              in the Wi-Fi card and its passphrase is shown once.
            </Callout>
          </>
        )}
      </FineTune>
    </div>
  );
}
