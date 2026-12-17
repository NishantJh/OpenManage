import { useState } from "react";
import { Button, Checkbox, Field, TextInput } from "./ui";
import type { DhcpReservationRecord, IpamHolder } from "../types";
import { useReservationChange } from "../useReservationChange";

export type Fix = {
  label: string;
  op: "edit" | "remove";
  section: string;
  target_ip?: string;
  target_mac?: string;
  target_name?: string;
  ip?: string;
  name?: string;
  needs_name?: boolean;
};
export type DhcpCard = {
  kind: string;
  title: string;
  message: string;
  ip: string;
  holders?: IpamHolder[];
  fixes: Fix[];
};

const ackText = "I understand this can move a connected device to a new address when it renews";

function Side({ label, v }: { label: string; v: DhcpReservationRecord["old"] }) {
  if (!v) return null;
  return (
    <div>
      <b>{label}</b>
      <div>
        <code>{v.ip}</code>
        {v.name && <> · {v.name}</>}
      </div>
    </div>
  );
}

// One "Check my DHCP" problem, in plain words, with a recommended fix filled in. Every fix goes
// through the normal reservation preview, apply and 60 second rollback; nothing is applied
// without pressing Apply, and there is no "fix all". Skip changes nothing. The single
// "Check my addresses" queue (IpamCheckQueue) shows one of these at a time.
export default function DhcpCheckCard({
  card,
  deviceId,
  canLater,
  onNext,
  onLater,
  onApplied,
}: {
  card: DhcpCard;
  deviceId: string;
  canLater: boolean;
  onNext: (fixed: boolean, reason: "skip" | "next") => void;
  onLater: () => void;
  onApplied: () => void;
}) {
  const [fix, setFix] = useState<Fix | null>(null),
    [name, setName] = useState("");
  const rc = useReservationChange({ duplicateName: true, onApplied });
  const reset = () => {
    setFix(null);
    setName("");
    rc.set({
      record: null,
      impact: [],
      ack: false,
      dupName: "",
      dupAck: false,
      result: null,
      error: "",
    });
  };
  async function preview(f: Fix, nm: string, acknowledge: boolean, dup: boolean) {
    const body: Record<string, unknown> = {
      op: f.op,
      ...(f.section
        ? { section: f.section }
        : { target_ip: f.target_ip, target_mac: f.target_mac, target_name: f.target_name }),
      acknowledge_client_impact: acknowledge,
      acknowledge_duplicate_name: dup,
    };
    if (f.op === "edit") {
      body.ip = f.ip;
      body.name = f.needs_name ? nm.trim() : (f.name ?? "");
    }
    await rc.preview(`/api/devices/${deviceId}/dhcp-reservations/preview`, body);
  }
  const choose = (f: Fix) => {
    setFix(f);
    rc.set({
      record: null,
      impact: [],
      ack: false,
      dupName: "",
      dupAck: false,
      result: null,
      error: "",
    });
    if (!f.needs_name) void preview(f, "", false, false);
  };
  const canApply =
    rc.record !== null && (rc.impact.length === 0 || rc.record.client_impact_acknowledged);
  return (
    <div>
      <h3>{card.title}</h3>
      <p>{card.message}</p>
      {rc.error && !fix && <div className="error">{rc.error}</div>}
      {!fix && !rc.result && (
        <div className="tools">
          {card.fixes.map((f, i) => (
            <Button
              key={f.section + f.label}
              variant={i === 0 ? "primary" : "secondary"}
              disabled={rc.busy}
              onClick={() => choose(f)}
            >
              {f.label}
              {i === 0 && card.fixes.length > 1 ? " (recommended)" : ""}
            </Button>
          ))}
          <Button variant="secondary" disabled={rc.busy} onClick={() => onNext(false, "skip")}>
            Skip
          </Button>
          <Button variant="secondary" disabled={rc.busy || !canLater} onClick={onLater}>
            Later
          </Button>
        </div>
      )}
      {fix?.needs_name && !rc.record && !rc.result && (
        <div className="ui-controls-row">
          <Field label="Name">
            <TextInput placeholder="e.g. living-room-tv" value={name} onChange={setName} />
          </Field>
          <Button
            variant="primary"
            disabled={rc.busy || !name.trim()}
            onClick={() => void preview(fix, name, false, false)}
          >
            Preview
          </Button>
        </div>
      )}
      {rc.dupName && fix && (
        <div className="warning" style={{ display: "block", margin: "12px 0" }}>
          <b>Name already used</b>
          <div>{rc.dupName}.</div>
          <Checkbox
            checked={rc.dupAck}
            onChange={(v) => {
              rc.set({ dupAck: v });
              if (v) void preview(fix, name, rc.ack, true);
            }}
            disabled={rc.busy}
            label="Use this name anyway."
          />
        </div>
      )}
      {rc.impact.length > 0 && fix && (
        <div className="warning" style={{ display: "block", margin: "12px 0" }}>
          <b>This can move a connected device</b>
          <ul>
            {rc.impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox
            checked={rc.ack || (rc.record?.client_impact_acknowledged ?? false)}
            onChange={(v) => {
              rc.set({ ack: v });
              if (v) void preview(fix, name, true, rc.dupAck);
            }}
            disabled={rc.busy || rc.record !== null}
            label={ackText + "."}
          />
        </div>
      )}
      {rc.record && (
        <div className="ipam-diff">
          <div className="form-row">
            <Side label="Now" v={rc.record.old} />
            <Side label="After" v={rc.record.new} />
          </div>
          {rc.record.warnings.map((w) => (
            <div className="warning" key={w} style={{ margin: "8px 0" }}>
              {w}
            </div>
          ))}
          <div className="tools" style={{ marginTop: 12 }}>
            <Button
              variant="primary"
              onClick={() => void rc.apply()}
              disabled={rc.busy || !canApply}
            >
              {rc.busy ? "Applying…" : "Apply"}
            </Button>
            <Button variant="secondary" disabled={rc.busy} onClick={reset}>
              Back
            </Button>
          </div>
        </div>
      )}
      {rc.result && (
        <div>
          <div className={rc.result.status === "applied" ? "notice" : "error"}>
            <b>
              {rc.result.status === "applied"
                ? "Applied"
                : rc.result.status === "rolled_back"
                  ? "Rolled back"
                  : "Failed"}
              .
            </b>{" "}
            {rc.result.detail}
          </div>
          <div className="tools" style={{ marginTop: 8 }}>
            <Button
              variant="primary"
              onClick={() => onNext(rc.result!.status === "applied", "next")}
            >
              Next
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
