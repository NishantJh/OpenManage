import { useState } from "react";
import { apiStream } from "../../api";
import type { MtuEvent } from "../../types";
import { Callout, Loading } from "../ui";
import TargetForm from "./TargetForm";
import { mtuVerdict, type Verdict } from "./netTools";

export default function MtuTest({ deviceId }: { deviceId: string }) {
  const [target, setTarget] = useState("1.1.1.1");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [verdict, setVerdict] = useState<Verdict | null>(null);

  const [sizes, setSizes] = useState<{ size: number; got: boolean | null }[]>([]);

  function hear(e: MtuEvent) {
    if (e.type === "done") return setVerdict(mtuVerdict(e.result, target.trim()));
    setSizes((all) => [...all.filter((s) => s.size !== e.size), { size: e.size, got: e.got }]);
  }

  async function run() {
    setBusy(true);
    setError("");
    setVerdict(null);
    setSizes([]);
    try {
      await apiStream<MtuEvent>(
        `/api/devices/${encodeURIComponent(deviceId)}/mtu-test`,
        "POST",
        { target: target.trim() },
        hear,
        "Could not run the packet size test",
      );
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
      {busy && (
        <Loading
          label={
            sizes.length
              ? `Trying ${sizes[sizes.length - 1].size} bytes to ${target.trim()}…`
              : "Connecting to the device…"
          }
        />
      )}
      {sizes.length > 0 && (
        <ul className="field-help" aria-label="Sizes tried">
          {/* A size never answered, such as for an unknown name, is not left "trying". */}
          {sizes
            .filter((s) => busy || s.got !== null)
            .map((s) => (
              <li key={s.size}>
                {s.size} bytes: {s.got === null ? "trying" : s.got ? "got through" : "lost"}
              </li>
            ))}
        </ul>
      )}
      {error && <Callout tone="warn">{error}</Callout>}
      {verdict && (
        <Callout tone={verdict.tone} title={verdict.title}>
          <p>{verdict.text}</p>
        </Callout>
      )}
    </>
  );
}
