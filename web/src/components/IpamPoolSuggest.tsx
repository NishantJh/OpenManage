import { useState } from "react";
import type { PoolSuggestion } from "../types";
import { Button, Callout, Checkbox } from "./ui";
import { useReservationChange } from "../useReservationChange";

const last = (ip: string) => ip.split(".").pop() ?? ip;

// One plain question per router network: "Use .100 to .119?". Details sit under "Why?".
// Yes only previews; the person still presses Apply (60 second rollback on the router).
export function PoolCard({
  s,
  isAdmin,
  onDone,
  onNext,
}: {
  s: PoolSuggestion;
  isAdmin: boolean;
  onDone: () => void;
  // Set inside the "Check my addresses" queue: "No thanks" and Next move to the next item.
  onNext?: (fixed: boolean, reason: "skip" | "next") => void;
}) {
  const [why, setWhy] = useState(false),
    [hidden, setHidden] = useState(false);
  const rc = useReservationChange({
    previewFallback: "Could not check the change",
    onApplied: onDone,
  });
  const sg = s.suggested;
  async function preview(acknowledge: boolean) {
    if (!sg) return;
    await rc.preview(`/api/devices/${s.device_id}/dhcp-reservations/preview`, {
      op: "pool",
      interface: s.interface,
      pool_start: s.start_offset,
      pool_limit: s.limit,
      acknowledge_client_impact: acknowledge,
    });
  }
  if (hidden) return null;
  const where = (
    <>
      {" "}
      on <b>{s.device_name}</b> ({s.cidr})
    </>
  );
  if (s.status === "ok")
    return <Callout tone="info">Your DHCP pool{where} looks fine. No change needed.</Callout>;
  if (s.status === "none" || !sg)
    return (
      <Callout tone="info">
        DHCP pool{where}: {s.reason || "no suggestion."}
      </Callout>
    );
  const needsAck = rc.impact.length > 0;
  return (
    <Callout tone="info" className="ipam-pool-card">
      <div>
        <b>
          Use .{last(sg.start)} to .{last(sg.end)} for new devices?
        </b>
        {where}. Now it is .{last(s.current.start)} to .{last(s.current.end)}.
      </div>
      {s.conflicts.length > 0 && (
        <ul>
          {s.conflicts.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
      )}
      {why && (
        <div className="muted ipam-gap-1">
          <ul>
            {s.why.map((w) => (
              <li key={w}>{w}</li>
            ))}
            <li>{s.fixed} fixed address(es) are kept out of the pool.</li>
            {s.impact.length > 0 && (
              <li>
                {s.impact.length} device(s) hold addresses outside this range and keep them until
                they renew.
              </li>
            )}
          </ul>
          <div>
            Full range: <code>{sg.start}</code> to <code>{sg.end}</code> ({sg.size} addresses).
          </div>
        </div>
      )}
      {rc.error && <Callout tone="error">{rc.error}</Callout>}
      {needsAck && (
        <Callout tone="warn" className="ipam-gap-2" title="This can move a connected device">
          <ul>
            {rc.impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox
            checked={rc.ack || (rc.record?.client_impact_acknowledged ?? false)}
            onChange={(v) => {
              rc.set({ ack: v });
              if (v) void preview(true);
            }}
            disabled={rc.busy || rc.record !== null}
            label="I understand a connected device may get a new address when it renews."
          />
        </Callout>
      )}
      {rc.record && (
        <div className="ipam-gap-2">
          {rc.record.warnings.map((w) => (
            <Callout tone="warn" key={w}>
              {w}
            </Callout>
          ))}
          <div className="muted">
            Checked. If the router breaks, it goes back by itself after 60 seconds.
          </div>
        </div>
      )}
      {rc.result && (
        <Callout tone={rc.result.status === "applied" ? "ok" : "error"}>
          <b>
            {rc.result.status === "applied"
              ? "Done"
              : rc.result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {rc.result.detail}
        </Callout>
      )}
      {rc.result && onNext && (
        <div className="tools">
          <Button variant="primary" onClick={() => onNext(rc.result!.status === "applied", "next")}>
            Next
          </Button>
        </div>
      )}
      {!rc.result && (
        <div className="tools">
          {isAdmin && !rc.record && !needsAck && (
            <Button
              busy={rc.busy}
              variant="primary"
              onClick={() => preview(false)}
              disabled={rc.busy}
            >
              {rc.busy ? "Checking…" : "Yes, use it"}
            </Button>
          )}
          {isAdmin && rc.record && (
            <Button
              busy={rc.busy}
              variant="primary"
              onClick={() => rc.apply()}
              disabled={rc.busy || (needsAck && !rc.record.client_impact_acknowledged)}
            >
              {rc.busy ? "Applying…" : "Apply"}
            </Button>
          )}
          <Button
            variant="ghost"
            onClick={() => (onNext ? onNext(false, "skip") : setHidden(true))}
            disabled={rc.busy}
          >
            No thanks
          </Button>
          <Button variant="ghost" onClick={() => setWhy(!why)}>
            {why ? "Hide why" : "Why?"}
          </Button>
        </div>
      )}
    </Callout>
  );
}
