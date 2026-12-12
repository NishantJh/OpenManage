import { ChevronDown, ChevronUp, Globe } from "lucide-react";
import { navigate } from "../../nav";
import { type InfraModel, type InfraNode, flatten } from "../../infraModel";
import { looseNodes, plugsOf, type Plug } from "../../infraFace";
import { Button, PortIcon } from "../ui";
import type { InfraFilters } from "./InfraBoard";
import { LinkFactLine, NodeIcon, nodeSub, plugClass } from "./parts";
import { MoveButton, dndClass, dragProps, dropProps, useDnd } from "./dnd";

// Board: Internet on top, the router as a card with a strip of plugs, one lane under each plug.
export default function BoardView({
  model,
  filters,
  matches,
  onToggle,
  onInspectLink,
  simple = false,
}: {
  model: InfraModel;
  filters: InfraFilters;
  matches: Set<string>;
  onToggle: (id: string) => void;
  onInspectLink?: (node: InfraNode) => void;
  simple?: boolean;
}) {
  const plugs = plugsOf(model, { showVpn: filters.showVpn });
  const q = filters.query;
  const hit = (n: InfraNode) => !q || flatten(n).some((x) => matches.has(x.id));
  const lanes = plugs.filter((p) => p.node && (p.kind === "port" || hit(p.node)));
  const loose = looseNodes(model);
  return (
    <div className="ib-board">
      {filters.showWan && model.wans.length > 0 && (
        <div>
          <div className="ib-sky">
            {model.wans.map((w) => (
              <div key={w.id} className={"ib-wan" + (w.connected ? "" : " off")}>
                <Globe size={22} aria-hidden />
                <div>
                  <b>{w.title}</b>
                  <small>{w.connected ? w.label : w.label + " · not connected"}</small>
                </div>
              </div>
            ))}
          </div>
          <div className="ib-pipe" aria-hidden />
        </div>
      )}
      <div className="ib-router">
        <div className="ib-router-head">
          <span className="ib-head-ico">
            <NodeIcon node={model.root} size={22} />
          </span>
          <div>
            <b>{model.root.title}</b>
            <small>
              {[model.root.lines[0], `${model.online} online`].filter(Boolean).join(" · ")}
            </small>
          </div>
        </div>
        <div className="ib-strip">
          {plugs.map((p) => (
            <PlugButton
              key={p.id}
              model={model}
              plug={p}
              dim={!!q && !(p.node && hit(p.node))}
              lit={!!p.node && matches.has(p.node.id)}
              onClick={() => {
                if (!p.node) return;
                document.getElementById("lane-" + p.id)?.scrollIntoView({ block: "nearest" });
              }}
            />
          ))}
        </div>
      </div>
      <div className="ib-lanes">
        {lanes.map((p) => (
          <Lane
            key={p.id}
            model={model}
            plug={p}
            filters={filters}
            matches={matches}
            onToggle={onToggle}
            onInspectLink={onInspectLink}
            simple={simple}
            showLabels
          />
        ))}
        {loose.filter(hit).length > 0 && (
          <section className="ib-lane">
            <div className="ib-lane-head">
              <span className="ico">
                <PortIcon kind="uplink" size={16} />
              </span>
              <div>
                <b>Other connections</b>
                <small>Saved without a port</small>
              </div>
            </div>
            <NodeList
              model={model}
              nodes={loose.filter(hit)}
              filters={filters}
              matches={matches}
              onToggle={onToggle}
              onInspectLink={onInspectLink}
              simple={simple}
            />
          </section>
        )}
      </div>
    </div>
  );
}

export function PlugButton({
  model,
  plug,
  dim,
  lit,
  onClick,
}: {
  model: InfraModel;
  plug: Plug;
  dim: boolean;
  lit: boolean;
  onClick: () => void;
}) {
  const d = useDnd();
  return (
    <div className={"ib-port-slot" + dndClass(d, model, plug.id)} {...dropProps(d, model, plug.id)}>
      <Button
        variant="tile"
        className={`ib-port ${plugClass(plug)}${dim ? " ib-dim" : ""}${lit ? " is-hit" : ""}`}
        title={`${plug.name}: ${plug.sub}`}
        onClick={onClick}
      >
        <i className="led" aria-hidden />
        {plug.badge > 0 && <span className="n">{plug.badge}</span>}
        <span className="ico">
          <PortIcon kind={plug.kind === "port" ? "ethernet" : plug.kind} size={20} />
        </span>
        <b>{plug.name}</b>
        <small>{plug.sub}</small>
      </Button>
    </div>
  );
}

