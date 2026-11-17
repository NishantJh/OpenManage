import { useState } from "react";
import { Copy, Check } from "lucide-react";
import { Button } from "./kit";
import { Checkbox } from "./controls";

// A secret shown once: the value, a copy button, and a tick box the caller reads before it lets
// the user go on. Used by first-run setup (recovery key) and later by one-button setup (device
// password). The value is never stored here beyond the props.
export function SecretOnceCard({
  value,
  saved,
  onSaved,
  savedLabel = "I saved it",
}: {
  value: string;
  saved: boolean;
  onSaved: (saved: boolean) => void;
  savedLabel?: string;
}) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }
  return (
    <div className="ui-secret-once">
      <code className="ui-secret-value" data-testid="secret-once">
        {value}
      </code>
      <Button
        type="button"
        variant="secondary"
        icon={copied ? <Check size={15} /> : <Copy size={15} />}
        onClick={copy}
      >
        {copied ? "Copied" : "Copy"}
      </Button>
      <Checkbox checked={saved} onChange={onSaved} label={savedLabel} />
    </div>
  );
}
