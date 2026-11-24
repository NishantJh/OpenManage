import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  ChevronDown,
  Eye,
  Flame,
  History,
  Network,
  Package,
  RefreshCw,
  Router,
  ShieldCheck,
  SlidersHorizontal,
  Undo2,
  Wifi,
  Wrench,
  Copy,
} from "lucide-react";
import { apiJSON } from "../api";
import type {
  ConfigChangeBatchRecord,
  Device,
  DeviceSettings,
  DeviceSettingsSchema,
  SettingField,
} from "../types";
import { deviceTabPath, navigate } from "../nav";
import TimezoneInput from "./TimezoneInput";
import TemplateCopy from "./TemplateCopy";
import FasterRoutingCard from "./FasterRoutingCard";
import {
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
  TextInput,
  useAutoClear,
  shortTime,
  useConfirm,
  useMediaQuery,
} from "./ui";
import { normalizeTimezone } from "../timezone";
import {
  catalogGroupName,
  filterCatalog,
  orderCatalog,
  panelSections,
} from "./deviceSettingsCatalog";
import "../settings.css";

function deviceFromPath() {
  const match = window.location.pathname.match(/^\/settings\/([^/]+)\/?$/);
  if (!match) return "";
  try {
    return decodeURIComponent(match[1]);
  } catch {
    return match[1];
  }
}

function pageFromQuery() {
  return new URLSearchParams(window.location.search).get("page") ?? "";
}

function fieldValue(settings: DeviceSettings | null, field: SettingField) {
  const section = settings?.packages[field.config]?.sections.find((s) => s.name === field.section);
  if (!section) return "Not on this device";
  const option = section?.options.find((o) => o.name === field.option);
  if (field.secret || option?.secret) return "Hidden · secret value";
  if (!option) return "Not set";
  return nice(option.value ?? "(empty)");
}

function rawFieldValue(settings: DeviceSettings, field: SettingField): string | null {
  const section = settings.packages[field.config]?.sections.find((s) => s.name === field.section);
  if (!section) return null;
  const option = section.options.find((o) => o.name === field.option);
  if (option?.secret || field.secret) return null;
  return option?.value ?? "";
}

function SettingInput({
  field,
  value,
  disabled,
  onChange,
  inputId,
  describedBy,
}: {
  field: SettingField;
  value: string;
  disabled: boolean;
  onChange: (value: string) => void;
  inputId?: string;
  describedBy?: string;
}) {
  if (field.key === "system.timezone")
    return <TimezoneInput value={value} onChange={onChange} disabled={disabled} />;
  if (field.kind === "enum") {
    const options = field.options ?? [];
    return (
      <Select
        ariaLabel={niceLabel(field.label)}
        id={inputId}
        ariaDescribedBy={describedBy}
        value={value}
        disabled={disabled}
        onChange={onChange}
        options={[
          ...(options.includes(value)
            ? []
            : [
                {
                  value,
                  label: value ? nice(value) + " (current)" : "Choose a value",
                  disabled: !value,
                },
              ]),
          ...options.map((option) => ({ value: option, label: nice(option) })),
        ]}
      />
    );
  }
  if (field.kind === "bool")
    return (
      <Select
        ariaLabel={niceLabel(field.label)}
        id={inputId}
        ariaDescribedBy={describedBy}
        value={value}
        disabled={disabled}
        onChange={onChange}
        options={[
          ...(["0", "1"].includes(value) ? [] : [{ value, label: "Not set", disabled: true }]),
          { value: "0", label: "Off" },
          { value: "1", label: "On" },
        ]}
      />
    );
  if (field.kind === "list")
    return (
      <textarea
        id={inputId}
        aria-label={niceLabel(field.label)}
        aria-describedby={describedBy}
        rows={3}
        maxLength={1024}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      />
    );
  return (
    <TextInput
      ariaLabel={niceLabel(field.label)}
      id={inputId}
      ariaDescribedBy={describedBy}
      type={field.kind === "int" ? "number" : "text"}
      inputMode={field.kind === "ipv4" ? "decimal" : undefined}
      min={field.min}
      max={field.max}
      step={field.kind === "int" ? 1 : undefined}
      maxLength={1024}
      value={value}
      disabled={disabled}
      onChange={onChange}
    />
  );
}

