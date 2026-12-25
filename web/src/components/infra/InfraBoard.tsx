import { useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronsUpDown,
  Download,
  Expand,
  Globe,
  Plus,
  Radio,
  RefreshCw,
  Search,
  ShieldCheck,
  Wifi,
} from "lucide-react";
import type {
  ConnectionLink,
  LinkEvent,
  NetworkDevice,
  NetworkLink,
  NetworkSwitch,
  UsageInterface,
  WifiClient,
} from "../../types";
import { buildInfra, describeLinkEvent, flatten, type InfraNode } from "../../infraModel";
import { apiJSON } from "../../api";
import type { NetworkSwitch as Sw } from "../../types";
import { Button, Field, Modal, Segmented, Select, TextInput, useToast } from "../ui";
import { clearConnectionLink, saveConnectionLink, toLinkInput } from "../../connectionsApi";
import { buildMove, moveTargets, parseNodeId, sameParent } from "../../infraMove";
import { DndContext, useDndState } from "./dnd";
import BoardView from "./BoardView";
import LinkDetailDrawer, { type LinkDetailTarget } from "./LinkDetailDrawer";
import TreeView from "./TreeView";
import "./board.css";

export type InfraFilters = {
  showWan: boolean;
  showVpn: boolean;
  showSsid: boolean;
  showChannel: boolean;
  query: string;
  collapsed: Set<string>;
};

