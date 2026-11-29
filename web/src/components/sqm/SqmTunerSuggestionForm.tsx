import { useEffect, useId, useRef, useState } from "react";
import type { SqmSpeedTestResult, SqmTunerSuggestion } from "../../types";
import { Button, Checkbox, Field, TextInput } from "../ui";
import {
  clampDownloadKbps,
  formatMbps,
  formatMbpsNumber,
  parseUploadKbps,
  plainBoundsText,
  plainSuggestionReason,
  recommendedUploadKbps,
  suggestionHeadline,
} from "./sqmTunerHelpers";

type SuggestionFormProps = {
  suggestion: SqmTunerSuggestion;
  history: SqmSpeedTestResult[];
  currentUploadKbps?: number;
  variant: "settings" | "home";
  busyKind: string;
  onApply: (downloadKbps: number, uploadKbps: number) => Promise<boolean>;
  onError: (msg: string) => void;
  onOpenSettings?: () => void;
};

export function SqmTunerSuggestionForm({
  suggestion,
  history,
  currentUploadKbps,
  variant,
  busyKind,
  onApply,
  onError,
  onOpenSettings,
}: SuggestionFormProps) {
  const initialUp = recommendedUploadKbps(suggestion, currentUploadKbps, history);
  const [downInput, setDownInput] = useState(() => formatMbpsNumber(suggestion.recommended_kbps));
  const [upInput, setUpInput] = useState(() => formatMbpsNumber(initialUp));
  const [downTouched, setDownTouched] = useState(false);
  const [upTouched, setUpTouched] = useState(false);
  const [downError, setDownError] = useState("");
  const [upError, setUpError] = useState("");
  const [ackApply, setAckApply] = useState(false);

  const downRef = useRef<HTMLDivElement>(null);
  const upRef = useRef<HTMLDivElement>(null);
  const headingId = useId();
  const downInputId = useId();
  const upInputId = useId();
  const downErrId = useId();
  const upErrId = useId();

  useEffect(() => {
    setDownInput(formatMbpsNumber(suggestion.recommended_kbps));
    setUpInput(formatMbpsNumber(recommendedUploadKbps(suggestion, currentUploadKbps, history)));
    setDownTouched(false);
    setUpTouched(false);
    setDownError("");
    setUpError("");
    setAckApply(false);
  }, [suggestion.action, suggestion.recommended_kbps, suggestion.current_kbps, currentUploadKbps]);

  const busy = busyKind !== "";
  const reason = plainSuggestionReason(suggestion);

  function validateDown(raw: string) {
    const res = clampDownloadKbps(raw, suggestion);
    setDownError(res.ok ? "" : res.error);
  }

  function validateUp(raw: string) {
    const dc = clampDownloadKbps(downInput, suggestion);
    const res = parseUploadKbps(raw, dc.ok ? dc.downloadKbps : suggestion.recommended_kbps);
    setUpError(res.ok ? "" : res.error);
  }

  async function handleSubmit() {
    setDownTouched(true);
    setUpTouched(true);
    const downCheck = clampDownloadKbps(downInput, suggestion);
    if (!downCheck.ok) {
      setDownError(downCheck.error);
      downRef.current?.querySelector("input")?.focus();
      return;
    }
    const upCheck = parseUploadKbps(upInput, downCheck.downloadKbps);
    if (!upCheck.ok) {
      setUpError(upCheck.error);
      upRef.current?.querySelector("input")?.focus();
      return;
    }
    setDownError("");
    setUpError("");
    if (downCheck.clamped) {
      setDownInput(formatMbpsNumber(downCheck.downloadKbps));
    }
    if (!ackApply) {
      onError("Tick the confirmation box before applying the new speed limit.");
      return;
    }
    const ok = await onApply(downCheck.downloadKbps, upCheck.uploadKbps);
    if (ok) setAckApply(false);
  }

  return (
    <form
      className="ui-stack"
      aria-labelledby={headingId}
      onSubmit={(e) => {
        e.preventDefault();
        void handleSubmit();
      }}
    >
      <h3 id={headingId} className="sqm-tuner-heading">
        {suggestionHeadline(suggestion.action)}
      </h3>
      {reason && <p className="sqm-tuner-reason">{reason}</p>}
      <p className="muted sqm-tuner-rule">
        {plainBoundsText(suggestion)} Current limit: {formatMbps(suggestion.current_kbps)}.
      </p>

      <div className="ui-controls-row">
        <div className="sqm-tuner-field-wrap" ref={downRef}>
          <Field
            label="Download limit (Mbit/s)"
            help={
              suggestion.min_kbps > 0 && suggestion.max_kbps > 0
                ? `Between ${formatMbpsNumber(suggestion.min_kbps)} and ${formatMbpsNumber(suggestion.max_kbps)} Mbit/s. Values outside are adjusted to fit on apply.`
                : "Target download speed limit."
            }
            htmlFor={downInputId}
          >
            <TextInput
              id={downInputId}
              name="download_mbps"
              inputMode="decimal"
              value={downInput}
              disabled={busy}
              invalid={Boolean(downError)}
              ariaDescribedBy={downError ? downErrId : undefined}
              onChange={(v) => {
                setDownInput(v);
                if (downTouched) validateDown(v);
              }}
              onBlur={() => {
                setDownTouched(true);
                validateDown(downInput);
              }}
            />
          </Field>
          {downError && (
            <p id={downErrId} className="sqm-tuner-field-error">
              {downError}
            </p>
          )}
        </div>

        <div className="sqm-tuner-field-wrap" ref={upRef}>
          <Field
            label="Upload limit (Mbit/s)"
            help="Scaled proportionally on the router."
            htmlFor={upInputId}
          >
            <TextInput
              id={upInputId}
              name="upload_mbps"
              inputMode="decimal"
              value={upInput}
              disabled={busy}
              invalid={Boolean(upError)}
              ariaDescribedBy={upError ? upErrId : undefined}
              onChange={(v) => {
                setUpInput(v);
                if (upTouched) validateUp(v);
              }}
              onBlur={() => {
                setUpTouched(true);
                validateUp(upInput);
              }}
            />
          </Field>
          {upError && (
            <p id={upErrId} className="sqm-tuner-field-error">
              {upError}
            </p>
          )}
        </div>
      </div>

      <Checkbox
        checked={ackApply}
        disabled={busy}
        onChange={setAckApply}
        label="I understand changing the speed limit pauses the internet for a few seconds (Wi-Fi stays connected)."
      />

      <div className="ui-cluster">
        <Button
          type="submit"
          variant="primary"
          busy={busyKind === "apply"}
          disabled={busy || !ackApply}
        >
          {suggestion.action === "raise" ? "Raise limit" : "Lower limit"}
        </Button>
        {variant === "home" && onOpenSettings && (
          <Button variant="secondary" disabled={busy} onClick={onOpenSettings}>
            Open tuner settings
          </Button>
        )}
      </div>
    </form>
  );
}
