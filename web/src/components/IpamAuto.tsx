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
} from "./ui";
import { useEffect, useState } from "react";
import { apiFetch, apiJSON } from "../api";
import { can } from "../permissions";
import { navigate } from "../nav";
import type {
  ChatDestination,
  IpamAuto,
  IpamAutoChange,
  IpamAutoRule,
  IpamStaleRule,
} from "../types";

const ruleLabel: Record<string, string> = {
  reservation: "Added a reservation",
  pool_exclusion: "Excluded from the pool",
  stale_removal: "Removed an unused reservation",
};
const statusLabel: Record<string, string> = {
  confirming: "Checking",
  waiting: "Waiting for you",
  applying: "Applying",
  applied: "Applied",
  rolled_back: "Rolled back",
  failed: "Failed",
  undoing: "Undoing",
  undone: "Undone",
};
const ackText = "I understand this can move a connected device to a new address when it renews";

function RuleCard({
  rule,
  destinations,
  dailyCap,
  onSaved,
}: {
  rule: IpamAutoRule;
  destinations: ChatDestination[];
  dailyCap: number;
  onSaved: () => void;
}) {
  const [enabled, setEnabled] = useState(rule.enabled),
    [action, setAction] = useState(rule.action),
    [dest, setDest] = useState(rule.notify_destination_id ?? ""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [saved, setSaved] = useState(false);
  useEffect(() => {
    setEnabled(rule.enabled);
    setAction(rule.action);
    setDest(rule.notify_destination_id ?? "");
  }, [rule]);
  async function save() {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await apiJSON(
        `/api/devices/${rule.device_id}/ipam-auto-rule`,
        "PUT",
        { enabled, action, notify_destination_id: dest || null },
        "Could not save the rule",
      );
      setSaved(true);
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the rule");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="ipam-auto-rule table-card">
      <div className="section-head ipam-head-tight">
        <div>
          <h2 className="ipam-rule-title">{rule.name}</h2>
          <p>{rule.enabled ? "Automatic rule is ON" : "Automatic rule is off"}</p>
          {rule.enabled && (
            <p className="muted">
              {rule.last_check
                ? `${rule.last_check}${rule.last_check_at ? ` (${timeAgo(rule.last_check_at)})` : ""}`
                : "No check has run yet. The first one runs after this router's next client check."}
            </p>
          )}
        </div>
      </div>
      {can("put_auto_rule") ? (
        <>
          <Checkbox
            checked={enabled}
            onChange={setEnabled}
            disabled={busy}
            label="Resolve fixed-address clashes automatically on this router"
          />
          <Callout tone="warn" className="ipam-gap-2">
            Off by default. When on, OpenManage may change this router's DHCP settings without you
            pressing Apply, but only when a device with a fixed address sits inside the DHCP pool
            and no live lease holds that address. It never changes a device's address, disconnects
            anyone, or touches Wi-Fi names or passwords. If a lease already holds the address, or
            the effect is unclear, it only notifies you and waits. Each change uses the normal 60
            second rollback, is logged, and can be undone below. At most one change per router per
            check and {dailyCap} per day.
          </Callout>
          <div className="ui-controls-row">
            <Select
              label="Action"
              value={action}
              disabled={busy}
              onChange={(v) => setAction(v as IpamAutoRule["action"])}
              options={[
                {
                  value: "reservation",
                  label: "Add a DHCP reservation for the device (recommended)",
                },
                {
                  value: "pool_exclusion",
                  label: "Exclude the address from the DHCP pool (pool edge only)",
                },
              ]}
            />
            <Select
              label="Notify through"
              value={dest}
              disabled={busy}
              onChange={setDest}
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
                busy ||
                (enabled === rule.enabled &&
                  action === rule.action &&
                  dest === (rule.notify_destination_id ?? ""))
              }
            >
              {busy ? "Saving…" : "Save rule"}
            </Button>
          </div>
          <p className="field-help">
            {action === "reservation"
              ? "The pool stays the same. The router keeps the address for that device, so it is never leased to anyone else."
              : "Only works when the address is the first or last in the pool; in the middle it waits for you, because excluding it would split the pool. The pool becomes one address smaller until you undo it, and a pool that would drop under 16 addresses is never shrunk."}
          </p>
          {error && <Callout tone="error">{error}</Callout>}
          {saved && <Callout tone="ok">Saved.</Callout>}
        </>
      ) : (
        <p className="muted">
          {rule.action === "reservation"
            ? "Adds a reservation"
            : "Excludes the address from the pool"}
          . Only administrators can change this.
        </p>
      )}
    </div>
  );
}

