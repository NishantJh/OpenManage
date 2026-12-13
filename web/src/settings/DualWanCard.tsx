import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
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
  planLabel,
  wanLines,
  type WanMode,
} from "./dualWanModel";

// The Simple-mode card for dual WAN (plan.md 29): pick the second internet connection and how
// to use it, then queue the changes in the same basket as every other settings change, so they
// go through preview, backup, rollback and Undo.
export default function DualWanCard({
  settings,
  role,
  busy,
  onQueueOp,
}: {
  settings: DeviceSettings;
  role: string;
  busy: boolean;
  onQueueOp: (op: PendingSectionOp) => void;
}) {
  const lines = wanLines(settings);
  const ports = freePorts(settings);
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
        if (alive) setLinkStatus(res);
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
        "Could not check internet backup status",
      );
      setLinkStatus(res);
    } catch (e) {
      setCheckError(e instanceof Error ? e.message : "Could not check internet backup status");
    } finally {
      setChecking(false);
    }
  }

  const first = primary && lines.includes(primary) ? primary : (lines[0] ?? "");
  const others = lines.filter((l) => l !== first);
  const useNewPort = others.length === 0 || backup === "__new";
  const second = useNewPort ? "wan2" : backup && others.includes(backup) ? backup : others[0];
  const canEdit = role === "admin" && !busy;

  if (handEdited(settings)) {
    return (
      <Card
        title="Managed by hand"
        subtitle="This device already has its own internet backup setup."
      >
        <p className="muted">
          OpenManage will not overwrite it. Change it in Settings, Internet backup, in Expert mode.
        </p>
      </Card>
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
    <Card
      title="Add a second internet connection"
      subtitle="If the first one stops working, the second takes over. Or use both at once."
    >
      <div className="ui-stack">
        <p className="muted">
          Found: {lines.map((l) => `“${l}”`).join(", ")}
          {ports.length > 0 && others.length === 0 ? ". You have no second connection yet." : "."}
        </p>
        {lines.length > 1 && (
          <FieldRow
            label="Main connection"
            help="Used first."
            render={({ labelId, describedBy }) => (
              <Select
                id={labelId}
                ariaLabel="Main connection"
                ariaDescribedBy={describedBy}
                value={first}
                onChange={setPrimary}
                options={lines.map((l) => ({ value: l, label: l }))}
              />
            )}
          />
        )}
        {others.length > 0 && (
          <FieldRow
            label="Second connection"
            help="The backup, or the other half of a shared pair."
            render={({ labelId, describedBy }) => (
              <Select
                id={labelId}
                ariaLabel="Second connection"
                ariaDescribedBy={describedBy}
                value={useNewPort ? "__new" : second}
                onChange={setBackup}
                options={[
                  ...others.map((l) => ({ value: l, label: l })),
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
              render={({ labelId, describedBy }) => (
                <Select
                  id={labelId}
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
              render={({ labelId, describedBy }) => (
                <Select
                  id={labelId}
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
                  render={({ labelId, describedBy }) => (
                    <TextInput
                      id={labelId}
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
          <p className="muted">{planLabel(mode, first, second)}</p>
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
          Nothing changes until you apply the basket. The router checks itself afterwards and goes
          back if it breaks.
        </p>
        {settings.packages?.mwan3 && (
          <div className="ui-stack">
            <div className="tools">
              <strong>Live connection status</strong>
              <Button
                size="sm"
                variant="secondary"
                icon={<RefreshCw size={14} />}
                disabled={checking || busy}
                onClick={() => void checkNow()}
              >
                {checking ? "Checking…" : "Check now"}
              </Button>
              {linkStatus?.checked_at && (
                <span className="muted">Checked {shortTime(linkStatus.checked_at)}</span>
              )}
            </div>
            {checkError && <Callout tone="warn">{checkError}</Callout>}
            {linkStatus && linkStatus.interfaces.length > 0 ? (
              <ul className="plain-list">
                {linkStatus.interfaces.map((st) => (
                  <li key={st.name} className="tools">
                    <span>{st.name}</span>
                    <StatusPill tone={st.status === "online" ? "ok" : "warn"}>
                      {st.status === "online" ? "Online" : st.status || "Offline"}
                    </StatusPill>
                    {st.tracking && <span className="muted">Tracking: {st.tracking}</span>}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="muted">Press Check now to read live line status from the router.</p>
            )}
          </div>
        )}
      </div>
    </Card>
  );
}
