import { useEffect, useMemo, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import {
  Download,
  EthernetPort,
  Expand,
  Globe,
  LocateFixed,
  Minus,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  RefreshCw,
  Router,
  Scan,
  Search,
  ShieldCheck,
  Wifi,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import type {
  LinkEvent,
  ConnectionLink,
  NetworkDevice,
  NetworkSwitch,
  UsageInterface,
  WifiClient,
} from "../types";
import {
  buildInfra,
  COL_W,
  describeLinkEvent,
  layoutInfra,
  NODE_W,
  CARD_H,
  type InfraKind,
  type InfraNode,
  type SpeedTier,
} from "../infraModel";
import { navigate } from "../nav";
import { Button, Checkbox, TextInput } from "./ui";

// Infrastructure view of Topology: what the router connects to, left to right. Internet and its
// WAN links, the router, then one branch per port, radio and tunnel, with devices and switches
// hanging under the port they are cabled to. It reads the same store rows as the Topology
// drawing, so the two views cannot disagree.

const iconFor: Record<InfraKind, typeof Router> = {
  router: Router,
  ap: Wifi,
  switch: Network,
  port: EthernetPort,
  radio: Wifi,
  vpn: ShieldCheck,
  unknown: Router,
};

const tierWord: Record<SpeedTier, string> = {
  off: "No cable",
  slow: "Under 1 GbE",
  gig: "1 GbE",
  fast: "Faster than 1 GbE",
};

type View = { k: number; x: number; y: number };
const MIN_K = 0.3;
const MAX_K = 2.5;

function curve(x1: number, y1: number, x2: number, y2: number) {
  const mx = (x1 + x2) / 2;
  return `M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`;
}

const clip = (t: string, n: number) => (t.length > n ? t.slice(0, n - 1) + "…" : t);

export default function InfraMap({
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
  const [showFilters, setShowFilters] = useState(
    () => typeof window === "undefined" || window.innerWidth > 760,
  );
  const [showWan, setShowWan] = useState(true);
  const [showSsid, setShowSsid] = useState(false);
  const [showChannel, setShowChannel] = useState(false);
  const [showVpn, setShowVpn] = useState(true);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [hiddenPorts, setHiddenPorts] = useState<Set<string>>(new Set());
  const [finding, setFinding] = useState(false);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<View>({ k: 1, x: 0, y: 0 });
  const boxRef = useRef<HTMLDivElement>(null);
  const svgRef = useRef<SVGSVGElement>(null);
  const drag = useRef<{ x: number; y: number; vx: number; vy: number } | null>(null);
  const fitted = useRef(false);

  const layout = useMemo(
    () => layoutInfra(model, { collapsed, hiddenPorts, showWan, showVpn }),
    [model, collapsed, hiddenPorts, showWan, showVpn],
  );

  const multiRouter = new Set(linkEvents.map((e) => e.device_id)).size > 1;
  const q = query.trim().toLowerCase();
  const matches = useMemo(
    () => (q ? layout.nodes.filter((n) => n.node.search.includes(q)).map((n) => n.node.id) : []),
    [q, layout],
  );

  // First view keeps text readable (never below 0.62) and may cut the deep right side; Whole map
  // always fits everything.
  function fit(whole = false) {
    const box = boxRef.current;
    if (!box) return;
    const w = box.clientWidth || 800;
    const h = box.clientHeight || 500;
    const narrow = w < 560;
    const k = Math.min(
      1,
      Math.max(narrow ? 0.55 : whole ? MIN_K : 0.62, Math.min(w / layout.width, h / layout.height)),
    );
    if (narrow) {
      setView({ k, x: w / 2 - layout.root.x * k, y: h / 2 - layout.root.y * k });
      return;
    }
    setView({
      k,
      x: Math.max(0, (w - layout.width * k) / 2),
      y: Math.max(0, (h - layout.height * k) / 2),
    });
  }
  function centerOn(x: number, y: number, k = view.k) {
    const box = boxRef.current;
    if (!box) return;
    setView({ k, x: box.clientWidth / 2 - x * k, y: box.clientHeight / 2 - y * k });
  }
  function zoom(f: number) {
    const box = boxRef.current;
    const k = Math.min(MAX_K, Math.max(MIN_K, view.k * f));
    const cx = (box?.clientWidth ?? 0) / 2;
    const cy = (box?.clientHeight ?? 0) / 2;
    setView({ k, x: cx - ((cx - view.x) / view.k) * k, y: cy - ((cy - view.y) / view.k) * k });
  }
  // Fit once when the first drawing arrives, not on every refresh, so a pan survives Refresh.
  useEffect(() => {
    if (!fitted.current && layout.nodes.length) {
      fitted.current = true;
      fit();
    }
  }, [layout]);

  function onDown(e: ReactPointerEvent) {
    if ((e.target as Element).closest("[data-hit]")) return;
    drag.current = { x: e.clientX, y: e.clientY, vx: view.x, vy: view.y };
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }
  function onMove(e: ReactPointerEvent) {
    const d = drag.current;
    if (!d) return;
    setView((v) => ({ ...v, x: d.vx + e.clientX - d.x, y: d.vy + e.clientY - d.y }));
  }
  function onUp() {
    drag.current = null;
  }

  function toggle(id: string) {
    setCollapsed((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  }
  function togglePort(id: string) {
    setHiddenPorts((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  }
  function clearFilters() {
    setShowWan(true);
    setShowSsid(false);
    setShowChannel(false);
    setShowVpn(true);
    setCollapsed(new Set());
    setHiddenPorts(new Set());
    setQuery("");
  }
  const filtered =
    !showWan ||
    showSsid ||
    showChannel ||
    !showVpn ||
    collapsed.size > 0 ||
    hiddenPorts.size > 0 ||
    !!q;

  function download() {
    const svg = svgRef.current;
    if (!svg) return;
    const clone = svg.cloneNode(true) as SVGSVGElement;
    clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
    clone.setAttribute("viewBox", `0 0 ${layout.width} ${layout.height}`);
    clone.setAttribute("width", String(layout.width));
    clone.setAttribute("height", String(layout.height));
    clone.querySelector("[data-view]")?.removeAttribute("transform");
    clone.querySelectorAll("[data-hit]").forEach((el) => el.removeAttribute("tabindex"));
    const root = getComputedStyle(document.documentElement);
    let text = new XMLSerializer().serializeToString(clone);
    text = text.replace(
      /var\((--[a-z0-9-]+)\)/g,
      (_m, name: string) => root.getPropertyValue(name).trim() || "#667085",
    );
    const bg = root.getPropertyValue("--bg").trim() || "#ffffff";
    text = text.replace(/(<svg[^>]*>)/, `$1<rect width="100%" height="100%" fill="${bg}"/>`);
    const url = URL.createObjectURL(new Blob([text], { type: "image/svg+xml" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "infrastructure-map.svg";
    a.click();
    URL.revokeObjectURL(url);
  }
  function fullscreen() {
    const el = boxRef.current?.parentElement;
    if (!el) return;
    if (document.fullscreenElement) void document.exitFullscreen();
    else void el.requestFullscreen?.();
  }

  const nodeWarn = (n: InfraNode) => n.warn;

  return (
    <div className="infra" data-testid="infra-map">
      <div className="infra-bar" role="toolbar" aria-label="Map tools">
        <Button
          ariaLabel={showFilters ? "Hide filters" : "Show filters"}
          size="sm"
          variant="secondary"
          icon={showFilters ? <PanelLeftClose size={14} /> : <PanelLeftOpen size={14} />}
          ariaExpanded={showFilters}
          onClick={() => setShowFilters((v) => !v)}
        >
          <span className="infra-btn-label">{showFilters ? "Hide filters" : "Show filters"}</span>
        </Button>
        <Button
          ariaLabel="Find"
          size="sm"
          variant="secondary"
          icon={<Search size={14} />}
          ariaPressed={finding}
          onClick={() => {
            setFinding((v) => !v);
            if (finding) setQuery("");
          }}
        >
          <span className="infra-btn-label">Find</span>
        </Button>
        <Button
          ariaLabel="Refresh"
          size="sm"
          variant="secondary"
          icon={<RefreshCw size={14} />}
          busy={loading}
          onClick={onRefresh}
        >
          <span className="infra-btn-label">Refresh</span>
        </Button>
        <Button
          ariaLabel="Go to router"
          size="sm"
          variant="secondary"
          icon={<LocateFixed size={14} />}
          onClick={() => centerOn(layout.root.x, layout.root.y)}
        >
          <span className="infra-btn-label">Go to router</span>
        </Button>
        <Button
          ariaLabel="Whole map"
          size="sm"
          variant="secondary"
          icon={<Scan size={14} />}
          onClick={() => fit(true)}
        >
          <span className="infra-btn-label">Whole map</span>
        </Button>
        <Button
          ariaLabel="Zoom in"
          size="sm"
          variant="secondary"
          icon={<ZoomIn size={14} />}
          onClick={() => zoom(1.25)}
        >
          <span className="infra-btn-label">Zoom in</span>
        </Button>
        <Button
          ariaLabel="Zoom out"
          size="sm"
          variant="secondary"
          icon={<ZoomOut size={14} />}
          onClick={() => zoom(0.8)}
        >
          <span className="infra-btn-label">Zoom out</span>
        </Button>
        <Button
          ariaLabel="Download"
          size="sm"
          variant="secondary"
          icon={<Download size={14} />}
          onClick={download}
        >
          <span className="infra-btn-label">Download</span>
        </Button>
        <Button
          ariaLabel="Full screen"
          size="sm"
          variant="secondary"
          icon={<Expand size={14} />}
          onClick={fullscreen}
        >
          <span className="infra-btn-label">Full screen</span>
        </Button>
      </div>
      {finding && (
        <div className="infra-find">
          <TextInput
            ariaLabel="Find a port, device or radio"
            placeholder="Find a port, device or radio"
            value={query}
            onChange={setQuery}
            onKeyDown={(e) => {
              if (e.key !== "Enter") return;
              const hit = layout.nodes.find((n) => n.node.id === matches[0]);
              if (hit) centerOn(hit.x, hit.y, Math.max(view.k, 1));
            }}
          />
          <span className="muted" aria-live="polite">
            {q ? `${matches.length} found` : ""}
          </span>
        </div>
      )}
      <div className={"infra-body" + (showFilters ? "" : " no-filters")}>
        {showFilters && (
          <aside className="infra-side" aria-label="Map filters">
            <Checkbox checked={showWan} onChange={setShowWan} label="Show internet traffic" />
            {(model.hasSsid || model.hasChannel) && (
              <section>
                <h4>Labels</h4>
                {model.hasSsid && (
                  <Checkbox checked={showSsid} onChange={setShowSsid} label="Wi-Fi name (SSID)" />
                )}
                {model.hasChannel && (
                  <Checkbox checked={showChannel} onChange={setShowChannel} label="Channel" />
                )}
              </section>
            )}
            {model.hasVpn && (
              <section>
                <h4>Networks</h4>
                <Checkbox checked={showVpn} onChange={setShowVpn} label="VPN tunnels" />
              </section>
            )}
            {model.tiles.length > 0 && (
              <section>
                <h4>Ports</h4>
                <div className="infra-ports">
                  {model.tiles.map((t) => {
                    const off = hiddenPorts.has(t.id);
                    return (
                      <Button
                        key={t.id}
                        variant="tile"
                        className={`infra-port tier-${t.tier}` + (off ? " is-hidden" : "")}
                        aria-pressed={!off}
                        disabled={t.wan}
                        title={`${t.name}: ${t.wan ? "Internet port" : tierWord[t.tier]}`}
                        onClick={() => togglePort(t.id)}
                      >
                        <i className="infra-led" aria-hidden />
                        <span>{t.name}</span>
                        <small>{t.speed}</small>
                      </Button>
                    );
                  })}
                </div>
              </section>
            )}
            <section>
              <h4>Link changes</h4>
              {linkEvents.length === 0 ? (
                <p className="muted">No port went up, down or changed speed in the last 30 days.</p>
              ) : (
                <ul className="infra-log">
                  {linkEvents.slice(0, 8).map((c, i) => (
                    <li key={i}>
                      <time>
                        {new Date(c.at).toLocaleString([], {
                          weekday: "short",
                          hour: "2-digit",
                          minute: "2-digit",
                        })}
                      </time>{" "}
                      {(multiRouter ? c.device_name + " " : "") + describeLinkEvent(c)}
                    </li>
                  ))}
                </ul>
              )}
            </section>
            <div className="infra-foot">
              <Button variant="link" disabled={!filtered} onClick={clearFilters}>
                Clear filters
              </Button>
              <span className="muted">{model.online} online</span>
            </div>
          </aside>
        )}
        <div className="infra-canvas" ref={boxRef}>
          <svg
            ref={svgRef}
            role="group"
            aria-label="Infrastructure map: internet, router, ports, radios and the devices behind them"
            className="infra-svg"
            onPointerDown={onDown}
            onPointerMove={onMove}
            onPointerUp={onUp}
            onPointerCancel={onUp}
          >
            <g data-view transform={`translate(${view.x} ${view.y}) scale(${view.k})`}>
              {layout.wanEdges.map((w) => (
                <g key={w.id}>
                  <path
                    d={curve(w.x1, w.y1, w.x2, w.y2)}
                    className={"infra-edge" + (w.connected ? "" : " is-off")}
                  />
                  <text
                    className="infra-edge-label"
                    x={(w.x1 + w.x2) / 2}
                    y={(w.y1 + w.y2) / 2 - 8}
                    textAnchor="middle"
                  >
                    {w.connected ? w.label : "not connected"}
                  </text>
                </g>
              ))}
              {layout.edges.map((e) => {
                const dashed = e.look === "guess" || e.look === "unsure";
                return (
                  <path
                    key={e.id}
                    d={curve(e.x1, e.y1, e.x2, e.y2)}
                    className={
                      "infra-edge" +
                      (e.look === "unsure" ? " is-unsure" : dashed ? " is-dashed" : "")
                    }
                  />
                );
              })}
              {layout.wans.map((w) => (
                <g
                  key={w.id}
                  className={"infra-node infra-wan" + (w.connected ? "" : " is-off")}
                  transform={`translate(${w.x} ${w.y})`}
                >
                  <rect
                    x={-NODE_W / 2}
                    y={-CARD_H / 2}
                    width={NODE_W}
                    height={CARD_H}
                    rx={10}
                    className="infra-card"
                  />
                  <circle cx={-NODE_W / 2 + 22} cy={0} r={13} className="infra-ring" />
                  <Globe
                    x={-NODE_W / 2 + 13}
                    y={-9}
                    width={18}
                    height={18}
                    className="infra-glyph"
                    aria-hidden
                  />
                  <text className="infra-title" x={-NODE_W / 2 + 44} y={-3}>
                    {w.title}
                  </text>
                  <text className="infra-sub" x={-NODE_W / 2 + 44} y={12}>
                    {w.connected ? "Connected" : "Not connected"}
                  </text>
                </g>
              ))}
              {layout.nodes.map((p) => {
                const n = p.node;
                const Icon = iconFor[n.kind];
                const lit = matches.includes(n.id);
                const dim = !!q && !lit;
                const open = n.deviceId ? () => navigate("/devices/" + n.deviceId) : undefined;
                const subs = [n.lines.join(" · ")].filter(Boolean);
                if (showChannel && n.channel)
                  subs.push(
                    /^\d/.test(n.channel) ? `Channel ${n.channel}` : `Channel: ${n.channel}`,
                  );
                if (showSsid && n.ssid) subs.push(n.ssid);
                const h = CARD_H + Math.max(0, subs.length - 1) * 14 + (n.warn ? 14 : 0);
                const left = -NODE_W / 2;
                return (
                  <g
                    key={n.id}
                    transform={`translate(${p.x} ${p.y})`}
                    opacity={dim ? 0.3 : 1}
                    data-hit
                    role={open ? "link" : undefined}
                    tabIndex={open ? 0 : undefined}
                    aria-label={open ? `Open ${n.title}` : undefined}
                    className={"infra-node" + (open ? " is-link" : "") + (lit ? " is-hit" : "")}
                    onClick={open}
                    onKeyDown={(e) => {
                      if (open && (e.key === "Enter" || e.key === " ")) {
                        e.preventDefault();
                        open();
                      }
                    }}
                  >
                    <title>{n.title}</title>
                    <rect
                      x={left}
                      y={-h / 2}
                      width={NODE_W}
                      height={h}
                      rx={10}
                      className="infra-card"
                    />
                    <circle
                      cx={left + 22}
                      cy={0}
                      r={13}
                      className={"infra-ring tier-" + (n.tier ?? "gig")}
                    />
                    <Icon
                      x={left + 13}
                      y={-9}
                      width={18}
                      height={18}
                      className={"infra-glyph tier-" + (n.tier ?? "gig")}
                      aria-hidden
                    />
                    <text className="infra-title" x={left + 44} y={-h / 2 + 22}>
                      {clip(n.title, 19)}
                    </text>
                    {subs.map((l, i) => (
                      <text key={i} className="infra-sub" x={left + 44} y={-h / 2 + 37 + i * 14}>
                        {clip(l, 27)}
                      </text>
                    ))}
                    {nodeWarn(n) && (
                      <text className="infra-warn" x={left + 44} y={-h / 2 + 37 + subs.length * 14}>
                        {clip(nodeWarn(n) ?? "", 26)}
                      </text>
                    )}
                  </g>
                );
              })}
              {layout.nodes
                .filter((p) => p.node.children.length > 0)
                .map((p) => {
                  const isOpen = !collapsed.has(p.node.id);
                  return (
                    <g
                      key={"chip" + p.node.id}
                      data-hit
                      role="button"
                      tabIndex={0}
                      aria-expanded={isOpen}
                      aria-label={`${isOpen ? "Collapse" : "Expand"} ${p.node.title}`}
                      className="infra-chip"
                      transform={`translate(${p.x + NODE_W / 2 + (COL_W - NODE_W) / 4} ${p.y})`}
                      onClick={() => toggle(p.node.id)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          toggle(p.node.id);
                        }
                      }}
                    >
                      <circle r={11} />
                      {isOpen ? (
                        <Minus x={-7} y={-7} width={14} height={14} />
                      ) : (
                        <Plus x={-7} y={-7} width={14} height={14} />
                      )}
                      {!isOpen && (
                        <text y={26} textAnchor="middle" className="infra-sub">
                          {p.hidden}
                        </text>
                      )}
                    </g>
                  );
                })}
            </g>
          </svg>
        </div>
      </div>
    </div>
  );
}
