import { useEffect, useState } from "react";
import { ShieldCheck, Zap } from "lucide-react";
import { apiJSON } from "../api";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import { toRole } from "../permissions";
import type { ApplyOffloadResponse, Device, DeviceOffloadState, NetworkState } from "../types";
import RouterRequiredCard from "./RouterRequiredCard";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  FineTune,
  StatusPill,
  Toggle,
  shortTime,
  Loading,
} from "./ui";
import {
  buildOffloadPreviewLines,
  initialOffloadDrafts,
  needsDisconnectAck,
  offloadStatusBadge,
  wifiControlMeta,
  wiredControlMeta,
} from "./fasterRoutingHelpers";

export default function FasterRoutingCard({
  device,
  role,
  simple = false,
  onAddRouter,
  onApplied,
  networkState: networkStateProp,
}: {
  device: Device;
  role: string;
  simple?: boolean;
  onAddRouter?: () => void;
  onApplied?: () => void;
  networkState?: NetworkState | null;
}) {
  const netCtx = useOptionalNetworkState();
  const netState = networkStateProp !== undefined ? networkStateProp : netCtx?.state;
  const apOnly = isApOnlyMode(netState);
  const [state, setState] = useState<DeviceOffloadState | null>(null);
  const [loading, setLoading] = useState(!apOnly);
  const [loadError, setLoadError] = useState("");
  const [draftWired, setDraftWired] = useState(false);
  const [draftWifi, setDraftWifi] = useState(false);
  const [ackDisconnect, setAckDisconnect] = useState(false);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{
    tone: "ok" | "warn" | "error";
    text: string;
  } | null>(null);

  async function load(signal?: AbortSignal) {
    if (apOnly) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setLoadError("");
    try {
      const data = await apiJSON<DeviceOffloadState>(
        `/api/devices/${encodeURIComponent(device.id)}/offload`,
        "GET",
        undefined,
        "Could not load faster routing status",
        signal ? { signal } : undefined,
      );
      setState(data);
      const drafts = initialOffloadDrafts(data);
      setDraftWired(drafts.wired);
      setDraftWifi(drafts.wifi);
      setAckDisconnect(false);
      setPreviewOpen(false);
    } catch (e) {
      if (!signal?.aborted) {
        setLoadError(e instanceof Error ? e.message : "Could not load faster routing status");
      }
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }

  useEffect(() => {
    if (apOnly) {
      setLoading(false);
      setState(null);
      return;
    }
    const controller = new AbortController();
    setResult(null);
    void load(controller.signal);
    return () => controller.abort();
  }, [device.id, apOnly]);

  if (apOnly) {
    return (
      <RouterRequiredCard
        action="apply_device_offload"
        role={toRole(role)}
        simple={simple}
        onAddRouter={onAddRouter}
        className="offload-card"
      />
    );
  }

  if (loading && !state) {
    return (
      <Card icon={<Zap size={18} />} title="Faster routing" tone="blue">
        <p className="offload-muted">
          <Loading label="Checking offload hardware support…" />
        </p>
      </Card>
    );
  }

  if (loadError && !state) {
    return (
      <Card icon={<Zap size={18} />} title="Faster routing" tone="blue">
        <Callout tone="error">{loadError}</Callout>
        <div className="offload-actions">
          <Button size="sm" variant="secondary" onClick={() => load()}>
            Retry
          </Button>
        </div>
      </Card>
    );
  }

  if (!state) return null;

  const canEdit = role === "admin";
  const badge = offloadStatusBadge(state);
  const wiredMeta = wiredControlMeta(state, canEdit);
  const wifiMeta = wifiControlMeta(state, canEdit);
  const base = initialOffloadDrafts(state);
  const hasChanges = draftWired !== base.wired || draftWifi !== base.wifi;
  const requireDisconnectAck = needsDisconnectAck(state, draftWifi);
  const previewLines = buildOffloadPreviewLines(state, draftWired, draftWifi);
  const chipLabel = state.offload.chip || "Unknown chip";
  const subtitle = `Board chip: ${chipLabel}`;
  const engines = state.offload.engines_present.join(", ") || "no hardware engine";

  async function applyChanges() {
    setBusy(true);
    setResult(null);
    try {
      const resp = await apiJSON<ApplyOffloadResponse>(
        `/api/devices/${encodeURIComponent(device.id)}/offload`,
        "POST",
        {
          wired: draftWired,
          wifi: draftWifi,
          acknowledge_disconnect: ackDisconnect,
        },
        "Could not apply faster routing",
      );
      setState(resp.state);
      const next = initialOffloadDrafts(resp.state);
      setDraftWired(next.wired);
      setDraftWifi(next.wifi);
      setAckDisconnect(false);
      setPreviewOpen(false);
      setResult({
        tone: resp.status === "applied" ? "ok" : resp.status === "rolled_back" ? "warn" : "error",
        text: resp.detail,
      });
      if (resp.status === "applied") {
        onApplied?.();
      }
    } catch (e) {
      setResult({
        tone: "error",
        text: e instanceof Error ? e.message : "Could not apply faster routing",
      });
    } finally {
      setBusy(false);
    }
  }

  function resetDrafts() {
    setDraftWired(base.wired);
    setDraftWifi(base.wifi);
    setAckDisconnect(false);
    setPreviewOpen(false);
    setResult(null);
  }

  return (
    <Card
      icon={<Zap size={18} />}
      title="Faster routing"
      subtitle={subtitle}
      action={<StatusPill tone={badge.tone}>{badge.label}</StatusPill>}
      tone="blue"
      className="offload-card"
    >
      <div className="offload-meta">
        {state.user_opt_in ? (
          <small>
            You set this {shortTime(state.user_opt_in.updated_at)}
            {state.user_opt_in.updated_by ? ` (${state.user_opt_in.updated_by})` : ""}
          </small>
        ) : state.offload.read_at ? (
          <small>Read from device {shortTime(state.offload.read_at)}</small>
        ) : (
          <small>Read from stored device state</small>
        )}
      </div>

      <Callout
        tone={
          state.offload.sqm_active || state.sqm_config_enabled
            ? "warn"
            : state.recommendation.unsupported_reason
              ? "warn"
              : "info"
        }
      >
        <p>{state.recommendation.reason}</p>
        {state.recommendation.unsupported_reason &&
          state.recommendation.unsupported_reason !== state.recommendation.reason && (
            <p>{state.recommendation.unsupported_reason}</p>
          )}
      </Callout>

      <div className="offload-toggles">
        <Toggle
          label="Wired routing"
          checked={draftWired}
          disabled={busy || wiredMeta.disabled}
          stateText={wiredMeta.reason}
          onChange={(next) => {
            setDraftWired(next);
            setPreviewOpen(false);
            setResult(null);
          }}
        />
        <Toggle
          label="Wi-Fi offload"
          checked={draftWifi}
          disabled={busy || wifiMeta.disabled}
          stateText={wifiMeta.reason}
          onChange={(next) => {
            setDraftWifi(next);
            if (!next) setAckDisconnect(false);
            setPreviewOpen(false);
            setResult(null);
          }}
        />
      </div>

      {state.recommendation.tradeoffs.length > 0 && (
        <Callout tone="info" title="Trade-offs">
          <ul>
            {state.recommendation.tradeoffs.map((t) => (
              <li key={t}>{t}</li>
            ))}
          </ul>
        </Callout>
      )}

      {hasChanges && requireDisconnectAck && (
        <Checkbox
          checked={ackDisconnect}
          disabled={busy}
          onChange={setAckDisconnect}
          label="I understand Wi-Fi offload may disconnect wireless clients briefly while re-attaching radios."
        />
      )}

      {hasChanges && !previewOpen && (
        <div className="offload-actions">
          <Button
            size="sm"
            variant="secondary"
            disabled={busy || (requireDisconnectAck && !ackDisconnect)}
            onClick={() => setPreviewOpen(true)}
          >
            Preview change
          </Button>
          <Button size="sm" variant="ghost" disabled={busy} onClick={resetDrafts}>
            Cancel
          </Button>
        </div>
      )}

      {hasChanges && previewOpen && (
        <div className="change-preview offload-preview">
          <div>
            <b>Faster routing preview</b>
            <div className="settings-batch-diff">
              {previewLines.map((line) => (
                <div key={line}>
                  <span className="config-value">{line}</span>
                </div>
              ))}
            </div>
            <small className="field-help">
              Applying arms a 60-second OpenWrt rollback and verifies over a fresh SSH connection.
            </small>
          </div>
          <div className="offload-actions">
            <Button
              variant="primary"
              size="sm"
              busy={busy}
              disabled={busy || (requireDisconnectAck && !ackDisconnect)}
              icon={<ShieldCheck size={15} />}
              onClick={() => applyChanges()}
            >
              {busy ? "Applying…" : "Apply with rollback"}
            </Button>
            <Button size="sm" variant="ghost" disabled={busy} onClick={resetDrafts}>
              Cancel
            </Button>
          </div>
        </div>
      )}

      {result && <Callout tone={result.tone}>{result.text}</Callout>}
      <FineTune items={["Offload engines"]}>
        <p className="muted">
          Chip: {chipLabel}. Engines: {engines}.
        </p>
      </FineTune>
    </Card>
  );
}