function StaleCard({
  rule,
  destinations,
  dailyCap,
  graceHours,
  onSaved,
}: {
  rule: IpamStaleRule;
  destinations: ChatDestination[];
  dailyCap: number;
  graceHours: number;
  onSaved: () => void;
}) {
  const [enabled, setEnabled] = useState(rule.enabled),
    [days, setDays] = useState(String(rule.days)),
    [dest, setDest] = useState(rule.notify_destination_id ?? ""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [saved, setSaved] = useState(false);
  useEffect(() => {
    setEnabled(rule.enabled);
    setDays(String(rule.days));
    setDest(rule.notify_destination_id ?? "");
  }, [rule]);
  async function save() {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await apiJSON(
        `/api/devices/${rule.device_id}/ipam-stale-rule`,
        "PUT",
        { enabled, days: Number(days), notify_destination_id: dest || null },
        "Could not save the rule",
      );
      setSaved(true);
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the rule");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="ipam-auto-rule table-card">
      <div className="section-head ipam-head-tight">
        <div>
          <h2 className="ipam-rule-title">{rule.name}</h2>
          <p>
            {rule.enabled ? `Auto-remove is ON (after ${rule.days} days)` : "Auto-remove is off"}
          </p>
        </div>
      </div>
      {can("put_stale_rule") ? (
        <>
          <Checkbox
            checked={enabled}
            onChange={setEnabled}
            disabled={busy}
            label="Remove reservations for devices that are gone"
          />
          <Callout tone="warn" className="ipam-gap-2">
            Off by default. When on, OpenManage may remove a DHCP reservation without you pressing
            Apply, but only when the device has not been on your network for the days you choose,
            nothing is using its address, and it stayed unseen for another {graceHours} hours. It
            never disconnects anyone. Each removal uses the normal 60 second rollback, is logged,
            and can be undone below. At most one removal per router per check and {dailyCap}{" "}
            automatic changes per day.
          </Callout>
          <div className="ui-controls-row">
            <Field label="Remove after" help="Days unseen.">
              <TextInput
                type="number"
                min={7}
                max={730}
                value={days}
                disabled={busy}
                onChange={setDays}
              />
            </Field>
            <Select
              label="Notify through"
              value={dest}
              disabled={busy}
              onChange={setDest}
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
                busy ||
                (enabled === rule.enabled &&
                  days === String(rule.days) &&
                  dest === (rule.notify_destination_id ?? ""))
              }
            >
              {busy ? "Saving…" : "Save"}
            </Button>
          </div>
          {error && <Callout tone="error">{error}</Callout>}
          {saved && <Callout tone="ok">Saved.</Callout>}
        </>
      ) : (
        <p className="muted">
          {rule.enabled ? `Removes reservations unseen for ${rule.days} days` : "Off"}. Only
          administrators can change this.
        </p>
      )}
    </div>
  );
}

function ChangeActions({ c, onDone }: { c: IpamAutoChange; onDone: () => void }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [impact, setImpact] = useState<string[]>([]),
    [ack, setAck] = useState(false);
  async function undo(acknowledge: boolean) {
    setBusy(true);
    setError("");
    try {
      const r = await apiFetch(`/api/ipam/auto-changes/${c.id}/undo`, "POST", {
        acknowledge_client_impact: acknowledge,
      });
      const data = await r.json();
      if (r.status === 409 && data.code === "client_impact_ack_required") {
        setImpact(data.client_impact ?? []);
        return;
      }
      if (!r.ok) throw Error(data.error || "Could not undo the change");
      setImpact([]);
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not undo the change");
    } finally {
      setBusy(false);
    }
  }
  async function rearm() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        `/api/ipam/auto-changes/${c.id}/rearm`,
        "POST",
        {},
        "Could not re-enable the address",
      );
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not re-enable the address");
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      {c.can_undo && can("undo_auto_change") && (
        <Button size="sm" variant="secondary" disabled={busy} onClick={() => undo(false)}>
          Undo
        </Button>
      )}
      {c.can_rearm && can("rearm_auto_change") && (
        <Button
          size="sm"
          variant="secondary"
          disabled={busy}
          onClick={() => rearm()}
          title="Let the rule act on this address again"
        >
          Re-enable for this address
        </Button>
      )}
      {impact.length > 0 && (
        <Callout tone="warn" className="ipam-gap-2" title="This can move a connected device">
          <ul>
            {impact.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <Checkbox checked={ack} onChange={setAck} disabled={busy} label={ackText + "."} />
          <div className="tools ipam-gap-2">
            <Button variant="primary" disabled={busy || !ack} onClick={() => undo(true)}>
              Undo anyway
            </Button>
          </div>
        </Callout>
      )}
      {error && (
        <Callout tone="error" className="ipam-gap-2">
          {error}
        </Callout>
      )}
    </>
  );
}

