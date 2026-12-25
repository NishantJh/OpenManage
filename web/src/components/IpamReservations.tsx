import { macText } from "./ipamMac";
import { shortTime } from "./ui";
import { Button, Callout, Checkbox, Field, Select, TextInput } from "./ui";
import type { DhcpReservationRecord, IpamAddress, IpamRouter } from "../types";
import { useReservationChange } from "../useReservationChange";

// section or targetIP names an existing reservation. fromIP takes the MAC from the device seen at
// that address (fromPrefixes narrows it; addMacs keeps the reservation's current MACs too).
// needName: the change is a rename, so a name must be typed before Preview.
export type ReservationDraft = {
  op: "add" | "edit" | "remove";
  deviceId: string;
  targetIP?: string;
  targetMAC?: string;
  targetName?: string;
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
      <div className="muted">{macText(v.macs, v.mac_hints)}</div>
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
  const rc = useReservationChange({ duplicateName: true, onApplied: onDone });
  const set = (patch: Partial<ReservationDraft>) => {
    onChange({ ...draft, ...patch });
    rc.set({
      record: null,
      impact: [],
      ack: false,
      dupName: "",
      dupAck: false,
      error: "",
      result: null,
    });
  };
  // Only the request shape stays here; the preview/ack/apply protocol lives in the hook.
  async function preview(acknowledge: boolean, dup = rc.dupAck) {
    const macs = draft.macs.split(/[\s,]+/).filter(Boolean);
    const body: Record<string, unknown> = {
      op: draft.op,
      acknowledge_client_impact: acknowledge,
      acknowledge_duplicate_name: dup,
    };
    if (draft.op !== "add") {
      if (draft.section) body.section = draft.section;
      else {
        body.target_ip = draft.targetIP;
        if (draft.targetMAC) body.target_mac = draft.targetMAC;
        if (draft.targetName) body.target_name = draft.targetName;
      }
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
    await rc.preview(`/api/devices/${draft.deviceId}/dhcp-reservations/preview`, body);
  }
  const title =
    draft.op === "add"
      ? "Add reservation"
      : draft.op === "edit"
        ? "Edit reservation"
        : "Remove reservation";
  const needsAck = rc.impact.length > 0;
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
  const canApply = rc.record !== null && (!needsAck || rc.record.client_impact_acknowledged);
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
        <Button variant="secondary" onClick={onClose} disabled={rc.busy}>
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
          <Field label={draft.needName ? "New name" : "Name"}>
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
            <Field
              label={draft.addMacs ? "MAC addresses (current and new)" : "MAC address"}
              help={guess ? `Looks like: ${guess}.` : undefined}
            >
              <TextInput
                readOnly
                value={shownMacs || `Taken from the device at ${draft.fromIP}`}
                onChange={() => {}}
              />
            </Field>
          ) : (
            <Field label="MAC address" help={guess ? `Looks like: ${guess}.` : undefined}>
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
          {fromDevice && rc.error && (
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
          busy={rc.busy && !rc.record}
          variant="secondary"
          onClick={() => preview(false)}
          disabled={
            rc.busy ||
            (draft.op !== "remove" && (!draft.ip.trim() || (draft.needName && !draft.name.trim())))
          }
        >
          {rc.busy && !rc.record ? "Checking…" : "Preview"}
        </Button>
      </div>
      {rc.error && <Callout tone="error">{rc.error}</Callout>}
      {rc.dupName && (
        <Callout tone="warn" className="ipam-gap-3" title="Name already used">
          <div>{rc.dupName}.</div>
          <Checkbox
            checked={rc.dupAck}
            onChange={(v) => {
              rc.set({ dupAck: v });
              if (v) void preview(rc.ack, true);
            }}
            disabled={rc.busy}
            label="Use this name anyway."
          />
        </Callout>
      )}
      {rc.impact.length > 0 && (
        <Callout tone="warn" className="ipam-gap-3" title="This can move a connected device">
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
            label={ackText + "."}
          />
        </Callout>
      )}
      {rc.record && (
        <div className="ipam-diff">
          <div className="form-row">
            <Side label="Now" v={rc.record.old} />
            <Side label="After" v={rc.record.new} />
          </div>
          {rc.record.warnings.map((w) => (
            <Callout tone="warn" className="ipam-gap-2" key={w}>
              {w}
            </Callout>
          ))}
          <div className="tools ipam-gap-3">
            <Button
              busy={rc.busy}
              variant="primary"
              onClick={() => rc.apply()}
              disabled={rc.busy || !canApply}
            >
              {rc.busy ? "Applying…" : "Apply"}
            </Button>
            <span className="muted">Preview expires {shortTime(rc.record.expires_at)}.</span>
          </div>
        </div>
      )}
      {rc.result && (
        <Callout tone={rc.result.status === "applied" ? "ok" : "error"}>
          <b>
            {rc.result.status === "applied"
              ? "Applied"
              : rc.result.status === "rolled_back"
                ? "Rolled back"
                : "Failed"}
            .
          </b>{" "}
          {rc.result.status === "applied"
            ? rc.result.detail
                .replace(/^applied(?:,\s*|\s+)?/i, "")
                .replace(/^[a-z]/, (c) => c.toUpperCase())
            : rc.result.detail}
        </Callout>
      )}
    </div>
  );
}
