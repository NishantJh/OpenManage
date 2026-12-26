import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { FormEvent } from "react";
import {
  Copy,
  Flame,
  Network,
  Package,
  Router,
  SlidersHorizontal,
  Wifi,
  Wrench,
} from "lucide-react";
import { apiJSON } from "../api";
import type {
  AutoChannelSettings,
  AutoChannelStatus,
  ConfigChangeBatchRecord,
  Device,
  DeviceSettings,
  DeviceSettingsSchema,
  PendingSectionOp,
} from "../types";
import { deviceTabPath, navigate } from "../nav";
import TemplateCopy from "./TemplateCopy";
import WatchcatCard from "./WatchcatCard";
import ScheduledTasksCard from "./ScheduledTasksCard";
import StartupCard from "./StartupCard";
import IGMPSnoopingCard from "./IGMPSnoopingCard";
import DeviceAccessCard from "./DeviceAccessCard";
import TrustedCertCard from "./TrustedCertCard";
import FasterRoutingCard from "./FasterRoutingCard";
import SqmOfferCard from "./sqm/SqmOfferCard";
import SqmTunerCard from "./sqm/SqmTunerCard";
import { currentUploadFromSettings, isSqmGateOpen } from "./sqm/sqmTunerHelpers";
import {
  Loading,
  BasketBar,
  Button,
  Callout,
  Checkbox,
  FieldRow,
  PHONE_QUERY,
  RefreshButton,
  SearchInput,
  Segmented,
  Select,
  shortTime,
  useAutoClear,
  useMediaQuery,
  Chevron,
  FineTune,
} from "./ui";
import { normalizeTimezone } from "../timezone";
import { sourceWords } from "../stateRefresh";
import {
  catalogGroupName,
  fieldHelp,
  fieldLabel,
  filterCatalog,
  orderCatalog,
  panelSections,
  sectionHasContent,
  sectionLabel,
} from "./deviceSettingsCatalog";
import SettingInput from "../settings/SettingInput";
import SectionList from "../settings/SectionList";
import { fieldNames, isFine, sectionNames } from "../settings/fineTune";
import { offFeatures, SETTINGS_PAGE_FEATURE } from "./hubs/offFeatures";
import SimpleNetworkCards from "../settings/SimpleNetworkCards";
import WanConnectionView from "../settings/WanConnectionView";
import Ipv6FocusView from "../settings/Ipv6FocusView";
import DdnsFocusView from "../settings/DdnsFocusView";
import OpenPortCard from "../settings/OpenPortCard";
import { lineNames, lineOrder, wanLines } from "../settings/dualWanModel";
import DualWanCard from "../settings/DualWanCard";
import DeviceSecretsCard from "./DeviceSecretsCard";
import WireGuardToolCard from "./WireGuardToolCard";
import SettingsPackageCard, {
  ROUTER_ONLY_PAGES,
  looksLikeRouter,
  SETTINGS_PACKAGE_PAGES,
} from "./SettingsPackageCard";
import SettingsReviewDrawer from "../settings/SettingsReviewDrawer";
import SettingsHistory from "../settings/SettingsHistory";
import { sectionBand } from "./deviceRadios";
import { DfsRulesCard, type DfsRulesStatus } from "./DfsRulesCard";
import { dfsRegionIsKnown, regionFromLive, type DfsRegionInfo } from "../dfsChannels";
import { matchesSectionQuery, replacesDefaultRoute } from "../settings/sectionUtils";
import { sectionOpCausesReconnect } from "../settings/settingsHelpers";
import {
  deviceFromPath,
  fieldValue,
  isStaleConfigError,
  niceLabel,
  pageFromQuery,
  rawFieldValue,
  type ApplyPhase,
} from "../settings/settingsHelpers";
import {
  buildBatchPreviewPayload,
  computeChangedFields,
  fieldsForPage,
  mergeRefreshedSettings,
  pollBatchOutcome,
} from "../settings/settingsBasket";
import {
  filterFieldsForFocus,
  focusPageKey,
  type DeviceSettingsFocus,
} from "../settings/settingsFocus";
import "../settings.css";

const pageIcons: Record<string, typeof Router> = {
  interfaces: Network,
  dhcp: Router,
  wireless: Wifi,
  system: SlidersHorizontal,
  firewall: Flame,
  software: Package,
  advanced: Wrench,
};

function focusFieldsTitle(focus: DeviceSettingsFocus): string {
  switch (focus) {
    case "wan":
      return "WAN settings";
    case "ipv6":
      return "Edit IPv6 settings";
    case "ddns":
      return "Dynamic DNS settings";
    case "sqm":
      return "Smart queue settings";
    default:
      return "Settings";
  }
}

function focusFieldsHelp(focus: DeviceSettingsFocus): string {
  switch (focus) {
    case "wan":
      return "Change the connection type, login and address. Changes go through preview, backup and rollback.";
    case "ipv6":
      return "Change WAN6 delegation and the local ULA prefix. Changes go through preview, backup and rollback.";
    case "ddns":
      return "Change the stored Dynamic DNS values. Changes go through preview, backup and rollback.";
    case "sqm":
      return "Change the queue interface and limits. Changes go through preview, backup and rollback.";
    default:
      return "Changes go through preview, backup and rollback.";
  }
}

