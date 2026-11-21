import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button, Tabs } from "./kit";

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
  const tab = tabs[at];
  if (!tab) return null;
  return (
    <div className="ui-copy-block">
      <Tabs
        label="How to do this step"
        items={tabs.map(({ key, label }) => ({ key, label }))}
        value={tab.key}
        onChange={(key) => onPick(tabIndex(tabs, key))}
      />
      <div className="ui-copy-row">
        <pre className="ui-copy-text" aria-label={tab.label}>
          {tab.text}
        </pre>
        <Button
          icon={copied ? <Check size={15} /> : <Copy size={15} />}
          onClick={onCopy}
          ariaLabel={copied ? "Copied" : "Copy " + tab.label}
        >
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      <span className="ui-copy-live" role="status" aria-live="polite">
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
  const [copied, setCopied] = useState(false);
  async function copy() {
    const ok = await copyText(tabs[at]?.text ?? "", write);
    setCopied(ok);
  }
  return (
    <CopyBlockView
      tabs={tabs}
      at={at}
      copied={copied}
      onPick={(next) => {
        setAt(next);
        setCopied(false);
      }}
      onCopy={() => void copy()}
    />
  );
}
