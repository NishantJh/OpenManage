import { useEffect, useState } from "react";
import {
  Activity,
  ArrowUpRight,
  ChartColumn,
  ChevronRight,
  Download,
  History,
  Plus,
  RefreshCw,
  Router,
  TriangleAlert,
  Users,
  Wifi,
} from "lucide-react";
import { apiJSON } from "../api";
import { activityText } from "../activity";
import { navigate } from "../nav";
import type {
  AttentionItem,
  AuditEvent,
  Device,
  MonitoringCheck,
  Role,
  UsageView,
  WifiClient,
} from "../types";
import { bytesText, wanHours } from "./Usage";
import {
  ActivityFeed,
  Button,
  Card,
  DataTable,
  Drawer,
  EmptyState,
  GuidedCard,
  Illustration,
  KpiTile,
  PageHeader,
  StatusPill,
  WidgetBoundary,
  timeAgo,
} from "./ui";
import ClaimCheckCard from "./ClaimCheckCard";
import FinishSetupCard from "./FinishSetupCard";
import TidyUpCard from "./TidyUpCard";
import AttentionCard from "./attention/AttentionCard";
import type { useAttention } from "./attention/useAttention";
import RunbooksCard from "./runbooks/RunbooksCard";
import HomeHero from "./HomeHero";
import { attentionPath } from "../attentionTarget";

const statusText: Record<Device["status"], string> = {
  online: "Online",
  offline: "Offline",
  degraded: "Degraded",
  unknown: "Not checked yet",
};
const statusTone: Record<Device["status"], "ok" | "bad" | "warn" | "mute"> = {
  online: "ok",
  offline: "bad",
  degraded: "warn",
  unknown: "mute",
};

function greeting() {
  const h = new Date().getHours();
  return h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening";
}
function go(path: string) {
  return (e: React.MouseEvent) => {
    e.preventDefault();
    navigate(path);
  };
}

