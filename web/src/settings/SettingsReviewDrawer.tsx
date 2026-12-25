import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Eye, Info, RefreshCw, ShieldCheck, Undo2 } from "lucide-react";
import type {
  ConfigChangeBatchRecord,
  Device,
  DeviceSettings,
  PendingSectionOp,
  SettingField,
} from "../types";
import { DFS_CHECK_SECONDS, dfsApplyText, isDFSChannel } from "../dfsChannels";
import {
  Button,
  Callout,
  Checkbox,
  Drawer,
  SubSteps,
  TextInput,
  shortTime,
} from "../components/ui";
import {
  applyProgressSteps,
  changeValue,
  formatFieldValue,
  niceLabel,
  sectionTitle,
  changedOptions,
  rawFieldValue,
  reviewTitle,
  type ApplyPhase,
} from "./settingsHelpers";

// DfsApplyCountdown counts the radar check in plain seconds while a DFS batch applies. The
// server may need longer than the check; after 0 s the line says the radio stays off until the
// check finishes instead of claiming success.
function DfsApplyCountdown() {
  const [left, setLeft] = useState(DFS_CHECK_SECONDS);
  useEffect(() => {
    const id = window.setInterval(() => setLeft((s) => (s > 0 ? s - 1 : 0)), 1000);
    return () => window.clearInterval(id);
  }, []);
  return (
    <div role="status">
      <Callout tone="info" icon={<Info size={16} />}>
        {dfsApplyText(left)}
      </Callout>
    </div>
  );
}

