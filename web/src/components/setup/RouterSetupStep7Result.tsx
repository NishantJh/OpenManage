import { useState } from "react";
import type { Device, DeviceBackup, SetupRunRecord } from "../../types";
import { Button, Callout, SubSteps } from "../ui";
import type { SubStepState } from "../ui";
import RestoreModal from "../RestoreModal";
import {
  routerSetupResultState,
  setupFailedAtInternet,
  type WanCheckState,
} from "./routerSetupHelpers";

function stepState(status: string): SubStepState {
  if (status === "ok") return "done";
  if (status === "running") return "current";
  return "todo";
}

export default function RouterSetupStep7Result({
  device,
  run,
  wanCheck,
  restoreLookupBusy,
  restoreError,
  restoreTarget,
  restoreStartedMsg,
  onClearRestoreTarget,
  onRestoreStarted,
  onCheckInternet,
  onCheckLogin,
  onStartRestore,
  onStartOver,
  onDone,
}: {
  device: Device;
  run: SetupRunRecord | null;
  wanCheck: WanCheckState;
  restoreLookupBusy: boolean;
  restoreError: string;
  restoreTarget: DeviceBackup | null;
  restoreStartedMsg: string;
  onClearRestoreTarget: () => void;
  onRestoreStarted: (detail: string) => void;
  onCheckInternet: () => void;
  onCheckLogin: () => void;
  onStartRestore: () => void;
  onStartOver: () => void;
  onDone: () => void;
}) {
  const result = routerSetupResultState(run, wanCheck);
  const [showSteps] = useState(true);
  const failedStage = run?.stages?.find((st) => st.status === "failed");
  // WAN actions fit only a failed internet step, or a finished run whose internet check failed.
  const wanFailed = setupFailedAtInternet(run);
  const verdict = wanCheck.phase === "done" ? wanCheck.run.verdict : undefined;
  const steps =
    wanCheck.phase === "running" || wanCheck.phase === "done" ? (wanCheck.run?.steps ?? []) : [];

  return (
    <div className="router-setup-step">
      {result === "checking" && (
        <Callout tone="info" title="Checking internet connection">
          Checking route, reachability and DNS through {device.name}.
        </Callout>
      )}

      {result === "all_good" && (
        <Callout tone="ok" title="All good">
          {device.name} is set up and reaching the internet.
          {verdict?.text ? ` ${verdict.text}` : ""}
        </Callout>
      )}

      {result === "internet_not_up" && (
        <Callout tone="warn" title="Internet not up yet">
          <p>
            The router settings are applied, but {device.name} is not reaching the internet yet.
            PPPoE connections can take longer than a minute to connect, or your provider login may
            need fixing.
          </p>
          {verdict?.text && <p>{verdict.text}</p>}
          {wanCheck.phase === "error" && <p>{wanCheck.message}</p>}
        </Callout>
      )}

      {result === "failed" && (
        <Callout tone="error" title="Setup did not finish">
          {failedStage && (
            <p>
              Step “{failedStage.name}” failed
              {failedStage.detail ? `: ${failedStage.detail}` : "."}
            </p>
          )}
          <p>{run?.detail || "Setup stopped before finishing."}</p>
          {failedStage && wanFailed && (
            <p>Your provider login may need fixing, or the connection may need more time.</p>
          )}
        </Callout>
      )}

      {showSteps && wanFailed && steps.length > 0 && (
        <div className="router-setup-box">
          <h3>Internet check</h3>
          <SubSteps
            steps={steps.map((s) => ({
              label: s.detail ? `${s.label} — ${s.detail}` : s.label,
              state: stepState(s.status),
            }))}
          />
        </div>
      )}

      {restoreStartedMsg && <Callout tone="ok">{restoreStartedMsg}</Callout>}
      {restoreError && <Callout tone="warn">{restoreError}</Callout>}

      {result === "internet_not_up" || result === "failed" ? (
        <div className="modal-actions">
          <Button variant="ghost" onClick={onStartOver}>
            Set up again
          </Button>
          {wanFailed && (
            <Button variant="secondary" onClick={onCheckLogin}>
              Check the login
            </Button>
          )}
          <Button variant="danger" busy={restoreLookupBusy} onClick={onStartRestore}>
            Put the old settings back
          </Button>
          {wanFailed && (
            <Button variant="primary" onClick={onCheckInternet}>
              Check internet again
            </Button>
          )}
        </div>
      ) : (
        <div className="modal-actions">
          <Button variant="secondary" busy={result === "checking"} onClick={onCheckInternet}>
            Check internet again
          </Button>
          <Button variant="primary" disabled={result === "checking"} onClick={onDone}>
            Done
          </Button>
        </div>
      )}

      {restoreTarget && (
        <RestoreModal
          device={device}
          backup={restoreTarget}
          onClose={onClearRestoreTarget}
          onStarted={() =>
            onRestoreStarted("Restore started. The device will reboot with its previous settings.")
          }
        />
      )}
    </div>
  );
}
