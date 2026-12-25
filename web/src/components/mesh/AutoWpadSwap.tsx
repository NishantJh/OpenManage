import { useState } from "react";
import { Button, Callout } from "../ui";
import { runWifiSwapJob } from "./wifiSwapJob";
import type { MeshWpad } from "../../types";

// PS2: the Wi-Fi software that must match for a mesh is switched by OpenManage itself, one access
// point at a time, through the existing job (backup of the old package, rollback, read-back).
// The user chooses nothing: no package names, no typed name. One button, because Wi-Fi restarts
// briefly on each access point and that is never started without an opt-in.
export default function AutoWpadSwap({
  wpad,
  onChanged,
}: {
  wpad: MeshWpad;
  onChanged: () => void;
}) {
  const target = wpad.target ?? "";
  const todo = wpad.nodes.filter((n) => n.state !== "unknown" && n.package && n.package !== target);
  const [busy, setBusy] = useState(false),
    [done, setDone] = useState(0),
    [error, setError] = useState("");
  if (!wpad.auto_swap || !target || todo.length === 0) return null;

  async function run() {
    setBusy(true);
    setError("");
    setDone(0);
    try {
      for (const [i, n] of todo.entries()) {
        const problem = await runWifiSwapJob(n.device_id, target);
        if (problem) {
          setError(n.name + ": " + problem);
          return;
        }
        setDone(i + 1);
      }
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not update the Wi-Fi software");
    } finally {
      setBusy(false);
    }
  }

  const label = (n: (typeof todo)[number]) =>
    n.clients !== undefined && n.clients >= 0
      ? n.name + " (" + n.clients + (n.clients === 1 ? " device" : " devices") + " connected)"
      : n.name;
  const connected = todo.reduce((t, n) => t + Math.max(0, n.clients ?? 0), 0);
  return (
    <Callout tone="warn" title="Wi-Fi software update needed">
      {wpad.message} Wi-Fi restarts for a short time on {todo.map(label).join(", ")} and devices
      reconnect.
      {connected > 0 ? " Better when fewer people are online, such as late at night." : ""} A copy
      of the old software is kept in case anything goes wrong.
      {error && <div>{error}</div>}
      <div className="mesh-retry-row">
        <Button busy={busy} size="sm" onClick={run} disabled={busy}>
          {busy ? `Updating ${Math.min(done + 1, todo.length)} of ${todo.length}…` : "Update now"}
        </Button>
      </div>
    </Callout>
  );
}
