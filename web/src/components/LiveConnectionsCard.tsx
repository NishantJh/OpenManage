import { useEffect, useRef, useState } from "react";
import { Activity, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { useFeatureGates } from "../featureGates";
import { navigate } from "../nav";
import { readDevicesNow } from "../stateRefresh";
import type { Device, Role, UsageFlowsView } from "../types";
import ConnectionMap from "./ConnectionMap";
import CountryBlockPanel from "./CountryBlockPanel";
import { bytesText } from "./ui/format";
import {
  Button,
  Callout,
  Card,
  Chevron,
  EmptyState,
  Skeleton,
  StatusPill,
  Table,
  fullTime,
} from "./ui";
import {
  anyOffloadedFlows,
  fetchLiveFlows,
  flowCountries,
  formatConnectionCount,
  formatFlowReadTime,
  formatFlowService,
  liveConnectionsViewKind,
  liveConnectionsVisible,
  liveFlowDeviceKey,
  toggleExpandedDevice,
} from "./liveConnections";
import type { LiveConnectionsState } from "./liveConnections";

export type LiveConnectionsCardProps = {
  role: Role;
  enabled?: boolean;
  className?: string;
  initialState?: LiveConnectionsState;
  initialExpanded?: string[];
  devices?: Device[];
  onAddRouter?: () => void;
};

const FLOWS_ENDPOINT = "/api/usage/flows";
const MAX_TOP_ROWS = 10;

// Admin-only, click-only live view of the main router's connection table (phase B3b).
// Hidden completely until the backend reports live_connections_enabled: true. Never polls.
export default function LiveConnectionsCard(props: LiveConnectionsCardProps) {
  if (!liveConnectionsVisible(props.role, props.enabled)) return null;
  return <LiveConnectionsCardInner {...props} />;
}

function LiveConnectionsCardInner({
  className = "",
  initialState,
  initialExpanded = [],
  devices = [],
  onAddRouter,
}: LiveConnectionsCardProps) {
  const [state, setState] = useState<LiveConnectionsState>(initialState ?? { phase: "idle" });
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(initialExpanded));
  const [blockedCodes, setBlockedCodes] = useState<string[]>([]);
  const [selectedCountry, setSelectedCountry] = useState<string | undefined>(undefined);
  const gates = useFeatureGates();
  const mountedRef = useRef(true);
  const requestRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const currentData =
    state.phase === "ready"
      ? state.data
      : state.phase === "loading" || state.phase === "error"
        ? state.previous
        : null;
  const isLoading = state.phase === "loading";

  async function showNow() {
    const seq = ++requestRef.current;
    setState({ phase: "loading", previous: currentData });
    const next = await fetchLiveFlows(
      () =>
        apiJSON<UsageFlowsView>(
          FLOWS_ENDPOINT,
          "GET",
          undefined,
          "Could not read live connections",
        ),
      currentData,
    );
    if (!mountedRef.current || requestRef.current !== seq) return;
    setState(next);
  }

  // The same device read every Refresh button uses, then the live view again.
  async function readRouter() {
    await readDevicesNow();
    await showNow();
  }

  const hasRouter = devices.some((d) => d.role === "router");
  const headerAction =
    state.phase === "idle" ? undefined : (
      <Button
        variant="secondary"
        size="sm"
        icon={isLoading ? undefined : <RefreshCw size={14} aria-hidden="true" />}
        busy={isLoading}
        onClick={() => void showNow()}
      >
        {isLoading ? "Reading…" : "Show now"}
      </Button>
    );

  return (
    <Card
      className={`live-flows-card${className ? " " + className : ""}`}
      icon={<Activity size={16} aria-hidden="true" />}
      tone="cyan"
      title="Live connections"
      subtitle="Open connections on the main router right now. Nothing is stored."
      action={headerAction}
    >
      {state.phase === "idle" && (
        <EmptyState
          icon={<Activity size={20} aria-hidden="true" />}
          tone="cyan"
          title="Read active connections from the router on demand. Nothing is collected until you click Show now."
          action={
            <Button
              variant="primary"
              icon={<Activity size={16} aria-hidden="true" />}
              onClick={() => void showNow()}
            >
              Show now
            </Button>
          }
        />
      )}

      {state.phase === "loading" && !state.previous && (
        <Skeleton rows={3} label="Reading live connections" />
      )}

      {state.phase === "error" && (
        <Callout tone="error" title="Could not read live connections">
          <p>{state.message}</p>
          <div className="ui-inline-actions">
            <Button size="sm" onClick={() => void showNow()}>
              Try again
            </Button>
          </div>
        </Callout>
      )}

      {currentData && state.phase !== "error" && (
        <LiveConnectionsBody
          data={currentData}
          expanded={expanded}
          onToggle={(key) => setExpanded((cur) => toggleExpandedDevice(cur, key))}
          onRead={() => void readRouter()}
          hasRouter={hasRouter}
          onAddRouter={onAddRouter}
          geoBlockUnlocked={gates?.geo_block === true}
          blockedCodes={blockedCodes}
          onBlocksChange={setBlockedCodes}
          selectedCountry={selectedCountry}
          onSelectCountry={setSelectedCountry}
        />
      )}
    </Card>
  );
}

