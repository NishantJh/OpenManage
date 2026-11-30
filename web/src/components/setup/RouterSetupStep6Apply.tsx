import type { SetupRunRecord } from "../../types";
import { Button, Callout, SecretOnceCard, SubSteps } from "../ui";
import type { SubStepState } from "../ui";
import { stageWord } from "../SetupPreview";
import { secretStageActive } from "./routerSetupHelpers";

function subStepState(status: string): SubStepState {
  if (status === "applied" || status === "skipped") return "done";
  if (status === "applying") return "current";
  return "todo";
}

export default function RouterSetupStep6Apply({
  run,
  devicePassword,
  devicePwSaved,
  onDevicePwSaved,
  wifiPassphraseOnce,
  wifiPwSaved,
  onWifiPwSaved,
  onContinue,
}: {
  run: SetupRunRecord | null;
  devicePassword: string;
  devicePwSaved: boolean;
  onDevicePwSaved: (saved: boolean) => void;
  wifiPassphraseOnce: string;
  wifiPwSaved: boolean;
  onWifiPwSaved: (saved: boolean) => void;
  onContinue: () => void;
}) {
  const applying = !run || run.status === "applying";
  const showDevicePw = secretStageActive(run, "Device password", devicePassword);
  const showWifiPw = secretStageActive(run, "Wi-Fi networks", wifiPassphraseOnce);
  const mustSaveSecrets = (showDevicePw && !devicePwSaved) || (showWifiPw && !wifiPwSaved);

  return (
    <div className="router-setup-step">
      <div role="status" aria-live="polite">
        {applying && (
          <Callout tone="info" title="Applying router settings">
            Your router is applying changes step by step and reading them back safely.
          </Callout>
        )}
        {run && run.status === "failed" && (
          <Callout tone="error" title="Setup stopped">
            {run.detail || "One step failed and was put back."}
          </Callout>
        )}
        {run && run.status === "partial" && (
          <Callout tone="warn" title="Applied with a note">
            {run.detail || "Changes applied, but a final read-back noted a difference."}
          </Callout>
        )}
        {run && run.status === "done" && (
          <Callout tone="ok" title="Router settings applied">
            {run.detail || "The router matches your setup plan."}
          </Callout>
        )}
      </div>

      {run && run.stages.length > 0 && (
        <div className="router-setup-box">
          <h3>Progress</h3>
          <SubSteps
            steps={run.stages.map((st) => ({
              label: `${st.name}: ${stageWord(st.status)}${st.detail ? ` (${st.detail})` : ""}`,
              state: subStepState(st.status),
            }))}
          />
        </div>
      )}

      {!applying && showDevicePw && (
        <div className="router-setup-box">
          <h3>Device password</h3>
          <p className="muted">
            Shown once. OpenManage uses SSH keys and never stores this root password. Save it before
            leaving.
          </p>
          <SecretOnceCard
            value={devicePassword}
            saved={devicePwSaved}
            onSaved={onDevicePwSaved}
            savedLabel="I saved it"
          />
        </div>
      )}

      {!applying && showWifiPw && (
        <div className="router-setup-box">
          <h3>Wi-Fi password</h3>
          <p className="muted">Shown once. Save this password for devices joining your Wi-Fi.</p>
          <SecretOnceCard
            value={wifiPassphraseOnce}
            saved={wifiPwSaved}
            onSaved={onWifiPwSaved}
            savedLabel="I saved the Wi-Fi password"
          />
        </div>
      )}

      {!applying && !devicePassword && run?.status === "done" && (
        <Callout tone="info">
          If this was a fresh router, its generated device password was shown once when setup ran
          and is never stored on the server.
        </Callout>
      )}

      <div className="modal-actions">
        <Button
          variant="primary"
          busy={applying}
          disabled={applying || mustSaveSecrets}
          onClick={onContinue}
        >
          {applying ? "Applying…" : "Continue to result"}
        </Button>
      </div>
    </div>
  );
}
