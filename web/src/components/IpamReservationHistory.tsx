import { shortTime } from "./ui";
import { useCallback, useEffect, useState } from "react";
import { Undo2 } from "lucide-react";
import { apiFetch } from "../api";
import type { DhcpReservationRecord, IpamRouter } from "../types";
import { Button, Callout, Checkbox, DataTable } from "./ui";

const opText: Record<string, string> = {
  add: "Added",
  edit: "Edited",
  remove: "Removed",
  pool: "Pool changed",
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
      <div className="muted">{v.mac_hints.join(", ")}</div>
    </div>
  );
}

// Recent applied reservation changes with an Undo button. Undo is a normal reservation
// preview that puts the old values back, applied through the same apply endpoint
// (60 second rollback, read-back). Administrators only (the parent decides).
export default function IpamReservationHistory({
  routers,
  reloadKey,
  onDone,
}: {
  routers: IpamRouter[];
  reloadKey?: unknown;
  onDone: () => void;
}) {
  const [items, setItems] = useState<DhcpReservationRecord[]>([]),
    [target, setTarget] = useState<DhcpReservationRecord | null>(null),
    [record, setRecord] = useState<DhcpReservationRecord | null>(null),
    [impact, setImpact] = useState<string[]>([]),
    [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState<DhcpReservationRecord | null>(null);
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
        .filter((c) => c.status === "applied" && c.op !== "pool")
        .sort((a, b) => String(b.finished_at).localeCompare(String(a.finished_at)))
        .slice(0, 10),
    );
  }, [routers]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  async function preview(c: DhcpReservationRecord, acknowledge: boolean) {
    setBusy(true);
    setError("");
    setRecord(null);
    setResult(null);
    setTarget(c);
    try {
      const r = await apiFetch(
        `/api/devices/${c.device_id}/dhcp-reservation-changes/${c.id}/undo`,
        "POST",
        { acknowledge_client_impact: acknowledge },
      );
      const data = await r.json();
      if (r.status === 409 && data.code === "client_impact_ack_required") {
        setImpact(data.client_impact ?? []);
        setAck(false);
        return;
      }
      if (!r.ok) throw Error(data.error || "Could not preview the undo");
      setRecord(data as DhcpReservationRecord);
      setImpact((data as DhcpReservationRecord).client_impact);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the undo");
    } finally {
      setBusy(false);
    }
  }
  async function apply() {
    if (!record) return;
    setBusy(true);
    setError("");
    try {
      const r = await apiFetch(`/api/dhcp-reservation-changes/${record.id}/apply`, "POST", {});
      const data = await r.json();
      if (!r.ok) throw Error(data.error || "Could not apply the undo");
      setResult(data as DhcpReservationRecord);
      setRecord(null);
      setTarget(null);
      setImpact([]);
      onDone();
      void load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the undo");
    } finally {
      setBusy(false);
    }
  }
  const cancel = () => {
    setTarget(null);
    setRecord(null);
    setImpact([]);
    setAck(false);
    setError("");
  };
  if (items.length === 0 && !result) return null;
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
                {opText[c.op] ?? c.op} <code>{(c.new ?? c.old)?.ip}</code>
                {c.undo_of && <small className="muted"> (undo)</small>}
              </>
            ),
          },
          {
            key: "device",
            label: "Device",
            render: (c) => (
              <>
                {(c.new ?? c.old)?.name || <span className="muted">No name</span>}
                <div className="muted">{(c.new ?? c.old)?.mac_hints.join(", ")}</div>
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
                  disabled={busy || target !== null}
                  onClick={() => void preview(c, false)}
                  title="Put the old values back. Preview first."
                >
                  Undo
                </Button>
              ) : null,
          },
        ]}
      />
      {error && <Callout tone="error">{error}</Callout>}
      {target && impact.length > 0 && !record && (
        <Callout tone="warn" className="ipam-gap-3" title="This can move a connected device">
          <ul>
            {impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox
            checked={ack}
            onChange={(v) => {
              setAck(v);
              if (v) void preview(target, true);
            }}
            disabled={busy}
            label={ackText + "."}
          />
        </Callout>
      )}
      {record && (
        <div className="ipam-diff">
          <div className="form-row">
            <Side label="Now" v={record.old} />
            <Side label="After undo" v={record.new} />
          </div>
          {record.warnings.map((w) => (
            <Callout tone="warn" className="ipam-gap-2" key={w}>
              {w}
            </Callout>
          ))}
          {record.client_impact.length > 0 && (
            <Callout tone="warn" className="ipam-gap-2">
              {record.client_impact.join(" ")}
            </Callout>
          )}
          <div className="tools ipam-gap-3">
            <Button variant="primary" onClick={() => void apply()} disabled={busy}>
              {busy ? "Applying…" : "Undo now"}
            </Button>
            <Button variant="secondary" onClick={cancel} disabled={busy}>
              Cancel
            </Button>
            <span className="muted">
              Preview expires {shortTime(record.expires_at)}. Applying arms a 60 second rollback.
            </span>
          </div>
        </div>
      )}
      {target && !record && impact.length === 0 && error && (
        <Button variant="secondary" onClick={cancel}>
          Close
        </Button>
      )}
      {result && (
        <Callout tone={result.status === "applied" ? "ok" : "error"}>
          <b>
            {result.status === "applied"
              ? "Undone"
              : result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {result.detail}
        </Callout>
      )}
    </div>
  );
}
