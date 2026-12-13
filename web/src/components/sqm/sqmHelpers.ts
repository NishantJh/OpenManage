import { apiJSON } from "../../api";
import { isApOnlyMode } from "../../networkMode";
import type { StatusTone } from "../ui";
import type {
  ConfigChangeBatchRecord,
  Device,
  DeviceSettingsSchema,
  NetworkState,
  Role,
  SqmApplyResponse,
  SqmGrade,
  SqmOfferState,
  SqmPlan,
  SqmPlanItem,
  SqmSpeedTest,
  SqmSpeedTestResponse,
} from "../../types";

export type SqmOfferCopy = {
  title: string;
  body: string;
  turnOnLabel: string;
  notNowLabel: string;
  whatDoesThisDoLabel: string;
};

// Design 7.1 copy verbatim for Simple offer card.
export const SQM_OFFER_COPY: SqmOfferCopy = {
  title: "Keep your internet smooth when it is busy.",
  body: "When someone downloads a lot, video calls and games can lag. This feature keeps lag low. It needs a quick speed test (about 30 seconds, nothing is installed on your phone or PC). It slows the top speed a little (about 10%) in return for steady speed.",
  turnOnLabel: "Turn on",
  notNowLabel: "Not now",
  whatDoesThisDoLabel: "What does this do?",
};

// Gate check matches cmd/openmanage/settings_schema.go (`p.Key != "sqm" || sqmUnlocked`).
export function isSqmGateOpen(schema: Partial<DeviceSettingsSchema> | null | undefined): boolean {
  return Boolean(schema?.pages?.some((p) => p.key === "sqm"));
}

export function hasWanUp(
  routerId: string,
  networkState?: NetworkState | null,
  sqmState?: SqmOfferState | null,
): boolean {
  if (sqmState && !sqmState.plan?.interface) return false;
  const usage = networkState?.usage;
  if (usage?.enabled && Array.isArray(usage.interfaces)) {
    const routerIfaces = usage.interfaces.filter((i) => i.device_id === routerId);
    if (routerIfaces.length > 0 && !routerIfaces.some((i) => i.kind === "wan")) return false;
  }
  return true;
}

export function eligibleSqmRouter(
  role: Role,
  devices: Device[],
  networkState?: NetworkState | null,
  targetDevice?: Device,
): Device | null {
  if (role !== "admin" || isApOnlyMode(networkState)) return null;
  const router = targetDevice
    ? targetDevice.role === "router"
      ? targetDevice
      : null
    : (devices.find((d) => d.role === "router" && d.has_key && d.status === "online") ??
      devices.find((d) => d.role === "router") ??
      null);
  if (!router || !router.has_key || router.status !== "online") return null;
  if (!hasWanUp(router.id, networkState)) return null;
  return router;
}

export function isSqmAlreadyOn(state: SqmOfferState | null | undefined): boolean {
  if (!state) return false;
  // A queue on the wrong interface is not working; offer the repair instead of hiding the card.
  if (sqmStaleInterface(state)) return false;
  // The stored queue rates are the live truth; the plan items are absent when no speed test
  // has run yet, so they alone would miss an already-on queue.
  if ((state.current_down_kbps ?? 0) > 0) return true;
  if (!state.plan?.items?.length) return false;
  // The queue section may be named (sqm.eth1) or anonymous (sqm.@queue[0]).
  return state.plan.items.some((it) => /^sqm\..+\.enabled$/.test(it.key) && it.before === "1");
}

// sqmStaleInterface returns the existing queue interface when it differs from the real WAN,
// so the offer is a repair, not a first turn-on. A section that does not exist yet has an
// empty before and is not stale.
export function sqmStaleInterface(
  state: SqmOfferState | null | undefined,
): { before: string; after: string } | null {
  const items = state?.plan?.items;
  if (!items?.length) return null;
  const iface = items.find((it) => /^sqm\..+\.interface$/.test(it.key));
  if (!iface || !iface.before || iface.before === iface.after) return null;
  return { before: iface.before, after: iface.after };
}

export function sqmOfferNeedsFix(state: SqmOfferState | null | undefined): boolean {
  return sqmStaleInterface(state) !== null;
}

