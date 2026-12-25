import { useEffect, useState } from "react";
import {
  Activity,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ArrowUpRight,
  ChartColumn,
  Settings2,
  ChevronRight,
  Download,
  History,
  Plus,
  QrCode,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Gauge,
  Network,
  Radar,
  Waypoints,
  Zap,
  Router,
  TriangleAlert,
  Wifi,
} from "lucide-react";
import { activityKind, activityParts, isFeedNoise } from "../activity";
import { apiJSON } from "../api";
import { activityKindIcon } from "./AuditLog";
import { LIVE_CONNECTIONS_PATH, navigate } from "../nav";
import { isApOnlyMode, routerKindOf } from "../networkMode";
import { useNetworkState, useSharedUsage } from "../networkState";
import type {
  AttentionItem,
  AuditEvent,
  DayScore,
  Device,
  DeviceSettingsSchema,
  MonitoringCheck,
  Role,
  SqmTunerState,
  WifiClient,
} from "../types";
import { bytesText, wanHours } from "./Usage";
import {
  Callout,
  ActivityFeed,
  Button,
  Card,
  Checkbox,
  Drawer,
  EmptyState,
  GuidedCard,
  Illustration,
  KpiTile,
  PageHeader,
  Sparkline,
  StatusPill,
  WidgetBoundary,
  timeAgo,
  Loading,
} from "./ui";
import ClaimCheckCard from "./ClaimCheckCard";
import FinishSetupCard from "./FinishSetupCard";
import HomeApOnlyCard from "./HomeApOnlyCard";
import HomeSpeedCard from "./HomeSpeedCard";
import SqmOfferCard from "./sqm/SqmOfferCard";
import { eligibleSqmRouter } from "./sqm/sqmHelpers";
import { canRunApSpeed } from "./apspeed/apSpeedHelpers";
import TidyUpCard from "./TidyUpCard";
import WelcomeFlow from "./WelcomeFlow";
import { WELCOME_KEY, shouldShowWelcome } from "../welcome";
import AttentionCard from "./attention/AttentionCard";
import type { useAttention } from "./attention/useAttention";
import RunbooksCard from "./runbooks/RunbooksCard";
import HomeHero from "./HomeHero";
import HomeConnectedDevices from "./HomeConnectedDevices";
import HomeInternetHealthCard from "./HomeInternetHealthCard";
import { type InternetHealth, internetState } from "./internetHealth";
import { useApi } from "../useApi";
import { can } from "../permissions";
import RouterSetupHomeCard from "./setup/RouterSetupHomeCard";
import MeshPendingHomeCard from "./mesh/MeshPendingHomeCard";
import { useUIPrefsContext } from "../useUIPrefs";
import SqmTunerCard, { type AppliedTunerChange } from "./sqm/SqmTunerCard";
import { hasActionableSuggestion, isSqmGateOpen } from "./sqm/sqmTunerHelpers";
import WifiQualityDrawer from "./WifiQualityDrawer";
import { mergeWifiAttentionItems, summarizeWifiQuality } from "./wifiQuality";

