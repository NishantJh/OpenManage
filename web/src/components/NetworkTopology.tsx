import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Cable, Network, Pencil, Plus, RefreshCw, Trash2, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import { fetchConnectionLinks, runConnectionProbe } from "../connectionsApi";
import { isApOnlyMode, routerKindOf } from "../networkMode";
import { useNetworkState, useSharedUsage } from "../networkState";
import { navigate } from "../nav";
import { connectionLook, linkLookWord, switchNodeID } from "../topologyGraph";
import type {
  ConnectionLink,
  DeviceSettings,
  LinkEvent,
  NetworkPort,
  NetworkSwitch,
  NetworkTopology,
  PortProbeResponse,
  Role,
  UsageInterface,
  WifiClient,
} from "../types";
import {
  Button,
  Callout,
  Card,
  DataTable,
  Disclosure,
  EmptyState,
  Field,
  PortIcon,
  Segmented,
  Select,
  StatusPill,
  TextInput,
  timeAgo,
  useConfirm,
} from "./ui";
import NetworkTopologyGraph from "./NetworkTopologyGraph";
import InfraBoard from "./infra/InfraBoard";
import { deviceRadios } from "./deviceRadios";
import ConnectionAskCard from "./ConnectionAskCard";
import {
  CheckConnectionsButton,
  ConnectionConflictsCard,
  ProbeResultsPanel,
} from "./ConnectionsProbe";

const statusTone = { ready: "ok", unsupported: "warn", unreadable: "bad" } as const;
const statusText = {
  ready: "Ready",
  unsupported: "Not supported",
  unreadable: "Unreadable",
} as const;
const switchText: Record<string, string> = {
  dsa: "DSA switch",
  swconfig: "swconfig switch",
  bridge: "Software bridge",
  unknown: "Unknown",
};
const portKindText: Record<string, string> = {
  ethernet: "Ethernet",
  wifi: "Wi-Fi",
  bridge: "Bridge",
  conduit: "CPU port",
};
const linkText: Record<string, string> = {
  wired: "Wired cable",
  wifi: "Wireless backhaul",
  unknown: "Unknown",
};

const emptySwitchForm = {
  id: "",
  name: "",
  address: "",
  port_count: "",
  managed: false,
  notes: "",
  uplink_kind: "auto",
  uplink_name: "",
  uplink_port: "",
};
const portNotePattern = /^[A-Za-z0-9_.@:-]{1,32}$/;

function vlanText(vlans?: NetworkPort["vlans"]) {
  if (!vlans?.length) return "—";
  return vlans
    .map((v) => `VLAN ${v.id} ${v.tagged ? "tagged" : "untagged"}${v.pvid ? " (PVID)" : ""}`)
    .join(", ");
}