const pageIcons: Record<string, typeof Router> = {
  interfaces: Network,
  dhcp: Router,
  wireless: Wifi,
  system: SlidersHorizontal,
  firewall: Flame,
  software: Package,
  advanced: Wrench,
};
const friendly: Record<string, string> = {
  psk2: "WPA2",
  psk: "WPA",
  sae: "WPA3",
  "sae-mixed": "WPA2/WPA3 mixed",
  owe: "Open encrypted (OWE)",
  none: "Open (no password)",
  HT20: "20 MHz",
  HT40: "40 MHz",
  VHT20: "20 MHz",
  VHT40: "40 MHz",
  VHT80: "80 MHz",
  VHT160: "160 MHz",
  HE20: "20 MHz",
  HE40: "40 MHz",
  HE80: "80 MHz",
  HE160: "160 MHz",
  static: "Fixed address",
  dhcp: "Automatic (DHCP)",
  pppoe: "PPPoE (internet login)",
  auto: "Automatic",
};
const nice = (v: string) => friendly[v] ?? v;
// Network labels from the API start with the raw UCI section ("lan protocol"); show "LAN: Protocol".
const sectionNames: Record<string, string> = {
  lan: "LAN",
  wan: "Internet (WAN)",
  wan6: "Internet (WAN, IPv6)",
  guest: "Guest",
  loopback: "Loopback",
};
function niceLabel(l: string) {
  const m = /^([a-z][a-z0-9_]*) (.+)$/.exec(l);
  if (!m) return l;
  const rest = m[2];
  return (
    (sectionNames[m[1]] ?? m[1].charAt(0).toUpperCase() + m[1].slice(1)) +
    ": " +
    rest.charAt(0).toUpperCase() +
    rest.slice(1)
  );
}
const batchStatusTone: Record<ConfigChangeBatchRecord["status"], string> = {
  previewed: "unknown",
  applying: "degraded",
  applied: "online",
  rolled_back: "degraded",
  failed: "offline",
  expired: "unknown",
};
const batchStatusText: Record<ConfigChangeBatchRecord["status"], string> = {
  previewed: "PREVIEWED",
  applying: "APPLYING",
  applied: "APPLIED",
  rolled_back: "ROLLED BACK",
  failed: "FAILED",
  expired: "EXPIRED",
};