// Opt-in automatic conflict rule (plan.md Section 11, I3b): a per-router switch, the action it
// may take, and the list of what it did or is waiting on. Administrators change settings and
// undo; operators can read. Read-only users do not see this section.
export default function IpamAutoRules({
  onChanged,
  showLog = true,
}: {
  onChanged: () => void;
  showLog?: boolean;
}) {
  const [data, setData] = useState<IpamAuto | null>(null),
    [stale, setStale] = useState<{
      rules: IpamStaleRule[];
      daily_cap: number;
      grace_hours: number;
    } | null>(null),
    [dests, setDests] = useState<ChatDestination[]>([]),
    [error, setError] = useState("");
  // The two reads the section loads: the automatic rule and the stale-removal rule.
  const allowed = can("list_auto_i_p_a_m") || can("list_stale_rules");
  const canEditRules = can("put_auto_rule") || can("put_stale_rule");
  async function load() {
    setError("");
    try {
      setData(
        await apiJSON<IpamAuto>(
          "/api/ipam/auto",
          "GET",
          undefined,
          "Could not load the automatic rule",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load the automatic rule");
    }
    try {
      setStale(
        await apiJSON(
          "/api/ipam/stale-rules",
          "GET",
          undefined,
          "Could not load the stale-device rule",
        ),
      );
    } catch {
      setStale(null);
    }
    if (canEditRules) {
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
  }
  useEffect(() => {
    if (allowed) void load();
  }, [allowed]);
  if (!allowed) return null;
  const changed = () => {
    void load();
    onChanged();
  };
  return (
    <div className="ipam-auto">
      <div className="section-head ipam-gap-6">
        <div>
          <h2>Automatic conflict rule</h2>
          <p>
            Optional and off by default. Handles a device with a fixed address inside the DHCP pool
            without you having to act, in one of two safe ways.
          </p>
        </div>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {data && data.rules.length === 0 && (
        <div className="muted">
          Nothing to automate yet. Open the device that hands out addresses, then set it as the DHCP
          host in its Role card.{" "}
          <Button variant="link" onClick={() => navigate("/devices")}>
            Open Devices
          </Button>
        </div>
      )}
      {data?.rules.map((r) => (
        <RuleCard
          key={r.device_id}
          rule={r}
          destinations={dests}
          dailyCap={data.daily_cap}
          onSaved={changed}
        />
      ))}
      {stale && stale.rules.length > 0 && (
        <>
          <div className="section-head ipam-gap-4">
            <div>
              <h3>Remove unused reservations automatically</h3>
              <p>
                Optional and off by default. The guided "Check my DHCP" button does the same one
                card at a time.
              </p>
            </div>
          </div>
          {stale.rules.map((r) => (
            <StaleCard
              key={r.device_id}
              rule={r}
              destinations={dests}
              dailyCap={stale.daily_cap}
              graceHours={stale.grace_hours}
              onSaved={changed}
            />
          ))}
        </>
      )}
      {showLog && data && data.changes.length > 0 && (
        <>
          <div className="section-head ipam-gap-4">
            <div>
              <h3>Automatic changes</h3>
              <p>What the rule did or is waiting on. MACs are partly hidden.</p>
            </div>
          </div>
          <DataTable<IpamAutoChange>
            rowKey={(c) => c.id}
            rows={data.changes}
            columns={[
              { key: "router", label: "Router", render: (c) => c.device_name },
              { key: "ip", label: "Address", render: (c) => <code>{c.ip}</code> },
              { key: "mac", label: "Device", render: (c) => <code>{c.mac_hint}</code> },
              { key: "rule", label: "Action", render: (c) => ruleLabel[c.rule] ?? c.rule },
              {
                key: "status",
                label: "Status",
                render: (c) => (
                  <>
                    <b>{statusLabel[c.status] ?? c.status}</b>
                    <small>{c.detail}</small>
                  </>
                ),
              },
              {
                key: "when",
                label: "When",
                render: (c) => <span title={fullTime(c.created_at)}>{timeAgo(c.created_at)}</span>,
              },
              ...(can("undo_auto_change") || can("rearm_auto_change")
                ? [
                    {
                      key: "actions",
                      label: "Actions",
                      render: (c: IpamAutoChange) => <ChangeActions c={c} onDone={changed} />,
                    },
                  ]
                : []),
            ]}
          />
        </>
      )}
    </div>
  );
}
