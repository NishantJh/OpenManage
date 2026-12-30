import { macText } from "./ipamMac";
import { isOfflineWakeable } from "./ipamWol";
import { ipamConflictFocus, ipamPoolFocus } from "../attentionTarget";
import { focusAttr } from "../focus";
import {
  Button,
  Callout,
  Card,
  CopyBlock,
  DataTable,
  EmptyState,
  Field,
  Menu,
  Modal,
  RefreshButton,
  SearchInput,
  Segmented,
  Select,
  StatusPill,
  Tabs,
  TextArea,
  TextInput,
  timeAgo,
  shortTime,
  useConfirm,
  Loading,
} from "./ui";
import StateFreshness from "./StateFreshness";
import UserFactLine from "./UserFactLine";
import RouterRequiredCard from "./RouterRequiredCard";
import DhcpHostPicker from "./DhcpHostPicker";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { MoreHorizontal, Network } from "lucide-react";
import { apiFetch, apiJSON } from "../api";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import { can } from "../permissions";
import { navigate } from "../nav";
import type {
  IpamAddress,
  IpamConflict,
  IpamFree,
  IpamPlan,
  IpamView,
  NetworkState,
  Role,
} from "../types";
import IpamAutoRules from "./IpamAuto";
import IpamTidy from "./IpamTidy";
import IpamReservationHistory from "./IpamReservationHistory";
import IpamPlanPanel, { PlanAutoRules } from "./IpamPlan";
import IpamHolders from "./IpamHolders";
import DeviceName, { marksFor } from "./DeviceName";
import IpamCheckQueue from "./IpamCheckQueue";
import IpamApOnlyTools from "./IpamApOnlyTools";
import IpamConflictFix from "./IpamConflictFix";
import ReserveAddress from "./ReserveAddress";
import "./ipam.css";
import { hostSlug } from "./ipamMac";
import IpamReservedList, { isReserved } from "./IpamReservedList";
import IpamReservations, { type ReservationDraft } from "./IpamReservations";

const sourceLabel: Record<string, string> = {
  lease: "DHCP lease",
  reservation: "Reservation",
  neighbour: "Neighbour table",
  imported: "Imported list",
  managed_device: "Managed device",
  note: "Note only",
};

const severityLabel: Record<string, string> = {
  problem: "Problem",
  warning: "Warning",
  note: "Note",
};

// Address list (writes are administrators only, see IpamReservations) built from each DHCP host's latest snapshot plus the lease and
// neighbour tables seen by the last client poll. Nothing here changes a device.
type Tab = "overview" | "addresses" | "reservations" | "plan" | "auto";
const tabs: { key: Tab; label: string; action?: string }[] = [
  { key: "overview", label: "Overview" },
  { key: "addresses", label: "Addresses" },
  { key: "reservations", label: "Reservations" },
  { key: "plan", label: "Address plan", action: "put_plan_role" },
  { key: "auto", label: "Automatic", action: "put_auto_rule" },
];
const tabShown = (t: (typeof tabs)[number]) => !t.action || can(t.action);
const tabKeys = tabs.map((t) => t.key as string);

// A row two devices claim lists each with its own marks, so the cell has none of its own.
function NameCell({
  row,
  children,
  extra,
}: {
  row: IpamAddress;
  children: ReactNode;
  extra: ReactNode;
}) {
  if (row.mac_names)
    return (
      <>
        {children}
        {extra}
      </>
    );
  return (
    <DeviceName vendor={row.vendor} type={row.type} extra={extra}>
      {children}
    </DeviceName>
  );
}

export function apOnlyReservationCandidates(addresses: IpamAddress[]) {
  return addresses
    .filter((a) => !(a.sources.length === 1 && a.sources[0] === "note"))
    .map((a) => ({
      ip: a.ip,
      name: a.hostname || a.label || a.name_suggestion || a.device_guess || "Unnamed device",
      mac: a.macs?.[0] ?? (a.mac_hint || "—"),
      subnet: a.subnet,
      vendor: a.vendor,
      type: a.type,
    }));
}

export function apOnlyCopyListText(addresses: IpamAddress[]): string {
  const rows = apOnlyReservationCandidates(addresses);
  if (rows.length === 0) return "";
  return rows.map((r) => `${r.ip}\t${r.name}\t${r.mac}`).join("\n");
}

