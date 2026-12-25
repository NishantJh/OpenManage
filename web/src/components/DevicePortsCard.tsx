import { useEffect, useRef, useState } from "react";
import { startPoll } from "../useApi";
import { Cable, Pencil, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { navigate } from "../nav";
import { fetchConnectionLinks } from "../connectionsApi";
import type {
  Device,
  NetworkDevice,
  NetworkSwitch,
  NetworkTopology,
  Role,
  UsageInterface,
  UsageView,
} from "../types";
import { portTileCount } from "./PortTiles";
import DeviceWiringCard from "./DeviceWiringCard";
import PortGrid from "./ports/PortGrid";
import { buildPortInfo, portInfoFor, withIdlePorts, type PortInfoMap } from "./ports/portLinks";
import PortNoteDialog from "./ports/PortNoteDialog";
import type { PortEdit } from "./ports/portState";
import { Callout, Button, Card, EmptyState, StatusPill, useAutoClear } from "./ui";

// The Usage port bay on the device page. The note on an Ethernet port is the same
// device_port_labels value shown under Network -> Devices and ports and used by Usage, so an
// edit here appears there too. Port notes are display metadata; nothing is sent to the device.
export default function DevicePortsCard({
  device,
  role,
  refreshKey = 0,
}: {
  device: Device;
  role: Role;
  refreshKey?: number;
}) {
  const [rows, setRows] = useState<UsageInterface[]>([]);
  const [enabled, setEnabled] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [edit, setEdit] = useState<PortEdit>({ phase: "idle" });
  const [loadError, setLoadError] = useState("");
  const [notice, setNotice] = useState("");
  useAutoClear(Boolean(notice), () => setNotice(""));
  const canEdit = role === "admin";
  const [wiringOpen, setWiringOpen] = useState(false);
  const [wireKey, setWireKey] = useState(0);
  const [liveNames, setLiveNames] = useState<Set<string>>(new Set());
  const [info, setInfo] = useState<PortInfoMap>(new Map());
  const totals = useRef<Map<string, number>>(new Map());

  useEffect(() => {
    let live = true;
    totals.current = new Map();
    setLoaded(false);
    setLoadError("");
    setNotice("");
    setEdit({ phase: "idle" });
    setLiveNames(new Set());
    const read = () =>
      apiJSON<UsageView>(
        "/api/usage?hours=1",
        "GET",
        undefined,
        "Could not read the device's ports",
      ).then((v) => {
        if (!live) return;
        setEnabled(v.enabled);
        const mine = v.interfaces.filter((i) => i.device_id === device.id);
        setRows(mine);
        // Pulse a port's LED only when its counters grew since the previous read.
        const grew = new Set<string>();
        for (const r of mine) {
          const t = r.rx_bytes + r.tx_bytes,
            was = totals.current.get(r.name);
          if (was !== undefined && t > was) grew.add(r.name);
          totals.current.set(r.name, t);
        }
        setLiveNames(grew);
      });
    // Link state and saved connections come from the store (no device contact). Best effort:
    // without them the ports still show from the usage counters.
    const readInfo = () =>
      Promise.all([
        apiJSON<NetworkTopology>("/api/network/topology", "GET").catch(() => null),
        fetchConnectionLinks(),
        apiJSON<NetworkSwitch[]>("/api/network/switches", "GET").catch(() => null),
      ]).then(([t, links, sw]) => {
        if (!live || !t) return;
        const devs: NetworkDevice[] = t.devices ?? [];
        setInfo(buildPortInfo(device.id, devs, links ?? [], sw ?? []));
      });
    void readInfo();
    read()
      .catch((e) => {
        if (live)
          setLoadError(e instanceof Error ? e.message : "Could not read the device's ports");
      })
      .finally(() => {
        if (live) setLoaded(true);
      });
    // The server reads devices every 5 minutes, so re-read on that beat while the tab is visible.
    const stop = startPoll(() => {
      read().catch(() => {});
      void readInfo();
    }, 300000);
    return () => {
      live = false;
      stop();
    };
  }, [device.id, refreshKey, wireKey]);

  function beginEdit(row: UsageInterface) {
    setEdit({ phase: "editing", port: row.name, text: row.label ?? "" });
    setNotice("");
  }

  async function save(port: string, text: string) {
    setEdit({ phase: "saving", port, text });
    try {
      const saved = await apiJSON<{ port: string; label: string }>(
        `/api/devices/${encodeURIComponent(device.id)}/wiring/ports`,
        "PATCH",
        { port, label: text },
        "Could not save the port note",
      );
      setRows((rs) => rs.map((r) => (r.name === saved.port ? { ...r, label: saved.label } : r)));
      setEdit({ phase: "idle" });
      setNotice(saved.label ? "Port note saved." : "Port note removed.");
    } catch (e) {
      setEdit({
        phase: "error",
        port,
        text,
        message: e instanceof Error ? e.message : "Could not save the port note",
      });
    }
  }

  const bayRows = withIdlePorts(
    rows.filter((r) => r.kind !== "wifi"),
    info,
  );
  const portCount = rows[0]?.port_count ?? 0;
  const connected = (r: UsageInterface) => {
    const p = r.kind === "port" ? portInfoFor(info, r.name) : undefined;
    if (p) return p.up || p.behind.length > 0 || (r.clients?.length ?? 0) > 0;
    return (r.clients?.length ?? 0) > 0 || r.rx_bytes + r.tx_bytes > 0;
  };
  const isAP = !bayRows.some((r) => r.kind === "wan");
  const inUse =
    bayRows.filter((r) => r.kind !== "bridge" && connected(r)).length +
    (isAP && bayRows.some((r) => r.kind === "bridge" && connected(r)) ? 1 : 0);
  const portTotal = portCount || portTileCount(bayRows);
  return (
    <Card
      icon={<Cable size={16} />}
      tone="indigo"
      title="Ports"
      action={
        <div className="ui-cluster">
          {portTotal > 0 && (
            <StatusPill tone="mute" dot={false}>
              {inUse} of {portTotal} in use
            </StatusPill>
          )}
          {canEdit && (
            <Button
              size="sm"
              variant="ghost"
              icon={<Pencil size={14} />}
              ariaExpanded={wiringOpen}
              onClick={() => setWiringOpen((o) => !o)}
            >
              {wiringOpen ? "Close wiring" : "Edit wiring"}
            </Button>
          )}
        </div>
      }
      subtitle="What is plugged in where."
    >
      {wiringOpen && (
        <div className="ports-wiring">
          <h3>Wiring</h3>
          <p className="muted">
            Optional: the physical port count and where this device&apos;s uplink goes.
          </p>
          <DeviceWiringCard bare device={device} onSaved={() => setWireKey((n) => n + 1)} />
        </div>
      )}
      {loadError && <Callout tone="error">{loadError}</Callout>}
      {notice && <Callout tone="info">{notice}</Callout>}
      {!loaded ? (
        <p className="muted">
          <RefreshCw size={14} /> Reading ports…
        </p>
      ) : rows.length === 0 ? (
        <EmptyState
          picture="devices"
          tone="indigo"
          title={
            enabled
              ? "No ports read for this device yet."
              : "Usage tracking is off, so ports are not read."
          }
          action={
            <Button size="sm" onClick={() => navigate("/usage")}>
              {enabled ? "Open Usage" : "Turn on usage tracking"}
            </Button>
          }
        />
      ) : (
        <>
          <PortGrid
            rows={bayRows}
            info={info}
            onEdit={canEdit ? beginEdit : undefined}
            liveNames={liveNames}
            footer={
              <Button variant="link" linkTone="primary" onClick={() => navigate("/network")}>
                Open Network ports
              </Button>
            }
          />
          {edit.phase !== "idle" && (
            <PortNoteDialog
              key={edit.port}
              port={edit.port}
              initial={edit.text}
              busy={edit.phase === "saving"}
              error={edit.phase === "error" ? edit.message : undefined}
              onSave={(text) => void save(edit.port, text)}
              onCancel={() => setEdit({ phase: "idle" })}
            />
          )}
        </>
      )}
    </Card>
  );
}
