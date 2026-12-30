import {
  Button,
  Callout,
  Checkbox,
  DataTable,
  Field,
  Select,
  TextInput,
  timeAgo,
  fullTime,
  useConfirm,
} from "./ui";
import DeviceName, { marksFor } from "./DeviceName";
import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import { can } from "../permissions";
import type {
  ChatDestination,
  IpamAddress,
  IpamPlan,
  IpamPlanProposal,
  IpamPlanRole,
  IpamPlanAuto,
  IpamPlanAutoChange,
  IpamPlanAutoRule,
  IpamRouter,
} from "../types";
import type { ReservationDraft } from "./IpamReservations";

// Address plan, Ask mode: ranges by role, and proposed reservations for tagged devices.
// A proposal changes nothing by itself. "Review" opens the normal reservation form, which
// previews the change and asks for the client-impact tickbox when a device would move.
export default function IpamPlanPanel({
  plan,
  routers,
  addresses,
  isAdmin,
  onDraft,
  onChanged,
}: {
  plan: IpamPlan | null;
  routers: IpamRouter[];
  addresses: IpamAddress[];
  isAdmin: boolean;
  onDraft: (d: ReservationDraft) => void;
  onChanged: () => void;
}) {
  const [dev, setDev] = useState(""),
    [name, setName] = useState(""),
    [start, setStart] = useState(""),
    [end, setEnd] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const { confirm, dialog } = useConfirm();
  const device = dev || routers[0]?.device_id || "";
  async function save() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        `/api/devices/${device}/ipam-plan/roles/${encodeURIComponent(name.trim().toLowerCase())}`,
        "PUT",
        { start: start.trim(), end: end.trim() },
        "Could not save the role",
      );
      setName("");
      setStart("");
      setEnd("");
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the role");
    } finally {
      setBusy(false);
    }
  }
  async function remove(d: string, n: string) {
    setBusy(true);
    setError("");
    try {
      const r = await apiFetch(
        `/api/devices/${d}/ipam-plan/roles/${encodeURIComponent(n)}`,
        "DELETE",
      );
      if (!r.ok)
        throw Error((await r.json().catch(() => ({}))).error || "Could not remove the role");
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove the role");
    } finally {
      setBusy(false);
    }
  }
  const roles = plan?.roles ?? [],
    proposals = plan?.proposals ?? [];
  const hostname = (ip: string) => addresses.find((a) => a.ip === ip)?.hostname ?? "";
  // Admins get the full MAC on the address row; everyone else keeps the masked hint.
  const macOf = (ip: string, hint: string) => addresses.find((a) => a.ip === ip)?.macs?.[0] ?? hint;
  return (
    <div className="ipam-plan">
      <div className="section-head ipam-gap-6">
        <div>
          <h2>Address plan</h2>
          <p>
            Name a range for each kind of device, then tag devices in the address list. OpenManage
            proposes an address in the range. Nothing changes until you review and apply each one.
          </p>
        </div>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      <DataTable<IpamPlanRole>
        rowKey={(r) => r.device_id + r.name}
        rows={roles}
        empty="No roles yet."
        columns={[
          { key: "name", label: "Role", render: (r) => r.name },
          { key: "router", label: "Router", render: (r) => r.device_name },
          {
            key: "range",
            label: "Range",
            render: (r) => (
              <code>
                {r.start} – {r.end}
              </code>
            ),
          },
          { key: "clients", label: "Tagged now", render: (r) => r.clients },
          ...(can("delete_plan_role")
            ? [
                {
                  key: "actions",
                  label: "",
                  render: (r: IpamPlanRole) => (
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      onClick={async () => {
                        if (
                          await confirm({
                            title: "Remove role?",
                            body:
                              "Remove " +
                              r.name +
                              " on " +
                              r.device_name +
                              " (" +
                              r.start +
                              " – " +
                              r.end +
                              ")? The range is deleted; tagged devices keep their tags.",
                            confirmLabel: "Remove role",
                            danger: true,
                          })
                        )
                          return remove(r.device_id, r.name);
                      }}
                    >
                      Remove role
                    </Button>
                  ),
                },
              ]
            : []),
        ]}
      />
      {can("put_plan_role") && routers.length > 0 && (
        <div className="ui-controls-row">
          {routers.length > 1 && (
            <Select
              label="Router"
              value={device}
              onChange={setDev}
              options={routers.map((r) => ({ value: r.device_id, label: r.name }))}
            />
          )}
          <Field label="Role name">
            <TextInput
              placeholder="Role (servers)"
              maxLength={24}
              value={name}
              onChange={setName}
            />
          </Field>
          <Field label="Range start">
            <TextInput placeholder="Start (192.168.1.21)" value={start} onChange={setStart} />
          </Field>
          <Field label="Range end">
            <TextInput placeholder="End (192.168.1.50)" value={end} onChange={setEnd} />
          </Field>
          <Button
            variant="secondary"
            disabled={busy || !name.trim() || !start.trim() || !end.trim()}
            onClick={() => save()}
          >
            Save role
          </Button>
        </div>
      )}
      <p className="field-help">
        A range must sit outside the DHCP pool and may not overlap another role.
      </p>
      {proposals.length > 0 && (
        <>
          <div className="section-head ipam-gap-4">
            <div>
              <h3>Proposed reservations</h3>
              <p>
                For tagged devices that have no reservation. A device already inside its range keeps
                its address.
              </p>
            </div>
          </div>
          <DataTable<IpamPlanProposal>
            rowKey={(p) => p.device_id + p.current_ip}
            rows={proposals}
            columns={[
              {
                key: "device",
                label: "Device",
                render: (p) => (
                  <DeviceName {...marksFor(addresses, p.current_ip, p.mac_hint)}>
                    {hostname(p.current_ip) || <span className="muted">no name</span>}{" "}
                    <code>{macOf(p.current_ip, p.mac_hint)}</code>
                  </DeviceName>
                ),
              },
              { key: "role", label: "Role", render: (p) => p.role },
              { key: "now", label: "Now", render: (p) => <code>{p.current_ip}</code> },
              {
                key: "proposed",
                label: "Proposed",
                render: (p) =>
                  p.ip ? (
                    <>
                      <code>{p.ip}</code>
                      {p.moves && (
                        <span
                          className="ipam-source"
                          title="The device would get a new address when it renews. You are asked to confirm."
                        >
                          Moves device
                        </span>
                      )}
                    </>
                  ) : (
                    <span className="muted">{p.reason}</span>
                  ),
              },
              ...(isAdmin
                ? [
                    {
                      key: "actions",
                      label: "",
                      render: (p: IpamPlanProposal) =>
                        p.ip ? (
                          <Button
                            size="sm"
                            variant="secondary"
                            onClick={() =>
                              onDraft({
                                op: "add",
                                deviceId: p.device_id,
                                fromIP: p.current_ip,
                                ip: p.ip!,
                                name: hostname(p.current_ip),
                                macs: "",
                              })
                            }
                          >
                            Review reservation
                          </Button>
                        ) : null,
                    },
                  ]
                : []),
            ]}
          />
        </>
      )}
      {dialog}
    </div>
  );
}

