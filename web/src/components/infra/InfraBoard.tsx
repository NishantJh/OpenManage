import { useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronsUpDown,
  Download,
  Expand,
  Globe,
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
  NetworkSwitch,
  UsageInterface,
  WifiClient,
} from "../../types";
import { buildInfra, describeLinkEvent, flatten, type InfraNode } from "../../infraModel";
import { Button, Segmented, TextInput } from "../ui";
import BoardView from "./BoardView";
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
  usage,
  clients,
  foreignName,
  linkEvents,
  channels,
  loading,
  onRefresh,
}: {
  devices: NetworkDevice[];
  switches: NetworkSwitch[];
  links: ConnectionLink[];
  usage: UsageInterface[];
  clients: WifiClient[];
  foreignName?: string;
  linkEvents: LinkEvent[];
  channels?: Record<string, { band: string; channel: string }[]>;
  loading: boolean;
  onRefresh: () => void;
}) {
  const model = useMemo(
    () => buildInfra({ devices, switches, links, usage, clients, foreignName, channels }),
    [devices, switches, links, usage, clients, foreignName, channels],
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
      {shown === "board" ? (
        <BoardView model={model} filters={filters} matches={matches} onToggle={toggle} />
      ) : (
        <TreeView model={model} filters={filters} matches={matches} onToggle={toggle} />
      )}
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
