import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Cable, Network, Pencil, Plus, RefreshCw, Trash2, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { NetworkPort, NetworkSwitch, NetworkTopology, Role, UsageInterface, UsageView, WifiClient } from "../types";
import { Button, Callout, Card, DataTable, Disclosure, EmptyState, StatusPill, timeAgo, useConfirm } from "./ui";
import NetworkTopologyGraph from "./NetworkTopologyGraph";

const statusTone = { ready: "ok", unsupported: "warn", unreadable: "bad" } as const;
const statusText = { ready: "Ready", unsupported: "Not supported", unreadable: "Unreadable" } as const;
const switchText: Record<string, string> = { dsa: "DSA switch", swconfig: "swconfig switch", bridge: "Software bridge", unknown: "Unknown" };
const portKindText: Record<string, string> = { ethernet: "Ethernet", wifi: "Wi-Fi", bridge: "Bridge", conduit: "CPU port" };
const linkText: Record<string, string> = { wired: "Wired cable", wifi: "Wireless backhaul", unknown: "Unknown" };

const emptySwitchForm = { id: "", name: "", address: "", port_count: "0", notes: "" };
const portNotePattern = /^[A-Za-z0-9_.@:-]{1,32}$/;

function vlanText(vlans?: NetworkPort["vlans"]) {
  if (!vlans?.length) return "—";
  return vlans.map(v => `VLAN ${v.id} ${v.tagged ? "tagged" : "untagged"}${v.pvid ? " (PVID)" : ""}`).join(", ");
}

// A short human note on one port ("Living room TV"), edited in place. The note is display
// metadata only; saving an empty value removes it.
function PortNote({ deviceID, port, label, onSaved }: { deviceID: string; port: string; label?: string; onSaved: (label: string) => void }) {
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
    setBusy(true); setError("");
    try {
      const saved = await apiJSON<{ port: string; label: string }>(
        `/api/devices/${encodeURIComponent(deviceID)}/wiring/ports`, "PATCH",
        { port, label: text.trim() }, "Could not save the port note");
      onSaved(saved.label);
      setEditing(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the port note");
    } finally { setBusy(false); }
  }
  if (!editing) return <button ref={trigger} type="button" className="port-note" onClick={() => { setText(label ?? ""); setError(""); setEditing(true); }}
    title={label ? `Edit the note for ${port}` : `Add a note for ${port}`}>
    {label ? <span>{label}</span> : <span className="muted">Add note…</span>}
  </button>;
  return <div className="port-note-edit">
    <input autoFocus aria-label={`Note for ${port}`} value={text} maxLength={80} disabled={busy}
      placeholder="e.g. Living room TV" onChange={e => setText(e.target.value)}
      onKeyDown={e => { if (e.key === "Escape" && !busy) { setEditing(false); setError(""); } if (e.key === "Enter") { e.preventDefault(); void save(); } }} />
    <Button size="sm" onClick={() => void save()} disabled={busy}>{busy ? "Saving…" : "Save"}</Button>
    <Button size="sm" variant="ghost" onClick={() => { setEditing(false); setError(""); }} disabled={busy}>Cancel</Button>
    {error && <small className="error-text">{error}</small>}
  </div>;
}