export default function SettingsReviewDrawer({
  open,
  onClose,
  device,
  settings,
  changedFields,
  drafts,
  sectionOps = [],
  hasDisruptiveChange,
  reconnectNote = false,
  ackDisruption,
  onAckDisruptionChange,
  needsRouterMoveAck,
  ackRouterMove,
  onAckRouterMoveChange,
  hasAddressChange,
  addressChange,
  defaultRouteChange,
  managementChange,
  typedName,
  onTypedNameChange,
  busy,
  staleError,
  onReloadKeepingDrafts,
  errorMessage,
  noticeMessage,
  preview,
  applyPhase,
  applyResult,
  pendingDisruptiveUndoId,
  ackUndoDisruption,
  onAckUndoDisruptionChange,
  onConfirmDisruptiveUndo,
  onCancelDisruptiveUndo,
  onPreview,
  onApply,
  onUndo,
}: {
  open: boolean;
  onClose: () => void;
  device: Device | undefined;
  settings: DeviceSettings | null;
  changedFields: SettingField[];
  drafts: Record<string, string>;
  sectionOps?: PendingSectionOp[];
  hasDisruptiveChange: boolean;
  reconnectNote?: boolean;
  ackDisruption: boolean;
  onAckDisruptionChange: (v: boolean) => void;
  needsRouterMoveAck: boolean;
  ackRouterMove: boolean;
  onAckRouterMoveChange: (v: boolean) => void;
  hasAddressChange: boolean;
  addressChange: boolean;
  defaultRouteChange: boolean;
  managementChange: boolean;
  typedName: string;
  onTypedNameChange: (v: string) => void;
  busy: boolean;
  staleError: boolean;
  onReloadKeepingDrafts: () => void;
  errorMessage: string;
  noticeMessage: string;
  preview: ConfigChangeBatchRecord | null;
  applyPhase: ApplyPhase;
  applyResult: ConfigChangeBatchRecord | null;
  pendingDisruptiveUndoId: number | null;
  ackUndoDisruption: boolean;
  onAckUndoDisruptionChange: (v: boolean) => void;
  onConfirmDisruptiveUndo: () => void;
  onCancelDisruptiveUndo: () => void;
  onPreview: (e?: FormEvent) => void;
  onApply: () => void;
  onUndo: (id: number) => void;
}) {
  if (!open) return null;

  const totalCount = changedFields.length + sectionOps.length;
  // The stored preview knows what the server will ask for, including an undo preview whose
  // items are not in the local basket at all.
  const previewNeedsName = Boolean(
    preview?.changes.some(
      (c) => c.management || c.address_change || c.default_route || c.management_path,
    ),
  );
  const typedNameRequired = hasAddressChange || defaultRouteChange || previewNeedsName;
  // A DFS batch waits for the radar check; the apply card then shows its own countdown and a
  // longer rollback window (docs/settings-full.md 5.6).
  const hasDfsChange = Boolean(
    preview?.changes.some((c) => c.setting.endsWith(".channel") && isDFSChannel(c.new_value)),
  );
  const title = reviewTitle({ applyPhase, preview, totalCount });

  return (
    <Drawer title={title} onClose={onClose}>
      <div className="settings-batch-editor">
        {staleError && (
          <Callout tone="warn" title="Device settings changed">
            <p>
              Another read or edit updated this device while you were editing. Your draft values are
              kept safely in your basket.
            </p>
            <div className="tools">
              <Button
                variant="secondary"
                size="sm"
                icon={<RefreshCw size={14} />}
                disabled={busy}
                onClick={onReloadKeepingDrafts}
              >
                Reload latest settings (keep my edits)
              </Button>
            </div>
          </Callout>
        )}

        {errorMessage && !staleError && <Callout tone="error">{errorMessage}</Callout>}
        {noticeMessage && applyPhase !== "applied" && (
          <Callout tone="info">{noticeMessage}</Callout>
        )}

        {applyPhase !== "idle" && <SubSteps steps={applyProgressSteps(applyPhase)} />}
        {applyPhase === "applying" && hasDfsChange && <DfsApplyCountdown />}

        {applyPhase === "applied" && applyResult && (
          <Callout
            tone="ok"
            title="Settings were applied, verified over a fresh connection, and confirmed."
          >
            {applyResult.detail && <p>{applyResult.detail}</p>}
            {applyResult.can_undo && (
              <div className="tools">
                <Button
                  variant="secondary"
                  size="sm"
                  icon={<Undo2 size={14} />}
                  disabled={busy}
                  onClick={() => onUndo(applyResult.id)}
                >
                  Undo
                </Button>
              </div>
            )}
          </Callout>
        )}

        {applyPhase === "rolled_back" && applyResult && (
          <Callout tone="warn" title="Rolled back">
            <p>{applyResult.detail || "Previous configuration was restored automatically."}</p>
          </Callout>
        )}

        {applyPhase === "failed" && applyResult && (
          <Callout tone="error" title="Not applied">
            <p>{applyResult.detail || "Nothing on the device was changed."}</p>
          </Callout>
        )}

        {pendingDisruptiveUndoId !== null && (
          <Callout tone="warn" title="Confirm undo">
            <p>Undoing this change may make wireless clients reconnect.</p>
            <Checkbox
              checked={ackUndoDisruption}
              onChange={onAckUndoDisruptionChange}
              label="I understand undoing this can temporarily disconnect clients."
            />
            <div className="tools">
              <Button
                variant="secondary"
                size="sm"
                disabled={busy || !ackUndoDisruption}
                onClick={onConfirmDisruptiveUndo}
              >
                Continue undo preview
              </Button>
              <Button variant="ghost" size="sm" disabled={busy} onClick={onCancelDisruptiveUndo}>
                Cancel
              </Button>
            </div>
          </Callout>
        )}

        {preview && applyPhase === "idle" && (
          <div className="change-preview settings-batch-preview">
            <div>
              <b>
                {preview.undo_of ? "Undo preview" : "Settings preview"} · {preview.changes.length}{" "}
                change{preview.changes.length === 1 ? "" : "s"}
              </b>
              <div className="settings-batch-diff">
                {preview.changes.map((c, idx) => (
                  <div key={`${c.setting}-${c.section ?? idx}`}>
                    <b>{c.op ? sectionTitle(c) : niceLabel(c.label)}</b>
                    {c.op ? (
                      <span className="config-value">
                        {c.op === "reorder"
                          ? `${c.order?.length ?? 0} items`
                          : changedOptions(c).join("; ")}
                      </span>
                    ) : (
                      <>
                        <span className="config-value">
                          {changeValue(c, c.old_value || "(not set)")}
                        </span>{" "}
                        →{" "}
                        <span className="config-value">
                          {changeValue(c, c.new_value || "(empty)")}
                        </span>
                      </>
                    )}
                  </div>
                ))}
              </div>
              <small className="field-help">
                Expires {shortTime(preview.expires_at)}. Applying arms a{" "}
                {hasDfsChange ? "3-minute" : "60-second"} OpenWrt rollback and verifies over a fresh
                connection.
                {hasDfsChange && " The radio is checked for radar before the change is kept."}
              </small>
              {managementChange && (
                <Callout tone="info">
                  This moves the device. OpenManage reconnects at the new address before confirming;
                  if it cannot, the rollback timer restores the old address. This batch cannot be
                  undone from history.
                </Callout>
              )}
              {preview?.impact && preview.impact.length > 0 && (
                <Callout tone="info">
                  <b>
                    {preview.impact.every((line) => /reconnect/i.test(line))
                      ? "This change makes devices reconnect:"
                      : "This change touches how OpenManage reaches this device:"}
                  </b>
                  <ul>
                    {preview.impact.map((line) => (
                      <li key={line}>{line}</li>
                    ))}
                  </ul>
                  Applying arms a 60-second rollback.
                  {typedNameRequired
                    ? managementChange
                      ? " It cannot be undone from history. Type the device name to confirm."
                      : " Type the device name to confirm."
                    : ""}
                </Callout>
              )}
              {(defaultRouteChange || preview?.changes.some((c) => c.default_route)) && (
                <Callout tone="info">
                  This replaces the default route, which can cut internet access for every device.
                  Type the device name to confirm.
                </Callout>
              )}
              {(typedNameRequired || addressChange) && (
                <TextInput
                  label={`Type ${device?.name || "the device name"} to confirm the network change`}
                  ariaLabel="Type the device name"
                  autoComplete="off"
                  value={typedName}
                  onChange={onTypedNameChange}
                />
              )}
            </div>
            <Button
              busy={busy}
              variant="primary"
              type="button"
              icon={<ShieldCheck size={15} />}
              disabled={busy || (typedNameRequired && typedName !== (device?.name ?? ""))}
              onClick={onApply}
            >
              {busy ? "Applying…" : "Apply with rollback"}
            </Button>
          </div>
        )}

        {!preview && applyPhase === "idle" && totalCount > 0 && (
          <form className="settings-batch-editor" onSubmit={onPreview}>
            <div>
              <b>
                Review {totalCount} change{totalCount === 1 ? "" : "s"}
              </b>
              <p>
                Only the settings and sections you changed are sent. You will see a preview before
                anything happens.
              </p>
              <div className="settings-batch-diff">
                {changedFields.map((f) => {
                  const prev = settings ? (rawFieldValue(settings, f) ?? "") : "";
                  const next = drafts[f.key] ?? "";
                  return (
                    <div key={f.key}>
                      <b>{niceLabel(f.label)}</b>
                      <span className="config-value">{formatFieldValue(f, prev)}</span> →{" "}
                      <span className="config-value">{formatFieldValue(f, next)}</span>
                    </div>
                  );
                })}
                {sectionOps.map((op) => (
                  <div key={op.id}>
                    <b>{op.summary}</b>
                    <span className="config-value">{`${op.config}.${op.section_type}`}</span>
                  </div>
                ))}
              </div>
            </div>
            {reconnectNote && (
              <Callout tone="info">
                These changes make devices on this network reconnect. Tick the box below, then
                preview again.
              </Callout>
            )}
            {hasDisruptiveChange && (
              <Checkbox
                checked={ackDisruption}
                onChange={onAckDisruptionChange}
                label="I understand these changes can disconnect wireless clients or interrupt network access while the device applies them."
              />
            )}
            {needsRouterMoveAck && (
              <Checkbox
                checked={ackRouterMove}
                onChange={onAckRouterMoveChange}
                label="I understand this device is the router or hands out addresses: every device on the network loses internet until it reconnects."
              />
            )}
            {(hasAddressChange || defaultRouteChange) && (
              <TextInput
                label={`Type ${device?.name || "the device name"} to confirm the network change`}
                ariaLabel="Type the device name"
                autoComplete="off"
                value={typedName}
                onChange={onTypedNameChange}
              />
            )}
            <Button
              variant="secondary"
              type="submit"
              icon={<Eye size={15} />}
              disabled={
                busy ||
                totalCount === 0 ||
                (hasDisruptiveChange && !ackDisruption) ||
                (needsRouterMoveAck && !ackRouterMove) ||
                ((hasAddressChange || defaultRouteChange) && typedName !== (device?.name ?? ""))
              }
            >
              Preview {totalCount || ""} change
              {totalCount === 1 ? "" : "s"}
            </Button>
          </form>
        )}
      </div>
    </Drawer>
  );
}
