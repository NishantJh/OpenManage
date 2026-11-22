import { useState } from "react";
import { Wifi } from "lucide-react";
import { Button, Card, Segmented, StatusPill } from "../ui";
import type { MeshWpad } from "../../types";

const tone = { ok: "ok", basic_or_mini: "bad", mixed_build: "warn", unknown: "mute" } as const;
const label = {
  ok: "Same full build",
  basic_or_mini: "Needs full mesh build",
  mixed_build: "Different build",
  unknown: "Packages not read yet",
} as const;

// OB6a: the mesh preview lists every node and its wpad-mesh-* build. Refusing is the point:
// mixed builds broke the SAE data path in the lab, so the card shows the one build all nodes need.
export default function MeshWpadCard({
  view,
  onUpgrade,
}: {
  view: MeshWpad;
  onUpgrade?: (deviceID: string, target: string) => void;
}) {
  const choices = view.target_choices ?? [];
  const [picked, setPicked] = useState(choices[0] ?? "");
  const effectiveTarget = view.target || (choices.includes(picked) ? picked : (choices[0] ?? ""));

  return (
    <Card
      icon={<Wifi size={16} aria-hidden="true" />}
      title="Mesh Wi-Fi package"
      subtitle={view.ready ? "All nodes match." : "All nodes must match before a mesh is set up."}
      tone={view.ready ? "green" : "amber"}
    >
      {!view.ready && !view.target && choices.length > 1 && (
        <div className="mesh-wpad-choice">
          <Segmented
            label="Pick a full mesh Wi-Fi package"
            value={effectiveTarget}
            onChange={setPicked}
            options={choices.map((c) => ({ value: c, label: c }))}
          />
        </div>
      )}
      {view.nodes.length > 0 && (
        <ul className="mesh-wpad-list">
          {view.nodes.map((n) => (
            <li key={n.device_id}>
              <span>
                <strong>{n.name}</strong>
                <small>{n.detail}</small>
              </span>
              <StatusPill tone={tone[n.state]}>{label[n.state]}</StatusPill>
              {!view.ready &&
                (n.state === "basic_or_mini" || n.state === "mixed_build") &&
                onUpgrade &&
                effectiveTarget && (
                  <Button variant="link" onClick={() => onUpgrade(n.device_id, effectiveTarget)}>
                    Change to {effectiveTarget}
                  </Button>
                )}
            </li>
          ))}
        </ul>
      )}
      <p className="muted">{view.message}</p>
    </Card>
  );
}