// Infrastructure view of Topology. Two drawings of the same store data: Board (the router as a
// faceplate with a lane under each port) and Tree (the faceplate on the left, branches to the
// right). Phones always get the Board. Reads only what the Topology page already loaded.
export default function InfraBoard({
  devices,
  switches,
  links,
  topologyLinks,
  usage,
  clients,
  foreignName,
  linkEvents,
  channels,
  loading,
  onRefresh,
  canEdit = false,
  simple = false,
  onLinksChanged,
}: {
  devices: NetworkDevice[];
  switches: NetworkSwitch[];
  links: ConnectionLink[];
  topologyLinks?: NetworkLink[];
  usage: UsageInterface[];
  clients: WifiClient[];
  foreignName?: string;
  linkEvents: LinkEvent[];
  channels?: Record<string, { band: string; channel: string }[]>;
  loading: boolean;
  onRefresh: () => void;
  // Admins can move a card to another port. Writes only the connections store, never a device.
  canEdit?: boolean;
  simple?: boolean;
  onLinksChanged?: () => Promise<void> | void;
}) {
  const toast = useToast();
  const [moving, setMoving] = useState<string | null>(null);
  const [detailNode, setDetailNode] = useState<InfraNode | null>(null);
  const [pick, setPick] = useState("");
  const [adding, setAdding] = useState(false);
  const [swName, setSwName] = useState("");
  const [swPorts, setSwPorts] = useState("");
  const [swManaged, setSwManaged] = useState(false);
  const [swWhere, setSwWhere] = useState("");
  const [swBusy, setSwBusy] = useState(false);
  const model = useMemo(
    () =>
      buildInfra({
        devices,
        switches,
        links,
        topologyLinks,
        usage,
        clients,
        foreignName,
        channels,
      }),
    [devices, switches, links, topologyLinks, usage, clients, foreignName, channels],
  );
  const [view, setView] = useState<"board" | "tree">("board");
  const [showWan, setShowWan] = useState(true);
  const [showVpn, setShowVpn] = useState(true);
  const [showSsid, setShowSsid] = useState(false);
  const [showChannel, setShowChannel] = useState(false);
  const [query, setQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [narrow, setNarrow] = useState(
    () => typeof window !== "undefined" && window.matchMedia("(max-width: 760px)").matches,
  );
  const boxRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const mq = window.matchMedia("(max-width: 760px)");
    const on = () => setNarrow(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);

  const q = query.trim().toLowerCase();
  const all = useMemo(() => flatten(model.root), [model]);
  const matches = useMemo(
    () => new Set(q ? all.filter((n) => n.search.includes(q)).map((n) => n.id) : []),
    [q, all],
  );
  const expandable = all.filter((n) => n.children.length > 0 && n.id !== model.root.id);
  const allOpen = collapsed.size === 0;
  const filtered = !showWan || !showVpn || showSsid || showChannel || !!q || collapsed.size > 0;
  const filters: InfraFilters = { showWan, showVpn, showSsid, showChannel, query: q, collapsed };

  function toggle(id: string) {
    setCollapsed((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  }
  function clearFilters() {
    setShowWan(true);
    setShowVpn(true);
    setShowSsid(false);
    setShowChannel(false);
    setQuery("");
    setCollapsed(new Set());
  }
  function fullscreen() {
    const el = boxRef.current;
    if (!el) return;
    if (document.fullscreenElement) void document.exitFullscreen();
    else void el.requestFullscreen?.();
  }
  function exportText() {
    const lines: string[] = [];
    for (const w of model.wans)
      lines.push(`Internet: ${w.label} (${w.connected ? "connected" : "not connected"})`);
    const walk = (n: InfraNode, depth: number) => {
      const extra = [n.lines.join(", "), n.warn].filter(Boolean).join("; ");
      lines.push(`${"  ".repeat(depth)}${n.title}${extra ? " - " + extra : ""}`);
      n.children.forEach((c) => walk(c, depth + 1));
    };
    walk(model.root, 0);
    const url = URL.createObjectURL(new Blob([lines.join("\n") + "\n"], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "infrastructure.txt";
    a.click();
    URL.revokeObjectURL(url);
  }

  const chip = (
    pressed: boolean,
    set: (v: boolean) => void,
    icon: React.ReactNode,
    label: string,
  ) => (
    <Button
      size="sm"
      variant="secondary"
      className="ib-chip"
      icon={icon}
      ariaPressed={pressed}
      onClick={() => set(!pressed)}
    >
      {label}
    </Button>
  );

  async function move(dragId: string, targetId: string) {
    const child = parseNodeId(dragId);
    if (!child) return;
    const prev = links.find((l) => l.child_kind === child.kind && l.child_id === child.id);
    const input = buildMove(model, dragId, targetId, prev);
    if (!input || sameParent(input, prev)) return;
    const name = all.find((n) => n.id === dragId)?.title ?? "Device";
    try {
      await saveConnectionLink(input);
    } catch (e) {
      toast(e instanceof Error ? e.message : "Could not save the connection", "bad");
      return;
    }
    await onLinksChanged?.();
    toast(`Moved ${name}. You set this.`, "ok", {
      label: "Undo",
      run: async () => {
        try {
          if (prev?.state === "confirmed") await saveConnectionLink(toLinkInput(prev));
          else await clearConnectionLink(child.kind, child.id);
        } catch (e) {
          toast(e instanceof Error ? e.message : "Could not undo", "bad");
        }
        await onLinksChanged?.();
      },
    });
  }
  const dnd = useDndState(
    (a, b) => void move(a, b),
    (id) => {
      setPick("");
      setMoving(id);
    },
    canEdit && !!onLinksChanged,
  );
  // Where a new unmanaged switch can plug in: a router port, or another switch or access point.
  const switchSpots = [
    ...model.root.children
      .filter((b) => b.kind === "port")
      .map((b) => ({ id: b.id, label: `${model.root.title}: ${b.title}` })),
    ...all
      .filter((n) => n.kind === "switch" || n.kind === "ap")
      .map((n) => ({ id: n.id, label: n.title })),
  ];
  async function addSwitch() {
    if (!swName.trim() || !swWhere) return;
    setSwBusy(true);
    let created: Sw | null = null;
    try {
      created = await apiJSON<Sw>(
        "/api/network/switches",
        "POST",
        {
          name: swName.trim(),
          address: "",
          port_count: Number(swPorts) || 0,
          managed: swManaged,
          notes: "",
        },
        "Could not add the switch",
      );
      const input = buildMove(model, `switch:${created.id}`, swWhere, undefined);
      if (!input) throw new Error("Could not place the switch");
      await saveConnectionLink(input);
      await onLinksChanged?.();
      toast(`Added ${swName.trim()}. Drag devices onto it.`, "ok");
      setAdding(false);
      setSwName("");
      setSwPorts("");
      setSwManaged(false);
      setSwWhere("");
    } catch (e) {
      if (created)
        await apiJSON<unknown>(`/api/network/switches/${created.id}`, "DELETE").catch(
          () => undefined,
        );
      toast(e instanceof Error ? e.message : "Could not add the switch", "bad");
    } finally {
      setSwBusy(false);
    }
  }
  const targets = moving ? moveTargets(model, moving) : [];
  const movingName = all.find((n) => n.id === moving)?.title ?? "";

  const shown = narrow ? "board" : view;
  return (
    <div className="ib" data-testid="infra-board" ref={boxRef}>
      <div className="ib-tools" role="toolbar" aria-label="Infrastructure tools">
        <div className="grow">
          <TextInput
            ariaLabel="Find a port, device or radio"
            placeholder="Find a port, device or radio"
            value={query}
            onChange={setQuery}
          />
        </div>
        {!narrow && (
          <Segmented
            label="Infrastructure drawing"
            value={view}
            onChange={setView}
            options={[
              { value: "board", label: "Board" },
              { value: "tree", label: "Tree" },
            ]}
          />
        )}
        <Button
          size="sm"
          variant="secondary"
          icon={<RefreshCw size={14} />}
          busy={loading}
          onClick={onRefresh}
        >
          Refresh
        </Button>
        <Button
          size="sm"
          variant="secondary"
          icon={<ChevronsUpDown size={14} />}
          disabled={expandable.length === 0}
          onClick={() => setCollapsed(allOpen ? new Set(expandable.map((n) => n.id)) : new Set())}
        >
          {allOpen ? "Collapse all" : "Expand all"}
        </Button>
        <Button size="sm" variant="secondary" icon={<Download size={14} />} onClick={exportText}>
          Export
        </Button>
        {dnd.canEdit && (
          <Button
            size="sm"
            variant="secondary"
            icon={<Plus size={14} />}
            onClick={() => setAdding(true)}
          >
            Add switch
          </Button>
        )}
        <Button size="sm" variant="secondary" icon={<Expand size={14} />} onClick={fullscreen}>
          Full screen
        </Button>
      </div>
      <div className="ib-chips" role="group" aria-label="What to show">
        {chip(showWan, setShowWan, <Globe size={14} />, "Internet")}
        {model.hasVpn && chip(showVpn, setShowVpn, <ShieldCheck size={14} />, "VPN tunnels")}
        {model.hasSsid && chip(showSsid, setShowSsid, <Wifi size={14} />, "Wi-Fi names")}
        {model.hasChannel && chip(showChannel, setShowChannel, <Radio size={14} />, "Channels")}
        <Button variant="link" disabled={!filtered} onClick={clearFilters}>
          Clear filters
        </Button>
        {q && (
          <span className="muted" aria-live="polite">
            <Search size={12} aria-hidden /> {matches.size} found
          </span>
        )}
      </div>
      <DndContext.Provider value={dnd}>
        {shown === "board" ? (
          <BoardView
            model={model}
            filters={filters}
            matches={matches}
            onToggle={toggle}
            onInspectLink={setDetailNode}
            simple={simple}
          />
        ) : (
          <TreeView
            model={model}
            filters={filters}
            matches={matches}
            onToggle={toggle}
            onInspectLink={setDetailNode}
            simple={simple}
          />
        )}
      </DndContext.Provider>
      {dnd.canEdit && (
        <p className="muted ib-hint">
          {narrow ? "Tap Move on a card" : "Drag a card onto a port or a switch"} to fix a wrong
          connection. OpenManage remembers it; no device changes.
        </p>
      )}
      {adding && (
        <Modal title="Add a switch" onClose={() => setAdding(false)}>
          <div className="ui-stack">
            <p className="muted">
              For a switch OpenManage cannot log in to. Nothing is changed on it. Then drag devices
              onto it.
            </p>
            <Field label="Switch name" help="A name you will recognise, e.g. Hall switch.">
              <TextInput
                value={swName}
                maxLength={64}
                ariaLabel="Switch name"
                placeholder="e.g. Hall switch"
                onChange={setSwName}
              />
            </Field>
            <Field label="Number of ports (optional)">
              <TextInput value={swPorts} ariaLabel="Number of ports" onChange={setSwPorts} />
            </Field>
            <Select
              label="Type"
              value={swManaged ? "managed" : "unmanaged"}
              onChange={(v) => setSwManaged(v === "managed")}
              options={[
                { value: "unmanaged", label: "Unmanaged" },
                { value: "managed", label: "Managed" },
              ]}
            />
            <Select
              label="Plugged into"
              value={swWhere}
              onChange={setSwWhere}
              options={[
                { value: "", label: "Pick a port or device" },
                ...switchSpots.map((t) => ({ value: t.id, label: t.label })),
              ]}
            />
            <div className="ui-confirm-actions">
              <Button onClick={() => setAdding(false)}>Cancel</Button>
              <Button
                variant="primary"
                busy={swBusy}
                disabled={!swName.trim() || !swWhere}
                onClick={() => void addSwitch()}
              >
                Add switch
              </Button>
            </div>
          </div>
        </Modal>
      )}
      {moving && (
        <Modal title={`Move ${movingName}`} onClose={() => setMoving(null)}>
          <div className="ui-stack">
            <Select
              label="Plugged into"
              value={pick}
              onChange={setPick}
              options={[
                { value: "", label: "Pick a port or device" },
                ...targets.map((t) => ({ value: t.id, label: t.label })),
              ]}
            />
            <div className="ui-confirm-actions">
              <Button onClick={() => setMoving(null)}>Cancel</Button>
              <Button
                variant="primary"
                disabled={!pick}
                onClick={() => {
                  const id = moving;
                  setMoving(null);
                  void move(id, pick);
                }}
              >
                Save
              </Button>
            </div>
          </div>
        </Modal>
      )}
      {detailNode &&
        detailNode.deviceId &&
        detailNode.linkFact &&
        (() => {
          const cl = links.find(
            (l) => l.child_kind === "device" && l.child_id === detailNode.deviceId,
          );
          const parentName = cl
            ? cl.parent_kind === "device"
              ? (devices.find((d) => d.device_id === cl.parent_id)?.device_name ?? "Router")
              : cl.parent_kind === "switch"
                ? (switches.find((s) => s.id === cl.parent_id)?.name ?? "Switch")
                : (foreignName ?? "Internet")
            : model.root.title;
          const target: LinkDetailTarget = {
            deviceId: detailNode.deviceId,
            deviceName: detailNode.title,
            parentName,
            parentDeviceId: cl?.parent_kind === "device" ? cl.parent_id : undefined,
            parentPort: cl?.parent_port || detailNode.linkFact.port,
            childPort: cl?.child_port || undefined,
            linkFact: detailNode.linkFact,
            connectionLink: cl,
          };
          return (
            <LinkDetailDrawer
              target={target}
              simple={simple}
              canEdit={dnd.canEdit}
              onFixLink={() => {
                setMoving(detailNode.id);
                setPick("");
              }}
              onClose={() => setDetailNode(null)}
            />
          );
        })()}
      <div className="ib-foot">
        <span>
          <b>{model.online}</b> online
        </span>
        {linkEvents.length === 0 ? (
          <span>No link changes in the last 30 days.</span>
        ) : (
          <>
            <span>Link changes:</span>
            {linkEvents.slice(0, 3).map((e, i) => (
              <span key={i}>
                {describeLinkEvent(e)}{" "}
                <i>
                  {new Date(e.at).toLocaleString([], {
                    weekday: "short",
                    hour: "2-digit",
                    minute: "2-digit",
                    hourCycle: "h23",
                  })}
                </i>
              </span>
            ))}
          </>
        )}
      </div>
    </div>
  );
}
