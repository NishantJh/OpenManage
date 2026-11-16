import { AlertTriangle, Info } from "lucide-react";
import { navigate } from "../../nav";
import { resolvePath } from "../../attentionTarget";
import type { ClientDiagnosis, DiagVerdict } from "../../types";
import {
  Button,
  Callout,
  DataTable,
  Disclosure,
  Modal,
  Skeleton,
  StatusPill,
  fullTime,
} from "../ui";
import { useDiagnosis } from "./useDiagnosis";

const verdictTone: Record<string, "warn" | "info"> = { warning: "warn", note: "info" };
const verdictLabel: Record<string, string> = { warning: "Warning", note: "Note" };

function VerdictRow({ verdict }: { verdict: DiagVerdict }) {
  return (
    <li className="ui-stack">
      <div className="ui-cluster">
        <StatusPill tone={verdictTone[verdict.severity] ?? "info"}>
          {verdictLabel[verdict.severity] ?? "Note"}
        </StatusPill>
        <span>{verdict.text}</span>
      </div>
      {verdict.evidence.figures && verdict.evidence.figures.length > 0 && (
        <Disclosure title="Evidence" count={verdict.evidence.figures.length}>
          <ul className="ui-stack">
            {verdict.evidence.figures.map((f, i) => (
              <li key={i}>
                {f.label}:{" "}
                <b>
                  {f.value}
                  {f.unit ? " " + f.unit : ""}
                </b>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </li>
  );
}

export default function WhyDrawer({
  clientId,
  label,
  onClose,
}: {
  clientId: string;
  label: string;
  onClose: () => void;
}) {
  const { state, reload } = useDiagnosis(clientId, true);
  return (
    <Modal
      title={label || "Device"}
      subtitle="Why is this device slow or dropping?"
      onClose={onClose}
    >
      {state.phase === "loading" && <Skeleton rows={4} label="Diagnosing this device" />}
      {state.phase === "error" && (
        <Callout tone="warn" icon={<AlertTriangle size={15} />}>
          <span>{state.message}</span>
          <div className="ui-inline-actions">
            <Button size="sm" onClick={() => void reload()}>
              Retry
            </Button>
          </div>
        </Callout>
      )}
      {state.phase === "ready" && <DiagnosisBody d={state.data} onClose={onClose} />}
    </Modal>
  );
}

function DiagnosisBody({ d, onClose }: { d: ClientDiagnosis; onClose: () => void }) {
  const next = d.next;
  const facts = [
    {
      ap: d.device_name || "Unknown",
      room: d.room_name || "Unknown",
      signal: d.signal_dbm === undefined ? "Unknown" : `${d.signal_dbm} dBm`,
      connected: d.connected_since ? fullTime(d.connected_since) : "Unknown",
      roams: `${d.roams_24h} in 24 h · ${d.roams_7d} in 7 d`,
      drops: `${d.disconnects_24h}`,
      pingpong: `${d.ping_pong_24h}`,
      lease: d.lease_known ? "Yes" : "No",
    },
  ];
  return (
    <div className="ui-stack">
      {next ? (
        <Callout tone="info" icon={<Info size={15} />} title="Recommended next step">
          <span>{next.text}</span>
          <div className="ui-inline-actions">
            <Button
              variant="primary"
              onClick={() => {
                onClose();
                navigate(resolvePath(next.action?.path ?? "/wifi"));
              }}
            >
              {next.action?.label ?? "Open Wi-Fi advice"}
            </Button>
          </div>
        </Callout>
      ) : (
        <Callout tone="info" icon={<Info size={15} />}>
          No problem found in the last 24 hours.
        </Callout>
      )}
      <DataTable
        rows={facts}
        rowKey={() => "facts"}
        columns={[
          { key: "ap", label: "Access point", render: (r) => r.ap },
          { key: "room", label: "Room", render: (r) => r.room },
          { key: "signal", label: "Signal", className: "num", render: (r) => r.signal },
          { key: "connected", label: "Connected since", render: (r) => r.connected },
          { key: "roams", label: "Roams", render: (r) => r.roams },
          { key: "drops", label: "Drops (24 h)", className: "num", render: (r) => r.drops },
          {
            key: "pingpong",
            label: "Ping-pong (24 h)",
            className: "num",
            render: (r) => r.pingpong,
          },
          { key: "lease", label: "Lease in latest poll", render: (r) => r.lease },
        ]}
      />
      <div>
        <h3>Verdicts</h3>
        <ul className="ui-stack">
          {d.verdicts.map((v) => (
            <VerdictRow key={v.code} verdict={v} />
          ))}
        </ul>
      </div>
      <small className="muted">
        Based on stored client state, hourly signal summaries and association events. Nothing on the
        device is read or changed.
      </small>
    </div>
  );
}
