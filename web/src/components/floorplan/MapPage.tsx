import {
  Button,
  Callout,
  Disclosure,
  EmptyState,
  Segmented,
  Toggle,
  useConfirm,
  useMediaQuery,
  useToast,
  PHONE_QUERY,
  Loading,
} from "../ui";
import { startPoll } from "../../useApi";
import { useEffect, useRef, useState } from "react";
import { Pencil, Plus } from "lucide-react";
import { apiFetch, apiJSON } from "../../api";
import type { ReactNode } from "react";
import type {
  CoverageRoom,
  Device,
  FloorDoor,
  FloorPlan as Plan,
  FloorRoom,
  FreeWall,
  ImageCrop,
  LossOverride,
  MapFloor,
  MonitoringSettings,
  NetworkState,
  Role,
  UsageView,
  WallMaterial,
  WifiClient,
  WifiClientEvent,
} from "../../types";
import { foreignRouterNode } from "../../networkMode";
import { useOptionalNetworkState } from "../../networkState";
import DevicesPanel from "./DevicesPanel";
import EditorToolbar from "./EditorToolbar";
import FloorBar from "./FloorBar";
import Inspector from "./Inspector";
import WallsTab from "./WallsTab";
import { fitText } from "./WallsExpert";
import SetupWizard from "./SetupWizard";
import CalibrateDialog from "./CalibrateDialog";
import RoomDetail from "./RoomDetail";
import RoomsBar from "./RoomsBar";
import { useCalibration } from "./useCalibration";
import DeviceDetailDrawer from "../clients/DeviceDetailDrawer";
import PlanCanvas from "./PlanCanvas";
import ZoomControls from "./ZoomControls";
import { usePanZoom } from "./usePanZoom";
import { usePlan } from "./usePlan";
import { useDragEdit } from "./useDragEdit";
import { useEditorKeys } from "./useEditorKeys";
import CoveragePanel from "../coverage/CoveragePanel";
import { CoverageLegend } from "../coverage/CoverageLayer";
import { useCoverage } from "../coverage/useCoverage";
import { ReachLegend } from "../coverage/ReachLayer";
import { reachAt, withOtherFloorAPs } from "../coverage/reach";
import { useReach } from "../coverage/useReach";
import type { ReachBand } from "../coverage/useReach";
import type { Sel, Tool } from "./useDragEdit";
import {
  isPanBlocked,
  selectEditorTool,
  setImageAdjustMode,
  startImageCropMode,
  type EditorMode,
} from "./editorMode";
import TrackingSettings from "./TrackingSettings";
import {
  DOOR_DEFAULT_W,
  DOOR_MIN_W,
  EPS,
  FT,
  FULL_CROP,
  MAX,
  PAD,
  REFRESH_MS,
  WALL_INSET,
  applyBulkWallChange,
  clampDoorsForRoom,
  doorAtFromPoint,
  doorMaterialOf,
  doorStateOf,
  exposedWallIntervals,
  foreignRouterCanvasPos,
  groupParts,
  guessedRoom,
  hitWallForDoor,
  imageView,
  inRoom,
  isFree,
  isGroupConnected,
  joinRooms,
  lShapeParts,
  latch,
  placeDots,
  placedAt,
  planBulkWallChange,
  roomGroups,
  roomWallsForDefault,
  sameGroup,
  sanitizeGroupDoors,
  setSharedWall,
  sharedWall,
  splitRoom,
  wallChoices,
  type ForeignRouterMapNode,
} from "./geometry";
import type { Drag, WallScope, WallSide, WiredFocus } from "./geometry";
import { defaultUnit, saveUnit, scaleChoices, toMetres } from "./units";
import type { Unit } from "./units";

