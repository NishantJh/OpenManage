import { useState } from "react";
import { Button, Checkbox, Field, Select, TextInput } from "./ui";
import { apiFetch, apiJSON } from "../api";
import type { DhcpReservationRecord, IpamRouter } from "../types";

type Fix = {
  label: string;
  op: "edit" | "remove";
  section: string;
  ip?: string;
  name?: string;
  needs_name?: boolean;
};
type Card = { kind: string; title: string; message: string; ip: string; fixes: Fix[] };
type Check = { cards: Card[]; stale_days: number; stale_ready: boolean };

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

// "Check my DHCP": one problem at a time, in plain words, with a recommended fix filled in.
// Every fix goes through the normal reservation preview, apply and 60 second rollback; nothing
// is applied without pressing Apply, and there is no "fix all". Skip and Later change nothing.
export default function DhcpCheck({
  routers,
  onDone,
}: {
  routers: IpamRouter[];
  onDone: () => void;
}) {
  const [deviceId, setDeviceId] = useState(routers[0]?.device_id ?? ""),
    [days, setDays] = useState("60"),
    [open, setOpen] = useState(false);
  const [queue, setQueue] = useState<Card[]>([]),
    [fixed, setFixed] = useState(0),
    [skipped, setSkipped] = useState(0),
    [staleReady, setStaleReady] = useState(true),
    [finished, setFinished] = useState(false);
  const [fix, setFix] = useState<Fix | null>(null),
    [name, setName] = useState(""),
    [record, setRecord] = useState<DhcpReservationRecord | null>(null),
    [impact, setImpact] = useState<string[]>([]),
    [ack, setAck] = useState(false),
    [dupName, setDupName] = useState(""),
    [dupAck, setDupAck] = useState(false);
  const [result, setResult] = useState<DhcpReservationRecord | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const card = queue[0];
  const reset = () => {
    setFix(null);
    setName("");
    setRecord(null);
    setImpact([]);
    setAck(false);
    setDupName("");
    setDupAck(false);
    setResult(null);
    setError("");
  };
  async function start() {
    setBusy(true);
    reset();
    setFixed(0);
    setSkipped(0);
    setFinished(false);
    const n = Math.max(0, Math.floor(Number(days) || 0));
    try {
      const c = await apiJSON<Check>(
        `/api/devices/${deviceId}/dhcp-check?stale_days=${n}`,
        "GET",
        undefined,
        "Could not check the DHCP settings",
      );
      setQueue(c.cards);
      setStaleReady(c.stale_ready || n === 0);
      setOpen(true);
      setFinished(c.cards.length === 0);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not check the DHCP settings");
    } finally {
      setBusy(false);
    }
  }
  const next = (wasFixed: boolean, wasSkipped: boolean) => {
    if (wasFixed) setFixed((x) => x + 1);
    if (wasSkipped) setSkipped((x) => x + 1);
    const rest = queue.slice(1);
    setQueue(rest);
    reset();
    if (rest.length === 0) setFinished(true);
  };
  const later = () => {
    setQueue([...queue.slice(1), queue[0]]);
    reset();
  };
  async function preview(f: Fix, nm: string, acknowledge: boolean, dup: boolean) {
    setBusy(true);
    setError("");
    setRecord(null);
    setDupName("");
    const body: Record<string, unknown> = {
      op: f.op,
      section: f.section,
      acknowledge_client_impact: acknowledge,
      acknowledge_duplicate_name: dup,
    };
    if (f.op === "edit") {
      body.ip = f.ip;
      body.name = f.needs_name ? nm.trim() : (f.name ?? "");
    }
    try {
      const r = await apiFetch(`/api/devices/${deviceId}/dhcp-reservations/preview`, "POST", body);
      const data = await r.json();
      if (r.status === 409 && data.code === "client_impact_ack_required") {
        setImpact(data.client_impact ?? []);
        setAck(false);
        return;
      }
      if (r.status === 409 && data.code === "duplicate_name_ack_required") {
        setDupName(data.error);
        setDupAck(false);
        return;
      }
      if (!r.ok) throw Error(data.error || "Could not preview the change");
      setRecord(data as DhcpReservationRecord);
      setImpact((data as DhcpReservationRecord).client_impact);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not preview the change");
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
  const choose = (f: Fix) => {
    setFix(f);
    setRecord(null);
    setImpact([]);
    setAck(false);
    setDupName("");
    setDupAck(false);
    setResult(null);
    setError("");
    if (!f.needs_name) void preview(f, "", false, false);
  };
  const canApply = record !== null && (impact.length === 0 || record.client_impact_acknowledged);
  if (!open)
    return (
      <div style={{ margin: "12px 0" }}>
        <div className="ui-controls-row">
          {routers.length > 1 && (
            <Select
              label="Device"
              value={deviceId}
              onChange={setDeviceId}
              options={routers.map((r) => ({ value: r.device_id, label: r.name }))}
            />
          )}
          <Button variant="primary" onClick={() => void start()} disabled={busy || !deviceId}>
            {busy ? "Checking…" : "Check my DHCP"}
          </Button>
          <Field label="Suggest removing devices not seen for" help="Days. 0 means never.">
            <TextInput type="number" min={0} max={730} value={days} onChange={setDays} />
          </Field>
        </div>
        {error && <div className="error">{error}</div>}
      </div>
    );
  return (
    <div className="ipam-reservation" style={{ margin: "12px 0" }}>
      <div className="section-head">
        <div>
          <h2>Check my DHCP</h2>
          <p>
            One problem at a time. Nothing changes until you press Apply, and every change can roll
            back.
          </p>
        </div>
        <Button
          variant="secondary"
          onClick={() => {
            setOpen(false);
            reset();
          }}
          disabled={busy}
        >
          Close
        </Button>
      </div>
      {finished ? (
        <div className="notice">
          <b>{fixed + skipped === 0 ? "Looks tidy." : "All done."}</b> {fixed} fixed, {skipped}{" "}
          skipped.
          {!staleReady &&
            " Old-device checks need more history: OpenManage has not been watching long enough yet."}
        </div>
      ) : (
        card && (
          <div>
            <p className="muted">{queue.length} left</p>
            <h3>{card.title}</h3>
            <p>{card.message}</p>
            {!fix && !result && (
              <div className="tools">
                {card.fixes.map((f, i) => (
                  <Button
                    key={f.section + f.label}
                    variant={i === 0 ? "primary" : "secondary"}
                    disabled={busy}
                    onClick={() => choose(f)}
                  >
                    {f.label}
                    {i === 0 && card.fixes.length > 1 ? " (recommended)" : ""}
                  </Button>
                ))}
                <Button variant="secondary" disabled={busy} onClick={() => next(false, true)}>
                  Skip
                </Button>
                <Button variant="secondary" disabled={busy || queue.length < 2} onClick={later}>
                  Later
                </Button>
              </div>
            )}
            {fix?.needs_name && !record && !result && (
              <div className="ui-controls-row">
                <Field label="Name">
                  <TextInput placeholder="e.g. living-room-tv" value={name} onChange={setName} />
                </Field>
                <Button
                  variant="primary"
                  disabled={busy || !name.trim()}
                  onClick={() => void preview(fix, name, false, false)}
                >
                  Preview
                </Button>
              </div>
            )}
            {dupName && fix && (
              <div className="warning" style={{ display: "block", margin: "12px 0" }}>
                <b>Name already used</b>
                <div>{dupName}.</div>
                <Checkbox
                  checked={dupAck}
                  onChange={(v) => {
                    setDupAck(v);
                    if (v) void preview(fix, name, ack, true);
                  }}
                  disabled={busy}
                  label="Use this name anyway."
                />
              </div>
            )}
            {impact.length > 0 && fix && (
              <div className="warning" style={{ display: "block", margin: "12px 0" }}>
                <b>This can move a connected device</b>
                <ul>
                  {impact.map((r) => (
                    <li key={r}>{r}</li>
                  ))}
                </ul>
                <Checkbox
                  checked={ack || (record?.client_impact_acknowledged ?? false)}
                  onChange={(v) => {
                    setAck(v);
                    if (v) void preview(fix, name, true, dupAck);
                  }}
                  disabled={busy || record !== null}
                  label={ackText + "."}
                />
              </div>
            )}
            {record && (
              <div className="ipam-diff">
                <div className="form-row">
                  <Side label="Now" v={record.old} />
                  <Side label="After" v={record.new} />
                </div>
                {record.warnings.map((w) => (
                  <div className="warning" key={w} style={{ margin: "8px 0" }}>
                    {w}
                  </div>
                ))}
                <div className="tools" style={{ marginTop: 12 }}>
                  <Button
                    variant="primary"
                    onClick={() => void apply()}
                    disabled={busy || !canApply}
                  >
                    {busy ? "Applying…" : "Apply"}
                  </Button>
                  <Button variant="secondary" disabled={busy} onClick={reset}>
                    Back
                  </Button>
                </div>
              </div>
            )}
            {result && (
              <div>
                <div className={result.status === "applied" ? "notice" : "error"}>
                  <b>
                    {result.status === "applied"
                      ? "Applied"
                      : result.status === "rolled_back"
                        ? "Rolled back"
                        : "Failed"}
                    .
                  </b>{" "}
                  {result.detail}
                </div>
                <div className="tools" style={{ marginTop: 8 }}>
                  <Button
                    variant="primary"
                    onClick={() => next(result.status === "applied", result.status !== "applied")}
                  >
                    Next
                  </Button>
                </div>
              </div>
            )}
          </div>
        )
      )}
    </div>
  );
}
