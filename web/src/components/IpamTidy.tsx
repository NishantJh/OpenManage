import { fullMacAt } from "./ipamMac";
import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import { can } from "../permissions";
import type {
  IpamAddress,
  IpamAuto,
  IpamAutoChange,
  IpamPlanAuto,
  IpamPlanAutoChange,
  IpamRouter,
  IpamStaleRule,
} from "../types";
import type { ReservationDraft } from "./IpamReservations";
import {
  Button,
  Callout,
  Checkbox,
  DataTable,
  Field,
  TextInput,
  fullTime,
  timeAgo,
  useConfirm,
} from "./ui";
import DeviceName, { marksFor } from "./DeviceName";

type TidyStale = { rules: IpamStaleRule[]; daily_cap: number; grace_hours: number };

type LogRow = {
  id: string;
  kind: "auto" | "plan";
  change_id: number;
  device_id: string;
  router: string;
  ip: string;
  mac_hint: string;
  action: string;
  status: string;
  detail: string;
  created_at: string;
  can_undo: boolean;
  can_rearm: boolean;
};

const ruleAction: Record<string, string> = {
  reservation: "Protected a fixed address",
  pool_exclusion: "Moved a pool edge",
  stale_removal: "Removed an unused reservation",
};

const statusWord: Record<string, string> = {
  confirming: "Checking",
  waiting: "Waiting for you",
  applying: "Applying",
  applied: "Done",
  rolled_back: "Rolled back",
  failed: "Failed",
  undoing: "Undoing",
  undone: "Undone",
};

const ackText = "I understand this can move a connected device to a new address when it renews";

const autoRow = (c: IpamAutoChange): LogRow => ({
  id: "auto-" + c.id,
  kind: "auto",
  change_id: c.id,
  device_id: c.device_id,
  router: c.device_name,
  ip: c.ip,
  mac_hint: c.mac_hint,
  action: ruleAction[c.rule] ?? c.rule,
  status: c.status,
  detail: c.detail,
  created_at: c.created_at,
  can_undo: c.can_undo,
  can_rearm: c.can_rearm,
});

const planRow = (c: IpamPlanAutoChange): LogRow => ({
  id: "plan-" + c.id,
  kind: "plan",
  change_id: c.id,
  device_id: c.device_id,
  router: c.device_name,
  ip: c.ip,
  mac_hint: c.mac_hint,
  action: "Reserved " + (c.role ? c.role + " device" : "a device"),
  status: c.status,
  detail: c.detail,
  created_at: c.created_at,
  can_undo: false, // undone from the reservation history, like any manual reservation
  can_rearm: false,
});