const HOME_CARDS = [
  { id: "needs", label: "Needs you" },
  { id: "devices", label: "Your devices" },
  { id: "finish", label: "Finish setting up" },
  { id: "claim", label: "A question" },
  { id: "tidy", label: "A leftover" },
  { id: "tiles", label: "Numbers" },
  { id: "do", label: "Do something" },
  { id: "activity", label: "Recent activity" },
  { id: "usage", label: "Network usage" },
];
import { DeviceArt, artKind } from "./ui/DeviceArt";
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
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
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
  onAddRouter,
  onPrepare,
  simple,
  attention,
  onReviewChanges,
  sqmTunerPreview,
  routerSetupUnlocked = false,
  onSetupRouter,
  initialWifiScores,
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
  onAddRouter?: (address?: string) => void;
  onPrepare: () => void;
  simple?: boolean;
  attention: ReturnType<typeof useAttention>;
  onReviewChanges: (d: Device) => void;
  sqmTunerPreview?: {
    gateOpen: boolean;
    state: SqmTunerState | null;
    lastApplied?: AppliedTunerChange | null;
  };
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (d: Device | null) => void;
  initialWifiScores?: DayScore[] | null;
}) {
  const networkState = useNetworkState().state;
  const apOnly = isApOnlyMode(networkState);
  const routerKind = routerKindOf(networkState);
  const routerDevice = devices.find((d) => d.role === "router" && d.has_key);
  // Viewers may not read the line history, so their Home leaves it out.
  const canHealth = can("get_internet_health");
  const health = useApi<InternetHealth>("/api/internet-health?range=24h", {
    enabled: canHealth,
    pollMs: 60_000,
    fallback: "Could not load Internet health",
  });
  const [tunerGateOpen, setTunerGateOpen] = useState(sqmTunerPreview?.gateOpen ?? false);
  const [tunerState, setTunerState] = useState<SqmTunerState | null>(
    sqmTunerPreview?.state ?? null,
  );
  const [homeLastApplied, setHomeLastApplied] = useState<AppliedTunerChange | null>(
    sqmTunerPreview?.lastApplied ?? null,
  );
  useEffect(() => {
    if (sqmTunerPreview !== undefined) return;
    if (role !== "admin" || apOnly || !routerDevice) {
      setTunerGateOpen(false);
      setTunerState(null);
      return;
    }
    const controller = new AbortController();
    void (async () => {
      try {
        const schema = await apiJSON<DeviceSettingsSchema>(
          "/api/config-schema",
          "GET",
          undefined,
          "Could not load settings menu",
          { signal: controller.signal },
        );
        if (!isSqmGateOpen(schema)) {
          setTunerGateOpen(false);
          setTunerState(null);
          return;
        }
        setTunerGateOpen(true);
        const tuner = await apiJSON<SqmTunerState>(
          `/api/devices/${encodeURIComponent(routerDevice.id)}/sqm/tuner`,
          "GET",
          undefined,
          "Could not load tuner suggestion",
          { signal: controller.signal },
        );
        setTunerState(tuner);
      } catch {
        /* dark gate or optional suggestion read never breaks Home */
      }
    })();
    return () => controller.abort();
  }, [role, apOnly, routerDevice?.id, sqmTunerPreview]);
  // Clients come from the shared snapshot (N6); null until it has loaded.
  const clients: WifiClient[] | null = networkState?.clients ?? null;
  const usage = useSharedUsage();
  const [helpOpen, setHelpOpen] = useState(false);
  const [qualityOpen, setQualityOpen] = useState(false);
  const [wifiScores, setWifiScores] = useState<DayScore[] | null>(initialWifiScores ?? null);
  const [showAll, setShowAll] = useState(false);
  const [welcome, setWelcome] = useState(false);
  const canSeeUsage = role === "admin" || role === "operator";
  useEffect(() => {
    if (initialWifiScores !== undefined) {
      setWifiScores(initialWifiScores);
      return;
    }
    if (!canSeeUsage || devices.length === 0) {
      setWifiScores(null);
      return;
    }
    const controller = new AbortController();
    apiJSON<DayScore[]>(
      "/api/wifi/score?days=14",
      "GET",
      undefined,
      "Could not load the Wi-Fi score",
      { signal: controller.signal },
    )
      .then((rows) => {
        setWifiScores(rows);
      })
      .catch(() => {
        /* optional read-only quality word never breaks Home */
      });
    return () => controller.abort();
  }, [canSeeUsage, devices.length, initialWifiScores]);
  const ui = useUIPrefsContext();
  const customize = !simple;
  const hiddenCards = new Set(customize ? ui.prefs.home_hidden : []);
  const cardOrder = customize
    ? [
        ...ui.prefs.home_order.filter((id) => HOME_CARDS.some((c) => c.id === id)),
        ...HOME_CARDS.map((c) => c.id).filter((id) => !ui.prefs.home_order.includes(id)),
      ]
    : HOME_CARDS.map((c) => c.id);
  const orderClass = (id: string) =>
    "home-order-" + Math.min(Math.max(cardOrder.indexOf(id), 0), 20);
  const cardClass = (base: string, id: string) =>
    base + " " + orderClass(id) + (hiddenCards.has(id) ? " home-hidden" : "");
  const moveCard = (id: string, dir: -1 | 1) => {
    const i = cardOrder.indexOf(id),
      j = i + dir;
    if (i < 0 || j < 0 || j >= cardOrder.length) return;
    const next = [...cardOrder];
    [next[i], next[j]] = [next[j], next[i]];
    return ui.setHomeOrder(next);
  };
  // The welcome flow opens once on a fresh database, for an administrator, after the first read.
  useEffect(() => {
    if (loading || devices.length > 0 || role !== "admin") return;
    let stored: string | null = null;
    try {
      stored = localStorage.getItem(WELCOME_KEY);
    } catch {
      return;
    }
    if (shouldShowWelcome({ role, deviceCount: devices.length, loading, stored })) setWelcome(true);
  }, [loading, devices.length, role]);

  const online = devices.filter((d) => d.status === "online").length;
  const offline = devices.filter((d) => d.status === "offline").length;
  const unchecked = devices.filter((d) => d.status === "unknown").length;
  const connectedClients = (clients ?? []).filter((c) => c.connected);
  const clientsNow = clients ? connectedClients.length : null;
  // The AP reports its band in the interface label ("HomeWiFi · 5 GHz"); split the live count on it.
  const fiveGhz = connectedClients.filter((c) =>
    /\b5\s*GHz\b/i.test(c.interface_label ?? ""),
  ).length;
  const twoGhz = connectedClients.filter((c) =>
    /\b2\.4\s*GHz\b/i.test(c.interface_label ?? ""),
  ).length;
  const bandSplit = fiveGhz + twoGhz > 0 ? `${fiveGhz} on 5 GHz · ${twoGhz} on 2.4 GHz` : "";
  const qualitySummary = summarizeWifiQuality(wifiScores);
  const serverHeroItems =
    attention.state.phase === "ready"
      ? attention.state.data.items.filter((i) => i.source !== "setup")
      : [];
  const heroItems = mergeWifiAttentionItems(serverHeroItems, qualitySummary);
  const attentionState =
    attention.state.phase === "ready"
      ? {
          ...attention.state,
          data: {
            ...attention.state.data,
            items: mergeWifiAttentionItems(attention.state.data.items, qualitySummary),
          },
        }
      : attention.state;
  function fixItem(item: AttentionItem) {
    const dev =
      item.source === "drift" ? devices.find((d) => d.id === item.devices?.[0]?.id) : undefined;
    if (dev) onReviewChanges(dev);
    else navigate(item.action.kind === "navigate" ? attentionPath(item) : item.action.path);
  }
  // The device an attention item is about, by id or (for advisor items) by name.
  function itemDevice(item: AttentionItem): Device | undefined {
    const first = item.devices?.[0];
    if (!first) return undefined;
    return devices.find((d) => (first.id ? d.id === first.id : d.name === first.name));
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
  const updatesReady = heroItems.filter((i) => i.source === "firmware");
  const firmwareCheck =
    attention.state.phase === "ready" ? (attention.state.data.firmware_check ?? "on") : "on";
  // Device ids the attention feed says have a firmware update ready, for the row pill.
  const updateReadyIds = new Set(
    updatesReady.flatMap((i) =>
      (i.devices ?? [])
        .map((d) => d.id || devices.find((x) => x.name === d.name)?.id)
        .filter((id): id is string => Boolean(id)),
    ),
  );
  const recent = audit
    .filter((e) => !isFeedNoise(e.action))
    .slice(0, 5)
    .map((e) => {
      const parts = activityParts(e, Object.fromEntries(devices.map((d) => [d.id, d.name])));
      return {
        id: e.id,
        icon: activityIcon(e.action),
        tone: activityKind(e.action),
        text: parts.subject ? (
          <>
            {parts.before} <b>{parts.subject}</b>
          </>
        ) : (
          parts.before
        ),
        time: timeAgo(e.created_at),
      };
    });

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
        {welcome ? (
          <WelcomeFlow role={role} onAdd={onAdd} onClose={() => setWelcome(false)} />
        ) : (
          <div className="home-empty">
            <Illustration name="setup" size={132} />
            <h2>Add your first device</h2>
            <p>
              OpenManage watches your OpenWrt routers and access points, keeps backups, and shows
              what needs your attention. Nothing on a device changes until you say so.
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
            {role === "admin" && routerSetupUnlocked && onSetupRouter && (
              <Button variant="secondary" onClick={() => onSetupRouter(null)}>
                Set up this router
              </Button>
            )}
          </div>
        )}
      </div>
    );

  return (
    <div className="home-page">
      {loadError && (
        <Callout tone="error" icon={<TriangleAlert size={16} />}>
          {loadError}
        </Callout>
      )}

      <HomeHero
        devices={devices}
        clientsNow={clientsNow}
        clientsBy={clientsBy}
        items={heroItems}
        loading={loading || attention.state.phase === "loading"}
        greeting={greeting() + ", " + username}
        apOnly={apOnly}
        routerKind={routerKind}
        wifiQualityWord={qualitySummary?.word ?? null}
        internet={canHealth ? internetState(health.data) : null}
        onFix={fixItem}
        onChecks={() => navigate("/checks")}
        onTroubleshoot={role === "admin" ? () => setHelpOpen(true) : undefined}
      />

      <div className="home-cols">
        <div className="home-col home-col-main">
          {apOnly && (
            <WidgetBoundary name="AP-only mode">
              <HomeApOnlyCard
                role={role}
                simple={simple}
                routerKind={routerKind}
                devices={devices}
                onAddRouter={onAddRouter ?? (() => navigate("/devices"))}
              />
            </WidgetBoundary>
          )}
          <WidgetBoundary name="Smooth internet offer">
            <SqmOfferCard
              role={role}
              devices={devices}
              networkState={networkState}
              variant="home"
            />
          </WidgetBoundary>
          {tunerGateOpen &&
            role === "admin" &&
            routerDevice &&
            (hasActionableSuggestion(tunerState?.suggestion) || Boolean(homeLastApplied)) && (
              <WidgetBoundary name="Smooth internet limit">
                <SqmTunerCard
                  device={routerDevice}
                  role={role}
                  variant="home"
                  sqmUnlocked={tunerGateOpen}
                  initialState={tunerState}
                  initialLastApplied={homeLastApplied}
                  onStateChange={setTunerState}
                  onLastAppliedChange={setHomeLastApplied}
                  onOpenSettings={() =>
                    navigate(`/settings/${encodeURIComponent(routerDevice.id)}?page=sqm`)
                  }
                />
              </WidgetBoundary>
            )}
          {role === "admin" && routerSetupUnlocked && onSetupRouter && (
            <WidgetBoundary name="Router setup">
              <div className="home-widget">
                <RouterSetupHomeCard
                  role={role}
                  unlocked={routerSetupUnlocked}
                  devices={devices}
                  onStart={onSetupRouter}
                />
              </div>
            </WidgetBoundary>
          )}
          <WidgetBoundary name="Mesh setup">
            <MeshPendingHomeCard />
          </WidgetBoundary>
          <div className={cardClass("home-needs home-o-needs", "needs")}>
            <div className="home-needs-main">
              {simple && !showAll && heroItems.length > 0 ? (
                <GuidedCard
                  warm
                  dots="top"
                  label={(i, n) => (
                    <>
                      Needs you · {i + 1} of {n}
                    </>
                  )}
                  items={heroItems.map((item) => {
                    const dev = itemDevice(item);
                    const devicePath = dev ? "/devices/" + dev.id : "";
                    const primaryPath =
                      item.action.kind === "navigate" ? attentionPath(item) : item.action.path;
                    return {
                      id: item.key,
                      title: item.title,
                      body: <p>{item.detail}</p>,
                      primary: { label: item.action.label || "Open", onClick: () => fixItem(item) },
                      secondary:
                        dev && primaryPath !== devicePath
                          ? { label: "Open device", onClick: () => navigate(devicePath) }
                          : undefined,
                      art: dev ? (
                        <DeviceArt
                          kind={artKind(dev.role, dev.model)}
                          state={
                            dev.status === "offline"
                              ? "offline"
                              : dev.config_drift
                                ? "attention"
                                : "online"
                          }
                          size={88}
                          label={dev.name}
                        />
                      ) : undefined,
                    };
                  })}
                  next={(_item, i, n) => {
                    const upcoming = heroItems[(i + 1) % n];
                    if (n < 2 || !upcoming) return null;
                    return {
                      title: upcoming.title,
                      label: "See both",
                      onClick: () => setShowAll(true),
                    };
                  }}
                  seeAll={
                    heroItems.length > 2
                      ? {
                          label: "See all " + heroItems.length,
                          onClick: () => setShowAll(true),
                        }
                      : undefined
                  }
                />
              ) : (
                <WidgetBoundary name="Needs you">
                  <AttentionCard
                    state={attentionState}
                    role={role}
                    devices={devices}
                    onReload={() => attention.reload(true)}
                    onDismiss={attention.dismiss}
                    onRestore={attention.restore}
                    onReviewChanges={onReviewChanges}
                  />
                </WidgetBoundary>
              )}
            </div>
          </div>

          <WidgetBoundary name="Connected devices">
            <HomeConnectedDevices clients={clients} devices={devices} loading={loading} />
          </WidgetBoundary>
          <WidgetBoundary name="Your devices">
            <Card
              className={cardClass("home-o-devices", "devices")}
              icon={<Router size={16} />}
              tone="indigo"
              title="Your devices"
              action={
                <a href="/devices" className="ui-card-link" onClick={go("/devices")}>
                  All devices <ArrowUpRight size={14} />
                </a>
              }
            >
              {devices.length === 0 ? (
                <p className="muted">{loading ? <Loading /> : "No devices yet."}</p>
              ) : (
                <ul className="home-devlist">
                  {devices.map((d) => (
                    <li key={d.id}>
                      <a href={"/devices/" + d.id} onClick={go("/devices/" + d.id)}>
                        <span className="home-dev-art">
                          <DeviceArt
                            kind={artKind(d.role, d.model)}
                            state={
                              d.status === "offline"
                                ? "offline"
                                : d.status === "online" && !d.config_drift
                                  ? "online"
                                  : "attention"
                            }
                            size={40}
                          />
                        </span>
                        <span className="home-dev-name">
                          <b title={d.name}>{d.name}</b>
                          <small title={d.model || undefined}>
                            {d.model || (d.role === "router" ? "Router" : "Access point")}
                          </small>
                        </span>
                        <span className="home-dev-meta">
                          {d.status === "offline"
                            ? "Last seen " + timeAgo(d.last_seen_at)
                            : clients
                              ? (clientsBy[d.id] ?? 0) +
                                (clientsBy[d.id] === 1 ? " client" : " clients")
                              : ""}
                        </span>
                        {d.status === "offline" ? (
                          <StatusPill tone="bad">Offline</StatusPill>
                        ) : d.config_drift ? (
                          <StatusPill tone="warn">Changed outside</StatusPill>
                        ) : updateReadyIds.has(d.id) ? (
                          <StatusPill tone="info">Update ready</StatusPill>
                        ) : (
                          <StatusPill tone={statusTone[d.status]}>
                            {statusText[d.status]}
                          </StatusPill>
                        )}
                        <ChevronRight size={16} aria-hidden />
                      </a>
                    </li>
                  ))}
                </ul>
              )}
            </Card>
          </WidgetBoundary>

          <WidgetBoundary name="Finish setting up">
            <div className={cardClass("home-widget", "finish")}>
              <FinishSetupCard role={role} />
            </div>
          </WidgetBoundary>

          <WidgetBoundary name="A question">
            <div className={cardClass("home-widget", "claim")}>
              <ClaimCheckCard role={role} />
            </div>
          </WidgetBoundary>

          <WidgetBoundary name="A leftover">
            <div className={cardClass("home-widget", "tidy")}>
              <TidyUpCard role={role} />
            </div>
          </WidgetBoundary>
        </div>

        <div className="home-col home-col-side">
          <WidgetBoundary name="Home summary">
            <div className={cardClass("ui-home-kpis home-o-tiles", "tiles")}>
              <KpiTile
                label="Online"
                value={
                  <>
                    {loading || loadError ? "-" : online}
                    <span className="ui-kpi-sub"> / {devices.length}</span>
                  </>
                }
                icon={<Router size={18} />}
                tone="green"
                footer={
                  offline ? (
                    <StatusPill tone="bad">
                      {devices.find((d) => d.status === "offline")?.name ?? offline + " offline"}
                    </StatusPill>
                  ) : unchecked ? (
                    <StatusPill tone="mute">{unchecked + " not checked"}</StatusPill>
                  ) : (
                    <StatusPill tone="ok">All reachable</StatusPill>
                  )
                }
              />
              <KpiTile
                label="Wi-Fi clients"
                value={clientsNow === null ? "-" : clientsNow}
                icon={<Smartphone size={18} />}
                tone="violet"
                footer={
                  qualitySummary ? (
                    <div className="home-wifi-kpi-foot">
                      <span>
                        {clientsNow === null
                          ? "Client tracking is off"
                          : bandSplit || "Connected to your access points"}
                      </span>
                      <div className="home-wifi-quality-row">
                        <StatusPill tone={qualitySummary.tone}>
                          Wi-Fi: {qualitySummary.label}
                        </StatusPill>
                        {!simple && (
                          <Button
                            size="sm"
                            variant="ghost"
                            ariaHasPopup="dialog"
                            onClick={() => setQualityOpen(true)}
                          >
                            Why?
                          </Button>
                        )}
                      </div>
                      {qualitySummary.partial && (
                        <span className="home-wifi-quality-note">
                          Based on coverage and stability
                        </span>
                      )}
                      {simple && qualitySummary.word === "fair" && qualitySummary.cause && (
                        <span className="home-wifi-quality-note">{qualitySummary.cause}</span>
                      )}
                    </div>
                  ) : (
                    <span>
                      {clientsNow === null
                        ? "Client tracking is off"
                        : bandSplit || "Connected to your access points"}
                    </span>
                  )
                }
              />
              {hasUsage && (
                <KpiTile
                  label="Data today"
                  value={<>{bytesText(todayRx + todayTx)}</>}
                  icon={<ArrowUpDown size={18} />}
                  tone="teal"
                  footer={<Sparkline values={today.map((d) => d.rx + d.tx)} />}
                />
              )}
              <KpiTile
                label="Updates"
                value={
                  loading || attention.state.phase !== "ready"
                    ? "-"
                    : updatesReady.length
                      ? updatesReady.length + " ready"
                      : firmwareCheck === "on"
                        ? "None"
                        : "Not checked"
                }
                icon={<Download size={18} />}
                tone="orange"
                footer={
                  <span>
                    {updatesReady[0]?.devices?.[0]?.name
                      ? updatesReady[0].devices[0].name
                      : firmwareCheck === "off"
                        ? "Update checks are off"
                        : firmwareCheck === "failed"
                          ? "Could not check for updates"
                          : devices.some((d) => !d.firmware)
                            ? "Not every device has been checked"
                            : devices.some((d) => /\bSNAPSHOT\b/.test(d.firmware))
                              ? "Snapshot builds are not checked"
                              : "Everything is up to date"}
                  </span>
                }
              />
            </div>
          </WidgetBoundary>

          {canHealth && (
            <WidgetBoundary name="Internet health">
              <HomeInternetHealthCard
                simple={Boolean(simple)}
                data={health.data}
                loading={health.loading}
                error={health.error}
              />
            </WidgetBoundary>
          )}

          {role === "admin" && !apOnly && (
            <WidgetBoundary name="Internet speed">
              <HomeSpeedCard
                role={role}
                devices={devices}
                networkState={networkState}
                simple={Boolean(simple)}
              />
            </WidgetBoundary>
          )}

          <Card
            className={cardClass("home-o-do", "do")}
            icon={<Zap size={16} />}
            tone="indigo"
            title="Do something"
          >
            <div className="home-actions">
              <Button
                variant="tile"
                className="home-action-tile"
                icon={
                  <span className="ui-tile ui-tile-blue">
                    <Plus size={16} />
                  </span>
                }
                onClick={onAdd}
              >
                Add a device
              </Button>
              <Button
                variant="tile"
                className="home-action-tile"
                icon={
                  <span className="ui-tile ui-tile-amber">
                    <QrCode size={16} />
                  </span>
                }
                onClick={() => navigate("/guest-wifi")}
              >
                Share guest Wi-Fi
              </Button>
              {(role === "admin" || role === "operator") && (
                <Button
                  variant="tile"
                  className="home-action-tile"
                  icon={
                    <span className="ui-tile ui-tile-violet">
                      <Wifi size={16} />
                    </span>
                  }
                  onClick={() => navigate("/wifi?tab=roaming")}
                >
                  Make Wi-Fi better
                </Button>
              )}
              <Button
                variant="tile"
                className="home-action-tile"
                icon={
                  <span className="ui-tile ui-tile-green">
                    <ShieldCheck size={16} />
                  </span>
                }
                onClick={() => navigate("/backups")}
              >
                Back up a device
              </Button>
            </div>
          </Card>

          <Card
            className={cardClass("home-o-activity", "activity")}
            icon={<History size={16} />}
            tone="violet"
            title="Recent activity"
            action={
              <a href="/activity" className="ui-card-link" onClick={go("/activity")}>
                All
              </a>
            }
          >
            {audit.length === 0 ? (
              <EmptyState picture="activity" tone="violet" title="Nothing has happened yet." />
            ) : (
              <ActivityFeed items={recent} />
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

      {(role === "admin" || role === "operator") && devices.length > 0 && (
        <WidgetBoundary name="More you can do">
          <Card
            className="home-widget home-features"
            icon={<Sparkles size={16} />}
            tone="violet"
            title="More you can do"
            subtitle="Tools that are easy to miss."
          >
            <div className="home-feature-grid">
              {[
                {
                  term: simple ? "Keep calls & video smooth" : "SQM (smart queue)",
                  tone: "cyan",
                  icon: <Zap size={18} />,
                  text: "Keeps calls and video smooth when the Internet line is busy.",
                  go: () => {
                    // The router that can take it now: online and enrolled, else any router.
                    const r =
                      eligibleSqmRouter(role, devices, networkState) ??
                      devices.find((d) => d.role === "router");
                    navigate(r ? "/settings/" + r.id + "?page=sqm" : "/settings");
                  },
                },
                {
                  term: "Mesh",
                  tone: "violet",
                  icon: <Waypoints size={18} />,
                  text: "Join an access point over Wi-Fi when no cable reaches.",
                  go: onAdd,
                },
                {
                  term: "AP speed test",
                  tone: "orange",
                  icon: <Gauge size={18} />,
                  text: "Test the speed between two access points.",
                  go: () => {
                    // A device that can run it now (online, enrolled, with a peer), else any AP.
                    const ap =
                      devices.find(
                        (d) => d.role === "access_point" && canRunApSpeed(role, d, devices),
                      ) ??
                      devices.find((d) => canRunApSpeed(role, d, devices)) ??
                      devices.find((d) => d.role === "access_point");
                    navigate(ap ? "/devices/" + ap.id + "?focus=ap-speed" : "/devices");
                  },
                },
                ...(!simple
                  ? [
                      {
                        term: "DFS channels",
                        tone: "teal" as const,
                        icon: <Radar size={18} />,
                        text: "Use the less crowded 5 GHz channels, with radar checks built in.",
                        go: () => navigate("/wifi?tab=channels"),
                      },
                    ]
                  : []),
                ...(devices.some((d) => d.role === "router")
                  ? [
                      {
                        term: simple
                          ? "Separate guest & smart-home networks"
                          : "VLANs, IoT and mDNS",
                        tone: "indigo",
                        icon: <Network size={18} />,
                        text: "Keep smart-home gear and guests on their own network, and let casting still work.",
                        go: () => navigate("/network/plan"),
                      },
                    ]
                  : []),
                ...(role === "admin"
                  ? [
                      {
                        term: "Guest Wi-Fi bot",
                        tone: "pink",
                        icon: <QrCode size={18} />,
                        text: "Send a guest Wi-Fi QR from Telegram or Discord.",
                        go: () => navigate("/preferences?tab=notifications&focus=guest-bot"),
                      },
                    ]
                  : []),
                {
                  term: "Live connections",
                  tone: "ok",
                  icon: <Activity size={18} />,
                  text: "See what is talking to the Internet right now.",
                  go: () => navigate(LIVE_CONNECTIONS_PATH),
                },
              ].map((f) => (
                <Button
                  key={f.term}
                  variant="tile"
                  className={"home-feature-tile home-feature-" + f.tone}
                  onClick={f.go}
                >
                  <span className="home-feature-chip" aria-hidden="true">
                    {f.icon}
                  </span>
                  <span className="home-feature-term">{f.term}</span>
                  <span className="home-feature-text">{f.text}</span>
                </Button>
              ))}
            </div>
          </Card>
        </WidgetBoundary>
      )}

      {/* Under the two columns, so the kept usage chart never makes either column taller. */}
      <WidgetBoundary name="Network usage">
        <Card
          className={cardClass("home-usage", "usage")}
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
              picture="usage"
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
      </WidgetBoundary>

      {/* Expert only, folded by default: arranging Home is rare, so it stays out of the way. */}
      {customize && (
        <Card
          className="home-customize"
          collapsible={{ id: "home-customize" }}
          icon={<Settings2 size={16} />}
          tone="gray"
          title="Customize Home"
          subtitle="Order and hide the cards on this page."
        >
          <div className="home-customize-list">
            {cardOrder.map((id, i) => {
              const card = HOME_CARDS.find((c) => c.id === id);
              if (!card) return null;
              return (
                <div className="home-customize-row" key={id}>
                  <span className="home-customize-label">{card.label}</span>
                  <div className="home-customize-actions">
                    <Button
                      variant="icon"
                      size="sm"
                      ariaLabel={"Move " + card.label + " up"}
                      title="Move up"
                      disabled={i === 0}
                      icon={<ArrowUp size={14} />}
                      onClick={() => moveCard(id, -1)}
                    />
                    <Button
                      variant="icon"
                      size="sm"
                      ariaLabel={"Move " + card.label + " down"}
                      title="Move down"
                      disabled={i === cardOrder.length - 1}
                      icon={<ArrowDown size={14} />}
                      onClick={() => moveCard(id, 1)}
                    />
                    <Checkbox
                      checked={hiddenCards.has(id)}
                      onChange={() => void ui.toggleHomeHidden(id)}
                      label="Hide"
                    />
                  </div>
                </div>
              );
            })}
          </div>
        </Card>
      )}

      {helpOpen && (
        <Drawer title="Something's wrong?" onClose={() => setHelpOpen(false)}>
          <WidgetBoundary name="Something's wrong">
            <RunbooksCard />
          </WidgetBoundary>
        </Drawer>
      )}
      {qualityOpen && !simple && qualitySummary && (
        <WifiQualityDrawer summary={qualitySummary} onClose={() => setQualityOpen(false)} />
      )}
    </div>
  );
}

function activityIcon(action: string) {
  return activityKindIcon[activityKind(action)];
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
