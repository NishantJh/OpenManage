import { useState } from "react";
import { apiJSON } from "../../api";
import type { PortCheckResult } from "../../types";
import { Callout, Loading, TextInput } from "../ui";
import TargetForm from "./TargetForm";
import { portVerdict, type Verdict } from "./netTools";

export default function PortCheck({ deviceId }: { deviceId: string }) {
  const [target, setTarget] = useState("");
  const [port, setPort] = useState("443");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [verdict, setVerdict] = useState<Verdict | null>(null);
  const n = Number(port);
  const validPort = Number.isInteger(n) && n >= 1 && n <= 65535;

  async function run() {
    setBusy(true);
    setError("");
    setVerdict(null);
    try {
      const r = await apiJSON<PortCheckResult>(
        `/api/devices/${encodeURIComponent(deviceId)}/port-check`,
        "POST",
        { target: target.trim(), port: n },
        "Could not check the port",
      );
      setVerdict(portVerdict(r, `${target.trim()} port ${n}`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check the port");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <TargetForm
        target={target}
        onTarget={setTarget}
        placeholder="192.168.1.10"
        busy={busy}
        disabled={!validPort}
        label="Check"
        busyWord="Checking"
        onRun={run}
      >
        <TextInput label="Port" inputMode="numeric" value={port} onChange={setPort} />
      </TargetForm>
      {!validPort && <p className="field-help">Enter a port from 1 to 65535.</p>}
      {busy && (
        <Loading
          label={`Connecting from the device to ${target.trim()} port ${n}. Gives up after 8 seconds…`}
        />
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
