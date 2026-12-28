import type { ReactNode } from "react";
import { Button, TextInput } from "../ui";

// The address field and run button the diagnostics share. `children` adds more fields.
export default function TargetForm({
  target,
  onTarget,
  placeholder,
  busy,
  disabled = false,
  label,
  busyWord,
  onRun,
  children,
}: {
  target: string;
  onTarget: (value: string) => void;
  placeholder: string;
  busy: boolean;
  disabled?: boolean;
  label: string;
  busyWord: string;
  onRun: () => Promise<void>;
  children?: ReactNode;
}) {
  return (
    <div className="status-log-controls">
      <TextInput
        ariaLabel="Address or host name"
        value={target}
        onChange={onTarget}
        placeholder={placeholder}
      />
      {children}
      <Button
        busy={busy}
        variant="primary"
        disabled={busy || disabled || target.trim() === ""}
        onClick={() => onRun()}
      >
        {busy ? `${busyWord}…` : label}
      </Button>
    </div>
  );
}
