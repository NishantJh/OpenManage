import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import type { DhcpReservationRecord, PoolSuggestion } from "../types";
import { Button, Callout, Checkbox } from "./ui";

const last = (ip: string) => ip.split(".").pop() ?? ip;

// One plain question per router network: "Use .100 to .119?". Details sit under "Why?".
// Yes only previews; the person still presses Apply (60 second rollback on the router).
function Card({ s, isAdmin, onDone }: { s: PoolSuggestion; isAdmin: boolean; onDone: () => void }) {
  const [why, setWhy] = useState(false),
    [hidden, setHidden] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [impact, setImpact] = useState<string[]>([]),
    [ack, setAck] = useState(false),
    [record, setRecord] = useState<DhcpReservationRecord | null>(null),
    [result, setResult] = useState<DhcpReservationRecord | null>(null);
  const sg = s.suggested;
  async function preview(acknowledge: boolean) {
    if (!sg) return;
    setBusy(true);
    setError("");
    setRecord(null);
    try {
      const r = await apiFetch(`/api/devices/${s.device_id}/dhcp-reservations/preview`, "POST", {
        op: "pool",
        interface: s.interface,
        pool_start: s.start_offset,
        pool_limit: s.limit,
        acknowledge_client_impact: acknowledge,
      });
      const data = await r.json();
      if (r.status === 409 && data.code === "client_impact_ack_required") {
        setImpact(data.client_impact ?? []);
        setAck(false);
        return;
      }
      if (!r.ok) throw Error(data.error || "Could not check the change");
      setRecord(data as DhcpReservationRecord);
      setImpact((data as DhcpReservationRecord).client_impact);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check the change");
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
      if (!r.ok) throw Error(data.error || "Could not apply the change");
      setResult(data as DhcpReservationRecord);
      setRecord(null);
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not apply the change");
    } finally {
      setBusy(false);
    }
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
  const needsAck = impact.length > 0;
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
      {error && <Callout tone="error">{error}</Callout>}
      {needsAck && (
        <Callout tone="warn" className="ipam-gap-2" title="This can move a connected device">
          <ul>
            {impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox
            checked={ack || (record?.client_impact_acknowledged ?? false)}
            onChange={(v) => {
              setAck(v);
              if (v) void preview(true);
            }}
            disabled={busy || record !== null}
            label="I understand a connected device may get a new address when it renews."
          />
        </Callout>
      )}
      {record && (
        <div className="ipam-gap-2">
          {record.warnings.map((w) => (
            <Callout tone="warn" key={w}>
              {w}
            </Callout>
          ))}
          <div className="muted">
            Checked. If the router breaks, it goes back by itself after 60 seconds.
          </div>
        </div>
      )}
      {result && (
        <Callout tone={result.status === "applied" ? "ok" : "error"}>
          <b>
            {result.status === "applied"
              ? "Done"
              : result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {result.detail}
        </Callout>
      )}
      {!result && (
        <div className="tools">
          {isAdmin && !record && !needsAck && (
            <Button variant="primary" onClick={() => void preview(false)} disabled={busy}>
              {busy ? "Checking…" : "Yes, use it"}
            </Button>
          )}
          {isAdmin && record && (
            <Button
              variant="primary"
              onClick={() => void apply()}
              disabled={busy || (needsAck && !record.client_impact_acknowledged)}
            >
              {busy ? "Applying…" : "Apply"}
            </Button>
          )}
          <Button variant="ghost" onClick={() => setHidden(true)} disabled={busy}>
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

export default function IpamPoolSuggest({
  isAdmin,
  reloadKey,
  onDone,
}: {
  isAdmin: boolean;
  reloadKey: unknown;
  onDone: () => void;
}) {
  const [items, setItems] = useState<PoolSuggestion[]>([]);
  useEffect(() => {
    apiJSON<{ suggestions: PoolSuggestion[] }>(
      "/api/ipam/pool-suggestions",
      "GET",
      undefined,
      "Could not check the DHCP pool",
    )
      .then((d) => setItems(d.suggestions))
      .catch(() => setItems([]));
  }, [reloadKey]);
  if (items.length === 0) return null;
  return (
    <div>
      <div className="section-head ipam-gap-6">
        <div>
          <h2>DHCP pool</h2>
          <p>
            The range your router hands out to new devices. Suggestion only, nothing changes until
            you press Apply.
          </p>
        </div>
      </div>
      {items.map((s) => (
        <Card key={s.device_id + s.interface} s={s} isAdmin={isAdmin} onDone={onDone} />
      ))}
    </div>
  );
}
