import { useState } from "react";
import { AlertTriangle, Info, ListChecks, Network, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { ConfigChange, NetworkPlan as Plan, NetworkPlanFinding, Role } from "../types";
import { Button, Callout, Card, DataTable, Disclosure, StatusPill } from "./ui";

const presets = [
  { key: "guest", label: "Guest", description: "Internet only. The LAN cannot reach guests and guests cannot reach the LAN." },
  { key: "iot", label: "IoT", description: "Internet plus small pinholes to Home Assistant. The LAN can reach IoT devices." },
  { key: "cameras", label: "Cameras", description: "No Internet. The LAN can reach the cameras; they get DHCP, DNS and NTP from the router." },
  { key: "custom", label: "Custom", description: "Choose Internet and LAN access yourself. Advanced." },
] as const;

const changeText: Record<string, string> = { added: "Add", changed: "Change", removed: "Remove" };

function findingIcon(f: NetworkPlanFinding) {
  if (f.severity === "blocker") return <AlertTriangle size={15} />;
  if (f.severity === "warning") return <AlertTriangle size={15} />;
  return <Info size={15} />;
}

function Diff({ changes }: { changes: ConfigChange[] }) {
  return <DataTable columns={[
    { key: "path", label: "SETTING", render: c => <code>{c.path}</code> },
    { key: "kind", label: "CHANGE", render: c => changeText[c.kind] ?? c.kind },
    { key: "old", label: "BEFORE", render: c => c.redacted ? <span className="muted">hidden</span> : c.old ? <code>{c.old}</code> : <span className="muted">—</span> },
    { key: "new", label: "AFTER", render: c => c.redacted ? <span className="muted">hidden</span> : c.new ? <code>{c.new}</code> : <span className="muted">—</span> },
  ]} rows={changes} rowKey={c => c.path + c.kind} empty="No changes on this device." />;
}

// VLAN plan, phase V2 (pillar 8). Read-only: reads every device and shows the exact
// UCI changes, blockers and the switch checklist. Nothing is applied or stored.
export default function NetworkPlan({ role }: { role: Role }) {
  const isAdmin = role === "admin";
  const [preset, setPreset] = useState<string>("guest");
  const [name, setName] = useState("");
  const [vlanID, setVLANID] = useState("");
  const [subnet, setSubnet] = useState("");
  const [internet, setInternet] = useState(true);
  const [lanReach, setLANReach] = useState(false);
  const [lanReaches, setLANReaches] = useState(false);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function build() {
    setLoading(true); setError(""); setPlan(null);
    const body: Record<string, unknown> = { preset };
    if (name.trim()) body.name = name.trim();
    if (vlanID.trim()) body.vlan_id = Number(vlanID.trim());
    if (subnet.trim()) body.subnet = subnet.trim();
    if (preset === "custom") {
      body.internet = internet;
      body.lan_reach = lanReach;
      body.lan_reaches = lanReaches;
    }
    try { setPlan(await apiJSON<Plan>("/api/network/vlan-plan", "POST", body, "Could not build the VLAN plan")); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not build the VLAN plan"); }
    finally { setLoading(false); }
  }

  if (!isAdmin) return <div className="notice">Only administrators can build a VLAN plan.</div>;

  const blockers = plan?.findings.filter(f => f.severity === "blocker") ?? [];
  const warnings = plan?.findings.filter(f => f.severity === "warning") ?? [];
  const notes = plan?.findings.filter(f => f.severity === "note") ?? [];
  return <div className="network-plan">
    <Card icon={<Network size={18} />} title="What to separate" tone="green"
      subtitle="Pick a preset and let OpenManage work out the VLAN. This only reads the devices.">
      <div className="network-plan-form">
        <label>Preset
          <select value={preset} onChange={e => {
            const next = e.target.value;
            setPreset(next);
            if (next === "custom") { setInternet(true); setLANReach(false); setLANReaches(false); }
          }}>
            {presets.map(p => <option key={p.key} value={p.key}>{p.label}</option>)}
          </select>
        </label>
        <p className="muted">{presets.find(p => p.key === preset)?.description}</p>
        <div className="network-plan-fields">
          <label>Name <span className="muted">(optional)</span>
            <input value={name} maxLength={12} placeholder="guest" onChange={e => setName(e.target.value)} />
          </label>
          <label>VLAN id <span className="muted">(optional)</span>
            <input value={vlanID} inputMode="numeric" placeholder="suggested" onChange={e => setVLANID(e.target.value.replace(/\D/g, "").slice(0, 4))} />
          </label>
          <label>Subnet <span className="muted">(optional)</span>
            <input value={subnet} placeholder="suggested, e.g. 192.168.20.0/24" onChange={e => setSubnet(e.target.value)} />
          </label>
        </div>
        {preset === "custom" && <div className="network-plan-checks">
          <label><input type="checkbox" checked={internet} onChange={e => setInternet(e.target.checked)} /> Internet access</label>
          <label><input type="checkbox" checked={lanReach} onChange={e => setLANReach(e.target.checked)} /> New network may reach the LAN (Home Assistant pinholes)</label>
          <label><input type="checkbox" checked={lanReaches} onChange={e => setLANReaches(e.target.checked)} /> The LAN may reach the new network</label>
        </div>}
        <div><Button variant="primary" icon={<ListChecks size={15} />} busy={loading} onClick={() => void build()}>Build plan</Button></div>
      </div>
    </Card>

    {error && <div className="error"><AlertTriangle size={17} />{error}</div>}

    {plan && <>
      <Card icon={<RefreshCw size={18} />} title={`${plan.name} · VLAN ${plan.vlan_id}`} tone="indigo"
        subtitle={`${plan.subnet} · gateway ${plan.gateway}. ${plan.auto_id ? "VLAN id suggested; " : ""}${plan.auto_subnet ? "subnet suggested. " : ""}Plan only: nothing was written.`}>
        {blockers.length > 0 || warnings.length > 0 ? <div className="network-plan-findings">
          {[...blockers, ...warnings].map((f, i) => <div key={f.code + i} className={f.severity === "blocker" ? "error" : "warning"}>
            {findingIcon(f)} {f.device_name && <b>{f.device_name}: </b>}{f.text}
          </div>)}
        </div> : <Callout tone="info" title="No blockers.">The plan can be applied in a later step. Until then, nothing on any device changes.</Callout>}
        {notes.length > 0 && <details className="network-plan-notes"><summary>Notes ({notes.length})</summary>
          {notes.map((f, i) => <p key={f.code + i} className="muted">{f.text}</p>)}
        </details>}
      </Card>

      {plan.switches.length > 0 && <Card icon={<ListChecks size={18} />} title="Switch checklist" tone="amber"
        subtitle="OpenManage never configures a switch. Set these by hand, then run the tagged-path test (V3) when it is built.">
        {plan.switches.map(s => <div key={s.device_id} className="network-plan-switch">
          <b>{s.device_name}</b>
          <ol>{s.steps.map(step => <li key={step}>{step}</li>)}</ol>
        </div>)}
      </Card>}

      <Card icon={<Network size={18} />} title="Per-device changes" tone="blue"
        subtitle="The exact configuration OpenManage would add through the Section 3 workflow.">
        {plan.devices.length === 0 && <div className="muted">No device changes.</div>}
        {plan.devices.map(d => <Disclosure key={d.device_id} title={d.device_name}
          icon={<StatusPill tone={d.status === "blocked" ? "bad" : d.status === "ready" ? "ok" : "mute"}>{d.status === "blocked" ? "Blocked" : d.status === "ready" ? "Ready" : "Unchanged"}</StatusPill>}
          count={d.changes.length}>
          {d.reason && <div className="error"><AlertTriangle size={15} />{d.reason}</div>}
          {d.summary.length > 0 && <ul className="network-plan-summary">{d.summary.map(s => <li key={s}>{s}</li>)}</ul>}
          <Diff changes={d.changes} />
        </Disclosure>)}
      </Card>

      <Callout tone="info" title="Read-only plan.">
        The LAN, its subnet, DHCP, management address and existing SSIDs are not touched. Apply and undo arrive in V4/V5.
      </Callout>
    </>}
  </div>;
}
