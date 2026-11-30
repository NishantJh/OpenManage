import { CircleAlert, CircleCheck } from "lucide-react";
import type { Device, DeviceSettings, RouterSetupProbe } from "../../types";
import { Button, Callout, CheckButton, StatusPill } from "../ui";
import { buildProbeChecks } from "./routerSetupHelpers";

export default function RouterSetupStep2Probe({
  device,
  probe,
  settings,
  busy,
  error,
  needsRead,
  onReadDevice,
  onBackupNow,
  backupBusy,
  onReprobe,
  onBack,
  onNext,
}: {
  device: Device;
  probe: RouterSetupProbe | null;
  settings: DeviceSettings | null;
  busy: boolean;
  error: string;
  needsRead: boolean;
  onReadDevice: () => Promise<void>;
  onBackupNow: () => Promise<void>;
  backupBusy: boolean;
  onReprobe: () => Promise<void>;
  onBack: () => void;
  onNext: () => void;
}) {
  const checks = probe ? buildProbeChecks(probe, device, settings) : [];
  const blockingChecks = checks.filter((c) => !c.ok && !c.advisory);
  const blocked =
    !probe || busy || probe.blocked.length > 0 || !probe.first_contact || probe.wan_type === "";

  return (
    <div className="router-setup-step">
      {probe && (
        <div className="router-setup-mode-row">
          <StatusPill tone={probe.mode === "fresh" ? "info" : "warn"}>
            {probe.mode === "fresh" ? "Fresh router" : "Replacing router in use"}
          </StatusPill>
          <span className="muted">Target: {device.address}</span>
        </div>
      )}

      {error && (
        <Callout tone={needsRead ? "info" : "error"} title="Probe could not finish">
          <p>{error}</p>
          {needsRead && (
            <div className="ui-inline-actions">
              <Button size="sm" variant="primary" busy={busy} onClick={() => void onReadDevice()}>
                Read device
              </Button>
            </div>
          )}
        </Callout>
      )}

      {probe && (
        <ul className="router-probe-list" aria-label="Probe checks">
          {checks.map((row) => (
            <li key={row.key} className={row.ok ? "ok" : row.advisory ? "warn" : "bad"}>
              {row.ok ? (
                <CircleCheck size={16} aria-hidden="true" />
              ) : (
                <CircleAlert size={16} aria-hidden="true" />
              )}
              <div>
                <b>
                  {row.ok ? "Passed: " : row.advisory ? "Note: " : "Failed: "}
                  {row.label}
                </b>
                <p className="muted">{row.detail}</p>
              </div>
            </li>
          ))}
        </ul>
      )}

      {probe?.mode === "adopt" && !probe.backup_verified && (
        <Callout tone="warn" title="Verified backup needed before replace">
          <p>Take a backup now so you can put the old settings back if needed.</p>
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

      {probe?.blocked.map((b) => (
        <Callout key={b} tone="error">
          {b}
        </Callout>
      ))}

      {probe?.notes.map((n) => (
        <p key={n} className="muted">
          {n}
        </p>
      ))}

      {blockingChecks.length > 0 && (
        <p className="muted">
          Fix the failed check{blockingChecks.length === 1 ? "" : "s"} above, then probe again.
        </p>
      )}

      <div className="router-setup-check-row">
        <CheckButton label="Check again" onCheck={onReprobe} />
      </div>

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        <Button
          variant={needsRead ? "secondary" : "primary"}
          busy={busy}
          disabled={blocked}
          onClick={onNext}
        >
          Next
        </Button>
      </div>
    </div>
  );
}
