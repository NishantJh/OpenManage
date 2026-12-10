import { Lock } from "lucide-react";
import { Button, Checkbox } from "./ui";
import type { DhcpReservationRecord } from "../types";
import { useReservationChange } from "../useReservationChange";

const ackText = "I understand this can move a connected device to a new address when it renews";

// One-click "Reserve this address" for an enrolled device that gets its address by DHCP. The
// server finds the DHCP host, the device's MAC (from the store, so client tracking can be off)
// and its current address; this component only runs the normal reservation protocol on it:
// preview, acknowledgements, Apply (60 second rollback on the DHCP host), result. Used where a
// device needs a fixed address: the tagged-path test, the separate-network plan and the
// Addresses row. Nothing is written until Apply.
export default function ReserveAddress({
  deviceId,
  deviceName,
  onDone,
  onCancel,
}: {
  deviceId: string;
  deviceName?: string;
  onDone?: () => void;
  onCancel?: () => void;
}) {
  const rc = useReservationChange({ duplicateName: true, onApplied: onDone });
  const url = `/api/devices/${deviceId}/reserve-address/preview`;
  const run = (ack: boolean, dup: boolean) =>
    rc.preview(url, { acknowledge_client_impact: ack, acknowledge_duplicate_name: dup });
  const canApply =
    rc.record !== null && (rc.impact.length === 0 || rc.record.client_impact_acknowledged);
  const side = (label: string, v: DhcpReservationRecord["old"]) =>
    v && (
      <div>
        <b>{label}</b>
        <div>
          <code>{v.ip}</code>
          {v.name && <> · {v.name}</>}
        </div>
      </div>
    );
  return (
    <div className="reserve-address">
      {rc.error && <div className="error">{rc.error}</div>}
      {!rc.record && !rc.result && (
        <div className="tools">
          <Button
            variant="primary"
            icon={<Lock size={15} />}
            busy={rc.busy}
            onClick={() => void run(false, false)}
          >
            Reserve this address
          </Button>
          {onCancel && (
            <Button variant="secondary" disabled={rc.busy} onClick={onCancel}>
              Cancel
            </Button>
          )}
        </div>
      )}
      {rc.dupName && (
        <div className="warning" style={{ display: "block", margin: "12px 0" }}>
          <b>Name already used</b>
          <div>{rc.dupName}.</div>
          <Checkbox
            checked={rc.dupAck}
            onChange={(v) => {
              rc.set({ dupAck: v });
              if (v) void run(rc.ack, true);
            }}
            disabled={rc.busy}
            label="Use this name anyway."
          />
        </div>
      )}
      {rc.impact.length > 0 && (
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
              if (v) void run(true, rc.dupAck);
            }}
            disabled={rc.busy || rc.record !== null}
            label={ackText + "."}
          />
        </div>
      )}
      {rc.record && (
        <div className="ipam-diff">
          <p>
            Keep {deviceName ? <b>{deviceName}</b> : "this device"} on the same address every time
            it asks for one. Its address does not change now.
          </p>
          <div className="form-row">
            {side("Now", rc.record.old) ?? (
              <div>
                <b>Now</b>
                <div className="muted">No reservation</div>
              </div>
            )}
            {side("After", rc.record.new)}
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
            <Button variant="secondary" disabled={rc.busy} onClick={() => rc.reset()}>
              Back
            </Button>
          </div>
        </div>
      )}
      {rc.result && (
        <div className={rc.result.status === "applied" ? "notice" : "error"}>
          <b>
            {rc.result.status === "applied"
              ? "Reserved"
              : rc.result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {rc.result.detail}
          {rc.result.status === "applied" && " Run the check again."}
        </div>
      )}
    </div>
  );
}