export default function DeviceSettings({
  devices,
  role,
  simple = false,
  onRead,
}: {
  devices: Device[];
  role: string;
  simple?: boolean;
  onRead?: (read: { at: string; source: string } | null) => void;
}) {
  const [deviceId, setDeviceId] = useState(deviceFromPath),
    [schema, setSchema] = useState<DeviceSettingsSchema | null>(null),
    [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [pageKey, setPageKey] = useState(() => pageFromQuery() || "interfaces"),
    [sectionKey, setSectionKey] = useState(""),
    [query, setQuery] = useState(""),
    [reviewOpen, setReviewOpen] = useState(false),
    [loadingSchema, setLoadingSchema] = useState(true),
    [loadingSettings, setLoadingSettings] = useState(false),
    [error, setError] = useState("");
  const reviewRef = useRef<HTMLFormElement>(null);
  const pickerRef = useRef<HTMLDetailsElement>(null);
  const phone = useMediaQuery(PHONE_QUERY);
  const [drafts, setDrafts] = useState<Record<string, string>>({}),
    [preview, setPreview] = useState<ConfigChangeBatchRecord | null>(null),
    [history, setHistory] = useState<ConfigChangeBatchRecord[]>([]);
  const [unlockedFields, setUnlockedFields] = useState<Record<string, boolean>>({});
  const [ackDisruption, setAckDisruption] = useState(false),
    [ackRouterMove, setAckRouterMove] = useState(false),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null);
  useAutoClear(message?.tone === "notice", () => setMessage(null));
  const { confirm, dialog } = useConfirm();
  const [typedName, setTypedName] = useState(""),
    [addressChange, setAddressChange] = useState(false),
    [managementChange, setManagementChange] = useState(false);
  const enrolled = useMemo(() => devices.filter((d) => d.has_key), [devices]);

  useEffect(() => {
    const onPop = () => {
      setDeviceId(deviceFromPath());
      setPageKey(pageFromQuery() || "interfaces");
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  useEffect(() => {
    setSectionKey("");
    setReviewOpen(false);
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
    setUnlockedFields({});
    setPreview(null);
    setHistory([]);
    setMessage(null);
    setAckDisruption(false);
    apiJSON<DeviceSettings>(
      "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
      "GET",
      undefined,
      "Could not read device settings",
      { signal: controller.signal },
    )
      .then((data) => {
        setSettings(data);
        onRead?.({ at: data.read_at, source: data.read_source });
        // The page shows the stored read at once, then asks the device for a fresh one. The
        // fresh read replaces the settings only; edits already typed stay.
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
            setSettings((cur) => (cur && cur.read_at === fresh.read_at ? cur : fresh));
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
  }, [deviceId, onRead]);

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
  const allPages = orderCatalog(rawPages);
  // Simple mode hides the Raw UCI menu entry; a direct ?page=advanced link still opens it.
  const pages = simple ? allPages.filter((p) => p.key !== "advanced") : allPages;
  const current = allPages.find((p) => p.key === pageKey) ?? pages[0];
  const selectedDevice = devices.find((d) => d.id === deviceId);
  const packageNames =
    current?.key === "advanced" ? Object.keys(settings?.packages ?? {}) : (current?.packages ?? []);
  const pageFields =
    current?.key === "wireless"
      ? (settings?.fields ?? [])
      : current?.key === "interfaces"
        ? (settings?.interface_fields ?? [])
        : current?.key === "dhcp"
          ? (settings?.dhcp_fields ?? [])
          : current?.key === "firewall"
            ? (settings?.firewall_fields ?? [])
            : (current?.fields ?? []);
  const fieldsFor = (key: string, fallback?: SettingField[]) =>
    key === "wireless"
      ? (settings?.fields ?? [])
      : key === "interfaces"
        ? (settings?.interface_fields ?? [])
        : key === "dhcp"
          ? (settings?.dhcp_fields ?? [])
          : key === "firewall"
            ? (settings?.firewall_fields ?? [])
            : (fallback ?? []);
  const pendingFor = (key: string, fallback?: SettingField[]) =>
    settings
      ? fieldsFor(key, fallback).filter((f) => {
          const v = rawFieldValue(settings, f);
          return f.editable && v !== null && drafts[f.key] !== undefined && drafts[f.key] !== v;
        }).length
      : 0;
  // The catalog is searched by page name and by every field the device has on that page.
  const catalogPages = orderCatalog(
    filterCatalog(
      pages.map((page) => ({ ...page, fields: fieldsFor(page.key, page.fields) })),
      query,
    ),
  );
  const sections = current ? panelSections(current.key, pageFields) : [];
  const activeSection = sections.some((s) => s.key === sectionKey)
    ? sectionKey
    : (sections[0]?.key ?? "");
  const visiblePageFields = activeSection
    ? pageFields.filter((f) => f.group === activeSection)
    : pageFields;
  // One basket for the whole device: edits on any page count, and a review sends them all.
  const changedFields = settings
    ? allPages.flatMap((page) =>
        fieldsFor(page.key, page.fields).filter((f) => {
          const currentValue = rawFieldValue(settings, f);
          return (
            f.editable &&
            currentValue !== null &&
            drafts[f.key] !== undefined &&
            drafts[f.key] !== currentValue
          );
        }),
      )
    : [];
  const hasDisruptiveChange = changedFields.some((f) => f.risk === "disruptive");
  const hasAddressChange = changedFields.some((f) => f.risk === "management");
  const hasManagementMove = changedFields.some((f) => f.management);
  // Moving the router (or the device that hands out addresses) cuts every device off until it
  // reconnects, so it has its own tick box. The server refuses the preview without it.
  const needsRouterMoveAck =
    hasAddressChange && (selectedDevice?.role === "router" || Boolean(selectedDevice?.dhcp_host));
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

  async function refreshSettings() {
    if (!deviceId) return;
    setLoadingSettings(true);
    setError("");
    try {
      // Ask the device for a fresh read first; if it cannot be reached the stored one is shown.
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
      setDrafts({});
      setUnlockedFields({});
      setPreview(null);
      setReviewOpen(false);
      setAckDisruption(false);
      setTypedName("");
      setAddressChange(false);
      setManagementChange(false);
    } catch (e) {
      setSettings(null);
      setError(e instanceof Error ? e.message : "Could not refresh device settings");
    } finally {
      setLoadingSettings(false);
    }
  }

  async function loadHistory() {
    if (!deviceId || role !== "admin") return;
    try {
      setHistory(
        await apiJSON<ConfigChangeBatchRecord[]>(
          "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches",
          "GET",
          undefined,
          "Could not load settings history",
        ),
      );
    } catch {
      /* History does not block reading or editing. */
    }
  }

  async function doPreview(e?: FormEvent) {
    e?.preventDefault();
    if (!settings || !changedFields.length) return;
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
    setPreview(null);
    const baseVersions = Object.fromEntries(
      Object.entries(settings.packages).map(([name, pkg]) => [name, pkg.version]),
    );
    try {
      const data = await apiJSON<ConfigChangeBatchRecord>(
        "/api/devices/" + encodeURIComponent(deviceId) + "/config-change-batches",
        "POST",
        {
          base_versions: baseVersions,
          changes: changedFields.map((f) => ({
            setting: f.key,
            value: normalized.get(f.key) ?? drafts[f.key],
            unlock_existing:
              f.unlock_required && rawFieldValue(settings, f) !== ""
                ? Boolean(unlockedFields[f.key])
                : false,
          })),
          acknowledge_disruption: ackDisruption,
          confirm_name: typedName,
          acknowledge_router_move: needsRouterMoveAck && ackRouterMove,
        },
        "Could not preview the settings changes",
      );
      setPreview(data);
      setAddressChange(hasAddressChange);
      setManagementChange(hasManagementMove);
      setReviewOpen(false);
      await loadHistory();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not preview the settings changes",
      });
    } finally {
      setBusy(false);
    }
  }

  async function undoBatch(id: number, acknowledge = false) {
    setBusy(true);
    setMessage(null);
    setPreview(null);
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
      if (
        !acknowledge &&
        text.startsWith("acknowledge that") &&
        (await confirm({
          title: "Preview the undo?",
          body: "Undoing this may make Wi-Fi clients reconnect. Continue to the preview?",
          confirmLabel: "Continue",
        }))
      ) {
        await undoBatch(id, true);
        return;
      }
      setMessage({ tone: "error", text });
    } finally {
      setBusy(false);
    }
  }

  async function applyPreview() {
    if (!preview) return;
    setBusy(true);
    setMessage(null);
    try {
      const data = await apiJSON<ConfigChangeBatchRecord>(
        "/api/devices/" +
          encodeURIComponent(deviceId) +
          "/config-change-batches/" +
          preview.id +
          "/apply",
        "POST",
        { confirm_name: typedName },
        "Could not apply the settings changes",
      );
      const notSaved =
        data.status === "applied" && data.detail.includes("inventory address could not be saved");
      setPreview(null);
      setMessage({
        tone: data.status === "applied" && !notSaved ? "notice" : "error",
        text:
          data.status === "applied"
            ? (notSaved
                ? "The device moved but its inventory address could not be saved: "
                : "Settings were applied, verified over a fresh connection, and confirmed. ") +
              data.detail
            : (data.status === "rolled_back" ? "Rolled back: " : "Not applied: ") +
              data.detail +
              ".",
      });
      setTypedName("");
      setAddressChange(false);
      setManagementChange(false);
      await refreshSettings();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not apply the settings changes",
      });
    } finally {
      setBusy(false);
      await loadHistory();
    }
  }

  function discardChanges() {
    setDrafts({});
    setUnlockedFields({});
    setPreview(null);
    setReviewOpen(false);
    setAckDisruption(false);
    setAckRouterMove(false);
    setTypedName("");
    setAddressChange(false);
    setManagementChange(false);
    setMessage(null);
  }

  // Plain changes go straight to the preview. Changes that need a tick box or the typed device
  // name open the review form first; the bar never applies anything by itself.
  function startReview() {
    setMessage(null);
    if (hasDisruptiveChange || needsRouterMoveAck || hasAddressChange) {
      setReviewOpen(true);
      return;
    }
    void doPreview();
  }

  useEffect(() => {
    if (reviewOpen) reviewRef.current?.scrollIntoView({ block: "center" });
  }, [reviewOpen]);

  function selectDevice(id: string) {
    setDrafts({});
    setUnlockedFields({});
    setPreview(null);
    setMessage(null);
    setAckDisruption(false);
    setTypedName("");
    setAddressChange(false);
    setManagementChange(false);
    setPageKey("interfaces");
    setDeviceId(id);
    navigate(id ? "/settings/" + encodeURIComponent(id) : "/settings");
  }

  // The sub-page is part of the address, so Raw UCI (and every other section) can be reloaded,
  // bookmarked and reached with the browser's back button instead of living only in component state.
  function selectPage(key: string) {
    pickerRef.current?.removeAttribute("open");
    setPageKey(key);
    setPreview(null);
    setUnlockedFields({});
    setAckDisruption(false);
    setMessage(null);
    const url = new URL(window.location.href);
    if (key === "interfaces") url.searchParams.delete("page");
    else url.searchParams.set("page", key);
    if (url.href !== window.location.href) window.history.pushState(null, "", url);
  }

  function catalogList() {
    return (
      <div className="settings-menu-list">
        {catalogPages.map((p, i) => {
          const Icon = pageIcons[p.key] ?? SlidersHorizontal;
          const group = catalogGroupName(p.group);
          const pending = pendingFor(p.key, p.fields);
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
                onClick={() => selectPage(p.key)}
              >
                <Icon size={16} />
                <span className="settings-menu-name">{p.label}</span>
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
    <div className={"device-settings" + (changedFields.length ? " has-basket" : "")}>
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
        <div className="notice">Enroll a device before viewing its settings.</div>
      )}
      {error && (
        <div className="error">
          {error}
          <Button size="sm" variant="secondary" onClick={() => selectDevice(deviceId)}>
            Retry
          </Button>
        </div>
      )}
      {deviceId && !error && loadingSettings && (
        <div className="health-loading">
          <RefreshCw size={16} /> Reading device settings…
        </div>
      )}
      {!loadingSchema && !schema && (
        <div className="notice">The settings schema is unavailable.</div>
      )}
      {schema && (
        <div className="settings-layout">
          <nav className="settings-menu" aria-label="Device settings sections">
            {phone ? (
              <details className="settings-picker" ref={pickerRef}>
                <summary>
                  <span className="settings-picker-name">{current?.label ?? "Settings"}</span>
                  {pendingFor(current?.key ?? "", current?.fields) > 0 && (
                    <span className="settings-pending">
                      {pendingFor(current?.key ?? "", current?.fields)}
                    </span>
                  )}
                  <ChevronDown size={16} />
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
          <section className="settings-content" aria-label={current?.label ?? "Settings"}>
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
                            : current?.key === "software"
                              ? "Software and package management are available on the Firmware page."
                              : current?.key === "advanced"
                                ? "The full device configuration, for experts. This is view-only; nothing here can be changed."
                                : "Shown as they are on the device right now. Passwords stay hidden; change Wi-Fi passwords on the Wi-Fi page."}
                </p>
                {settings && (
                  <div className="settings-read">
                    <small>
                      Last read from the device {shortTime(settings.read_at)}
                      {settings.read_source ? ` (${settings.read_source})` : ""}
                    </small>
                    <RefreshButton
                      onRefresh={() => {
                        setMessage(null);
                        return refreshSettings();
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
            {!deviceId ? (
              <div className="settings-empty">
                <Router size={24} />
                <b>Pick a device</b>
                <p>Choose a device above to see its settings.</p>
              </div>
            ) : null}
            {deviceId && settings && current?.key === "software" && (
              <div className="settings-empty">
                <p>Installed software and updates are managed on the Firmware page.</p>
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
                {securityWarning && <Callout tone="warn">{securityWarning}</Callout>}
                {current?.key === "firewall" && selectedDevice && (
                  <FasterRoutingCard
                    device={selectedDevice}
                    role={role}
                    simple={simple}
                    onApplied={() => void refreshSettings()}
                  />
                )}
                {pageFields.length > 0 && (
                  <div className="settings-fields">
                    {visiblePageFields.map((f, i) => {
                      const currentValue = rawFieldValue(settings, f),
                        editable = role === "admin" && f.editable && currentValue !== null;
                      const locked =
                        f.unlock_required && currentValue !== "" && !unlockedFields[f.key];
                      const edited =
                        currentValue !== null &&
                        drafts[f.key] !== undefined &&
                        drafts[f.key] !== currentValue;
                      return (
                        <Fragment key={f.key}>
                          {!sections.length &&
                            f.group &&
                            f.group !== visiblePageFields[i - 1]?.group && (
                              <div className="settings-field-group">
                                <b>{f.group}</b>
                              </div>
                            )}
                          <FieldRow
                            label={niceLabel(f.label)}
                            help={
                              edited ? "Was " + fieldValue(settings, f) + ". " + f.help : f.help
                            }
                            technical={f.key}
                            showTechnical={!simple}
                            state={edited ? "edited" : locked ? "locked" : undefined}
                            render={({ labelId, describedBy }) =>
                              editable ? (
                                <div
                                  className={
                                    "settings-editor-control" + (edited ? " is-edited" : "")
                                  }
                                >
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
                                      label={
                                        "Unlock this existing " + niceLabel(f.label) + " to edit it"
                                      }
                                    />
                                  )}
                                  <SettingInput
                                    field={f}
                                    value={drafts[f.key] ?? currentValue}
                                    disabled={busy || locked}
                                    inputId={labelId}
                                    describedBy={describedBy}
                                    onChange={(value) => {
                                      setDrafts((d) => ({ ...d, [f.key]: value }));
                                      setPreview(null);
                                      setMessage(null);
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
                )}
                {packageNames.length > 0 && (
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
                {role === "admin" && history.length > 0 && (
                  <div className="table-card settings-batch-history">
                    <div className="table-meta">
                      <span>
                        <History size={15} /> Recent changes
                      </span>
                      <span>Newest first</span>
                    </div>
                    <div className="table-scroll">
                      <table>
                        <thead>
                          <tr>
                            <th>CHANGES</th>
                            <th>RESULT</th>
                            <th>WHEN</th>
                          </tr>
                        </thead>
                        <tbody>
                          {history.slice(0, 10).map((change) => (
                            <tr key={change.id}>
                              <td>
                                {change.changes.map((c) => (
                                  <div className="settings-history-item" key={c.setting}>
                                    <b>{niceLabel(c.label)}</b>
                                    <span className="config-value">
                                      {nice(c.old_value || "(not set)")}
                                    </span>{" "}
                                    →{" "}
                                    <span className="config-value">
                                      {nice(c.new_value || "(empty)")}
                                    </span>
                                  </div>
                                ))}
                              </td>
                              <td>
                                <span className={"status " + batchStatusTone[change.status]}>
                                  <i />
                                  {batchStatusText[change.status]}
                                </span>
                                {change.undo_of && <small>Undo of #{change.undo_of}</small>}
                                {change.detail && <small>{change.detail}</small>}
                                {change.can_undo && (
                                  <div className="tools">
                                    <Button
                                      size="sm"
                                      variant="secondary"
                                      type="button"
                                      disabled={busy}
                                      onClick={() => void undoBatch(change.id)}
                                      title="Put the old values back. Preview first."
                                    >
                                      <Undo2 size={14} /> Undo
                                    </Button>
                                  </div>
                                )}
                              </td>
                              <td className="last-seen">
                                {shortTime(change.finished_at ?? change.created_at)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}
              </>
            )}
          </section>
        </div>
      )}
      {role === "admin" && changedFields.length > 0 && reviewOpen && (
        <form className="settings-batch-editor" ref={reviewRef} onSubmit={doPreview}>
          <div>
            <b>
              Review {changedFields.length} change{changedFields.length === 1 ? "" : "s"}
            </b>
            <p>
              Only the boxes you changed are sent. You will see a preview before anything happens.
              Changing this device's own address also needs you to type its name.
            </p>
          </div>
          {hasDisruptiveChange && (
            <Checkbox
              checked={ackDisruption}
              onChange={setAckDisruption}
              label="I understand these changes can disconnect wireless clients or interrupt network access while the device applies them."
            />
          )}
          {needsRouterMoveAck && (
            <Checkbox
              checked={ackRouterMove}
              onChange={setAckRouterMove}
              label="I understand this device is the router or hands out addresses: every device on the network loses internet until it reconnects."
            />
          )}
          {(hasAddressChange || addressChange) && (
            <label className="settings-risk-ack">
              Type <code>{selectedDevice?.name || "the device name"}</code> to confirm the network
              address change
              <input
                aria-label="Type the device name"
                autoComplete="off"
                value={typedName}
                onChange={(e) => setTypedName(e.target.value)}
              />
            </label>
          )}
          <Button
            variant="secondary"
            type="submit"
            disabled={
              busy ||
              !changedFields.length ||
              (hasDisruptiveChange && !ackDisruption) ||
              (needsRouterMoveAck && !ackRouterMove) ||
              (hasAddressChange && typedName !== (selectedDevice?.name ?? ""))
            }
          >
            <Eye size={15} /> Preview {changedFields.length || ""} change
            {changedFields.length === 1 ? "" : "s"}
          </Button>
        </form>
      )}
      {message && <div className={message.tone}>{message.text}</div>}
      {preview && (
        <div className="change-preview settings-batch-preview">
          <div>
            <b>
              {preview.undo_of ? "Undo preview" : "Settings preview"} · {preview.changes.length}{" "}
              change{preview.changes.length === 1 ? "" : "s"}
            </b>
            <div className="settings-batch-diff">
              {preview.changes.map((c) => (
                <div key={c.setting}>
                  <b>{niceLabel(c.label)}</b>
                  <span className="config-value">{nice(c.old_value || "(not set)")}</span> →{" "}
                  <span className="config-value">{nice(c.new_value || "(empty)")}</span>
                </div>
              ))}
            </div>
            <small className="field-help">
              Expires {shortTime(preview.expires_at)}. Applying arms a 60-second OpenWrt rollback
              and verifies over a fresh connection.
            </small>
            {managementChange && (
              <div className="notice">
                This moves the device. OpenManage reconnects at the new address before confirming;
                if it cannot, the rollback timer restores the old address. This batch cannot be
                undone from history.
              </div>
            )}
          </div>
          <Button
            variant="primary"
            type="button"
            disabled={busy || (addressChange && typedName !== (selectedDevice?.name ?? ""))}
            onClick={() => void applyPreview()}
          >
            <ShieldCheck size={15} /> {busy ? "Applying…" : "Apply with rollback"}
          </Button>
        </div>
      )}
      {role === "admin" && selectedDevice && (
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
            onChanged={() => void refreshSettings()}
          />
        </details>
      )}
      {role === "admin" && selectedDevice && changedFields.length > 0 && (
        <BasketBar
          count={changedFields.length}
          deviceName={selectedDevice.name}
          busy={busy}
          onDiscard={discardChanges}
          onReview={startReview}
        />
      )}
      {dialog}
    </div>
  );
}