export function shouldShowSqmOffer({
  role,
  gateOpen,
  router,
  networkState,
  state,
  dismissed = false,
  flowOpen = false,
  force = false,
}: {
  role: Role;
  gateOpen: boolean;
  router: Device | null;
  networkState?: NetworkState | null;
  state: SqmOfferState | null;
  dismissed?: boolean;
  flowOpen?: boolean;
  // The user asked for it on this page (Settings > Smart queue): "Not now" no longer hides it.
  force?: boolean;
}): boolean {
  if (role !== "admin" || !gateOpen || !router) return false;
  if (flowOpen) return true;
  if (!state || !state.enabled) return false;
  if (!force && (dismissed || state.not_now)) return false;
  if (!hasWanUp(router.id, networkState, state)) return false;
  // An already-on queue still shows the card, with a link to the tuner instead of "Turn on".
  return true;
}

// Mirrors cmd/openmanage/sqm.go `gradeSQM` cut-offs for loaded-latency increase (loaded_ms - idle_ms).
export function latencyGrade(idleMs: number, loadedMs: number): SqmGrade {
  if (loadedMs <= 0) {
    return { letter: "", increase_ms: 0, detail: "No loaded latency test was run." };
  }
  const inc = Math.max(0, Math.round(loadedMs - Math.max(0, idleMs)));
  if (inc <= 5)
    return { letter: "A", increase_ms: inc, detail: "Calls and games stay smooth under load." };
  if (inc <= 15) return { letter: "B", increase_ms: inc, detail: "Little lag under load." };
  if (inc <= 30) return { letter: "C", increase_ms: inc, detail: "Some lag under load." };
  if (inc <= 60) return { letter: "D", increase_ms: inc, detail: "Noticeable lag under load." };
  if (inc <= 100) return { letter: "E", increase_ms: inc, detail: "Heavy lag under load." };
  return { letter: "F", increase_ms: inc, detail: "The link is still congested under load." };
}

const GRADE_RANK: Record<string, number> = { A: 0, B: 1, C: 2, D: 3, E: 4, F: 5 };

export type SqmVerdict = "better" | "same" | "worse" | "unknown";

// Compares the before and after loaded-lag grades. "worse" needs a lower grade and at least
// 8 ms more lag, so run-to-run jitter at a grade edge is not called a regression.
export function sqmVerdict(before?: SqmSpeedTest | null, after?: SqmSpeedTest | null): SqmVerdict {
  if (!before || !after) return "unknown";
  const b = latencyGrade(before.idle_ms, before.loaded_ms);
  const a = latencyGrade(after.idle_ms, after.loaded_ms);
  if (!b.letter || !a.letter) return "unknown";
  const rb = GRADE_RANK[b.letter] ?? 0;
  const ra = GRADE_RANK[a.letter] ?? 0;
  if (ra > rb && a.increase_ms - b.increase_ms >= 8) return "worse";
  if (ra < rb) return "better";
  return "same";
}

// True when the quiet-versus-busy test already scored A: smooth internet has nothing to fix.
// A test taken while SQM was on read the capped rate, so it cannot say the line is already
// smooth.
export function isAlreadySmooth(speed?: SqmSpeedTest | null): boolean {
  if (!speed || speed.metered || speed.shaped) return false;
  return latencyGrade(speed.idle_ms, speed.loaded_ms).letter === "A";
}

export function gradeTone(letter: string): StatusTone {
  switch (letter) {
    case "A":
    case "B":
      return "ok";
    case "C":
    case "D":
      return "warn";
    case "E":
    case "F":
      return "bad";
    default:
      return "mute";
  }
}

export function flowOffloadPlanItem(plan: SqmPlan | null | undefined): SqmPlanItem | undefined {
  return plan?.items?.find((it) => it.key === "firewall.@defaults[0].flow_offloading");
}

export function speedRatioLabel(speed?: SqmSpeedTest | null): string {
  return speed?.varies ? "85%" : "90%";
}

export function formatKbps(kbps: number): string {
  if (kbps <= 0) return "—";
  return `${(kbps / 1000).toFixed(1)} Mbit/s (${kbps} kbps)`;
}

export function formatSpeedMbps(mbps: number | undefined): string {
  if (!mbps || mbps <= 0) return "—";
  return `${mbps.toFixed(1)} Mbit/s`;
}

export function uniqueMessages(...lists: (readonly string[] | undefined)[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const list of lists) {
    for (const msg of list ?? []) {
      const trimmed = msg.trim();
      if (!trimmed || seen.has(trimmed)) continue;
      seen.add(trimmed);
      out.push(trimmed);
    }
  }
  return out;
}

export async function fetchSqmGate(signal?: AbortSignal): Promise<boolean> {
  try {
    const schema = await apiJSON<DeviceSettingsSchema>(
      "/api/config-schema",
      "GET",
      undefined,
      "Could not check SQM availability",
      signal ? { signal } : undefined,
    );
    return isSqmGateOpen(schema);
  } catch {
    return false;
  }
}

