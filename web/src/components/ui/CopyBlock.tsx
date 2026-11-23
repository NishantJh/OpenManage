import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button } from "./kit";
import { Segmented } from "./controls";

// Two or more ways to do the same step, each a block of text with one copy button
// (docs/ui-redesign.md 4.2, UX8). Presentation only: the caller supplies the text.
export type CopyTab = { key: string; label: string; text: string };

// The tab a key selects, and 0 for a key that is not there (never no tab).
export function tabIndex(tabs: { key: string }[], key: string): number {
  const i = tabs.findIndex((tab) => tab.key === key);
  return i < 0 ? 0 : i;
}

// One write per copy. Returns false when the browser refused, so the caller can
// keep the plain "Copy" label instead of claiming success.
export async function copyText(
  text: string,
  write: (text: string) => Promise<void>,
): Promise<boolean> {
  try {
    await write(text);
    return true;
  } catch {
    return false;
  }
}

export function CopyBlockView({
  tabs,
  at,
  copied,
  onPick,
  onCopy,
}: {
  tabs: CopyTab[];
  at: number;
  copied: boolean;
  onPick: (at: number) => void;
  onCopy: () => void;
}) {
  if (tabs.length === 0) return null;
  const index = Math.min(Math.max(0, at), tabs.length - 1);
  const tab = tabs[index];
  return (
    <div className="ui-copy-block">
      {tabs.length > 1 && (
        <Segmented
          label="How to do this step"
          options={tabs.map(({ key, label }) => ({ value: key, label }))}
          value={tab.key}
          onChange={(key) => onPick(tabIndex(tabs, key))}
        />
      )}
      <div className="ui-copy-row">
        <pre className="ui-copy-text" tabIndex={0} role="region" aria-label={tab.label}>
          {tab.text}
        </pre>
        <Button
          icon={
            copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />
          }
          onClick={onCopy}
          ariaLabel={copied ? "Copied" : "Copy " + tab.label}
        >
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      <span className="sr-only" role="status" aria-live="polite">
        {copied ? "Copied" : ""}
      </span>
    </div>
  );
}

export function CopyBlock({
  tabs,
  write = (text) => navigator.clipboard.writeText(text),
}: {
  tabs: CopyTab[];
  write?: (text: string) => Promise<void>;
}) {
  const [at, setAt] = useState(0);
  const [copiedText, setCopiedText] = useState<string | null>(null);
  const index = tabs.length === 0 ? 0 : Math.min(Math.max(0, at), tabs.length - 1);
  const currentText = tabs[index]?.text ?? "";
  const copied = copiedText !== null && copiedText === currentText;
  async function copy() {
    const ok = await copyText(currentText, write);
    setCopiedText(ok ? currentText : null);
  }
  return (
    <CopyBlockView
      tabs={tabs}
      at={index}
      copied={copied}
      onPick={(next) => {
        setAt(next);
        setCopiedText(null);
      }}
      onCopy={() => void copy()}
    />
  );
}
