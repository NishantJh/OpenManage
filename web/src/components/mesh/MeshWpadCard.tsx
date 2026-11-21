import { Button, Card, StatusPill } from "../ui";
import type { MeshWpad } from "../../types";

const tone = { ok: "ok", basic_or_mini: "bad", mixed_build: "warn", unknown: "mute" } as const;
const label = {
  ok: "Same full build",
  basic_or_mini: "Needs the full build",
  mixed_build: "Different build",
  unknown: "Packages not read yet",
} as const;

// OB6a: the mesh preview lists every node and its wpad build. Refusing is the point: mixed
// builds broke the SAE data path in the lab, so the card shows the one build all nodes need.
export default function MeshWpadCard({
  view,
  onUpgrade,
}: {
  view: MeshWpad;
  onUpgrade?: (deviceID: string) => void;
}) {
  return (
    <Card
      title="Mesh Wi-Fi package"
      subtitle={view.ready ? "All nodes match." : "All nodes must match before a mesh is set up."}
      tone={view.ready ? "green" : "amber"}
    >
      <ul className="mesh-wpad-list">
        {view.nodes.map((n) => (
          <li key={n.device_id}>
            <span>
              <b>{n.name}</b>
              <small>{n.detail}</small>
            </span>
            <StatusPill tone={tone[n.state]}>{label[n.state]}</StatusPill>
            {!view.ready && n.state !== "ok" && onUpgrade && view.target && (
              <Button variant="link" onClick={() => onUpgrade(n.device_id)}>
                Change to {view.target}
              </Button>
            )}
          </li>
        ))}
      </ul>
      <p className="muted">{view.message}</p>
    </Card>
  );
}
