import { macText } from "./ipamMac";
import { shortTime } from "./ui";
import DeviceName, { marksFor } from "./DeviceName";
import { useCallback, useEffect, useRef, useState } from "react";
import { Undo2 } from "lucide-react";
import { apiFetch } from "../api";
import type { DhcpReservationRecord, IpamAddress, IpamRouter } from "../types";
import { Button, Callout, Checkbox, DataTable } from "./ui";
import { useReservationChange } from "../useReservationChange";

const opText: Record<string, string> = {
  add: "Added",
  edit: "Edited",
  remove: "Removed",
  pool: "Pool changed",
};
const ackText = "I understand this can move a connected device to a new address when it renews";

type PoolValues = { start: number; limit: number };
const poolText = (v: PoolValues) =>
  `addresses ${v.start} to ${v.start + v.limit - 1} (${v.limit} addresses)`;

function PoolSide({ label, v }: { label: string; v: PoolValues }) {
  return (
    <div>
      <b>{label}</b>
      <div>{poolText(v)}</div>
    </div>
  );
}

function Side({ label, v }: { label: string; v: DhcpReservationRecord["old"] }) {
  if (!v) return null;
  return (
    <div>
      <b>{label}</b>
      <div>
        <code>{v.ip}</code>
        {v.name && <> · {v.name}</>}
      </div>
      <div className="muted">{macText(v.macs, v.mac_hints)}</div>
    </div>
  );
}