// A short human note on one port ("Living room TV"), edited in place. The note is display
// metadata only; saving an empty value removes it.
function PortNote({
  deviceID,
  port,
  label,
  onSaved,
}: {
  deviceID: string;
  port: string;
  label?: string;
  onSaved: (label: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(label ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const trigger = useRef<HTMLButtonElement>(null);
  const wasEditing = useRef(false);
  useEffect(() => {
    if (wasEditing.current && !editing) trigger.current?.focus();
    wasEditing.current = editing;
  }, [editing]);
  async function save() {
    setBusy(true);
    setError("");
    try {
      const saved = await apiJSON<{ port: string; label: string }>(
        `/api/devices/${encodeURIComponent(deviceID)}/wiring/ports`,
        "PATCH",
        { port, label: text.trim() },
        "Could not save the port note",
      );
      onSaved(saved.label);
      setEditing(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the port note");
    } finally {
      setBusy(false);
    }
  }
  if (!editing)
    return (
      <button
        ref={trigger}
        type="button"
        className="port-note"
        onClick={() => {
          setText(label ?? "");
          setError("");
          setEditing(true);
        }}
        title={label ? `Edit the note for ${port}` : `Add a note for ${port}`}
      >
        {label ? <span>{label}</span> : <span className="muted">Add note…</span>}
      </button>
    );
  return (
    <div className="port-note-edit">
      <TextInput
        size="sm"
        autoFocus
        ariaLabel={`Note for ${port}`}
        value={text}
        maxLength={80}
        disabled={busy}
        placeholder="e.g. Living room TV"
        onChange={setText}
        onKeyDown={(e) => {
          if (e.key === "Escape" && !busy) {
            setEditing(false);
            setError("");
          }
          if (e.key === "Enter") {
            e.preventDefault();
            void save();
          }
        }}
      />
      <Button size="sm" onClick={() => void save()} disabled={busy}>
        {busy ? "Saving…" : "Save"}
      </Button>
      <Button
        size="sm"
        variant="ghost"
        onClick={() => {
          setEditing(false);
          setError("");
        }}
        disabled={busy}
      >
        Cancel
      </Button>
      {error && <small className="error-text">{error}</small>}
    </div>
  );
}

// VLAN discovery, phase V1 (pillar 8). Reads every enrolled device live over SSH and
// shows ports, link state, existing VLANs and where each access point is plugged in.
// Read-only for devices: nothing is changed. The managed-switch inventory is the one
// stored exception, and OpenManage still never reads or configures those switches.
export default function NetworkTopologyPage({
  role,
  simple = false,
}: {
  role: Role;
  simple?: boolean;
}) {
  const isAdmin = role === "admin";
  const showExpertProbe = !simple && isAdmin;
  const loadSeq = useRef(0);
  const [topology, setTopology] = useState<NetworkTopology | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [probing, setProbing] = useState(false);
  const [probeError, setProbeError] = useState("");
  const [probeResult, setProbeResult] = useState<PortProbeResponse | null>(null);
  const [focusRequest, setFocusRequest] = useState<{
    id: string;
    openFix?: boolean;
    seq: number;
  } | null>(null);
  const [switches, setSwitches] = useState<NetworkSwitch[]>([]);
  const [clients, setClients] = useState<WifiClient[]>([]);
  const [clientWarning, setClientWarning] = useState("");
  // null means the connections endpoint could not be read; [] means it answered with no rows.
  const [connectionLinks, setConnectionLinks] = useState<ConnectionLink[] | null>(null);
  const networkState = useNetworkState();
  const refreshState = networkState.refresh;
  const apOnly = isApOnlyMode(networkState.state);
  const routerKind = routerKindOf(networkState.state);
  // C3 also puts the same rows in the shared snapshot; use them when the endpoint is missing.
  const sharedLinks = networkState.state?.links;
  const usage: UsageInterface[] = useSharedUsage()?.interfaces ?? [];
  const [linkEvents, setLinkEvents] = useState<LinkEvent[]>([]);
  const [channels, setChannels] = useState<Record<string, { band: string; channel: string }[]>>({});
  const [mapView, setMapView] = useState<"topology" | "infra">("topology");
  const [switchError, setSwitchError] = useState("");
  const [switchBusy, setSwitchBusy] = useState(false);
  const [switchForm, setSwitchForm] = useState(emptySwitchForm);
  const [addingSwitch, setAddingSwitch] = useState(false);
  const { confirm, dialog } = useConfirm();

  async function load(live = false) {
    if (!isAdmin) return;
    const seq = ++loadSeq.current;
    setLoading(true);
    setError("");
    setClientWarning("");
    try {
      const [t, c, l] = await Promise.all([
        apiJSON<NetworkTopology>(
          live ? "/api/network/topology/refresh" : "/api/network/topology",
          live ? "POST" : "GET",
          undefined,
          "Could not read the network topology",
        ),
        // A Wi-Fi client read failing (short database hiccup) must not hide the whole
        // topology card; the graph keeps its wired clients and the card says what is missing.
        apiJSON<WifiClient[]>(
          "/api/wifi-clients",
          "GET",
          undefined,
          "Could not load Wi-Fi clients",
        ).catch(() => null),
        // The connections feed is optional while C3 lands: no answer means the graph keeps
        // today's wiring/FDB drawing instead of showing an error for the whole page.
        fetchConnectionLinks(),
      ]);
      if (seq !== loadSeq.current) return;
      setTopology(t);
      setClients(c ?? []);
      // The change log is optional: a failed read leaves the last list.
      void apiJSON<{ events: LinkEvent[] }>("/api/network/link-events", "GET")
        .then((r) => seq === loadSeq.current && setLinkEvents(r.events))
        .catch(() => undefined);
      // A live read lets the resolver write fresh links, so the rows fetched alongside it can be
      // stale: read them again once the refresh is done.
      setConnectionLinks(live ? ((await fetchConnectionLinks()) ?? l) : l);
      if (seq !== loadSeq.current) return;
      if (live) void refreshState(); // a live read changes the wired clients too
      setClientWarning(
        c === null
          ? "Wi-Fi clients could not be read. The map shows wired clients only; refresh to try again."
          : "",
      );
    } catch (e) {
      if (seq === loadSeq.current)
        setError(e instanceof Error ? e.message : "Could not read the network topology");
    } finally {
      if (seq === loadSeq.current) setLoading(false);
    }
  }
  // One read of the saved links, used after a fix or its undo. Keeps the last good list on error.
  async function loadLinks() {
    const fresh = await fetchConnectionLinks();
    if (fresh !== null) setConnectionLinks(fresh);
  }
  // Store-only topology reload (no SSH) so Topology (old style) and the table below always match
  // connection changes made in Infrastructure or the switch editor.
  async function loadTopologyFromStore() {
    try {
      const t = await apiJSON<NetworkTopology>(
        "/api/network/topology",
        "GET",
        undefined,
        "Could not read the network topology",
      );
      setTopology(t);
    } catch {
      /* keep the last good topology snapshot on transient failure */
    }
  }
  // Switching between Topology and Infrastructure re-reads the store so neither view lags edits.
  useEffect(() => {
    if (!isAdmin) return;
    void Promise.all([loadLinks(), loadSwitches(), loadTopologyFromStore()]);
  }, [mapView, isAdmin]);
  async function refreshLinks() {
    await Promise.all([loadLinks(), loadSwitches(), loadTopologyFromStore()]);
    void refreshState();
  }
  async function runProbe() {
    if (!showExpertProbe || probing || loading) return;
    setProbing(true);
    setProbeError("");
    try {
      const res = await runConnectionProbe();
      setProbeResult(res);
      await Promise.all([load(false), loadSwitches()]);
      void refreshState();
    } catch (e) {
      setProbeError(e instanceof Error ? e.message : "Could not check connections");
    } finally {
      setProbing(false);
    }
  }
  async function loadSwitches() {
    try {
      setSwitches(
        await apiJSON<NetworkSwitch[]>(
          "/api/network/switches",
          "GET",
          undefined,
          "Could not load managed switches",
        ),
      );
    } catch (e) {
      setSwitchError(e instanceof Error ? e.message : "Could not load managed switches");
    }
  }
  async function saveSwitch() {
    const name = switchForm.name.trim();
    if (!name) {
      setSwitchError("Give the switch a name.");
      return;
    }
    setSwitchBusy(true);
    setSwitchError("");
    const body = {
      name,
      address: switchForm.address.trim(),
      port_count: Number(switchForm.port_count) || 0,
      managed: switchForm.managed,
      notes: switchForm.notes.trim(),
      uplink_kind: switchForm.uplink_kind || "auto",
      uplink_name: switchForm.uplink_kind === "switch" ? switchForm.uplink_name : "",
      uplink_port: switchForm.uplink_kind === "auto" ? "" : switchForm.uplink_port.trim(),
    };
    try {
      if (switchForm.id)
        await apiJSON<NetworkSwitch>(
          `/api/network/switches/${switchForm.id}`,
          "PATCH",
          body,
          "Could not save the switch",
        );
      else
        await apiJSON<NetworkSwitch>(
          "/api/network/switches",
          "POST",
          body,
          "Could not add the switch",
        );
      setSwitchForm(emptySwitchForm);
      setAddingSwitch(false);
      await refreshLinks();
    } catch (e) {
      setSwitchError(e instanceof Error ? e.message : "Could not save the switch");
    } finally {
      setSwitchBusy(false);
    }
  }
  async function removeSwitch(s: NetworkSwitch) {
    if (
      !(await confirm({
        title: "Remove switch?",
        body: `Remove "${s.name}" from the switch inventory? Access points keep their wiring.`,
        confirmLabel: "Remove switch",
        danger: true,
      }))
    )
      return;
    setSwitchError("");
    try {
      await apiJSON<{ ok: boolean }>(
        `/api/network/switches/${s.id}`,
        "DELETE",
        undefined,
        "Could not remove the switch",
      );
      if (switchForm.id === s.id) setSwitchForm(emptySwitchForm);
      await refreshLinks();
    } catch (e) {
      setSwitchError(e instanceof Error ? e.message : "Could not remove the switch");
    }
  }
  function editSwitch(s: NetworkSwitch) {
    setSwitchForm({
      id: s.id,
      name: s.name,
      address: s.address,
      port_count: String(s.port_count),
      managed: Boolean(s.managed),
      notes: s.notes,
      uplink_kind: s.uplink_kind || "auto",
      uplink_name: s.uplink_name || "",
      uplink_port: s.uplink_port || "",
    });
  }
  // Update one port's note in place; a reload would ask every device again.
  function setPortLabel(deviceID: string, port: string, label: string) {
    setTopology((t) =>
      t
        ? {
            ...t,
            devices: t.devices.map((d) =>
              d.device_id !== deviceID
                ? d
                : {
                    ...d,
                    ports: d.ports.map((p) =>
                      p.name !== port ? p : { ...p, label: label || undefined },
                    ),
                  },
            ),
          }
        : t,
    );
  }
  // Radio channels come from each device's stored settings (no device is contacted). Read only
  // when the Infrastructure tab is open, at most 12 devices.
  useEffect(() => {
    if (mapView !== "infra" || !topology) return;
    let live = true;
    void Promise.all(
      topology.devices.slice(0, 12).map((d) =>
        apiJSON<DeviceSettings>(
          "/api/devices/" + encodeURIComponent(d.device_id) + "/settings",
          "GET",
        )
          .then(
            (s) =>
              [
                d.device_id,
                deviceRadios(s).map((r) => ({ band: r.bandLabel, channel: r.channel })),
              ] as const,
          )
          .catch(() => null),
      ),
    ).then((rows) => {
      if (!live) return;
      setChannels(Object.fromEntries(rows.filter((r) => r !== null)));
    });
    return () => {
      live = false;
    };
  }, [mapView, topology]);
  useEffect(() => {
    void load();
    void loadSwitches();
  }, [isAdmin]);

  const devices = topology?.devices ?? [];
  const links = topology?.links ?? [];
  const storeLinks = connectionLinks ?? sharedLinks ?? [];
  const hasLinkFeed = connectionLinks !== null || sharedLinks !== undefined;
  // The table reads the same store rows as the map when the feed answered, so the two cannot
  // disagree about a device's parent. Rows for nodes missing from this read are left out too,
  // so the table never lists a box the map does not draw. The older seen-behind table stays as
  // the fallback.
  const topologyDeviceIDs = new Set(devices.map((d) => d.device_id));
  const topologySwitchIDs = new Set(switches.map((s) => s.id));
  const savedLinks = storeLinks.filter((l) =>
    l.child_kind === "device"
      ? topologyDeviceIDs.has(l.child_id)
      : l.child_kind === "switch"
        ? topologySwitchIDs.has(l.child_id)
        : false,
  );
  // C3's rows carry ids only; the names come from the devices and switches already on the page.
  const deviceNameByID = new Map(devices.map((d) => [d.device_id, d.device_name]));
  const switchNameByID = new Map(switches.map((s) => [s.id, s.name]));
  const linkNodeName = (kind: string, id: string) =>
    kind === "internet"
      ? "The internet"
      : kind === "device"
        ? deviceNameByID.get(id)
        : switchNameByID.get(id);
  const showSavedLinks = hasLinkFeed && savedLinks.length > 0;
  const conflictLinks = showExpertProbe ? savedLinks.filter((l) => l.state === "conflict") : [];
  const seenByDeviceId = new Map(links.map((l) => [l.device_id, l]));
  function fixConflict(l: ConnectionLink) {
    const nodeID =
      l.child_kind === "device"
        ? l.child_id
        : l.child_kind === "switch"
          ? switchNodeID(switchNameByID.get(l.child_id) ?? "")
          : "";
    if (!nodeID) return;
    setFocusRequest((prev) => ({
      id: nodeID,
      openFix: true,
      seq: (prev?.seq ?? 0) + 1,
    }));
  }
  const ready = devices.filter((d) => d.status === "ready").length;
  const switchGroups = new Map<string, { name: string; devices: typeof devices }>();
  for (const d of devices) {
    if (d.uplink_kind !== "switch") continue;
    const name = (d.uplink_name || "Unnamed switch").trim();
    const key = name.toLowerCase();
    const group = switchGroups.get(key) ?? { name, devices: [] };
    group.devices.push(d);
    switchGroups.set(key, group);
  }
  const switchList = [...switchGroups.values()].sort((a, b) => a.name.localeCompare(b.name));
  const declaredOnly = switchList.filter(
    (g) => !switches.some((s) => s.name.trim().toLowerCase() === g.name.trim().toLowerCase()),
  );
  const formOpen = addingSwitch || Boolean(switchForm.id);
  const apsBySwitch = new Map<string, typeof devices>();
  for (const d of devices) {
    if (d.uplink_kind !== "switch" || !d.uplink_name.trim()) continue;
    const key = d.uplink_name.trim().toLowerCase();
    const group = apsBySwitch.get(key) ?? [];
    group.push(d);
    apsBySwitch.set(key, group);
  }
  return (
    <div className="network-topology">
      <ConnectionAskCard role={role} />
      {!isAdmin && (
        <div className="notice">
          Live ports and VLANs are administrator-only. The switch inventory below is visible to any
          signed-in user.
        </div>
      )}
      {error && (
        <div className="error">
          <AlertTriangle size={17} />
          {error}
        </div>
      )}
      {isAdmin && (
        <Card
          icon={<Cable size={18} />}
          title="Topology"
          tone="green"
          subtitle={
            topology
              ? topology.source === "live"
                ? `Read from every enrolled device ${timeAgo(topology.checked_at)}. Nothing was changed.`
                : "Shown from what the devices last reported. Press Refresh to read them now. Nothing is changed."
              : "Shows each device's ports and network configuration. Nothing is changed."
          }
          action={
            showExpertProbe ? (
              <div className="ui-card-actions">
                <CheckConnectionsButton
                  probing={probing}
                  disabled={loading}
                  onClick={() => void runProbe()}
                />
                <Button
                  variant="secondary"
                  icon={<RefreshCw size={14} />}
                  busy={loading}
                  disabled={probing}
                  onClick={() => void load(true)}
                >
                  Refresh
                </Button>
              </div>
            ) : (
              <Button
                variant="secondary"
                icon={<RefreshCw size={14} />}
                busy={loading}
                onClick={() => void load(true)}
              >
                Refresh
              </Button>
            )
          }
        >
          {topology?.warnings?.map((w) => (
            <Callout key={w} tone="warn" icon={<AlertTriangle size={15} />}>
              {w}
            </Callout>
          ))}
          {clientWarning && (
            <Callout tone="warn" icon={<AlertTriangle size={15} />}>
              {clientWarning}
            </Callout>
          )}
          {!topology && !loading && !error && (
            <EmptyState picture="devices" title="No topology read yet." />
          )}
          {topology && devices.length === 0 && (
            <EmptyState
              picture="devices"
              title="No enrolled devices. Add and enroll a device first."
              action={<Button onClick={() => navigate("/devices")}>Open Devices</Button>}
            />
          )}
          {topology && devices.length > 0 && (
            <div className="infra-tabs">
              <Segmented
                label="Map view"
                value={mapView}
                onChange={setMapView}
                options={[
                  { value: "topology", label: "Topology" },
                  { value: "infra", label: "Infrastructure" },
                ]}
              />
            </div>
          )}
          {topology && devices.length > 0 && mapView === "infra" && (
            <InfraBoard
              devices={devices}
              switches={switches}
              links={storeLinks}
              topologyLinks={links}
              usage={usage}
              clients={clients}
              foreignName={apOnly ? "Your router" : undefined}
              linkEvents={linkEvents}
              channels={channels}
              loading={loading}
              onRefresh={() => void load(true)}
              canEdit={isAdmin}
              simple={simple}
              onLinksChanged={refreshLinks}
            />
          )}
          {topology && devices.length > 0 && mapView === "topology" && (
            <NetworkTopologyGraph
              devices={devices}
              links={links}
              switches={switches}
              clients={clients}
              usage={usage}
              connectionLinks={storeLinks}
              hasLinkFeed={hasLinkFeed}
              canEdit={isAdmin}
              simple={simple}
              apOnly={apOnly}
              routerKind={routerKind}
              focusRequest={focusRequest}
              onLinksChanged={refreshLinks}
            />
          )}
          {topology && devices.length > 0 && (
            <p className="muted">
              {apOnly
                ? "Showing your access points behind your unmanaged main router. Add an OpenWrt router to plan VLANs."
                : `${ready} of ${devices.length} device${devices.length === 1 ? "" : "s"} ready for VLAN planning. Management stays on the untagged default VLAN; a new VLAN is only added.`}
            </p>
          )}
          {showExpertProbe && <ProbeResultsPanel error={probeError} result={probeResult} />}
        </Card>
      )}

      {showExpertProbe && (
        <ConnectionConflictsCard
          conflicts={conflictLinks}
          seenByDeviceId={seenByDeviceId}
          nodeName={linkNodeName}
          onFix={fixConflict}
        />
      )}

      <Card
        icon={<Network size={18} />}
        title="Switches"
        tone="teal"
        subtitle="Switches you record by hand, plus any an access point says it connects through. OpenManage never reads or configures a switch."
        action={
          isAdmin && !formOpen ? (
            <Button
              size="sm"
              variant="secondary"
              icon={<Plus size={14} />}
              onClick={() => setAddingSwitch(true)}
            >
              Add switch
            </Button>
          ) : undefined
        }
      >
        {switchError && (
          <div className="error">
            <AlertTriangle size={17} />
            {switchError}
          </div>
        )}
        {!switchError && switches.length === 0 && declaredOnly.length === 0 && (
          <p className="muted">
            {isAdmin
              ? "No switches yet. Add one to group the access points behind it."
              : "No switches recorded yet."}
          </p>
        )}
        {switches.map((s) => {
          const aps = apsBySwitch.get(s.name.trim().toLowerCase()) ?? [];
          return (
            <div className="network-switch-row" key={s.id}>
              <span className="ui-tile ui-tile-teal">
                <Network size={16} />
              </span>
              <div className="network-switch-text">
                <b>{s.name}</b>
                <small>
                  {[
                    s.managed ? "Managed" : "Unmanaged",
                    s.address,
                    s.port_count ? `${s.port_count} ports` : "",
                    s.notes,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
                {/* One line per access point, so a long list wraps at spaces instead of
                    squeezing into one comma-joined string (audit P12, H5). */}
                {aps.length ? (
                  aps.map((d) => (
                    <small key={d.device_id}>
                      {d.device_name}
                      {d.uplink_port ? " · " + d.uplink_port : ""}
                    </small>
                  ))
                ) : (
                  <small>No access point declares this switch.</small>
                )}
              </div>
              <StatusPill tone="info">
                {`${aps.length} ${aps.length === 1 ? "AP" : "APs"}`}
              </StatusPill>
              {isAdmin && (
                <div className="row-actions">
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Pencil size={13} />}
                    title={"Edit " + s.name}
                    ariaLabel={"Edit " + s.name}
                    onClick={() => editSwitch(s)}
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Trash2 size={13} />}
                    title={"Remove " + s.name}
                    ariaLabel={"Remove " + s.name}
                    onClick={() => void removeSwitch(s)}
                  />
                </div>
              )}
            </div>
          );
        })}
        {declaredOnly.map((group) => (
          <div className="network-switch-row" key={group.name}>
            <span className="ui-tile ui-tile-violet">
              <Network size={16} />
            </span>
            <div className="network-switch-text">
              <b>{group.name}</b>
              {group.devices.map((d) => (
                <small key={d.device_id}>
                  {d.device_name}
                  {d.uplink_port ? " · " + d.uplink_port : ""}
                </small>
              ))}
              <small>Set via Change where this is plugged in.</small>
            </div>
            <StatusPill tone="info">
              {`${group.devices.length} ${group.devices.length === 1 ? "AP" : "APs"}`}
            </StatusPill>
          </div>
        ))}
        {devices.some((d) => d.uplink_kind === "router") && (
          <p className="muted">
            Some access points connect directly to the router. Select an access point above and use
            Change where this is plugged in if a switch sits in between.
          </p>
        )}
        {isAdmin && formOpen && (
          <form
            className="network-plan-form"
            onSubmit={(e) => {
              e.preventDefault();
              void saveSwitch();
            }}
          >
            <div className="network-plan-fields">
              <Field label={switchForm.id ? "Switch name" : "New switch name"}>
                <TextInput
                  value={switchForm.name}
                  maxLength={64}
                  placeholder="e.g. Garage switch"
                  onChange={(v) => setSwitchForm({ ...switchForm, name: v })}
                />
              </Field>
              <Field label="Address" help="Optional.">
                <TextInput
                  value={switchForm.address}
                  maxLength={253}
                  placeholder="e.g. 192.168.1.20"
                  onChange={(v) => setSwitchForm({ ...switchForm, address: v })}
                />
              </Field>
              <Field label="Ports" help="Optional.">
                <TextInput
                  inputMode="numeric"
                  value={switchForm.port_count}
                  maxLength={3}
                  placeholder="e.g. 8"
                  onChange={(v) =>
                    setSwitchForm({ ...switchForm, port_count: v.replace(/\D/g, "").slice(0, 3) })
                  }
                />
              </Field>
              <Field
                label="Type"
                help="Records whether this switch supports VLANs or management. OpenManage never configures switches."
              >
                <Select
                  ariaLabel="Switch type"
                  value={switchForm.managed ? "managed" : "unmanaged"}
                  onChange={(v) => setSwitchForm({ ...switchForm, managed: v === "managed" })}
                  options={[
                    { value: "unmanaged", label: "Unmanaged" },
                    { value: "managed", label: "Managed" },
                  ]}
                />
              </Field>
              <Field label="Notes" help="Optional. Do not store passwords or keys here.">
                <TextInput
                  value={switchForm.notes}
                  maxLength={500}
                  placeholder="e.g. Unmanaged 8-port switch"
                  onChange={(v) => setSwitchForm({ ...switchForm, notes: v })}
                />
              </Field>
              <Field
                label="Plugged into"
                help="Optional. Pick from the list so a typo cannot invent a switch."
              >
                <Select
                  value={
                    switchForm.uplink_kind === "switch"
                      ? "switch:" + switchForm.uplink_name
                      : switchForm.uplink_kind
                  }
                  onChange={(v) =>
                    setSwitchForm(
                      v.startsWith("switch:")
                        ? {
                            ...switchForm,
                            uplink_kind: "switch",
                            uplink_name: v.slice("switch:".length),
                          }
                        : { ...switchForm, uplink_kind: v, uplink_name: "" },
                    )
                  }
                  options={[
                    { value: "auto", label: "Not set" },
                    { value: "router", label: "The router" },
                    ...switches
                      .filter((s) => s.id !== switchForm.id)
                      .map((s) => ({ value: "switch:" + s.name, label: s.name })),
                    ...(switchForm.uplink_kind === "switch" &&
                    switchForm.uplink_name &&
                    !switches.some(
                      (s) => s.id !== switchForm.id && s.name === switchForm.uplink_name,
                    )
                      ? [
                          {
                            value: "switch:" + switchForm.uplink_name,
                            label: switchForm.uplink_name + " (not in the list)",
                          },
                        ]
                      : []),
                  ]}
                />
              </Field>
              {switchForm.uplink_kind !== "auto" && (
                <Field
                  label={
                    switchForm.uplink_kind === "router" ? "Router port" : "Port on that switch"
                  }
                  help="Optional."
                >
                  <TextInput
                    value={switchForm.uplink_port}
                    maxLength={64}
                    placeholder="e.g. eth1 or 4"
                    onChange={(v) => setSwitchForm({ ...switchForm, uplink_port: v })}
                  />
                </Field>
              )}
            </div>
            <div className="row-actions">
              <Button
                type="submit"
                variant="primary"
                icon={switchForm.id ? <Pencil size={14} /> : <Plus size={14} />}
                busy={switchBusy}
                disabled={!switchForm.name.trim()}
              >
                {switchForm.id ? "Save switch" : "Add switch"}
              </Button>
              <Button
                onClick={() => {
                  setSwitchForm(emptySwitchForm);
                  setAddingSwitch(false);
                }}
              >
                Cancel
              </Button>
              {!switchForm.name.trim() && <small className="muted">Enter a name to add.</small>}
            </div>
          </form>
        )}
      </Card>

      {isAdmin && topology && (showSavedLinks || links.length > 0) && (
        <Card
          icon={<Wifi size={18} />}
          title="Connections"
          tone="blue"
          subtitle={
            showSavedLinks
              ? "Where each device and switch is plugged in, with both ports. Fix a line on the map above."
              : "Which port each device was last seen behind. Routers have no uplink."
          }
        >
          {showSavedLinks ? (
            <DataTable
              columns={[
                {
                  key: "device",
                  label: "DEVICE",
                  render: (l) => <b>{linkNodeName(l.child_kind, l.child_id) ?? "Unknown"}</b>,
                },
                {
                  key: "link",
                  label: "LINK",
                  render: (l) => (
                    <StatusPill tone={l.medium === "cable" ? "ok" : "warn"}>
                      {l.medium === "cable" ? "Wired cable" : "Wireless backhaul"}
                    </StatusPill>
                  ),
                },
                {
                  key: "parent",
                  label: "PLUGGED INTO",
                  render: (l) => (
                    <>
                      {linkNodeName(l.parent_kind, l.parent_id) ?? "Unknown"}
                      {(l.child_port || l.parent_port) && (
                        <>
                          {" "}
                          · <code>{l.child_port || "?"}</code> → <code>{l.parent_port || "?"}</code>
                        </>
                      )}
                    </>
                  ),
                },
                {
                  key: "sure",
                  label: "HOW SURE",
                  render: (l) => {
                    const look = connectionLook(l);
                    return (
                      <StatusPill
                        tone={look === "unsure" ? "warn" : look === "guess" ? "info" : "ok"}
                      >
                        {linkLookWord[look]}
                      </StatusPill>
                    );
                  },
                },
              ]}
              rows={savedLinks}
              rowKey={(l) => l.child_kind + ":" + l.child_id}
              empty="No connections saved."
            />
          ) : (
            <DataTable
              columns={[
                { key: "device", label: "DEVICE", render: (l) => <b>{l.device_name}</b> },
                {
                  key: "link",
                  label: "LINK",
                  render: (l) => (
                    <StatusPill
                      tone={l.kind === "wired" ? "ok" : l.kind === "wifi" ? "warn" : "mute"}
                    >
                      {linkText[l.kind] ?? l.kind}
                    </StatusPill>
                  ),
                },
                {
                  key: "behind",
                  label: "CONNECTED TO",
                  className: "topo-connected-cell",
                  render: (l) =>
                    l.behind_device_name ? (
                      <>
                        {l.behind_device_name}
                        {l.port && (
                          <>
                            {" "}
                            · port <code>{l.port}</code>
                          </>
                        )}
                      </>
                    ) : (
                      <span className="muted">{l.note}</span>
                    ),
                },
                {
                  key: "mac",
                  label: "SEEN AS",
                  render: (l) =>
                    l.mac_hint ? <code>{l.mac_hint}</code> : <span className="muted">—</span>,
                },
              ]}
              rows={links}
              rowKey={(l) => l.device_id}
              empty="No connections seen."
            />
          )}
        </Card>
      )}

      {isAdmin && topology && devices.length > 0 && (
        <Card
          icon={<Cable size={18} />}
          title="Devices and ports"
          tone="indigo"
          subtitle="Port state and VLAN membership from each device's live network configuration. Add a note to an Ethernet port to say what is plugged into it."
        >
          {devices.map((d) => (
            <Disclosure
              key={d.device_id}
              title={d.device_name}
              icon={<StatusPill tone={statusTone[d.status]}>{statusText[d.status]}</StatusPill>}
              count={d.ports.length}
            >
              <div className="network-device-meta">
                <span>
                  {d.role === "router"
                    ? "Router"
                    : d.role === "access_point"
                      ? "Access point"
                      : "No role set"}
                </span>
                <span>OpenWrt {d.release || "version unknown"}</span>
                <span>{switchText[d.switch] ?? d.switch}</span>
                {d.bridge && (
                  <span>
                    Bridge <code>{d.bridge}</code>
                  </span>
                )}
                <span>
                  Uplink:{" "}
                  {d.role === "router"
                    ? d.uplink_local_port
                      ? "port " + d.uplink_local_port + " (internet)"
                      : "upstream (internet)"
                    : (d.uplink_local_port ? d.uplink_local_port + " → " : "") +
                      (d.uplink_kind === "router"
                        ? "Router"
                        : d.uplink_kind === "switch"
                          ? "Switch" +
                            (d.uplink_name ? " · " + d.uplink_name : "") +
                            (d.uplink_port ? " · " + d.uplink_port : "")
                          : "Auto")}
                </span>
                <span>
                  <code>{d.address}</code>
                </span>
              </div>
              {d.reason && (
                <Callout
                  tone={d.status === "ready" ? "info" : "warn"}
                  title={d.status === "ready" ? undefined : statusText[d.status]}
                >
                  {d.reason}
                </Callout>
              )}
              {d.warnings?.map((w) => (
                <Callout key={w} tone="warn">
                  <span>{w}</span>
                </Callout>
              ))}
              {d.offline && d.read_at && <small>Last seen {timeAgo(d.read_at)}.</small>}
              <DataTable
                columns={[
                  {
                    key: "port",
                    label: "PORT",
                    render: (p) => (
                      <span className="network-port-label">
                        <PortIcon kind={p.kind} name={p.name} size={13} />
                        <code>{p.name}</code>
                      </span>
                    ),
                  },
                  {
                    key: "note",
                    label: "NOTE",
                    render: (p) =>
                      p.kind === "wifi" || !portNotePattern.test(p.name) ? (
                        <span className="muted">—</span>
                      ) : (
                        <PortNote
                          deviceID={d.device_id}
                          port={p.name}
                          label={p.label}
                          onSaved={(label) => setPortLabel(d.device_id, p.name, label)}
                        />
                      ),
                  },
                  { key: "kind", label: "TYPE", render: (p) => portKindText[p.kind] ?? p.kind },
                  {
                    key: "state",
                    label: "LINK",
                    render: (p) =>
                      !p.present ? (
                        <span className="muted">Not present</span>
                      ) : (
                        <StatusPill tone={p.up ? "ok" : "mute"}>{p.up ? "Up" : "Down"}</StatusPill>
                      ),
                  },
                  {
                    key: "speed",
                    label: "SPEED",
                    render: (p) =>
                      p.speed_mbps ? `${p.speed_mbps} Mb/s` : <span className="muted">—</span>,
                  },
                  {
                    key: "vlans",
                    label: "VLANS",
                    render: (p) =>
                      p.vlans?.length ? vlanText(p.vlans) : <span className="muted">No VLAN</span>,
                  },
                ]}
                rows={d.ports}
                rowKey={(p) => p.name}
                empty="No ports found."
              />
              {d.vlans.length > 0 && (
                <div className="network-vlan-list">
                  {d.vlans.map((v) => (
                    <div key={v.id}>
                      <b>VLAN {v.id}</b>
                      {v.device && (
                        <>
                          {" "}
                          on <code>{v.device}</code>
                        </>
                      )}
                      :{" "}
                      {v.ports.length
                        ? v.ports
                            .map(
                              (p) =>
                                `${p.port} ${p.tagged ? "tagged" : "untagged"}${p.pvid ? " (PVID)" : ""}`,
                            )
                            .join(", ")
                        : "no ports"}
                    </div>
                  ))}
                </div>
              )}
              {d.networks.length > 0 && (
                <div className="network-interface-list">
                  <b>Networks</b>
                  <div>
                    {d.networks.map((n) => (
                      <span className="pill" key={n.name}>
                        {n.name} · {n.proto}
                        {n.device ? " · " + n.device : ""}
                        {n.disabled ? " · off" : ""}
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </Disclosure>
          ))}
        </Card>
      )}

      {dialog}
    </div>
  );
}