export function fetchSqmState(deviceId: string, signal?: AbortSignal): Promise<SqmOfferState> {
  return apiJSON<SqmOfferState>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm`,
    "GET",
    undefined,
    "Could not load smooth internet status",
    signal ? { signal } : undefined,
  );
}

export function postSqmCheck(deviceId: string): Promise<SqmOfferState> {
  return apiJSON<SqmOfferState>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm/check`,
    "POST",
    {},
    "Could not check router queue status",
  );
}

export function postSqmNotNow(deviceId: string): Promise<{ not_now: boolean }> {
  return apiJSON<{ not_now: boolean }>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm/not-now`,
    "POST",
    {},
    "Could not save your choice",
  );
}

export function postSqmSpeedTest(
  deviceId: string,
  metered: boolean,
  signal?: AbortSignal,
): Promise<SqmSpeedTestResponse> {
  return apiJSON<SqmSpeedTestResponse>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm/speedtest`,
    "POST",
    { metered },
    "The speed test did not finish",
    signal ? { signal } : undefined,
  );
}

export function postSqmPreview(deviceId: string): Promise<SqmOfferState> {
  return apiJSON<SqmOfferState>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm/preview`,
    "POST",
    {},
    "Could not build the smooth internet plan",
  );
}

export function postSqmApply(
  deviceId: string,
  acknowledgeDisconnect: boolean,
  confirmLowRate = false,
): Promise<SqmApplyResponse> {
  if (!acknowledgeDisconnect) {
    return Promise.reject(
      new Error("Tick the confirmation before applying smooth internet settings."),
    );
  }
  const body = confirmLowRate
    ? { acknowledge_disconnect: true, confirm_low_rate: true }
    : { acknowledge_disconnect: true };
  return apiJSON<SqmApplyResponse>(
    `/api/devices/${encodeURIComponent(deviceId)}/sqm/apply`,
    "POST",
    body,
    "Could not turn on smooth internet",
  );
}

export async function runSpeedTestAndPreview(
  deviceId: string,
  metered: boolean,
  signal?: AbortSignal,
): Promise<{ speed: SqmSpeedTest; preview: SqmOfferState }> {
  const testRes = await postSqmSpeedTest(deviceId, metered, signal);
  const preview = await postSqmPreview(deviceId);
  return { speed: testRes.speed, preview };
}

export async function completeApplyAndCheck({
  deviceId,
  acknowledgeDisconnect,
  metered,
}: {
  deviceId: string;
  acknowledgeDisconnect: boolean;
  metered: boolean;
}): Promise<{ apply: SqmApplyResponse; afterSpeed: SqmSpeedTest | null; afterError?: string }> {
  const apply = await postSqmApply(deviceId, acknowledgeDisconnect);
  if (metered || apply.status !== "applied") {
    return { apply, afterSpeed: null };
  }
  try {
    const afterRes = await postSqmSpeedTest(deviceId, false);
    return { apply, afterSpeed: afterRes.speed };
  } catch (e) {
    return {
      apply,
      afterSpeed: null,
      afterError: e instanceof Error ? e.message : "Could not run the after check",
    };
  }
}

// Turns smooth internet off again by undoing the apply batch: preview the undo, apply it,
// and wait for the result. Rejects with a plain message when the router kept its settings.
export async function undoSqmApply(deviceId: string, changeId: number): Promise<void> {
  const base = `/api/devices/${encodeURIComponent(deviceId)}/config-change-batches/`;
  const preview = await apiJSON<ConfigChangeBatchRecord>(
    `${base}${changeId}/undo`,
    "POST",
    { acknowledge_disruption: true },
    "Could not prepare turning smooth internet off",
  );
  let res = await apiJSON<ConfigChangeBatchRecord>(
    `${base}${preview.id}/apply`,
    "POST",
    undefined,
    "Could not turn smooth internet off",
  );
  for (let i = 0; res.status === "applying" && i < 60; i++) {
    await new Promise((r) => setTimeout(r, 3000));
    const list = await apiJSON<ConfigChangeBatchRecord[]>(
      base.slice(0, -1),
      "GET",
      undefined,
      "Could not read the result",
    );
    res = list.find((b) => b.id === preview.id) ?? res;
  }
  if (res.status !== "applied") {
    throw new Error(
      res.status === "applying"
        ? "Still turning off. Check Settings > Smart queue in a minute."
        : `Smooth internet was not turned off: ${res.detail || res.status}`,
    );
  }
}