// VLAN discovery, phase V1 (pillar 8). Reads every enrolled device live over SSH and
// shows ports, link state, existing VLANs and where each access point is plugged in.
// Read-only for devices: nothing is changed. The managed-switch inventory is the one
// stored exception, and OpenManage still never reads or configures those switches.
export default function NetworkTopologyPage({ role }: { role: Role }) {
  const isAdmin = role === "admin";
  const loadSeq = useRef(0);
  const [topology, setTopology] = useState<NetworkTopology | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [switches, setSwitches] = useState<NetworkSwitch[]>([]);
  const [clients, setClients] = useState<WifiClient[]>([]);
  const [clientWarning, setClientWarning] = useState("");
  const [usage, setUsage] = useState<UsageInterface[]>([]);
  const [switchError, setSwitchError] = useState("");
  const [switchBusy, setSwitchBusy] = useState(false);
  const [switchForm, setSwitchForm] = useState(emptySwitchForm);
  const { confirm, dialog } = useConfirm();

  async function load() {
    if (!isAdmin) return;
    const seq = ++loadSeq.current;
    setLoading(true); setError(""); setClientWarning("");
    try {
      const [t, c, u] = await Promise.all([
        apiJSON<NetworkTopology>("/api/network/topology", "GET", undefined, "Could not read the network topology"),
        // A Wi-Fi client read failing (short database hiccup) must not hide the whole
        // topology card; the graph keeps its wired clients and the card says what is missing.
        apiJSON<WifiClient[]>("/api/wifi-clients", "GET", undefined, "Could not load Wi-Fi clients").catch(() => null),
        apiJSON<UsageView>("/api/usage?hours=24", "GET", undefined, "Could not load wired clients").catch(() => ({ enabled: false, hours: 24, interfaces: [] } as UsageView)),
      ]);
      if (seq !== loadSeq.current) return;
      setTopology(t); setClients(c ?? []); setUsage(u.interfaces);
      setClientWarning(c === null ? "Wi-Fi clients could not be read. The map shows wired clients only; refresh to try again." : "");
    } catch (e) { if (seq === loadSeq.current) setError(e instanceof Error ? e.message : "Could not read the network topology"); }
    finally { if (seq === loadSeq.current) setLoading(false); }
  }
  async function loadSwitches() {
    try { setSwitches(await apiJSON<NetworkSwitch[]>("/api/network/switches", "GET", undefined, "Could not load managed switches")); }
    catch (e) { setSwitchError(e instanceof Error ? e.message : "Could not load managed switches"); }
  }
  async function saveSwitch() {
    const name = switchForm.name.trim();
    if (!name) { setSwitchError("Give the switch a name."); return; }
    setSwitchBusy(true); setSwitchError("");
    const body = { name, address: switchForm.address.trim(), port_count: Number(switchForm.port_count) || 0, notes: switchForm.notes.trim() };
    try {
      if (switchForm.id) await apiJSON<NetworkSwitch>(`/api/network/switches/${switchForm.id}`, "PATCH", body, "Could not save the switch");
      else await apiJSON<NetworkSwitch>("/api/network/switches", "POST", body, "Could not add the switch");
      setSwitchForm(emptySwitchForm);
      await loadSwitches();
    } catch (e) { setSwitchError(e instanceof Error ? e.message : "Could not save the switch"); }
    finally { setSwitchBusy(false); }
  }
  async function removeSwitch(s: NetworkSwitch) {
    if (!await confirm({ title: "Remove switch?", body: `Remove "${s.name}" from the switch inventory? Access points keep their wiring.`, confirmLabel: "Remove switch", danger: true })) return;
    setSwitchError("");
    try {
      await apiJSON<{ ok: boolean }>(`/api/network/switches/${s.id}`, "DELETE", undefined, "Could not remove the switch");
      if (switchForm.id === s.id) setSwitchForm(emptySwitchForm);
      await loadSwitches();
    } catch (e) { setSwitchError(e instanceof Error ? e.message : "Could not remove the switch"); }
  }
  function editSwitch(s: NetworkSwitch) {
    setSwitchForm({ id: s.id, name: s.name, address: s.address, port_count: String(s.port_count), notes: s.notes });
  }
  // Update one port's note in place; a reload would ask every device again.
  function setPortLabel(deviceID: string, port: string, label: string) {
    setTopology(t => t ? {
      ...t,
      devices: t.devices.map(d => d.device_id !== deviceID ? d : {
        ...d, ports: d.ports.map(p => p.name !== port ? p : { ...p, label: label || undefined }),
      }),
    } : t);
  }
  useEffect(() => { void load(); void loadSwitches() }, [isAdmin]);

  const devices = topology?.devices ?? [];
  const links = topology?.links ?? [];
  const ready = devices.filter(d => d.status === "ready").length;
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
  const apsBySwitch = new Map<string, typeof devices>();
  for (const d of devices) {
    if (d.uplink_kind !== "switch" || !d.uplink_name.trim()) continue;
    const key = d.uplink_name.trim().toLowerCase();
    const group = apsBySwitch.get(key) ?? [];
    group.push(d);
    apsBySwitch.set(key, group);
  }
  return <div className="network-topology">
    {!isAdmin && <div className="notice">Live ports and VLANs are administrator-only. The switch inventory below is visible to any signed-in user.</div>}
    {error && <div className="error"><AlertTriangle size={17} />{error}</div>}
    {isAdmin && <Card icon={<Cable size={18} />} title="Topology" tone="green"
      subtitle={topology ? `Read live from every enrolled device ${timeAgo(topology.checked_at)}. Nothing was changed.` : "Reads each device's ports and network configuration. Nothing is changed."}
      action={<Button variant="secondary" icon={<RefreshCw size={14} />} busy={loading} onClick={() => void load()}>Refresh</Button>}>
      {topology?.warnings?.map(w => <Callout key={w} tone="warn" icon={<AlertTriangle size={15} />}>{w}</Callout>)}
      {clientWarning && <Callout tone="warn" icon={<AlertTriangle size={15} />}>{clientWarning}</Callout>}
      {!topology && !loading && !error && <EmptyState icon={<Cable size={18} />} title="No topology read yet." />}
      {topology && devices.length === 0 && <EmptyState icon={<Cable size={18} />} title="No enrolled devices. Add and enroll a device first." />}
      {topology && devices.length > 0 && <NetworkTopologyGraph devices={devices} links={links} switches={switches} clients={clients} usage={usage} />}
      {topology && devices.length > 0 && <p className="muted">
        {ready} of {devices.length} device{devices.length === 1 ? "" : "s"} ready for VLAN planning.
        Management stays on the untagged default VLAN; a new VLAN is only added.
      </p>}
    </Card>}

    <Card icon={<Network size={18} />} title="Managed switches" tone="teal"
      subtitle="Switches recorded by hand, because OpenManage cannot discover them. Access points match by the switch name on their Wiring card; OpenManage never reads or configures these switches.">
      {switchError && <div className="error"><AlertTriangle size={17} />{switchError}</div>}
      {!switchError && switches.length === 0 && <p className="muted">{isAdmin ? "No managed switches recorded yet. Add one below to group the access points behind it." : "No managed switches recorded yet."}</p>}
      {switches.map(s => {
        const aps = apsBySwitch.get(s.name.trim().toLowerCase()) ?? [];
        return <div className="network-switch-row" key={s.id}>
          <span className="ui-tile ui-tile-teal"><Network size={16} /></span>
          <div>
            <b>{s.name}</b>
            <small>{[s.address, s.port_count ? `${s.port_count} ports` : "", s.notes].filter(Boolean).join(" · ") || "No address or notes."}</small>
            <small>{aps.length ? aps.map(d => d.device_name + (d.uplink_port ? " · " + d.uplink_port : "")).join(", ") : "No access point declares this switch."}</small>
          </div>
          <StatusPill tone="info">{aps.length} AP{aps.length === 1 ? "" : "s"}</StatusPill>
          {isAdmin && <div className="row-actions">
            <Button size="sm" variant="ghost" icon={<Pencil size={13} />} title={"Edit " + s.name} onClick={() => editSwitch(s)} />
            <Button size="sm" variant="ghost" icon={<Trash2 size={13} />} title={"Remove " + s.name} onClick={() => void removeSwitch(s)} />
          </div>}
        </div>;
      })}
      {isAdmin && <form className="network-plan-form" onSubmit={e => { e.preventDefault(); void saveSwitch(); }}>
        <div className="network-plan-fields">
          <label><span>{switchForm.id ? "Edit switch" : "Add a switch"} name</span>
            <input required value={switchForm.name} maxLength={64} placeholder="e.g. Garage switch" onChange={e => setSwitchForm({ ...switchForm, name: e.target.value })} />
          </label>
          <label><span>Address <span className="muted">(optional)</span></span>
            <input type="text" value={switchForm.address} maxLength={253} placeholder="192.168.1.20" onChange={e => setSwitchForm({ ...switchForm, address: e.target.value })} />
          </label>
          <label><span>Ports</span>
            <input type="text" inputMode="numeric" value={switchForm.port_count} maxLength={3} placeholder="0" onChange={e => setSwitchForm({ ...switchForm, port_count: e.target.value.replace(/\D/g, "").slice(0, 3) })} />
          </label>
          <label><span>Notes <span className="muted">(optional)</span></span>
            <input type="text" value={switchForm.notes} maxLength={500} placeholder="e.g. Unmanaged 8-port switch" onChange={e => setSwitchForm({ ...switchForm, notes: e.target.value })} />
            <small className="field-help">Do not store passwords or keys here.</small>
          </label>
        </div>
        <div className="row-actions">
          <Button type="submit" variant="primary" icon={switchForm.id ? <Pencil size={14} /> : <Plus size={14} />} busy={switchBusy} disabled={!switchForm.name.trim()}>{switchForm.id ? "Save switch" : "Add switch"}</Button>
          {switchForm.id && <Button onClick={() => setSwitchForm(emptySwitchForm)}>Cancel</Button>}
        </div>
      </form>}
    </Card>

    {isAdmin && topology && devices.length > 0 && <Card icon={<Network size={18} />} title="Switches" tone="violet"
      subtitle="Switches declared on each device's Wiring card. Managed and unmanaged switches look the same here; OpenManage never configures them.">
      {switchList.length === 0 && <p className="muted">No access point declares a switch uplink yet. If an AP goes through a switch, set the uplink to Switch on its device page.</p>}
      {switchList.map(group => <div className="network-switch-row" key={group.name}>
        <span className="ui-tile ui-tile-violet"><Network size={16} /></span>
        <div><b>{group.name}</b><small>{group.devices.map(d => d.device_name + (d.uplink_port ? " · " + d.uplink_port : "")).join(", ")}</small></div>
        <StatusPill tone="info">{group.devices.length} AP{group.devices.length === 1 ? "" : "s"}</StatusPill>
      </div>)}
      {devices.some(d => d.uplink_kind === "router") && <p className="muted">Some access points connect directly to the router. Change that on their Wiring card if a switch sits in between.</p>}
    </Card>}

    {isAdmin && topology && links.length > 0 && <Card icon={<Wifi size={18} />} title="Connections" tone="blue"
      subtitle="Which port each device was last seen behind. Routers have no uplink.">
      <DataTable columns={[
        { key: "device", label: "DEVICE", render: l => <b>{l.device_name}</b> },
        { key: "link", label: "LINK", render: l => <StatusPill tone={l.kind === "wired" ? "ok" : l.kind === "wifi" ? "warn" : "mute"}>{linkText[l.kind] ?? l.kind}</StatusPill> },
        { key: "behind", label: "CONNECTED TO", render: l => l.behind_device_name ? <>{l.behind_device_name}{l.port && <> · port <code>{l.port}</code></>}</> : <span className="muted">{l.note}</span> },
        { key: "mac", label: "SEEN AS", render: l => l.mac_hint ? <code>{l.mac_hint}</code> : <span className="muted">—</span> },
      ]} rows={links} rowKey={l => l.device_id} empty="No connections seen." />
    </Card>}

    {isAdmin && topology && devices.length > 0 && <Card icon={<Cable size={18} />} title="Devices and ports" tone="indigo"
      subtitle="Port state and VLAN membership from each device's live network configuration. Add a note to an Ethernet port to say what is plugged into it.">
      {devices.map(d => <Disclosure key={d.device_id} title={d.device_name} icon={<StatusPill tone={statusTone[d.status]}>{statusText[d.status]}</StatusPill>} count={d.ports.length}>
        <div className="network-device-meta">
          <span>{d.role === "router" ? "Router" : d.role === "access_point" ? "Access point" : "No role set"}</span>
          <span>OpenWrt {d.release || "version unknown"}</span>
          <span>{switchText[d.switch] ?? d.switch}</span>
          {d.bridge && <span>Bridge <code>{d.bridge}</code></span>}
          <span>Uplink: {d.role === "router" ? (d.uplink_local_port ? "port " + d.uplink_local_port + " (internet)" : "upstream (internet)") : (d.uplink_local_port ? d.uplink_local_port + " → " : "") + (d.uplink_kind === "router" ? "Router" : d.uplink_kind === "switch" ? "Switch" + (d.uplink_name ? " · " + d.uplink_name : "") + (d.uplink_port ? " · " + d.uplink_port : "") : "Auto")}</span>
          <span><code>{d.address}</code></span>
        </div>
        {d.reason && <Callout tone={d.status === "ready" ? "info" : "warn"} title={d.status === "ready" ? undefined : statusText[d.status]}>{d.reason}</Callout>}
        {d.warnings?.map(w => <Callout key={w} tone="warn"><span>{w}</span></Callout>)}
        <DataTable columns={[
          { key: "port", label: "PORT", render: p => <span className="network-port-label">{p.kind === "wifi" ? <Wifi size={13} /> : <Cable size={13} />}<code>{p.name}</code></span> },
          { key: "note", label: "NOTE", render: p => p.kind === "wifi" || !portNotePattern.test(p.name) ? <span className="muted">—</span> : <PortNote deviceID={d.device_id} port={p.name} label={p.label} onSaved={label => setPortLabel(d.device_id, p.name, label)} /> },
          { key: "kind", label: "TYPE", render: p => portKindText[p.kind] ?? p.kind },
          { key: "state", label: "LINK", render: p => !p.present ? <span className="muted">Not present</span> : <StatusPill tone={p.up ? "ok" : "mute"}>{p.up ? "Up" : "Down"}</StatusPill> },
          { key: "speed", label: "SPEED", render: p => p.speed_mbps ? `${p.speed_mbps} Mb/s` : <span className="muted">—</span> },
          { key: "vlans", label: "VLANS", render: p => p.vlans?.length ? vlanText(p.vlans) : <span className="muted">No VLAN</span> },
        ]} rows={d.ports} rowKey={p => p.name} empty="No ports found." />
        {d.vlans.length > 0 && <div className="network-vlan-list">
          {d.vlans.map(v => <div key={v.id}><b>VLAN {v.id}</b>{v.device && <> on <code>{v.device}</code></>}: {v.ports.length ? v.ports.map(p => `${p.port} ${p.tagged ? "tagged" : "untagged"}${p.pvid ? " (PVID)" : ""}`).join(", ") : "no ports"}</div>)}
        </div>}
        {d.networks.length > 0 && <div className="network-interface-list">
          <b>Networks</b>
          <div>{d.networks.map(n => <span className="pill" key={n.name}>{n.name} · {n.proto}{n.device ? " · " + n.device : ""}{n.disabled ? " · off" : ""}</span>)}</div>
        </div>}
      </Disclosure>)}
    </Card>}

    {isAdmin && <Callout tone="info" title="Read-only discovery.">
      Ports and VLANs are read from each device. VLAN plans and applies are on the Network page's other tabs; OpenManage never configures a switch.
    </Callout>}
    {dialog}
  </div>;
}
