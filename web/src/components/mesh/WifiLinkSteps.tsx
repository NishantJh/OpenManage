import { LongJobProgress } from "../LongJob";
import { useId, useState } from "react";
import type { RefObject } from "react";
import {
  Device,
  MeshApplyNodeResult,
  MeshNodeView,
  MeshPreview,
  MeshView,
  WifiClient,
} from "../../types";
import {
  Button,
  Callout,
  Checkbox,
  Disclosure,
  Select,
  SignalBars,
  StatusPill,
  TextInput,
} from "../ui";
import MeshWpadCard from "./MeshWpadCard";
import AutoWpadSwap from "./AutoWpadSwap";
import { runWifiSwapJob } from "./wifiSwapJob";
import { MESH_CHANNEL_OPTIONS, validMeshID } from "./meshHelpers";
import {
  affectedClientDisruption,
  formatCountdown,
  type LinkSignalVerdict,
} from "./wifiLinkHelpers";

export type Step3Phase =
  | { phase: "applying" }
  | { phase: "countdown"; secondsLeft: number; totalSeconds: number }
  | { phase: "checking" }
  | { phase: "verified" }
  | { phase: "restored"; reason: string; nodeResults?: MeshApplyNodeResult[] };

export function WifiLinkStep1({
  headingRef,
  device,
  view,
  parents,
  parentId,
  onSelectParent,
  band,
  onSelectBand,
  verdict,
  checking,
  checkedOnce,
  checkError,
  previewBusy,
  onRunPrecheck,
  onPreview,
  onClose,
}: {
  headingRef: RefObject<HTMLHeadingElement | null>;
  device: Device;
  view: MeshView | null;
  parents: MeshNodeView[];
  parentId: string;
  onSelectParent: (id: string) => void;
  band: "5g" | "2g";
  onSelectBand: (b: "5g" | "2g") => void;
  verdict: LinkSignalVerdict;
  checking: boolean;
  checkedOnce: boolean;
  checkError: string;
  previewBusy: boolean;
  onRunPrecheck: () => void;
  onPreview: () => void;
  onClose: () => void;
}) {
  const [swapError, setSwapError] = useState("");
  const isSignalBlocker = (b: string) => /too weak/i.test(b) || /-75\s*dBm/i.test(b);
  const isFallbackWarning = (w: string) => /2\.4\s*GHz/i.test(w) || /-65\s*dBm/i.test(w);
  const wpadReady = view?.wpad.ready ?? false;
  const wpadUnknown = Boolean(view && view.wpad.nodes.some((n) => n.state === "unknown"));
  const nonSignalBlockers = (view?.blockers ?? []).filter(
    (b) => !isSignalBlocker(b) && (wpadReady || b !== view?.wpad.message),
  );
  const extraWarnings = (view?.warnings ?? []).filter((w) => !isFallbackWarning(w));
  const canContinue =
    Boolean(view) &&
    parents.length > 0 &&
    Boolean(parentId) &&
    wpadReady &&
    !verdict.refused &&
    nonSignalBlockers.length === 0;

  return (
    <div className="ui-stack">
      <h3 ref={headingRef} tabIndex={-1} className="wifi-link-step-title">
        Check the Wi-Fi signal
      </h3>
      <Callout tone="info" title="Use a cable if you can">
        A wired cable is always faster and steadier. Only use a Wi-Fi link if no cable reaches{" "}
        {device.name}. Plug a temporary cable in before continuing so any failed change rolls back
        safely.
      </Callout>

      {parents.length === 0 ? (
        <Callout tone="warn" title="Another access point is needed">
          Add and connect at least one other access point on your network first so {device.name} has
          a parent to link with.
        </Callout>
      ) : (
        <>
          {parents.length > 1 && (
            <Select
              label="Parent access point"
              help="Pick the cabled access point this one will connect through."
              value={parentId}
              onChange={onSelectParent}
              disabled={checking || previewBusy}
              options={parents.map((p) => ({ value: p.device_id, label: p.name }))}
            />
          )}

          <div className="wifi-link-parents">
            {parents.map((p) => (
              <div
                key={p.device_id}
                className={"wifi-link-parent" + (p.device_id === parentId ? " is-selected" : "")}
              >
                <div>
                  <b>{p.name}</b>
                  <small className="muted">
                    {p.radio_5g ? "5 GHz ready" : "No 5 GHz radio"} ·{" "}
                    {p.radio_2g ? "2.4 GHz fallback ready" : "No 2.4 GHz radio"}
                  </small>
                </div>
                <span className="wifi-link-signal">
                  <SignalBars dbm={p.signal_dbm ?? null} />
                  <span className="num">
                    {p.signal_dbm !== undefined ? `${p.signal_dbm} dBm` : "Not scanned"}
                  </span>
                </span>
              </div>
            ))}
          </div>
        </>
      )}

      {checkError && <Callout tone="error">{checkError}</Callout>}

      {verdict.status === "too_weak" && (
        <Callout tone="error" title="Too far, move it or add a cable">
          {verdict.detail}
        </Callout>
      )}

      {verdict.status === "fallback_2g" && (
        <Callout tone="warn" title="Link on 2.4 GHz (slower)">
          {verdict.detail} Speed behind {device.name} will be lower and shared with 2.4 GHz clients.
          Moving it closer or adding a cable works better.
        </Callout>
      )}

      {verdict.status === "ok_5g" && (
        <Callout tone="ok" title={verdict.headline}>
          {verdict.detail}
        </Callout>
      )}

      {view && parents.length > 0 && !wpadReady && view.wpad.auto_swap && (
        <AutoWpadSwap wpad={view.wpad} onChanged={onRunPrecheck} />
      )}
      {view && parents.length > 0 && !wpadReady && !view.wpad.auto_swap && (
        <Callout
          tone="warn"
          title={
            wpadUnknown ? "Refresh devices to check Wi-Fi software" : "Wi-Fi software update needed"
          }
        >
          {wpadUnknown
            ? "Refresh each access point first so OpenManage can confirm both run matching Wi-Fi mesh software. Open Details below to check each device."
            : "Both access points need matching Wi-Fi link software before they can connect. OpenManage selects the right package automatically. Open Details below to see each access point."}
        </Callout>
      )}

      {nonSignalBlockers.map((b) => (
        <Callout key={b} tone="warn">
          {b}
        </Callout>
      ))}
      {extraWarnings.map((w) => (
        <Callout key={w} tone="warn">
          {w}
        </Callout>
      ))}

      {verdict.status === "fallback_2g" && (
        <Select
          label="Link radio"
          help="5 GHz is preferred when strong; 2.4 GHz reaches farther at lower speed."
          value={band}
          onChange={(v) => onSelectBand(v === "2g" ? "2g" : "5g")}
          disabled={checking || previewBusy}
          options={[
            { value: "2g", label: "Link on 2.4 GHz (slower)" },
            { value: "5g", label: "5 GHz" },
          ]}
        />
      )}

      {view && (
        <Disclosure title="Details">
          <div className="ui-stack">
            <p className="muted">
              Uses an encrypted 802.11s SAE mesh point on one shared radio channel with bridge STP
              loop protection. Client Wi-Fi keeps running on both 2.4 GHz and 5 GHz.
            </p>
            {view.wpad.nodes.length > 0 && (
              <MeshWpadCard
                view={view.wpad}
                onUpgrade={async (id, target) => {
                  setSwapError("");
                  const problem = await runWifiSwapJob(id, target).catch((e) =>
                    e instanceof Error ? e.message : "Could not update the Wi-Fi software",
                  );
                  if (problem) setSwapError(problem);
                  else onRunPrecheck();
                }}
              />
            )}
            {swapError && <Callout tone="error">{swapError}</Callout>}
          </div>
        </Disclosure>
      )}

      <div className="modal-actions">
        <Button onClick={onClose}>Cancel</Button>
        {parents.length > 0 && (
          <Button busy={checking} disabled={checking || previewBusy} onClick={onRunPrecheck}>
            {checking ? "Checking signal…" : checkedOnce ? "Check signal again" : "Check signal"}
          </Button>
        )}
        <Button
          variant="primary"
          busy={previewBusy}
          disabled={!canContinue || checking || previewBusy}
          onClick={onPreview}
        >
          Review plan
        </Button>
      </div>
    </div>
  );
}

