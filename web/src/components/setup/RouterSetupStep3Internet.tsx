import { useState } from "react";
import { Button, Callout, Field, Segmented, TextInput } from "../ui";
import { wanTypeLabel } from "./routerSetupHelpers";

export default function RouterSetupStep3Internet({
  detectedWan,
  wanType,
  onWanTypeChange,
  wanUsername,
  onWanUsernameChange,
  wanPassword,
  onWanPasswordChange,
  hasStoredSecretWarning,
  onBack,
  onNext,
}: {
  detectedWan: string;
  wanType: "dhcp" | "pppoe" | "static";
  onWanTypeChange: (next: "dhcp" | "pppoe" | "static") => void;
  wanUsername: string;
  onWanUsernameChange: (next: string) => void;
  wanPassword: string;
  onWanPasswordChange: (next: string) => void;
  hasStoredSecretWarning?: boolean;
  onBack: () => void;
  onNext: () => void;
}) {
  const [touchedUser, setTouchedUser] = useState(false);
  const [touchedPass, setTouchedPass] = useState(false);
  const [submitAttempted, setSubmitAttempted] = useState(false);

  const isPPPoE = wanType === "pppoe";
  const userInvalid = isPPPoE && (touchedUser || submitAttempted) && !wanUsername.trim();
  const passInvalid = isPPPoE && (touchedPass || submitAttempted) && !wanPassword;
  const canAdvance = !isPPPoE || (Boolean(wanUsername.trim()) && Boolean(wanPassword));

  function handleNext() {
    setSubmitAttempted(true);
    if (!canAdvance) return;
    onNext();
  }

  return (
    <div className="router-setup-step">
      <Field
        label="How does your router connect to the internet?"
        help={
          detectedWan
            ? `Pre-selected from the WAN check (${wanTypeLabel(detectedWan)}).`
            : "Pick the connection type your internet provider uses."
        }
      >
        <Segmented
          label="Internet type"
          value={wanType}
          onChange={onWanTypeChange}
          options={[
            { value: "dhcp", label: "Automatic" },
            { value: "pppoe", label: "PPPoE" },
            { value: "static", label: "Fixed" },
          ]}
        />
      </Field>

      {wanType === "dhcp" && (
        <Callout tone="info">
          Automatic gets an internet address from your modem or fibre box without a login.
        </Callout>
      )}

      {isPPPoE && (
        <div className="router-setup-box">
          <Callout tone="info" title="Sealed login">
            Your provider login password travels only in memory to the router at apply time. It is
            never shown back, stored in your browser, or written to plans and logs.
          </Callout>
          {hasStoredSecretWarning && !wanPassword && (
            <p className="muted">Type the login password again to test updated credentials.</p>
          )}
          <TextInput
            label="Provider login name"
            autoComplete="username"
            required
            value={wanUsername}
            invalid={userInvalid}
            placeholder="name@provider.example"
            onChange={onWanUsernameChange}
            onBlur={() => setTouchedUser(true)}
            help={userInvalid ? "Enter the PPPoE login name from your provider." : undefined}
          />
          <TextInput
            label="Provider login password"
            type="password"
            autoComplete="off"
            required
            value={wanPassword}
            invalid={passInvalid}
            onChange={onWanPasswordChange}
            onBlur={() => setTouchedPass(true)}
            help={
              passInvalid
                ? "Enter the PPPoE password to send through the sealed path."
                : "Typed once and cleared as soon as setup starts."
            }
          />
        </div>
      )}

      {wanType === "static" && (
        <Callout tone="warn" title="Fixed internet address">
          Automatic guided setup cannot collect static WAN addresses, masks, and gateways yet. The
          preview will note this so nothing incomplete is applied.
        </Callout>
      )}

      <div className="modal-actions">
        <Button onClick={onBack}>Back</Button>
        <Button variant="primary" onClick={handleNext}>
          Next
        </Button>
      </div>
    </div>
  );
}