// Rooms and AP positions (kept in metres, shown in feet). Markers are drawn at a fixed pixel size so they stay small at any zoom, with the devices connected to each AP drawn on top.
// Drawing only: nothing here touches a router.
export default function MapPage({
  devices,
  role,
  onChanged,
  presence,
  simple = false,
  networkState: networkStateProp,
}: {
  devices: Device[];
  role: Role;
  onChanged: () => void;
  presence?: ReactNode;
  simple?: boolean;
  networkState?: NetworkState | null;
}) {
  const netCtx = useOptionalNetworkState();
  const netState = networkStateProp !== undefined ? networkStateProp : netCtx?.state;
  const canEdit = role !== "readonly",
    isAdmin = role === "admin",
    phone = useMediaQuery(PHONE_QUERY);
  const [detailClient, setDetailClient] = useState<{ id: string; label: string } | null>(null);
  const [focusId, setFocusId] = useState(
    () => new URLSearchParams(window.location.search).get("device") ?? "",
  );
  const [zoomRoom, setZoomRoom] = useState(
    () => new URLSearchParams(window.location.search).get("room") ?? "",
  );
  const zoomRef = useRef(zoomRoom),
    zoomPushed = useRef(false),
    focusBackTo = useRef("");
  const [editPrompt, setEditPrompt] = useState(false);
  const [planReady, setPlanReady] = useState(false),
    [planOk, setPlanOk] = useState(false),
    [clientsReady, setClientsReady] = useState(false),
    [clientsOk, setClientsOk] = useState(false);
  const [message, setMessage] = useState<{ text: string; tone: "notice" | "error" } | null>(null);
  const [lastWidth, setLastWidth] = useState(0),
    [adjust, setAdjust] = useState(false),
    [imgBusy, setImgBusy] = useState(false),
    [draft, setDraft] = useState<ImageCrop | null>(null);
  const [drag, setDrag] = useState<Drag | null>(null),
    [editing, setEditing] = useState(false),
    [tool, setTool] = useState<Tool>("select"),
    [sel, setSel] = useState<Sel>(null),
    [joinTargetId, setJoinTargetId] = useState(""),
    [wizard, setWizard] = useState(false);
  const [settings, setSettings] = useState<MonitoringSettings | null>(null),
    [clients, setClients] = useState<WifiClient[]>([]),
    [events, setEvents] = useState<WifiClientEvent[]>([]),
    [trackBusy, setTrackBusy] = useState(false);
  const [wiredFocus, setWiredFocus] = useState<WiredFocus | null>(null),
    [wiredFocusState, setWiredFocusState] = useState<"idle" | "loading" | "found" | "missing">(
      "idle",
    );
  const [calRoom, setCalRoom] = useState("");
  const [coverageOn, setCoverageOn] = useState(
    () => new URLSearchParams(window.location.search).get("layer") === "coverage",
  );
  const [coverageRoom, setCoverageRoom] = useState<CoverageRoom | null>(null);
  const [wallsOn, setWallsOn] = useState(false);
  const [reachOn, setReachOn] = useState(true);
  const [crossFloor, setCrossFloor] = useState(false);
  const [band, setBand] = useState<ReachBand>("5");
  const [floorId, setFloorId] = useState(
    () => new URLSearchParams(window.location.search).get("floor") ?? "",
  );
  const [sideTab, setSideTabState] = useState<"room" | "walls">(() =>
    new URLSearchParams(window.location.search).get("side") === "walls" ? "walls" : "room",
  );
  const [wallRoom, setWallRoom] = useState("");
  const [visible, setVisible] = useState(() => !document.hidden);
  const coverage = useCoverage(coverageOn);
  // Coverage is a view of the map only; the editor has its own handles.
  const coverageShown = coverageOn && !editing;
  const svg = useRef<SVGSVGElement>(null),
    card = useRef<HTMLDivElement>(null),
    [focusRoom, setFocusRoom] = useState(""),
    [hover, setHover] = useState(""),
    [hoverRoom, setHoverRoom] = useState(""),
    [width, setWidth] = useState(900);
  const tracking = Boolean(settings?.client_tracking_enabled);
  const { confirm, dialog } = useConfirm();
  const toast = useToast();
  const {
    plan,
    status,
    error,
    dirty,
    change,
    begin,
    end,
    set,
    undo,
    redo,
    canUndo,
    canRedo,
    retry,
    flush,
    save,
  } = usePlan(canEdit, onChanged);
  // One floor at a time. A plan with no floors list is one Ground floor whose id is empty, so the
  // old document and its saved JSON stay as they were until the user adds a floor.
  const firstFloor = plan.floors?.[0]?.id ?? "";
  const floors: MapFloor[] = plan.floors?.length ? plan.floors : [{ id: "", name: "Ground" }];
  const activeFloor = floors.some((f) => f.id === floorId) ? floorId : floors[0].id;
  const roomFloor = new Map(plan.rooms.map((r) => [r.id, r.floor || firstFloor]));
  const view: Plan = {
    ...plan,
    rooms: plan.rooms.filter((r) => (r.floor || firstFloor) === activeFloor),
    placements: plan.placements.filter((a) => (a.floor || firstFloor) === activeFloor),
    doors: (plan.doors ?? []).filter(
      (d) => (d.floor || roomFloor.get(d.room) || firstFloor) === activeFloor,
    ),
    walls: (plan.walls ?? []).filter((w) => (w.floor || firstFloor) === activeFloor),
  };
  const logicalGroups = roomGroups(view.rooms, firstFloor);
  const logicalRooms = logicalGroups.map((g) => g.primary);
  const zoomedGroup = zoomRoom
    ? logicalGroups.find((g) => g.parts.some((p) => p.id === zoomRoom))
    : undefined;
  const zoomedRoom = zoomedGroup?.primary,
    zoomWasOn = useRef(false);
  const reduceMotion = useMediaQuery("(prefers-reduced-motion: reduce)");
  const wifiAbsent = (id: string) => Boolean(devices.find((d) => d.id === id)?.wifi_absent);
  const reach = useReach(reachOn && !editing, band, activeFloor, crossFloor);
  const reachData = !editing && reach.state.phase === "ready" ? reach.state.data : null;
  // Motion only where it helps: fewer than nine access points, a visible tab, no reduced-motion.
  const reachAnimate =
    Boolean(reachData) && visible && view.placements.length <= 8 && !reduceMotion;
  const readoutAt =
    reachData && reachOn
      ? (x: number, y: number) => {
          const active = withOtherFloorAPs(
            reachData,
            view.placements.filter((a) => online(a.device_id) && !wifiAbsent(a.device_id)),
            (id) => online(id) && !wifiAbsent(id),
          );
          const hit = reachAt(reachData, active, x, y);
          return hit ? "About " + Math.round(hit.dbm) + " dBm, " + hit.label.toLowerCase() : null;
        }
      : undefined;
  const activeFloorName = floors.find((f) => f.id === activeFloor)?.name ?? "Ground";
  const defaultWall: WallMaterial = plan.default_wall ?? "drywall";
  const roomCount = (id: string) =>
    roomGroups(
      plan.rooms.filter((r) => (r.floor || firstFloor) === id),
      firstFloor,
    ).length;
  // The legend's "Set wall types" opens the Walls tab with that room selected.
  function openWalls(roomID?: string) {
    setSideTab("walls");
    const room = roomID ? view.rooms.find((r) => r.id === roomID) : (zoomedRoom ?? view.rooms[0]);
    if (!room) {
      setWizard(true);
      return;
    }
    setWallRoom(room.id);
  }

  async function loadClients() {
    try {
      const [c, e] = await Promise.all([
        apiFetch("/api/wifi-clients"),
        apiFetch("/api/wifi-client-events?limit=20"),
      ]);
      if (c.ok) setClients(await c.json());
      if (e.ok) setEvents(await e.json());
      setClientsOk(c.ok);
    } catch {
      /* the map still works without client data */
    } finally {
      setClientsReady(true);
    }
  }
  async function loadSettings() {
    try {
      const r = await apiFetch("/api/monitoring/settings");
      if (r.ok) setSettings(await r.json());
    } catch {
      /* shown as tracking off */
    }
  }
  useEffect(() => {
    (async () => {
      try {
        const r = await apiFetch("/api/floor-plan");
        if (!r.ok) throw Error();
        const loaded: Plan = await r.json(),
          snapped = latch(loaded);
        set(snapped, canEdit && snapped !== loaded);
        setPlanOk(true);
      } catch {
        setMessage({ tone: "error", text: "Could not load the floor plan." });
      } finally {
        setPlanReady(true);
      }
    })();
    void loadSettings();
    void loadClients();
    return startPoll(() => void loadClients(), REFRESH_MS);
  }, []);

  // Settings are read again just before saving so a monitoring change made elsewhere is not overwritten.
  async function saveTracking(enabled: boolean, interval: number, keepDays?: number) {
    setTrackBusy(true);
    setMessage(null);
    try {
      const cur = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "GET",
        undefined,
        "Could not read monitoring settings",
      );
      const data = await apiJSON<MonitoringSettings>(
        "/api/monitoring/settings",
        "PUT",
        {
          enabled: cur.enabled,
          interval_seconds: cur.interval_seconds,
          client_tracking_enabled: keepDays ? cur.client_tracking_enabled : enabled,
          client_poll_interval_seconds: keepDays ? cur.client_poll_interval_seconds : interval,
          ...(keepDays ? { roam_history_days: keepDays } : {}),
        },
        "Could not save device tracking",
      );
      setSettings(data);
      setMessage({
        tone: "notice",
        text: keepDays
          ? "Roam history is kept for " + data.roam_history_days + " days."
          : data.client_tracking_enabled
            ? tracking
              ? "Tracking frequency changed. New positions appear after the next poll."
              : "Device tracking is on. Devices appear after the next poll."
            : "Device tracking is off. Data already collected stays until it expires or is cleared.",
      });
    } catch (err) {
      setMessage({
        tone: "error",
        text: err instanceof Error ? err.message : "Could not save device tracking",
      });
    } finally {
      setTrackBusy(false);
    }
  }
  async function patchClient(
    c: WifiClient,
    change: { label?: string; hidden?: boolean; pinned_room_id?: string },
  ) {
    setMessage(null);
    try {
      const r = await apiFetch("/api/wifi-clients/" + c.id, "PATCH", change);
      if (!r.ok) throw Error();
      setClients((prev) => prev.map((x) => (x.id === c.id ? { ...x, ...change } : x)));
      if (change.pinned_room_id !== undefined) void loadClients();
    } catch {
      setMessage({ tone: "error", text: "Could not update the device." });
    }
  }
  async function clearClients() {
    if (
      !(await confirm({
        title: "Clear tracked devices?",
        body: "Delete every tracked device, its last location and its roaming history? This cannot be undone.",
        confirmLabel: "Clear device data",
        danger: true,
      }))
    )
      return;
    try {
      const r = await apiFetch("/api/wifi-clients", "DELETE");
      if (!r.ok) throw Error();
      setClients([]);
      setEvents([]);
      setMessage({ tone: "notice", text: "Device data cleared." });
      onChanged();
    } catch {
      setMessage({ tone: "error", text: "Could not clear device data." });
    }
  }
  // Usage opens the map with ?device=; Clear drops the highlight and the query so a reload does not bring it back.
  function clearFocus() {
    setFocusId("");
    const u = new URL(window.location.href);
    u.searchParams.delete("device");
    window.history.replaceState(null, "", u.pathname + u.search);
  }
  function selectFloor(id: string) {
    setFloorId(id);
    setCoverageRoom(null);
    if (zoomRef.current) clearRoom();
    const u = new URL(window.location.href);
    if (id) u.searchParams.set("floor", id);
    else u.searchParams.delete("floor");
    window.history.replaceState(null, "", u.pathname + u.search);
  }
  function setSideTab(next: "room" | "walls") {
    setSideTabState(next);
    const u = new URL(window.location.href);
    if (next === "walls") u.searchParams.set("side", "walls");
    else u.searchParams.delete("side");
    window.history.replaceState(null, "", u.pathname + u.search);
  }
  // Adding the first floor turns the implicit Ground floor into a real one and leaves every
  // existing room on it; the saved JSON only changes when this runs.
  function addFloor() {
    if (floors.length >= 6) {
      setMessage({ tone: "error", text: "A plan can have at most six floors." });
      return;
    }
    const names = ["Ground", "First", "Second", "Third", "Fourth", "Fifth"];
    const id = "f" + Date.now().toString(36);
    const existing = plan.floors ?? [];
    const list = existing.length
      ? [...existing, { id, name: names[existing.length] ?? "Floor " + (existing.length + 1) }]
      : [
          { id: "ground", name: "Ground" },
          { id, name: "First" },
        ];
    // Every room and placement now names its floor, so the per-floor overlap check is exact.
    const ground = existing[0]?.id ?? "ground";
    function onGround<T extends { floor?: string }>(x: T): T {
      return x.floor ? x : { ...x, floor: ground };
    }
    change({
      ...plan,
      floors: list,
      rooms: plan.rooms.map(onGround),
      placements: plan.placements.map(onGround),
      ...(plan.doors?.length ? { doors: plan.doors.map(onGround) } : {}),
      ...(plan.walls?.length ? { walls: plan.walls.map(onGround) } : {}),
    });
    selectFloor(id);
    setMessage({ tone: "notice", text: "Floor added. Draw its rooms with Edit map." });
  }
  function renameFloor(id: string, name: string) {
    change({ ...plan, floors: (plan.floors ?? []).map((f) => (f.id === id ? { ...f, name } : f)) });
  }
  async function removeFloor(id: string) {
    const list = plan.floors ?? [];
    if (list.length <= 1) return;
    const found = list.find((f) => f.id !== id);
    if (!found) return;
    const target: MapFloor = found;
    const count = roomCount(id);
    if (
      !(await confirm({
        title: "Remove this floor?",
        body:
          count > 0
            ? "Its " +
              count +
              (count === 1 ? " room moves" : " rooms move") +
              " to " +
              target.name +
              ". This cannot be undone."
            : "The floor has no rooms. This cannot be undone.",
        confirmLabel: "Remove floor",
        danger: true,
      }))
    )
      return;
    function move<T extends { floor?: string }>(x: T): T {
      return (x.floor || firstFloor) === id ? { ...x, floor: target.id } : x;
    }
    change({
      ...plan,
      floors: list.filter((f) => f.id !== id),
      rooms: plan.rooms.map(move),
      placements: plan.placements.map(move),
      ...(plan.doors?.length ? { doors: plan.doors.map(move) } : {}),
      ...(plan.walls?.length ? { walls: plan.walls.map(move) } : {}),
    });
    if (activeFloor === id) selectFloor(target.id);
  }
  function toggleCoverage(next: boolean) {
    setCoverageOn(next);
    setCoverageRoom(null);
    const u = new URL(window.location.href);
    if (next) u.searchParams.set("layer", "coverage");
    else u.searchParams.delete("layer");
    window.history.replaceState(null, "", u.pathname + u.search);
  }
  function calibrateFromCoverage(room: CoverageRoom) {
    setCoverageRoom(null);
    setCalRoom(room.id);
  }

  useEffect(() => {
    const el = svg.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.getBoundingClientRect().width || 900));
    ro.observe(el);
    setWidth(el.getBoundingClientRect().width || 900);
    return () => ro.disconnect();
  }, []);
  // The map is reachable as /floor-plan?device=<id>. Follow URL changes (Map nav, back/forward)
  // so the highlight can never drift from the address bar.
  useEffect(() => {
    const on = () => setFocusId(new URLSearchParams(window.location.search).get("device") ?? "");
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  useEffect(() => {
    const on = () =>
      setCoverageOn(new URLSearchParams(window.location.search).get("layer") === "coverage");
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  // Back and forward move between floors too, so the tabs can never drift from the address bar.
  useEffect(() => {
    const on = () => {
      const q = new URLSearchParams(window.location.search);
      setFloorId(q.get("floor") ?? "");
      setSideTabState(q.get("side") === "walls" ? "walls" : "room");
    };
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  useEffect(() => {
    if (editing) setCoverageRoom(null);
  }, [editing]);
  useEffect(() => {
    const on = () => setVisible(!document.hidden);
    document.addEventListener("visibilitychange", on);
    return () => document.removeEventListener("visibilitychange", on);
  }, []);
  // The estimate depends on walls and placements, so read it again whenever a save lands.
  useEffect(() => {
    if (reachOn && !editing && status === "saved") void reach.reload();
  }, [status, reachOn, editing, reach.reload]);
  // A refresh can change a room's numbers; keep the open panel on the current row.
  useEffect(() => {
    if (!coverageRoom || coverage.state.phase !== "ready") return;
    const next = coverage.state.data.rooms.find((r) => r.id === coverageRoom.id);
    if (next && next !== coverageRoom) setCoverageRoom(next);
    else if (!next) setCoverageRoom(null);
  }, [coverage.state]);
  // A wired device is not in /api/wifi-clients, so resolve the focused id through the current
  // port snapshot. This runs only when Usage opens the map with ?device=; normal map loads do
  // not pay for it. The id is the same keyed hash in both places.
  useEffect(() => {
    if (!focusId || !clientsReady || clients.some((c) => c.id === focusId)) {
      setWiredFocus(null);
      setWiredFocusState("idle");
      return;
    }
    let live = true;
    setWiredFocus(null);
    setWiredFocusState("loading");
    void (async () => {
      try {
        const r = await apiFetch("/api/usage?hours=1");
        if (!r.ok) throw Error();
        const v: UsageView = await r.json();
        const hit = v.interfaces.flatMap((i) =>
          (i.clients ?? []).filter((c) => c.id === focusId).map((c) => ({ c, i })),
        )[0];
        if (!live) return;
        if (hit?.c.id) {
          setWiredFocus({
            id: hit.c.id,
            deviceId: hit.i.device_id,
            deviceName: hit.i.device_name,
            port: hit.i.label || hit.i.name,
            name: hit.c.name,
            macHint: hit.c.mac_hint,
            ip: hit.c.ip,
            attachment: hit.c.attachment,
          });
          setWiredFocusState("found");
        } else {
          setWiredFocusState("missing");
        }
      } catch {
        if (live) setWiredFocusState("missing");
      }
    })();
    return () => {
      live = false;
    };
  }, [focusId, clientsReady, clients]);
  useEffect(() => {
    if (!focusRoom) return;
    const el = card.current?.querySelector<HTMLInputElement>(`input[data-room="${focusRoom}"]`);
    el?.focus();
    el?.select();
    setFocusRoom("");
  }, [focusRoom]);
  const nameOf = (id: string) => devices.find((d) => d.id === id)?.name ?? "Unknown access point";
  const online = (id: string) => devices.find((d) => d.id === id)?.status === "online";
  // The shown part of the picture is `cr` (fractions); the full picture is drawn larger and clipped to it.
  const cr = plan.image?.crop ?? FULL_CROP;
  const img = imageView(plan);
  const cropping = draft !== null && img !== null;
  const foreignInfo = activeFloor === firstFloor ? foreignRouterNode(netState, devices) : null;
  const foreignRouter: ForeignRouterMapNode | null = foreignInfo
    ? {
        id: foreignInfo.id,
        name: foreignInfo.name,
        detail: foreignInfo.detail,
        ...foreignRouterCanvasPos(view.rooms, view.placements),
      }
    : null;
  const fit = {
    x: Math.max(
      6,
      cropping && img ? img.fullX + img.fullW + 1 : 0,
      ...view.rooms.map((r) => r.x + r.w + 1),
      ...view.placements.map((a) => a.x + 1),
      foreignRouter ? foreignRouter.x + 2.4 : 0,
      img ? img.x + img.width_m + 1 : 0,
    ),
    y: Math.max(
      4,
      ...view.rooms.map((r) => r.y + r.h + 1),
      ...view.placements.map((a) => a.y + 1),
      foreignRouter ? foreignRouter.y + 2.5 : 0,
      cropping && img ? img.fullY + img.fullH + 1 : 0,
      img ? img.y + img.h + 1 : 0,
    ),
  };
  // The canvas is held still while dragging so the pointer-to-plan mapping does not shift under the cursor.
  const { x: extentX, y: extentY } = drag?.extent ?? fit;
  const pz = usePanZoom(svg, -PAD, -PAD, extentX + PAD, extentY + PAD, (t) =>
      isPanBlocked({
        adjust,
        cropping,
        editing,
        tool,
        canEdit,
        hitEditable:
          t instanceof Element &&
          Boolean(
            t.closest(
              ".fp-room,.fp-room-part,.fp-room-name,.fp-ap-g,.fp-handle,.fp-door-g,.fp-free-wall",
            ),
          ),
      }),
    ),
    px = pz.vw / Math.max(width, 200),
    P = (n: number) => n * px; // P(n): n screen pixels in plan units
  // Scale bar: the longest round length that is at most about 150 screen pixels wide.
  const [unit, setUnitState] = useState<Unit>(defaultUnit),
    setUnit = (u: Unit) => {
      setUnitState(u);
      saveUnit(u);
    };
  const scaleLen = scaleChoices(unit).find((f) => toMetres(f, unit) / px <= 150) ?? 1;
  const cal = useCalibration(logicalRooms, canEdit);
  const ed = useDragEdit({
    svg,
    pz,
    plan,
    firstFloor,
    change,
    begin,
    end,
    editing,
    tool,
    drag,
    setDrag,
    fit,
    select: setSel,
    img,
    draft,
    setDraft,
    addRoom,
    addDoor,
    addWall,
  });
  // Camera focus: one room fills the canvas while the others fade back. The URL remembers the room so
  // Back and shared links work; Escape, the breadcrumb and Fit animate home.
  function zoomToRoom(id: string) {
    if (zoomRef.current === id) return;
    const had = Boolean(zoomRef.current);
    zoomRef.current = id;
    setZoomRoom(id);
    setCoverageRoom(null);
    const u = new URL(window.location.href);
    u.searchParams.set("room", id);
    if (had) window.history.replaceState(null, "", u.pathname + u.search);
    else {
      window.history.pushState(null, "", u.pathname + u.search);
      zoomPushed.current = true;
    }
  }
  function clearRoom() {
    zoomRef.current = "";
    setZoomRoom("");
    const u = new URL(window.location.href);
    u.searchParams.delete("room");
    window.history.replaceState(null, "", u.pathname + u.search);
    zoomPushed.current = false;
  }
  function leaveRoom() {
    const id = zoomRef.current;
    if (!id) return;
    focusBackTo.current = id;
    if (zoomPushed.current) {
      zoomPushed.current = false;
      zoomRef.current = "";
      setZoomRoom("");
      window.history.back();
    } else clearRoom();
  }
  useEffect(() => {
    if (!planReady) return;
    if (zoomedGroup) {
      zoomWasOn.current = true;
      pz.flyTo(zoomedGroup.bounds);
    } else if (zoomWasOn.current) {
      zoomWasOn.current = false;
      pz.home();
    }
  }, [planReady, zoomRoom, view.rooms.length]);
  useEffect(() => {
    if (editing && zoomRef.current) clearRoom();
  }, [editing]);
  useEffect(() => {
    if (!editing || sel?.kind !== "room") setJoinTargetId("");
  }, [editing, sel?.kind, sel?.id]);
  useEffect(() => {
    if (zoomRoom && document.activeElement === document.body)
      document.querySelector<HTMLButtonElement>(".fp-crumb")?.focus();
  }, [zoomRoom]);
  useEffect(() => {
    if (zoomRoom || !focusBackTo.current) return;
    const el = document.querySelector<SVGElement>('[data-room="' + focusBackTo.current + '"]');
    focusBackTo.current = "";
    el?.focus();
  }, [zoomRoom, view.rooms.length]);
  useEffect(() => {
    const on = () => {
      const id = new URLSearchParams(window.location.search).get("room") ?? "";
      if (!id && zoomRef.current) focusBackTo.current = zoomRef.current;
      zoomRef.current = id;
      setZoomRoom(id);
    };
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  useEffect(() => {
    if (!zoomRoom) return;
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (
        e.key !== "Escape" ||
        editing ||
        calRoom ||
        wizard ||
        t.closest("input,textarea,select,[contenteditable],[role=dialog]") ||
        document.querySelector("[role=dialog]")
      )
        return;
      e.preventDefault();
      leaveRoom();
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  });
  function applyMode(next: EditorMode) {
    setTool(next.tool);
    setAdjust(next.adjust);
    setDraft(next.draft);
  }
  function pickTool(next: Tool) {
    applyMode(selectEditorTool(next));
  }
  function toggleAdjust(next: boolean) {
    applyMode(setImageAdjustMode({ tool, adjust, draft }, next));
  }
  function startCrop() {
    applyMode(startImageCropMode(cr));
  }
  function applyCrop() {
    if (!img || !draft) return;
    const w = draft.w * img.fullW;
    if (w < 1) {
      setMessage({
        tone: "error",
        text: "The cropped picture would be too narrow. Keep more of it.",
      });
      return;
    }
    const full = draft.x < 0.001 && draft.y < 0.001 && draft.w > 0.999 && draft.h > 0.999;
    const { crop: _old, ...rest } = plan.image!;
    change(
      latch({
        ...plan,
        image: {
          ...rest,
          x: img.fullX + draft.x * img.fullW,
          y: img.fullY + draft.y * img.fullH,
          width_m: w,
          ...(full ? {} : { crop: draft }),
        },
      }),
    );
    setDraft(null);
  }
  function renameRoom(id: string) {
    setSel({ kind: "room", id });
    setFocusRoom(id);
  }
  function addRoom(r?: Omit<FloorRoom, "id" | "name">) {
    const id = "r" + Date.now().toString(36),
      n = view.rooms.length + 1,
      x = Math.min(MAX - 12 * FT, Math.max(0, ...view.rooms.map((r) => r.x + r.w)));
    const walls = roomWallsForDefault(plan.default_wall);
    change({
      ...plan,
      rooms: [
        ...plan.rooms,
        {
          id,
          name: "Room " + n,
          ...(activeFloor ? { floor: activeFloor } : {}),
          ...(walls ? { walls } : {}),
          ...(r ?? { x, y: 0, w: 12 * FT, h: 10 * FT }),
        },
      ],
    });
    setEditing(true);
    setTool("select");
    setSel({ kind: "room", id });
    setFocusRoom(id);
  }
  // One click adds an L-shaped room: two joined rectangles the user can then resize by part.
  function addLRoom() {
    const id = "r" + Date.now().toString(36),
      n = view.rooms.length + 1,
      x = Math.min(MAX - 12 * FT, Math.max(0, ...view.rooms.map((r) => r.x + r.w)));
    const walls = roomWallsForDefault(plan.default_wall);
    const parts = lShapeParts(id, "Room " + n, x, 0).map((p) => ({
      ...p,
      ...(activeFloor ? { floor: activeFloor } : {}),
      ...(walls ? { walls } : {}),
    }));
    change({ ...plan, rooms: [...plan.rooms, ...parts] });
    setEditing(true);
    setTool("select");
    setSel({ kind: "room", id: parts[0].id });
    setFocusRoom(parts[0].id);
  }
  async function applyAllWalls(scope: WallScope, material: WallMaterial) {
    const preview = planBulkWallChange(view.rooms, scope, material, firstFloor);
    if (preview.walls === 0) return;
    const wWord = preview.walls === 1 ? "wall" : "walls";
    const rWord = preview.rooms === 1 ? "room" : "rooms";
    const wallLabel = wallChoices.find((c) => c.value === material)?.label ?? material;
    const scopeWord = scope === "outside" ? "outside" : scope === "inside" ? "inside" : "all";
    const summary = `Changes ${preview.walls} ${wWord} in ${preview.rooms} ${rWord} on ${activeFloorName}.`;
    if (
      !(await confirm({
        title: `Change ${scopeWord} walls on ${activeFloorName}?`,
        body: `${summary} Sets them to ${wallLabel}.`,
        confirmLabel: "Apply to this floor",
      }))
    )
      return;
    const nextRooms = applyBulkWallChange(plan.rooms, activeFloor, firstFloor, scope, material);
    change({ ...plan, rooms: nextRooms });
    toast(
      `Changed ${preview.walls} ${wWord} in ${preview.rooms} ${rWord} on ${activeFloorName}.`,
      "ok",
      {
        label: "Undo",
        run: undo,
      },
    );
  }
  function setDefaultWall(wall: WallMaterial) {
    change({ ...plan, default_wall: wall === "drywall" ? undefined : wall });
  }
  async function done() {
    if (
      (await flush()) ||
      (await confirm({
        title: "Leave without saving?",
        body: "Your latest changes could not be saved. They stay on this page until you leave it.",
        confirmLabel: "Leave",
        danger: true,
      }))
    ) {
      setEditing(false);
      setSel(null);
      pickTool("select");
    }
  }
  useEditorKeys({
    editing,
    sel,
    plan,
    firstFloor,
    change,
    undo,
    redo,
    setTool: pickTool,
    setSel,
    deleteRoom,
    removeAp,
    deleteDoor,
    deleteWall,
  });
  // The map is view-only on a phone. "Edit anyway" is a deliberate exception that lasts until the
  // viewport changes or the editor is closed.
  useEffect(() => {
    setEditPrompt(false);
    if (phone) {
      setEditing(false);
      setSel(null);
      pickTool("select");
    }
  }, [phone]);
  async function resetCal(id: string) {
    const r = plan.rooms.find((x) => x.id === id);
    if (
      !r ||
      !(await confirm({
        title: "Remove calibration?",
        body:
          "Remove the calibration of " +
          r.name +
          "? The room will go back to an uncalibrated match.",
        confirmLabel: "Remove calibration",
        danger: true,
      }))
    )
      return;
    try {
      await cal.reset(id);
      void loadClients();
    } catch (e) {
      setMessage({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not reset the room.",
      });
    }
  }
  // The old address /floor-plan?tab=calibration opens the first room that still needs calibrating.
  const calLink = useRef(new URLSearchParams(window.location.search).get("tab") === "calibration");
  useEffect(() => {
    if (!calLink.current || !planReady || !canEdit || !cal.loaded || !view.rooms.length) return;
    calLink.current = false;
    const u = new URL(window.location.href);
    u.searchParams.delete("tab");
    window.history.replaceState(null, "", u.pathname + u.search);
    if (cal.next) setCalRoom(cal.next.id);
  });
  function deleteRoom(id: string) {
    const remaining = plan.rooms.filter((r) => r.id !== id);
    const clearIds = new Set<string>();
    const byKey = new Map<string, FloorRoom[]>();
    for (const r of remaining) {
      if (!r.group) continue;
      const k = (r.floor || firstFloor) + "\0" + r.group;
      const list = byKey.get(k) ?? [];
      list.push(r);
      byKey.set(k, list);
    }
    for (const parts of byKey.values()) {
      if (parts.length <= 1 || !isGroupConnected(parts, firstFloor)) {
        parts.forEach((p) => clearIds.add(p.id));
      }
    }
    const rooms = remaining.map((r) => {
      if (!clearIds.has(r.id)) return r;
      const { group: _g, ...plain } = r;
      return plain;
    });
    const rawDoors = (plan.doors ?? []).filter((d) => d.room !== id);
    const doors = sanitizeGroupDoors(rawDoors, rooms, firstFloor);
    change({ ...plan, rooms, doors });
    setJoinTargetId("");
    setSel(null);
  }
  function addDoor(x: number, y: number) {
    const hit = hitWallForDoor(view.rooms, x, y, 0.5, firstFloor);
    if (!hit) {
      setMessage({ tone: "notice", text: "Click on a room wall to place a door." });
      return;
    }
    const exposed = exposedWallIntervals(hit.room, hit.side, view.rooms, firstFloor);
    const origin = hit.side === "n" || hit.side === "s" ? hit.room.x : hit.room.y;
    const targetSpan =
      exposed.find(
        ([lo, hi]) => origin + hit.offset >= lo - EPS && origin + hit.offset <= hi + EPS,
      ) ?? exposed[0];
    const spanLen = targetSpan ? targetSpan[1] - targetSpan[0] : hit.sideLen;
    if (spanLen < DOOR_MIN_W) {
      setMessage({ tone: "notice", text: "This exposed wall segment is too short for a door." });
      return;
    }
    const width = Math.min(DOOR_DEFAULT_W, spanLen);
    let at = doorAtFromPoint(hit.room, hit.side, x, y, width);
    if (targetSpan) {
      const minAt = Math.max(0, targetSpan[0] - origin);
      const maxAt = Math.max(minAt, targetSpan[1] - origin - width);
      at = Math.min(Math.max(at, minAt), maxAt);
    }
    const id = "d" + Date.now().toString(36);
    const doorFloor = hit.room.floor || activeFloor;
    const next: FloorDoor = {
      id,
      room: hit.room.id,
      side: hit.side,
      at,
      width,
      material: "wood",
      state: "open",
      ...(doorFloor ? { floor: doorFloor } : {}),
    };
    change({ ...plan, doors: [...(plan.doors ?? []), next] });
    setTool("select");
    setSel({ kind: "door", id });
  }
  function patchDoor(id: string, p: Partial<FloorDoor>) {
    change({
      ...plan,
      doors: (plan.doors ?? []).map((d) => (d.id === id ? { ...d, ...p } : d)),
    });
  }
  // Flip a door open or closed right on the map; the plan saves at once and the reach estimate
  // is read again, so the range redraws.
  function toggleDoor(id: string) {
    if (!canEdit) return;
    const door = (plan.doors ?? []).find((d) => d.id === id);
    if (!door || doorMaterialOf(door) === "none") return;
    patchDoor(id, {
      material: doorMaterialOf(door),
      state: doorStateOf(door) === "open" ? "closed" : "open",
      kind: undefined,
    });
    void save();
  }
  function addWall(x1: number, y1: number, x2: number, y2: number) {
    const id = "w" + Date.now().toString(36);
    const next: FreeWall = {
      id,
      x1,
      y1,
      x2,
      y2,
      material: "drywall",
      ...(activeFloor ? { floor: activeFloor } : {}),
    };
    change({ ...plan, walls: [...(plan.walls ?? []), next] });
    setTool("select");
    setSel({ kind: "wall", id });
  }
  function patchWall(id: string, p: Partial<FreeWall>) {
    change({ ...plan, walls: (plan.walls ?? []).map((w) => (w.id === id ? { ...w, ...p } : w)) });
  }
  function deleteWall(id: string) {
    const walls = (plan.walls ?? []).filter((w) => w.id !== id);
    change({ ...plan, walls: walls.length ? walls : undefined });
    setSel(null);
  }
  function setLossOverrides(next: Record<string, LossOverride> | undefined) {
    change({ ...plan, loss_overrides: next && Object.keys(next).length ? next : undefined });
    void save();
  }
  function setSlab(id: string, slab: "concrete" | "wood") {
    change({ ...plan, floors: (plan.floors ?? []).map((f) => (f.id === id ? { ...f, slab } : f)) });
    void save();
  }
  function deleteDoor(id: string) {
    const doors = (plan.doors ?? []).filter((d) => d.id !== id);
    change({ ...plan, doors: doors.length ? doors : undefined });
    setSel(null);
  }
  function removeAp(id: string) {
    change({ ...plan, placements: plan.placements.filter((a) => a.device_id !== id) });
    setSel(null);
  }
  function setApRoom(deviceId: string, roomId: string) {
    const target = roomId ? view.rooms.find((r) => r.id === roomId) : undefined;
    const parts = target ? groupParts(view.rooms, target, firstFloor) : [];
    change({
      ...plan,
      placements: plan.placements.map((a) => {
        if (a.device_id !== deviceId) return a;
        if (!target) {
          const rest = { ...a };
          delete rest.room_id;
          return rest;
        }
        const alreadyInside = parts.some(
          (r) => a.x > r.x && a.x < r.x + r.w && a.y > r.y && a.y < r.y + r.h,
        );
        const pos = alreadyInside
          ? { x: a.x, y: a.y }
          : { x: target.x + target.w / 2, y: target.y + Math.min(WALL_INSET, target.h / 2) };
        return { ...a, ...pos, room_id: target.id };
      }),
    });
  }
  function patchRoom(id: string, p: Partial<FloorRoom>) {
    const cur = plan.rooms.find((r) => r.id === id);
    if (!cur) return;
    const syncName = p.name !== undefined && Boolean(cur.group);
    const next = plan.rooms.map((r) => {
      if (r.id === id) return { ...r, ...p };
      if (syncName && sameGroup(r, cur, firstFloor)) return { ...r, name: p.name! };
      return r;
    });
    if (!next.every((r) => isFree(r, next))) {
      setMessage({
        tone: "error",
        text: "Rooms cannot overlap. Move the other room first or pick a smaller size.",
      });
      return;
    }
    const updated = next.find((r) => r.id === id);
    if (updated?.group && !isGroupConnected(groupParts(next, updated, firstFloor), firstFloor)) {
      setMessage({
        tone: "error",
        text: "Joined room parts must keep touching along a shared edge.",
      });
      return;
    }
    const clamped =
      updated && plan.doors?.length ? clampDoorsForRoom(plan.doors, updated) : plan.doors;
    const doors = sanitizeGroupDoors(clamped, next, firstFloor);
    change({ ...plan, rooms: next, doors });
  }
  function handleJoinPick(pickedId: string) {
    if (sel?.kind !== "room") return;
    const cur = view.rooms.find((r) => r.id === sel.id);
    const cand = view.rooms.find((r) => r.id === pickedId);
    if (!cur || !cand || cur.id === cand.id) return;
    if (sameGroup(cur, cand, firstFloor)) {
      setSel({ kind: "room", id: cand.id });
      setJoinTargetId("");
      return;
    }
    if (
      !sharedWall(
        { ...cur, floor: cur.floor || firstFloor },
        { ...cand, floor: cand.floor || firstFloor },
      )
    ) {
      setMessage({ tone: "notice", text: "Only rooms that share an edge can join into one room." });
      return;
    }
    setJoinTargetId(pickedId);
  }
  function handleJoinRooms(idA: string, idB: string) {
    const next = joinRooms(plan, idA, idB, firstFloor);
    if (!next) {
      setMessage({ tone: "notice", text: "Pick two touching rooms on this floor to join." });
      return;
    }
    change(next);
    setJoinTargetId("");
  }
  function handleSplitRoom(id: string) {
    const next = splitRoom(plan, id, firstFloor);
    if (!next) return;
    change(next);
    setJoinTargetId("");
  }
  function setWall(id: string, side: WallSide, material: WallMaterial) {
    change({ ...plan, rooms: setSharedWall(plan.rooms, id, side, material, firstFloor) });
  }
  function placeDevice(id: string) {
    const load = (r: FloorRoom) => view.placements.filter((a) => inRoom(r, a.x, a.y, EPS)).length,
      r = [...view.rooms].sort((a, b) => load(a) - load(b))[0],
      // Place near the bottom wall so the AP badge never overlaps the room label at top center.
      pos = r ? { x: r.x + r.w / 2, y: r.y + Math.max(r.h / 2, r.h - WALL_INSET) } : { x: 1, y: 1 };
    change({
      ...plan,
      placements: [
        ...plan.placements,
        {
          device_id: id,
          ...pos,
          ...(r ? { room_id: r.id } : {}),
          ...(activeFloor ? { floor: activeFloor } : {}),
        },
      ],
    });
    setSel({ kind: "ap", id });
  }
  // Uploading stores the picture on the server at once; only its facts are merged here so
  // room edits that are not saved yet are kept.
  async function uploadImage(file: File) {
    setImgBusy(true);
    setMessage(null);
    try {
      const data = await apiJSON<{ image?: Plan["image"] }>(
        "/api/floor-plan/image",
        "PUT",
        file,
        "Could not upload the image",
      );
      set(
        (p) =>
          latch({
            ...p,
            image:
              p.image && data.image
                ? {
                    ...data.image,
                    ...(p.rooms.length || p.placements.length
                      ? { x: p.image.x, y: p.image.y }
                      : { x: 0, y: 0 }),
                    width_m: p.image.width_m,
                  }
                : data.image && lastWidth
                  ? { ...data.image, width_m: lastWidth }
                  : data.image,
          }),
        true,
      );
      applyMode(setImageAdjustMode({ tool, adjust, draft }, true));
      setMessage({
        tone: "notice",
        text: "Plan image uploaded. Set its width or drag its corner so it lines up, then draw the rooms over it.",
      });
    } catch (err) {
      setMessage({
        tone: "error",
        text: err instanceof Error ? err.message : "Could not upload the image",
      });
    } finally {
      setImgBusy(false);
    }
  }
  async function removeImage() {
    if (
      !(await confirm({
        title: "Remove plan image?",
        body: "Remove the plan image? Rooms and access points stay.",
        confirmLabel: "Remove image",
        danger: true,
      }))
    )
      return;
    setImgBusy(true);
    try {
      const r = await apiFetch("/api/floor-plan/image", "DELETE");
      if (!r.ok) throw Error();
      if (plan.image) setLastWidth(plan.image.width_m);
      set((p) => ({ ...p, image: undefined }));
      setAdjust(false);
      setDraft(null);
    } catch {
      setMessage({ tone: "error", text: "Could not remove the plan image." });
    } finally {
      setImgBusy(false);
    }
  }

  const apOf = (id: string) =>
    view.placements.find((a) => a.device_id === id && !wifiAbsent(a.device_id));
  const apFor = (c: WifiClient) => apOf(placedAt(c)) ?? apOf(c.device_id);
  // A calibrated match, an HA area mapping or a pin forces the room (R6); the dot then needs no
  // access point on the plan. The pin is a manual choice and applies while the device is connected
  // too. Otherwise the device name can suggest a room before falling back to the room of its access
  // point.
  const pinnedRoom = (c: WifiClient) =>
    c.pinned_room_id ? view.rooms.find((r) => r.id === c.pinned_room_id) : undefined;
  // Same order as the server's room presence: a Home Assistant area is authoritative, then a
  // manual pin, then the calibrated room. The pin still wins over calibration and the old AP anchor.
  const forcedRoom = (c: WifiClient) => {
    const fromSource =
      c.room_source && c.room_id ? view.rooms.find((r) => r.id === c.room_id) : undefined;
    return c.room_source === "home_assistant" ? fromSource : (pinnedRoom(c) ?? fromSource);
  };
  const namedRoom = (c: WifiClient) => (forcedRoom(c) ? undefined : guessedRoom(c, view.rooms));
  const roomFor = (c: WifiClient) => forcedRoom(c) ?? namedRoom(c);
  const dotAnchor = (c: WifiClient) => {
    const r = roomFor(c);
    return r ? { x: r.x + r.w / 2, y: r.y + r.h / 2 } : apFor(c);
  };
  const onMap = clients.filter((c) => !c.hidden && dotAnchor(c));
  const placed = placeDots(
      view.rooms,
      onMap.map((c) => ({ id: c.id, ap: dotAnchor(c)!, room: roomFor(c)?.id })),
      P(16),
      firstFloor,
    ),
    dots = onMap.map((c) => ({ c, ...placed.get(c.id)! }));
  // A wired device sits in the room of the device it is plugged into; usagePages resolve the
  // id to that device and port before this point.
  const wiredAnchor = wiredFocus
    ? view.placements.find((a) => a.device_id === wiredFocus.deviceId)
    : undefined;
  const wiredPos =
    wiredFocus && wiredAnchor
      ? placeDots(view.rooms, [{ id: wiredFocus.id, ap: wiredAnchor }], P(16), firstFloor).get(
          wiredFocus.id,
        )
      : undefined;
  const wiredDot = wiredFocus && wiredPos ? { ...wiredFocus, ...wiredPos } : undefined;
  const focusWiredName = wiredFocus ? wiredFocus.name || wiredFocus.macHint : undefined;
  const unplaced = devices.filter((d) => !plan.placements.some((a) => a.device_id === d.id));
  // Usage links here with ?device=<hashed client ID>, for a tracked Wi-Fi client or a wired one.
  const focusDot = dots.find((d) => d.c.id === focusId),
    focusClient = clients.find((c) => c.id === focusId);
  const focusName = focusDot
    ? focusDot.c.label || focusDot.c.name || "Unknown device"
    : focusClient
      ? focusClient.label || focusClient.name || "Unknown device"
      : undefined;
  // Usage ranges reach back further than the 24 h the map keeps, so an ID can be valid and still
  // have no dot. Say which case it is instead of implying the plan is wrong.
  const focusIsClient = /^[0-9a-f]{64}$/.test(focusId);
  const focusIsWired = Boolean(focusId) && !focusDot && !focusClient;
  let focusText: ReactNode = null;
  if (focusId) {
    if (!planReady || !clientsReady) focusText = "Finding the device…";
    else if (!planOk) focusText = "Could not read the floor plan.";
    else if (focusDot)
      focusText = (
        <>
          Showing <b>{focusName}</b> on the map. It is highlighted in orange.
        </>
      );
    else if (focusClient?.hidden)
      focusText = (
        <>
          {focusName || "This device"} is hidden from the map. Use Show on map in the Devices list.
        </>
      );
    else if (focusClient)
      focusText = (
        <>
          {focusName} is tracked but has no room on the map yet. Add the access point it uses with
          Edit map, Add access point.
        </>
      );
    else if (focusIsWired && (wiredFocusState === "idle" || wiredFocusState === "loading"))
      focusText = "Finding the device…";
    else if (wiredDot)
      focusText = (
        <>
          Showing <b>{focusWiredName}</b> on the map.{" "}
          {wiredFocus!.attachment ??
            "Plugged into " +
              wiredFocus!.deviceName +
              (wiredFocus!.port ? ", port " + wiredFocus!.port : ", port unknown")}
          ; it is placed in that device's room, and wired devices have no signal estimate.
        </>
      );
    else if (wiredFocus)
      focusText = (
        <>
          {focusWiredName} is wired to {wiredFocus.deviceName}, but that device is not placed on the
          map yet. Add it with Edit map, Add access point.
        </>
      );
    else if (!clientsOk) focusText = "Could not read tracked devices.";
    else if (wiredFocusState === "missing" || focusIsClient)
      focusText = (
        <>
          This device has no current position: it was not seen on Wi-Fi in the last 24 hours and it
          is not on a wired port now. Open a shorter Usage range or wait for the next poll.
        </>
      );
    else focusText = <>Open Usage, then click a device name to show it on the map.</>;
  }

  return (
    <section className={"audit-section fp" + (editing ? " fp-editing" : "")}>
      {status === "error" && <Callout tone="error">{error}</Callout>}
      {message && (
        <Callout tone={message.tone === "error" ? "error" : "ok"}>
          {message.text}
          <Button variant="secondary" size="sm" onClick={() => setMessage(null)}>
            Dismiss
          </Button>
        </Callout>
      )}
      <div className="fp-grid">
        <div className="fp-card fp-map">
          <FloorBar
            floors={floors}
            active={activeFloor}
            canManage={isAdmin && !editing}
            roomCount={roomCount}
            onSelect={selectFloor}
            onAdd={addFloor}
            onRename={renameFloor}
            onRemove={(id) => void removeFloor(id)}
          />
          {editing ? (
            <EditorToolbar
              {...{
                tool,
                setTool: pickTool,
                canUndo,
                canRedo,
                undo,
                redo,
                unit,
                setUnit,
                status,
                dirty,
                done,
                unplaced,
                placeDevice,
                addLRoom,
              }}
              retry={() => void retry()}
              showPicture={() => setSel(null)}
            />
          ) : (
            <div className="fp-toolbar">
              <div className="fp-legend">
                <span className="fp-chip">
                  <i className="fp-dot on" />
                  Connected
                </span>
                <span className="fp-chip">
                  <i className="fp-dot off" />
                  Seen in the last 24 h
                </span>
                <span className="fp-chip">
                  <i className="fp-dot ap" />
                  Access point
                </span>
                <span className="fp-chip">
                  <i className="fp-dot wired" />
                  Wired (room of its port)
                </span>
                {foreignRouter && (
                  <span className="fp-chip">
                    <i className="fp-dot unmanaged" />
                    Unmanaged router
                  </span>
                )}
              </div>
              <div className="fp-view-opts">
                <Toggle label="Show coverage" checked={coverageOn} onChange={toggleCoverage} />
                <Toggle label="Show wall types" checked={wallsOn} onChange={setWallsOn} />
                <Toggle label="Wi-Fi reach" checked={reachOn} onChange={setReachOn} />
                {reachOn && floors.length > 1 && (
                  <Toggle
                    label="Show reach from other floors"
                    checked={crossFloor}
                    onChange={setCrossFloor}
                  />
                )}
                {reachOn && (
                  <Segmented
                    label="Band"
                    value={band}
                    onChange={(v) => setBand(v as ReachBand)}
                    options={[
                      { value: "5", label: "5 GHz" },
                      { value: "2.4", label: "2.4 GHz" },
                    ]}
                  />
                )}
                <Segmented
                  label="Units"
                  value={unit}
                  onChange={(v) => setUnit(v as Unit)}
                  options={[
                    { value: "m", label: "m" },
                    { value: "ft", label: "ft" },
                  ]}
                />
                {canEdit && (
                  <Button
                    variant="secondary"
                    onClick={() => (phone ? setEditPrompt(true) : setEditing(true))}
                    icon={<Pencil size={14} />}
                  >
                    Edit map
                  </Button>
                )}
                <TrackingSettings {...{ tracking, isAdmin, settings, trackBusy, saveTracking }} />
              </div>
            </div>
          )}
          <div role="status">
            {canEdit && !editing && !editPrompt && planReady && planOk && unplaced.length > 0 && (
              <Callout className="fp-unplaced">
                {unplaced.length === 1
                  ? unplaced[0].name + " is not on the map yet."
                  : unplaced.length + " devices are not on the map yet."}{" "}
                <Button
                  variant="link"
                  onClick={() => (phone ? setEditPrompt(true) : setEditing(true))}
                >
                  Place on map
                </Button>
              </Callout>
            )}
            {editPrompt && !editing && (
              <Callout className="fp-edit-prompt">
                Editing works best on a larger screen.{" "}
                <Button
                  variant="link"
                  onClick={() => {
                    setEditPrompt(false);
                    setEditing(true);
                  }}
                >
                  Edit anyway
                </Button>{" "}
                <Button variant="ghost" size="sm" onClick={() => setEditPrompt(false)}>
                  Not now
                </Button>
              </Callout>
            )}
          </div>
          {focusId && (
            <div className="fp-focus-note">
              <span role="status">{focusText}</span>
              <Button
                variant="secondary"
                type="button"
                className="fp-focus-clear"
                onClick={clearFocus}
              >
                Clear
              </Button>
            </div>
          )}
          <div className="fp-stage">
            {zoomedRoom && (
              <Button variant="ghost" size="sm" className="fp-crumb" onClick={leaveRoom}>
                ← Whole home · {zoomedRoom.name}
              </Button>
            )}
            <PlanCanvas
              {...{
                svg,
                plan: view,
                img,
                adjust,
                cropping,
                draft,
                pz,
                px,
                P,
                scaleLen,
                unit,
                online,
                wifiAbsent,
                editing,
                tool,
                sel,
                select: setSel,
                hoverRoom,
                setHoverRoom,
                hover,
                setHover,
                focusId,
                dots,
                wiredDot,
                nameOf,
                renameRoom,
                ed,
                calibrated: cal.readyIds,
              }}
              coverage={
                coverageShown && coverage.state.phase === "ready"
                  ? {
                      view: coverage.state.data,
                      selected: coverageRoom?.id,
                      onPick: setCoverageRoom,
                      onZoom: zoomToRoom,
                    }
                  : null
              }
              guides={ed.guides}
              drawing={ed.draw}
              zoomRoom={zoomRoom}
              zoom={zoomToRoom}
              onRoomPick={sideTab === "walls" ? setWallRoom : undefined}
              firstFloor={firstFloor}
              joinTargetId={joinTargetId}
              onJoinPick={handleJoinPick}
              onOpenClient={(c) =>
                setDetailClient({ id: c.id, label: c.label || c.name || "Unknown device" })
              }
              wallsOn={wallsOn}
              reach={reachOn && reachData ? { view: reachData, animate: reachAnimate } : null}
              onToggleDoor={!editing && canEdit && reachOn ? toggleDoor : undefined}
              wallDraft={ed.wallDraft}
              readoutAt={reachOn ? readoutAt : undefined}
              foreignRouter={foreignRouter}
            />
            <ZoomControls pz={pz} onFit={zoomRoom ? leaveRoom : undefined} />
            {reachOn && !editing && reachData && (
              <ReachLegend
                view={reachData}
                onSetWalls={() => openWalls()}
                fitNote={fitText(reachData.fit)}
              />
            )}
          </div>
          {coverageShown && coverage.state.phase === "ready" && (
            <CoverageLegend view={coverage.state.data} />
          )}
          {reachOn && !editing && reach.state.phase === "loading" && (
            <div className="fp-reach-legend">
              <Loading label="Estimating Wi-Fi reach…" />
            </div>
          )}
          {reachOn && !editing && reach.state.phase === "error" && (
            <div className="fp-reach-legend">
              {reach.state.message}{" "}
              <Button variant="secondary" size="sm" onClick={() => reach.reload()}>
                Retry
              </Button>
            </div>
          )}
          {coverageShown && coverage.state.phase === "loading" && (
            <div className="fp-coverage-legend">
              <Loading label="Estimating coverage…" />
            </div>
          )}
          {coverageShown && coverage.state.phase === "error" && (
            <Callout tone="error">
              {coverage.state.message}
              <Button variant="secondary" size="sm" onClick={() => coverage.reload()}>
                Retry
              </Button>
            </Callout>
          )}
          {canEdit && !editing && logicalRooms.length > 0 && (
            <RoomsBar
              rooms={logicalRooms}
              ready={cal.readyIds}
              calibrate={setCalRoom}
              reset={resetCal}
            />
          )}
          {view.rooms.length === 0 &&
            !editing &&
            (canEdit ? (
              <EmptyState
                picture="map"
                title={
                  plan.rooms.length
                    ? "No rooms on this floor yet"
                    : coverageOn
                      ? "Draw your rooms first to see coverage"
                      : "Set up your map in 2 minutes"
                }
                action={
                  <div className="fp-empty-actions">
                    <Button variant="primary" onClick={() => setWizard(true)}>
                      Set up map
                    </Button>
                    <Button variant="secondary" onClick={() => addRoom()} icon={<Plus size={15} />}>
                      Add room
                    </Button>
                  </div>
                }
              />
            ) : (
              <div className="fp-empty">
                <div>No floor plan has been drawn yet.</div>
              </div>
            ))}
          <Disclosure title="How placement works">
            <p className="fp-note">
              A device is shown in the room it was calibrated for or pinned to, else in the room its
              name suggests (br1 goes to Bedroom 1, br2 to Bedroom 2), else in the room of the
              access point that hears it best (or, without usteer, the one it is connected to). A
              wired device is placed in the room of the device whose port it is plugged into.
              Fainter dots are less certain. This is not a measured position.
            </p>
          </Disclosure>
        </div>
        {editing ? (
          <Inspector
            {...{
              card,
              plan,
              floorRooms: view.rooms,
              floorWalls: view.walls ?? [],
              firstFloor,
              sel,
              tool,
              unit,
              nameOf,
              wifiAbsent,
              patchRoom,
              onSetWall: setWall,
              deleteRoom,
              joinTargetId,
              onJoinRooms: handleJoinRooms,
              onSplitRoom: handleSplitRoom,
              patchDoor,
              deleteDoor,
              patchWall,
              deleteWall,
              onSelectWall: (id: string) => setSel({ kind: "wall", id }),
              removeAp,
              onSetApRoom: setApRoom,
              onTemplate: () => setWizard(true),
            }}
            pic={{
              imgBusy,
              uploadImage,
              cropping,
              applyCrop,
              setDraft,
              canEdit,
              startCrop,
              change,
              adjust,
              setAdjust: toggleAdjust,
              removeImage,
            }}
          />
        ) : (
          <div className="fp-side-stack">
            <Segmented
              label="Side panel view"
              value={sideTab}
              onChange={setSideTab}
              options={[
                { value: "room", label: "Room" },
                { value: "walls", label: "Walls" },
              ]}
            />
            {sideTab === "walls" ? (
              <WallsTab
                rooms={view.rooms}
                floorName={activeFloorName}
                firstFloor={firstFloor}
                roomId={wallRoom}
                defaultWall={defaultWall}
                canEdit={canEdit}
                onPick={setWallRoom}
                patchRoom={patchRoom}
                onSetWall={setWall}
                onApplyAll={(scope, material) => void applyAllWalls(scope, material)}
                onDefaultWall={setDefaultWall}
                onAddRoom={() => addRoom()}
                expert={!simple}
                fit={reachData?.fit}
                overrides={plan.loss_overrides}
                onOverrides={setLossOverrides}
                floors={floors}
                onSlab={setSlab}
                placed={plan.placements.filter((a) => !wifiAbsent(a.device_id)).length}
                nameOf={nameOf}
                onRead={() => void reach.reload()}
              />
            ) : coverageShown && coverageRoom ? (
              <CoveragePanel
                room={coverageRoom}
                onClose={() => setCoverageRoom(null)}
                onCalibrate={() => calibrateFromCoverage(coverageRoom)}
                onZoom={() => {
                  const id = coverageRoom.id;
                  setCoverageRoom(null);
                  zoomToRoom(id);
                }}
              />
            ) : zoomedGroup ? (
              <RoomDetail
                room={zoomedGroup.primary}
                rooms={view.rooms}
                memberIds={zoomedGroup.parts.map((p) => p.id)}
                totalArea={zoomedGroup.area}
                firstFloor={firstFloor}
                unit={unit}
                aps={view.placements
                  .filter((a) => zoomedGroup.parts.some((p) => inRoom(p, a.x, a.y, EPS)))
                  .map((a) => ({
                    id: a.device_id,
                    name: nameOf(a.device_id),
                    wifiAbsent: wifiAbsent(a.device_id),
                  }))}
                devices={dots
                  .filter((d) => zoomedGroup.parts.some((p) => inRoom(p, d.x, d.y, EPS)))
                  .map((d) => ({
                    id: d.c.id,
                    name: d.c.label || d.c.name || "Unknown device",
                    connected: d.c.connected,
                  }))}
                presenceHint={plan?.room_hints?.find((h) =>
                  zoomedGroup.parts.some((p) => p.id === h.room_id),
                )}
                canEdit={canEdit}
                onCalibrate={() => setCalRoom(zoomedGroup.primary.id)}
                onEditWalls={() => openWalls(zoomedGroup.primary.id)}
              />
            ) : (
              <DevicesPanel
                {...{
                  clients: onMap,
                  events,
                  devices,
                  plan: view,
                  firstFloor,
                  tracking,
                  isAdmin,
                  canEdit,
                  nameOf,
                  namedRoom,
                  patchClient,
                  clearClients,
                }}
                phone={phone}
                calibrated={{ done: cal.readyCount, total: logicalRooms.length }}
                calibrateNext={cal.next ? () => setCalRoom(cal.next!.id) : undefined}
                reach={reachOn && reachData ? { view: reachData, unit } : null}
                onOpenClient={(c) =>
                  setDetailClient({ id: c.id, label: c.label || c.name || "Unknown device" })
                }
              />
            )}
          </div>
        )}
      </div>
      {presence}
      {wizard && (
        <SetupWizard
          devices={devices.filter((d) => !d.wifi_absent)}
          unit={unit}
          hasRooms={plan.rooms.length > 0}
          onApply={(p) => change({ ...plan, ...p, doors: undefined })}
          onPicture={() => {
            setWizard(false);
            setEditing(true);
            setSel(null);
          }}
          onEmpty={() => {
            setWizard(false);
            setEditing(true);
            pickTool("draw");
          }}
          onFineTune={() => {
            setWizard(false);
            setEditing(true);
          }}
          onClose={() => setWizard(false)}
        />
      )}
      {calRoom && view.rooms.find((r) => r.id === calRoom) && (
        <CalibrateDialog
          room={view.rooms.find((r) => r.id === calRoom)!}
          clients={clients}
          cal={cal}
          saving={dirty || status === "saving"}
          onChanged={() => void loadClients()}
          onReset={() => void resetCal(calRoom)}
          onClose={() => setCalRoom("")}
        />
      )}
      {detailClient && (
        <DeviceDetailDrawer
          clientId={detailClient.id}
          label={detailClient.label}
          simple={simple}
          initialTab="signal"
          onClose={() => setDetailClient(null)}
        />
      )}
      {dialog}
    </section>
  );
}