export default function Home({
  username,
  role,
  devices,
  monitoring,
  history,
  audit,
  loading,
  loadError,
  onAdd,
  onPrepare,
  simple,
  attention,
  onReviewChanges,
}: {
  username: string;
  role: Role;
  devices: Device[];
  monitoring: boolean;
  history: MonitoringCheck[];
  audit: AuditEvent[];
  loading: boolean;
  loadError?: string;
  onAdd: () => void;
  onPrepare: () => void;
  simple?: boolean;
  attention: ReturnType<typeof useAttention>;
  onReviewChanges: (d: Device) => void;
}) {
  const [clients, setClients] = useState<WifiClient[] | null>(null);
  const [usage, setUsage] = useState<UsageView | null>(null);
  const [helpOpen, setHelpOpen] = useState(false);
  const canSeeUsage = role === "admin" || role === "operator";
  useEffect(() => {
    let live = true;
    void (async () => {
      try {
        const list = await apiJSON<WifiClient[]>(
          "/api/wifi-clients",
          "GET",
          undefined,
          "Could not load clients",
        );
        if (live) setClients(list);
      } catch {
        /* the home page still works without client data */
      }
      if (!canSeeUsage) return;
      try {
        const view = await apiJSON<UsageView>(
          "/api/usage?hours=24",
          "GET",
          undefined,
          "Could not load usage",
        );
        if (live) setUsage(view);
      } catch {
        /* usage is optional */
      }
    })();
    return () => {
      live = false;
    };
  }, [canSeeUsage]);

  const online = devices.filter((d) => d.status === "online").length;
  const offline = devices.filter((d) => d.status === "offline").length;
  const routers = devices.filter((d) => d.role === "router").length;
  const clientsNow = clients?.filter((c) => c.connected).length ?? null;
  const attentionCount =
    attention.state.phase === "ready"
      ? attention.state.data.items.filter((i) => i.source !== "setup").length
      : null;
  const attentionSubtitle =
    attentionCount === null
      ? ""
      : attentionCount
        ? ` ${attentionCount} ${attentionCount === 1 ? "thing needs" : "things need"} you.`
        : " Nothing needs you.";
  const heroItems =
    attention.state.phase === "ready"
      ? attention.state.data.items.filter((i) => i.source !== "setup")
      : [];
  function fixItem(item: AttentionItem) {
    const dev =
      item.source === "drift" ? devices.find((d) => d.id === item.devices?.[0]?.id) : undefined;
    if (dev) onReviewChanges(dev);
    else navigate(item.action.kind === "navigate" ? attentionPath(item) : item.action.path);
  }
  const clientsBy: Record<string, number> = {};
  for (const c of clients ?? [])
    if (c.connected) clientsBy[c.device_id] = (clientsBy[c.device_id] ?? 0) + 1;
  const wan = usage ? wanHours(usage.interfaces, 24) : [];
  const midnight = new Date();
  midnight.setHours(0, 0, 0, 0);
  const today = wan.filter((d) => d.t >= midnight.getTime());
  const todayRx = today.reduce((s, d) => s + d.rx, 0),
    todayTx = today.reduce((s, d) => s + d.tx, 0);
  const hasUsage = Boolean(usage?.enabled && wan.some((d) => d.rx > 0 || d.tx > 0));
  const last = history[0];

  if (!loading && devices.length === 0)
    return (
      <div>
        <PageHeader
          icon={<Router size={22} />}
          tone="blue"
          title={greeting() + ", " + username}
          subtitle="Add your first device to start watching your network."
          actions={
            <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
              Add device
            </Button>
          }
        />
        <div className="home-empty">
          <Illustration name="setup" size={132} />
          <h2>Add your first device</h2>
          <p>
            OpenManage watches your OpenWrt routers and access points, keeps backups, and shows what
            needs your attention. Nothing on a device changes until you say so.
          </p>
          <ol className="home-empty-steps">
            <li>Add a device. OpenManage only reads from it.</li>
            <li>See its health, Wi-Fi and backups in one place.</li>
            <li>Change settings later, one guided step at a time.</li>
          </ol>
          <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
            Add device
          </Button>
          {role === "admin" && (
            <Button variant="link" onClick={onPrepare}>
              Brand-new device out of the box? Prepare it first
            </Button>
          )}
        </div>
      </div>
    );

  return (
    <div>
      <PageHeader
        icon={<Router size={22} />}
        tone="blue"
        title="Home"
        subtitle={
          loading || loadError
            ? "Loading your network."
            : devices.length +
              " devices, " +
              (clientsNow ?? 0) +
              " Wi-Fi clients." +
              attentionSubtitle
        }
        actions={
          <>
            {(role === "admin" || role === "operator") && (
              <Button icon={<Wifi size={16} />} onClick={() => navigate("/wifi?tab=roaming")}>
                Make Wi-Fi better
              </Button>
            )}
            <Button icon={<RefreshCw size={16} />} onClick={() => navigate("/checks")}>
              Checks
            </Button>
            <Button variant="primary" icon={<Plus size={16} />} onClick={onAdd}>
              Add device
            </Button>
          </>
        }
      />

      {loadError && (
        <div className="error">
          <TriangleAlert size={16} />
          {loadError}
        </div>
      )}

      <HomeHero
        devices={devices}
        clientsNow={clientsNow}
        clientsBy={clientsBy}
        items={heroItems}
        loading={loading || attention.state.phase === "loading"}
        greeting={greeting() + ", " + username}
        onFix={fixItem}
        onChecks={() => navigate("/checks")}
        onTroubleshoot={role === "admin" ? () => setHelpOpen(true) : undefined}
      />

      <div className="ui-home-kpis">
        <KpiTile
          hero
          label="Devices"
          value={loading || loadError ? "-" : devices.length}
          icon={<Router size={18} />}
          footer={
            <span>
              {routers} main, {Math.max(0, devices.length - routers)} access points
            </span>
          }
        />
        <KpiTile
          label="Online"
          value={
            <>
              {loading || loadError ? "-" : online}
              <span className="ui-kpi-sub"> / {devices.length}</span>
            </>
          }
          icon={<Wifi size={18} />}
          tone="green"
          footer={
            offline ? (
              <StatusPill tone="bad">
                {devices.find((d) => d.status === "offline")?.name ?? offline + " offline"}
              </StatusPill>
            ) : (
              <StatusPill tone="ok">All reachable</StatusPill>
            )
          }
        />
        <KpiTile
          label="Wi-Fi clients"
          value={clientsNow === null ? "-" : clientsNow}
          icon={<Users size={18} />}
          tone="violet"
          footer={
            <span>
              {clientsNow === null ? "Client tracking is off" : "Connected to your access points"}
            </span>
          }
        />
        {hasUsage && (
          <KpiTile
            label="Data today"
            value={<>{bytesText(todayRx + todayTx)}</>}
            icon={<ChartColumn size={18} />}
            tone="teal"
            footer={
              <span>
                <Download size={11} /> {bytesText(todayRx)} · {bytesText(todayTx)} up
              </span>
            }
          />
        )}
      </div>

      <div className="ui-home-split">
        <Card
          icon={<ChartColumn size={16} />}
          tone="cyan"
          title="Network usage"
          subtitle="All devices, last 24 hours"
          action={
            <Button size="sm" variant="ghost" onClick={() => navigate("/usage")}>
              Open Usage <ArrowUpRight size={14} />
            </Button>
          }
        >
          {hasUsage ? (
            <>
              <div className="ui-home-chart">
                <AreaLine values={wan.map((d) => d.rx + d.tx)} />
              </div>
              <div className="ui-home-legend">
                <StatusPill tone="info">Download</StatusPill>
                <StatusPill tone="ok">Upload</StatusPill>
                <span>
                  Peak {bytesText(Math.max(...wan.map((d) => d.rx + d.tx), 0))} in one hour
                </span>
              </div>
            </>
          ) : (
            <EmptyState
              icon={<ChartColumn size={20} />}
              tone="cyan"
              title={
                canSeeUsage
                  ? "Usage tracking is off. Turn it on to see traffic for your network."
                  : "An administrator can turn on usage tracking."
              }
              action={
                canSeeUsage ? (
                  <Button onClick={() => navigate("/usage")}>Open Usage</Button>
                ) : undefined
              }
            />
          )}
        </Card>

        <WidgetBoundary name="Finish setting up">
          <FinishSetupCard role={role} />
        </WidgetBoundary>

        <WidgetBoundary name="A question">
          <ClaimCheckCard role={role} />
        </WidgetBoundary>

        <WidgetBoundary name="A leftover">
          <TidyUpCard role={role} />
        </WidgetBoundary>

        {simple && heroItems.length > 0 && (
          <GuidedCard
            items={heroItems.map((item) => ({
              id: item.key,
              title: item.title,
              body: <p>{item.detail}</p>,
              primary: { label: item.action.label || "Open", onClick: () => fixItem(item) },
            }))}
          />
        )}

        <WidgetBoundary name="Needs you">
          <AttentionCard
            state={attention.state}
            role={role}
            devices={devices}
            onReload={() => void attention.reload()}
            onDismiss={attention.dismiss}
            onRestore={attention.restore}
            onReviewChanges={onReviewChanges}
          />
        </WidgetBoundary>
      </div>

      {helpOpen && (
        <Drawer title="Something's wrong?" onClose={() => setHelpOpen(false)}>
          <WidgetBoundary name="Something's wrong">
            <RunbooksCard />
          </WidgetBoundary>
        </Drawer>
      )}

      <div className="ui-home-split">
        <Card
          icon={<Router size={16} />}
          tone="indigo"
          title="Your devices"
          subtitle="Click a device to manage it"
          action={
            <a href="/devices" className="ui-card-link" onClick={go("/devices")}>
              All devices <ArrowUpRight size={14} />
            </a>
          }
        >
          <DataTable
            rows={devices}
            rowKey={(d) => d.id}
            onRowClick={(d) => navigate("/devices/" + d.id)}
            empty={loading ? "Loading..." : "No devices yet."}
            columns={[
              {
                key: "device",
                label: "Device",
                render: (d) => (
                  <div className="ui-home-device">
                    <span
                      className={
                        "ui-tile " + (d.role === "router" ? "ui-tile-blue" : "ui-tile-violet")
                      }
                    >
                      {d.role === "router" ? <Router size={16} /> : <Wifi size={16} />}
                    </span>
                    <span>
                      <b>{d.name}</b>
                      <small>{d.model || (d.role === "router" ? "Router" : "Access point")}</small>
                    </span>
                  </div>
                ),
              },
              {
                key: "status",
                label: "Status",
                render: (d) =>
                  d.config_drift ? (
                    <StatusPill tone="warn">Changed</StatusPill>
                  ) : (
                    <StatusPill tone={statusTone[d.status]}>{statusText[d.status]}</StatusPill>
                  ),
              },
              {
                key: "clients",
                label: "Clients",
                className: "num",
                render: (d) =>
                  clients ? clients.filter((c) => c.device_id === d.id && c.connected).length : "-",
              },
              {
                key: "firmware",
                label: "Firmware",
                className: "mono",
                render: (d) => d.firmware || "-",
              },
              { key: "open", label: "", render: () => <ChevronRight size={16} /> },
            ]}
          />
        </Card>

        <Card
          icon={<History size={16} />}
          tone="violet"
          title="Recent activity"
          subtitle="Who did what"
          action={
            <a href="/activity" className="ui-card-link" onClick={go("/activity")}>
              All
            </a>
          }
        >
          {audit.length === 0 ? (
            <EmptyState
              icon={<History size={20} />}
              tone="violet"
              title="Nothing has happened yet."
            />
          ) : (
            <ActivityFeed
              items={audit.slice(0, 5).map((e) => ({
                id: e.id,
                avatar: e.username.slice(0, 2).toUpperCase(),
                text: activityText(e, Object.fromEntries(devices.map((d) => [d.id, d.name]))),
                time: timeAgo(e.created_at),
              }))}
            />
          )}
          {last && monitoring && (
            <p className="ui-home-note">
              <Activity size={13} /> Last check: {last.device_name} was {last.status}{" "}
              {timeAgo(last.finished_at)}.
            </p>
          )}
        </Card>
      </div>
    </div>
  );
}

