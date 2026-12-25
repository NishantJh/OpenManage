import { useEffect, useRef, useState } from "react";
import { Download, ListChecks, Package, PackageSearch, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { navigate, SECTION_HOME_EVENT } from "../nav";
import type {
  Device,
  FirmwareInventory,
  FirmwareInventoryResult,
  FirmwareSettings,
  FirmwareStockDiff,
  Role,
} from "../types";
import UpgradePlan from "./UpgradePlan";
import DesiredPackageSet from "./DesiredPackageSet";
import FeedInstallCard from "./FeedInstallCard";
import PackageRemovalCard from "./PackageRemovalCard";
import {
  rememberDevice,
  rememberedDevice,
  artKind,
  Button,
  Callout,
  Card,
  DataTable,
  DeviceArt,
  EmptyState,
  Select,
  StatusPill,
  FlowShell,
  firmwareCardStatus,
  shortTime,
  Loading,
} from "./ui";

const space = (kb: number) =>
  kb < 1024
    ? kb + " KiB"
    : kb < 1024 * 1024
      ? (kb / 1024).toFixed(kb < 10240 ? 1 : 0) + " MiB"
      : (kb / 1024 / 1024).toFixed(1) + " GiB";

function List({
  title,
  items,
  empty,
  note,
}: {
  title: string;
  items: string[];
  empty: string;
  note?: string;
}) {
  return (
    <Card
      className="firmware-list"
      icon={<Package size={16} aria-hidden="true" />}
      tone="blue"
      title={title}
      subtitle={note}
      action={
        <StatusPill tone="mute" dot={false}>
          {items.length}
        </StatusPill>
      }
    >
      <div className="firmware-items">
        {items.length ? (
          items.map((i) => <code key={i}>{i}</code>)
        ) : (
          <p className="empty-line">{empty}</p>
        )}
      </div>
    </Card>
  );
}

// Firmware and package inventory of one device at a time. Reading it is read-only on
// the device; operators and administrators can read it again, everyone can view it.
// "update" is the simple page: pick a device, pick a release, install. "advanced" shows what the
// device has installed and the desired package set.
export default function DeviceFirmware({
  view,
  devices,
  role,
  ready = new Set<string>(),
  checked = true,
  singleDevice,
  onChanged,
  simple = false,
}: {
  view: "update" | "advanced";
  devices: Device[];
  role: Role;
  // Devices with a newer release the store already knows about (from the attention items).
  ready?: Set<string>;
  // False when the release list was not read, so no device may be called "Latest".
  checked?: boolean;
  // Set when mounted inside one device's tab so the fleet picker is skipped (audit P5).
  singleDevice?: boolean;
  onChanged: () => void;
  simple?: boolean;
}) {
  const enrolled = devices.filter((d) => d.status !== "unknown");
  const scopedSingle = singleDevice ?? devices.length === 1;
  const [picked, setPicked] = useState(view !== "update" || scopedSingle);
  const [deviceId, setDeviceId] = useState(""),
    [inventory, setInventory] = useState<FirmwareInventory | null>(null),
    [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false),
    [showAll, setShowAll] = useState(false),
    [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null);
  const [settings, setSettings] = useState<FirmwareSettings | null>(null),
    [flowStep, setFlowStep] = useState(1);
  useEffect(() => {
    apiJSON<FirmwareSettings>(
      "/api/firmware/settings",
      "GET",
      undefined,
      "Could not load firmware settings",
    )
      .then(setSettings)
      .catch(() => {});
  }, []);
  // The sidebar's Updates link returns to the device cards even when the address is already
  // /firmware and the page stays mounted.
  useEffect(() => {
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail !== "updates") return;
      setPicked(false);
      setFlowStep(1);
    };
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => window.removeEventListener(SECTION_HOME_EVENT, onHome);
  }, []);
  const current = useRef(""),
    device = enrolled.find((d) => d.id === deviceId) ?? null,
    canRead = role === "admin" || role === "operator";
  useEffect(() => {
    if (picked && !device && enrolled.length) setDeviceId(rememberedDevice(enrolled));
  }, [picked, enrolled.map((d) => d.id).join()]);
  async function load() {
    if (!deviceId) return;
    const id = deviceId;
    setLoading(true);
    try {
      const data = await apiJSON<{ inventory: FirmwareInventory | null }>(
        "/api/devices/" + id + "/firmware-inventory",
        "GET",
        undefined,
        "Could not load the firmware inventory",
      );
      if (current.current === id) setInventory(data.inventory);
    } catch (e) {
      if (current.current === id)
        setMessage({
          tone: "error",
          text: e instanceof Error ? e.message : "Could not load the firmware inventory",
        });
    } finally {
      if (current.current === id) setLoading(false);
    }
  }
  useEffect(() => {
    current.current = deviceId;
    setInventory(null);
    setMessage(null);
    setBusy(false);
    setShowAll(false);
    void load();
  }, [deviceId]);
  async function read() {
    const id = deviceId;
    setBusy(true);
    setMessage(null);
    try {
      const data = await apiJSON<FirmwareInventoryResult>(
        "/api/devices/" + id + "/firmware-inventory",
        "POST",
        undefined,
        "Could not read the device",
      );
      if (current.current !== id) return;
      setInventory(data.inventory);
      setMessage({
        tone: "notice",
        text: data.first
          ? "Inventory stored."
          : data.changed
            ? "The device changed since the last read; the new inventory is stored."
            : "Nothing changed since the last read.",
      });
      onChanged();
    } catch (e) {
      if (current.current === id)
        setMessage({
          tone: "error",
          text: e instanceof Error ? e.message : "Could not read the device",
        });
    } finally {
      if (current.current === id) setBusy(false);
    }
  }
  const m = inventory?.manifest;
  // The comparison with the official image needs the build server; without it the lists below
  // fall back to what the device's own image shows.
  const [stock, setStock] = useState<FirmwareStockDiff | null>(null),
    [stockError, setStockError] = useState("");
  useEffect(() => {
    setStock(null);
    setStockError("");
    if (view !== "advanced" || !inventory || !canRead || !settings?.build_server_enabled) return;
    const id = deviceId,
      invID = inventory.id;
    let live = true;
    apiJSON<FirmwareStockDiff>(
      "/api/devices/" + id + "/firmware-stock-diff",
      "GET",
      undefined,
      "Could not compare with the official image",
    )
      .then((d) => {
        if (live && current.current === id && d.inventory_id === invID) setStock(d);
      })
      .catch((e) => {
        if (live && current.current === id)
          setStockError(
            e instanceof Error ? e.message : "Could not compare with the official image",
          );
      });
    return () => {
      live = false;
    };
  }, [view, inventory?.id, deviceId, settings?.build_server_enabled, canRead]);
  const added = new Set(stock?.added ?? []);
  const controls = (
    <div className="ui-controls-row">
      {view === "update" && !scopedSingle && (
        <Button variant="secondary" onClick={() => setPicked(false)}>
          Back to devices
        </Button>
      )}
      {devices.length > 1 && (
        <Select
          label="Device"
          value={deviceId}
          onChange={(v) => {
            rememberDevice(v);
            setDeviceId(v);
          }}
          disabled={!enrolled.length}
          options={enrolled.map((d) => ({ value: d.id, label: d.name }))}
        />
      )}
      {canRead && (
        <Button busy={busy} variant="primary" onClick={() => read()} disabled={busy || !deviceId}>
          {busy ? (
            "Reading…"
          ) : (
            <>
              <RefreshCw size={15} /> Read from device
            </>
          )}
        </Button>
      )}
    </div>
  );
  const noInventory = Boolean(enrolled.length) && !loading && !m,
    emptyHint = (
      <p className="muted firmware-empty-hint">
        <PackageSearch size={15} /> No inventory yet.
        {canRead ? " Read from device to see its release and packages." : ""}
      </p>
    );
  const softwareBanner = m?.extroot
    ? {
        tone: "error" as const,
        text: "This device keeps its packages on external storage (extroot). Firmware upgrades will not be offered for it.",
      }
    : message
      ? {
          tone: message.tone === "error" ? ("error" as const) : ("info" as const),
          text: message.text,
        }
      : !m
        ? null
        : !m.rom_known
          ? {
              tone: "info" as const,
              text: "This device has no read-only firmware image to compare with, so packages you added and defaults you removed cannot be told apart from the image.",
            }
          : !stock && canRead && stockError
            ? {
                tone: "info" as const,
                text: "Could not compare with the official image: " + stockError,
              }
            : !stock && canRead && !settings?.build_server_enabled
              ? {
                  tone: "info" as const,
                  text: "Turn on the build server in the update plan above to compare this device with the official image. Until then these lists come from the device's own image copy and can include packages that were installed and removed separately.",
                }
              : null;

  if (view !== "update") {
    return (
      <div className="device-firmware">
        <Card
          icon={<PackageSearch size={16} aria-hidden="true" />}
          tone="orange"
          title="Software on this device"
          subtitle="What the device runs today. Reading it changes nothing on the device."
          action={controls}
        >
          <div className="upgrade-body">
            {noInventory && emptyHint}
            {softwareBanner && (
              <Callout tone={softwareBanner.tone} className="backup-message">
                {softwareBanner.text}
              </Callout>
            )}
            {!enrolled.length ? (
              <p className="empty-line">Enroll a device to see its firmware.</p>
            ) : loading ? (
              <p className="empty-line">
                <Loading />
              </p>
            ) : !m ? null : (
              <>
                <dl className="firmware-facts-dl">
                  <div>
                    <dt>Release</dt>
                    <dd>
                      <b>OpenWrt {m.release}</b>
                      <span>{m.revision}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>Device</dt>
                    <dd>
                      <b>{m.model || device?.model || "—"}</b>
                      <span>{m.board_name || "board name not reported"}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>Target</dt>
                    <dd>
                      <b>{m.target || "—"}</b>
                      <span>{m.arch}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>Package manager</dt>
                    <dd>
                      <b>{m.package_manager}</b>
                      <span>{m.packages.length} packages installed</span>
                    </dd>
                  </div>
                  <div>
                    <dt>Free flash</dt>
                    <dd>
                      <b>{space(m.overlay_free_kb)}</b>
                      <span>of {space(m.overlay_total_kb)}</span>
                    </dd>
                  </div>
                  <div>
                    <dt>Free memory</dt>
                    <dd>
                      <b>{space(m.mem_available_kb)}</b>
                      <span>of {space(m.mem_total_kb)}</span>
                    </dd>
                  </div>
                </dl>
                <p className="firmware-read">
                  Read {shortTime(inventory!.captured_at)} · last matched{" "}
                  {shortTime(inventory!.last_verified_at)}
                </p>
                {stock && (
                  <p className="firmware-read">
                    Compared with the official OpenWrt {stock.release} image for{" "}
                    {stock.profile_title || stock.profile} ({stock.stock_count} default packages).
                    Packages you installed and later removed do not appear.
                    {stock.note ? " " + stock.note : ""}
                  </p>
                )}
              </>
            )}
          </div>
        </Card>
        {device && role === "admin" && (
          <FeedInstallCard
            key={device.id}
            devices={enrolled}
            deviceId={device.id}
            onInstalled={() => void load()}
          />
        )}
        {device && (
          <DesiredPackageSet
            deviceId={device.id}
            deviceName={device.name}
            role={role}
            onChanged={onChanged}
          />
        )}
        {m && (
          <>
            <PackageRemovalCard
              deviceId={deviceId}
              deviceName={device?.name ?? ""}
              role={role}
              packages={m.user_installed.map((n) => ({
                name: n,
                version: m.packages.find((p) => p.name === n)?.version ?? "",
              }))}
              onRemoved={() => void load()}
            />
            <div className="firmware-grid">
              {stock ? (
                <>
                  <List
                    title="Added to the stock image"
                    items={stock.added}
                    empty="None. The device has only what the official image has."
                    note="add these to a new image"
                  />
                  <List
                    title="Removed from the stock image"
                    items={stock.removed}
                    empty="None."
                    note="leave these out with a minus sign"
                  />
                </>
              ) : (
                <>
                  <List
                    title="Installed by you"
                    items={m.user_installed}
                    empty="None. Everything on the device came with the firmware image."
                    note="kept on upgrade"
                  />
                  <List
                    title="Removed from the image"
                    items={m.removed_defaults}
                    empty={m.rom_known ? "None." : "Unknown on this device."}
                    note="left out on upgrade"
                  />
                </>
              )}
              <List
                title="Custom feeds"
                items={m.custom_feeds}
                empty="None."
                note="credentials hidden"
              />
              <List
                title="Files kept on upgrade"
                items={m.keep_list}
                empty="Only the standard configuration files."
                note="/etc/sysupgrade.conf"
              />
            </div>
            <Card
              className="firmware-all"
              icon={<ListChecks size={16} aria-hidden="true" />}
              tone="slate"
              title={"All packages (" + m.packages.length + ")"}
              action={
                <Button size="sm" variant="secondary" onClick={() => setShowAll((v) => !v)}>
                  {showAll ? "Hide" : "Show"}
                </Button>
              }
            >
              {showAll && (
                <DataTable<(typeof m.packages)[number]>
                  rowKey={(p) => p.name}
                  rows={m.packages}
                  columns={[
                    { key: "pkg", label: "Package", render: (p) => p.name },
                    {
                      key: "version",
                      label: "Version",
                      render: (p) => <code>{p.version || "—"}</code>,
                    },
                    {
                      key: "flags",
                      label: "",
                      render: (p) => (
                        <>
                          {added.has(p.name) && <span className="drift-tag">ADDED</span>}
                          {!stock && p.user_installed && <span className="drift-tag">YOURS</span>}
                          {p.hold && <span className="drift-tag">HELD</span>}
                        </>
                      ),
                    },
                  ]}
                />
              )}
            </Card>
          </>
        )}
      </div>
    );
  }
  const content = (
    <>
      <div className="section-head firmware-stepper-controls">
        <p className="muted">
          OpenManage reads what the device has now, so nothing you installed is lost.
        </p>
        {controls}
      </div>
      {noInventory && emptyHint}
      {message && (
        <Callout tone={message.tone === "error" ? "error" : "info"} className="backup-message">
          {message.text}
        </Callout>
      )}
      {!enrolled.length ? (
        <div className="table-card">
          <p className="empty-line">Enroll a device to see its firmware.</p>
        </div>
      ) : loading ? (
        <div className="table-card">
          <p className="empty-line">
            <Loading />
          </p>
        </div>
      ) : !m ? null : (
        <>
          <p className="firmware-read">
            {device?.name} runs OpenWrt {m.release}
            {m.model ? " on " + m.model : ""}. Read {shortTime(inventory!.captured_at)}.
          </p>
          {m.extroot && (
            <Callout tone="error">
              This device keeps its packages on external storage (extroot). Firmware upgrades will
              not be offered for it.
            </Callout>
          )}
          <UpgradePlan
            deviceId={deviceId}
            deviceName={device?.name ?? ""}
            deviceRole={device?.role}
            inventory={inventory!}
            role={role}
            settings={settings}
            simple={simple}
            onSettings={(s) => {
              setSettings(s);
              onChanged();
            }}
            onStep={setFlowStep}
          />
        </>
      )}
    </>
  );
  if (!picked) {
    return (
      <div className="device-firmware">
        <Card
          icon={<Download size={16} aria-hidden="true" />}
          tone="orange"
          title="Update one device"
          subtitle="Pick a device. Nothing installs until you review its plan and type the name."
        >
          {enrolled.length === 0 ? (
            <EmptyState
              picture="devices"
              title="Enroll a device to update its firmware."
              action={<Button onClick={() => navigate("/devices")}>Open Devices</Button>}
            />
          ) : (
            <div className="firmware-device-cards">
              {enrolled.map((d) => {
                const hasUpdate = ready.has(d.id);
                const status = firmwareCardStatus(d.firmware, hasUpdate, checked);
                const artState =
                  d.status === "offline"
                    ? "offline"
                    : d.config_drift || hasUpdate
                      ? "attention"
                      : "online";
                return (
                  <Button
                    key={d.id}
                    variant="tile"
                    className="firmware-device-card"
                    onClick={() => {
                      rememberDevice(d.id);
                      setDeviceId(d.id);
                      setFlowStep(1);
                      setPicked(true);
                    }}
                  >
                    <DeviceArt kind={artKind(d.role, d.model)} state={artState} size={56} />
                    <span className="firmware-device-name">{d.name}</span>
                    <span className="firmware-device-model" title={d.model || d.address}>
                      {d.model || d.address}
                    </span>
                    <StatusPill tone={status.tone}>{status.label}</StatusPill>
                  </Button>
                );
              })}
            </div>
          )}
        </Card>
      </div>
    );
  }
  return (
    <div className="device-firmware">
      <FlowShell
        embedded
        eyebrow="UPDATE ONE DEVICE"
        title="Update one device"
        subtitle="Nothing installs until you review the plan and type the device name."
        art={<DeviceArt kind={artKind(device?.role, device?.model)} size={72} />}
        steps={["Choose the release", "Get ready", "Update"]}
        step={flowStep}
      >
        {content}
      </FlowShell>
    </div>
  );
}