export default function DeviceSettings({
  devices,
  role,
  simple = false,
  onAddRouter,
  onRead,
  initialSchema,
  initialSettings,
  focus,
  initialDeviceId,
}: {
  devices: Device[];
  role: string;
  simple?: boolean;
  onAddRouter?: () => void;
  onRead?: (read: { at: string; source: string } | null) => void;
  initialSchema?: DeviceSettingsSchema | null;
  initialSettings?: DeviceSettings | null;
  // Focus mode renders one hub tab's settings slice without the left catalog, reusing the
  // same basket, preview, review drawer, rollback and Undo as Device settings.
  focus?: DeviceSettingsFocus;
  initialDeviceId?: string;
}) {
  const [deviceId, setDeviceId] = useState(() => initialDeviceId ?? deviceFromPath()),
    [schema, setSchema] = useState<DeviceSettingsSchema | null>(initialSchema ?? null),
    [settings, setSettings] = useState<DeviceSettings | null>(initialSettings ?? null);
  const [pageKey, setPageKey] = useState(() =>
      focus ? focusPageKey(focus) : pageFromQuery() || "interfaces",
    ),
    [sectionKey, setSectionKey] = useState(
      () => new URLSearchParams(window.location.search).get("section") ?? "",
    ),
    [query, setQuery] = useState(""),
    [reviewOpen, setReviewOpen] = useState(false),
    [loadingSchema, setLoadingSchema] = useState(true),
    [loadingSettings, setLoadingSettings] = useState(false),
    [reloadTick, setReloadTick] = useState(0),
    [error, setError] = useState("");
  const pickerRef = useRef<HTMLDetailsElement>(null);
  const prevPageKeyRef = useRef(pageKey);
  const phone = useMediaQuery(PHONE_QUERY);
  const [drafts, setDrafts] = useState<Record<string, string>>({}),
    [sectionOps, setSectionOps] = useState<PendingSectionOp[]>([]),
    [preview, setPreview] = useState<ConfigChangeBatchRecord | null>(null),
    [history, setHistory] = useState<ConfigChangeBatchRecord[]>([]);
  const [unlockedFields, setUnlockedFields] = useState<Record<string, boolean>>({});
  // The DFS gate, the one admin switch and each radio's radar region, read once for the
  // channel pickers. A failed read keeps today's field: no picker and no DFS channel.
  const [dfs, setDfs] = useState<{
    unlocked: boolean;
    allowed: boolean;
    settings: AutoChannelSettings | null;
    regions: Record<
      string,
      { region: string; note: string; country: string; fix: string; issueUrl: string }
    >;
  }>({ unlocked: false, allowed: false, settings: null, regions: {} });
  const [dfsSwitchBusy, setDfsSwitchBusy] = useState(false);
  // Stops the batch status poll when this page unmounts.
  const pollAbort = useRef(new AbortController());
  useEffect(() => {
    const ctl = new AbortController();
    pollAbort.current = ctl;
    return () => ctl.abort();
  }, []);
  const [dfsReload, setDfsReload] = useState(0);
  // One live read of the device's radar rules. It fills in radios whose stored region is
  // missing, "unknown" or UNSET (the stored one can predate a country change or a fix).
  const [dfsLive, setDfsLive] = useState<DfsRegionInfo | null>(null);
  useEffect(() => {
    if (role !== "admin" || !dfs.unlocked) return;
    let alive = true;
    void apiJSON<DfsRulesStatus>(
      `/api/devices/${deviceId}/wifi/dfs-rules`,
      "GET",
      undefined,
      "Could not read the radar rules",
    )
      .then((st) => {
        if (alive) setDfsLive(regionFromLive(st));
      })
      .catch(() => {
        if (alive) setDfsLive(null);
      });
    return () => {
      alive = false;
    };
  }, [role, deviceId, dfs.unlocked, dfsReload]);
  const dfsInfo = (section: string): DfsRegionInfo | undefined => {
    const stored = dfs.regions[section];
    if (dfsRegionIsKnown(stored) || !dfsLive) return stored;
    return dfsLive;
  };
  useEffect(() => {
    if (role !== "admin") return;
    let alive = true;
    void apiJSON<AutoChannelStatus>(
      "/api/wifi/auto-channel",
      "GET",
      undefined,
      "Could not load channel options",
    )
      .then((s) => {
        if (!alive) return;
        const regions: Record<
          string,
          { region: string; note: string; country: string; fix: string; issueUrl: string }
        > = {};
        for (const r of s.radios) {
          if (r.device_id === deviceId && r.dfs_region)
            regions[r.radio] = {
              region: r.dfs_region,
              note: r.dfs_note ?? "",
              country: r.country ?? "",
              fix: r.dfs_fix ?? "",
              issueUrl: r.dfs_issue_url ?? "",
            };
        }
        setDfs({
          unlocked: s.dfs_unlocked,
          allowed: s.settings.allow_dfs,
          settings: s.settings,
          regions,
        });
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [role, deviceId, dfsReload]);
  // Turns on the one admin "Allow DFS channels" switch from the channel picker, keeping every
  // other auto channel option exactly as it is.
  async function allowDfsChannels() {
    const cur = dfs.settings;
    if (!cur) return;
    setDfsSwitchBusy(true);
    try {
      await apiJSON(
        "/api/wifi/auto-channel",
        "PUT",
        {
          enabled: cur.enabled,
          allow_dfs: true,
          quiet_enabled: cur.quiet_enabled,
          quiet_start: cur.quiet_start,
          quiet_end: cur.quiet_end,
          acknowledged_drop: false,
        },
        "Could not turn on DFS channels",
      );
      setDfsReload((n) => n + 1);
    } catch (e) {
      setMessage({
        text: e instanceof Error ? e.message : "Could not turn on DFS channels",
        tone: "error",
      });
    } finally {
      setDfsSwitchBusy(false);
    }
  }
  const [ackDisruption, setAckDisruption] = useState(false),
    // The server asked for the tick on a change the page could not tell was disruptive.
    [serverWantsAck, setServerWantsAck] = useState(false),
    [ackRouterMove, setAckRouterMove] = useState(false),
    [busy, setBusy] = useState(false),
    [staleError, setStaleError] = useState(false),
    [applyPhase, setApplyPhase] = useState<ApplyPhase>("idle"),
    [applyResult, setApplyResult] = useState<ConfigChangeBatchRecord | null>(null),
    [pendingDisruptiveUndoId, setPendingDisruptiveUndoId] = useState<number | null>(null),
    [ackUndoDisruption, setAckUndoDisruption] = useState(false),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null);
  useAutoClear(message?.tone === "notice" && !reviewOpen, () => setMessage(null));
  const [typedName, setTypedName] = useState(""),
    [addressChange, setAddressChange] = useState(false),
    [managementChange, setManagementChange] = useState(false);
  const enrolled = useMemo(() => devices.filter((d) => d.has_key), [devices]);

  useEffect(() => {
    if (focus) return;
    const onPop = () => {
      setDeviceId(deviceFromPath());
      setPageKey(pageFromQuery() || "interfaces");
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, [focus]);

  useEffect(() => {
    if (prevPageKeyRef.current !== pageKey) {
      prevPageKeyRef.current = pageKey;
      setSectionKey("");
    }
  }, [pageKey]);

  useEffect(() => {
    let alive = true;
    apiJSON<DeviceSettingsSchema>(
      "/api/config-schema",
      "GET",
      undefined,
      "Could not load the settings menu",
    )
      .then((data) => {
        if (alive) setSchema(data);
      })
      .catch((e) => {
        if (alive) setError(e instanceof Error ? e.message : "Could not load the settings menu");
      })
      .finally(() => {
        if (alive) setLoadingSchema(false);
      });
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    if (!deviceId) {
      setSettings(null);
      setError("");
      onRead?.(null);
      return;
    }
    const controller = new AbortController();
    setLoadingSettings(true);
    setSettings(null);
    setError("");
    onRead?.(null);
    setDrafts({});
    setSectionOps([]);
    setUnlockedFields({});
    setPreview(null);
    setReviewOpen(false);
    setApplyPhase("idle");
    setApplyResult(null);
    setStaleError(false);
    setPendingDisruptiveUndoId(null);
    setHistory([]);
    setMessage(null);
    setAckDisruption(false);
    setAckRouterMove(false);
    const getSettings = () =>
      apiJSON<DeviceSettings>(
        "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
        "GET",
        undefined,
        "Could not read device settings",
        { signal: controller.signal },
      );
    // A device added just now has no stored configuration yet: read it once, and if that read
    // fails, show its real error instead of the generic "not read yet".
    getSettings()
      .catch(() =>
        apiJSON(
          "/api/devices/" + encodeURIComponent(deviceId) + "/refresh",
          "POST",
          undefined,
          "Could not read the device",
          { signal: controller.signal },
        ).then(getSettings),
      )
      .then((data) => {
        setSettings(data);
        onRead?.({ at: data.read_at, source: data.read_source });
        // Background refresh swaps in the fresh store read while keeping unsaved basket edits.
        void apiJSON(
          "/api/devices/" + encodeURIComponent(deviceId) + "/refresh",
          "POST",
          undefined,
          "Could not read the device",
          { signal: controller.signal },
        )
          .then(() =>
            apiJSON<DeviceSettings>(
              "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
              "GET",
              undefined,
              "Could not read device settings",
              { signal: controller.signal },
            ),
          )
          .then((fresh) => {
            setSettings((cur) => mergeRefreshedSettings(cur, fresh));
            onRead?.({ at: fresh.read_at, source: fresh.read_source });
          })
          .catch(() => {
            /* offline or unreachable: the stored settings stay, and the freshness line says how old they are */
          });
      })
      .catch((e) => {
        if (!controller.signal.aborted)
          setError(e instanceof Error ? e.message : "Could not read device settings");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoadingSettings(false);
      });
    return () => controller.abort();
  }, [deviceId, onRead, reloadTick]);

  useEffect(() => {
    if (!deviceId || role !== "admin") return;
    let alive = true;
    apiJSON<ConfigChangeBatchRecord[]>(
      "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches",
      "GET",
      undefined,
      "Could not load settings history",
    )
      .then((data) => {
        if (alive) setHistory(data);
      })
      .catch(() => {
        if (alive) setHistory([]);
      });
    return () => {
      alive = false;
    };
  }, [deviceId, role]);

  const rawPages = schema?.pages ?? [];
  const allCatalogSections = schema?.sections ?? [];
  const ddnsSection =
    allCatalogSections.find((s) => s.package === "ddns" && s.type === "service") ?? null;
  const allPages = orderCatalog(rawPages);
  const pages = allPages;
  const current = allPages.find((p) => p.key === pageKey) ?? pages[0];
  const selectedDevice = devices.find((d) => d.id === deviceId);
  const packageNames =
    current?.key === "advanced" ? Object.keys(settings?.packages ?? {}) : (current?.packages ?? []);
  const rawPageFields = current ? fieldsForPage(current.key, settings, current.fields) : [];
  const pageFields = filterFieldsForFocus(focus, rawPageFields, settings);
  const pageSections =
    // The IPv6 tab and the Connection tab are field-only: generic Networks, Ports and
    // bridges, and zone cards would put LAN and bridge editors under Internet.
    focus === "ipv6" || focus === "wan"
      ? []
      : allCatalogSections.filter(
          (s) =>
            s.page === current?.key &&
            (!query.trim() || matchesSectionQuery(query, s)) &&
            sectionHasContent(s.type, settings),
        );
  const fineCards: { name: string; card: ReactNode }[] = [];
  if (role === "admin" && !focus && deviceId) {
    if (current?.key === "system")
      fineCards.push({ name: "Watchcat", card: <WatchcatCard deviceId={deviceId} /> });
    if (current?.key === "access" && selectedDevice)
      fineCards.push({
        name: "Trusted certificate",
        card: <TrustedCertCard deviceId={deviceId} />,
      });
    if (current?.key === "interfaces")
      fineCards.push({ name: "IGMP snooping", card: <IGMPSnoopingCard deviceId={deviceId} /> });
  }
  const pendingFor = (key: string, packages: string[] = [], fallback?: typeof pageFields) =>
    (settings
      ? fieldsForPage(key, settings, fallback).filter((f) => {
          const v = rawFieldValue(settings, f);
          return f.editable && v !== null && drafts[f.key] !== undefined && drafts[f.key] !== v;
        }).length
      : 0) + sectionOps.filter((op) => packages.includes(op.config)).length;
  // The catalog is searched by page name and by every field and section (label or UCI name).
  const catalogPages = orderCatalog(
    filterCatalog(
      pages.map((page) => ({ ...page, fields: fieldsForPage(page.key, settings, page.fields) })),
      query,
      allCatalogSections,
    ),
  );
  const sections = current ? panelSections(current.key, pageFields) : [];
  const activeSection =
    sections.find((s) => s.key === sectionKey)?.key ??
    (sectionKey
      ? sections.find(
          (s) =>
            s.key.toLowerCase().includes(sectionKey.toLowerCase()) ||
            s.label.toLowerCase().includes(sectionKey.toLowerCase()),
        )?.key
      : undefined) ??
    sections[0]?.key ??
    "";
  const visiblePageFields = activeSection
    ? pageFields.filter((f) => f.group === activeSection)
    : pageFields;
  // Fine-tune folds the extras away. A page with nothing else to show keeps them open in place.
  const hasBasics =
    Boolean(focus) ||
    visiblePageFields.some((f) => !isFine(f)) ||
    pageSections.some((s) => !isFine(s));
  const mainFields = hasBasics ? visiblePageFields.filter((f) => !isFine(f)) : visiblePageFields;
  const fineFields = hasBasics ? visiblePageFields.filter(isFine) : [];
  const mainSections = hasBasics ? pageSections.filter((s) => !isFine(s)) : pageSections;
  const fineSections = hasBasics ? pageSections.filter(isFine) : [];
  const hasFineTune = fineFields.length + fineSections.length + fineCards.length > 0;
  // One basket for the whole device: edits on any page count, and a review sends them all.
  const changedFields = computeChangedFields(settings, allPages, drafts);
  const totalBasketCount = changedFields.length + sectionOps.length;
  const hasDisruptiveChange =
    serverWantsAck ||
    changedFields.some((f) => f.risk === "disruptive") ||
    sectionOps.some(sectionOpCausesReconnect);
  const hasAddressChange = changedFields.some((f) => f.risk === "management");
  const defaultRouteChange = sectionOps.some(
    (op) =>
      (op.op === "add_section" || op.op === "edit_section") &&
      replacesDefaultRoute(op.section_type, op.values ?? {}),
  );
  const hasManagementMove = changedFields.some((f) => f.management);
  const needsRouterMoveAck =
    hasAddressChange && (selectedDevice?.role === "router" || Boolean(selectedDevice?.dhcp_host));

  useEffect(() => {
    if (totalBasketCount === 0 || applyPhase === "applying") return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [totalBasketCount, applyPhase]);

  const securityWarning = (() => {
    if (!settings) return "";
    let hasWPA3Only = false,
      hasOWE = false;
    for (const f of changedFields) {
      const v = drafts[f.key] ?? "";
      if (f.config === "wireless" && f.option === "encryption") {
        if (v === "sae") hasWPA3Only = true;
        if (v === "owe") hasOWE = true;
      }
    }
    if (!hasWPA3Only && !hasOWE) return "";
    const smart = settings.wifi_capabilities?.smart_home_clients ?? 0;
    const parts: string[] = [];
    if (hasWPA3Only) {
      parts.push(
        "WPA3-only can block older phones, printers, and smart-home devices" +
          (smart > 0
            ? ` (${smart} smart-home ${smart === 1 ? "client is" : "clients are"} on this network)`
            : "") +
          ". Prefer WPA2/WPA3 mixed for main networks.",
      );
    }
    if (hasOWE) {
      parts.push(
        "Open encrypted (OWE) has no password and is intended for guest networks; older clients need WPA2/WPA3.",
      );
    }
    return parts.join(" ");
  })();

  async function refreshSettings(keepDrafts = false) {
    if (!deviceId) return;
    setLoadingSettings(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + encodeURIComponent(deviceId) + "/refresh",
        "POST",
        undefined,
        "Could not read the device",
      ).catch(() => undefined);
      const data = await apiJSON<DeviceSettings>(
        "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
        "GET",
        undefined,
        "Could not refresh device settings",
      );
      setSettings(data);
      onRead?.({ at: data.read_at, source: data.read_source });
      setPreview(null);
      setStaleError(false);
      if (!keepDrafts) {
        setDrafts({});
        setSectionOps([]);
        setUnlockedFields({});
        setReviewOpen(false);
        setAckDisruption(false);
        setAckRouterMove(false);
        setTypedName("");
        setAddressChange(false);
        setManagementChange(false);
      }
    } catch (e) {
      if (!keepDrafts) setSettings(null);
      setError(e instanceof Error ? e.message : "Could not refresh device settings");
    } finally {
      setLoadingSettings(false);
    }
  }

  async function fetchHistory(): Promise<ConfigChangeBatchRecord[]> {
    return apiJSON<ConfigChangeBatchRecord[]>(
      "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches",
      "GET",
      undefined,
      "Could not load settings history",
    );
  }

  async function loadHistory() {
    if (!deviceId || role !== "admin") return;
    try {
      setHistory(await fetchHistory());
    } catch {
      /* History does not block reading or editing. */
    }
  }

  async function doPreview(e?: FormEvent) {
    e?.preventDefault();
    if (!settings || totalBasketCount === 0) return;
    const normalized = new Map<string, string>();
    for (const f of changedFields) {
      let next = drafts[f.key] ?? "";
      if (f.key === "system.timezone") {
        const tz = normalizeTimezone(next);
        if (tz.error) {
          setMessage({ tone: "error", text: tz.error });
          return;
        }
        next = tz.value;
      }
      normalized.set(f.key, next);
    }
    setBusy(true);
    setMessage(null);
    setStaleError(false);
    setApplyPhase("idle");
    setApplyResult(null);
    setPreview(null);
    try {
      const payload = buildBatchPreviewPayload({
        settings,
        changedFields,
        drafts,
        sectionOps,
        normalized,
        unlockedFields,
        ackDisruption,
        typedName,
        needsRouterMoveAck,
        ackRouterMove,
      });
      const data = await apiJSON<ConfigChangeBatchRecord>(
        "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches",
        "POST",
        payload,
        "Could not preview the settings changes",
      );
      setPreview(data);
      setAddressChange(hasAddressChange);
      setManagementChange(hasManagementMove);
      setReviewOpen(true);
      await loadHistory();
    } catch (err) {
      if (isStaleConfigError(err)) {
        setStaleError(true);
        setReviewOpen(true);
      } else if (err instanceof Error && err.message.startsWith("acknowledge that devices")) {
        // Show the tick; the next preview carries it.
        setServerWantsAck(true);
        setReviewOpen(true);
      } else {
        setMessage({
          tone: "error",
          text: err instanceof Error ? err.message : "Could not preview the settings changes",
        });
      }
    } finally {
      setBusy(false);
    }
  }

  async function undoBatch(id: number, acknowledge = false) {
    setBusy(true);
    setMessage(null);
    setStaleError(false);
    setApplyPhase("idle");
    setApplyResult(null);
    setPendingDisruptiveUndoId(null);
    setPreview(null);
    setReviewOpen(true);
    try {
      const data = await apiJSON<ConfigChangeBatchRecord>(
        "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches/" + id + "/undo",
        "POST",
        { acknowledge_disruption: acknowledge },
        "Could not preview the undo",
      );
      setPreview(data);
      await loadHistory();
    } catch (e) {
      const text = e instanceof Error ? e.message : "Could not preview the undo";
      if (!acknowledge && text.startsWith("acknowledge that")) {
        setPendingDisruptiveUndoId(id);
        setAckUndoDisruption(false);
        return;
      }
      setMessage({ tone: "error", text });
    } finally {
      setBusy(false);
    }
  }

  async function handleOutcome(data: ConfigChangeBatchRecord) {
    const notSaved =
      data.status === "applied" && data.detail.includes("inventory address could not be saved");
    setPreview(null);
    setApplyResult(data);
    setApplyPhase(
      data.status === "applied"
        ? "applied"
        : data.status === "rolled_back"
          ? "rolled_back"
          : "failed",
    );
    setMessage({
      tone: data.status === "applied" && !notSaved ? "notice" : "error",
      text:
        data.status === "applied"
          ? (notSaved
              ? "The device moved but its inventory address could not be saved: "
              : "Settings were applied, verified over a fresh connection, and confirmed. ") +
            data.detail
          : (data.status === "rolled_back" ? "Rolled back: " : "Not applied: ") + data.detail + ".",
    });
    setTypedName("");
    setAddressChange(false);
    setManagementChange(false);
    await refreshSettings(data.status !== "applied");
  }

  async function applyPreview() {
    if (!preview) return;
    const batchId = preview.id;
    setBusy(true);
    setMessage(null);
    setStaleError(false);
    setApplyPhase("applying");
    setApplyResult(null);
    try {
      const data = await apiJSON<ConfigChangeBatchRecord>(
        "/api/devices/" +
          encodeURIComponent(deviceId) +
          "/config-change-batches/" +
          batchId +
          "/apply",
        "POST",
        { confirm_name: typedName },
        "Could not apply the settings changes",
      );
      if (data.status === "applying") {
        // A DFS batch returns 202 at once and keeps working on the server while the radio
        // checks for radar (docs/dfs-india.md IN3). Poll the change status until it settles.
        const polled = await pollBatchOutcome(fetchHistory, batchId, {
          maxAttempts: 200,
          signal: pollAbort.current.signal,
        });
        if (pollAbort.current.signal.aborted) return;
        if (polled) {
          await handleOutcome(polled);
        } else {
          setMessage({
            tone: "notice",
            text: "The radar check is still running. You can leave this page; the result is kept.",
          });
        }
      } else {
        await handleOutcome(data);
      }
    } catch (e) {
      // Only poll if the HTTP call dropped or timed out/5xx while the device restarted network/SSH.
      // Synchronous 4xx responses (validation, confirmation, RBAC) never transition the batch.
      const status = (e as { status?: number })?.status;
      const shouldPoll = !status || status === 408 || status >= 500;
      const polled = shouldPoll
        ? await pollBatchOutcome(fetchHistory, batchId, {
            signal: pollAbort.current.signal,
          })
        : null;
      if (pollAbort.current.signal.aborted) return;
      if (polled) {
        await handleOutcome(polled);
      } else {
        setApplyPhase("failed");
        setMessage({
          tone: "error",
          text: e instanceof Error ? e.message : "Could not apply the settings changes",
        });
      }
    } finally {
      setBusy(false);
      await loadHistory();
    }
  }

  function discardChanges() {
    setDrafts({});
    setSectionOps([]);
    setUnlockedFields({});
    setPreview(null);
    setReviewOpen(false);
    setStaleError(false);
    setApplyPhase("idle");
    setApplyResult(null);
    setPendingDisruptiveUndoId(null);
    setAckDisruption(false);
    setAckRouterMove(false);
    setTypedName("");
    setAddressChange(false);
    setManagementChange(false);
    setMessage(null);
  }

  function queueSectionOp(op: PendingSectionOp) {
    setPreview(null);
    setMessage(null);
    setStaleError(false);
    setSectionOps((prev) => {
      if (op.op === "reorder") {
        const filtered = prev.filter(
          (o) =>
            !(o.op === "reorder" && o.config === op.config && o.section_type === op.section_type),
        );
        return [...filtered, op];
      }
      if (op.op === "delete_section" && prev.some((o) => o.id === op.id)) return prev;
      return [...prev, op];
    });
  }

  function removeQueuedSectionOp(id: string) {
    setPreview(null);
    setSectionOps((prev) => prev.filter((o) => o.id !== id));
  }

  function startReview() {
    setMessage(null);
    setStaleError(false);
    setApplyPhase("idle");
    setApplyResult(null);
    setPendingDisruptiveUndoId(null);
    setReviewOpen(true);
  }

  function selectDevice(id: string) {
    discardChanges();
    setPageKey("interfaces");
    setDeviceId(id);
    navigate(id ? "/settings/" + encodeURIComponent(id) : "/settings");
  }

  // Keep drafts, unlock checkboxes and acknowledgements across sub-pages so cross-page
  // batches accumulate into one shared basket.
  function selectPage(key: string) {
    pickerRef.current?.removeAttribute("open");
    setPageKey(key);
    setMessage(null);
    const url = new URL(window.location.href);
    if (key === "interfaces") url.searchParams.delete("page");
    else url.searchParams.set("page", key);
    if (url.href !== window.location.href) window.history.pushState(null, "", url);
  }

  function renderFields(list: typeof pageFields) {
    if (!settings || !list.length) return null;
    return (
      <div className="settings-fields">
        {list.map((f, i) => {
          const currentValue = rawFieldValue(settings, f),
            editable = role === "admin" && f.editable && currentValue !== null;
          const locked = f.unlock_required && currentValue !== "" && !unlockedFields[f.key];
          const edited =
            currentValue !== null && drafts[f.key] !== undefined && drafts[f.key] !== currentValue;
          return (
            <Fragment key={f.key}>
              {!sections.length && f.group && f.group !== list[i - 1]?.group && (
                <div className="settings-field-group">
                  <b>{sectionLabel(current?.key ?? "", f.group)}</b>
                </div>
              )}
              <FieldRow
                label={niceLabel(fieldLabel(current?.key ?? "", f, simple))}
                help={
                  edited
                    ? "Was " + fieldValue(settings, f) + ". " + fieldHelp(f, simple)
                    : fieldHelp(f, simple)
                }
                technical={f.key}
                showTechnical={!simple || isFine(f)}
                state={edited ? "edited" : locked ? "locked" : undefined}
                render={({ controlId, describedBy }) =>
                  editable ? (
                    <div className={"settings-editor-control" + (edited ? " is-edited" : "")}>
                      {f.unlock_required && currentValue !== "" && (
                        <Checkbox
                          checked={Boolean(unlockedFields[f.key])}
                          onChange={(checked) => {
                            setUnlockedFields((s) => ({ ...s, [f.key]: checked }));
                            setPreview(null);
                            setMessage(null);
                            setAckDisruption(false);
                            setAckRouterMove(false);
                          }}
                          label={"Unlock this existing " + niceLabel(f.label) + " to edit it"}
                        />
                      )}
                      <SettingInput
                        field={f}
                        value={drafts[f.key] ?? currentValue}
                        disabled={busy || locked}
                        inputId={controlId}
                        describedBy={describedBy}
                        band={sectionBand(settings, f.section)}
                        simple={simple}
                        dfsUnlocked={dfs.unlocked}
                        dfsAllowed={dfs.allowed}
                        dfsRegion={
                          dfsInfo(f.section)?.region ?? (dfs.unlocked ? "unknown" : undefined)
                        }
                        dfsNote={dfsInfo(f.section)?.note}
                        onAllowDfs={() => void allowDfsChannels()}
                        allowDfsBusy={dfsSwitchBusy}
                        onRecheckDfs={() => setDfsReload((n) => n + 1)}
                        rulesSlot={
                          dfsInfo(f.section)?.fix ? (
                            <DfsRulesCard
                              deviceId={deviceId}
                              deviceName={devices.find((d) => d.id === deviceId)?.name ?? ""}
                              country={dfsInfo(f.section)?.country ?? ""}
                              fix={dfsInfo(f.section)?.fix ?? ""}
                              issueUrl={dfsInfo(f.section)?.issueUrl}
                              simple={simple}
                              onChanged={() => setDfsReload((n) => n + 1)}
                            />
                          ) : undefined
                        }
                        onChange={(value) => {
                          setDrafts((d) => ({ ...d, [f.key]: value }));
                          setPreview(null);
                          setMessage(null);
                          setStaleError(false);
                          setAckDisruption(false);
                          setAckRouterMove(false);
                        }}
                      />
                    </div>
                  ) : (
                    <output
                      className={
                        "settings-row-value" +
                        (f.secret
                          ? " secret-value"
                          : fieldValue(settings, f) === "Not on this device"
                            ? " na-value"
                            : "")
                      }
                    >
                      {fieldValue(settings, f)}
                    </output>
                  )
                }
              />
            </Fragment>
          );
        })}
      </div>
    );
  }

  function renderSection(sec: (typeof pageSections)[number]) {
    if (!settings) return null;
    return (
      <SectionList
        key={`${sec.package}.${sec.type}`}
        section={sec}
        settings={settings}
        simple={simple}
        role={role}
        busy={busy}
        sectionOps={sectionOps}
        onQueueOp={queueSectionOp}
        onRemoveQueuedOp={removeQueuedSectionOp}
      />
    );
  }

  const off = settings ? offFeatures(settings) : null;
  function catalogList() {
    return (
      <div className="settings-menu-list">
        {catalogPages.map((p, i) => {
          const Icon = pageIcons[p.key] ?? SlidersHorizontal;
          const group = catalogGroupName(p.group);
          const pending = pendingFor(p.key, p.packages, p.fields);
          const isOff = Boolean(off?.has(SETTINGS_PAGE_FEATURE[p.key]));
          return (
            <Fragment key={p.key}>
              {group !== catalogGroupName(catalogPages[i - 1]?.group ?? "") && (
                <span className="settings-menu-group">{group}</span>
              )}
              <Button
                variant="ghost"
                className={
                  "settings-menu-item" + (p.key === (current?.key ?? pageKey) ? " active" : "")
                }
                ariaCurrent={p.key === (current?.key ?? pageKey) ? "page" : undefined}
                ariaLabel={isOff ? p.label + ", off" : p.label}
                onClick={() => selectPage(p.key)}
              >
                <Icon size={16} />
                <span className="settings-menu-name">{p.label}</span>
                {isOff && <span className="ui-tab-off">Off</span>}
                {pending > 0 && (
                  <span
                    className="settings-pending"
                    title={pending + " unsaved change" + (pending === 1 ? "" : "s") + " here"}
                  >
                    {pending}
                  </span>
                )}
              </Button>
            </Fragment>
          );
        })}
        {!catalogPages.length && <span className="settings-menu-empty">No settings match.</span>}
      </div>
    );
  }

  return (
    <div className={"device-settings" + (totalBasketCount ? " has-basket" : "")}>
      {!deviceId && (
        <div className="settings-toolbar">
          <Select
            label="Device"
            value={deviceId}
            onChange={selectDevice}
            options={[
              { value: "", label: "Select an enrolled device" },
              ...enrolled.map((d) => ({ value: d.id, label: d.name + " · " + d.address })),
            ]}
          />
        </div>
      )}
      {!enrolled.length && (
        <Callout tone="info">Enroll a device before viewing its settings.</Callout>
      )}
      {error && (
        <Callout tone="error">
          {error}
          <Button
            busy={loadingSettings}
            size="sm"
            variant="secondary"
            disabled={loadingSettings}
            onClick={() => setReloadTick((n) => n + 1)}
          >
            {loadingSettings ? "Reading…" : "Retry"}
          </Button>
        </Callout>
      )}
      {deviceId && !error && loadingSettings && (
        <div className="health-loading">
          <Loading label="Reading device settings…" />
        </div>
      )}
      {!loadingSchema && !schema && (
        <Callout tone="info">The settings schema is unavailable.</Callout>
      )}
      {schema && focus === "port-forwarding" && deviceId && settings && selectedDevice && (
        <div className="port-forwarding">
          <OpenPortCard
            section={
              allCatalogSections.find((s) => s.package === "firewall" && s.type === "redirect") ??
              null
            }
            deviceId={deviceId}
            settings={settings}
            role={role}
            busy={busy}
            onQueueOp={queueSectionOp}
          />
          {allCatalogSections
            .filter((s) => s.package === "firewall" && s.type === "redirect")
            .map((sec) => (
              <SectionList
                key={`${sec.package}.${sec.type}`}
                section={sec}
                settings={settings}
                simple={simple}
                role={role}
                busy={busy}
                sectionOps={sectionOps}
                onQueueOp={queueSectionOp}
                onRemoveQueuedOp={removeQueuedSectionOp}
              />
            ))}
          {role === "admin" && (
            <SettingsHistory history={history} busy={busy} onUndo={(id) => void undoBatch(id)} />
          )}
        </div>
      )}
      {schema && focus === "internet-backup" && deviceId && settings && selectedDevice && (
        <div className="internet-backup">
          {!settings.packages.mwan3 ? (
            <SettingsPackageCard
              page="mwan3"
              deviceId={deviceId}
              deviceName={selectedDevice.name}
              isAdmin={role === "admin"}
              onInstalled={() => void refreshSettings(true)}
            />
          ) : (
            <>
              <DualWanCard
                settings={settings}
                role={role}
                busy={busy}
                onQueueOp={queueSectionOp}
                fineTune={
                  <FineTune
                    items={[
                      "Tests",
                      ...sectionNames(allCatalogSections.filter((s) => s.package === "mwan3")),
                    ]}
                  >
                    <p className="muted">
                      Uses the mwan3 package. Each line is tested by pinging several internet
                      addresses. One lost ping never switches the line.
                    </p>
                    <p className="muted">
                      OpenWrt names:{" "}
                      {[...lineNames(lineOrder(settings), wanLines(settings))]
                        .map(([name, plain]) => `${plain} is ${name}`)
                        .join(", ")}
                      .
                    </p>
                    {allCatalogSections
                      .filter((s) => s.package === "mwan3")
                      .map((sec) => (
                        <SectionList
                          key={`${sec.package}.${sec.type}`}
                          section={sec}
                          settings={settings}
                          simple={simple}
                          role={role}
                          busy={busy}
                          sectionOps={sectionOps}
                          onQueueOp={queueSectionOp}
                          onRemoveQueuedOp={removeQueuedSectionOp}
                        />
                      ))}
                    <p className="muted">In LuCI: Network &gt; MultiWAN Manager.</p>
                  </FineTune>
                }
              />
            </>
          )}
          {role === "admin" && (
            <SettingsHistory history={history} busy={busy} onUndo={(id) => void undoBatch(id)} />
          )}
        </div>
      )}
      {schema && focus !== "port-forwarding" && focus !== "internet-backup" && (
        <div className={focus ? "ui-page-stack" : "settings-layout"}>
          {!focus && (
            <nav className="settings-menu" aria-label="Device settings sections">
              {phone ? (
                <details className="settings-picker" ref={pickerRef}>
                  <summary>
                    <span className="settings-picker-name">{current?.label ?? "Settings"}</span>
                    {pendingFor(current?.key ?? "", current?.packages ?? [], current?.fields) >
                      0 && (
                      <span className="settings-pending">
                        {pendingFor(current?.key ?? "", current?.packages ?? [], current?.fields)}
                      </span>
                    )}
                    <Chevron />
                  </summary>
                  <SearchInput
                    value={query}
                    onChange={setQuery}
                    label="Search settings"
                    placeholder="Search settings"
                  />
                  {catalogList()}
                </details>
              ) : (
                <>
                  <SearchInput
                    value={query}
                    onChange={setQuery}
                    label="Search settings"
                    placeholder="Search settings"
                  />
                  {catalogList()}
                </>
              )}
            </nav>
          )}
          <section className="settings-content" aria-label={current?.label ?? "Settings"}>
            {!focus && (
              <div className="settings-content-head">
                <div className="settings-content-heading">
                  <h2>{current?.label}</h2>
                  <p>
                    {current?.key === "dhcp"
                      ? "How this device hands out addresses and looks up names."
                      : current?.key === "interfaces"
                        ? "The networks this device serves, and how each one gets its address."
                        : current?.key === "wireless"
                          ? "The radios and Wi-Fi networks on this device."
                          : current?.key === "system"
                            ? "The device's name, clock and login access."
                            : current?.key === "firewall"
                              ? "What each firewall zone lets in and out."
                              : current?.key === "sqm"
                                ? "Keep calls and games smooth when your internet is busy."
                                : current?.key === "software"
                                  ? "Software and package management are available on the Updates page."
                                  : current?.key === "advanced"
                                    ? "The full device configuration, for experts. This is view-only; nothing here can be changed."
                                    : current?.key === "wireless"
                                      ? "Shown as they are on the device right now. Passwords stay hidden; change Wi-Fi passwords on the Wi-Fi page."
                                      : "Shown as they are on the device right now. Saved passwords stay hidden."}
                  </p>
                  {settings && (
                    <div className="settings-read">
                      <small>
                        Last read from the device {shortTime(settings.read_at)}
                        {settings.read_source
                          ? ` (${sourceWords(settings.read_source) || settings.read_source})`
                          : ""}
                      </small>
                      <RefreshButton
                        onRefresh={() => {
                          setMessage(null);
                          return refreshSettings(true);
                        }}
                        label="Reload"
                        disabled={!deviceId || loadingSettings || busy}
                      />
                    </div>
                  )}
                </div>
                {sections.length > 1 && (
                  <div className="settings-content-tabs">
                    <Segmented
                      label={(current?.label ?? "Settings") + " views"}
                      value={activeSection}
                      onChange={setSectionKey}
                      options={sections.map((s) => ({ value: s.key, label: s.label }))}
                    />
                  </div>
                )}
              </div>
            )}
            {!deviceId ? (
              <div className="settings-empty">
                <Router size={24} />
                <b>Pick a device</b>
                <p>Choose a device above to see its settings.</p>
              </div>
            ) : null}
            {deviceId && settings && current?.key === "software" && (
              <div className="settings-empty">
                <p>Installed software and updates are managed on the Updates page.</p>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => navigate(deviceTabPath(deviceId, "updates"))}
                >
                  Go to Firmware
                </Button>
              </div>
            )}
            {deviceId && settings && current?.key !== "software" && (
              <>
                {current?.key === "wireless" && settings.wifi_capabilities?.wpad_reason && (
                  <Callout tone="info">{settings.wifi_capabilities.wpad_reason}</Callout>
                )}
                {role === "admin" && current?.key === "system" && selectedDevice && (
                  <DeviceSecretsCard
                    deviceId={deviceId}
                    deviceName={selectedDevice.name}
                    settings={settings}
                    simple={simple}
                    onChanged={() => void refreshSettings(true)}
                  />
                )}
                {current &&
                  selectedDevice &&
                  ROUTER_ONLY_PAGES.has(current.key) &&
                  !looksLikeRouter(selectedDevice.role, settings) && (
                    <Callout tone="info">
                      This device is an access point. {current.label} belongs on the router that
                      connects you to the internet; this device has no internet-side network.
                    </Callout>
                  )}
                {current &&
                  selectedDevice &&
                  focus !== "ddns" &&
                  SETTINGS_PACKAGE_PAGES[current.key] &&
                  looksLikeRouter(selectedDevice.role, settings) &&
                  !settings.packages[SETTINGS_PACKAGE_PAGES[current.key].config] && (
                    <SettingsPackageCard
                      page={current.key}
                      deviceId={deviceId}
                      deviceName={selectedDevice.name}
                      isAdmin={role === "admin"}
                      onInstalled={() => void refreshSettings(true)}
                    />
                  )}
                {role === "admin" &&
                  current?.key === "wireguard" &&
                  selectedDevice &&
                  looksLikeRouter(selectedDevice.role, settings) && (
                    <WireGuardToolCard deviceId={deviceId} deviceName={selectedDevice.name} />
                  )}
                {role === "admin" && current?.key === "wireguard" && selectedDevice && (
                  <DeviceSecretsCard
                    deviceId={deviceId}
                    deviceName={selectedDevice.name}
                    settings={settings}
                    wireguardOnly
                    onChanged={() => void refreshSettings(true)}
                  />
                )}
                {current?.key === "tasks" && selectedDevice && (
                  <ScheduledTasksCard
                    deviceId={deviceId}
                    deviceName={selectedDevice.name}
                    role={role}
                    simple={simple}
                  />
                )}
                {current?.key === "startup" && selectedDevice && (
                  <StartupCard deviceId={deviceId} deviceName={selectedDevice.name} role={role} />
                )}
                {role === "admin" && current?.key === "access" && selectedDevice && (
                  <>
                    <DeviceAccessCard
                      deviceId={deviceId}
                      deviceName={selectedDevice.name}
                      simple={simple}
                    />
                  </>
                )}
                {focus === "wan" && settings && selectedDevice && (
                  <WanConnectionView
                    settings={settings}
                    device={selectedDevice}
                    onReload={() => {
                      setMessage(null);
                      return refreshSettings(true);
                    }}
                    reloading={loadingSettings}
                    busy={busy}
                  />
                )}
                {focus === "ipv6" && settings && (
                  <Ipv6FocusView
                    settings={settings}
                    onReload={() => {
                      setMessage(null);
                      return refreshSettings(true);
                    }}
                    reloading={loadingSettings}
                    busy={busy}
                  />
                )}
                {focus === "ddns" && settings && (
                  <DdnsFocusView
                    settings={settings}
                    deviceName={selectedDevice?.name ?? ""}
                    role={role}
                    simple={simple}
                    busy={busy}
                    onReload={() => {
                      setMessage(null);
                      return refreshSettings(true);
                    }}
                    reloading={loadingSettings}
                    section={ddnsSection}
                    sectionOps={sectionOps}
                    onQueueOp={queueSectionOp}
                    onRemoveQueuedOp={removeQueuedSectionOp}
                  />
                )}
                {simple && !focus && current?.key === "interfaces" && settings && (
                  <SimpleNetworkCards settings={settings} />
                )}
                {securityWarning && <Callout tone="warn">{securityWarning}</Callout>}
                {current?.key === "firewall" && selectedDevice && (
                  <FasterRoutingCard
                    device={selectedDevice}
                    role={role}
                    simple={simple}
                    onAddRouter={onAddRouter}
                    onApplied={() => void refreshSettings()}
                  />
                )}
                {isSqmGateOpen(schema) &&
                  role === "admin" &&
                  current?.key === "sqm" &&
                  selectedDevice?.role === "router" && (
                    <SqmOfferCard
                      role={role}
                      devices={devices}
                      device={selectedDevice}
                      variant="settings"
                      onApplied={() => void refreshSettings(true)}
                    />
                  )}
                {isSqmGateOpen(schema) &&
                  role === "admin" &&
                  current?.key === "sqm" &&
                  selectedDevice?.role === "router" && (
                    <SqmTunerCard
                      device={selectedDevice}
                      role={role}
                      variant="settings"
                      sqmUnlocked={true}
                      currentUploadKbps={currentUploadFromSettings(settings)}
                      onApplied={() => void refreshSettings(true)}
                    />
                  )}
                {current?.key === "firewall" &&
                  focus !== "firewall" &&
                  selectedDevice?.role === "router" &&
                  (() => {
                    const redirect = allCatalogSections.find(
                      (s) => s.package === "firewall" && s.type === "redirect",
                    );
                    return redirect ? (
                      <OpenPortCard
                        section={redirect}
                        deviceId={deviceId}
                        settings={settings}
                        role={role}
                        busy={busy}
                        onQueueOp={queueSectionOp}
                      />
                    ) : null;
                  })()}
                {mainFields.length > 0 && (
                  <div className={focus ? "settings-focus-fields" : undefined}>
                    {focus && (
                      <div className="settings-focus-fields-head">
                        <h2>{focusFieldsTitle(focus)}</h2>
                        <p>{focusFieldsHelp(focus)}</p>
                      </div>
                    )}
                    {renderFields(mainFields)}
                  </div>
                )}
                {current?.key === "wireguard" && settings && pageSections.length === 0 && (
                  <Callout tone="info">
                    No WireGuard tunnel yet. Add a network named wg0 with the WireGuard protocol
                    under Interfaces, then add peers here.
                  </Callout>
                )}
                {focus !== "ddns" && mainSections.map(renderSection)}
                {hasFineTune && (
                  <FineTune
                    key={current?.key}
                    items={[
                      ...fieldNames(fineFields),
                      ...sectionNames(fineSections.filter((s) => !s.owner_link)),
                      ...fineCards.map((c) => c.name),
                    ]}
                    count={
                      fineFields.filter((f) => (rawFieldValue(settings, f) ?? "") !== "").length
                    }
                    force={
                      Boolean(query.trim()) ||
                      fineFields.some(
                        (f) =>
                          drafts[f.key] !== undefined &&
                          drafts[f.key] !== rawFieldValue(settings, f),
                      ) ||
                      sectionOps.some((op) =>
                        fineSections.some(
                          (s) => s.package === op.config && s.type === op.section_type,
                        ),
                      )
                    }
                  >
                    {renderFields(fineFields)}
                    {fineSections.map(renderSection)}
                    {fineCards.map((c) => (
                      <Fragment key={c.name}>{c.card}</Fragment>
                    ))}
                  </FineTune>
                )}
                {packageNames.length > 0 && (!simple || current?.key === "advanced") && (
                  <details className="settings-more settings-tech">
                    <summary>
                      <Wrench size={16} />{" "}
                      <span>
                        <b>Technical details</b>
                        <small>The raw configuration behind this page (view only)</small>
                      </span>
                    </summary>
                    {packageNames.map((name) => {
                      const pkg = settings.packages[name];
                      if (!pkg) return null;
                      return (
                        <div className="table-card settings-package" key={name}>
                          <div className="table-meta">
                            <span>{name} configuration</span>
                            <code title="Keyed HMAC token for stale-view detection; it does not reveal package values">
                              {pkg.version.slice(0, 12)}…
                            </code>
                          </div>
                          {pkg.sections.map((section) => (
                            <div className="settings-section" key={section.name}>
                              <div className="settings-section-title">
                                <b>{section.name}</b>
                                <small>{section.type}</small>
                              </div>
                              {section.options.length === 0 ? (
                                <p className="empty-line">No options in this section.</p>
                              ) : (
                                <dl>
                                  {section.options.map((option) => (
                                    <div key={option.name}>
                                      <dt>{option.name}</dt>
                                      <dd className={option.secret ? "secret-value" : ""}>
                                        {option.secret
                                          ? "Hidden · secret value"
                                          : (option.value ?? "(empty)")}
                                      </dd>
                                    </div>
                                  ))}
                                </dl>
                              )}
                            </div>
                          ))}
                        </div>
                      );
                    })}
                  </details>
                )}
                {packageNames.length === 0 && current?.key === "advanced" && (
                  <div className="settings-empty">
                    <p>This device returned no UCI configuration to display.</p>
                  </div>
                )}
                {packageNames.length === 0 && current?.key !== "advanced" && (
                  <div className="settings-empty">
                    <p>No configuration packages are assigned to this section yet.</p>
                  </div>
                )}
                {role === "admin" && (
                  <SettingsHistory
                    history={history}
                    busy={busy}
                    onUndo={(id) => void undoBatch(id)}
                  />
                )}
              </>
            )}
          </section>
        </div>
      )}
      {!reviewOpen && message && (
        <Callout tone={message.tone === "error" ? "error" : "ok"}>{message.text}</Callout>
      )}
      {role === "admin" && selectedDevice && !focus && (
        <details className="settings-more">
          <summary>
            <Copy size={16} />{" "}
            <span>
              <b>Use another device as a template</b>
              <small>
                Copy curated settings from a device that works. Secrets are never copied.
              </small>
            </span>
          </summary>
          <TemplateCopy
            device={selectedDevice}
            devices={devices}
            onChanged={() => void refreshSettings(false)}
          />
        </details>
      )}
      {role === "admin" && selectedDevice && totalBasketCount > 0 && (
        <BasketBar
          count={totalBasketCount}
          deviceName={selectedDevice.name}
          busy={busy}
          onDiscard={discardChanges}
          onReview={startReview}
        />
      )}
      <SettingsReviewDrawer
        open={role === "admin" && reviewOpen}
        onClose={() => {
          setReviewOpen(false);
          setPendingDisruptiveUndoId(null);
        }}
        device={selectedDevice}
        settings={settings}
        changedFields={changedFields}
        drafts={drafts}
        sectionOps={sectionOps}
        hasDisruptiveChange={hasDisruptiveChange}
        reconnectNote={serverWantsAck && !preview}
        ackDisruption={ackDisruption}
        onAckDisruptionChange={setAckDisruption}
        needsRouterMoveAck={needsRouterMoveAck}
        ackRouterMove={ackRouterMove}
        onAckRouterMoveChange={setAckRouterMove}
        hasAddressChange={hasAddressChange}
        addressChange={addressChange}
        defaultRouteChange={defaultRouteChange}
        managementChange={managementChange}
        typedName={typedName}
        onTypedNameChange={setTypedName}
        busy={busy}
        staleError={staleError}
        onReloadKeepingDrafts={() => void refreshSettings(true)}
        errorMessage={message?.tone === "error" ? message.text : ""}
        noticeMessage={message?.tone === "notice" ? message.text : ""}
        preview={preview}
        applyPhase={applyPhase}
        applyResult={applyResult}
        pendingDisruptiveUndoId={pendingDisruptiveUndoId}
        ackUndoDisruption={ackUndoDisruption}
        onAckUndoDisruptionChange={setAckUndoDisruption}
        onConfirmDisruptiveUndo={() => {
          if (pendingDisruptiveUndoId !== null) void undoBatch(pendingDisruptiveUndoId, true);
        }}
        onCancelDisruptiveUndo={() => setPendingDisruptiveUndoId(null)}
        onPreview={(e) => void doPreview(e)}
        onApply={() => void applyPreview()}
        onUndo={(id) => void undoBatch(id)}
      />
    </div>
  );
}