// Auto mode (I5): a per-router opt-in that reserves a tagged client's current address when it
// is already inside the role range. A proposal that would move the client is never taken.
function AutoRuleCard({
  rule,
  destinations,
  dailyCap,
  onSaved,
}: {
  rule: IpamPlanAutoRule;
  destinations: ChatDestination[];
  dailyCap: number;
  onSaved: () => void;
}) {
  const [enabled, setEnabled] = useState(rule.enabled),
    [dest, setDest] = useState(rule.notify_destination_id ?? ""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [saved, setSaved] = useState(false);
  useEffect(() => {
    setEnabled(rule.enabled);
    setDest(rule.notify_destination_id ?? "");
  }, [rule]);
  async function save() {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await apiJSON(
        `/api/devices/${rule.device_id}/ipam-plan/auto`,
        "PUT",
        { enabled, notify_destination_id: dest || null },
        "Could not save automatic reservations",
      );
      setSaved(true);
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save automatic reservations");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="ipam-auto-rule table-card">
      <div className="section-head ipam-head-tight">
        <div>
          <h3>{rule.name}</h3>
          <p>{rule.enabled ? "Automatic reservations are ON" : "Automatic reservations are off"}</p>
        </div>
      </div>
      <Checkbox
        checked={enabled}
        onChange={setEnabled}
        disabled={busy}
        label="Reserve a tagged device's current address automatically on this router"
      />
      <Callout tone="warn" className="ipam-gap-2">
        Off by default. Only a tagged device already using an address inside its role range is
        reserved, so no connected device is moved. A device outside its range still waits for
        Review. Each change uses the normal 60 second rollback, is logged, and can be undone in the
        reservation history. At most one change per router per check and {dailyCap} per day, shared
        with the automatic conflict rule.
      </Callout>
      <div className="ui-controls-row">
        <Select
          label="Notify through"
          value={dest}
          onChange={setDest}
          disabled={busy}
          options={[
            { value: "", label: "Notify in this page only" },
            ...destinations
              .filter((d) => !d.disabled)
              .map((d) => ({
                value: String(d.id),
                label: "Also send to " + d.label + " (" + d.kind + ")",
              })),
          ]}
        />
        <Button
          busy={busy}
          variant="primary"
          onClick={() => save()}
          disabled={
            busy || (enabled === rule.enabled && dest === (rule.notify_destination_id ?? ""))
          }
        >
          {busy ? "Saving…" : "Save setting"}
        </Button>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {saved && <Callout tone="ok">Saved.</Callout>}
    </div>
  );
}

const autoStatusLabel: Record<string, string> = {
  applying: "Applying",
  applied: "Applied",
  failed: "Failed",
  rolled_back: "Rolled back",
};

export function PlanAutoRules({
  routers,
  hostname,
  onDraft,
  onChanged,
  showLog = true,
}: {
  routers: IpamRouter[];
  hostname: (ip: string) => string;
  onDraft: (d: ReservationDraft) => void;
  onChanged: () => void;
  showLog?: boolean;
}) {
  const [data, setData] = useState<IpamPlanAuto | null>(null),
    [dests, setDests] = useState<ChatDestination[]>([]),
    [error, setError] = useState("");
  const { confirm, dialog } = useConfirm();
  async function load() {
    setError("");
    try {
      setData(
        await apiJSON<IpamPlanAuto>(
          "/api/ipam/plan/auto",
          "GET",
          undefined,
          "Could not load automatic reservations",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load automatic reservations");
    }
    try {
      setDests(
        await apiJSON<ChatDestination[]>(
          "/api/chat-destinations",
          "GET",
          undefined,
          "Could not load chat destinations",
        ),
      );
    } catch {
      setDests([]);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  if (!routers.length) return null;
  const changed = () => {
    void load();
    onChanged();
  };
  async function forget(id: number) {
    setError("");
    try {
      const r = await apiFetch(`/api/ipam/plan/auto-changes/${id}`, "DELETE");
      if (!r.ok)
        throw Error((await r.json().catch(() => ({}))).error || "Could not clear the change");
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not clear the change");
    }
  }
  return (
    <div className="ipam-plan-auto ipam-gap-4">
      <div className="section-head">
        <div>
          <h2>Automatic reservations</h2>
          <p>
            Optional and off by default. Reserves a tagged device's current address when it is
            already inside its role range. Nothing that would move a device is ever done
            automatically.
          </p>
        </div>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {data &&
        data.rules.map((r) => (
          <AutoRuleCard
            key={r.device_id}
            rule={r}
            destinations={dests}
            dailyCap={data.daily_cap}
            onSaved={changed}
          />
        ))}
      {showLog && data && data.changes.length > 0 && (
        <>
          <div className="section-head ipam-gap-3">
            <div>
              <h3>Automatic reservations</h3>
              <p>
                What Auto mode did. Undo a change from the reservation history. A failed change is
                never retried; clear it to let Auto try that device again.
              </p>
            </div>
          </div>
          <DataTable<IpamPlanAutoChange>
            rowKey={(c) => c.id}
            rows={data.changes}
            columns={[
              { key: "router", label: "Router", render: (c) => c.device_name },
              { key: "ip", label: "Address", render: (c) => <code>{c.ip}</code> },
              { key: "mac", label: "Device", render: (c) => <code>{c.mac_hint}</code> },
              { key: "role", label: "Role", render: (c) => c.role },
              {
                key: "status",
                label: "Status",
                render: (c) => (
                  <>
                    <b>{autoStatusLabel[c.status] ?? c.status}</b>
                    <small>{c.detail}</small>
                  </>
                ),
              },
              {
                key: "when",
                label: "When",
                render: (c) => <span title={fullTime(c.created_at)}>{timeAgo(c.created_at)}</span>,
              },
              {
                key: "actions",
                label: "",
                render: (c) => (
                  <>
                    {c.status === "applied" && (
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() =>
                          onDraft({
                            op: "edit",
                            deviceId: c.device_id,
                            targetIP: c.ip,
                            ip: c.ip,
                            name: hostname(c.ip),
                            macs: "",
                          })
                        }
                      >
                        Name…
                      </Button>
                    )}{" "}
                    {(c.status === "failed" || c.status === "rolled_back") && (
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={async () => {
                          if (
                            await confirm({
                              title: "Clear failed change?",
                              body: "Clear this failed change so Auto can try the device again?",
                              confirmLabel: "Clear & retry",
                            })
                          )
                            return forget(c.id);
                        }}
                      >
                        Clear &amp; retry
                      </Button>
                    )}
                  </>
                ),
              },
            ]}
          />
        </>
      )}
      {dialog}
    </div>
  );
}
