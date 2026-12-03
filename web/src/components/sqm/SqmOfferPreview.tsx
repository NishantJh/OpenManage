import { useOptionalUIPrefs } from "../../useUIPrefs";
import { Button, Callout, Checkbox, Disclosure } from "../ui";
import type { SqmOfferState } from "../../types";
import {
  flowOffloadPlanItem,
  formatKbps,
  formatSpeedMbps,
  speedRatioLabel,
  uniqueMessages,
} from "./sqmHelpers";

export type SqmOfferPreviewProps = {
  routerName: string;
  state: SqmOfferState;
  offloadAck: boolean;
  disconnectAck: boolean;
  applyBusy: boolean;
  applyError?: string;
  initialDetailsOpen?: boolean;
  onOffloadAckChange: (checked: boolean) => void;
  onDisconnectAckChange: (checked: boolean) => void;
  onBack: () => void;
  onApply: () => void;
};

export default function SqmOfferPreview({
  routerName,
  state,
  offloadAck,
  disconnectAck,
  applyBusy,
  applyError = "",
  initialDetailsOpen = false,
  onOffloadAckChange,
  onDisconnectAckChange,
  onBack,
  onApply,
}: SqmOfferPreviewProps) {
  const { plan, speed, cpu } = state;
  const simple = Boolean(useOptionalUIPrefs()?.simple);
  const warnings = uniqueMessages(plan.warnings, state.warnings);
  const offloadItem = flowOffloadPlanItem(plan);
  const needsPkgs = plan.needs_packages ?? [];
  const missingInterface = !plan.interface;
  const canApply = Boolean(
    disconnectAck && offloadAck && !applyBusy && !missingInterface && speed && speed.down_mbps > 0,
  );

  return (
    <div className="sqm-step-body">
      <p>
        OpenManage measured your line and prepared a steady-speed setup for{" "}
        <strong>{routerName}</strong>.
      </p>

      {warnings.map((w) => (
        <Callout key={w} tone="warn">
          {w}
        </Callout>
      ))}

      <div className="sqm-plan-box">
        <b>Changes on {routerName}</b>
        <ul className="sqm-plan-list">
          <li>
            {simple
              ? needsPkgs.length > 0
                ? "A small speed-control add-on is installed first, automatically, if there is room."
                : "The speed-control add-on is already installed."
              : needsPkgs.length > 0
                ? `Packages needed before applying: ${needsPkgs.join(", ")} (installed from official router feeds).`
                : `Traffic-shaping packages (${state.packages.join(", ") || "sqm-scripts, kmod-sched-cake"}) are already installed.`}
          </li>
          <li>
            Sets a steady ceiling on {plan.interface || "your internet port"} so downloads leave
            room for video calls and games.
          </li>
        </ul>
      </div>

      <div className="sqm-plan-box">
        <Checkbox
          checked={offloadAck}
          disabled={applyBusy}
          onChange={onOffloadAckChange}
          label="Turn off flow offloading while smooth internet runs"
          help={
            offloadItem?.reason
              ? /trade-off/i.test(offloadItem.reason)
                ? `${offloadItem.reason} Peak wired routing speed can drop slightly on very fast lines.`
                : `${offloadItem.reason} Trade-off: peak wired routing speed can drop slightly on very fast lines.`
              : "Offloading bypasses traffic shaping. Trade-off: peak wired routing speed can drop slightly on very fast lines."
          }
        />
        {!offloadAck && (
          <p className="sqm-inline-warn" role="alert">
            Leave flow offloading ticked off so smooth internet can shape your connection.
          </p>
        )}
      </div>

      <Callout tone="warn" title="Brief pause while applying">
        Applying restarts traffic management: internet pauses a few seconds, Wi-Fi stays connected.
      </Callout>

      <Disclosure title="Details" open={initialDetailsOpen}>
        <dl className="sqm-details-grid">
          <div>
            <dt>Mode</dt>
            <dd>
              SQM · {plan.qdisc} ({plan.script})
            </dd>
          </div>
          <div>
            <dt>Target limits</dt>
            <dd>
              {formatKbps(plan.download_kbps)} down · {formatKbps(plan.upload_kbps)} up (
              {speedRatioLabel(speed)} of measured {formatSpeedMbps(speed?.down_mbps)} /{" "}
              {formatSpeedMbps(speed?.up_mbps)})
            </dd>
          </div>
          <div>
            <dt>Framing overhead</dt>
            <dd>
              {plan.link_layer}, {plan.overhead} bytes (1–3% speed cost)
            </dd>
          </div>
          <div>
            <dt>Router CPU</dt>
            <dd>
              {cpu.model || "Detected CPU"} ({cpu.cores || "?"} cores)
            </dd>
          </div>
        </dl>
        {plan.items.length > 0 && (
          <ul className="sqm-details-items">
            {plan.items.map((it) => (
              <li key={it.key}>
                <code>{it.key}</code> = <b>{it.after}</b>
                {it.before ? ` (was ${it.before})` : ""}
              </li>
            ))}
          </ul>
        )}
      </Disclosure>

      <div className="sqm-ack-row">
        <Checkbox
          checked={disconnectAck}
          disabled={applyBusy}
          onChange={onDisconnectAckChange}
          label="I understand the internet pauses briefly while these settings apply"
        />
      </div>

      {applyError && <Callout tone="error">{applyError}</Callout>}

      <div className="modal-actions">
        <Button disabled={applyBusy} onClick={onBack}>
          Back
        </Button>
        <Button variant="primary" busy={applyBusy} disabled={!canApply} onClick={onApply}>
          Apply smooth internet
        </Button>
      </div>
    </div>
  );
}