export default function Ipam({
  role,
  onAddRouter,
  networkState: networkStateProp,
  initialView,
  initialTab,
  embedded = false,
}: {
  role: Role;
  onAddRouter?: () => void;
  networkState?: NetworkState | null;
  initialView?: IpamView;
  initialTab?: Tab;
  embedded?: boolean;
}) {
  const [view, setView] = useState<IpamView | null>(initialView ?? null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(!initialView),
    [query, setQuery] = useState("");
  const netCtx = useOptionalNetworkState();
  const netState = networkStateProp !== undefined ? networkStateProp : netCtx?.state;
  const [draft, setDraft] = useState<ReservationDraft | null>(null),
    [plan, setPlan] = useState<IpamPlan | null>(null),
    [tagError, setTagError] = useState("");
  const [noteEdit, setNoteEdit] = useState<{
      ip: string;
      label: string;
      note: string;
      was?: string[];
      isNew?: boolean;
    } | null>(null),
    [reserveAP, setReserveAP] = useState<{ ip: string; deviceId: string; name: string } | null>(
      null,
    ),
    [noteBusy, setNoteBusy] = useState(false),
    [noteError, setNoteError] = useState("");
  const formRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (draft) formRef.current?.scrollIntoView?.({ behavior: "smooth", block: "center" });
  }, [draft?.op, draft?.fromIP, draft?.targetIP]);
  const isAdmin = role === "admin";
  // Reservation writes have no action in permissions.go: their handlers gate on admin-only
  // operation roles, so these controls keep the admin check and are listed in the PR.
  const canNote = can("put_i_p_a_m_note");
  const canTag = can("put_plan_tag");
  const canWake = Boolean(view?.wol_unlocked) && can("wake_ipam_device");
  const showRowActions = canNote || canTag || isAdmin || canWake;
  const { confirm, dialog: confirmDialog } = useConfirm();
  const [wakeBusyIP, setWakeBusyIP] = useState("");
  const [wakeNotice, setWakeNotice] = useState<{ tone: "ok" | "warn"; text: string } | null>(null);
  const [wolInstall, setWolInstall] = useState<{
    deviceId: string;
    routerName: string;
    ip: string;
    confirmName: string;
    busy: boolean;
    error: string;
  } | null>(null);

  async function wakeDevice(a: IpamAddress) {
    const label = a.label || a.hostname || a.ip;
    const ok = await confirm({
      title: `Wake ${label}?`,
      body: `Send a Wake on LAN packet to ${label} (${a.ip}) from your router? This wakes sleeping devices that have Wake on LAN turned on.`,
      confirmLabel: "Wake",
    });
    if (!ok) return;
    setWakeBusyIP(a.ip);
    setWakeNotice(null);
    try {
      const r = await apiFetch("/api/ipam/wake", "POST", { ip: a.ip });
      const body = (await r.json().catch(() => ({}))) as {
        sent?: boolean;
        router_name?: string;
        missing_package?: string;
        device_id?: string;
        error?: string;
      };
      if (r.ok && body.sent) {
        setWakeNotice({
          tone: "ok",
          text: `Sent a Wake on LAN packet to ${label} from ${body.router_name || "the router"}.`,
        });
        return;
      }
      if (body.missing_package === "etherwake" && body.device_id) {
        if (isAdmin) {
          setWolInstall({
            deviceId: body.device_id,
            routerName: body.router_name || "the router",
            ip: a.ip,
            confirmName: "",
            busy: false,
            error: "",
          });
        } else {
          setWakeNotice({
            tone: "warn",
            text:
              body.error ||
              "Wake on LAN needs the etherwake package installed by an administrator.",
          });
        }
        return;
      }
      setWakeNotice({
        tone: "warn",
        text: body.error || "Could not send Wake on LAN packet.",
      });
    } catch {
      setWakeNotice({ tone: "warn", text: "Could not reach the server to send Wake on LAN." });
    } finally {
      setWakeBusyIP("");
    }
  }

  async function confirmInstallWol() {
    if (!wolInstall) return;
    setWolInstall((prev) => (prev ? { ...prev, busy: true, error: "" } : null));
    try {
      await apiJSON<{ installed: boolean }>(
        "/api/ipam/wake/install",
        "POST",
        { device_id: wolInstall.deviceId, confirm_name: wolInstall.confirmName.trim() },
        "Could not install etherwake",
      );
      const routerName = wolInstall.routerName;
      setWolInstall(null);
      setWakeNotice({
        tone: "ok",
        text: `Installed etherwake on ${routerName}. Press Wake again to wake the device.`,
      });
    } catch (e) {
      setWolInstall((prev) =>
        prev
          ? {
              ...prev,
              busy: false,
              error: e instanceof Error ? e.message : "Could not install etherwake",
            }
          : null,
      );
    }
  }
  const [tab, setTab] = useState<Tab>(() => {
    if (initialTab) return initialTab;
    const t = new URLSearchParams(window.location.search).get("tab") ?? "";
    const k = (tabKeys.includes(t) ? t : "overview") as Tab;
    const found = tabs.find((x) => x.key === k);
    return found && tabShown(found) ? k : "overview";
  });
  const changeTab = (t: Tab) => {
    setTab(t);
    const u = new URL(window.location.href);
    u.searchParams.set("tab", t);
    window.history.replaceState(null, "", u);
  };
  const routers = view?.routers ?? [];
  const apOnly = view?.network_mode === "ap_only" || isApOnlyMode(netState);
  const dhcpCapable = !apOnly && routers.length > 0;
  // The router that owns the address's subnet; a row can be seen on several devices.
  const routerFor = (a: IpamAddress) =>
    view?.subnets.find(
      (s) => s.cidr === a.subnet && routers.some((r) => r.device_id === s.device_id),
    )?.device_id ??
    routers.find((r) => a.seen_on.includes(r.name))?.device_id ??
    routers[0]?.device_id ??
    "";
  const [freeSubnet, setFreeSubnet] = useState(""),
    [freeFrom, setFreeFrom] = useState(""),
    [freeTo, setFreeTo] = useState(""),
    [free, setFree] = useState<IpamFree | null>(null),
    [freeError, setFreeError] = useState(""),
    [freeBusy, setFreeBusy] = useState(false);
  async function load() {
    setLoading(true);
    setError("");
    try {
      setView(await apiJSON<IpamView>("/api/ipam", "GET", undefined, "Could not load addresses"));
      setPlan(
        await apiJSON<IpamPlan>(
          "/api/ipam/plan",
          "GET",
          undefined,
          "Could not load the address plan",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load addresses");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  async function saveNote() {
    if (!noteEdit) return;
    setNoteBusy(true);
    setNoteError("");
    try {
      await apiJSON(
        "/api/ipam/notes/" + noteEdit.ip,
        "PUT",
        { label: noteEdit.label, note: noteEdit.note },
        "Could not save the note",
      );
      setNoteEdit(null);
      await load();
    } catch (e) {
      setNoteError(e instanceof Error ? e.message : "Could not save the note");
    } finally {
      setNoteBusy(false);
    }
  }
  const roleOf = (ip: string) => plan?.tagged.find((t) => t.ip === ip)?.role ?? "";
  const suggestionByIP = useMemo(() => {
    const m: Record<string, string> = {};
    for (const s of plan?.suggestions ?? []) m[s.ip] = s.role;
    return m;
  }, [plan]);
  const roleNames = (deviceID: string) => [
    ...new Set((plan?.roles ?? []).filter((r) => r.device_id === deviceID).map((r) => r.name)),
  ];
  async function setRole(a: IpamAddress, role: string) {
    setTagError("");
    const routerId = routerFor(a);
    if (!routerId) {
      setTagError("No router is available for this subnet");
      return;
    }
    try {
      await apiJSON(
        `/api/devices/${routerId}/ipam-plan/tags`,
        "PUT",
        { ip: a.ip, role },
        "Could not tag the device",
      );
      setPlan(
        await apiJSON<IpamPlan>(
          "/api/ipam/plan",
          "GET",
          undefined,
          "Could not load the address plan",
        ),
      );
    } catch (e) {
      setTagError(e instanceof Error ? e.message : "Could not tag the device");
    }
  }
  async function suggest() {
    const cidr = freeSubnet || view?.subnets[0]?.cidr || "";
    if (!cidr) return;
    setFreeBusy(true);
    setFreeError("");
    setFree(null);
    const p = new URLSearchParams({ subnet: cidr });
    if (freeFrom.trim()) p.set("from", freeFrom.trim());
    if (freeTo.trim()) p.set("to", freeTo.trim());
    try {
      setFree(
        await apiJSON<IpamFree>(
          "/api/ipam/free?" + p.toString(),
          "GET",
          undefined,
          "Could not suggest an address",
        ),
      );
    } catch (e) {
      setFreeError(e instanceof Error ? e.message : "Could not suggest an address");
    } finally {
      setFreeBusy(false);
    }
  }
  const [fixKey, setFixKey] = useState("");
  const fixId = (c: IpamConflict) => c.kind + "|" + (c.ip ?? "") + "|" + (c.ips ?? []).join(",");
  const conflictRow = (c: IpamConflict, i: number) => (
    <Card
      className="ipam-conflict"
      focusId={ipamConflictFocus(c)}
      key={c.kind + (c.ip ?? "") + i}
      tone={c.severity === "problem" ? "red" : c.severity === "warning" ? "amber" : "blue"}
      title={(severityLabel[c.severity] ?? c.severity) + (c.ip ? ": " + c.ip : "")}
      subtitle={c.message + (c.mac_hints?.length ? " (" + macText(c.macs, c.mac_hints) + ")" : "")}
      action={
        isAdmin && dhcpCapable && c.fix ? (
          <Button size="sm" variant="secondary" onClick={() => setFixKey(fixId(c))}>
            {c.fix.options.length > 0 ? "Fix…" : "What is this?"}
          </Button>
        ) : undefined
      }
    >
      <IpamHolders holders={c.holders} isAdmin={isAdmin} />
      {dhcpCapable && fixKey === fixId(c) && c.fix && (
        <IpamConflictFix
          conflict={c}
          onDraft={(d) => {
            setFixKey("");
            reserve(d);
          }}
          onClose={() => setFixKey("")}
        />
      )}
    </Card>
  );
  // An enrolled device at this address (not the DHCP host) can be reserved from the store alone,
  // so this also works when client tracking is off and the row has no MAC.
  const reservableDevice = (a: IpamAddress) =>
    isAdmin && dhcpCapable && !!a.managed_device_id && !a.reservation_device_id;
  const reservable = (a: IpamAddress) =>
    isAdmin &&
    dhcpCapable &&
    !a.reservation_device_id &&
    (a.sources.includes("lease") || a.sources.includes("neighbour"));
  const subnetCIDRs = [...new Set((view?.subnets ?? []).map((s) => s.cidr))];
  const q = query.trim().toLowerCase();
  const rows = useMemo(
    () =>
      (view?.addresses ?? []).filter(
        (a) =>
          !q ||
          [
            a.ip,
            a.hostname,
            a.label ?? "",
            a.note ?? "",
            a.subnet,
            ...(a.macs ?? []),
            ...(a.mac_hints ?? [a.mac_hint]),
            ...a.seen_on,
            ...a.sources.map((s) => sourceLabel[s] ?? s),
          ]
            .join(" ")
            .toLowerCase()
            .includes(q),
      ),
    [view, q],
  );
  const noteEditor = noteEdit && (
    <div className="ipam-note-edit">
      {noteEdit.isNew && (
        <Field label="IPv4 address">
          <TextInput
            placeholder="e.g. 192.168.1.50"
            value={noteEdit.ip}
            disabled={noteBusy}
            onChange={(v) => setNoteEdit({ ...noteEdit, ip: v.trim() })}
          />
        </Field>
      )}
      <Field label="Label">
        <TextInput
          placeholder="Up to 60 characters"
          maxLength={60}
          value={noteEdit.label}
          disabled={noteBusy}
          onChange={(v) => setNoteEdit({ ...noteEdit, label: v })}
        />
      </Field>
      <Field label="Note">
        <TextArea
          ariaLabel="Note"
          placeholder="Up to 500 characters"
          maxLength={500}
          rows={3}
          value={noteEdit.note}
          disabled={noteBusy}
          onChange={(v) => setNoteEdit({ ...noteEdit, note: v })}
        />
      </Field>
      <div className="muted">
        Kept in OpenManage only. Nothing is written to a device. Clear both to remove.
      </div>
      {noteError && <Callout tone="error">{noteError}</Callout>}
      <div>
        <Button
          onClick={() => saveNote()}
          disabled={
            noteBusy ||
            (noteEdit.isNew && !noteEdit.ip) ||
            (noteEdit.was?.[0] === noteEdit.label && noteEdit.was[1] === noteEdit.note)
          }
        >
          Save note
        </Button>{" "}
        <Button variant="secondary" onClick={() => setNoteEdit(null)} disabled={noteBusy}>
          Cancel
        </Button>
      </div>
    </div>
  );

  const used = (cidr: string) =>
    (view?.addresses ?? []).filter(
      (a) => a.subnet === cidr && !(a.sources.length === 1 && a.sources[0] === "note"),
    ).length;
  const size = (cidr: string) => {
    const p = Number(cidr.split("/")[1]);
    return p >= 0 && p <= 30 ? Math.max(1, 2 ** (32 - p) - 2) : 0;
  };
  const shown = tabs.filter(tabShown);
  const baseTabs = shown;
  const moreTabs: typeof shown = [];
  const moreCurrent = moreTabs.find((t) => t.key === tab);
  const [subnetFilter, setSubnetFilter] = useState("");
  const filtered = rows.filter((a) => !subnetFilter || a.subnet === subnetFilter);
  const [openRow, setOpenRow] = useState("");
  const reserve = (d: ReservationDraft) => {
    setDraft(d);
    changeTab("reservations");
  };
  // A reservation without a name: open the edit form on the name, with the guessed name filled in.
  const addName = (a: IpamAddress) =>
    reserve({
      op: "edit",
      deviceId: a.reservation_device_id!,
      targetIP: a.ip,
      ip: a.ip,
      name: a.name_suggestion ?? "",
      macs: "",
      needName: true,
    });
  const statusTone: Record<string, "ok" | "info" | "mute" | "warn"> = {
    Reserved: "ok",
    DHCP: "info",
    "Probably fixed": "mute",
    "Seen only": "warn",
  };
  const status = (a: IpamAddress) =>
    isReserved(a)
      ? "Reserved"
      : a.sources.includes("lease")
        ? "DHCP"
        : a.fixed_ip
          ? "Probably fixed"
          : "Seen only";
  const untagged = (plan?.suggestions ?? []).filter((s) => !roleOf(s.ip));
  const hostOf = (ip: string) => view?.addresses.find((a) => a.ip === ip)?.hostname ?? "";
  return (
    <div className="ipam">
      <div className="ipam-tabs">
        {embedded ? (
          <Segmented
            options={baseTabs.map((t) => ({ value: t.key, label: t.label }))}
            value={moreCurrent ? ("" as Tab) : tab}
            onChange={changeTab}
            label="Address sections"
          />
        ) : (
          <Tabs
            items={baseTabs}
            value={moreCurrent ? ("" as Tab) : tab}
            onChange={changeTab}
            label="Address sections"
          />
        )}
        {moreTabs.length > 0 && (
          <Menu
            label={moreCurrent ? moreCurrent.label : "More"}
            ariaLabel={(moreCurrent ? moreCurrent.label : "More") + ": address sections"}
            items={moreTabs.map((t) => ({
              label: t.label,
              onSelect: () => changeTab(t.key),
            }))}
          />
        )}
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {tagError && <Callout tone="error">{tagError}</Callout>}

      {tab === "overview" && (
        <>
          <Card
            className="ipam-networks"
            icon={<Network size={16} />}
            tone="pink"
            title="Networks"
            subtitle={
              apOnly
                ? "Seen on the network from your access points and neighbours."
                : "From each DHCP host's latest saved snapshot."
            }
          >
            <div className="ipam-subnets">
              {view?.subnets.map((s) => {
                const n = used(s.cidr),
                  sz = size(s.cidr),
                  pct = sz ? Math.min(100, Math.round((n * 100) / sz)) : 0;
                const kv = (k: string, v: React.ReactNode) => (
                  <div className="ipam-kv">
                    <span className="muted">{k}</span>
                    <span>{v}</span>
                  </div>
                );
                return (
                  <div
                    className="table-card ipam-subnet"
                    key={s.device_id + s.interface + s.cidr}
                    {...focusAttr(ipamPoolFocus(s.device_id, s.cidr))}
                  >
                    <div className="ipam-subnet-cidr">{s.cidr}</div>
                    <div className="muted ipam-subnet-sub">
                      {s.device_name} · {s.interface}
                    </div>
                    {kv("Router", <code>{s.router_address || "—"}</code>)}
                    {kv(
                      "DHCP pool",
                      s.pool_start ? (
                        <code>
                          {s.pool_start} – {s.pool_end}
                        </code>
                      ) : (
                        <span className="muted">none</span>
                      ),
                    )}
                    <progress
                      className="ipam-bar"
                      max={100}
                      value={Math.max(pct, n ? 3 : 0)}
                      aria-label={`${n} of ${sz} addresses in use`}
                    />
                    <div className="ipam-bar-text">
                      <span>
                        <strong>{n}</strong> <span className="muted">in use</span>
                      </span>
                      <span>
                        <strong>{Math.max(0, sz - n)}</strong> <span className="muted">free</span>
                      </span>
                    </div>
                  </div>
                );
              })}
              {view && view.subnets.length === 0 && !loading && (
                <EmptyState
                  picture="addresses"
                  title={
                    apOnly
                      ? "No subnets seen on your access points yet."
                      : "No networks found yet. Read a device with its DHCP snapshot."
                  }
                  action={<Button onClick={() => load()}>Check again</Button>}
                />
              )}
            </div>
          </Card>
          {view?.live_stale && view.live_as_of && (
            <Callout tone="info">
              Showing the last check from {shortTime(view.live_as_of)}. It updates when the next
              poll lands.
            </Callout>
          )}
          {view?.notes.map((n) => (
            <Callout tone="info" key={n}>
              {n}
            </Callout>
          ))}
          {isAdmin && !apOnly && view && routers.length === 0 && (
            <DhcpHostPicker onChanged={() => void load()} />
          )}
          <IpamCheckQueue
            isAdmin={isAdmin}
            apOnly={apOnly}
            noDhcpHost={!apOnly && !!view && routers.length === 0}
            reloadKey={view}
            onDone={() => void load()}
            onReserve={reserve}
          />
          {isAdmin && <IpamApOnlyTools />}
          {view && view.conflicts.some((c) => c.severity === "note") && (
            <details>
              <summary className="muted">
                {view.conflicts.filter((c) => c.severity === "note").length} notes (nothing to fix)
              </summary>
              {view.conflicts.filter((c) => c.severity === "note").map((c, i) => conflictRow(c, i))}
            </details>
          )}
        </>
      )}

      {wakeNotice && <Callout tone={wakeNotice.tone}>{wakeNotice.text}</Callout>}
      {tab === "addresses" && (
        <>
          <div className="section-head">
            <div>
              <h2>Addresses</h2>
              <p>
                Each address and which sources know about it.
                {isAdmin ? "" : " MACs are partly hidden."}
              </p>
              <StateFreshness />
            </div>
            <div className="tools">
              <SearchInput label="Filter addresses" value={query} onChange={setQuery} />
              <RefreshButton readDevices onRefresh={() => load()} />
            </div>
          </div>
          {subnetCIDRs.length > 1 && (
            <div className="ipam-subnet-filter">
              <Segmented
                label="Subnet"
                value={subnetFilter}
                onChange={setSubnetFilter}
                options={[
                  { value: "", label: "All" },
                  ...subnetCIDRs.map((c) => ({ value: c, label: c })),
                ]}
              />
            </div>
          )}
          {canNote && (
            <div className="ipam-gap-3">
              {noteEdit?.isNew ? (
                noteEditor
              ) : (
                <Button
                  variant="secondary"
                  disabled={noteBusy}
                  onClick={() => {
                    setNoteError("");
                    setNoteEdit({ ip: "", label: "", note: "", isNew: true });
                  }}
                >
                  Add note to an address
                </Button>
              )}
            </div>
          )}
          <DataTable<IpamAddress>
            rowKey={(a) => a.ip}
            rows={filtered}
            empty={
              loading ? (
                <Loading />
              ) : view?.addresses.length ? (
                "No addresses match the filter."
              ) : (
                "No addresses known yet."
              )
            }
            columns={[
              {
                key: "ip",
                label: "Address",
                render: (a) => (
                  <Button
                    variant="link"
                    linkTone="inherit"
                    ariaExpanded={openRow === a.ip}
                    onClick={() => setOpenRow(openRow === a.ip ? "" : a.ip)}
                  >
                    <code>{a.ip}</code>
                  </Button>
                ),
              },
              {
                key: "name",
                label: "Name",
                render: (a) => (
                  <NameCell
                    row={a}
                    extra={
                      <>
                        {!a.hostname && !a.mac_names && a.device_guess && (
                          <div className="muted">{a.device_guess}</div>
                        )}
                        {a.label && (
                          <div>
                            <strong>{a.label}</strong>
                          </div>
                        )}
                        {a.attachment && <div className="muted">{a.attachment}</div>}
                        {a.note && <div className="muted ipam-note">{a.note}</div>}
                        {(a.label || a.note) && <UserFactLine kind="ipam_note" id={a.ip} />}
                      </>
                    }
                  >
                    {a.mac_names && a.mac_hints?.length === a.mac_names.length ? (
                      <ul className="ipam-mac-names">
                        {a.mac_names.map((n, i) => (
                          <li key={a.mac_hints?.[i] ?? i}>
                            <DeviceName vendor={a.mac_vendors?.[i]}>
                              {n || <span className="muted">Unnamed device</span>}
                              <span className="muted"> · {a.mac_hints?.[i]}</span>
                            </DeviceName>
                          </li>
                        ))}
                      </ul>
                    ) : (
                      a.hostname ||
                      (isAdmin && dhcpCapable && a.reservation_device_id ? (
                        <Button
                          variant="link"
                          linkTone="primary"
                          ariaLabel={"Add name for " + a.ip}
                          onClick={() => addName(a)}
                        >
                          Add name
                        </Button>
                      ) : (
                        <span className="muted">–</span>
                      ))
                    )}
                  </NameCell>
                ),
              },
              {
                key: "mac",
                label: "MAC",
                render: (a) =>
                  a.macs?.length || a.mac_hints?.length || a.mac_hint ? (
                    <code className="ipam-mac">
                      {macText(a.macs, a.mac_hints ?? (a.mac_hint ? [a.mac_hint] : []))}
                    </code>
                  ) : (
                    <span className="muted">–</span>
                  ),
              },
              {
                key: "status",
                label: "Status",
                render: (a) => (
                  <>
                    <span
                      title={
                        a.fixed_ip
                          ? "Seen without a lease or reservation, so it probably keeps its own address. This is only a guess: a phone can look fixed while it sleeps. Nothing is changed from this guess."
                          : undefined
                      }
                    >
                      <StatusPill tone={statusTone[status(a)]} dot={false}>
                        {status(a)}
                      </StatusPill>
                    </span>
                    {a.fixed_ip && (
                      <div className="muted">
                        No lease or reservation; probably keeps its own address.
                      </div>
                    )}
                  </>
                ),
              },
              {
                key: "seen",
                label: "Last seen",
                render: (a) => (
                  <span title={a.last_seen ? shortTime(a.last_seen) : undefined}>
                    {a.last_seen ? (
                      timeAgo(a.last_seen)
                    ) : (
                      <span className="muted">not seen live</span>
                    )}
                  </span>
                ),
              },
              ...(showRowActions
                ? [
                    {
                      key: "actions",
                      label: "",
                      render: (a: IpamAddress) => (
                        <div className="tools">
                          {canWake && isOfflineWakeable(a) && (
                            <Button
                              busy={wakeBusyIP === a.ip}
                              size="sm"
                              variant="secondary"
                              disabled={wakeBusyIP !== ""}
                              onClick={() => wakeDevice(a)}
                            >
                              {wakeBusyIP === a.ip ? "Waking…" : "Wake"}
                            </Button>
                          )}
                          <Menu
                            ariaLabel={"Actions for " + a.ip}
                            label=""
                            icon={<MoreHorizontal size={16} />}
                            items={[
                              ...(canNote
                                ? [
                                    {
                                      label: a.label || a.note ? "Edit note" : "Add note",
                                      disabled: noteBusy,
                                      onSelect: () => {
                                        setNoteError("");
                                        setNoteEdit({
                                          ip: a.ip,
                                          label: a.label ?? "",
                                          note: a.note ?? "",
                                          was: [a.label ?? "", a.note ?? ""],
                                        });
                                      },
                                    },
                                  ]
                                : []),
                              ...(reservableDevice(a)
                                ? [
                                    {
                                      label: "Reserve this address",
                                      onSelect: () =>
                                        setReserveAP({
                                          ip: a.ip,
                                          deviceId: a.managed_device_id!,
                                          name: a.hostname,
                                        }),
                                    },
                                  ]
                                : []),
                              ...(isAdmin && reservable(a) && !reservableDevice(a)
                                ? [
                                    {
                                      label: "Reserve this address",
                                      onSelect: () =>
                                        reserve({
                                          op: "add",
                                          deviceId: routerFor(a),
                                          fromIP: a.ip,
                                          ip: a.ip,
                                          name: hostSlug(a.hostname) || (a.name_suggestion ?? ""),
                                          macs: "",
                                        }),
                                    },
                                  ]
                                : []),
                              ...(isAdmin && dhcpCapable && a.reservation_device_id
                                ? [
                                    {
                                      label: "Edit reservation",
                                      onSelect: () =>
                                        reserve({
                                          op: "edit",
                                          deviceId: a.reservation_device_id!,
                                          targetIP: a.ip,
                                          ip: a.ip,
                                          name: hostSlug(a.hostname) || (a.name_suggestion ?? ""),
                                          macs: "",
                                        }),
                                    },
                                    {
                                      label: "Remove reservation",
                                      onSelect: () =>
                                        reserve({
                                          op: "remove",
                                          deviceId: a.reservation_device_id!,
                                          targetIP: a.ip,
                                          ip: a.ip,
                                          name: "",
                                          macs: "",
                                        }),
                                    },
                                  ]
                                : []),
                              ...(canTag && !roleOf(a.ip) && suggestionByIP[a.ip]
                                ? [
                                    {
                                      label: "Use " + suggestionByIP[a.ip],
                                      onSelect: () => setRole(a, suggestionByIP[a.ip]),
                                    },
                                  ]
                                : []),
                            ]}
                            footer={
                              canTag &&
                              (reservable(a) || roleOf(a.ip) !== "") &&
                              (roleNames(routerFor(a)).length > 0 || roleOf(a.ip) !== "") ? (
                                <Select
                                  ariaLabel={"Role for " + a.ip}
                                  value={roleOf(a.ip)}
                                  onChange={(v) => void setRole(a, v)}
                                  options={[
                                    { value: "", label: "No role" },
                                    ...roleNames(routerFor(a)).map((n) => ({ value: n, label: n })),
                                  ]}
                                />
                              ) : undefined
                            }
                          />
                        </div>
                      ),
                    },
                  ]
                : []),
            ]}
            rowExtra={(a) => (
              <>
                {openRow === a.ip && (
                  <tr>
                    <td colSpan={showRowActions ? 6 : 5} className="muted">
                      <div>
                        MAC:{" "}
                        {(a.macs?.length
                          ? a.macs
                          : (a.mac_hints ?? (a.mac_hint ? [a.mac_hint] : []))
                        ).map((h, i) => (
                          <code className="ipam-mac" key={i}>
                            {h}
                          </code>
                        ))}
                        {!(a.macs?.length || a.mac_hints?.length || a.mac_hint) && "–"}
                        {a.device_guess ? ` · Looks like: ${a.device_guess}` : ""}
                      </div>
                      <div>
                        Sources:{" "}
                        {a.sources.map((s) => (
                          <span className="ipam-source" key={s}>
                            {sourceLabel[s] ?? s}
                          </span>
                        ))}
                      </div>
                      <div>
                        Seen on: {a.seen_on.join(", ") || "–"} · Subnet:{" "}
                        {a.subnet ? <code>{a.subnet}</code> : "–"}
                        {a.in_pool ? " · In DHCP pool" : ""}
                        {roleOf(a.ip) ? ` · Role: ${roleOf(a.ip)}` : ""}
                      </div>
                    </td>
                  </tr>
                )}
                {reserveAP && reserveAP.ip === a.ip && (
                  <tr>
                    <td colSpan={showRowActions ? 6 : 5}>
                      <ReserveAddress
                        deviceId={reserveAP.deviceId}
                        deviceName={reserveAP.name}
                        onDone={() => void load()}
                        onCancel={() => setReserveAP(null)}
                      />
                    </td>
                  </tr>
                )}
                {noteEdit && !noteEdit.isNew && noteEdit.ip === a.ip && (
                  <tr>
                    <td colSpan={showRowActions ? 6 : 5}>{noteEditor}</td>
                  </tr>
                )}
              </>
            )}
          />
        </>
      )}

      {tab === "reservations" && (
        <>
          {apOnly ? (
            <>
              <RouterRequiredCard
                action="preview_dhcp_reservation"
                title="Reserved on my router"
                reason="Your main router's DHCP server runs outside OpenManage. Copy these address details into your router's reservation page, or add an OpenWrt router to manage leases here."
                excludeReasonId="dhcp"
                role={role}
                primaryVariant="secondary"
                onAddRouter={onAddRouter}
              />
              <Card
                tone="blue"
                title="Copy list for your main router"
                subtitle="Enter these static reservations directly on your router's DHCP page."
              >
                {(() => {
                  const candidateRows = apOnlyReservationCandidates(view?.addresses ?? []);
                  const copyText = apOnlyCopyListText(view?.addresses ?? []);
                  return (
                    <>
                      {copyText && (
                        <CopyBlock
                          tabs={[
                            {
                              key: "list",
                              label: "Static lease summary",
                              text: copyText,
                            },
                          ]}
                        />
                      )}
                      <DataTable
                        rowKey={(r) => r.ip}
                        rows={candidateRows}
                        empty="No devices seen on the network yet."
                        columns={[
                          {
                            key: "ip",
                            label: "IP address",
                            render: (r) => <code>{r.ip}</code>,
                          },
                          {
                            key: "name",
                            label: "Name",
                            render: (r) => (
                              <DeviceName vendor={r.vendor} type={r.type}>
                                {r.name}
                              </DeviceName>
                            ),
                          },
                          {
                            key: "mac",
                            label: "MAC",
                            render: (r) => <code>{r.mac}</code>,
                          },
                          {
                            key: "subnet",
                            label: "Subnet",
                            render: (r) => <code>{r.subnet}</code>,
                          },
                        ]}
                      />
                    </>
                  );
                })()}
              </Card>
            </>
          ) : (
            <>
              {isAdmin && routers.length === 0 && (
                <EmptyState
                  picture="addresses"
                  tone="blue"
                  title="No router is marked as handing out addresses yet."
                  action={<Button onClick={() => changeTab("overview")}>Check my DHCP</Button>}
                />
              )}
              {isAdmin && !apOnly && view && routers.length === 0 && (
                <DhcpHostPicker onChanged={() => void load()} />
              )}
              {isAdmin && routers.length > 0 && (
                <div ref={formRef} className="ipam-gap-3">
                  {draft ? (
                    <IpamReservations
                      draft={draft}
                      routers={routers}
                      addresses={view?.addresses ?? []}
                      suggested={free?.ip ?? undefined}
                      onChange={setDraft}
                      onClose={() => setDraft(null)}
                      onDone={() => void load()}
                    />
                  ) : (
                    <Button
                      variant="secondary"
                      onClick={() =>
                        setDraft({
                          op: "add",
                          deviceId: routers[0].device_id,
                          ip: free?.ip ?? "",
                          name: "",
                          macs: "",
                        })
                      }
                    >
                      Add reservation
                    </Button>
                  )}
                </div>
              )}
              {view && (routers.length > 0 || view.addresses.some(isReserved)) && (
                <IpamReservedList
                  addresses={view.addresses}
                  onReserve={isAdmin && dhcpCapable ? reserve : undefined}
                />
              )}
            </>
          )}
          <Card
            tone="blue"
            title="Find a free address for me"
            subtitle="Looks outside the DHCP pool. Suggestion only, nothing is reserved."
            collapsible={{ id: "ipam-free-address" }}
          >
            <div className="ui-controls-row">
              <Select
                label="Subnet"
                value={freeSubnet || subnetCIDRs[0] || ""}
                onChange={setFreeSubnet}
                options={subnetCIDRs.map((c) => ({ value: c, label: c }))}
              />
              <Field label="From address" help="Optional.">
                <TextInput placeholder="From" value={freeFrom} onChange={setFreeFrom} />
              </Field>
              <Field label="To address" help="Optional.">
                <TextInput placeholder="To" value={freeTo} onChange={setFreeTo} />
              </Field>
              <Button
                variant="secondary"
                onClick={() => suggest()}
                disabled={freeBusy || subnetCIDRs.length === 0}
              >
                Suggest
              </Button>
            </div>
            {freeError && <Callout tone="error">{freeError}</Callout>}
            {free &&
              (free.ip ? (
                <Callout tone="info">
                  Suggested address: <code>{free.ip}</code>.{" "}
                  {isAdmin &&
                    dhcpCapable &&
                    (draft ? (
                      "It is filled into the form above."
                    ) : (
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() =>
                          reserve({
                            op: "add",
                            deviceId: routers[0].device_id,
                            ip: free.ip!,
                            name: "",
                            macs: "",
                          })
                        }
                      >
                        Use it
                      </Button>
                    ))}
                </Callout>
              ) : (
                <Callout tone="info">{free.reason || "No free address found."}</Callout>
              ))}
          </Card>
          {isAdmin && dhcpCapable && (
            <IpamReservationHistory
              routers={routers}
              addresses={view?.addresses ?? []}
              reloadKey={view}
              onDone={() => void load()}
            />
          )}
        </>
      )}

      {tab === "plan" && can("put_plan_role") && (
        <>
          {apOnly && (
            <Callout tone="info">
              Planning roles work with your AP inventory; writing DHCP pool rules unlocks once a
              managed OpenWrt router is added.
            </Callout>
          )}
          <IpamPlanPanel
            plan={plan}
            routers={routers}
            addresses={view?.addresses ?? []}
            isAdmin={isAdmin}
            onDraft={reserve}
            onChanged={() => void load()}
          />
          {untagged.length > 0 && (
            <>
              <div className="section-head ipam-gap-4">
                <div>
                  <h3>Devices without a role</h3>
                  <p>Guessed from the device name. Nothing changes until you click.</p>
                </div>
              </div>
              <DataTable<(typeof untagged)[number]>
                rowKey={(s) => s.ip}
                rows={untagged}
                columns={[
                  {
                    key: "device",
                    label: "Device",
                    render: (s) => (
                      <DeviceName {...marksFor(view?.addresses ?? [], s.ip)}>
                        {hostOf(s.ip) || <span className="muted">no name</span>}
                      </DeviceName>
                    ),
                  },
                  { key: "ip", label: "Address", render: (s) => <code>{s.ip}</code> },
                  {
                    key: "actions",
                    label: "",
                    render: (s) => {
                      const a = view?.addresses.find((x) => x.ip === s.ip);
                      return a ? (
                        <Button variant="secondary" onClick={() => setRole(a, s.role)}>
                          Use {s.role}
                        </Button>
                      ) : null;
                    },
                  },
                ]}
              />
            </>
          )}
        </>
      )}

      {tab === "auto" && can("put_auto_rule") && (
        <>
          {apOnly ? (
            <RouterRequiredCard
              action="apply_dhcp_reservation"
              role={role}
              onAddRouter={onAddRouter}
            />
          ) : (
            <>
              {routers.length === 0 && (
                <p className="muted">
                  Nothing to automate yet. Open the device that hands out addresses, then set it as
                  the DHCP host in its Role card.{" "}
                  <Button variant="link" onClick={() => navigate("/devices")}>
                    Open Devices
                  </Button>
                </p>
              )}
              <IpamTidy
                routers={routers}
                hostname={hostOf}
                onDraft={reserve}
                onChanged={() => void load()}
                addresses={view?.addresses}
              />
              <details>
                <summary className="muted more-options-summary">
                  More options and per-rule settings
                </summary>
                <PlanAutoRules
                  routers={routers}
                  hostname={hostOf}
                  onDraft={reserve}
                  onChanged={() => void load()}
                  showLog={false}
                />
                <IpamAutoRules onChanged={() => void load()} showLog={false} />
              </details>
            </>
          )}
        </>
      )}
      {confirmDialog}
      {wolInstall && (
        <Modal
          title="Install Wake on LAN package?"
          onClose={() => {
            if (!wolInstall.busy) setWolInstall(null);
          }}
        >
          <div className="ui-stack">
            <p>
              Sending Wake on LAN packets from <strong>{wolInstall.routerName}</strong> requires the
              extra OpenWrt package <code>etherwake</code>. Nothing is installed without your
              confirmation, and base packages are never upgraded one by one.
            </p>
            <TextInput
              label={`Type ${wolInstall.routerName} to confirm`}
              value={wolInstall.confirmName}
              onChange={(v) => setWolInstall((prev) => (prev ? { ...prev, confirmName: v } : null))}
              autoComplete="off"
            />
            {wolInstall.error && <Callout tone="error">{wolInstall.error}</Callout>}
            <div className="tools">
              <Button
                busy={wolInstall.busy}
                variant="primary"
                disabled={
                  wolInstall.busy || wolInstall.confirmName.trim() !== wolInstall.routerName
                }
                onClick={() => confirmInstallWol()}
              >
                {wolInstall.busy ? "Installing…" : "Install etherwake"}
              </Button>
              <Button
                variant="ghost"
                disabled={wolInstall.busy}
                onClick={() => setWolInstall(null)}
              >
                Cancel
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </div>
  );
}
