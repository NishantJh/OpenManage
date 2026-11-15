import { shortTime } from "./ui";
import { useState } from "react";
import { Button, Callout, Checkbox, Field, Select, TextInput } from "./ui";
import { apiFetch } from "../api";
import type { DhcpReservationRecord, IpamAddress, IpamRouter } from "../types";

// section or targetIP names an existing reservation. fromIP takes the MAC from the device seen at
// that address (fromPrefixes narrows it; addMacs keeps the reservation's current MACs too).
// needName: the change is a rename, so a name must be typed before Preview.
export type ReservationDraft = {
  op: "add" | "edit" | "remove";
  deviceId: string;
  targetIP?: string;
  section?: string;
  fromIP?: string;
  fromPrefixes?: string[];
  addMacs?: boolean;
  needName?: boolean;
  ip: string;
  name: string;
  macs: string;
};

// The MACs of an address row: full for administrators, else the half-hidden hints.
const macsOf = (a?: IpamAddress) => a?.macs ?? a?.mac_hints ?? (a?.mac_hint ? [a.mac_hint] : []);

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

// Add, edit or remove one DHCP reservation: preview, optional client-impact tickbox, apply.
// Administrators only (the parent does not render it for anyone else). The form shows the full
// MAC of the device being reserved, so it can be recognised and named.
export default function IpamReservations({
  draft,
  routers,
  addresses,
  suggested,
  onChange,
  onClose,
  onDone,
}: {
  draft: ReservationDraft;
  routers: IpamRouter[];
  addresses: IpamAddress[];
  suggested?: string;
  onChange: (d: ReservationDraft) => void;
  onClose: () => void;
  onDone: () => void;
}) {
  const [record, setRecord] = useState<DhcpReservationRecord | null>(null),
    [impact, setImpact] = useState<string[]>([]),
    [ack, setAck] = useState(false),
    [dupName, setDupName] = useState(""),
    [dupAck, setDupAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState<DhcpReservationRecord | null>(null);
  const set = (patch: Partial<ReservationDraft>) => {
    onChange({ ...draft, ...patch });
    setRecord(null);
    setImpact([]);
    setAck(false);
    setDupName("");
    setDupAck(false);
    setError("");
    setResult(null);
  };
  async function preview(acknowledge: boolean, dup = dupAck) {
    setBusy(true);
    setError("");
    setRecord(null);
    setDupName("");
    const macs = draft.macs.split(/[\s,]+/).filter(Boolean);
    const body: Record<string, unknown> = {
      op: draft.op,
      acknowledge_client_impact: acknowledge,
      acknowledge_duplicate_name: dup,
    };
    if (draft.op !== "add") {
      if (draft.section) body.section = draft.section;
      else body.target_ip = draft.targetIP;
    }
    if (draft.op !== "remove") {
      body.ip = draft.ip.trim();
      body.name = draft.name.trim();
      if (macs.length) body.macs = macs;
      else if (draft.fromIP) {
        body.from_ip = draft.fromIP;
        if (draft.fromPrefixes?.length) body.from_ip_prefixes = draft.fromPrefixes;
        if (draft.addMacs) body.add_macs = true;
      }
    }
    try {
      const r = await apiFetch(
        `/api/devices/${draft.deviceId}/dhcp-reservations/preview`,
        "POST",
        body,
      );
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
  const title =
    draft.op === "add"
      ? "Add reservation"
      : draft.op === "edit"
        ? "Edit reservation"
        : "Remove reservation";
  const needsAck = impact.length > 0;
  const rowOf = (ip?: string) => (ip ? addresses.find((a) => a.ip === ip) : undefined);
  const picked = macsOf(rowOf(draft.fromIP)).filter(
    (m) =>
      !draft.fromPrefixes?.length || draft.fromPrefixes.some((p) => m.toLowerCase().startsWith(p)),
  );
  const current = draft.op === "add" ? [] : macsOf(rowOf(draft.targetIP ?? draft.ip));
  const fromDevice = !!draft.fromIP && !draft.macs;
  const shownMacs = [...new Set(draft.addMacs ? [...current, ...picked] : picked)].join(", ");
  const guess = rowOf(draft.fromIP ?? draft.targetIP ?? draft.ip)?.device_guess;
  const typeMac = () => set({ fromIP: undefined, fromPrefixes: undefined, addMacs: undefined });
  const canApply = record !== null && (!needsAck || record.client_impact_acknowledged);
  return (
    <div className="ipam-reservation">
      <div className="section-head">
        <div>
          <h2>{title}</h2>
          <p>
            Reservations are written to the router's DHCP settings with a 60 second rollback.
            Nothing happens until you press Apply.
          </p>
        </div>
        <Button variant="secondary" onClick={onClose} disabled={busy}>
          Close
        </Button>
      </div>
      {draft.op !== "remove" && (
        <div className="ui-controls-row">
          <Select
            label="Router"
            value={draft.deviceId}
            disabled={draft.op !== "add"}
            onChange={(v) => set({ deviceId: v })}
            options={routers.map((r) => ({ value: r.device_id, label: r.name }))}
          />
          <Field label="IP address">
            <TextInput
              placeholder="192.168.1.50"
              value={draft.ip}
              onChange={(v) => set({ ip: v })}
            />
          </Field>
          {suggested && draft.ip !== suggested && (
            <Button size="sm" variant="secondary" onClick={() => set({ ip: suggested })}>
              Use suggested {suggested}
            </Button>
          )}
          <Field
            label={draft.needName ? "New name" : "Name"}
            help={guess ? `Looks like: ${guess}.` : undefined}
          >
            <TextInput
              placeholder={
                draft.needName ? "e.g. kitchen-speaker" : "Optional, e.g. living-room-tv"
              }
              autoFocus={draft.needName}
              maxLength={60}
              value={draft.name}
              onChange={(v) => set({ name: v })}
            />
          </Field>
          {fromDevice ? (
            <Field label={draft.addMacs ? "MAC addresses (current and new)" : "MAC address"}>
              <TextInput
                readOnly
                value={shownMacs || `Taken from the device at ${draft.fromIP}`}
                onChange={() => {}}
              />
            </Field>
          ) : (
            <Field label="MAC address">
              <TextInput
                placeholder={
                  draft.op === "edit"
                    ? current.length === 1
                      ? `Blank keeps ${current[0]}`
                      : "Blank keeps the current MAC"
                    : "e.g. aa:bb:cc:dd:ee:ff"
                }
                value={draft.macs}
                onChange={(v) => set({ macs: v })}
              />
            </Field>
          )}
          {fromDevice && error && (
            <Button size="sm" variant="secondary" onClick={typeMac}>
              Type the MAC instead
            </Button>
          )}
        </div>
      )}
      {draft.op === "remove" && (
        <p>
          Remove the reservation for <code>{draft.ip || draft.targetIP}</code>
          {current.length > 0 && (
            <>
              {" "}
              (<code>{current.join(", ")}</code>)
            </>
          )}
          .
        </p>
      )}
      <div className="tools">
        <Button
          variant="secondary"
          onClick={() => void preview(false)}
          disabled={
            busy ||
            (draft.op !== "remove" && (!draft.ip.trim() || (draft.needName && !draft.name.trim())))
          }
        >
          {busy && !record ? "Checking…" : "Preview"}
        </Button>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {dupName && (
        <Callout tone="warn" className="ipam-gap-3" title="Name already used">
          <div>{dupName}.</div>
          <Checkbox
            checked={dupAck}
            onChange={(v) => {
              setDupAck(v);
              if (v) void preview(ack, true);
            }}
            disabled={busy}
            label="Use this name anyway."
          />
        </Callout>
      )}
      {impact.length > 0 && (
        <Callout tone="warn" className="ipam-gap-3" title="This can move a connected device">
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
            label={ackText + "."}
          />
        </Callout>
      )}
      {record && (
        <div className="ipam-diff">
          <div className="form-row">
            <Side label="Now" v={record.old} />
            <Side label="After" v={record.new} />
          </div>
          {record.warnings.map((w) => (
            <Callout tone="warn" className="ipam-gap-2" key={w}>
              {w}
            </Callout>
          ))}
          <div className="tools ipam-gap-3">
            <Button variant="primary" onClick={() => void apply()} disabled={busy || !canApply}>
              {busy ? "Applying…" : "Apply"}
            </Button>
            <span className="muted">Preview expires {shortTime(record.expires_at)}.</span>
          </div>
        </div>
      )}
      {result && (
        <Callout tone={result.status === "applied" ? "ok" : "error"}>
          <b>
            {result.status === "applied"
              ? "Applied"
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
