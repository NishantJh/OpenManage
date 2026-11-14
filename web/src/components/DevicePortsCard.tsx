import { useEffect, useState } from "react";
import { Cable, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import type { Device, Role, UsageInterface, UsageView } from "../types";
import { physicalPorts, portTileCount } from "./PortTiles";
import PortGrid from "./ports/PortGrid";
import PortNoteDialog from "./ports/PortNoteDialog";
import type { PortEdit } from "./ports/portState";
import { Button, Card, EmptyState, useAutoClear } from "./ui";

// The Usage port bay on the device page. The note on an Ethernet port is the same
// device_port_labels value shown under Network -> Devices and ports and used by Usage, so an
// edit here appears there too. Port notes are display metadata; nothing is sent to the device.
export default function DevicePortsCard({ device, role, refreshKey = 0 }: { device: Device; role: Role; refreshKey?: number }) {
  const [rows, setRows] = useState<UsageInterface[]>([]);
  const [enabled, setEnabled] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [edit, setEdit] = useState<PortEdit>({ phase: "idle" });
  const [loadError, setLoadError] = useState("");
  const [notice, setNotice] = useState("");
  useAutoClear(Boolean(notice), () => setNotice(""));
  const canEdit = role === "admin";

  useEffect(() => {
    let live = true;
    setLoaded(false); setLoadError(""); setNotice(""); setEdit({ phase: "idle" });
    apiJSON<UsageView>("/api/usage?hours=24", "GET", undefined, "Could not read the device's ports")
      .then(v => {
        if (!live) return;
        setEnabled(v.enabled);
        setRows(v.interfaces.filter(i => i.device_id === device.id));
      })
      .catch(e => { if (live) setLoadError(e instanceof Error ? e.message : "Could not read the device's ports") })
      .finally(() => { if (live) setLoaded(true) });
    return () => { live = false };
  }, [device.id, refreshKey]);

  function beginEdit(row: UsageInterface) {
    setEdit({ phase: "editing", port: row.name, text: row.label ?? "" }); setNotice("");
  }

  async function save(port: string, text: string) {
    setEdit({ phase: "saving", port, text });
    try {
      const saved = await apiJSON<{ port: string; label: string }>(
        `/api/devices/${encodeURIComponent(device.id)}/wiring/ports`, "PATCH",
        { port, label: text }, "Could not save the port note");
      setRows(rs => rs.map(r => r.name === saved.port ? { ...r, label: saved.label } : r));
      setEdit({ phase: "idle" });
      setNotice(saved.label ? "Port note saved." : "Port note removed.");
    } catch (e) {
      setEdit({ phase: "error", port, text, message: e instanceof Error ? e.message : "Could not save the port note" });
    }
  }

  const physical = physicalPorts(rows);
  const portCount = rows[0]?.port_count ?? 0;
  return <Card icon={<Cable size={16}/>} tone="indigo" title="Ports"
    subtitle="The same tiles as Usage. Notes are shared with Network → Devices and ports.">
    {(loadError || edit.phase === "error") && <div className="error">{loadError || (edit.phase === "error" ? edit.message : "")}</div>}
    {notice && <div className="notice">{notice}</div>}
    {!loaded ? <p className="muted"><RefreshCw size={14}/> Reading ports…</p>
      : rows.length === 0 ? <EmptyState icon={<Cable size={20}/>} tone="indigo"
        title={enabled ? "No ports read for this device yet." : "Usage tracking is off, so ports are not read."}
        action={<Button size="sm" onClick={() => navigate("/usage")}>{enabled ? "Open Usage" : "Turn on usage tracking"}</Button>} />
      : <>
        <div className="usage-bay device-ports-bay">
          <div className="usage-bay-head"><span>Radios and ports</span><span className="usage-bay-badge"><b>{portTileCount(rows)}</b> live{portCount ? ` · ${portCount} total` : " · auto"}</span></div>
          <PortGrid rows={rows} onEdit={canEdit ? beginEdit : undefined} />
          <div className="usage-bay-foot">
            <span>{portCount ? `${physical.length} of ${portCount} port${portCount === 1 ? "" : "s"} readable.` : "Only readable ports are shown."}</span>
            <Button variant="link" linkTone="primary" onClick={() => navigate("/network")}>Open Network ports</Button>
          </div>
        </div>
        {canEdit && <p className="field-help device-ports-hint">Click an Ethernet port to edit what is plugged into it.</p>}
        {edit.phase !== "idle" && <PortNoteDialog key={edit.port} port={edit.port} initial={edit.text} busy={edit.phase === "saving"}
          onSave={text => void save(edit.port, text)} onCancel={() => setEdit({ phase: "idle" })} />}
      </>}
  </Card>;
}
