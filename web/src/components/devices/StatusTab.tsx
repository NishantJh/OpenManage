import { useEffect, useState } from "react";
import { apiJSON } from "../../api";
import type {
  DeviceLogs,
  DeviceService,
  DeviceServiceAction,
  DeviceStatusSnapshot,
  Role,
  StatusSettings,
} from "../../types";
import {
  Button,
  Callout,
  Card,
  Chips,
  DataTable,
  Select,
  StatusPill,
  TextInput,
  timeAgo,
  useConfirm,
} from "../ui";

type View = "routes" | "connections" | "counters" | "processes" | "services" | "logs";

const levels = ["", "emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"];

function nothingStored(snapshot: DeviceStatusSnapshot | null): boolean {
  return !snapshot || snapshot.read_at.startsWith("0001");
}

export default function StatusTab({ deviceId, role }: { deviceId: string; role: Role }) {
  const [snapshot, setSnapshot] = useState<DeviceStatusSnapshot | null>(null);
  const [settings, setSettings] = useState<StatusSettings | null>(null);
  const [view, setView] = useState<View>("routes");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [kind, setKind] = useState("system");
  const [level, setLevel] = useState("");
  const [search, setSearch] = useState("");
  const [logs, setLogs] = useState<DeviceLogs | null>(null);
  const [logsBusy, setLogsBusy] = useState(false);

  const [serviceBusy, setServiceBusy] = useState("");
  const { confirm, dialog } = useConfirm();
  const canChange = role === "admin";

  async function changeService(svc: DeviceService, action: DeviceServiceAction) {
    if (action === "stop" || action === "disable" || action === "restart") {
      const ok = await confirm({
        title: `${action[0].toUpperCase()}${action.slice(1)} ${svc.name}?`,
        body:
          action === "restart"
            ? "It stops for a moment and starts again. Devices that use it may drop briefly."
            : action === "stop"
              ? "It stays off until it is started again or the device restarts."
              : "It will not start the next time the device restarts.",
        confirmLabel: action[0].toUpperCase() + action.slice(1),
        danger: action !== "restart",
      });
      if (!ok) return;
    }
    setServiceBusy(svc.name);
    setError("");
    try {
      const out = await apiJSON<{ service: DeviceService | null }>(
        base + "/services",
        "POST",
        { name: svc.name, action },
        `Could not ${action} ${svc.name}`,
      );
      const next = out.service;
      if (next && snapshot) {
        setSnapshot({
          ...snapshot,
          services: snapshot.services.map((x) => (x.name === next.name ? next : x)),
        });
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : `Could not ${action} ${svc.name}`);
    } finally {
      setServiceBusy("");
    }
  }

  const logsVisible = role === "admin" || Boolean(settings?.logs_for_operators);
  const base = "/api/devices/" + encodeURIComponent(deviceId);

  useEffect(() => {
    let live = true;
    apiJSON<DeviceStatusSnapshot>(base + "/status", "GET", undefined, "Could not load status")
      .then((data) => live && setSnapshot(data))
      .catch(() => live && setSnapshot(null));
    apiJSON<StatusSettings>("/api/status/settings", "GET", undefined, "Could not load settings")
      .then((data) => live && setSettings(data))
      .catch(() => live && setSettings(null));
    return () => {
      live = false;
    };
  }, [deviceId]);

  async function readNow() {
    setLoading(true);
    setError("");
    try {
      setSnapshot(
        await apiJSON<DeviceStatusSnapshot>(
          base + "/status/read",
          "POST",
          {},
          "Could not read the device status",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the device status");
    } finally {
      setLoading(false);
    }
  }

  async function readLogs() {
    setLogsBusy(true);
    setError("");
    try {
      setLogs(
        await apiJSON<DeviceLogs>(
          base + "/status/logs",
          "POST",
          {
            kind,
            level,
            search,
            lines: 200,
          },
          "Could not read the logs",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the logs");
    } finally {
      setLogsBusy(false);
    }
  }

  const chips: { key: View; label: string }[] = [
    { key: "routes", label: "Routes" },
    { key: "connections", label: "Connections" },
    { key: "counters", label: "Counters" },
    { key: "processes", label: "Processes" },
    { key: "services", label: "Services" },
    ...(logsVisible ? [{ key: "logs" as View, label: "Logs" }] : []),
  ];

  return (
    <>
      {dialog}
      <Card
        title="Device status"
        subtitle="Read from the device when you ask, then kept as a snapshot."
        action={
          <Button size="sm" variant="secondary" disabled={loading} onClick={readNow}>
            {loading ? "Reading…" : "Read now"}
          </Button>
        }
      >
        {error && <Callout tone="warn">{error}</Callout>}
        {nothingStored(snapshot) ? (
          <p className="empty-line">
            No status snapshot yet. Read the device to fetch its routes, connections, counters and
            busiest processes once.
          </p>
        ) : (
          <>
            <p className="field-help">Last read {timeAgo(snapshot!.read_at)}.</p>
            <Chips items={chips} value={view} onChange={setView} />
            {view === "routes" && (
              <DataTable
                ariaLabel="Routes"
                columns={[
                  { key: "target", label: "Target" },
                  { key: "gateway", label: "Gateway" },
                  { key: "device", label: "Interface" },
                  { key: "metric", label: "Metric" },
                ]}
                rows={snapshot!.routes}
                rowKey={(r) => r.family + r.target + (r.gateway ?? "") + (r.metric ?? "")}
                empty="No routes were read."
              />
            )}
            {view === "connections" && (
              <p>
                <b>{snapshot!.connections.used}</b> of {snapshot!.connections.max} connection slots
                in use.
              </p>
            )}
            {view === "counters" && (
              <pre className="status-pre">
                {snapshot!.counters.length > 0
                  ? snapshot!.counters.join("\n")
                  : "The firewall reported no counters."}
              </pre>
            )}
            {view === "services" && (
              <>
                <p className="field-help">
                  Programs the device starts at boot.{" "}
                  {canChange
                    ? "Network and SSH cannot be stopped here, so a click cannot lock you out."
                    : "An administrator can start and stop them."}
                </p>
                <DataTable
                  ariaLabel="Services"
                  columns={[
                    { key: "name", label: "Service" },
                    {
                      key: "running",
                      label: "Now",
                      render: (r: DeviceService) => (
                        <StatusPill tone={r.running || r.active ? "ok" : "mute"}>
                          {r.running ? "Running" : r.active ? "Active" : "Stopped"}
                        </StatusPill>
                      ),
                    },
                    {
                      key: "enabled",
                      label: "At boot",
                      render: (r: DeviceService) => (r.enabled ? "Starts" : "Off"),
                    },
                    ...(canChange
                      ? [
                          {
                            key: "actions",
                            label: "",
                            render: (r: DeviceService) => (
                              <span className="row-actions">
                                {r.running || r.active ? (
                                  <>
                                    {!r.locked && (
                                      <Button
                                        size="sm"
                                        variant="secondary"
                                        disabled={serviceBusy !== ""}
                                        onClick={() => changeService(r, "restart")}
                                      >
                                        Restart
                                      </Button>
                                    )}
                                    {!r.locked && r.name !== "firewall" && (
                                      <Button
                                        size="sm"
                                        variant="secondary"
                                        disabled={serviceBusy !== ""}
                                        onClick={() => changeService(r, "stop")}
                                      >
                                        Stop
                                      </Button>
                                    )}
                                  </>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="secondary"
                                    disabled={serviceBusy !== ""}
                                    onClick={() => changeService(r, "start")}
                                  >
                                    Start
                                  </Button>
                                )}
                                {r.enabled ? (
                                  !r.locked &&
                                  r.name !== "firewall" && (
                                    <Button
                                      size="sm"
                                      variant="secondary"
                                      disabled={serviceBusy !== ""}
                                      onClick={() => changeService(r, "disable")}
                                    >
                                      Turn off at boot
                                    </Button>
                                  )
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="secondary"
                                    disabled={serviceBusy !== ""}
                                    onClick={() => changeService(r, "enable")}
                                  >
                                    Start at boot
                                  </Button>
                                )}
                              </span>
                            ),
                          },
                        ]
                      : []),
                  ]}
                  rows={snapshot!.services ?? []}
                  rowKey={(r) => r.name}
                  empty="No services were read. Read the device again."
                />
              </>
            )}
            {view === "processes" && (
              <>
                <p className="field-help">
                  {snapshot!.processes.total} processes; busiest by CPU time.
                </p>
                <pre className="status-pre">{snapshot!.processes.rows.join("\n")}</pre>
              </>
            )}
          </>
        )}
      </Card>
      {logsVisible && view === "logs" && (
        <Card
          title="Logs"
          subtitle="Read once and never stored. Secret-looking text is masked before it leaves the server."
        >
          <div className="status-log-controls">
            <Select
              ariaLabel="Log"
              value={kind}
              onChange={setKind}
              options={[
                { value: "system", label: "System log" },
                { value: "kernel", label: "Kernel log" },
              ]}
            />
            <Select
              ariaLabel="Level"
              value={level}
              onChange={setLevel}
              options={levels.map((v) => ({ value: v, label: v === "" ? "Any level" : v }))}
            />
            <TextInput
              ariaLabel="Search"
              value={search}
              onChange={setSearch}
              placeholder="Search text"
            />
            <Button variant="primary" disabled={logsBusy} onClick={readLogs}>
              {logsBusy ? "Reading…" : "Read logs"}
            </Button>
          </div>
          {logs && (
            <pre className="status-pre">
              {logs.lines.length > 0
                ? logs.lines.map((l) => l.text).join("\n")
                : "No lines matched."}
              {logs.truncated ? "\n[more lines were cut]" : ""}
            </pre>
          )}
        </Card>
      )}
    </>
  );
}