function Lane({
  model,
  plug,
  filters,
  matches,
  onToggle,
  onInspectLink,
  simple = false,
}: {
  model: InfraModel;
  plug: Plug;
  filters: InfraFilters;
  matches: Set<string>;
  onToggle: (id: string) => void;
  onInspectLink?: (node: InfraNode) => void;
  simple?: boolean;
  showLabels?: boolean;
}) {
  const node = plug.node!;
  const open = !filters.collapsed.has(node.id);
  const sub = [nodeSub(node, filters)].filter(Boolean).join(" · ");
  const d = useDnd();
  return (
    <section
      className={"ib-lane" + dndClass(d, model, plug.id)}
      id={"lane-" + plug.id}
      {...dropProps(d, model, plug.id)}
    >
      <div className="ib-lane-head">
        <span className="ico">
          <PortIcon kind={plug.kind === "port" ? "ethernet" : plug.kind} size={16} />
        </span>
        <div>
          <b>{node.title}</b>
          <small>{sub}</small>
          {node.warn && <div className="ib-warn">{node.warn}</div>}
        </div>
        {node.children.length > 0 && (
          <Button
            size="sm"
            variant="icon"
            ariaLabel={`${open ? "Collapse" : "Expand"} ${node.title}`}
            ariaExpanded={open}
            icon={open ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
            onClick={() => onToggle(node.id)}
          />
        )}
      </div>
      {open && node.children.length > 0 ? (
        <NodeList
          model={model}
          nodes={node.children}
          filters={filters}
          matches={matches}
          onToggle={onToggle}
          onInspectLink={onInspectLink}
          simple={simple}
        />
      ) : (
        !node.children.length && (
          <div className="ib-empty">
            {plug.kind === "port"
              ? plug.tier === "off"
                ? "No cable plugged in."
                : "Nothing known behind this port."
              : plug.kind === "vpn"
                ? "Tunnel on this device."
                : "Connected devices appear under Wi-Fi."}
          </div>
        )
      )}
    </section>
  );
}

function NodeList({
  model,
  nodes,
  filters,
  matches,
  onToggle,
  onInspectLink,
  simple = false,
}: {
  model: InfraModel;
  nodes: InfraNode[];
  filters: InfraFilters;
  matches: Set<string>;
  onToggle: (id: string) => void;
  onInspectLink?: (node: InfraNode) => void;
  simple?: boolean;
}) {
  const d = useDnd();
  return (
    <ul className="ib-tree">
      {nodes.map((n) => {
        const open = !filters.collapsed.has(n.id);
        const go = n.deviceId ? () => navigate("/devices/" + n.deviceId) : undefined;
        return (
          <li key={n.id}>
            <div
              className={
                "ib-node" +
                (n.look === "guess" || n.look === "unsure" ? " guess" : "") +
                (matches.has(n.id) ? " is-hit" : "") +
                dndClass(d, model, n.id)
              }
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
                  simple={simple}
                  onInspect={onInspectLink && n.linkFact ? () => onInspectLink(n) : undefined}
                />
                {n.warn && <div className="ib-warn">{n.warn}</div>}
              </div>
              <MoveButton id={n.id} title={n.title} model={model} />
              {n.children.length > 0 && (
                <Button
                  size="sm"
                  variant="icon"
                  ariaLabel={`${open ? "Collapse" : "Expand"} ${n.title}`}
                  ariaExpanded={open}
                  icon={open ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
                  onClick={() => onToggle(n.id)}
                />
              )}
            </div>
            {open && n.children.length > 0 && (
              <NodeList
                model={model}
                nodes={n.children}
                filters={filters}
                matches={matches}
                onToggle={onToggle}
                onInspectLink={onInspectLink}
                simple={simple}
              />
            )}
          </li>
        );
      })}
    </ul>
  );
}
