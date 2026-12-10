import { useState } from "react";
import { apiFetch } from "./api";
import type { DhcpReservationRecord } from "./types";

// One DHCP reservation apply protocol for every caller (structure review FS3): preview, the
// server may answer 409 ack-required (client impact, duplicate name), typed ack, apply.
// The response handling is a pure step classifier plus a pure state transition, so the whole
// state machine is unit-tested without a render environment; the hook only wires them to
// React state and apiFetch.

export type ReservationStep =
  | { kind: "previewed"; record: DhcpReservationRecord }
  | { kind: "impact_ack"; impact: string[] }
  | { kind: "duplicate_ack"; message: string }
  | { kind: "failed"; message: string }
  | { kind: "applied"; record: DhcpReservationRecord };

type ReservationBody = {
  code?: string;
  error?: string;
  client_impact?: string[];
} & Partial<DhcpReservationRecord>;

// Classify one preview response. duplicateName=false keeps the pre-hook behaviour of callers
// without the duplicate-name branch: that 409 falls through to the plain error path.
export function previewStep(
  ok: boolean,
  status: number,
  data: ReservationBody,
  fallback: string,
  duplicateName: boolean,
): ReservationStep {
  if (status === 409 && data.code === "client_impact_ack_required")
    return { kind: "impact_ack", impact: data.client_impact ?? [] };
  if (duplicateName && status === 409 && data.code === "duplicate_name_ack_required")
    return { kind: "duplicate_ack", message: String(data.error ?? "") };
  if (!ok) return { kind: "failed", message: data.error || fallback };
  return { kind: "previewed", record: data as DhcpReservationRecord };
}

export function applyStep(
  ok: boolean,
  data: ReservationBody,
  fallback: string,
): { kind: "failed"; message: string } | { kind: "applied"; record: DhcpReservationRecord } {
  if (!ok) return { kind: "failed", message: data.error || fallback };
  return { kind: "applied", record: data as DhcpReservationRecord };
}

export type ReservationChangeState = {
  record: DhcpReservationRecord | null;
  result: DhcpReservationRecord | null;
  impact: string[];
  ack: boolean;
  dupName: string;
  dupAck: boolean;
  busy: boolean;
  error: string;
};

export const emptyReservationState: ReservationChangeState = {
  record: null,
  result: null,
  impact: [],
  ack: false,
  dupName: "",
  dupAck: false,
  busy: false,
  error: "",
};

// Pure transition: one step of the protocol moves the shared state exactly one way.
export function nextReservationState(
  s: ReservationChangeState,
  step: ReservationStep,
): ReservationChangeState {
  switch (step.kind) {
    case "previewed":
      return { ...s, record: step.record, impact: step.record.client_impact ?? [] };
    case "impact_ack":
      return { ...s, impact: step.impact, ack: false };
    case "duplicate_ack":
      return { ...s, dupName: step.message, dupAck: false };
    case "failed":
      return { ...s, error: step.message };
    case "applied":
      return { ...s, result: step.record, record: null };
  }
}

// The shared preview/apply state for IpamReservations, IpamReservationHistory, IpamPoolSuggest
// and DhcpCheck. preview() takes the URL and body so each caller keeps its own request shape
// and fallback wording; apply() always posts the record the preview returned.
export function useReservationChange({
  previewFallback = "Could not preview the change",
  applyFallback = "Could not apply the change",
  duplicateName = false,
  onApplied,
}: {
  previewFallback?: string;
  applyFallback?: string;
  duplicateName?: boolean;
  onApplied?: () => void;
} = {}) {
  const [state, setState] = useState<ReservationChangeState>(emptyReservationState);
  const set = (patch: Partial<ReservationChangeState>) =>
    setState((prev) => ({ ...prev, ...patch }));

  async function preview(url: string, body: Record<string, unknown>) {
    setState((prev) => ({ ...prev, busy: true, error: "", record: null, dupName: "" }));
    try {
      const r = await apiFetch(url, "POST", body);
      const data = (await r.json().catch(() => ({}))) as ReservationBody;
      setState((prev) =>
        nextReservationState(
          prev,
          previewStep(r.ok, r.status, data, previewFallback, duplicateName),
        ),
      );
    } catch (e) {
      set({ error: e instanceof Error ? e.message : previewFallback });
    } finally {
      setState((prev) => ({ ...prev, busy: false }));
    }
  }

  async function apply() {
    if (!state.record) return;
    set({ busy: true, error: "" });
    try {
      const r = await apiFetch(
        `/api/dhcp-reservation-changes/${state.record.id}/apply`,
        "POST",
        {},
      );
      const data = (await r.json().catch(() => ({}))) as ReservationBody;
      const step = applyStep(r.ok, data, applyFallback);
      if (step.kind === "applied") {
        set({ result: step.record, record: null });
        onApplied?.();
      } else {
        set({ error: step.message });
      }
    } catch (e) {
      set({ error: e instanceof Error ? e.message : applyFallback });
    } finally {
      setState((prev) => ({ ...prev, busy: false }));
    }
  }

  return { ...state, set, preview, apply, reset: () => setState(emptyReservationState) };
}