export function WifiLinkStep2({
  headingRef,
  device,
  parentId,
  parentName,
  preview,
  band,
  channel,
  onChangeChannel,
  meshId,
  onChangeMeshId,
  cableConnected,
  onCableChange,
  ackDisconnect,
  onAckDisconnectChange,
  clients,
  error,
  busy,
  onBack,
  onApply,
}: {
  headingRef: RefObject<HTMLHeadingElement | null>;
  device: Device;
  parentId: string;
  parentName: string;
  preview: MeshPreview;
  band: "5g" | "2g";
  channel: string;
  onChangeChannel: (ch: string) => void;
  meshId: string;
  onChangeMeshId: (id: string) => void;
  cableConnected: boolean;
  onCableChange: (v: boolean) => void;
  ackDisconnect: boolean;
  onAckDisconnectChange: (v: boolean) => void;
  clients: WifiClient[];
  error: string;
  busy: boolean;
  onBack: () => void;
  onApply: () => void;
}) {
  const [idTouched, setIdTouched] = useState(false);
  const meshIdErrorId = useId();
  const meshIdValid = validMeshID(meshId);
  const showMeshIdError = idTouched && !meshIdValid;

  const selectedIds = parentId && parentId !== device.id ? [parentId, device.id] : [device.id];
  const disrupted = affectedClientDisruption(preview.nodes, selectedIds, band, channel, clients);
  const canApply =
    preview.blockers.length === 0 && meshIdValid && cableConnected && ackDisconnect && !busy;

  return (
    <div className="ui-stack">
      <h3 ref={headingRef} tabIndex={-1} className="wifi-link-step-title">
        Review the link plan
      </h3>

      {preview.blockers.map((b) => (
        <Callout key={b} tone="error">
          {b}
        </Callout>
      ))}
      {preview.warnings.map((w) => (
        <Callout key={w} tone="warn">
          {w}
        </Callout>
      ))}

      <dl className="ui-dl">
        <div>
          <dt>Parent access point</dt>
          <dd>{parentName}</dd>
        </div>
        <div>
          <dt>Shared channel</dt>
          <dd>
            Channel {channel} ({band === "2g" ? "2.4 GHz, slower" : "5 GHz"})
          </dd>
        </div>
        <div>
          <dt>Link key</dt>
          <dd>Generated and sealed on OpenManage. Never shown.</dd>
        </div>
      </dl>

      <Callout tone="info" title="Shared channel notice">
        Both access points will share channel {channel}. This undoes the automatic channel spread so
        they can talk directly over Wi-Fi.
      </Callout>

      <div className="ui-controls-row">
        <Select
          label="Shared channel"
          help="Non-DFS channels only so radios return right away."
          value={channel}
          onChange={onChangeChannel}
          disabled={busy}
          options={MESH_CHANNEL_OPTIONS[band]}
        />
        <TextInput
          label="Link name"
          help={
            showMeshIdError ? (
              <span id={meshIdErrorId} className="ui-check-reason">
                Link name must be 3 to 32 letters, numbers, hyphens, or underscores.
              </span>
            ) : (
              "3 to 32 letters, numbers, hyphens, or underscores (never broadcast as a Wi-Fi network)."
            )
          }
          value={meshId}
          onChange={onChangeMeshId}
          onBlur={() => setIdTouched(true)}
          disabled={busy}
          invalid={showMeshIdError}
          ariaDescribedBy={showMeshIdError ? meshIdErrorId : undefined}
          placeholder="om-mesh"
        />
      </div>

      <Disclosure title="Details">
        <div className="ui-stack">
          <p className="muted">
            Turns on bridge spanning-tree loop protection (STP) on both {device.name} and{" "}
            {parentName} so plugging an Ethernet cable back in later cannot create a network loop.
          </p>
          <p className="muted">
            Protocol: 802.11s with WPA3-SAE encryption (mesh_fwding=1), {preview.rollback_seconds} s
            safety rollback window.
          </p>
          {preview.notes.map((n) => (
            <p key={n} className="muted">
              {n}
            </p>
          ))}
        </div>
      </Disclosure>

      <Checkbox
        checked={cableConnected}
        onChange={onCableChange}
        disabled={busy}
        label="Both access points are plugged in by Ethernet cable right now"
        help="Keep the cable connected until OpenManage tells you to unplug it."
      />
      <Checkbox
        checked={ackDisconnect}
        onChange={onAckDisconnectChange}
        disabled={busy}
        label={
          disrupted.length > 0
            ? `I understand changing the shared channel briefly disconnects clients on ${disrupted.map((d) => `${d.deviceName} (${d.clientCount})`).join(", ")}`
            : "I understand changing the shared channel and adding the Wi-Fi link briefly reconnects clients"
        }
      />

      {error && <Callout tone="error">{error}</Callout>}

      <div className="modal-actions">
        <Button onClick={onBack} disabled={busy}>
          Back
        </Button>
        <Button variant="primary" busy={busy} disabled={!canApply} onClick={onApply}>
          {busy ? "Applying…" : "Apply link"}
        </Button>
      </div>
    </div>
  );
}

