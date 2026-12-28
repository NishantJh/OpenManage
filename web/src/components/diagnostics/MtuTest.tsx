import { useState } from "react";
import { apiJSON } from "../../api";
import type { MtuResult } from "../../types";
import { Callout } from "../ui";
import TargetForm from "./TargetForm";
import { mtuVerdict, type Verdict } from "./netTools";

export default function MtuTest({ deviceId }: { deviceId: string }) {
  const [target, setTarget] = useState("1.1.1.1");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [verdict, setVerdict] = useState<Verdict | null>(null);

  async function run() {
    setBusy(true);
    setError("");
    setVerdict(null);
    try {
      const r = await apiJSON<MtuResult>(
        `/api/devices/${encodeURIComponent(deviceId)}/mtu-test`,
        "POST",
        { target: target.trim() },
        "Could not run the packet size test",
      );
      setVerdict(mtuVerdict(r, target.trim()));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not run the packet size test");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <TargetForm
        target={target}
        onTarget={setTarget}
        placeholder="1.1.1.1"
        busy={busy}
        label="Run"
        busyWord="Testing"
        onRun={run}
      />
      {error && <Callout tone="warn">{error}</Callout>}
      {verdict && (
        <Callout tone={verdict.tone} title={verdict.title}>
          <p>{verdict.text}</p>
        </Callout>
      )}
    </>
  );
}
