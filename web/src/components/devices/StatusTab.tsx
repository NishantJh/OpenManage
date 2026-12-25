import { useEffect, useRef, useState } from "react";
import { apiJSON } from "../../api";
import { readDevice, useReadOnOpen } from "../../liveRead";
import { LIVE_CONNECTIONS_PATH, navigate } from "../../nav";
import type {
  DeviceLogs,
  DeviceService,
  DeviceServiceAction,
  DeviceStatusSnapshot,
  DeviceWireGuard,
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
  Skeleton,
  StatusPill,
  TextInput,
  timeAgo,
  useConfirm,
  Loading,
} from "../ui";

type View = "routes" | "connections" | "counters" | "processes" | "services" | "wireguard" | "logs";

function fmtBytes(n: number): string {
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
  if (n < 1024 * 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + " MB";
  return (n / 1024 / 1024 / 1024).toFixed(1) + " GB";
}

const levels = ["", "emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"];

const serviceActionWords: Record<string, [string, string]> = {
  start: ["Starting", "started"],
  stop: ["Stopping", "stopped"],
  restart: ["Restarting", "restarted"],
  reload: ["Reloading", "reloaded"],
  enable: ["Turning on at boot", "now starts at boot"],
  disable: ["Turning off at boot", "no longer starts at boot"],
};

function nothingStored(snapshot: DeviceStatusSnapshot | null): boolean {
  return !snapshot || snapshot.read_at.startsWith("0001");
}

function ConnectionsView({
  connections: { used, max, nat },
  admin,
}: {
  connections: DeviceStatusSnapshot["connections"];
  admin: boolean;
}) {
  if (!max) {
    return (
      <p className="empty-line">
        This device did not report a connection table, so there is nothing to count. That is usual
        when no firewall software is installed. Read now tries again.
      </p>
    );
  }
  return (
    <>
      <p>
        <b>{used}</b> of {max} connection slots in use.
      </p>
      {nat === false && (
        <p className="field-help">
          This device does not translate addresses, so it is likely an access point. Traffic it only
          passes between cable and Wi-Fi is not tracked, so this number stays at or near zero. Your
          router tracks those connections.
        </p>
      )}
      {admin && nat !== undefined && (
        <Button size="sm" variant="secondary" onClick={() => navigate(LIVE_CONNECTIONS_PATH)}>
          See live connections on your router
        </Button>
      )}
    </>
  );
}

export default function StatusTab({ deviceId, role }: { deviceId: string; role: Role }) {
  const [snapshot, setSnapshot] = useState<DeviceStatusSnapshot | null>(null);
  const [settings, setSettings] = useState<StatusSettings | null>(null);
  const [view, setView] = useState<View>("routes");
  const [loading, setLoading] = useState(false);
  // The device whose stored snapshot has loaded; nothing is read live before that.
  const [storedFor, setStoredFor] = useState("");
  const [error, setError] = useState("");
  const [kind, setKind] = useState("system");
  const [level, setLevel] = useState("");
  const [search, setSearch] = useState("");
  const [logs, setLogs] = useState<DeviceLogs | null>(null);
  const [logsBusy, setLogsBusy] = useState(false);

  const [serviceBusy, setServiceBusy] = useState("");
  // What a service click is doing, then what it did, so a greyed button never looks stuck.
  const [serviceNote, setServiceNote] = useState("");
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
              ? "It stays off until it is started again or the device restarts." +
                (["dnsmasq", "odhcpd"].includes(svc.name)
                  ? " Devices that get addresses or DNS from this one lose them as leases expire."
                  : ["wpad", "hostapd"].includes(svc.name)
                    ? " Wi-Fi on this device goes down."
                    : "")
              : "It will not start the next time the device restarts.",
        confirmLabel: action[0].toUpperCase() + action.slice(1),
        danger: action !== "restart",
      });
      if (!ok) return;
    }
    setServiceBusy(svc.name);
    setError("");
    setServiceNote(`${serviceActionWords[action][0]} ${svc.name}…`);
    try {
      const out = await apiJSON<{ service: DeviceService | null }>(
        base + "/services",
        "POST",
        { name: svc.name, action },
        `Could not ${action} ${svc.name}`,
      );
      setServiceNote(`${svc.name}: ${serviceActionWords[action][1]}.`);
      const next = out.service;
      if (next && snapshot) {
        setSnapshot({
          ...snapshot,
          services: snapshot.services.map((x) => (x.name === next.name ? next : x)),
        });
      }
    } catch (e) {
      setServiceNote("");
      setError(e instanceof Error ? e.message : `Could not ${action} ${svc.name}`);
    } finally {
      setServiceBusy("");
    }
  }

  const logsVisible = role === "admin" || Boolean(settings?.logs_for_operators);
  const base = "/api/devices/" + encodeURIComponent(deviceId);

  // A read that ends after the page moved to another device is dropped.
  const shown = useRef(base);
  shown.current = base;

  useEffect(() => {
    let live = true;
    setSnapshot(null);
    setLogs(null);
    setError("");
    setLoading(false);
    apiJSON<DeviceStatusSnapshot>(base + "/status", "GET", undefined, "Could not load status")
      .then((data) => live && setSnapshot(data))
      .catch(() => live && setSnapshot(null))
      .finally(() => live && setStoredFor(base));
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
      const next = await readDevice<DeviceStatusSnapshot>(
        base + "/status/read",
        "Could not read the device status",
      );
      if (shown.current === base) setSnapshot(next);
    } catch (e) {
      if (shown.current === base)
        setError(e instanceof Error ? e.message : "Could not read the device status");
    } finally {
      if (shown.current === base) setLoading(false);
    }
  }

  useReadOnOpen(base, storedFor === base, snapshot?.read_at, role, readNow);

  async function readLogs() {
    setLogsBusy(true);
    setError("");
    try {
      const next = await apiJSON<DeviceLogs>(
        base + "/status/logs",
        "POST",
        {
          kind,
          level,
          search,
          lines: 200,
        },
        "Could not read the logs",
      );
      if (shown.current === base) setLogs(next);
    } catch (e) {
      if (shown.current === base)
        setError(e instanceof Error ? e.message : "Could not read the logs");
    } finally {
      setLogsBusy(false);
    }
  }

  // Logs are never stored, so opening the Logs view reads them once.
  const logsRead = useRef("");
  useEffect(() => {
    if (view !== "logs" || !logsVisible || logsRead.current === base) return;
    logsRead.current = base;
    void readLogs();
  });

  const chips: { key: View; label: string }[] = [
    { key: "routes", label: "Routes" },
    { key: "connections", label: "Connections" },
    { key: "counters", label: "Counters" },
    { key: "processes", label: "Processes" },
    { key: "services", label: "Services" },
    ...(snapshot?.wireguard?.checked && snapshot.wireguard.installed
      ? [{ key: "wireguard" as View, label: "WireGuard" }]
      : []),
    ...(logsVisible ? [{ key: "logs" as View, label: "Logs" }] : []),
  ];

  return (
    <>
      {dialog}
      <Card
        title="Device status"
        subtitle="Read from the device when you open it. The last read is kept."
        action={
          <Button busy={loading} size="sm" variant="secondary" disabled={loading} onClick={readNow}>
            {loading ? "Reading…" : "Read now"}
          </Button>
        }
      >
        {error && (
          <Callout tone="warn">
            {error.charAt(0).toUpperCase() + error.slice(1)}
            {!nothingStored(snapshot) && ". Showing the last read."}
          </Callout>
        )}
        {nothingStored(snapshot) ? (
          loading || storedFor !== base ? (
            <div aria-busy="true">
              <p className="field-help" role="status">
                <Loading label="Reading the device…" />
              </p>
              <Skeleton rows={4} />
            </div>
          ) : (
            <p className="empty-line">No status read yet. Read now asks the device.</p>
          )
        ) : (
          <>
            <p className="field-help" role="status">
              Last read {timeAgo(snapshot!.read_at)}.
              {loading && <Loading label="Reading the device again…" />}
            </p>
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
              <ConnectionsView connections={snapshot!.connections} admin={canChange} />
            )}
            {view === "counters" && (
              <pre className="status-pre">
                {snapshot!.counters.length > 0
                  ? snapshot!.counters.join("\n")
                  : "No firewall rule on this device counts traffic. That is usual when the firewall is off, as on many access points."}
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
                {serviceNote && (
                  <p className="field-help" role="status" aria-live="polite">
                    {serviceNote}
                  </p>
                )}
                <p className="field-help ui-scroll-hint">Scroll sideways to see every button.</p>
                <DataTable
                  ariaLabel="Services"
                  columns={[
                    { key: "name", label: "Service" },
                    {
                      key: "running",
                      label: "Now",
                      render: (r: DeviceService) => (
                        <StatusPill tone={r.running || r.active ? "ok" : "mute"}>
                          {r.running
                            ? "Running"
                            : r.active
                              ? "Active"
                              : r.stop_only
                                ? "Not a program"
                                : "Stopped"}
                        </StatusPill>
                      ),
                    },
                    {
                      key: "enabled",
                      label: "At boot",
                      render: (r: DeviceService) =>
                        r.stop_only ? "Stops at shutdown" : r.enabled ? "Starts" : "Off",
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
                                        disabled={loading || serviceBusy !== ""}
                                        onClick={() => changeService(r, "restart")}
                                      >
                                        Restart
                                      </Button>
                                    )}
                                    {!r.locked && r.name !== "firewall" && (
                                      <Button
                                        size="sm"
                                        variant="secondary"
                                        disabled={loading || serviceBusy !== ""}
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
                                    disabled={loading || serviceBusy !== ""}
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
                                      disabled={loading || serviceBusy !== ""}
                                      onClick={() => changeService(r, "disable")}
                                    >
                                      Turn off at boot
                                    </Button>
                                  )
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="secondary"
                                    disabled={loading || serviceBusy !== ""}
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
            {view === "wireguard" && snapshot!.wireguard && (
              <>
                <p className="field-help">
                  {snapshot!.wireguard.tunnels.length} tunnel
                  {snapshot!.wireguard.tunnels.length === 1 ? "" : "s"}. A peer that never shook
                  hands has not connected yet.
                </p>
                <DataTable
                  ariaLabel="WireGuard peers"
                  columns={[
                    { key: "tunnel", label: "Tunnel" },
                    {
                      key: "public_key",
                      label: "Peer",
                      render: (r: DeviceWireGuard["peers"][number]) => (
                        <code>{r.public_key.slice(0, 8)}…</code>
                      ),
                    },
                    { key: "endpoint", label: "Address" },
                    {
                      key: "last_handshake",
                      label: "Last contact",
                      render: (r: DeviceWireGuard["peers"][number]) =>
                        r.last_handshake > 0 ? (
                          timeAgo(new Date(r.last_handshake * 1000).toISOString())
                        ) : (
                          <StatusPill tone="mute">Never</StatusPill>
                        ),
                    },
                    {
                      key: "received",
                      label: "In / out",
                      render: (r: DeviceWireGuard["peers"][number]) =>
                        fmtBytes(r.received) + " / " + fmtBytes(r.sent),
                    },
                  ]}
                  rows={snapshot!.wireguard.peers}
                  rowKey={(r) => r.tunnel + r.public_key}
                  empty="No peers are configured."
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
            <Button busy={logsBusy} variant="primary" disabled={logsBusy} onClick={readLogs}>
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