export function WifiLinkStep3({
  headingRef,
  device,
  state,
  onCheckNow,
  onKeep,
  onBack,
  onClose,
}: {
  headingRef: RefObject<HTMLHeadingElement | null>;
  device: Device;
  state: Step3Phase;
  onCheckNow: () => void;
  onKeep: () => void;
  onBack: () => void;
  onClose: () => void;
}) {
  return (
    <div className="ui-stack">
      <h3 ref={headingRef} tabIndex={-1} className="wifi-link-step-title">
        {state.phase === "countdown"
          ? "Unplug the cable now"
          : state.phase === "checking"
            ? "Checking the new link"
            : state.phase === "verified"
              ? "Wi-Fi link is up"
              : state.phase === "restored"
                ? "Wired setup restored"
                : "Applying Wi-Fi link"}
      </h3>
      {(state.phase === "applying" || state.phase === "restored") && (
        <LongJobProgress kind="mesh_apply" active={state.phase === "applying"} />
      )}

      {state.phase === "applying" && (
        <Callout tone="info" title="Setting up the link">
          Keep the Ethernet cable plugged in while OpenManage configures both access points and
          checks wireless frames with a 5-minute safety rollback.
        </Callout>
      )}

      {state.phase === "countdown" && (
        <>
          <Callout tone="info" title="Unplug the cable now">
            Unplug the Ethernet cable from {device.name}. OpenManage checks the new link when the
            5-minute safety window finishes, or as soon as you press Check now.
          </Callout>
          <div className="wifi-link-timer">
            <div className="wifi-link-timer-row">
              <span>Safety rollback window</span>
              <time className="wifi-link-countdown num">{formatCountdown(state.secondsLeft)}</time>
            </div>
            <progress
              className="wifi-link-progress"
              max={state.totalSeconds}
              value={state.secondsLeft}
              aria-label="Safety rollback countdown"
            />
            <small className="muted">
              {state.totalSeconds} s total before automatic wired rollback.
            </small>
          </div>
          <div className="modal-actions">
            <Button onClick={onClose}>Close</Button>
            <Button variant="primary" onClick={onCheckNow}>
              Check now
            </Button>
          </div>
        </>
      )}

      {state.phase === "checking" && (
        <Callout tone="info" title="Checking the new link">
          Checking that {device.name} answers over the Wi-Fi link without its cable.
        </Callout>
      )}

      {state.phase === "verified" && (
        <>
          <Callout tone="ok" title="Reachable and stable">
            {device.name} is reachable over the new Wi-Fi link and steady.
          </Callout>
          <div className="modal-actions">
            <Button variant="primary" onClick={onKeep}>
              Keep
            </Button>
          </div>
        </>
      )}

      {state.phase === "restored" && (
        <>
          <Callout tone="error" title="Wired setup restored">
            {state.reason} The wired setup is restored — plug the cable back in and nothing is lost.
          </Callout>
          {state.nodeResults && state.nodeResults.length > 0 && (
            <Disclosure title="Details">
              <div className="ui-stack">
                {state.nodeResults.map((n) => (
                  <div key={n.device_id} className="ui-row-between">
                    <span>
                      <b>{n.name}</b>: {n.detail}
                    </span>
                    <StatusPill tone={n.status === "applied" ? "ok" : "bad"}>{n.status}</StatusPill>
                  </div>
                ))}
              </div>
            </Disclosure>
          )}
          <div className="modal-actions">
            <Button onClick={onBack}>Back to plan</Button>
            <Button variant="primary" onClick={onClose}>
              Close
            </Button>
          </div>
        </>
      )}
    </div>
  );
}
