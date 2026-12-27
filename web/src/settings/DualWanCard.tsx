import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { AlertTriangle, Plus, RefreshCw, Route } from "lucide-react";
import { apiJSON } from "../api";
import type { DeviceSettings, PendingSectionOp } from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  FieldRow,
  RadioChoiceGroup,
  Select,
  shortTime,
  StatusPill,
  TextInput,
} from "../components/ui";

type Mwan3InterfaceStatus = {
  name: string;
  status: string;
  enabled: boolean;
  running: boolean;
  up: boolean;
  tracking?: string;
  online_sec: number;
  offline_sec: number;
  uptime_sec: number;
};

type Mwan3StatusResponse = {
  checked_at?: string;
  interfaces: Mwan3InterfaceStatus[];
};
import {
  buildDualWanOps,
  freePorts,
  handEdited,
  lineNames,
  lineOrder,
  planLabel,
  wanLines,
  type WanMode,
} from "./dualWanModel";

// The card for dual WAN (plan.md 29): pick the second internet connection and how
// to use it, then queue the changes in the same basket as every other settings change, so they
// go through preview, backup, rollback and Undo.
export default function DualWanCard({
  settings,
  role,
  busy,
  onQueueOp,
  fineTune,
}: {
  settings: DeviceSettings;
  role: string;
  busy: boolean;
  onQueueOp: (op: PendingSectionOp) => void;
  /** The closed Fine-tune section of the lines card. */
  fineTune?: ReactNode;
}) {
  const lines = wanLines(settings);
  const ports = freePorts(settings);
  const order = lineOrder(settings);
  const [formOpen, setFormOpen] = useState(lines.length < 2);
  const [mode, setMode] = useState<WanMode>("failover");
  const [primary, setPrimary] = useState("");
  const [backup, setBackup] = useState("");
  const [port, setPort] = useState("");
  const [proto, setProto] = useState<"dhcp" | "pppoe">("dhcp");
  const [ack, setAck] = useState(false);
  const [username, setUsername] = useState("");
  const [done, setDone] = useState("");
  const [error, setError] = useState("");
  const [linkStatus, setLinkStatus] = useState<Mwan3StatusResponse | null>(null);
  const [checking, setChecking] = useState(false);
  const [checkError, setCheckError] = useState("");

  useEffect(() => {
    if (!settings.device_id || !settings.packages?.mwan3) return;
    let alive = true;
    apiJSON<Mwan3StatusResponse>(
      `/api/devices/${settings.device_id}/mwan3-status`,
      "GET",
      undefined,
      "Could not load link status",
    )
      .then((res) => {
        if (alive) setLinkStatus(res && Array.isArray(res.interfaces) ? res : null);
      })
      .catch(() => {
        /* stored status is optional until checked */
      });
    return () => {
      alive = false;
    };
  }, [settings.device_id, settings.packages?.mwan3]);

  async function checkNow() {
    if (!settings.device_id) return;
    setChecking(true);
    setCheckError("");
    try {
      const res = await apiJSON<Mwan3StatusResponse>(
        `/api/devices/${settings.device_id}/mwan3-status/check`,
        "POST",
        {},
        "Could not check the internet lines",
      );
      setLinkStatus(res && Array.isArray(res.interfaces) ? res : null);
    } catch (e) {
      setCheckError(e instanceof Error ? e.message : "Could not check the internet lines");
    } finally {
      setChecking(false);
    }
  }

  const first = primary && lines.includes(primary) ? primary : (lines[0] ?? "");
  const others = lines.filter((l) => l !== first);
  const useNewPort = others.length === 0 || backup === "__new";
  const second = useNewPort ? "wan2" : backup && others.includes(backup) ? backup : others[0];
  const canEdit = role === "admin" && !busy;
  const balanced = order.length > 1 && order.every((x) => x.role === "Shared");
  const modeLabel = balanced ? "Load balanced" : "Failover";
  const names = lineNames(order, lines);
  const label = (name: string) => names.get(name) ?? name;
  const statusFor = (name: string) => linkStatus?.interfaces?.find((i) => i.name === name);
  // The first line that answered a check carries traffic; before a check, the first in order.
  const activeLine =
    order.find((x) => statusFor(x.name)?.status === "online")?.name ??
    order[0]?.name ??
    lines[0] ??
    "";
  // Only a checked status may say a line works.
  const lineState = (name: string): { cls: string; text: string } => {
    const st = statusFor(name)?.status;
    if (!st) return { cls: "idle", text: "Not checked" };
    if (st === "online") return { cls: "ok", text: "Online" };
    return { cls: "warn", text: st === "offline" ? "Down" : "Not in use" };
  };
  const hero = (
    <section className="ui-card dual-wan-hero">
      <div className="dual-wan-hero-head">
        <div>
          <span className="dual-wan-hero-label">Carrying your traffic</span>
          <div className="dual-wan-hero-pills">
            <StatusPill tone={lineState(activeLine).cls === "ok" ? "ok" : "mute"}>
              {activeLine ? label(activeLine) : "None"}
            </StatusPill>
            <StatusPill tone="info">{modeLabel}</StatusPill>
          </div>
        </div>
      </div>
      <div className="dual-wan-hero-health">
        <div className="dual-wan-hero-health-head">
          <span>Line health</span>
          <span className="muted">
            {linkStatus?.checked_at
              ? `Checked ${shortTime(linkStatus.checked_at)}`
              : "Not checked yet"}
          </span>
        </div>
        <div className="dual-wan-health-bars">
          {lines.map((line) => (
            <div key={line} className={`dual-wan-health-bar ${lineState(line).cls}`}>
              <i />
            </div>
          ))}
        </div>
        <div className="dual-wan-health-labels">
          {lines.map((line) => (
            <span key={line}>
              {label(line)} · {lineState(line).text}
            </span>
          ))}
        </div>
      </div>
      <div className="dual-wan-hero-actions">
        <Button
          size="sm"
          variant="secondary"
          icon={<RefreshCw size={14} />}
          busy={checking}
          disabled={checking || busy}
          onClick={() => checkNow()}
        >
          Check now
        </Button>
        {checkError && <Callout tone="warn">{checkError}</Callout>}
      </div>
    </section>
  );
  const orderCard = (
    <Card
      className="dual-wan-order-card"
      icon={<Route size={17} aria-hidden="true" />}
      tone="violet"
      title="Your internet lines"
      subtitle={balanced ? "Traffic is shared between them." : "The top line is used first."}
      action={
        !handEdited(settings) && !formOpen ? (
          <Button
            size="sm"
            variant="secondary"
            icon={<Plus size={14} />}
            onClick={() => setFormOpen(true)}
          >
            Add a line
          </Button>
        ) : undefined
      }
    >
      {order.length === 0 ? (
        <p className="muted">No line order yet.</p>
      ) : (
        order.map((entry) => {
          const st = lineState(entry.name);
          const used = balanced || entry.name === activeLine;
          return (
            <div className="dual-wan-order-row" key={entry.name}>
              <span className="dual-wan-order-rank">{entry.rank}</span>
              <div className="dual-wan-order-main">
                <b>{label(entry.name)}</b>
                <small>
                  {balanced
                    ? `${entry.share}% of the traffic`
                    : entry.rank === 1
                      ? st.cls === "ok" && used
                        ? "Used now"
                        : "Used first"
                      : entry.rank === 2
                        ? "Takes over if the main line fails"
                        : "Takes over if the lines above fail"}
                </small>
              </div>
              <StatusPill
                tone={st.cls === "ok" && used ? "ok" : st.cls === "warn" ? "warn" : "mute"}
              >
                {st.cls !== "ok" ? st.text : used ? "In use" : "Standby"}
              </StatusPill>
            </div>
          );
        })
      )}
      {fineTune}
    </Card>
  );

  if (handEdited(settings)) {
    return (
      <div className="ui-page-stack dual-wan-focus">
        {hero}
        {orderCard}
        <Callout tone="warn" icon={<AlertTriangle size={15} />}>
          <b>Managed by hand.</b> OpenManage will not overwrite it. Change it in the lists under
          Fine-tune above.
        </Callout>
      </div>
    );
  }
  if (lines.length === 0) {
    return (
      <Card
        title="No internet connection found"
        subtitle="This device has no internet-side network."
      >
        <p className="muted">
          Set up the first internet connection on this device before adding a backup.
        </p>
        {fineTune}
      </Card>
    );
  }

  function apply() {
    setError("");
    const newPort = useNewPort ? ports.find((p) => p.port === port) : undefined;
    if (useNewPort && !newPort) {
      setError("Pick the port to use for the second connection.");
      return;
    }
    if (useNewPort && !ack) {
      setError("Tick the box to confirm nothing important is plugged into that port.");
      return;
    }
    if (useNewPort && proto === "pppoe" && !username.trim()) {
      setError("Enter the PPPoE username from your provider.");
      return;
    }
    if (!second || second === first) {
      setError("Pick two different connections.");
      return;
    }
    const ops = buildDualWanOps({
      primary: first,
      backup: second,
      mode,
      newPort,
      newProto: proto,
      newUsername: username.trim(),
      settings,
    });
    if (ops.length === 0) {
      setDone("This device already works this way. Nothing to change.");
      return;
    }
    ops.forEach(onQueueOp);
    setDone(`Added ${ops.length} changes to the basket. Review them below, then apply.`);
  }

  return (
    <div className="ui-page-stack dual-wan-focus">
      {hero}
      {orderCard}
      {formOpen ? (
        <Card
          title="Add a second internet connection"
          subtitle="If the first one stops working, the second takes over. Or use both at once."
        >
          <div className="ui-stack">
            <p className="muted">
              Found: {lines.map((l) => label(l)).join(", ")}
              {ports.length > 0 && others.length === 0
                ? ". You have no second connection yet."
                : "."}
            </p>
            {lines.length > 1 && (
              <FieldRow
                label="Main connection"
                help="Used first."
                render={({ controlId, describedBy }) => (
                  <Select
                    id={controlId}
                    ariaLabel="Main connection"
                    ariaDescribedBy={describedBy}
                    value={first}
                    onChange={setPrimary}
                    options={lines.map((l) => ({ value: l, label: label(l) }))}
                  />
                )}
              />
            )}
            {others.length > 0 && (
              <FieldRow
                label="Second connection"
                help="The backup, or the other half of a shared pair."
                render={({ controlId, describedBy }) => (
                  <Select
                    id={controlId}
                    ariaLabel="Second connection"
                    ariaDescribedBy={describedBy}
                    value={useNewPort ? "__new" : second}
                    onChange={setBackup}
                    options={[
                      ...others.map((l) => ({ value: l, label: label(l) })),
                      ...(ports.length > 0 ? [{ value: "__new", label: "Use a free port…" }] : []),
                    ]}
                  />
                )}
              />
            )}
            {useNewPort && ports.length > 0 && (
              <>
                <FieldRow
                  label="Port for the second connection"
                  help="This port leaves your home network and becomes the second internet port."
                  render={({ controlId, describedBy }) => (
                    <Select
                      id={controlId}
                      ariaLabel="Port for the second connection"
                      ariaDescribedBy={describedBy}
                      value={port}
                      onChange={setPort}
                      options={[
                        { value: "", label: "Pick a port" },
                        ...ports.map((p) => ({ value: p.port, label: p.port })),
                      ]}
                    />
                  )}
                />
                <FieldRow
                  label="How it gets an address"
                  help="Most providers and phone hotspots use automatic (DHCP)."
                  render={({ controlId, describedBy }) => (
                    <Select
                      id={controlId}
                      ariaLabel="How it gets an address"
                      ariaDescribedBy={describedBy}
                      value={proto}
                      onChange={(v) => setProto(v === "pppoe" ? "pppoe" : "dhcp")}
                      options={[
                        { value: "dhcp", label: "Automatic (DHCP)" },
                        { value: "pppoe", label: "PPPoE login" },
                      ]}
                    />
                  )}
                />
                {proto === "pppoe" && (
                  <>
                    <FieldRow
                      label="PPPoE username"
                      help="From your provider."
                      render={({ controlId, describedBy }) => (
                        <TextInput
                          id={controlId}
                          ariaLabel="PPPoE username"
                          ariaDescribedBy={describedBy}
                          value={username}
                          onChange={setUsername}
                          autoComplete="off"
                        />
                      )}
                    />
                    <Callout tone="info">
                      The password is never typed here. After you apply, set it in Settings, System,
                      Device secrets, for this new connection.
                    </Callout>
                  </>
                )}
                <Checkbox
                  checked={ack}
                  onChange={setAck}
                  label="Nothing I need is plugged into this port"
                  help="Anything connected to it will leave your home network."
                />
              </>
            )}
            {useNewPort && ports.length === 0 && (
              <Callout tone="info">
                This device has no free port to turn into a second internet port. Plug a modem into
                another device or use an existing second connection.
              </Callout>
            )}
            <RadioChoiceGroup
              legend="How should it work?"
              value={mode}
              onChange={setMode}
              options={[
                {
                  value: "failover",
                  title: "Backup only",
                  description:
                    "Use the first one. Switch to the second only if the first stops working.",
                  badge: "Recommended",
                },
                {
                  value: "balance",
                  title: "Use both",
                  description:
                    "Share traffic between both. If one stops, the other carries everything.",
                },
              ]}
            />
            {second && second !== first && !(useNewPort && ports.length === 0) && (
              <p className="muted">{planLabel(mode, label(first), label(second))}</p>
            )}
            {error && <Callout tone="error">{error}</Callout>}
            {done && <Callout tone="ok">{done}</Callout>}
            <div className="tools">
              <Button
                variant="primary"
                disabled={!canEdit || (useNewPort && ports.length === 0)}
                onClick={apply}
              >
                Add to basket
              </Button>
            </div>
            <p className="muted">
              Nothing changes until you apply the basket. The router checks itself afterwards and
              goes back if it breaks.
            </p>
          </div>
        </Card>
      ) : null}
    </div>
  );
}