// Recent applied reservation changes with an Undo button. Undo is a normal reservation
// preview that puts the old values back, applied through the same apply endpoint
// (60 second rollback, read-back). Administrators only (the parent decides).
export default function IpamReservationHistory({
  routers,
  addresses = [],
  reloadKey,
  onDone,
}: {
  routers: IpamRouter[];
  addresses?: IpamAddress[];
  reloadKey?: unknown;
  onDone: () => void;
}) {
  const [items, setItems] = useState<DhcpReservationRecord[]>([]),
    [target, setTarget] = useState<DhcpReservationRecord | null>(null);
  const diffRef = useRef<HTMLDivElement>(null);
  // The same protocol as the other reservation flows; undo is just another preview.
  const rc = useReservationChange({
    previewFallback: "Could not preview the undo",
    applyFallback: "Could not apply the undo",
    onApplied: () => {
      rc.set({ impact: [] });
      setTarget(null);
      onDone();
      void load();
    },
  });
  const load = useCallback(async () => {
    const all: DhcpReservationRecord[] = [];
    for (const r of routers) {
      try {
        const res = await apiFetch(`/api/devices/${r.device_id}/dhcp-reservation-changes`, "GET");
        if (res.ok) all.push(...((await res.json()) as DhcpReservationRecord[]));
      } catch {
        /* history never blocks the page */
      }
    }
    setItems(
      all
        .filter((c) => c.status === "applied" && (c.op !== "pool" || c.can_undo || c.undo_of))
        .sort((a, b) => String(b.finished_at).localeCompare(String(a.finished_at)))
        .slice(0, 10),
    );
  }, [routers]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  // One Undo click shows the preview; bring the diff into view so the one confirm is obvious.
  useEffect(() => {
    if (rc.record) diffRef.current?.scrollIntoView?.({ behavior: "smooth", block: "nearest" });
  }, [rc.record]);
  async function preview(c: DhcpReservationRecord, acknowledge: boolean) {
    rc.set({ result: null });
    setTarget(c);
    await rc.preview(`/api/devices/${c.device_id}/dhcp-reservation-changes/${c.id}/undo`, {
      acknowledge_client_impact: acknowledge,
    });
  }
  const cancel = () => {
    setTarget(null);
    rc.set({ record: null, impact: [], ack: false, error: "" });
  };
  if (items.length === 0 && !rc.result) return null;
  const name = (id: string) => routers.find((r) => r.device_id === id)?.name ?? "router";
  return (
    <div className="ipam-reservation-history">
      <div className="section-head ipam-gap-6">
        <div>
          <h2>Recent reservation changes</h2>
          <p>Undo puts the old values back. You see what changes before anything is applied.</p>
        </div>
      </div>
      <DataTable<DhcpReservationRecord>
        rowKey={(c) => c.id}
        rows={items}
        columns={[
          {
            key: "change",
            label: "Change",
            render: (c) => (
              <>
                {opText[c.op] ?? c.op}{" "}
                <code>{c.pool ? (c.pool.cidr ?? "") : (c.new ?? c.old)?.ip}</code>
                {c.undo_of && <small className="muted"> (undo)</small>}
              </>
            ),
          },
          {
            key: "device",
            label: "Device",
            render: (c) => (
              <>
                {c.pool ? (
                  <span className="muted">DHCP pool: {poolText(c.pool.new)}</span>
                ) : (
                  <>
                    <DeviceName
                      {...marksFor(
                        addresses,
                        (c.new ?? c.old)?.ip,
                        (c.new ?? c.old)?.mac_hints?.[0],
                      )}
                      extra={
                        <div className="muted">
                          {macText((c.new ?? c.old)?.macs, (c.new ?? c.old)?.mac_hints)}
                        </div>
                      }
                    >
                      {(c.new ?? c.old)?.name || <span className="muted">No name</span>}
                    </DeviceName>
                  </>
                )}
                <small className="muted">on {name(c.device_id)}</small>
              </>
            ),
          },
          {
            key: "when",
            label: "When",
            className: "last-seen",
            render: (c) => shortTime(c.finished_at ?? c.created_at),
          },
          {
            key: "actions",
            label: "",
            render: (c) =>
              c.can_undo ? (
                <Button
                  variant="secondary"
                  icon={<Undo2 size={14} />}
                  disabled={rc.busy || target !== null}
                  onClick={() => preview(c, false)}
                  title="Put the old values back. Preview first."
                >
                  Undo
                </Button>
              ) : null,
          },
        ]}
      />
      {rc.error && <Callout tone="error">{rc.error}</Callout>}
      {target && rc.impact.length > 0 && !rc.record && (
        <Callout tone="warn" className="ipam-gap-3" title="This can move a connected device">
          <ul>
            {rc.impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox
            checked={rc.ack}
            onChange={(v) => {
              rc.set({ ack: v });
              if (v) void preview(target, true);
            }}
            disabled={rc.busy}
            label={ackText + "."}
          />
        </Callout>
      )}
      {rc.record && (
        <div className="ipam-diff" ref={diffRef}>
          <Callout tone="info" title="Preview ready">
            One confirm restores the old values. Nothing is written until you press Confirm undo.
          </Callout>
          <div className="form-row">
            {rc.record.pool ? (
              <>
                <PoolSide label="Now" v={rc.record.pool.old} />
                <PoolSide label="After undo" v={rc.record.pool.new} />
              </>
            ) : (
              <>
                <Side label="Now" v={rc.record.old} />
                <Side label="After undo" v={rc.record.new} />
              </>
            )}
          </div>
          {rc.record.warnings.map((w) => (
            <Callout tone="warn" className="ipam-gap-2" key={w}>
              {w}
            </Callout>
          ))}
          {rc.record.client_impact.length > 0 && (
            <Callout tone="warn" className="ipam-gap-2">
              {rc.record.client_impact.join(" ")}
            </Callout>
          )}
          <div className="tools ipam-gap-3">
            <Button busy={rc.busy} variant="primary" onClick={() => rc.apply()} disabled={rc.busy}>
              {rc.busy ? "Applying…" : "Confirm undo"}
            </Button>
            <Button variant="secondary" onClick={cancel} disabled={rc.busy}>
              Cancel
            </Button>
            <span className="muted">
              Preview expires {shortTime(rc.record.expires_at)}. Applying arms a 60 second rollback.
            </span>
          </div>
        </div>
      )}
      {target && !rc.record && rc.impact.length === 0 && rc.error && (
        <Button variant="secondary" onClick={cancel}>
          Close
        </Button>
      )}
      {rc.result && (
        <Callout tone={rc.result.status === "applied" ? "ok" : "error"}>
          <b>
            {rc.result.status === "applied"
              ? "Undone"
              : rc.result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {rc.result.detail}
        </Callout>
      )}
    </div>
  );
}
