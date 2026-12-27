import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Globe, Minus, Plus } from "lucide-react";
import { navigate } from "../../nav";
import { flatten, type InfraModel, type InfraNode } from "../../infraModel";
import {
  FACE_HEAD,
  FACE_W,
  FACE_X,
  COL_GAP,
  NODE_H,
  NODE_W,
  PLUG_H,
  SKY_W,
  layoutFace,
} from "../../infraFace";
import { Button, PortIcon } from "../ui";
import type { InfraFilters } from "./InfraBoard";
import { LinkFactLine, NodeIcon, at, fitted, nodeSub, plugClass } from "./parts";
import { MoveButton, dndClass, dragProps, dropProps, useDnd } from "./dnd";

const curve = (x1: number, y1: number, x2: number, y2: number) => {
  const m = (x1 + x2) / 2;
  return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
};

// Tree: the router is a faceplate on the left with one plug per port, radio and tunnel. A line
// leaves each plug's socket to what is behind it, then on to its own children, left to right.
export default function TreeView({
  model,
  filters,
  matches,
  onToggle,
  onInspectLink,
}: {
  model: InfraModel;
  filters: InfraFilters;
  matches: Set<string>;
  onToggle: (id: string) => void;
  onInspectLink?: (node: InfraNode) => void;
}) {
  const d = useDnd();
  const wrapRef = useRef<HTMLDivElement>(null);
  const [wrapW, setWrapW] = useState(0);
  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWrapW(el.clientWidth));
    ro.observe(el);
    setWrapW(el.clientWidth);
    return () => ro.disconnect();
  }, []);
  const [heights, setHeights] = useState<ReadonlyMap<string, number>>(new Map());
  // Runs after every render: a filter, a font or a narrower box can rewrap a card.
  useLayoutEffect(() => {
    const next = new Map<string, number>();
    wrapRef.current
      ?.querySelectorAll<HTMLElement>(".ib-node[data-node]")
      .forEach((el) => next.set(el.dataset.node!, el.offsetHeight));
    if (next.size !== heights.size || [...next].some(([id, h]) => heights.get(id) !== h))
      setHeights(next);
  });
  const hiddenPorts = new Set<string>();
  const lay = layoutFace(model, {
    collapsed: filters.collapsed,
    hiddenPorts,
    showWan: filters.showWan,
    showVpn: filters.showVpn,
    heights,
  });
  const q = filters.query;
  const hasHit = (id: string) => {
    const n = flatten(model.root).find((x) => x.id === id);
    return !q || !n || flatten(n).some((x) => matches.has(x.id));
  };
  return (
    <div className="ib-tree-wrap" ref={wrapRef}>
      <div className="at" style={fitted(lay.width, lay.height, wrapW)}>
        <svg className="wires" width={lay.width} height={lay.height} aria-hidden>
          {lay.wanEdges.map((w) => (
            <path
              key={w.id}
              className={w.connected ? "cyan" : "dash"}
              d={curve(w.x1, w.y1, w.x2, w.y2)}
            />
          ))}
          {lay.edges.map((e) => (
            <path key={e.id} className={e.dashed ? "dash" : ""} d={curve(e.x1, e.y1, e.x2, e.y2)} />
          ))}
        </svg>
        {lay.wans.map((w) => (
          <div
            key={w.id}
            className={"abs ib-wan" + (w.connected ? "" : " off")}
            style={at(16, w.y - 30, SKY_W)}
          >
            <Globe size={22} aria-hidden />
            <div>
              <b>{w.title}</b>
              <small>{w.connected ? w.label : w.label + " · not connected"}</small>
            </div>
          </div>
        ))}
        <div className="abs ib-router" style={at(FACE_X, 16, FACE_W, lay.faceH)}>
          <div
            className="ib-router-head"
            style={at(undefined, undefined, undefined, FACE_HEAD - 20)}
          >
            <span className="ib-head-ico">
              <NodeIcon node={model.root} size={20} />
            </span>
            <div>
              <b>{model.root.title}</b>
              <small>
                {[model.root.lines[0], `${model.online} online`].filter(Boolean).join(" · ")}
              </small>
            </div>
          </div>
          {lay.plugs.map((p) => (
            <div
              key={p.id}
              className={`ib-pl ${plugClass(p)}${q && !hasHit(p.id) && p.node ? " ib-dim" : ""}${dndClass(d, model, p.id)}`}
              {...dropProps(d, model, p.id)}
              style={at(undefined, undefined, undefined, PLUG_H)}
            >
              <i className="led" aria-hidden />
              <span className="ico">
                <PortIcon kind={p.kind === "port" ? "ethernet" : p.kind} size={18} />
              </span>
              <div>
                <b>{p.name}</b>
                <small>{p.sub}</small>
              </div>
              <i className="sock" aria-hidden />
            </div>
          ))}
        </div>
        {lay.nodes.map((p) => {
          const n = p.node;
          const go = n.deviceId ? () => navigate("/devices/" + n.deviceId) : undefined;
          const dim = !!q && !hasHit(n.id);
          return (
            <div
              key={n.id}
              data-node={n.id}
              className={
                "abs ib-node" +
                (n.look === "guess" || n.look === "unsure" ? " guess" : "") +
                (matches.has(n.id) ? " is-hit" : "") +
                (dim ? " ib-dim" : "") +
                dndClass(d, model, n.id)
              }
              style={at(p.x, p.y - NODE_H / 2, NODE_W)}
              {...dragProps(d, model, n.id)}
              {...dropProps(d, model, n.id)}
            >
              <span className="ico">
                <NodeIcon node={n} size={15} />
              </span>
              <div className="grow">
                {go ? (
                  <Button variant="link" onClick={go}>
                    {n.title}
                  </Button>
                ) : (
                  <b>{n.title}</b>
                )}
                <small>{nodeSub(n, filters)}</small>
                <LinkFactLine
                  node={n}
                  onInspect={onInspectLink && n.linkFact ? () => onInspectLink(n) : undefined}
                />
                {n.warn && <div className="ib-warn">{n.warn}</div>}
              </div>
              <MoveButton id={n.id} title={n.title} model={model} />
            </div>
          );
        })}
        {lay.nodes
          .filter((p) => p.node.children.length > 0)
          .map((p) => {
            const open = !filters.collapsed.has(p.node.id);
            return (
              <div key={"c" + p.node.id} className="chip-pos" style={at(p.x - COL_GAP / 2, p.y)}>
                <Button
                  size="sm"
                  variant="icon"
                  className="chip"
                  ariaLabel={`${open ? "Collapse" : "Expand"} ${p.node.title}`}
                  ariaExpanded={open}
                  icon={open ? <Minus size={12} /> : <Plus size={12} />}
                  onClick={() => onToggle(p.node.id)}
                />
              </div>
            );
          })}
      </div>
    </div>
  );
}