function AreaLine({ values }: { values: number[] }) {
  const w = 640,
    h = 170,
    max = Math.max(1, ...values),
    points =
      values.length > 1
        ? values.map(
            (v, i) => [(i / (values.length - 1)) * w, h - (v / max) * (h - 20) - 10] as const,
          )
        : [[0, h - 10] as const];
  const line = points
    .map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`)
    .join(" ");
  return (
    <svg
      viewBox={`0 0 ${w} ${h}`}
      preserveAspectRatio="none"
      role="img"
      aria-label="Network usage, last 24 hours"
    >
      <defs>
        <linearGradient id="home-area" x1="0" x2="0" y1="0" y2="1">
          <stop offset="0" stopColor="var(--primary)" stopOpacity=".22" />
          <stop offset="1" stopColor="var(--primary)" stopOpacity="0" />
        </linearGradient>
      </defs>
      <g stroke="var(--line)" strokeDasharray="3 4">
        <line x1="0" x2={w} y1="20" y2="20" />
        <line x1="0" x2={w} y1="70" y2="70" />
        <line x1="0" x2={w} y1="120" y2="120" />
        <line x1="0" x2={w} y1="165" y2="165" />
      </g>
      <path d={`${line} L${w} ${h} L0 ${h} Z`} fill="url(#home-area)" />
      <path d={line} fill="none" stroke="var(--primary)" strokeWidth="2.5" />
    </svg>
  );
}
