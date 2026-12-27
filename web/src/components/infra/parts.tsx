import type { CSSProperties } from "react";
import { Router, Wifi } from "lucide-react";
import type { InfraNode } from "../../infraModel";
import type { Plug } from "../../infraFace";
import { describeLink } from "../../linkLabel";
import { Button, PortIcon, StatusPill } from "../ui";
import type { InfraFilters } from "./InfraBoard";
import { usePlain } from "../../useUIPrefs";

export function NodeIcon({ node, size }: { node: InfraNode; size: number }) {
  if (node.kind === "router" || node.kind === "unknown") return <Router size={size} aria-hidden />;
  if (node.kind === "ap" || node.kind === "radio") return <Wifi size={size} aria-hidden />;
  return <PortIcon kind={node.kind === "switch" ? "switch" : node.kind} size={size} />;
}

// The speed class of a plug or card (LED colour and icon tint).
export function plugClass(p: Plug) {
  if (p.kind === "wan") return p.tier === "off" ? "wan off" : "wan";
  if (p.kind === "radio" || p.kind === "vpn") return p.kind;
  return p.tier === "slow" ? "slow" : p.tier === "fast" ? "fast" : p.tier === "off" ? "off" : "gig";
}

// Detail line of a card: the node's own lines, plus Wi-Fi names and channels when those labels are on.
export function nodeSub(n: InfraNode, f: Pick<InfraFilters, "showSsid" | "showChannel">) {
  const parts = [n.lines.join(" · ")];
  if (f.showChannel && n.channel)
    parts.push(
      /^\d/.test(n.channel) ? `channel ${n.channel}` : `channel ${n.channel.toLowerCase()}`,
    );
  if (f.showSsid && n.ssid) parts.push(n.ssid);
  return parts.filter(Boolean).join(" · ");
}

export function LinkFactLine({ node, onInspect }: { node: InfraNode; onInspect?: () => void }) {
  const plain = usePlain();
  if (!node.linkFact) return null;
  const d = describeLink(node.linkFact, plain);
  return (
    <div className="ib-link-fact">
      <PortIcon kind={d.iconKind} size={12} />
      <span>{d.label}</span>
      {d.port && <code>{d.port}</code>}
      {d.hopBadge && <span className="ib-hop-badge">{d.hopBadge}</span>}
      {d.slow && (
        <span title={d.slowReason} aria-label={d.slowReason}>
          <StatusPill tone="warn">Slow</StatusPill>
        </span>
      )}
      {onInspect && (
        <Button
          variant="link"
          size="sm"
          ariaLabel={`Link details for ${node.title}`}
          onClick={onInspect}
        >
          Details
        </Button>
      )}
    </div>
  );
}

// Absolute position and size of a laid-out card, in layout pixels.
export function at(left?: number, top?: number, width?: number, height?: number): CSSProperties {
  return { left, top, width, height };
}

// The tree is shrunk to fit its box (never below 70%), then scrolls sideways if still too wide.
export function fitted(width: number, height: number, boxWidth: number): CSSProperties {
  const zoom = boxWidth > 0 ? Math.min(1, Math.max(0.7, (boxWidth - 24) / width)) : 1;
  return { width, height, zoom };
}
