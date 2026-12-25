import { useState } from "react";
import { HelpCircle, Play, RefreshCw } from "lucide-react";
import { Button, Callout, Card, Segmented, Select, Skeleton } from "../ui";
import { useRunbooks } from "./useRunbooks";
import RunbookResult from "./RunbookResult";

const symptoms = [
  { value: "internet_down", label: "No internet" },
  { value: "wifi_drops", label: "Wi-Fi drops" },
  { value: "device_missing", label: "Device offline" },
] as const;

type Symptom = (typeof symptoms)[number]["value"];

// "Something's wrong?" walks an administrator from a symptom to a plain verdict. Every check
// is read-only; this card only starts it and shows the steps.
export default function RunbooksCard() {
  const { catalog, flow, load, start, reset } = useRunbooks(true);
  const [symptom, setSymptom] = useState<Symptom>("internet_down");
  const [deviceID, setDeviceID] = useState("");
  const idle = !(flow.phase === "running" || flow.phase === "done");
  const runbook =
    catalog.phase === "ready" ? catalog.data.runbooks.find((r) => r.id === symptom) : undefined;
  const devices = catalog.phase === "ready" ? catalog.data.devices : [];
  const needsDevice = runbook?.needs_device ?? symptom === "device_missing";

  function pick(next: Symptom) {
    setSymptom(next);
    setDeviceID("");
  }

  return (
    <Card
      icon={<HelpCircle size={16} />}
      tone="orange"
      title="Something's wrong?"
      subtitle="Pick what you notice. OpenManage checks what it can and tells you what to do next."
    >
      {catalog.phase === "loading" && <Skeleton rows={2} label="Loading checks" />}
      {catalog.phase === "error" && (
        <Callout tone="error">
          {catalog.message}
          <div className="tools">
            <Button
              variant="secondary"
              size="sm"
              icon={<RefreshCw size={14} />}
              onClick={() => load()}
            >
              Retry
            </Button>
          </div>
        </Callout>
      )}

      {catalog.phase === "ready" && idle && (
        <>
          <Segmented
            label="What is wrong?"
            value={symptom}
            onChange={pick}
            options={symptoms.map((s) => ({ value: s.value, label: s.label }))}
          />
          {runbook && <p>{runbook.description}</p>}
          {needsDevice && (
            <Select
              label="Which device?"
              value={deviceID}
              onChange={setDeviceID}
              options={[
                { value: "", label: "Choose a device" },
                ...devices.map((d) => ({
                  value: d.id,
                  label: d.name + (d.role === "router" ? " (router)" : ""),
                })),
              ]}
            />
          )}
          {flow.phase === "error" && <Callout tone="error">{flow.message}</Callout>}
          <div className="tools">
            <Button
              busy={flow.phase === "starting"}
              variant="primary"
              icon={<Play size={14} />}
              disabled={flow.phase === "starting" || (needsDevice && !deviceID)}
              onClick={() => start(symptom, needsDevice ? deviceID : undefined)}
            >
              {flow.phase === "starting"
                ? "Starting…"
                : flow.phase === "error"
                  ? "Try again"
                  : "Run the check"}
            </Button>
          </div>
        </>
      )}

      {catalog.phase === "ready" && (flow.phase === "running" || flow.phase === "done") && (
        <>
          <RunbookResult run={flow.run} />
          <div className="tools">
            <Button variant="secondary" onClick={reset} disabled={flow.phase === "running"}>
              Check something else
            </Button>
          </div>
        </>
      )}
    </Card>
  );
}
