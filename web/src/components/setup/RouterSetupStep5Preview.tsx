import { useState } from "react";
import type { Device, RouterSetupProbe } from "../../types";
import { Button, Callout, Checkbox, Disclosure, Field, StatusPill, TextInput } from "../ui";
import { groupItems } from "../SetupPreview";
import type { SetupPlanView } from "../SetupPreview";
import { plainPlanValue } from "../setupPlainValue";
import { canApplyRouterSetup, summarizePlanGroup } from "./routerSetupHelpers";

export default function RouterSetupStep5Preview({
  device,
  simple,
  probe,
  view,
  off,
  onToggleItem,
  ackDisruption,
  onAckDisruptionChange,
  confirmName,
  onConfirmNameChange,
  backupBusy,
  onBackupNow,
  applyBusy,
  applyError,
  onBack,
  onApply,
}: {
  device: Device;
  simple: boolean;
  probe: RouterSetupProbe | null;
  view: SetupPlanView | null;
  off: Record<string, boolean>;
  onToggleItem: (key: string, include: boolean) => void;
  ackDisruption: boolean;
  onAckDisruptionChange: (checked: boolean) => void;
  confirmName: string;
  onConfirmNameChange: (value: string) => void;
  backupBusy: boolean;
  onBackupNow: () => Promise<void>;
  applyBusy: boolean;
  applyError: string;
  onBack: () => void;
  onApply: () => void;
}) {
  const [moreOpen, setMoreOpen] = useState(!simple);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [touchedConfirm, setTouchedConfirm] = useState(false);

  const plan = view?.plan ?? null;
  const groups = plan ? groupItems(plan.items) : [];
  const gate = canApplyRouterSetup({
    plan,
    probe,
    off,
    ackDisruption,
    confirmName,
    deviceName: device.name,
  });
  const isReplace = plan?.mode === "adopt" || probe?.mode === "adopt";
  const missingReplaceBackup = Boolean(isReplace && !probe?.backup_verified);
  const nameMismatch = touchedConfirm && confirmName !== device.name;

  return (
    <div className="router-setup-step">
      {plan && (
        <div className="router-setup-mode-row">
          <StatusPill tone={isReplace ? "warn" : "info"}>
            {isReplace ? "Replacing existing router" : "Fresh router setup"}
          </StatusPill>
          <span className="muted">
            {gate.activeCount} of {plan.items.length} changes selected
          </span>
        </div>
      )}

      {missingReplaceBackup && (
        <Callout tone="error" title="Verified backup required before replace">
          <p>
            Replacing a router that is already in use is refused without a verified backup and typed
            name confirmation.
          </p>
          <div className="ui-inline-actions">
            <Button
              size="sm"
              variant="secondary"
              busy={backupBusy}
              onClick={() => void onBackupNow()}
            >
              Back up now
            </Button>
          </div>
        </Callout>
      )}

      {plan?.blocked.map((b) => (
        <Callout key={b} tone="error">
          {b}
        </Callout>
      ))}

      {plan && plan.needs.length > 0 && (
        <Callout tone="warn" title="Still needed before apply">
          {plan.needs.join(", ")}
        </Callout>
      )}

      {groups.map(([group, items]) => {
        const activeInGroup = items.filter((it) => !off[it.key]);
        return (
          <section key={group} className="router-setup-box">
            <h3>{group}</h3>
            <p className="muted">{summarizePlanGroup(group, items)}</p>
            <ul className="router-diff-list">
              {activeInGroup.map((it) => (
                <li key={it.key}>
                  <span>{it.label}</span>
                  <span className="router-diff-val">
                    {it.before && !it.sealed && (
                      <del className="muted">{plainPlanValue(it.key, it.before)}</del>
                    )}
                    <b>
                      {it.sealed
                        ? "Configured securely at apply"
                        : plainPlanValue(it.key, it.after)}
                    </b>
                  </span>
                </li>
              ))}
            </ul>
          </section>
        );
      })}

      {plan && plan.items.length > 0 && (
        <Disclosure
          title="More choices"
          count={gate.activeCount}
          open={moreOpen}
          onToggle={setMoreOpen}
        >
          <div className="router-choice-list">
            {plan.items.map((it) => (
              <Checkbox
                key={it.key}
                checked={!off[it.key]}
                onChange={(checked) => onToggleItem(it.key, checked)}
                label={
                  <span>
                    {it.label}:{" "}
                    <b>{it.sealed ? "applied securely" : plainPlanValue(it.key, it.after)}</b>
                  </span>
                }
                help={it.reason}
              />
            ))}
          </div>
          {gate.droppedWifiSections.length > 0 && (
            <Callout tone="warn">
              Password unticked for {gate.droppedWifiSections.join(", ")}. The server leaves those
              Wi-Fi networks unchanged so no open Wi-Fi is switched on.
            </Callout>
          )}
        </Disclosure>
      )}

      {plan && (
        <Disclosure title="Details" open={detailsOpen} onToggle={setDetailsOpen}>
          <ul className="router-uci-list">
            {plan.items.map((it) => (
              <li key={it.key}>
                <code>{it.key}</code>
                <span className="muted">
                  {it.sealed ? " -> (sealed value)" : ` ${it.before || "(unset)"} -> ${it.after}`}
                </span>
              </li>
            ))}
          </ul>
          {plan.kept.length > 0 && (
            <div className="router-kept-list">
              <b>Kept untouched:</b>
              {plan.kept.map((k) => (
                <p key={k.label} className="muted">
                  {k.label}: {k.reason}
                </p>
              ))}
            </div>
          )}
        </Disclosure>
      )}

      {plan?.notes.map((n) => (
        <p key={n} className="muted">
          {n}
        </p>
      ))}

      <div className="router-confirm-box">
        <Checkbox
          checked={ackDisruption}
          onChange={onAckDisruptionChange}
          label="I understand the router and Wi-Fi restart and connected devices reconnect"
        />
        <Field
          label={
            <>
              Type <code>{device.name}</code> to confirm
            </>
          }
          help={
            isReplace
              ? "Required together with a verified backup before replacing this router."
              : "Required before changing router configuration."
          }
        >
          <TextInput
            autoComplete="off"
            invalid={nameMismatch}
            value={confirmName}
            onChange={onConfirmNameChange}
            onBlur={() => setTouchedConfirm(true)}
            placeholder={device.name}
          />
        </Field>
      </div>

      {applyError && <Callout tone="error">{applyError}</Callout>}

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        <Button
          variant="primary"
          busy={applyBusy}
          disabled={!gate.allowed || applyBusy}
          onClick={onApply}
        >
          Apply setup
        </Button>
      </div>
    </div>
  );
}
