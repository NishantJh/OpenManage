import { Gauge } from "lucide-react";
import type { Device, Role, SqmTunerState } from "../../types";
import { Button, Callout, Card, Skeleton, StatusPill } from "../ui";
import {
  NEVER_WHILE_BUSY_TEXT,
  hasActionableSuggestion,
  modeStatusLabel,
  plainBoundsText,
  plainSuggestionReason,
} from "./sqmTunerHelpers";
import { SqmTunerDetails, SqmTunerModeControls, SqmTunerUndoBanner } from "./SqmTunerControls";
import SqmNightPanel from "./SqmNightPanel";
import { SqmTunerSuggestionForm } from "./SqmTunerSuggestionForm";
import { type AppliedTunerChange, useSqmTuner } from "./useSqmTuner";

export type { AppliedTunerChange } from "./useSqmTuner";
export type SqmTunerVariant = "settings" | "home";

export type SqmTunerCardProps = {
  device: Device;
  role: Role | string;
  variant?: SqmTunerVariant;
  sqmUnlocked: boolean;
  currentUploadKbps?: number;
  initialState?: SqmTunerState | null;
  initialLastApplied?: AppliedTunerChange | null;
  onStateChange?: (state: SqmTunerState | null) => void;
  onLastAppliedChange?: (applied: AppliedTunerChange | null) => void;
  onApplied?: () => void;
  onOpenSettings?: () => void;
};

export default function SqmTunerCard({
  device,
  role,
  variant = "settings",
  sqmUnlocked,
  currentUploadKbps,
  initialState,
  initialLastApplied = null,
  onStateChange,
  onLastAppliedChange,
  onApplied,
  onOpenSettings,
}: SqmTunerCardProps) {
  const tuner = useSqmTuner({
    deviceId: device.id,
    role,
    sqmUnlocked,
    currentUploadKbps,
    initialState,
    initialLastApplied,
    onStateChange,
    onLastAppliedChange,
    onApplied,
  });

  if (!sqmUnlocked || role !== "admin") return null;

  const title = variant === "home" ? "Smooth internet limit" : "Smooth internet tuner";
  const subtitle =
    variant === "home" ? device.name : "Adjusts your speed limit based on measured speed and lag.";

  if (tuner.phase === "loading" && !tuner.state) {
    return (
      <Card
        icon={<Gauge size={17} aria-hidden="true" />}
        tone="teal"
        title={title}
        subtitle={subtitle}
      >
        <Skeleton rows={3} label="Loading tuner settings" />
      </Card>
    );
  }

  if (tuner.phase === "error" && !tuner.state) {
    return (
      <Card
        icon={<Gauge size={17} aria-hidden="true" />}
        tone="teal"
        title={title}
        subtitle={subtitle}
      >
        <Callout tone="error" title="Could not load tuner settings">
          <p>{tuner.error}</p>
          <div className="ui-inline-actions">
            <Button size="sm" variant="secondary" onClick={() => void tuner.load()}>
              Try again
            </Button>
          </div>
        </Callout>
      </Card>
    );
  }

  if (!tuner.state) return null;

  const { settings, suggestion } = tuner.state;
  const history = tuner.state.history ?? [];
  const actionable = hasActionableSuggestion(suggestion);

  return (
    <Card
      icon={<Gauge size={17} aria-hidden="true" />}
      tone="teal"
      title={title}
      subtitle={subtitle}
      action={
        <StatusPill tone={settings.mode === "auto" ? "ok" : "mute"}>
          {modeStatusLabel(settings.mode)}
        </StatusPill>
      }
      className="sqm-tuner-card"
    >
      <div className="ui-stack">
        {variant === "settings" && (
          <SqmTunerModeControls
            settings={settings}
            busyKind={tuner.busyKind}
            onSave={tuner.saveMode}
            onCheckNow={tuner.runCheckNow}
            onClearNotice={() => tuner.setNotice(null)}
          />
        )}

        <p className="muted sqm-tuner-rule">{NEVER_WHILE_BUSY_TEXT}</p>

        {tuner.error && <Callout tone="error">{tuner.error}</Callout>}
        {tuner.notice && <Callout tone={tuner.notice.tone}>{tuner.notice.text}</Callout>}

        {tuner.lastApplied && (
          <SqmTunerUndoBanner
            lastApplied={tuner.lastApplied}
            busyKind={tuner.busyKind}
            onUndo={tuner.undoLimit}
          />
        )}

        {actionable ? (
          <SqmTunerSuggestionForm
            suggestion={suggestion}
            history={history}
            currentUploadKbps={currentUploadKbps}
            variant={variant}
            busyKind={tuner.busyKind}
            onApply={tuner.applyLimit}
            onError={tuner.setError}
            onOpenSettings={onOpenSettings}
          />
        ) : (
          variant === "settings" && (
            <Callout tone="info">
              <p>
                {plainSuggestionReason(suggestion) ||
                  "No speed limit change is suggested right now."}{" "}
                {plainBoundsText(suggestion)}
              </p>
            </Callout>
          )
        )}

        {variant === "settings" && (
          <SqmNightPanel
            key={`${device.id}:${settings.mode}`}
            deviceId={device.id}
            role={role}
            sqmUnlocked={sqmUnlocked}
            onApplied={onApplied}
          />
        )}

        <SqmTunerDetails settings={settings} suggestion={suggestion} history={history} />
      </div>
    </Card>
  );
}