// P5: one card with three plain choices per router. It changes no behaviour: each tickbox writes
// the same opt-in rule the detailed controls below write. One shared log shows what any of them
// did, with Undo wherever the server offers one.
export default function IpamTidy({
  routers,
  hostname,
  onDraft,
  onChanged,
  addresses,
}: {
  routers: IpamRouter[];
  hostname: (ip: string) => string;
  onDraft: (d: ReservationDraft) => void;
  onChanged: () => void;
  /** The Addresses view rows; for admins they carry full MACs shown in the log. */
  addresses?: IpamAddress[];
}) {
  const [auto, setAuto] = useState<IpamAuto | null>(null),
    [plan, setPlan] = useState<IpamPlanAuto | null>(null),
    [stale, setStale] = useState<TidyStale | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(""),
    [saved, setSaved] = useState(""),
    [days, setDays] = useState<Record<string, string>>({}),
    [impact, setImpact] = useState<Record<string, string[]>>({}),
    [ack, setAck] = useState<Record<string, boolean>>({});
  const { confirm, dialog } = useConfirm();
  async function load() {
    setError("");
    try {
      const [a, p, s] = await Promise.all([
        apiJSON<IpamAuto>("/api/ipam/auto", "GET", undefined, "Could not load automatic rules"),
        apiJSON<IpamPlanAuto>(
          "/api/ipam/plan/auto",
          "GET",
          undefined,
          "Could not load automatic reservations",
        ),
        apiJSON<TidyStale>(
          "/api/ipam/stale-rules",
          "GET",
          undefined,
          "Could not load the stale rule",
        ),
      ]);
      setAuto(a);
      setPlan(p);
      setStale(s);
      const d: Record<string, string> = {};
      for (const r of s.rules) d[r.device_id] = String(r.days);
      setDays(d);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load automatic rules");
    }
  }
  useEffect(() => {
    void load();
  }, []);
  const changed = () => {
    void load();
    onChanged();
  };
  async function put(key: string, path: string, body: unknown) {
    setBusy(key);
    setError("");
    setSaved("");
    try {
      await apiJSON(path, "PUT", body, "Could not save the choice");
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the choice");
    } finally {
      setBusy("");
    }
  }
  // The "After N days" number is only saved by this button (or the tickbox above), so editing it
  // and walking away does not silently keep the old value.
  async function saveDays(rt: IpamRouter, s: IpamStaleRule | undefined) {
    if (!validDays(days[rt.device_id] ?? String(s?.days ?? 60))) return;
    setBusy("s" + rt.device_id);
    setError("");
    setSaved("");
    try {
      await apiJSON(
        `/api/devices/${rt.device_id}/ipam-stale-rule`,
        "PUT",
        {
          enabled: s?.enabled ?? false,
          days: Number(days[rt.device_id] || s?.days || 60),
          notify_destination_id: s?.notify_destination_id ?? null,
        },
        "Could not save the rule",
      );
      setSaved(rt.device_id);
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the rule");
    } finally {
      setBusy("");
    }
  }
  async function undo(c: LogRow, acknowledge: boolean) {
    if (c.kind !== "auto") return;
    setBusy(c.id);
    setError("");
    try {
      const r = await apiFetch(`/api/ipam/auto-changes/${c.change_id}/undo`, "POST", {
        acknowledge_client_impact: acknowledge,
      });
      const data: { code?: string; client_impact?: string[]; error?: string } = await r
        .json()
        .catch(() => ({}));
      if (r.status === 409 && data.code === "client_impact_ack_required") {
        setImpact((prev) => ({ ...prev, [c.id]: data.client_impact ?? [] }));
        setAck((prev) => ({ ...prev, [c.id]: false }));
        return;
      }
      if (!r.ok) throw Error(data.error || "Could not undo the change");
      setImpact((prev) => ({ ...prev, [c.id]: [] }));
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the change");
    } finally {
      setBusy("");
    }
  }
  async function rearm(c: LogRow) {
    setBusy(c.id);
    setError("");
    try {
      await apiJSON(
        `/api/ipam/auto-changes/${c.change_id}/rearm`,
        "POST",
        {},
        "Could not re-enable the address",
      );
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not re-enable the address");
    } finally {
      setBusy("");
    }
  }
  async function forget(c: LogRow) {
    setBusy(c.id);
    setError("");
    try {
      const r = await apiFetch(`/api/ipam/plan/auto-changes/${c.change_id}`, "DELETE");
      if (!r.ok)
        throw Error((await r.json().catch(() => ({}))).error || "Could not clear the change");
      changed();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not clear the change");
    } finally {
      setBusy("");
    }
  }
  if (!routers.length) return null;
  const order = (r: IpamRouter) => r.device_id;
  const log = [...(auto?.changes.map(autoRow) ?? []), ...(plan?.changes.map(planRow) ?? [])].sort(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
  );
  const validDays = (v: string) => {
    const n = Number(v);
    return Number.isInteger(n) && n >= 7 && n <= 730;
  };
  return (
    <div className="ipam-auto table-card">
      <div className="section-head ipam-head-tight">
        <div>
          <h2>Let OpenManage tidy addresses</h2>
          <p>
            Three optional helpers, off by default. Tick one to let it act on that router without
            asking each time; every change uses the normal 60 second rollback, is logged below, and
            can be undone. Nothing moves a connected device.
          </p>
        </div>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {[...routers]
        .sort((a, b) => order(a).localeCompare(order(b)))
        .map((rt) => {
          const a = auto?.rules.find((r) => r.device_id === rt.device_id);
          const p = plan?.rules.find((r) => r.device_id === rt.device_id);
          const s = stale?.rules.find((r) => r.device_id === rt.device_id);
          const d = days[rt.device_id] ?? String(s?.days ?? 60);
          return (
            <div className="ipam-auto-rule" key={rt.device_id}>
              <h3>{rt.name}</h3>
              <Checkbox
                checked={a?.enabled ?? false}
                disabled={busy !== ""}
                onChange={(v) =>
                  void put("a" + rt.device_id, `/api/devices/${rt.device_id}/ipam-auto-rule`, {
                    enabled: v,
                    action: a?.action ?? "reservation",
                    notify_destination_id: a?.notify_destination_id ?? null,
                  })
                }
                label="Protect devices that keep their own address"
              />
              <p className="field-help">
                Does: reserves the address, or moves the pool edge, when a fixed-address device sits
                inside the shared range. Never: moves a device, disconnects anyone, or acts while a
                live lease holds the address.
              </p>
              <Checkbox
                checked={p?.enabled ?? false}
                disabled={busy !== ""}
                onChange={(v) =>
                  void put("p" + rt.device_id, `/api/devices/${rt.device_id}/ipam-plan/auto`, {
                    enabled: v,
                    notify_destination_id: p?.notify_destination_id ?? null,
                  })
                }
                label="Reserve devices that are already in their range"
              />
              <p className="field-help">
                Does: reserves a tagged device at the address it already uses, when that address is
                inside its role range. Never: moves a device; one outside its range still waits for
                you under Address plan.
              </p>
              <div className="ui-controls-row">
                <Checkbox
                  checked={s?.enabled ?? false}
                  disabled={busy !== ""}
                  onChange={(v) =>
                    void put("s" + rt.device_id, `/api/devices/${rt.device_id}/ipam-stale-rule`, {
                      enabled: v,
                      days: validDays(d) ? Number(d) : (s?.days ?? 60),
                      notify_destination_id: s?.notify_destination_id ?? null,
                    })
                  }
                  label="Remove reservations for devices that are gone"
                />
                <Field label="After" help="Days unseen.">
                  <TextInput
                    type="number"
                    min={7}
                    max={730}
                    value={d}
                    disabled={busy !== ""}
                    onChange={(v) => setDays({ ...days, [rt.device_id]: v })}
                  />
                </Field>
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busy !== "" || !validDays(d) || (!!s && Number(d) === s.days)}
                  onClick={() => saveDays(rt, s)}
                >
                  Save
                </Button>
                {saved === rt.device_id && <span className="muted">Saved.</span>}
              </div>
              <p className="field-help">
                Does: removes one reservation after the device has not been seen for these days,
                with a further {stale?.grace_hours ?? 24} hours of grace and live tracking on.
                Never: disconnects a device, or acts when its address is still in use.
              </p>
            </div>
          );
        })}
      {log.length > 0 && (
        <>
          <div className="section-head ipam-gap-4">
            <div>
              <h3>What the helpers did</h3>
              <p>Newest first. Failed changes are never retried automatically.</p>
            </div>
          </div>
          <DataTable<LogRow>
            rowKey={(c) => c.id}
            rows={log}
            columns={[
              {
                key: "when",
                label: "When",
                render: (c) => <span title={fullTime(c.created_at)}>{timeAgo(c.created_at)}</span>,
              },
              { key: "router", label: "Router", render: (c) => c.router },
              { key: "ip", label: "Address", render: (c) => <code>{c.ip}</code> },
              {
                key: "mac",
                label: "Device",
                render: (c) => (
                  <DeviceName {...marksFor(addresses ?? [], c.ip, c.mac_hint)}>
                    <code>{fullMacAt(addresses, c.ip, c.mac_hint)}</code>
                  </DeviceName>
                ),
              },
              { key: "action", label: "Action", render: (c) => c.action },
              {
                key: "status",
                label: "Status",
                render: (c) => (
                  <>
                    <b>{statusWord[c.status] ?? c.status}</b>
                    <small>{c.detail}</small>
                  </>
                ),
              },
              {
                key: "undo",
                label: "",
                render: (c) => {
                  const reasons = impact[c.id] ?? [];
                  return (
                    <>
                      {c.kind === "auto" && c.can_undo && can("undo_auto_change") && (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busy !== ""}
                          onClick={() => undo(c, false)}
                        >
                          Undo
                        </Button>
                      )}{" "}
                      {c.kind === "auto" && c.can_rearm && can("rearm_auto_change") && (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busy !== ""}
                          onClick={() => rearm(c)}
                          title="Let the rule act on this address again"
                        >
                          Re-enable
                        </Button>
                      )}{" "}
                      {c.kind === "plan" && c.status === "applied" && (
                        <>
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={busy !== ""}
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
                          </Button>{" "}
                          <span className="muted">Undo in Reservations</span>
                        </>
                      )}
                      {c.kind === "plan" &&
                        (c.status === "failed" || c.status === "rolled_back") && (
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={busy !== ""}
                            onClick={async () => {
                              if (
                                await confirm({
                                  title: "Clear failed change?",
                                  body: "Clear this failed change so Auto can try the device again?",
                                  confirmLabel: "Clear & retry",
                                })
                              )
                                return forget(c);
                            }}
                          >
                            Clear &amp; retry
                          </Button>
                        )}
                      {reasons.length > 0 && (
                        <Callout
                          tone="warn"
                          className="ipam-gap-2"
                          title="This can move a connected device"
                        >
                          <ul>
                            {reasons.map((r) => (
                              <li key={r}>{r}</li>
                            ))}
                          </ul>
                          <Checkbox
                            checked={!!ack[c.id]}
                            onChange={(v) => setAck((prev) => ({ ...prev, [c.id]: v }))}
                            disabled={busy !== ""}
                            label={ackText + "."}
                          />
                          <div className="tools ipam-gap-2">
                            <Button
                              variant="primary"
                              disabled={busy !== "" || !ack[c.id]}
                              onClick={() => undo(c, true)}
                            >
                              Undo anyway
                            </Button>
                          </div>
                        </Callout>
                      )}
                    </>
                  );
                },
              },
            ]}
          />
        </>
      )}
      {dialog}
    </div>
  );
}