function LiveConnectionsBody({
  data,
  expanded,
  onToggle,
  onRead,
  hasRouter,
  onAddRouter,
  geoBlockUnlocked,
  blockedCodes,
  onBlocksChange,
  selectedCountry,
  onSelectCountry,
}: {
  data: UsageFlowsView;
  expanded: ReadonlySet<string>;
  onToggle: (key: string) => void;
  onRead: () => void;
  hasRouter: boolean;
  onAddRouter?: () => void;
  geoBlockUnlocked: boolean;
  blockedCodes: string[];
  onBlocksChange: (codes: string[]) => void;
  selectedCountry?: string;
  onSelectCountry: (code: string) => void;
}) {
  const kind = liveConnectionsViewKind(data);
  if (kind === "unavailable") {
    return (
      <EmptyState
        icon={<Activity size={20} aria-hidden="true" />}
        tone="gray"
        title="Live connections are not available yet. No router with an Internet port has been read, or the router has no connection table."
        action={
          hasRouter ? (
            <Button variant="primary" onClick={onRead}>
              Read the router now
            </Button>
          ) : onAddRouter ? (
            <Button variant="secondary" onClick={onAddRouter}>
              Add device
            </Button>
          ) : undefined
        }
      />
    );
  }
  if (kind === "empty") {
    return (
      <div className="ui-stack">
        <p className="live-flows-note muted">
          {data.accounting
            ? "Bytes since each connection opened, not speed."
            : "Active connections by home device right now."}
        </p>
        <EmptyState
          icon={<Activity size={20} aria-hidden="true" />}
          tone="cyan"
          title="No active device connections right now."
        />
        <CountryBlockPanel unlocked={geoBlockUnlocked} onBlocksChange={onBlocksChange} />
      </div>
    );
  }

  const devices = data.devices ?? [];
  const readTime = formatFlowReadTime(data.read_at);
  const showOffloadNote = data.accounting && anyOffloadedFlows(devices);

  return (
    <div className="ui-stack">
      <div className="live-flows-summary">
        <p className="live-flows-note">
          {data.accounting
            ? "Bytes since each connection opened, not speed."
            : "Active connections by home device right now."}
        </p>
        <span className="live-flows-meta muted">
          {data.total_connections}{" "}
          {data.total_connections === 1 ? "open connection" : "open connections"}
          {readTime ? (
            <>
              {" · "}
              <span title={fullTime(data.read_at)}>read {readTime}</span>
            </>
          ) : null}
        </span>
      </div>

      {!data.accounting && (
        <Callout tone="info" title="Byte accounting is off">
          Byte accounting is off on this router; only connection counts are shown. Install nlbwmon
          on the main router for sizes.
        </Callout>
      )}

      {data.router_id && data.dns_log === false && (
        <p className="live-flow-offload-note muted">
          Website names need DNS logging on the device, which is off.{" "}
          <a
            href={"/settings/" + encodeURIComponent(data.router_id) + "?page=dhcp&section=dnsmasq"}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              navigate(
                "/settings/" +
                  encodeURIComponent(data.router_id ?? "") +
                  "?page=dhcp&section=dnsmasq",
              );
            }}
          >
            Open DHCP and DNS settings
          </a>
        </p>
      )}

      {data.client_tracking_on === false && (
        <p className="live-flow-offload-note muted">
          24 h device totals need client tracking, which is off.{" "}
          <a
            href="/preferences?tab=schedules"
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              navigate("/preferences?tab=schedules");
            }}
          >
            Open Schedules
          </a>
        </p>
      )}

      {showOffloadNote && (
        <p className="live-flow-offload-note muted">
          Offloaded connections skip router byte counters after setup, so their sizes may read low.
        </p>
      )}

      <ConnectionMap
        countries={flowCountries(data)}
        accounting={data.accounting}
        blocked={blockedCodes}
        selected={selectedCountry}
        onSelect={onSelectCountry}
      />

      <CountryBlockPanel unlocked={geoBlockUnlocked} onBlocksChange={onBlocksChange} />

      <div className="live-flows-list">
        {devices.map((dev, idx) => {
          const key = liveFlowDeviceKey(dev, idx);
          const isOpen = expanded.has(key);
          const showIP = Boolean(dev.ip) && dev.name !== dev.ip;
          const top = (dev.top ?? []).slice(0, MAX_TOP_ROWS);
          const totalBytes = Math.max(0, dev.down_bytes) + Math.max(0, dev.up_bytes);

          return (
            <div className="live-flow-device" key={key}>
              <Button
                variant="tile"
                className="live-flow-device-btn"
                ariaExpanded={isOpen}
                onClick={() => onToggle(key)}
              >
                <span className="live-flow-device-row">
                  <span className="live-flow-device-ident">
                    <b className="live-flow-device-name">{dev.name || dev.ip}</b>
                    {showIP && <code className="live-flow-device-ip">{dev.ip}</code>}
                  </span>
                  <span className="live-flow-device-stats">
                    <span className="num">{formatConnectionCount(dev.connections)}</span>
                    {data.accounting && (
                      <>
                        <span className="num">Down {bytesText(Math.max(0, dev.down_bytes))}</span>
                        <span className="num">Up {bytesText(Math.max(0, dev.up_bytes))}</span>
                        <span className="live-flow-total num">{bytesText(totalBytes)} so far</span>
                      </>
                    )}
                    <span className="live-flow-chevron">
                      <Chevron open={isOpen} />
                    </span>
                  </span>
                </span>
              </Button>

              {isOpen && (
                <div className="live-flow-device-detail">
                  {dev.total_down_bytes !== undefined && dev.total_up_bytes !== undefined && (
                    <p className="live-flow-day-total num">
                      Last {dev.total_hours ?? 24} hours, all traffic: Down{" "}
                      {bytesText(Math.max(0, dev.total_down_bytes))} · Up{" "}
                      {bytesText(Math.max(0, dev.total_up_bytes))}
                    </p>
                  )}
                  {top.length === 0 ? (
                    <p className="muted">No destination rows for this device.</p>
                  ) : (
                    <div
                      className="ui-table-wrap live-flows-table-wrap"
                      tabIndex={0}
                      role="region"
                      aria-label={`Top connections for ${dev.name || dev.ip}`}
                    >
                      <Table className="ui-table live-flows-table">
                        <thead>
                          <tr>
                            <th scope="col">Destination</th>
                            <th scope="col">Service</th>
                            <th scope="col">Protocol</th>
                            {data.accounting && <th scope="col">Down</th>}
                            {data.accounting && <th scope="col">Up</th>}
                          </tr>
                        </thead>
                        <tbody>
                          {top.map((t, ti) => (
                            <tr key={`${t.dst}-${t.port}-${t.proto}-${ti}`}>
                              <td data-label="Destination">
                                {t.dst_name ? (
                                  <span className="live-flow-dst">
                                    <span className="live-flow-dst-name" title={t.dst_name}>
                                      {t.dst_name}
                                    </span>
                                    <code className="muted">{t.dst}</code>
                                  </span>
                                ) : (
                                  <code>{t.dst}</code>
                                )}
                                {t.count && t.count > 1 ? (
                                  <span className="muted"> · {t.count}×</span>
                                ) : null}
                              </td>
                              <td data-label="Service">{formatFlowService(t)}</td>
                              <td data-label="Protocol">
                                <span className="live-flow-proto">
                                  <span>{t.proto.toUpperCase()}</span>
                                  {t.offloaded && (
                                    <StatusPill tone="warn" dot={false}>
                                      Offloaded
                                    </StatusPill>
                                  )}
                                </span>
                              </td>
                              {data.accounting && (
                                <td data-label="Down" className="num">
                                  {bytesText(Math.max(0, t.down_bytes))}
                                </td>
                              )}
                              {data.accounting && (
                                <td data-label="Up" className="num">
                                  {bytesText(Math.max(0, t.up_bytes))}
                                </td>
                              )}
                            </tr>
                          ))}
                        </tbody>
                      </Table>
                    </div>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
